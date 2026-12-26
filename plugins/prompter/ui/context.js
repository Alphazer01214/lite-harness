import { tr, useLocale } from "./i18n.js";
// Keep the last assembly and the next editable projection separate.
import "./editor.js";
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat, when, classMap } from "/platform/ui/lit.js";
import { errorMessage, stringify } from "./client.js";
import { panelStyles } from "./styles.js";

const CONTEXT_CSS = css`
:host {
	display: block;
	height: 100%;
	min-height: 0;
	overflow: hidden;
	color: inherit;
	font: 12px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
}
.panel {
	display: flex;
	flex-direction: column;
	height: 100%;
	min-height: 0;
	padding: 0;
	gap: 0;
}
prompter-editor { flex: 1; min-height: 0; }
[hidden] { display: none !important; }
.head {
	flex: none;
	display: flex;
	flex-direction: column;
	gap: 7px;
	padding: 10px 12px 8px;
	border-bottom: 1px solid var(--border, #e5e8ec);
}
.head-line {
	display: flex;
	align-items: center;
	gap: 6px;
	min-width: 0;
}
.title { font-size: 13px; font-weight: 600; }
.head-line .spacer { flex: 1; }
.head-line .updated {
	color: var(--text-muted, #7a828d);
	font-size: 10px;
	white-space: nowrap;
}
.head-line button {
	flex: none;
	width: 24px;
	height: 24px;
	padding: 0;
	border-radius: 6px;
	font-size: 13px;
	line-height: 1;
}
.ctx-meta {
	display: flex;
	align-items: center;
	gap: 6px;
	min-width: 0;
	color: var(--text-muted, #7a828d);
	font-size: 10px;
}
.ctx-meta span {
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
}
.ctx-meta .ctx-model { flex: 0 1 auto; }
.ctx-meta .ctx-dot { opacity: .45; }
.ctx-usage { position: relative; width: 100%; }
.ctx-trigger {
	display: flex; flex-direction: column; gap: 5px; width: 100%; padding: 2px 0;
	color: inherit; font: inherit; background: none; border: 0; cursor: help;
}
.ctx-trigger:focus-visible { outline: 2px solid var(--la-ring); outline-offset: 3px; }
.ctx-details {
	display: none; position: absolute; inset: 100% 0 auto; z-index: 10;
	padding: 12px; background: var(--la-panel); border: 1px solid var(--la-border);
	box-shadow: var(--la-shadow); border-radius: 10px; font-size: 12px;
	line-height: 1.65; overflow-wrap: anywhere;
}
.ctx-usage[data-open] .ctx-details { display: block; }
.ctx-session-usage .pair { display: flex; justify-content: space-between; gap: 6px; flex-wrap: wrap; }
.ctx-session-usage .pair > span { color: var(--la-muted); }
.ctx-usage-line {
	display: flex;
	align-items: baseline;
	gap: 5px;
	font-size: 11px;
}
.ctx-usage-line strong { font-size: 14px; font-weight: 600; }
.ctx-usage-line .muted { color: var(--text-muted, #7a828d); }
.ctx-usage-line .ctx-percent {
	margin-left: auto;
	color: var(--accent-strong, #2f4bd8);
	font-size: 11px;
	font-weight: 600;
}
.ctx-progress {
	height: 4px;
	border-radius: 999px;
	background: rgba(127, 127, 127, .18);
	overflow: hidden;
}
.ctx-progress-fill {
	display: block;
	height: 100%;
	border-radius: inherit;
	background: var(--accent, #4d6bfe);
	opacity: .75;
}
.ctx-session-usage {
	border-top: 1px solid var(--border, #e5e8ec);
	margin-top: 3px;
	padding-top: 6px;
	font-size: 11px;
	font-variant-numeric: tabular-nums;
}
.ctx-usage-meta {
	color: var(--text-muted, #7a828d);
	font-size: 10px;
}
.tabs {
	flex: none;
	display: flex;
	gap: 2px;
	padding: 5px 8px;
	border-bottom: 1px solid var(--border, #e5e8ec);
	overflow-x: auto;
}
.tab {
	display: inline-flex;
	align-items: center;
	gap: 4px;
	flex: none;
	padding: 3px 8px;
	border: 0;
	border-radius: 6px;
	background: transparent;
	color: var(--text-muted, #7a828d);
	font: inherit;
	font-size: 11px;
	cursor: pointer;
	white-space: nowrap;
}
.tab:hover { background: var(--surface-muted, #eef1f4); color: var(--text, #1f2329); }
.tab.active {
	background: var(--accent-soft, #eef3ff);
	color: var(--accent-strong, #2f4bd8);
	font-weight: 600;
}
.tab .count {
	min-width: 14px;
	padding: 0 4px;
	border-radius: 999px;
	background: rgba(127, 127, 127, .12);
	font-size: 10px;
	line-height: 14px;
	text-align: center;
	font-weight: 400;
}
.scroll {
	flex: 1 1 auto;
	min-height: 0;
	overflow: auto;
}
.ctx-body {
	display: flex;
	flex-direction: column;
	gap: 6px;
	padding: 8px 10px 14px;
}
.ctx-empty {
	padding: 28px 18px;
	color: var(--text-muted, #7a828d);
	font-size: 11px;
	line-height: 1.6;
	text-align: center;
}
.error { margin: 8px 10px 0; }

.msg {
	border: 1px solid var(--border, #e5e8ec);
	border-radius: 7px;
	background: var(--surface, #fff);
	overflow: hidden;
}
.msg-head {
	display: flex;
	align-items: center;
	gap: 6px;
	width: 100%;
	padding: 6px 8px;
	border: 0;
	border-radius: 0;
	background: transparent;
	color: inherit;
	font: inherit;
	text-align: left;
	cursor: pointer;
}
.msg-head:hover { background: var(--surface-muted, #eef1f4); }
.role {
	flex: none;
	padding: 1px 5px;
	border-radius: 4px;
	background: rgba(127, 127, 127, .12);
	font-size: 10px;
	font-weight: 600;
	letter-spacing: .02em;
	opacity: .9;
}
.role-system { color: var(--text-muted); }
.role-user { color: var(--accent-strong, #2f4bd8); background: var(--accent-soft, #eef3ff); }
.role-assistant { color: var(--success); background: color-mix(in srgb, var(--success) 12%, transparent); }
.role-tool { color: var(--warning); background: var(--warning-surface); }
.msg-seq {
	flex: none;
	color: var(--text-muted, #7a828d);
	font: 10px/1.4 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
	opacity: .65;
}
.msg-preview {
	flex: 1 1 auto;
	min-width: 0;
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
	color: var(--text-muted, #7a828d);
	font-size: 11px;
}
.chevron {
	flex: none;
	color: var(--text-muted, #7a828d);
	font-size: 12px;
	line-height: 1;
	transition: transform .15s ease;
}
.msg.open .chevron { transform: rotate(90deg); }
.msg-body {
	display: flex;
	flex-direction: column;
	gap: 6px;
	padding: 8px;
	border-top: 1px solid var(--border, #e5e8ec);
}
.msg-body[hidden] { display: none; }
.msg-text {
	margin: 0;
	padding: 8px;
	max-height: 320px;
	overflow: auto;
	border-radius: 6px;
	background: var(--surface-muted, #eef1f4);
	font: 11px/1.55 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
	white-space: pre-wrap;
	overflow-wrap: anywhere;
}
.msg-note {
	display: flex;
	flex-wrap: wrap;
	gap: 4px;
	color: var(--text-muted, #7a828d);
	font-size: 10px;
}
.msg-sub summary {
	cursor: pointer;
	color: var(--text-muted, #7a828d);
	font-size: 11px;
}
.msg-sub pre {
	margin: 6px 0 0;
	padding: 6px;
	max-height: 200px;
	overflow: auto;
	border-radius: 5px;
	background: var(--surface-muted, #eef1f4);
	font-size: 10px;
	white-space: pre-wrap;
	overflow-wrap: anywhere;
}
.msg-more {
	display: flex;
	justify-content: center;
	padding: 2px 0;
}
.msg-more button { font-size: 11px; }

.ctx-tool {
	border: 1px solid var(--border, #e5e8ec);
	border-radius: 7px;
	background: var(--surface, #fff);
	overflow: hidden;
}
.ctx-tool summary {
	display: flex;
	align-items: baseline;
	gap: 6px;
	padding: 6px 8px;
	list-style: none;
	cursor: pointer;
}
.ctx-tool summary::-webkit-details-marker { display: none; }
.ctx-tool-name {
	flex: none;
	font-size: 11px;
	font-weight: 600;
}
.ctx-tool-desc {
	flex: 1 1 auto;
	min-width: 0;
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
	color: var(--text-muted, #7a828d);
	font-size: 11px;
}
.ctx-tool pre {
	margin: 0;
	padding: 8px;
	max-height: 240px;
	overflow: auto;
	border-top: 1px solid var(--border, #e5e8ec);
	background: var(--surface-muted, #eef1f4);
	font-size: 10px;
	white-space: pre-wrap;
	overflow-wrap: anywhere;
}

.ctx-snapshot {
	display: grid;
	grid-template-columns: auto minmax(0, 1fr);
	gap: 6px 10px;
	margin: 0;
	padding: 8px;
	border: 1px solid var(--border, #e5e8ec);
	border-radius: 7px;
	background: var(--surface, #fff);
	font-size: 11px;
}
.ctx-snapshot dt { color: var(--text-muted, #7a828d); white-space: nowrap; }
.ctx-snapshot dd {
	margin: 0;
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
	font: 10px/1.5 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}
.ctx-snapshot dd.wrap {
	white-space: normal;
	overflow-wrap: anywhere;
}
`;

