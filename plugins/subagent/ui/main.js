// Subagent panel. The host drives this component through setData/runCommand/
// resync; the runs themselves come from the subagent.runs capability. A dock
// button opens a native modal dialog so the panel stays out of the way until
// the user asks for it.
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat, when, classMap } from "/platform/ui/lit.js";
import { errorMessage } from "./client.js";

let language = "zh-CN";
function tr(zh, en) {
	return language === "en" ? en : zh;
}

const ACTIVE_SESSION_EVENT = "liteharness:session-changed";
const ACTIVE_SESSION_REQUEST = "liteharness:session-request";
const TURN_SETTLED_EVENT = "liteharness:turn-settled";
const SETTINGS_SAVED_EVENT = "liteharness:settings-saved";
const CHILD_SUMMARY_EVENT = "liteharness:child-summary";
const TICK_INTERVAL_MS = 1000;
const KNOWN_STATES = ["running", "completed", "failed", "cancelled"];

function formatDuration(ms) {
	const value = Math.max(0, Number(ms) || 0);
	if (value < 1000) return `${Math.round(value)}${tr(" 毫秒", " ms")}`;
	const seconds = value / 1000;
	if (seconds < 60) return `${seconds >= 10 ? Math.round(seconds) : seconds.toFixed(1)}${tr(" 秒", " s")}`;
	const minutes = Math.floor(seconds / 60);
	const rest = Math.round(seconds % 60);
	if (minutes < 60) return `${minutes}${tr(" 分 ", " min ")}${rest}${tr(" 秒", " s")}`;
	const hours = Math.floor(minutes / 60);
	return `${hours}${tr(" 时 ", " h ")}${minutes % 60}${tr(" 分", " min")}`;
}

function statusLabel(state) {
	switch (state) {
		case "running": return tr("运行中", "Running");
		case "completed": return tr("已完成", "Completed");
		case "failed": return tr("失败", "Failed");
		case "cancelled": return tr("已取消", "Canceled");
		default: return String(state || tr("未知", "Unknown"));
	}
}

function displayTitle(run) {
	const title = String(run?.title || "").trim();
	const stripped = title.replace(/^subagent:\s*/i, "").trim();
	return stripped || String(run?.child_session_id || tr("子代理", "Subagent"));
}

function shortId(id) {
	const value = String(id || "");
	if (value.length <= 16) return value;
	return `${value.slice(0, 8)}…${value.slice(-4)}`;
}

function summaryText(runs) {
	if (!runs.length) return tr("0 次派出", "No runs");
	const counts = new Map();
	for (const run of runs) counts.set(run.state, (counts.get(run.state) || 0) + 1);
	const parts = [`${runs.length}${tr(" 次派出", runs.length === 1 ? " run" : " runs")}`];
	for (const state of KNOWN_STATES) {
		const count = counts.get(state) || 0;
		if (count > 0) parts.push(`${count} ${statusLabel(state)}`);
	}
	return parts.join(" · ");
}

function runState(run) {
	return KNOWN_STATES.includes(run.state) ? run.state : "unknown";
}

export class SubagentPanel extends PluginElement {
	setLocale(locale) {
		language = locale;
		this.requestUpdate();
	}

	static overlay = true;

	static properties = {
		sessionId: { state: true },
		data: { state: true },
		error: { state: true },
		loading: { state: true },
		loadedAt: { state: true },
		dialogOpen: { state: true },
	};

