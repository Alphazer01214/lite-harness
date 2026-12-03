function nextRequestID() {
	if (globalThis.crypto?.randomUUID) {
		return `ui-call-${globalThis.crypto.randomUUID()}`;
	}
	return `ui-call-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function frameError(frame) {
	const error = new Error(frame.error_msg || "Browser Call failed");
	error.code = frame.error_code || "handler_error";
	error.response = frame;
	return error;
}

function parseEventData(event) {
	try {
		return JSON.parse(event.data ?? "null");
	} catch {
		return null;
	}
}

class HandlerRegistry {
	#groups = new Map();

	constructor(names) {
		for (const name of names) this.#groups.set(name, new Set());
	}

	on(name, handler) {
		if (typeof handler !== "function") throw new TypeError("handler must be a function");
		const group = this.#groups.get(name);
		if (!group) throw new Error(`unknown handler group ${name}`);
		group.add(handler);
		return () => group.delete(handler);
	}

	handlers(name) {
		return [...(this.#groups.get(name) ?? [])];
	}

	clear() {
		for (const group of this.#groups.values()) group.clear();
	}
}

// BridgeClient owns the browser side of the Host transport. Live UI events
// arrive over one SSE stream; calls keep the POST NDJSON shape until the job
// API lands, while the public method surface already matches the final design.
export class BridgeClient {
	#fetch;
	#eventSourceFactory;
	#handlers = new HandlerRegistry(["ui", "call", "diagnostic", "status", "resync"]);
	#status = "connecting";
	#connectedOnce = false;
	#closed = false;
	#eventSource = null;
	#pendingCalls = new Map();

	constructor({
		fetchImpl = globalThis.fetch?.bind(globalThis),
		eventSourceFactory = (url) => new EventSource(url),
	} = {}) {
		this.#fetch = fetchImpl;
		this.#eventSourceFactory = eventSourceFactory;
	}

	get status() {
		return this.#status;
	}

	connect() {
		if (this.#closed || this.#eventSource) return;
		const source = this.#eventSourceFactory("/bridge/events");
		this.#eventSource = source;

		source.addEventListener("hello", () => {
			const reconnected = this.#connectedOnce;
			this.#connectedOnce = true;
			this.#setStatus("connected");
			if (reconnected) {
				this.#emitSafe("resync", { type: "resync", reason: "reconnect" });
				void this.#recoverCalls();
			}
		});
		source.addEventListener("ui.state", (event) => {
			const data = parseEventData(event);
			if (!data) return;
			this.#emitSafe("ui", { type: "ui", kind: "state", mount: data.mount, payload: data.payload });
		});
		source.addEventListener("ui.command", (event) => {
			const data = parseEventData(event);
			if (!data) return;
			this.#emitSafe("ui", {
				type: "ui",
				kind: "command",
				mount: data.mount,
				command: data.command,
				payload: data.payload,
			});
		});
		source.addEventListener("call.phase", (event) => {
			const data = parseEventData(event);
			if (!data) return;
			this.#emitSafe("call", { type: "call", payload: data });
		});
		source.addEventListener("call.delta", (event) => {
			const data = parseEventData(event);
			if (!data?.call_id) return;
			const pending = this.#pendingCalls.get(String(data.call_id));
			if (!pending) return;
			const seq = Number(data.seq) || 0;
			if (seq > pending.lastSeq) pending.lastSeq = seq;
			try {
				pending.onEvent?.(data.frame);
			} catch (error) {
				this.#reportHandlerError("call event", error);
			}
		});
		source.addEventListener("call.result", (event) => {
			const data = parseEventData(event);
			if (!data?.call_id) return;
			this.#settleCall(String(data.call_id), data.frame || {});
		});
		source.addEventListener("diagnostic", (event) => {
			const data = parseEventData(event);
			if (data) this.#emitDiagnostic(data);
		});
		source.addEventListener("resync", () => {
			this.#emitSafe("resync", { type: "resync", reason: "server" });
			void this.#recoverCalls();
		});
		source.onerror = () => {
			if (this.#closed) return;
			this.#setStatus(this.#connectedOnce ? "reconnecting" : "connecting");
		};
	}

	close() {
		if (this.#closed) return;
		this.#closed = true;
		this.#eventSource?.close();
		this.#eventSource = null;
		this.#setStatus("closed");
		for (const [callId, pending] of this.#pendingCalls) {
			this.#pendingCalls.delete(callId);
			const error = new Error("bridge closed");
			error.code = "bridge_closed";
			pending.reject(error);
		}
		this.#handlers.clear();
	}

	async bootstrap() {
		const response = await this.#fetch("/bridge/bootstrap", {
			headers: { Accept: "application/json" },
		});
		if (!response.ok) throw new Error(`bootstrap failed with HTTP ${response.status}`);
		return response.json();
	}

	async call(capability, method, payload = {}, onEvent) {
		if (!capability || !method) throw new TypeError("capability and method are required");
		if (onEvent !== undefined && typeof onEvent !== "function") {
			throw new TypeError("onEvent must be a function");
		}
		if (typeof onEvent === "function") {
			return this.#callJob(capability, method, payload, onEvent);
		}
		return this.#callUnary(capability, method, payload);
	}

	async #callUnary(capability, method, payload) {
		const id = nextRequestID();
		const response = await this.#fetch("/bridge/call", {
			method: "POST",
			headers: {
				"Content-Type": "application/json",
				Accept: "application/x-ndjson",
			},
			body: JSON.stringify({
				version: 1,
				id,
				type: "req",
				capability,
				method,
				payload: payload ?? {},
			}),
		});
		if (!response.ok) {
			await response.body?.cancel().catch(() => {});
			throw new Error(`Browser Call failed with HTTP ${response.status}`);
		}

		let result;
		let sawResponse = false;
		await readNDJSON(response, (frame) => {
			if (frame.id !== id) return;
			if (frame.type === "evt") return;
			if (frame.type !== "res") {
				this.#reportHandlerError("call frame", new Error(`unexpected frame type ${frame.type}`));
				return;
			}
			sawResponse = true;
			if (frame.error_code) throw frameError(frame);
			result = frame.payload;
		});
		if (!sawResponse) throw new Error("Browser Call completed without a response");
		return result;
	}

	async #callJob(capability, method, payload, onEvent) {
		const id = nextRequestID();
		const promise = new Promise((resolve, reject) => {
			this.#pendingCalls.set(id, { onEvent, resolve, reject, lastSeq: 0, recovering: false });
		});
		try {
			const response = await this.#fetch("/bridge/calls", {
				method: "POST",
				headers: {
					"Content-Type": "application/json",
					Accept: "application/json",
				},
				body: JSON.stringify({
					version: 1,
					id,
					type: "req",
					capability,
					method,
					payload: payload ?? {},
				}),
			});
			if (!response.ok) {
				let message = `Call start failed with HTTP ${response.status}`;
				try {
					const body = await response.json();
					message = body?.error?.message || message;
				} catch {
					// Keep the HTTP status message.
				}
				this.#pendingCalls.delete(id);
				throw new Error(message);
			}
			await response.arrayBuffer().catch(() => {});
		} catch (error) {
			this.#pendingCalls.delete(id);
			throw error;
		}
		return promise;
	}

	#settleCall(callId, frame) {
		const pending = this.#pendingCalls.get(callId);
		if (!pending) return;
		this.#pendingCalls.delete(callId);
		if (frame?.error_code) pending.reject(frameError(frame));
		else pending.resolve(frame?.payload);
	}

	#recoverCalls() {
		for (const callId of [...this.#pendingCalls.keys()]) {
			void this.#recoverCall(callId);
		}
	}

	async #recoverCall(callId) {
		const pending = this.#pendingCalls.get(callId);
		if (!pending || pending.recovering) return;
		pending.recovering = true;
		try {
			await this.watchCall(callId, (frame) => {
				if (!frame || typeof frame !== "object") return;
				if (frame.type === "replay") {
					if (frame.truncated) {
						this.#emitDiagnostic({
							plugin: "webui",
							path: "/bridge/calls",
							code: "call_replay_truncated",
							message: `call ${callId} lost events before resume`,
						});
					}
					return;
				}
				if (frame.type === "event") {
					const seq = Number(frame.seq) || 0;
					if (seq > 0 && seq <= pending.lastSeq) return;
					if (seq > 0) pending.lastSeq = seq;
					try {
						pending.onEvent?.(frame.event);
					} catch (error) {
						this.#reportHandlerError("call event", error);
					}
					return;
				}
				if (frame.type === "result") {
					this.#settleCall(callId, frame.response || {});
				}
			}, { after: pending.lastSeq });
			if (this.#pendingCalls.get(callId) === pending) {
				this.#pendingCalls.delete(callId);
				const error = new Error("call stream closed");
				error.code = "call_stream_closed";
				pending.reject(error);
			}
		} catch (error) {
			if (this.#pendingCalls.get(callId) === pending) {
				this.#pendingCalls.delete(callId);
				pending.reject(error);
			}
		} finally {
			pending.recovering = false;
		}
	}

	async pickDirectory() {
		const response = await this.#fetch("/bridge/pick-directory", {
			method: "POST",
			headers: { Accept: "application/json" },
		});
		let payload = null;
		try {
			payload = await response.json();
		} catch {
			payload = null;
		}
		if (!response.ok) {
			const message = payload?.error?.message
				|| `Folder picker failed with HTTP ${response.status}`;
			const error = new Error(message);
			error.code = payload?.error?.code || "folder_picker_failed";
			throw error;
		}
		if (!payload || typeof payload !== "object" || Array.isArray(payload)) {
			throw new Error("Folder picker returned an invalid response");
		}
		return payload;
	}

	async listCalls() {
		const response = await this.#fetch("/bridge/calls", {
			headers: { Accept: "application/json" },
		});
		if (!response.ok) throw new Error(`Call list failed with HTTP ${response.status}`);
		return response.json();
	}

	async watchCall(callId, onFrame, options = {}) {
		if (!callId) throw new TypeError("callId is required");
		if (typeof onFrame !== "function") throw new TypeError("onFrame must be a function");
		const after = Number(options.after) || 0;
		const query = after > 0 ? `?after=${after}` : "";
		const response = await this.#fetch(`/bridge/calls/${encodeURIComponent(callId)}${query}`, {
			headers: { Accept: "application/x-ndjson" },
			signal: options.signal,
		});
		if (!response.ok) {
			let code = "";
			try {
				code = String((await response.json())?.error?.code || "");
			} catch {
				code = "";
			}
			const error = new Error(code || `Call attach failed with HTTP ${response.status}`);
			error.code = code || "call_attach_failed";
			throw error;
		}
		await readNDJSON(response, (frame) => {
			try {
				onFrame(frame);
			} catch (error) {
				this.#reportHandlerError("call attach", error);
			}
		});
	}

	onUI(handler) {
		return this.#handlers.on("ui", handler);
	}

	onCall(handler) {
		return this.#handlers.on("call", handler);
	}

	onDiagnostic(handler) {
		return this.#handlers.on("diagnostic", handler);
	}

	onStatus(handler) {
		const off = this.#handlers.on("status", handler);
		try {
			handler(this.#status);
		} catch (error) {
			this.#reportHandlerError("status", error);
		}
		return off;
	}

	onResync(handler) {
		return this.#handlers.on("resync", handler);
	}

	#setStatus(next) {
		if (this.#status === next) return;
		this.#status = next;
		this.#emitSafe("status", next);
	}

	#emitSafe(name, value) {
		if (name === "diagnostic") {
			this.#emitDiagnostic(value);
			return;
		}
		for (const handler of this.#handlers.handlers(name)) {
			try {
				handler(value);
			} catch (error) {
				this.#reportHandlerError(`${name} handler`, error);
			}
		}
	}

	#emitDiagnostic(diagnostic) {
		for (const handler of this.#handlers.handlers("diagnostic")) {
			try {
				handler(diagnostic);
			} catch {
				// A failing diagnostics consumer must not affect the transport.
			}
		}
	}

	#reportHandlerError(where, error) {
		this.#emitDiagnostic({
			plugin: "webui",
			path: where,
			code: "ui_handler_error",
			message: error instanceof Error ? error.message : String(error),
		});
	}
}

async function readNDJSON(response, onFrame) {
	const reader = response.body?.getReader();
	if (!reader) {
		const text = await response.text();
		for (const line of text.split(/\r?\n/)) {
			if (line.trim()) onFrame(JSON.parse(line));
		}
		return;
	}

	const decoder = new TextDecoder();
	let buffer = "";
	try {
		for (;;) {
			const { value, done } = await reader.read();
			buffer += decoder.decode(value ?? new Uint8Array(), { stream: !done });
			const lines = buffer.split(/\r?\n/);
			buffer = lines.pop() ?? "";
			for (const line of lines) {
				if (line.trim()) onFrame(JSON.parse(line));
			}
			if (done) break;
		}
		if (buffer.trim()) onFrame(JSON.parse(buffer));
	} finally {
		reader.cancel().catch(() => {});
		reader.releaseLock();
	}
}