function formatCompact(value) {
	const number = Number(value) || 0;
	if (number < 1000) return String(number);
	if (number < 1_000_000) {
		const scaled = number / 1000;
		return `${scaled >= 100 ? scaled.toFixed(0) : scaled.toFixed(1)}k`;
	}
	return `${(number / 1_000_000).toFixed(1)}M`;
}

function shortId(value) {
	const text = String(value || "");
	if (!text) return "—";
	if (text.length <= 14) return text;
	return `${text.slice(0, 6)}…${text.slice(-4)}`;
}

function shortHash(value) {
	const text = String(value || "");
	if (!text) return "—";
	if (text.length <= 12) return text;
	return `${text.slice(0, 10)}…`;
}

function clockTime(value) {
	if (!value) return "";
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return String(value);
	return date.toLocaleTimeString([], { hour12: false });
}

function oneLine(value, limit = 180) {
	const text = String(value ?? "").replace(/\s+/g, " ").trim();
	if (!text) return "";
	return text.length > limit ? `${text.slice(0, limit)}…` : text;
}

function sourceLabel(source) {
	if (source === "live") return tr("实时", "Live");
	if (source === "derived") return tr("推导", "Derived");
	return tr("无", "None");
}

function messagePreview(message) {
	const text = String(message?.text || "").trim();
	if (text) return text;
	if (Array.isArray(message?.tool_calls) && message.tool_calls.length > 0) {
		return `${message.tool_calls.length}${tr(" 个工具调用", " tool calls")}`;
	}
	if (message?.reasoning) return tr("思考过程", "Reasoning");
	return tr("(空)", "(empty)");
}