	static styles = css`
		:host {
			display: block;
			height: 100%;
			color: inherit;
			font: 12px/1.45 -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
		}
		.dock {
			display: flex;
			align-items: center;
			height: 100%;
		}
		.dock-button {
			display: inline-flex;
			align-items: center;
			gap: 6px;
			height: 26px;
			padding: 0 10px;
			border: 1px solid var(--border);
			border-radius: 7px;
			background: transparent;
			color: var(--text-muted);
			font: inherit;
			font-size: 12px;
			cursor: pointer;
		}
		.dock-button:hover { background: var(--surface-muted); color: var(--text); }
		.dock-button[aria-expanded="true"] { border-color: var(--accent); background: var(--accent-soft); color: var(--accent-strong); }
		.dock-dot {
			width: 7px;
			height: 7px;
			border-radius: 50%;
			background: var(--text-muted, #7a828d);
		}
		.dock-dot.running { background: var(--accent, #4d6bfe); animation: pulse 1.2s ease-in-out infinite; }
		.dock-badge {
			min-width: 16px;
			height: 16px;
			padding: 0 5px;
			border-radius: 999px;
			background: rgba(127, 127, 127, .14);
			color: var(--text-muted, #7a828d);
			font-size: 10px;
			line-height: 16px;
			text-align: center;
		}
		.dock-badge.running { background: var(--accent-soft, #eef3ff); color: var(--accent-strong, #2f4bd8); }
		@keyframes pulse { 0%, 100% { opacity: 1; } 50% { opacity: .35; } }

		.subagent-dialog {
			width: min(720px, calc(100vw - 40px));
			max-height: min(640px, calc(100vh - 80px));
			padding: 0;
			border: 1px solid var(--border);
			border-radius: 16px;
			background: var(--surface);
			color: var(--text);
			box-shadow: 0 24px 70px rgba(0, 0, 0, .32);
			overflow: hidden;
		}
		.subagent-dialog::backdrop { background: rgba(15, 17, 21, .42); backdrop-filter: blur(3px); }
		.panel {
			display: flex;
			flex-direction: column;
			max-height: inherit;
		}
		.head {
			position: sticky;
			top: 0;
			z-index: 1;
			display: flex;
			align-items: center;
			gap: 8px;
			padding: 10px 14px;
			border-bottom: 1px solid var(--border);
			background: var(--surface);
		}
		.title { font-size: 13px; font-weight: 600; }
		.summary { color: var(--text-muted); }
		.spacer { flex: 1; }
		.updated { color: var(--text-muted); font-size: 11px; }
		button {
			font: inherit;
			color: var(--text-muted);
			background: transparent;
			border: 1px solid var(--border);
			border-radius: 7px;
			padding: 2px 8px;
			cursor: pointer;
		}
		button:hover:not(:disabled) { background: var(--surface-muted); color: var(--text); }
		button:disabled { opacity: .5; cursor: default; }
		.close-button { margin-left: 2px; padding: 2px 7px; font-size: 15px; line-height: 1.2; }
		.error {
			margin: 10px 14px 0;
			padding: 6px 8px;
			border: 1px solid color-mix(in srgb, var(--danger) 35%, transparent);
			border-radius: 8px;
			background: var(--danger-surface);
			color: var(--danger);
			white-space: pre-wrap;
		}
		.list {
			display: flex;
			flex-direction: column;
			gap: 8px;
			padding: 10px 14px 14px;
			overflow: auto;
			min-height: 0;
		}
		.empty {
			padding: 14px 2px;
			color: var(--text-muted, #7a828d);
		}
		.run {
			display: grid;
			grid-template-columns: 10px minmax(0, 1fr) auto;
			gap: 8px;
			align-items: start;
			padding: 8px 10px;
			border: 1px solid var(--border);
			border-radius: 8px;
			background: var(--surface-muted);
		}
		.run-dot {
			width: 8px;
			height: 8px;
			margin-top: 4px;
			border-radius: 50%;
			background: var(--text-muted);
		}
		.run.st-running .run-dot { background: var(--accent); animation: pulse 1.2s ease-in-out infinite; }
		.run.st-completed .run-dot { background: var(--success); }
		.run.st-failed .run-dot { background: var(--danger); }
		.run.st-cancelled .run-dot { background: var(--text-muted); }
		.run-main { min-width: 0; }
		.run-head {
			display: flex;
			align-items: baseline;
			gap: 6px;
			min-width: 0;
		}
		.run-title {
			overflow: hidden;
			color: var(--text, #1f2329);
			font-size: 12px;
			font-weight: 550;
			text-overflow: ellipsis;
			white-space: nowrap;
		}
		.run-state {
			flex: none;
			color: var(--text-muted, #7a828d);
			font-size: 10px;
		}
		.run.st-running .run-state { color: var(--accent-strong, #2f4bd8); }
		.run.st-failed .run-state { color: var(--danger, #b42318); }
		.run-meta {
			margin-top: 2px;
			color: var(--text-muted, #7a828d);
			font-size: 11px;
			line-height: 1.5;
		}
		.run-error {
			margin-top: 3px;
			color: var(--danger, #b42318);
			font-size: 11px;
			line-height: 1.5;
			white-space: pre-wrap;
			overflow-wrap: anywhere;
		}
		.run-id {
			align-self: center;
			color: var(--text-muted, #7a828d);
			font-size: 10px;
			font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
			white-space: nowrap;
		}
	`;

	#loadingPromise = null;
	#pending = false;
	#loadSeq = 0;
	#refreshTimer = 0;
	#tickTimer = 0;

	#onSessionChanged = (event) => this.applySession(event?.detail?.session_id);

