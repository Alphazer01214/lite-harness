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

function parseMessage(data) {
	try {
		return JSON.parse(data ?? "null");
	} catch {
		return null;
	}
}

function callChannel(callId) {
	return `call:${callId}`;
}

function websocketURL(path) {
	const location = globalThis.location;
	if (!location?.host) return `ws://127.0.0.1:2333${path}`;
	const scheme = location.protocol === "https:" ? "wss:" : "ws:";
	return `${scheme}//${location.host}${path}`;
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

// BridgeClient owns the browser side of the Host transport. One WebSocket
// multiplexes UI events and call channels; when the endpoint is unavailable
// the client falls back to the original SSE + per-call NDJSON pair. Calls keep
// the POST start shape in both modes.
export class BridgeClient {
	#fetch;
	#eventSourceFactory;
	#webSocketFactory;
	#handlers = new HandlerRegistry(["ui", "call", "diagnostic", "status", "resync"]);
	#status = "connecting";
	#connectedOnce = false;
	#closed = false;
	#transport = "ws";
	#eventSource = null;
	#ws = null;
	#reconnectTimer = null;
	#reconnectAttempt = 0;
	#pendingCalls = new Map();
	#callWatches = new Map();

	constructor({
		fetchImpl = globalThis.fetch?.bind(globalThis),
		eventSourceFactory = (url) => new EventSource(url),
		webSocketFactory = (url) => new WebSocket(url),
	} = {}) {
		this.#fetch = fetchImpl;
		this.#eventSourceFactory = eventSourceFactory;
		this.#webSocketFactory = webSocketFactory;
	}

	get status() {
		return this.#status;
	}

	connect() {
		if (this.#closed || this.#ws || this.#eventSource) return;
		if (this.#transport === "sse") {
			this.#connectSSE();
			return;
		}
		try {
			this.#connectWS();
		} catch {
			this.#useSSE();
		}
	}

	close() {
		if (this.#closed) return;
		this.#closed = true;
		this.#teardownWS();
		this.#eventSource?.close();
		this.#eventSource = null;
		this.#setStatus("closed");

		for (const [callId, watch] of this.#callWatches) {
			this.#callWatches.delete(callId);
			watch.settled = true;
			const error = new Error("bridge closed");
			error.code = "bridge_closed";
			for (const listener of [...watch.listeners]) {
				try {
					listener.reject(error);
				} catch {
					// A failing consumer must not affect shutdown.
				}
			}
		}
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
		if (this.#transport === "ws") {
			this.#watchJobCall(id);
		}
		return promise;
	}

	// The job starts before the page subscribes, so the first subscription
	// replays from seq 0. A reconnect resumes from the last seq seen.
	#watchJobCall(callId) {
		this.#watchCallWS(callId, (frame) => {
			const pending = this.#pendingCalls.get(callId);
			if (!pending) return;
			if (frame.type === "event") {
				const seq = Number(frame.seq) || 0;
				if (seq > pending.lastSeq) pending.lastSeq = seq;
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
		}).then(() => {
			const pending = this.#pendingCalls.get(callId);
			if (!pending) return;
			this.#pendingCalls.delete(callId);
			const error = new Error("call stream closed");
			error.code = "call_stream_closed";
			pending.reject(error);
		}).catch((error) => {
			const pending = this.#pendingCalls.get(callId);
			if (!pending) return;
			this.#pendingCalls.delete(callId);
			pending.reject(error);
		});
	}

	#settleCall(callId, frame) {
		const pending = this.#pendingCalls.get(callId);
		if (!pending) return;
		this.#pendingCalls.delete(callId);
		if (frame?.error_code) pending.reject(frameError(frame));
		else pending.resolve(frame?.payload);
	}

	// SSE fallback: recovery of a live call whose page reloaded.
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
			await this.#watchCallHTTP(callId, (frame) => {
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
		if (this.#transport === "ws" && this.#connectedOnce) {
			await this.#watchCallWS(callId, onFrame, options);
			return;
		}
		await this.#watchCallHTTP(callId, onFrame, options);
	}

	// Call channels share one subscription per call id. The watch survives a
	// websocket reconnect: hello re-subscribes from lastSeq and duplicates are
	// dropped by seq.
	#watchCallWS(callId, onFrame, options = {}) {
		const after = Number(options.after) || 0;
		const signal = options.signal;
		return new Promise((resolve, reject) => {
			let watch = this.#callWatches.get(callId);
			if (!watch) {
				watch = {
					callId,
					listeners: new Set(),
					lastSeq: after,
					settled: false,
				};
				this.#callWatches.set(callId, watch);
				this.#subscribeCallWatch(watch, after);
			}
			const listener = { onFrame, resolve, reject };
			watch.listeners.add(listener);
			if (watch.resultOnly) this.setCallDetail(callId, true);
			if (!signal) return;
			const abort = () => {
				if (!watch.listeners.delete(listener)) return;
				if (watch.listeners.size === 0 && !watch.settled) {
					this.#callWatches.delete(callId);
					this.#sendWS({ type: "unsubscribe", channel: callChannel(callId) });
				}
				resolve();
			};
			if (signal.aborted) abort();
			else signal.addEventListener("abort", abort, { once: true });
		});
	}

	// Keep the result subscription alive when a view stops consuming deltas.
	// Other observers sharing this channel must keep receiving their events.
	setCallDetail(callId, enabled) {
		const watch = this.#callWatches.get(callId);
		if (!watch || !this.#pendingCalls.has(callId)) return;
		const resultOnly = !enabled && watch.listeners.size === 1;
		if (!!watch.resultOnly === resultOnly) return;
		watch.resultOnly = resultOnly;
		this.#subscribeCallWatch(watch, watch.lastSeq);
	}

	#subscribeCallWatch(watch, after) {
		if (!this.#wsOpen()) return;
		this.#sendWS({
			type: "subscribe",
			channel: callChannel(watch.callId),
			...(watch.resultOnly ? { result_only: true } : {}),
			after: Math.max(0, Number(after) || 0),
		});
	}

	#resubscribeCalls() {
		for (const watch of this.#callWatches.values()) {
			this.#subscribeCallWatch(watch, watch.lastSeq);
		}
	}

	#handleCallMessage(message) {
		const callId = String(message.call_id || "");
		if (!callId) return;
		const watch = this.#callWatches.get(callId);
		if (!watch) return;
		const frame = { ...message };
		delete frame.channel;

		if (frame.type === "event") {
			const seq = Number(frame.seq) || 0;
			if (seq > 0 && seq <= watch.lastSeq) return;
			if (seq > 0) watch.lastSeq = seq;
		} else if (frame.type === "error") {
			watch.settled = true;
			this.#callWatches.delete(callId);
			const error = new Error(frame.message || "call stream failed");
			error.code = frame.code || "call_stream_failed";
			for (const listener of [...watch.listeners]) {
				try {
					listener.reject(error);
				} catch {
					// A failing consumer must not affect the transport.
				}
			}
			return;
		} else if (frame.type === "result") {
			watch.settled = true;
			this.#callWatches.delete(callId);
		}

		for (const listener of [...watch.listeners]) {
			try {
				listener.onFrame(frame);
			} catch (error) {
				this.#reportHandlerError("call watch", error);
			}
		}
		if (frame.type === "result") {
			for (const listener of [...watch.listeners]) {
				try {
					listener.resolve();
				} catch {
					// A failing consumer must not affect the transport.
				}
			}
		}
	}

	// Transport: WebSocket (preferred).

	#connectWS() {
		const socket = this.#webSocketFactory(websocketURL("/bridge/ws"));
		this.#ws = socket;
		socket.onopen = () => {
			if (this.#ws !== socket) return;
			this.#sendWS({ version: 1, type: "hello" });
			this.#sendWS({ type: "subscribe", channel: "ui" });
		};
		socket.onmessage = (event) => {
			if (this.#ws !== socket) return;
			this.#handleWSMessage(event.data);
		};
		socket.onerror = () => {
			// onclose carries the recovery decision.
		};
		socket.onclose = () => this.#handleWSClose(socket);
	}

	#handleWSMessage(raw) {
		const message = parseMessage(raw);
		if (!message) return;
		const channel = String(message.channel || "");
		if (channel.startsWith("call:")) {
			this.#handleCallMessage(message);
			return;
		}
		if (message.type === "hello") {
			this.#onTransportReady();
			return;
		}
		if (message.type === "event" && channel === "ui") {
			this.#dispatchUIEvent(message);
			return;
		}
		switch (message.type) {
			case "pong":
			case "subscribed":
				return;
			case "resync":
				this.#emitSafe("resync", { type: "resync", reason: "overflow" });
				return;
			case "error":
				this.#emitDiagnostic({
					plugin: "webui",
					path: "/bridge/ws",
					code: message.code || "ws_error",
					message: message.message || "websocket transport error",
				});
				return;
			default:
				return;
		}
	}

	#dispatchUIEvent(message) {
		const data = message.data;
		switch (message.name) {
			case "ui.state":
				if (!data) return;
				this.#emitSafe("ui", { type: "ui", kind: "state", mount: data.mount, payload: data.payload });
				return;
			case "ui.command":
				if (!data) return;
				this.#emitSafe("ui", {
					type: "ui",
					kind: "command",
					mount: data.mount,
					command: data.command,
					payload: data.payload,
				});
				return;
			case "call.phase":
				if (!data) return;
				this.#emitSafe("call", { type: "call", payload: data });
				return;
			case "diagnostic":
				if (data) this.#emitDiagnostic(data);
				return;
			default:
				return;
		}
	}

	#onTransportReady() {
		const reconnected = this.#connectedOnce;
		this.#connectedOnce = true;
		this.#reconnectAttempt = 0;
		this.#setStatus("connected");
		this.#resubscribeCalls();
		if (reconnected) {
			this.#emitSafe("resync", { type: "resync", reason: "reconnect" });
		}
	}

	#handleWSClose(socket) {
		if (this.#ws !== socket) return;
		this.#ws = null;
		if (this.#closed) return;
		if (!this.#connectedOnce) {
			// The Host does not expose /bridge/ws (or refused the handshake):
			// this page runs on the SSE + NDJSON fallback.
			this.#useSSE();
			return;
		}
		this.#setStatus("reconnecting");
		this.#scheduleWSReconnect();
	}

	#scheduleWSReconnect() {
		if (this.#reconnectTimer || this.#closed) return;
		const delay = Math.min(5000, 500 * 2 ** this.#reconnectAttempt);
		this.#reconnectAttempt += 1;
		this.#reconnectTimer = setTimeout(() => {
			this.#reconnectTimer = null;
			if (this.#closed || this.#ws) return;
			try {
				this.#connectWS();
			} catch {
				this.#scheduleWSReconnect();
			}
		}, delay);
	}

	#useSSE() {
		if (this.#closed) return;
		this.#transport = "sse";
		if (this.#reconnectTimer) {
			clearTimeout(this.#reconnectTimer);
			this.#reconnectTimer = null;
		}
		const socket = this.#ws;
		this.#ws = null;
		if (socket) {
			socket.onopen = null;
			socket.onmessage = null;
			socket.onerror = null;
			socket.onclose = null;
			try {
				socket.close();
			} catch {
				// Already closed.
			}
		}
		this.#resumeWatchesOverHTTP();
		this.#connectSSE();
	}

	// Any call watch registered before the fallback keeps running: move it to
	// the per-call NDJSON stream instead of leaving its listeners waiting for
	// a websocket that will never open.
	#resumeWatchesOverHTTP() {
		for (const [callId, watch] of [...this.#callWatches]) {
			this.#callWatches.delete(callId);
			watch.settled = true;
			for (const listener of [...watch.listeners]) {
				void this.#watchCallHTTP(
					callId,
					(frame) => listener.onFrame(frame),
					{ after: watch.lastSeq },
				).then(() => listener.resolve()).catch((error) => listener.reject(error));
			}
		}
	}

	#teardownWS() {
		if (this.#reconnectTimer) {
			clearTimeout(this.#reconnectTimer);
			this.#reconnectTimer = null;
		}
		const socket = this.#ws;
		this.#ws = null;
		if (!socket) return;
		socket.onopen = null;
		socket.onmessage = null;
		socket.onerror = null;
		socket.onclose = null;
		try {
			socket.close();
		} catch {
			// Already closed.
		}
	}

	#wsOpen() {
		return this.#ws?.readyState === 1;
	}

	#sendWS(payload) {
		const socket = this.#ws;
		if (!socket || socket.readyState !== 1) return false;
		try {
			socket.send(JSON.stringify(payload));
			return true;
		} catch {
			return false;
		}
	}

	// Transport: EventSource fallback (pre-mux Hosts).

	#connectSSE() {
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

	async #watchCallHTTP(callId, onFrame, options = {}) {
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