export class PrompterContext extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		this.renderRoot?.querySelector("prompter-editor")?.requestUpdate();
		this.requestUpdate();
	}

	static tabTitle = "上下文";
	static tabOrder = 20;

	static properties = {
		data: { state: true },
		error: { state: true },
		loading: { state: true },
		sessionId: { state: true },
		model: { state: true },
		workspace: { state: true },
		section: { state: true },
		expanded: { state: true },
		messageWindow: { state: true },
	};

	static styles = [panelStyles, CONTEXT_CSS];

	#onTabShow = () => this.resync();
	#onSessionChanged = (event) => {
		this.model = event.detail?.model || "";
		this.workspace = event.detail?.workspace || "";
		this.applySession(event?.detail?.session_id);
	};
	#onTurnSettled = (event) => {
		if (this.hidden) return;
		const sessionId = String(event?.detail?.session_id || "");
		if (sessionId && sessionId !== this.sessionId) return;
		this.resync();
	};

	constructor() {
		super();
		this.data = null;
		this.error = "";
		this.loading = false;
		this.loadingPromise = null;
		this.pending = false;
		this.refreshTimer = 0;
		this.sessionId = "";
		this.loadSeq = 0;
		this.section = "edit";
		this.expanded = new Set();
		this.messageWindow = 40;
		this.state = null;
	}

	connectedCallback() {
		super.connectedCallback();
		this.addEventListener("liteharness:tab-show", this.#onTabShow);
		globalThis.addEventListener?.("liteharness:session-changed", this.#onSessionChanged);
		globalThis.addEventListener?.("liteharness:turn-settled", this.#onTurnSettled);
		this.requestActiveSession();
		if (!this.loading && !this.sessionId) this.resync();
	}

	disconnectedCallback() {
		this.removeEventListener("liteharness:tab-show", this.#onTabShow);
		globalThis.removeEventListener?.("liteharness:session-changed", this.#onSessionChanged);
		globalThis.removeEventListener?.("liteharness:turn-settled", this.#onTurnSettled);
		clearTimeout(this.refreshTimer);
		super.disconnectedCallback();
	}

	// 跨面板共享的“当前活动会话”信号由 Session UI 广播；晚挂载的组件通过
	// session-request 主动查询一次，避免依赖挂载顺序。
	requestActiveSession() {
		try {
			globalThis.dispatchEvent?.(new CustomEvent("liteharness:session-request"));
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
		this.#usageOpen = false;
		this.expanded = new Set();
		this.messageWindow = 40;
		this.loadSeq += 1;
		clearTimeout(this.refreshTimer);
		// 快速切换时优先加载聊天记录，只请求最终停留的会话。
		if (!this.hidden) this.refreshTimer = setTimeout(() => this.resync(), 200);
	}

	async resync() {
		clearTimeout(this.refreshTimer);
		if (!this.isConnected || this.hidden) return undefined;
		this.renderRoot?.querySelector("prompter-editor")?.refresh();
		if (this.loading) {
			this.pending = true;
			return this.loadingPromise;
		}
		const seq = ++this.loadSeq;
		const sessionId = this.sessionId;
		this.loading = true;
		this.loadingPromise = this.load(sessionId)
			.then((data) => {
				if (seq !== this.loadSeq) return;
				if (this.data?.assembled_at !== data?.assembled_at) this.expanded = new Set([...this.expanded].filter(Number.isInteger));
				this.data = data;
				this.error = "";
			})
			.catch((error) => {
				if (seq !== this.loadSeq) return;
				this.error = errorMessage(error);
			})
			.finally(() => {
				this.loading = false;
				if (this.pending) {
					this.pending = false;
					this.resync();
				}
			});
		return this.loadingPromise;
	}

	async load(sessionId = this.sessionId) {
		if (!sessionId) return { source: "none", messages: [], tools: [] };
		return this.call("context.get", { session_id: sessionId });
	}

	// The platform bridge dispatches through Lit context and falls back to
	// globalThis.LiteHarness, so capability/method names stay identical to the
	// pre-Lit component.
	async call(method, payload = {}) {
		if (!this.bridge || typeof this.bridge.call !== "function") {
			throw new Error("Lite Harness bridge is unavailable");
		}
		return this.bridge.call("prompter", method, payload ?? {});
	}

	setData(state) {
		if (!state || this.hidden) return;
		const sessionId = String(state.session_id || "");
		if (sessionId && sessionId !== this.sessionId) return;
		this.state = state;
		clearTimeout(this.refreshTimer);
		this.refreshTimer = setTimeout(() => this.resync(), 250);
	}

	runCommand(command) {
		if (command === "refresh" || command === "context.refresh") {
			this.resync();
		}
	}

	#selectSection(value) {
		if (this.section === value) return;
		this.section = value;
	}

	#showEarlier() {
		this.messageWindow += 40;
	}

	#toggleMessage(seq) {
		const next = !this.expanded.has(seq);
		const expanded = new Set(this.expanded);
		if (next) expanded.add(seq);
		else expanded.delete(seq);
		this.expanded = expanded;
	}

	#tabs(data) {
		if (data?.experimental) {
			return [
				["messages", tr("上下文", "Context"), null],
				["snapshot", tr("快照", "Snapshot"), null],
				["edit", tr("自由组装（实验）", "Edit context (experimental)"), null],
				["tools", tr("工具启停（实验）", "Manage tools (experimental)"), null],
			];
		}
		return [
			["messages", tr("上下文", "Context"), null],
			["snapshot", tr("快照", "Snapshot"), null],
		]
	}

	#emptyText(data, messages, tools, hasData) {
		if (!this.sessionId) return tr("选择一个会话后，这里会显示它最近一次模型可见的上下文。", "Select a session to inspect the latest context sent to the model.");
		if (!data && !this.error) return tr("加载中…", "Loading…");
		if (!hasData) return tr("还没有模型可见的上下文。运行一轮对话后再查看。", "No context yet. Send a message to see what the model receives.");
		// if (this.section === "tools" && tools.length === 0) return "本轮没有暴露工具。";
		// if (this.section === "snapshot" && !data?.snapshot) return "本次请求没有快照。";
		// if (this.section === "messages" && messages.length === 0) return "模型可见消息为空。";
		return "";
	}

	#renderMeta(data, source) {
		const hasMeta = Boolean(data) && source !== "none";
		const parts = [];
		if (hasMeta) {
			if (data.session_id) parts.push(["ctx-session", shortId(data.session_id)]);
			if (data.model) parts.push(["ctx-model", data.model]);
		}
		const title = hasMeta
			? `session ${data.session_id || "—"}${data.turn_id ? ` · turn ${data.turn_id}` : ""}`
			: "";
		return html`
			<div class="ctx-meta" title=${title}>
				${parts.map(([className, text], index) => html`
					${index > 0 ? html`<span class="ctx-dot">·</span>` : null}
					<span class=${className}>${text}</span>
				`)}
			</div>
		`;
	}

	#usageOpen = false;

	#showUsage(open) {
		this.#usageOpen = open;
		this.requestUpdate();
	}

	#renderUsage(usage, session) {
		if (!usage) return null;
		const prompt = Number(usage.prompt_tokens) || 0;
		const completion = Number(usage.completion_tokens) || 0;
		const total = Number(usage.total_tokens) || 0;
		const contextWindow = Number(usage.context_window) || 0;
		const percent = Number(usage.percent) || 0;
		const messages = Number(usage.message_count) || 0;
		const tools = Number(usage.tool_count) || 0;
		const meta = [`${messages}${tr(" 条消息", " messages")}`, `${tools}${tr(" 个工具", " tools")}`];
		if (completion > 0) meta.push(`${tr("输出 ", "Output: ")}${formatCompact(completion)}`);
		if (usage.cached_tokens != null) meta.push(`${tr("本次命中 ", "Cached this turn: ")}${formatCompact(usage.cached_tokens)}`);
		const showBar = contextWindow > 0 && prompt > 0;
		return html`
			<div class="ctx-usage" ?data-open=${this.#usageOpen}
				@pointerenter=${e => { if (e.pointerType === "mouse") this.#showUsage(true); }}
				@pointerleave=${e => { if (e.pointerType === "mouse") this.#showUsage(false); }}
				@focusout=${() => this.#showUsage(false)}
				@keydown=${e => { if (e.key === "Escape") { this.#showUsage(false); e.stopPropagation(); } }}>
				<button type="button" class="ctx-trigger" aria-expanded=${String(this.#usageOpen)} aria-controls="usage-details"
					@focus=${e => { if (e.target.matches(":focus-visible")) this.#showUsage(true); }}
					@click=${e => this.#showUsage(e.pointerType === "mouse" || !this.#usageOpen)}>
				<span class="ctx-usage-line">
					${total > 0 || prompt > 0
						? html`
							<strong>${formatCompact(prompt || total)}</strong>
							${contextWindow > 0
								? html`<span class="muted">/ ${formatCompact(contextWindow)} tokens</span>`
								: html`<span class="muted">prompt tokens</span>`}
							${showBar ? html`<span class="ctx-percent">${percent}%</span>` : null}
						`
						: html`<span class="muted">${tr("尚无真实用量记录", "No usage data yet")}</span>`}
				</span>
				${showBar
					? html`
						<span class="ctx-progress">
							<span class="ctx-progress-fill" style="width:${Math.min(100, Math.max(0, percent))}%"></span>
						</span>
					`
					: null}
				</button>
				<div class="ctx-details" id="usage-details">
				<div class="ctx-usage-meta">${meta.join(" · ")}</div>
				${session ? html`
					<div class="ctx-session-usage">
						<div class="pair">${tr("会话累计", "Session total")} <strong>${session.total_tokens.toLocaleString()} tokens</strong></div>
						<div class="pair"><span>${tr("请求次数", "Requests")}</span> ${session.requests}</div>
						<div class="pair"><span>${tr("输入", "Input")}</span> ${session.prompt_tokens.toLocaleString()}</div>
						<div class="pair"><span>${tr("输出", "Output")}</span> ${session.completion_tokens.toLocaleString()}</div>
						${session.cache_hit_percent == null ? tr("缓存未上报", "Cache usage unavailable") : html`
							<div class="pair"><span>${tr("缓存命中", "Cache hits")}</span> ${session.cached_tokens.toLocaleString()} / ${session.cache_prompt_tokens.toLocaleString()}</div>
							<div class="pair"><span>${tr("命中率", "Hit rate")}</span> ${session.cache_hit_percent}%</div>
							${session.cache_prompt_tokens < session.prompt_tokens ? html`<div class="ctx-usage-meta">${tr("命中率仅统计已上报缓存数据的输入", "Only inputs with reported cache usage count toward the hit rate.")}</div>` : null}
						`}
					</div>
				` : null}
				</div>
			</div>
		`;
	}

	#renderBody(data, messages, tools, hasData) {
		if (!this.sessionId || (this.loading && !data) || !hasData) return null;
		if (this.section === "messages") return html`
			${messages.length > 0 ? this.#renderMessages(messages) : null}
			${tools.length ? html`<div class="section-title">${tr("本次装配的工具", "Tools included in this request")}</div>${this.#renderTools(tools)}` : null}`;
		if (this.section === "snapshot") return data?.snapshot ? this.#renderSnapshot(data) : null;
		return null;
	}

	#renderMessages(messages) {
		const pinned = [];
		if (messages[0]?.role === "system") pinned.push(messages[0]);
		if (messages[1]?.role === "user" && String(messages[1].text || "").trim().startsWith("<runtime_context>")) {
			pinned.push(messages[1]);
		}
		const rest = messages.slice(pinned.length);
		const start = Math.max(0, rest.length - this.messageWindow);
		const shown = rest.slice(start);
		return html`
			${repeat(pinned, (message, index) => `pinned-${index}-${message?.seq || 0}`, (message) => this.#renderMessage(message))}
			${when(start > 0, () => html`
				<div class="msg-more">
					<button type="button" @click=${() => this.#showEarlier()}>${tr("显示更早的", "Show previous")} ${start} ${tr("条", "messages")}</button>
				</div>
			`)}
			${repeat(shown, (message, index) => message?.seq ? `seq-${message.seq}` : `tail-${index}`, (message) => this.#renderMessage(message))}
		`;
	}

	#renderMessage(message) {
		const seq = Number(message?.seq) || 0;
		const role = String(message?.role || "unknown");
		const key = seq || message;
		const open = this.expanded.has(key);
		const text = String(message?.text || "");
		const note = [];
		if (message?.truncated) note.push(tr("正文已截断", "Content truncated"));
		if (message?.tool_call_id) note.push(`${tr("工具调用 ", "Tool call ")}${message.tool_call_id}`);
		const toolCalls = Array.isArray(message?.tool_calls) ? message.tool_calls : [];
		const files = Array.isArray(message?.files) ? message.files : [];
		return html`
			<div class=${classMap({ msg: true, open })}>
				<button
					type="button"
					class="msg-head"
					aria-expanded=${String(open)}
					@click=${() => this.#toggleMessage(key)}
				>
					<span class=${`role role-${role.replace(/[^a-z0-9_-]/gi, "")}`}>${role}</span>
					<span class="msg-seq">${seq ? `#${seq}` : ""}</span>
					<span class="msg-preview">${oneLine(messagePreview(message))}</span>
					<span class="chevron">›</span>
				</button>
				${open ? html`<div class="msg-body">
					${text ? html`<pre class="msg-text">${text}</pre>` : null}
					${note.length ? html`<div class="msg-note">${note.join(" · ")}</div>` : null}
					${message?.reasoning
						? html`
							<details class="msg-sub">
								<summary>${tr("思考过程 ·", "Reasoning ·")} ${String(message.reasoning).length.toLocaleString()} ${tr("字符", "characters")}</summary>
								<pre>${String(message.reasoning)}</pre>
							</details>
						`
						: null}
					${toolCalls.length > 0
						? html`
							<details class="msg-sub">
								<summary>${tr("工具调用 ·", "Tool calls ·")} ${toolCalls.length}</summary>
								<pre>${stringify(toolCalls)}</pre>
							</details>
						`
						: null}
					${files.length > 0
						? html`
							<details class="msg-sub">
								<summary>${tr("文件 ·", "Files ·")} ${files.length}</summary>
								<pre>${stringify(files.map(({ data, ...file }) => data ? { ...file, omitted: true } : file))}</pre>
							</details>
						`
						: null}
				</div>` : null}
			</div>
		`;
	}

	#renderTools(tools) {
		return html`
			${repeat(tools, (tool, index) => `${tool?.name || "tool"}-${index}`, (tool) => html`
				<details class="ctx-tool">
					<summary>
						<span class="ctx-tool-name">${tool.name || "tool"}</span>
						<span class="ctx-tool-desc">${oneLine(tool.description || "")}</span>
					</summary>
					${tool.parameters ? html`<pre>${stringify(tool.parameters)}</pre>` : null}
				</details>
			`)}
		`;
	}

	#renderSnapshot(data) {
		const snapshot = data.snapshot;
		const fields = [
			["turn", shortId(data.turn_id || "—"), data.turn_id || ""],
			["surface seqs", Array.isArray(snapshot.surface_seqs) && snapshot.surface_seqs.length
				? snapshot.surface_seqs.join(", ")
				: "—", ""],
			["messages hash", shortHash(snapshot.messages_hash), snapshot.messages_hash],
			["system hash", shortHash(snapshot.system_prompt_hash), snapshot.system_prompt_hash],
			["runtime hash", shortHash(snapshot.runtime_context_hash), snapshot.runtime_context_hash],
			["tool generation", String(snapshot.tool_catalog_generation ?? "—"), ""],
			["tool names", Array.isArray(snapshot.tool_names) && snapshot.tool_names.length
				? snapshot.tool_names.join(", ")
				: "—", ""],
		];
		return html`
			<dl class="ctx-snapshot">
				${fields.map(([label, value, full]) => {
					const wrap = label === "tool names" || label === "surface seqs";
					return html`
						<dt>${label}</dt>
						<dd class=${wrap ? "wrap" : ""} title=${full && full !== value ? String(full) : ""}>${String(value)}</dd>
					`;
				})}
			</dl>
		`;
	}

	render() {
		const data = this.data;
		const source = data?.source || "none";
		const messages = Array.isArray(data?.messages) ? data.messages : [];
		const tools = Array.isArray(data?.tools) ? data.tools : [];
		const hasData = Boolean(data) && source !== "none";
		const empty = this.#emptyText(data, messages, tools, hasData);
		return html`
			<div class="panel">
				<header class="head">
					<div class="head-line">
						<span class="title">${tr("上下文", "Context")}</span>
						<span class="badge" data-kind=${source} title=${source}>${source === "live" ? tr("上次装配", "Last request") : sourceLabel(source)}</span>
						<span class="spacer"></span>
						<span class="updated">${data?.assembled_at ? clockTime(data.assembled_at) : ""}</span>
						<button
							type="button"
							title=${tr("刷新上下文", "Refresh context")}
							aria-label=${tr("刷新上下文", "Refresh context")}
							?disabled=${this.loading}
							@click=${() => this.resync()}
						>↻</button>
					</div>
					${this.#renderMeta(data, source)}
					${this.#renderUsage(data?.usage, data?.session_usage)}
				</header>
				<div class="tabs" role="tablist" aria-label=${tr("上下文分区", "Context sections")}>
					${repeat(this.#tabs(data), ([value]) => value, ([value, label, count]) => html`
						<button
							type="button"
							class=${classMap({ tab: true, active: this.section === value })}
							data-section=${value}
							role="tab"
							aria-selected=${String(this.section === value)}
							@click=${() => this.#selectSection(value)}
						>${label}${count !== null ? html`<span class="count">${count}</span>` : null}</button>
					`)}
				</div>
				<div class="error" ?hidden=${!this.error}>${this.error}</div>
				${this.sessionId ? repeat([this.sessionId], id => id, id => html`
					<prompter-editor .sessionId=${id} .model=${this.model} .section=${this.section}
						?hidden=${this.section !== "edit" && this.section !== "tools"}></prompter-editor>`) : html`
					<div class="ctx-empty">${this.workspace ? html`
						<p>${tr("可以在首次发送前设置系统提示词、消息和工具。", "Set the system prompt, messages and tools before sending your first message.")}</p>
						<button @click=${() => globalThis.dispatchEvent(new CustomEvent("liteharness:session-prepare"))}>${tr("创建会话并编辑", "Create session and edit")}</button>
					` : tr("请先选择工作区。", "Select a workspace first.")}</div>`}
				<div class="scroll" ?hidden=${!this.sessionId || this.section === "edit" || this.section === "tools"}>
					<div class="ctx-body">${this.#renderBody(data, messages, tools, hasData)}</div>
					<div class="ctx-empty" ?hidden=${!empty || Boolean(this.error)}>${empty}</div>
				</div>
			</div>
		`;
	}
}

customElements.define("prompter-context", PrompterContext);