	#onChildSummary = ({ detail }) => {
		if (!this.dialog?.open || detail?.parent_session_id !== this.sessionId) return;
		const runs = this.runs();
		const row = runs.find(run => run.child_session_id === detail.session_id);
		if (!row) return;
		Object.assign(row, { title: detail.title, fact_count: detail.fact_count, message_count: detail.message_count });
		this.requestUpdate();
	};

	#onTurnSettled = (event) => {
		const sessionId = String(event?.detail?.session_id || "");
		if (sessionId && sessionId !== this.sessionId) return;
		if (this.runs().some(run => run.state === "running")) this.schedule(0);
	};

	// Saving plugin settings (for example max_depth) does not mutate finished
	// runs, but reloading while the dialog is visible keeps the panel honest.
	#onSettingsSaved = () => {
		if (this.dialogOpen) this.schedule(0);
	};

	#onDialogClose = () => {
		this.dialogOpen = false;
		this.stopTicking();
	};

	constructor() {
		super();
		this.sessionId = "";
		this.data = null;
		this.error = "";
		this.loading = false;
		this.loadedAt = 0;
		this.dialogOpen = false;
	}

	get dialog() {
		return this.renderRoot?.querySelector("dialog") ?? null;
	}

	connectedCallback() {
		super.connectedCallback();
		globalThis.addEventListener?.(ACTIVE_SESSION_EVENT, this.#onSessionChanged);
		globalThis.addEventListener?.(CHILD_SUMMARY_EVENT, this.#onChildSummary);
		globalThis.addEventListener?.(TURN_SETTLED_EVENT, this.#onTurnSettled);
		globalThis.addEventListener?.(SETTINGS_SAVED_EVENT, this.#onSettingsSaved);
		this.requestActiveSession();
		if (!this.loading) void this.load();
	}

	disconnectedCallback() {
		globalThis.removeEventListener?.(ACTIVE_SESSION_EVENT, this.#onSessionChanged);
		globalThis.removeEventListener?.(CHILD_SUMMARY_EVENT, this.#onChildSummary);
		globalThis.removeEventListener?.(TURN_SETTLED_EVENT, this.#onTurnSettled);
		globalThis.removeEventListener?.(SETTINGS_SAVED_EVENT, this.#onSettingsSaved);
		clearTimeout(this.#refreshTimer);
		this.#refreshTimer = 0;
		this.stopTicking();
		super.disconnectedCallback();
	}

	updated() {
		this.syncTicking();
	}

	openDialog() {
		const dialog = this.dialog;
		if (!dialog) return;
		this.dialogOpen = true;
		if (!dialog.open) dialog.showModal();
		this.syncTicking();
		void this.load();
	}

	closeDialog() {
		this.dialog?.close();
	}

	requestActiveSession() {
		try {
			globalThis.dispatchEvent?.(new CustomEvent(ACTIVE_SESSION_REQUEST));
		} catch {
			// Session UI may not be mounted yet; its next change notification wins.
		}
	}

	applySession(value) {
		const next = String(value || "");
		if (next === this.sessionId) return;
		this.sessionId = next;
		this.data = null;
		this.error = "";
		this.#loadSeq += 1;
		clearTimeout(this.#refreshTimer);
		this.#refreshTimer = 0;
		this.stopTicking();
		void this.load();
	}

	schedule(delay = 150) {
		if (this.#refreshTimer) return;
		this.#refreshTimer = setTimeout(() => {
			this.#refreshTimer = 0;
			void this.load();
		}, delay);
	}

	setData(state) {
		if (!state) return;
		const sessionId = String(state.session_id || "");
		if (sessionId && sessionId !== this.sessionId) return;
		this.schedule();
	}

	runCommand(command) {
		if (command === "refresh" || command === "subagent.refresh") void this.load();
	}

	resync() {
		return this.load();
	}

	async load() {
		if (!this.isConnected) return undefined;
		if (this.loading) {
			this.#pending = true;
			return this.#loadingPromise;
		}
		if (!this.sessionId) {
			this.data = { session_id: "", runs: [] };
			this.error = "";
			return undefined;
		}
		const seq = ++this.#loadSeq;
		const sessionId = this.sessionId;
		const bridge = this.bridge;
		this.loading = true;
		this.#loadingPromise = Promise.resolve()
			.then(() => {
				if (!bridge || typeof bridge.call !== "function") {
					throw new Error("Lite Harness bridge is unavailable");
				}
				return bridge.call("subagent", "runs", { session_id: sessionId, summary_only: !this.dialog?.open });
			})
			.then((payload) => {
				if (seq !== this.#loadSeq) return;
				this.data = payload && typeof payload === "object"
					? payload
					: { session_id: sessionId, runs: [] };
				this.error = "";
				this.loadedAt = Date.now();
			})
			.catch((error) => {
				if (seq !== this.#loadSeq) return;
				this.error = errorMessage(error);
			})
			.finally(() => {
				this.loading = false;
				if (this.#pending) {
					this.#pending = false;
					void this.load();
				}
			});
		return this.#loadingPromise;
	}

	runs() {
		const runs = Array.isArray(this.data?.runs) ? this.data.runs : [];
		return runs.filter((run) => run && typeof run === "object");
	}

	syncTicking() {
		const running = this.runs().some((run) => run.state === "running");
		if (running && this.dialog?.open) {
			if (!this.#tickTimer) {
				// Re-render once per second: running rows compute their elapsed
				// time from started_ts during render.
				this.#tickTimer = setInterval(() => this.requestUpdate(), TICK_INTERVAL_MS);
			}
			return;
		}
		this.stopTicking();
	}

	stopTicking() {
		if (!this.#tickTimer) return;
		clearInterval(this.#tickTimer);
		this.#tickTimer = 0;
	}

	#runMeta(run, state) {
		const now = Date.now();
		const chips = [];
		const depth = Number(run.delegation_depth) || 0;
		if (depth > 0) chips.push(`${tr("深度 ", "Depth ")}${depth}`);
		if (state === "running") {
			const started = Number(run.started_ts) || now;
			chips.push(`${tr("已运行 ", "Running for ")}${formatDuration(now - started)}`);
		} else if (Number(run.duration_ms) > 0) {
			chips.push(`${tr("耗时 ", "Duration ")}${formatDuration(run.duration_ms)}`);
		}
		if (Number(run.turn_count) > 0) chips.push(`${run.turn_count}${tr(" 轮", run.turn_count === 1 ? " turn" : " turns")}`);
		if (Number(run.message_count) > 0) chips.push(`${run.message_count}${tr(" 条消息", run.message_count === 1 ? " message" : " messages")}`);
		return chips.join(" · ");
	}

	#renderRun(run) {
		const state = runState(run);
		const title = displayTitle(run);
		const meta = this.#runMeta(run, state);
		return html`
			<div class="run st-${state}" title=${title}>
				<span class="run-dot"></span>
				<div class="run-main">
					<div class="run-head">
						<span class="run-title">${title}</span>
						<span class="run-state">${statusLabel(state)}</span>
					</div>
					${meta ? html`<div class="run-meta">${meta}</div>` : null}
					${run.error ? html`<div class="run-error">${String(run.error)}</div>` : null}
				</div>
				<code class="run-id" title=${String(run.child_session_id || "")}>${shortId(run.child_session_id)}</code>
			</div>
		`;
	}

	#renderList(runs) {
		const waiting = this.loading && !this.data;
		return html`
			${when(!this.sessionId, () => html`
				<div class="empty">${tr("选择一个会话后，这里会显示它派出的子代理。", "Select a session to see its subagents.")}</div>
			`)}
			${when(this.sessionId && waiting, () => html`
				<div class="empty">${tr("加载中…", "Loading…")}</div>
			`)}
			${when(this.sessionId && !waiting && runs.length === 0, () => html`
				<div class="empty">${tr("当前会话还没有派出子代理。", "No subagents have run in this session yet.")}</div>
			`)}
			${when(runs.length > 0, () => repeat(
				runs,
				(run) => run.child_session_id,
				(run) => this.#renderRun(run),
			))}
		`;
	}

	render() {
		const runs = this.runs();
		const summary = summaryText(runs);
		const running = runs.some((run) => run.state === "running");
		const updated = this.loadedAt ? `${tr("更新于 ", "Updated ")}${new Date(this.loadedAt).toLocaleTimeString()}` : "";
		return html`
			<div class="dock">
				<button
					type="button"
					class="dock-button"
					aria-haspopup="dialog"
					aria-expanded=${this.dialogOpen ? "true" : "false"}
					title=${this.sessionId ? summary : tr("选择一个会话后查看子代理", "Select a session to see its subagents")}
					@click=${() => this.openDialog()}
				>
					<span class=${classMap({ "dock-dot": true, running })}></span>
					<span>${tr("子代理", "Subagents")}</span>
					<span class=${classMap({ "dock-badge": true, running })} ?hidden=${runs.length === 0}>${String(runs.length)}</span>
				</button>
			</div>
			<dialog class="subagent-dialog" aria-label=${tr("子代理", "Subagents")} @close=${this.#onDialogClose}>
				<section class="panel">
					<header class="head">
						<span class="title">${tr("子代理", "Subagents")}</span>
						<span class="summary">${summary}</span>
						<span class="spacer"></span>
						<span class="updated">${updated}</span>
						<button type="button" ?disabled=${this.loading} @click=${() => void this.load()}>${tr("刷新", "Refresh")}</button>
						<button type="button" class="close-button" aria-label=${tr("关闭", "Close")} @click=${() => this.closeDialog()}>×</button>
					</header>
					<div class="error" ?hidden=${!this.error}>${this.error}</div>
					<div class="list">${this.#renderList(runs)}</div>
				</section>
			</dialog>
		`;
	}
}

customElements.define("subagent-panel", SubagentPanel);
