import { tr, useLocale } from "./i18n.js";
// 会话聊天面板（Lit 重写）：
// - 消息列表用 keyed repeat，key 取消息 seq / turn key，集合变化时只增删对应行；
// - 流式 chunk 直接改写草稿的文本节点，不触发 Lit 重渲染；
// - store 的 on("state") 只在真正影响列表的引用变化后才安排一次渲染。
import { PluginElement } from "/platform/ui/base.js";
import { html, nothing, repeat } from "/platform/ui/lit.js";
import { groupExecution, pairTools, toolStatusText, turnActivity } from "./tool-state.js";
import { el } from "./dom.js";
import { icon } from "./icons.js";
import { renderMarkdown } from "./markdown.js";
import { CHAT_STYLES } from "./styles.js";
import {
	state,
	on,
	init,
	resync as storeResync,
	refreshCurrent,
	applySessionChanges,
	sendTurn,
	stopTurn,
	pendingFollowUps,
	followUpsActive,
	queueFollowUp,
	removeFollowUp,
	pauseFollowUps,
	resumeFollowUps,
	currentTurn,
	isBusy,
	setSelectedModel,
	selectedModelForTurn,
	modelSupportsVision,
	normalizeImageAttachments,
	beginRollback,
	cancelRollback,
	forkFrom,
	clearError,
	reportError,
	workspaceLabel,
	newChat,
	activateTab,
	closeIdleTabs,
	tabRunning,
	closeTab,
	tabTitle,
	friendlyErrorMessage,
	loadEarlierMessages,
} from "./store.js";

const DRAFT_STORAGE_KEY = "liteharness.session.drafts.v1";

function readDraftStore() {
	try {
		const raw = globalThis.sessionStorage?.getItem(DRAFT_STORAGE_KEY);
		const parsed = raw ? JSON.parse(raw) : {};
		return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : {};
	} catch {
		return {};
	}
}

function writeDraftStore(drafts) {
	try {
		const data = {};
		for (const [key, value] of drafts) {
			if (typeof value === "string" && value) data[key] = value;
		}
		globalThis.sessionStorage?.setItem(DRAFT_STORAGE_KEY, JSON.stringify(data));
	} catch {
		// 存储不可用时退化为仅内存草稿。
	}
}

function shouldRenderTurn(turn, messages) {
	if (!turn) return false;
	if (turn.status !== "done") return true;
	const text = String(turn.assistantText || "").trim();
	const reasoning = String(turn.assistantReasoning || "").trim();
	if (!text && !reasoning) return true;
	return !messages.some((message) =>
		message?.role === "assistant"
		&& String(message.text || "").trim() === text
		&& String(message.reasoning || "").trim() === reasoning);
}

function factMeta(fact) {
	let meta = fact?.meta;
	if (typeof meta === "string") {
		try {
			meta = JSON.parse(meta);
		} catch {
			meta = null;
		}
	}
	return meta && typeof meta === "object" ? meta : {};
}

function turnEndStatus(fact) {
	if (fact?.type !== "turn_end") return "";
	const status = String(factMeta(fact).status || "");
	return status === "error" || status === "cancelled" ? status : "";
}

function messageTurnID(message) {
	const meta = message?.meta;
	if (!meta) return "";
	if (typeof meta === "object") return String(meta.turn_id || meta.turnId || "");
	try {
		const parsed = JSON.parse(meta) || {};
		return String(parsed.turn_id || parsed.turnId || "");
	} catch {
		return "";
	}
}

// turnStartSeq 找到当前 turn 的 turn_start fact seq。pending 回显要插在
// 本轮输出的开头，而不是所有工具调用之后。
function turnStartSeq(turn, facts) {
	const turnId = String(turn?.turnId || "");
	if (!turnId) return 0;
	let seq = 0;
	for (const fact of Array.isArray(facts) ? facts : []) {
		if (fact?.type !== "turn_start") continue;
		if (String(factMeta(fact).turn_id || "") !== turnId) continue;
		const value = Number(fact.seq) || 0;
		if (value > seq) seq = value;
	}
	return seq;
}

// echoBeforeMessage 判断这条消息是不是本轮输出的起点。优先用 turn_start 的
// seq，其次用消息 meta 里的 turn_id，最后用本轮开始时间兜底。
function echoBeforeMessage(message, { anchorSeq, turnId, anchorTime }) {
	if (anchorSeq > 0) return (Number(message?.seq) || 0) > anchorSeq;
	if (turnId && messageTurnID(message) === turnId) return true;
	if (anchorTime > 0) return (Number(message?.timestamp) || 0) >= anchorTime;
	return false;
}

function buildTimeline(messages, facts, turn) {
	const ends = (Array.isArray(facts) ? facts : [])
		.filter((fact) => fact?.type === "turn_end")
		.sort((a, b) => Number(a.seq) - Number(b.seq));
	const ordered = [...(Array.isArray(messages) ? messages : [])]
		.sort((a, b) => Number(a.seq) - Number(b.seq));
	const { groups, paired, pending } = pairTools(ordered, turn);
	const starts = new Map();
	const durations = new Map();
	for (const fact of facts || []) {
		if (fact.type !== "turn_start" && fact.type !== "turn_end") continue;
		const id = factMeta(fact).turn_id;
		if (!id) continue;
		if (fact.type === "turn_start") starts.set(id, fact.timestamp);
		else if (starts.has(id) && fact.timestamp > starts.get(id)) durations.set(id, fact.timestamp - starts.get(id));
	}
	const items = [];
	let lastUser = "";
	let endIndex = 0;
	const flush = (beforeSeq) => {
		while (endIndex < ends.length && Number(ends[endIndex].seq) < beforeSeq) {
			const fact = ends[endIndex++];
			items.push({ kind: "turn_end", fact, status: turnEndStatus(fact), retryText: lastUser });
			lastUser = "";
		}
	};
	for (const message of ordered) {
		// 已配对到 assistant.tool_calls 的工具结果由工具卡片渲染，不再单列。
		if (paired.has(message)) {
			continue;
		}
		flush(Number(message.seq));
		if (message?.role === "assistant" && Array.isArray(message.tool_calls) && message.tool_calls.length > 0) {
			const tools = groups.get(message);
			items.push({ kind: "message", message, tools });
		} else if (message?.role === "tool") {
			items.push({ kind: "message", message, orphanTool: true });
		} else {
			items.push({ kind: "message", message });
		}
		if (message?.role === "user") lastUser = String(message.text || "");
	}
	flush(Infinity);
	return { timeline: items, pending, durations };
}

const MESSAGE_WINDOW = 80;
const TOOL_PREVIEW_LIMIT = 8 * 1024;
const REASONING_RENDER_LIMIT = 32 * 1024;
const REASONING_DOM_LIMIT = 32 * 1024;
const REASONING_HINT_AFTER_MS = 120_000;

function reasoningSummaryText(length, live = false) {
	const count = Number(length) || 0;
	const suffix = count > 0 ? ` · ${count.toLocaleString()}${tr(" 字符", " characters")}` : "";
	return `${tr("思考过程", "Reasoning")}${suffix}${live ? tr(" · 生成中", " · Generating") : ""}`;
}

// 已落库消息里的思考过程：默认折叠，首次展开时才渲染 markdown。
function reasoningBlock(reasoning, open = false) {
	const text = String(reasoning);
	const body = el("div", { class: "reasoning-body" });
	const details = el("details", { class: "reasoning", open },
		el("summary", { text: reasoningSummaryText(text.length) }),
		body,
	);
	let rendered = false;
	const ensure = () => {
		if (rendered) return;
		rendered = true;
		renderReasoningBody(body, text);
	};
	details.addEventListener("toggle", () => {
		if (details.open) ensure();
	});
	if (open) ensure();
	return details;
}

function renderReasoningBody(body, text) {
	if (text.length <= REASONING_RENDER_LIMIT) {
		body.replaceChildren(renderMarkdown(text));
		return;
	}
	body.replaceChildren(renderMarkdown(text.slice(0, REASONING_RENDER_LIMIT)));
	const omitted = text.length - REASONING_RENDER_LIMIT;
	const note = el("div", {
		class: "more-note",
		text: `${tr("已省略 ", "Omitted ")}${omitted.toLocaleString()}${tr(" 字符，共 ", " characters · Total: ")}${text.length.toLocaleString()}${tr(" 字符", " characters")}`,
	});
	const button = el("button", {
		class: "reasoning-full",
		type: "button",
		text: tr("展开全部", "Show all"),
	});
	button.addEventListener("click", () => {
		note.remove();
		button.remove();
		body.replaceChildren(renderMarkdown(text));
	});
	body.append(note, button);
}

function formatBytes(size) {
	const value = Number(size) || 0;
	if (value >= 1024 * 1024) return `${(value / (1024 * 1024)).toFixed(1)} MB`;
	if (value >= 1024) return `${Math.round(value / 1024)} KB`;
	return `${value} B`;
}

// 非 assistant/user 的消息（工具结果等）沿用旧的纯文本预览 + 展开全文。
function appendOtherBody(role, text) {
	const body = el("div", { class: "body" });
	const prefix = `${role.toUpperCase()} · `;
	if (text.length <= TOOL_PREVIEW_LIMIT) {
		body.textContent = prefix + text;
		return body;
	}
	let expanded = false;
	const content = document.createTextNode(prefix + text.slice(0, TOOL_PREVIEW_LIMIT));
	const omitted = text.length - TOOL_PREVIEW_LIMIT;
	const note = el("div", {
		class: "more-note",
		text: `${tr("已省略 ", "Omitted ")}${omitted.toLocaleString()}${tr(" 字符，共 ", " characters · Total: ")}${formatBytes(text.length)}`,
	});
	const toggle = el("button", {
		class: "load-full",
		type: "button",
		text: fullTextLabel(text.length),
		onclick: () => {
			expanded = !expanded;
			content.data = prefix + (expanded ? text : text.slice(0, TOOL_PREVIEW_LIMIT));
			note.hidden = expanded;
			toggle.textContent = expanded ? tr("收起", "Collapse") : fullTextLabel(text.length);
		},
	});
	body.append(content, note, toggle);
	return body;
}

function messageText(message) {
	const text = String(message?.text || "");
	if (text) return text;
	if (message?.files?.length) return "";
	if (message?.tool_calls?.length || message?.reasoning) return "";
	if (message?.role === "tool") return "";
	return tr("(空)", "(empty)");
}

function toolArgumentSummary(name, args) {
	if (args === null || args === undefined) return "";
	let value = args;
	if (typeof value === "string") {
		try {
			value = JSON.parse(value);
		} catch {
			return value.replace(/\s+/g, " ").trim().slice(0, 120);
		}
	}
	if (typeof value !== "object") return String(value).slice(0, 120);
	const command = value.command ?? value.cmd;
	if (command !== undefined) {
		const extra = Array.isArray(value.args) ? value.args.join(" ") : "";
		return `${command} ${extra}`.replace(/\s+/g, " ").trim().slice(0, 120);
	}
	const preferred = ["query", "pattern", "path", "file_path", "filepath", "url", "name", "code", "prompt", "task", "description"];
	for (const key of preferred) {
		if (typeof value[key] === "string" && value[key].trim()) {
			return `${key}: ${value[key].replace(/\s+/g, " ").trim().slice(0, 110)}`;
		}
	}
	for (const [key, entry] of Object.entries(value)) {
		if (typeof entry === "string" && entry.trim()) {
			return `${key}: ${entry.replace(/\s+/g, " ").trim().slice(0, 110)}`;
		}
	}
	return "";
}

function toolDuration(message, result) {
	const start = Number(message?.timestamp || 0);
	const end = Number(result?.timestamp || 0);
	if (!start || !end || end < start) return "";
	const ms = end - start;
	return ms >= 1000 ? `${(ms / 1000).toFixed(1)}${tr(" 秒", " s")}` : `${Math.round(ms)}${tr(" 毫秒", " ms")}`;
}

function toolPre(text) {
	const pre = el("pre", { class: "tool-pre" });
	pre.textContent = String(text || "");
	return pre;
}

const TOOL_RESULT_LIMIT = 8 * 1024;

function fullTextLabel(length) {
	const size = formatBytes(length);
	return tr(`展开全文（${size}）`, `Show full text (${size})`);
}

// 工具结果默认只挂前 8KB 文本，展开时再补全，长结果不会拖慢列表渲染。
function toolResultBlock(text) {
	const raw = String(text || "");
	const wrap = el("div", { class: "tool-result" });
	const pre = el("pre", { class: "tool-pre" });
	let expanded = false;
	const apply = () => {
		pre.textContent = expanded ? raw : raw.slice(0, TOOL_RESULT_LIMIT);
	};
	apply();
	wrap.append(pre);
	if (raw.length > TOOL_RESULT_LIMIT) {
		const note = el("div", {
			class: "more-note",
			text: `${tr("已省略 ", "Omitted ")}${(raw.length - TOOL_RESULT_LIMIT).toLocaleString()}${tr(" 字符，共 ", " characters · Total: ")}${formatBytes(raw.length)}`,
		});
		const toggle = el("button", {
			class: "tool-expand",
			type: "button",
			text: fullTextLabel(raw.length),
		});
		toggle.addEventListener("click", () => {
			expanded = !expanded;
			apply();
			note.hidden = expanded;
			toggle.textContent = expanded ? tr("收起", "Collapse") : fullTextLabel(raw.length);
		});
		wrap.append(note, toggle);
	}
	return wrap;
}

export class SessionChat extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		this.#rowCache.clear();
		this.#itemsCache = null;
		this.requestUpdate();
	}

	static styles = CHAT_STYLES;

	#draft = null;
	// 行模板按 key 缓存：同一个 key 且数据对象未变时复用上次的模板结果，
	// Lit 只做值比较，markdown 片段不会被反复插入。
	#rowCache = new Map();
	#itemsCache = null;
	#forceScroll = false;
	#needsBottom = false;
	#dirty = false;
	#observer = null;
	#scrollResize = null;
	#scrollFrame = 0;
	#appliedInputKey = null;
	#unboundTurn = null;
	#ui = null;

	constructor() {
		super();
		this.off = [];
		this.pinned = true;
		this.drafts = new Map(Object.entries(readDraftStore()));
		this.attachmentDrafts = new Map();
		this.inputKey = null;
		this.messageWindow = MESSAGE_WINDOW;
		this.attachments = [];
		this.hasText = false;
		this.tickTimer = 0;
		this.lastActiveTabKey = null;
		this.#ui = {
			jumpIcon: icon("arrowDown", 16),
			tabsAddIcon: icon("plus", 14),
			attachIcon: icon("plus", 14),
			sendIcon: icon("send", 16),
			stopIcon: icon("stop", 12),
			bannerX: icon("x", 12),
		};
	}

	connectedCallback() {
		super.connectedCallback();
		this.off.push(on("state", () => this.#sync()));
		this.off.push(on("chunk", (detail) => this.#onChunk(detail)));
		this.off.push(on("progress", () => this.#schedule()));
		this.settingsSaved = () => storeResync();
		window.addEventListener("liteharness:settings-saved", this.settingsSaved);
		window.addEventListener("liteharness:session-send", this.#sendFromPanel);
		this.#observer = new MutationObserver(() => this.#onVisibility());
		this.#observer.observe(this, { attributes: true, attributeFilter: ["hidden"] });
		// 切换窄屏面板、拖动侧栏和输入框增高都会改变阅读区尺寸。
		let lastWidth = 0;
		this.#scrollResize = new ResizeObserver(([entry]) => {
			const { width, height } = entry.contentRect;
			if (width !== lastWidth) {
				lastWidth = width;
				if (width) this.autosize();
			}
			if (!width || !height) return;
			if (this.pinned) this.#scrollToBottom();
			else this.#onScroll();
		});
		this.updateComplete.then(() => {
			if (this.isConnected) this.#scrollResize?.observe(this.#scrollEl());
		});
		this.addEventListener("liteharness:tab-show", this.#onVisibility);
		this.#sync();
		init();
	}

	disconnectedCallback() {
		if (this.settingsSaved) window.removeEventListener("liteharness:settings-saved", this.settingsSaved);
		this.settingsSaved = null;
		window.removeEventListener("liteharness:session-send", this.#sendFromPanel);
		this.removeEventListener("liteharness:tab-show", this.#onVisibility);
		this.#observer?.disconnect();
		this.#observer = null;
		this.#scrollResize?.disconnect();
		this.#scrollResize = null;
		cancelAnimationFrame(this.#scrollFrame);
		this.#scrollFrame = 0;
		this.#stopTick();
		for (const off of this.off) off();
		this.off = [];
		super.disconnectedCallback();
	}

	setData(batch) {
		applySessionChanges(batch);
	}

	resync() {
		return storeResync();
	}

	get textarea() {
		return this.renderRoot.querySelector("textarea");
	}

	get modelSelect() {
		return this.renderRoot.querySelector(".model-select");
	}

	// ---- 可见性 -------------------------------------------------------------

	// 宿主切换 tab 时只改 hidden / display；隐藏期间跳过渲染，激活时 flush 一次。
	#onVisibility = () => {
		if (this.hidden || !this.isConnected) return;
		if (this.#dirty) {
			this.#dirty = false;
			this.requestUpdate();
		}
	};

	// ---- store 同步 ---------------------------------------------------------

	#sync() {
		if (!this.isConnected) return;
		const key = state.sessionId || "new";
		// 新会话收到 started 时，等待期间写下的草稿也要随同一回合换绑。
		if (this.#unboundTurn && key !== "new" && this.#unboundTurn === currentTurn()) {
			this.drafts.delete("new");
			this.inputKey = key;
			this.#appliedInputKey = key;
			this.saveDraft(this.textarea?.value ?? "");
		}
		this.#unboundTurn = key === "new" ? currentTurn() : null;
		if (this.inputKey !== key) {
			if (this.inputKey !== null) {
				if (this.#appliedInputKey === this.inputKey) this.drafts.set(this.inputKey, this.textarea?.value ?? "");
				if (this.attachments.length) this.attachmentDrafts.set(this.inputKey, this.attachments);
				else this.attachmentDrafts.delete(this.inputKey);
				writeDraftStore(this.drafts);
			}
			this.inputKey = key;
			this.attachments = this.attachmentDrafts.get(key) || [];
			this.attachmentDrafts.delete(key);
			this.messageWindow = MESSAGE_WINDOW;
			this.#rowCache.clear();
			this.#itemsCache = null;
			this.#forceScroll = true;
		}
		this.#schedule();
	}

	#schedule() {
		if (!this.isConnected) return;
		if (this.hidden) {
			this.#dirty = true;
			return;
		}
		this.#needsBottom = true;
		this.requestUpdate();
	}

	// ---- 列表数据 -----------------------------------------------------------

	#items() {
		const turn = currentTurn();
		const messages = state.messages;
		const facts = state.facts;
		const key = `${state.sessionId}|${this.messageWindow}|${isBusy() ? 1 : 0}|${state.messagesHasMore ? 1 : 0}|${turn ? `${turn.key}:${turn.status}:${turn.userPersisted ? 1 : 0}:${turn.turnId || ""}:${turn.startedAt || 0}:${turn.progress?.step || 0}` : ""}`;
		const cached = this.#itemsCache;
		if (cached && cached.messages === messages && cached.facts === facts && cached.key === key) {
			return cached.result;
		}
		const { timeline, pending, durations } = buildTimeline(messages, facts, turn);
		const hidden = Math.max(0, timeline.length - this.messageWindow);
		const visible = hidden ? timeline.slice(-this.messageWindow) : timeline;
		let suppressEndSeq = null;
		if (turn && turn.sessionId === state.sessionId && (turn.status === "error" || turn.status === "stopped")) {
			const terminalItems = timeline.filter((item) => item.kind === "turn_end" && item.status);
			const latest = terminalItems[terminalItems.length - 1];
			const lastUserSeq = [...messages].reverse().find((message) => message?.role === "user")?.seq;
			if (latest && turn.userPersisted
				&& (lastUserSeq === undefined || Number(latest.fact.seq) > Number(lastUserSeq))) {
				suppressEndSeq = Number(latest.fact.seq);
			}
		}
		const items = [];
		const used = new Set();
		const push = (item, base) => {
			let itemKey = base;
			let suffix = 1;
			while (used.has(itemKey)) itemKey = `${base}#${suffix++}`;
			used.add(itemKey);
			items.push({ ...item, key: itemKey });
		};
		const userPersisted = Boolean(turn && (turn.userPersisted
			|| messages.some((message) =>
				message?.role === "user"
				&& String(message.text || "").trim() === String(turn.userText || "").trim())));
		const echo = turn && !userPersisted
			? { kind: "user-pending", turn, text: String(turn.userText || "") }
			: null;
		const anchor = {
			anchorSeq: turn ? turnStartSeq(turn, facts) : 0,
			turnId: String(turn?.turnId || ""),
			anchorTime: Number(turn?.startedAt) || 0,
		};
		let echoPlaced = false;
		const placeEcho = () => {
			if (!echo || echoPlaced) return;
			push(echo, `up:${turn.key}`);
			echoPlaced = true;
		};
		for (let index = 0; index < visible.length; index += 1) {
			const item = visible[index];
			if (item.kind === "message") {
				if (echo && !echoPlaced && echoBeforeMessage(item.message, anchor)) placeEcho();
				const seq = Number(item.message?.seq) || 0;
				push({
					kind: "message",
					message: item.message,
					turnId: messageTurnID(item.message),
					tools: item.tools,
					orphanTool: item.orphanTool,
				}, seq ? `m:${seq}` : `m:i${hidden + index}`);
				continue;
			}
			if (item.status && Number(item.fact.seq) !== suppressEndSeq) {
				const seq = Number(item.fact?.seq) || 0;
				push({
					kind: "turn_end",
					fact: item.fact,
					status: item.status,
					retryText: item.retryText,
				}, seq ? `e:${seq}` : `e:i${hidden + index}`);
			}
		}
		placeEcho();
		if (turn && shouldRenderTurn(turn, messages)) {
			push({ kind: "draft", turn }, `d:${turn.key}`);
		}
		const result = { pending, empty: messages.length === 0 && !turn, hidden, serverMore: Boolean(state.messagesHasMore), items: groupExecution(items), durations };
		this.#itemsCache = { messages, facts, key, result };
		return result;
	}

	// ---- 渲染 ---------------------------------------------------------------

	render() {
		const items = this.#items();
		return html`
			<div class="chat">
				${this.#tabsTpl()}
				${this.#headTpl()}
				${this.#bannerTpl()}
				<div class="stage">
					<div class="scroll" @scroll=${this.#onScroll}>
						<div class="column" @click=${this.#onColumnClick}>
							${state.sessionId && !state.messages.length && state.loading.messages
								? html`<div class="loading-history" role="status">${tr("正在加载会话…", "Loading conversation…")}</div>`
								: nothing}
							${items.empty ? this.#emptyTpl() : html`
								${items.hidden || items.serverMore ? this.#earlierTpl(items.hidden, items.serverMore) : nothing}
								${repeat(items.items, (item) => item.key, (item) => this.#itemTpl(item))}
							`}
						</div>
					</div>
					<button class="jump" type="button" title=${tr("回到最新", "Jump to latest")} ?hidden=${true} @click=${this.#onJump}>${this.#ui.jumpIcon}</button>
				</div>
				${this.#composerTpl()}
			</div>
		`;
	}

	#tabsTpl() {
		const tabs = Array.isArray(state.tabs) ? state.tabs : [];
		const activeKey = state.sessionId || "";
		return html`
			<div class="tabs-bar" ?hidden=${tabs.length === 0}>
				<div class="tabs-list" role="tablist" aria-label=${tr("会话标签", "Conversation tabs")}>
					${repeat(tabs, (key) => key, (key) => this.#tabTpl(key, activeKey))}
				</div>
				<button class="tab-add close-all" type="button"
					title=${tr("关闭全部标签，保留运行中的会话", "Close all tabs except running sessions")}
					aria-label=${tr("关闭全部标签", "Close all tabs")} ?disabled=${tabs.every(tabRunning)}
					@click=${() => closeIdleTabs()}>${icon("closeAll", 16)}</button>
				<button class="tab-add" type="button" title=${tr("新建会话", "New chat")} aria-label=${tr("新建会话", "New chat")} @click=${this.#onNewChat}>${this.#ui.tabsAddIcon}</button>
			</div>
		`;
	}

	#tabTpl(key, activeKey) {
		const active = key === activeKey;
		const running = tabRunning(key);
		const title = tabTitle(key);
		const extra = `${active}:${running}:${title}`;
		return this.#cachedRow(`tab:${key}`, null, extra, () => html`
			<div class="session-tab${active ? " active" : ""}${running ? " running" : ""}" data-tab-key=${key}>
				<button class="tab-select" type="button" role="tab" aria-selected=${String(active)} aria-label=${title} title=${title} @click=${() => activateTab(key)}>
					<span class="tab-label">${title}</span>
					${running ? html`<span class="tab-running" aria-hidden="true"></span>` : nothing}
				</button>
				<button
					class="tab-close"
					type="button"
					title=${running ? tr("生成中不可关闭", "Cannot close while generating") : tr("关闭标签", "Close tab")}
					aria-label=${running ? `${title}${tr(" 生成中，不能关闭", " is generating and cannot be closed")}` : `${tr("关闭 ", "Close ")}${title}`}
					?disabled=${running}
					@click=${(event) => {
						event.stopPropagation();
						closeTab(key);
					}}
				>${icon("x", 12)}</button>
			</div>
		`);
	}

	#headTpl() {
		const meta = state.meta;
		const title = String(meta?.title || "").trim() || tr("新会话", "New chat");
		const workspace = workspaceLabel(meta?.workspace || state.workspace);
		const count = state.messageCount || state.messages.length || meta?.message_count || 0;
		const metaText = state.sessionId
			? `${workspace} · ${count}${tr(" 条消息", count === 1 ? " message" : " messages")}${isBusy() ? tr(" · 生成中", " · Generating") : ""}`
			: `${tr("工作区：", "Workspace: ")}${workspace}`;
		return html`
			<div class="head">
				<div class="head-main">
					<div class="head-title">${title}</div>
					<div class="head-meta">${metaText}</div>
				</div>
			</div>
		`;
	}

	#bannerTpl() {
		return html`
			<div class="banner" ?hidden=${!state.error}>
				<span>${state.error || ""}</span>
				<button class="icon-button" type="button" title=${tr("关闭", "Close")} @click=${this.#onDismissError}>${this.#ui.bannerX}</button>
			</div>
		`;
	}

	#followUpsTpl() {
		const items = pendingFollowUps();
		if (!items.length) return nothing;
		const active = followUpsActive();
		const turn = currentTurn();
		const blocked = state.pendingRollbackSeq || (isBusy() && (turn.recovered || turn.status === "stopping"));
		return html`
			<section class="follow-ups" aria-label=${tr("待发送的追问", "Queued follow-ups")}>
				<div class="follow-up">
					<span role="status">${items.length} ${tr("条追问 ·", items.length === 1 ? "follow-up ·" : "follow-ups ·")} ${active ? tr("本轮成功后依次发送", "Sent in order after this turn succeeds") : tr("已暂停", "Paused")}</span>
					<button type="button" ?disabled=${blocked} @click=${active ? pauseFollowUps : resumeFollowUps}>
						${active ? tr("暂停", "Pause") : tr("继续发送", "Resume")}
					</button>
				</div>
				<div class="follow-up-list">
					${repeat(items, item => item, (item, index) => html`
						<div class="follow-up">
							<span title=${item.text}>${index + 1}. ${item.text}</span>
							<button type="button" title=${tr("取回输入框并暂停队列", "Move back to the composer and pause the queue")} ?disabled=${this.hasText || this.attachments.length}
								@click=${() => this.#editFollowUp(item)}>${tr("取回", "Edit")}</button>
							<button type="button" @click=${() => removeFollowUp(item)}>${tr("移除", "Remove")}</button>
						</div>
					`)}
				</div>
			</section>
		`;
	}

	#editFollowUp(item) {
		const textarea = this.textarea;
		if (!textarea || textarea.value.trim() || this.attachments.length || !removeFollowUp(item)) return;
		pauseFollowUps();
		textarea.value = item.text;
		this.#onInput();
		textarea.focus();
	}

	#composerTpl() {
		const busy = isBusy();
		const turn = currentTurn();
		const selected = String(selectedModelForTurn() || "");
		const options = this.#modelOptions(selected);
		const vision = modelSupportsVision(selectedModelForTurn());
		const rollback = Number(state.pendingRollbackSeq) || 0;
		const target = rollback ? state.messages.find(message => Number(message.seq) === rollback) : null;
		const queueable = turn?.status === "streaming" && turn.sessionId && !rollback && !this.attachments.length;
		const hint = !busy ? tr("Enter 发送", "Enter to send") : queueable ? tr("Enter 排队追问", "Enter to queue") : tr("本轮结束后可发送", "Wait for this turn to finish");
		return html`
			<div class="composer">
				${this.#followUpsTpl()}
				<div class="card">
					${rollback ? html`
						<div class="rollback-banner" role="alert">
							<div class="rollback-text">
								<strong>${tr("发送后将丢弃此消息之后的记录", "Sending will discard everything after this message")}</strong>
								<div>#${rollback} ${target?.text || (target?.files?.length ? tr("图片消息", "Image message") : "")}</div>
							</div>
							<button class="rollback-cancel" type="button" @click=${this.#onCancelRollback}>${tr("取消", "Cancel")}</button>
						</div>
					` : nothing}
					${this.attachments.length ? html`
						<div class="attachments">
							${repeat(this.attachments, (file, index) => `${index}:${file.name}`, (file, index) => html`
								<span class="attachment-chip" title=${file.name}>
									${String(file.mime || "").startsWith("image/")
										? html`<img class="attachment-thumb" src=${`data:${file.mime || "image/png"};base64,${file.data}`} alt=${file.name}>`
										: nothing}
									<span class="attachment-name">${file.name}</span>
									<button class="attachment-remove" type="button" title=${tr("移除", "Remove")} aria-label=${`${tr("移除 ", "Remove ")}${file.name}`} @click=${() => this.#removeAttachment(index)}>×</button>
								</span>
							`)}
						</div>
					` : nothing}
					<textarea
						placeholder=${queueable ? tr("写下追问，按 Enter 加入队列…", "Type a follow-up and press Enter to queue it…") : tr("给 agent 发送消息…", "Message the agent…")}
						rows="1"
						aria-label=${tr("消息输入框", "Message")}
						@input=${this.#onInput}
						@keydown=${this.#onKeydown}
						@paste=${this.#onPaste}
					></textarea>
					<input
						type="file"
						accept="image/*"
						multiple
						aria-hidden="true"
						style="display: none;"
						@change=${this.#onFilesChange}
					/>
					<div class="actions">
						<button
							class="attach"
							type="button"
							title=${vision ? tr("添加图片", "Add image") : tr("当前模型不支持图像输入", "This model does not support images")}
							aria-label=${tr("添加图片附件", "Attach an image")}
							?disabled=${busy || !vision}
							@click=${this.#onPickFiles}
						>${this.#ui.attachIcon}</button>
						<select
							class="model-select"
							aria-label=${tr("模型", "Model")}
							title=${tr("选择模型", "Select a model")}
							?disabled=${busy || state.loading.models || options.length === 0}
							@change=${this.#onModelChange}
						>
							${!options.length ? html`<option value="">${state.loading.models ? tr("加载中…", "Loading…") : tr("未配置模型", "No model configured")}</option>` : nothing}
							${options.map((option) => html`<option value=${option.value} ?selected=${option.value === selected}>${option.label}</option>`)}
						</select>
						<span class="spacer"></span>
						${busy ? html`
							<button type="button" class="enqueue" ?disabled=${!this.hasText || !queueable}
								@click=${this.#send}>${tr("排队", "Queue")}</button>
						` : nothing}
						<button
							class="stop"
							type="button"
							title=${turn?.sessionId ? tr("停止生成", "Stop generating") : tr("会话建立后可停止", "You can stop once the session starts")}
							?hidden=${!busy}
							?disabled=${!turn?.sessionId || turn.status === "stopping"}
							@click=${this.#onStop}
						>${this.#ui.stopIcon}</button>
						<button
							class="send"
							type="button"
							title=${tr("发送（Enter）", "Send (Enter)")}
							aria-label=${tr("发送", "Send")}
							?hidden=${busy}
							?disabled=${!this.hasText || busy}
							@click=${this.#send}
						>${this.#ui.sendIcon}</button>
					</div>
				</div>
				<div class="footer">${hint} ${tr("· Shift+Enter 换行 · 内容由模型生成", "· Shift+Enter for a new line · AI-generated content")}</div>
			</div>
		`;
	}

	#modelOptions(selected) {
		const models = Array.isArray(state.models) ? state.models : [];
		const options = models.map((model) => ({
			value: String(model?.id || ""),
			label: String(model?.label || model?.id || ""),
		})).filter((option) => option.value);
		if (selected && !options.some((option) => option.value === selected)) {
			options.unshift({ value: selected, label: selected });
		}
		return options;
	}

	#emptyTpl() {
		if (state.sessionId) {
			if (state.loading.messages) return nothing;
			if (state.error || state.meta?.message_count > 0) {
				return html`<div class="empty" role="status">
					<p>${tr("未能加载会话消息", "Could not load messages")}</p>
					<button type="button" class="chip" @click=${() => {
						clearError();
						void refreshCurrent({ snapshot: true });
					}}>${tr("重新加载", "Reload")}</button>
				</div>`;
			}
		}
		const label = workspaceLabel(state.meta?.workspace || state.workspace);
		const needsModel = !state.loading.models && !state.models.length;
		return this.#cachedRow("empty", null, `${label}:${needsModel}:${state.workspace}`, () => html`
			<div class="empty">
				<h1>${tr("有什么可以帮忙的？", "How can I help?")}</h1>
				${state.workspace || state.meta?.workspace
					? html`<p>${tr("当前工作区：", "Current workspace: ")}${label}</p>`
					: html`<p>${tr("请在左侧栏点击文件夹图标，添加工作区。", "Open the left sidebar and select the folder icon to add a workspace.")}</p>`}
				${needsModel || !state.workspace ? html`<p>${tr("在设置 → 插件 → llm-openai 中配置供应商和默认模型。", "Configure your provider and default model in Settings → Plugins → llm-openai.")}</p>` : nothing}
				<div class="chips">
					${[tr("介绍一下这个项目", "Explain this project"), tr("列出当前目录的结构", "List the contents of this directory"), tr("总结最近一次改动", "Summarize the latest change")].map((prompt) => html`
						<button class="chip" type="button" data-prompt=${prompt}>${prompt}</button>
					`)}
				</div>
			</div>
		`);
	}

	#earlierTpl(hidden, serverMore = false) {
		const label = serverMore ? tr("加载更早的消息", "Load earlier messages") : `${tr("加载更早的 ", "Load the previous ")}${hidden}${tr(" 条", " messages")}`;
		return this.#cachedRow("earlier", null, `${hidden}:${serverMore ? 1 : 0}`, () => html`
			<button class="load-earlier" type="button" @click=${this.#onLoadEarlier}>${label}</button>
		`);
	}

	#itemTpl(item) {
		switch (item.kind) {
			case "execution": {
				const count = item.calls;
				const elapsed = this.#itemsCache?.result.durations.get(item.turnId);
				const label = count
					? tr(`调用了 ${count} 次工具`, `${count} tool ${count === 1 ? "call" : "calls"}`)
					: tr("思考过程", "Reasoning");
				const status = item.pending ? tr("执行中", "Running") : item.failures
					? tr(`${item.failures} 次失败`, `${item.failures} failed`) : "";
				return html`<details class="execution" ?open=${item.pending}>
					<summary>${icon("chevron", 12)}${label}${elapsed ? ` · ${this.formatElapsed(elapsed)}` : ""}
						${status ? html`<span class=${item.pending ? "pending" : "error"}>${status}</span>` : nothing}
					</summary>
					<div class="steps">${repeat(item.rows, row => row.key, row => this.#messageRow(row))}</div>
				</details>`;
			}
			case "message":
				return this.#messageRow(item);
			case "turn_end": {
				const extra = `${item.status}:${isBusy() ? 1 : 0}:${item.retryText}`;
				return this.#cachedRow(`e:${item.key}`, item.fact, extra, () => this.#turnStatusTpl(item));
			}
			case "user-pending":
				return this.#cachedRow(`up:${item.key}`, item.turn, "static", () => this.#userRowTpl(item.text, null));
			case "draft":
				return this.#draftTpl(item.turn);
			default:
				return nothing;
		}
	}

	// 消息行按“内容”缓存：整表重新拉取时对象会换新，但内容未变就复用旧模板，
	// 避免把未变化的 markdown/思考过程/工具结果整段重插。
	#messageRow(item) {
		const message = item.message;
		const role = String(message?.role || "assistant");
		const extra = role === "user" ? (isBusy() ? "busy" : "idle") : "static";
		const cacheKey = `m:${item.key}`;
		const text = messageText(message);
		const reasoning = String(message?.reasoning || "");
		const tools = Array.isArray(item.tools) ? item.tools : [];
		const files = Array.isArray(message?.files) ? message.files : [];
		const filesSig = files.map((file) => `${file?.name || ""}:${file?.mime || ""}:${(file?.data || "").length}`).join(",");
		const hit = this.#rowCache.get(cacheKey);
		if (hit && hit.extra === extra && hit.role === role
			&& hit.text === text && hit.reasoning === reasoning
			&& hit.filesSig === filesSig && hit.tools.length === tools.length
			&& tools.every(({ call, result, pending }, i) => hit.tools[i].call === call
				&& hit.tools[i].result === result && hit.tools[i].pending === pending)
			&& ((role !== "tool" && !files.length) || hit.src === message)) {
			hit.src = message;
			return hit.tpl;
		}
		const tpl = this.#messageTpl(message, tools, files);
		this.#rowCache.set(cacheKey, {
			tpl, src: message, extra, role, text, reasoning, tools, filesSig,
		});
		return tpl;
	}

	#messageTpl(message, tools = [], files = []) {
		const role = String(message?.role || "assistant");
		const text = messageText(message);
		if (role === "user") return this.#userRowTpl(text, message, files);
		if (role === "assistant") {
			const body = [];
			if (message?.reasoning) body.push(reasoningBlock(String(message.reasoning)));
			if (String(text || "").trim()) body.push(renderMarkdown(text));
			if (tools.length > 0) {
				body.push(html`<div class="tool-group">${tools.map((entry) =>
					this.#toolCardTpl(entry.call, entry.result, message, entry.pending))}</div>`);
			}
			if (body.length === 0) body.push(renderMarkdown(tr("(空)", "(empty)")));
			return html`<div class="msg assistant"><div class="body">${body}</div></div>`;
		}
		if (role === "tool") {
			return html`<div class="msg tool-orphan">${this.#toolCardTpl({
				id: message?.tool_call_id || "",
				function_call: { name: tr("工具结果", "Tool result"), arguments: null },
			}, message, null)}</div>`;
		}
		return html`<div class="msg other">${appendOtherBody(role, text)}</div>`;
	}

	#toolCardTpl(call, result, message, pending = false) {
		const name = String(call?.function_call?.name || "tool");
		const args = call?.function_call?.arguments;
		const summary = toolArgumentSummary(name, args);
		const status = toolStatusText(result, pending);
		const duration = toolDuration(message, result);
		const resultText = String(result?.text || "");
		const resultImages = (Array.isArray(result?.files) ? result.files : []).filter((file) =>
			String(file?.mime || "").toLowerCase().startsWith("image/") || file?.url);
		return html`
			<details class="tool-card ${status.kind}" ?open=${status.kind === "error" || resultImages.length > 0}>
				<summary class="tool-head">
					<span class="tool-icon">${this.#toolIcon(name)}</span>
					<span class="tool-name">${name}</span>
					${summary ? html`<span class="tool-summary">${summary}</span>` : null}
					<span class="tool-meta">
						${duration ? html`<span class="tool-duration">${duration}</span>` : null}
						<span class=${`tool-status ${status.kind}`}>${status.label}</span>
					</span>
					<span class="tool-chevron">${icon("chevron", 11)}</span>
				</summary>
				<div class="tool-body">
					${args !== null && args !== undefined ? html`
						<div class="tool-section">
							<div class="tool-section-title">${tr("参数", "Arguments")}</div>
							${toolPre(typeof args === "string" ? args : JSON.stringify(args, null, 2))}
						</div>
					` : null}
					<div class="tool-section">
						<div class="tool-section-title">${tr("结果", "Result")}</div>
						${resultImages.length ? this.#imageGrid(resultImages) : null}
						${resultText
							? toolResultBlock(resultText)
							: resultImages.length
								? null
								: html`<div class="tool-empty">${result ? tr("(空结果)", "(empty result)") : pending ? tr("等待工具返回…", "Waiting for the tool…") : tr("未记录结果，执行状态未知", "No result recorded. Execution status unknown.")}</div>`}
					</div>
				</div>
			</details>
		`;
	}

	#toolIcon(name) {
		const value = String(name || "");
		if (/shell|exec|bash|cmd|powershell/i.test(value)) return icon("terminal", 13);
		if (/python|code|eval|script/i.test(value)) return icon("code", 13);
		if (/skill|prompt|mcp/i.test(value)) return icon("book", 13);
		if (/file|read|write|edit|glob|grep|list/i.test(value)) return icon("file", 13);
		if (/search|fetch|web|http/i.test(value)) return icon("search", 13);
		if (/agent|subagent|delegate/i.test(value)) return icon("fork", 13);
		return icon("tool", 13);
	}

	#userRowTpl(text, message, files = []) {
		const seq = Number(message?.seq) || 0;
		const busy = isBusy();
		const images = (Array.isArray(files) ? files : []).filter((file) =>
			String(file?.mime || "").toLowerCase().startsWith("image/") || file?.url);
		const actions = busy || !seq ? nothing : html`
			<div class="msg-actions">
				<button
					class="msg-action"
					type="button"
					title=${tr("丢弃这条消息之后的内容，从这里重新开始", "Discard later messages and restart from here")}
					aria-label=${tr("重新开始", "Restart here")}
					@click=${() => beginRollback(seq)}
				>${icon("rewind", 13)}</button>
				<button
					class="msg-action"
					type="button"
					title=${tr("以这条消息为止复制为新的分支会话", "Copy the conversation up to this message into a new branch")}
					aria-label=${tr("由此分支", "Branch from here")}
					@click=${() => forkFrom(seq)}
				>${icon("fork", 13)}</button>
			</div>
		`;
		return html`
			<div class="msg user">
				<div class="bubble">
					${images.length ? this.#imageGrid(images) : null}
					${String(text || "").trim() && text !== tr("(空)", "(empty)") ? html`<div class="bubble-text">${text}</div>` : null}
				</div>
				${actions}
			</div>
		`;
	}

	#imageGrid(files) {
		const wrap = el("div", { class: "msg-images" });
		for (const file of files) {
			const src = file?.url || (file?.data ? `data:${file?.mime || "image/png"};base64,${file.data}` : "");
			if (!src) {
				if (file?.omitted) {
					wrap.append(el("span", {
						class: "msg-image-omitted",
						text: `${file?.name || tr("图片", "Image")}${tr("（过大，未加载）", " (too large to load)")}`,
					}));
				}
				continue;
			}
			const img = el("img", {
				class: "msg-image",
				alt: String(file?.name || tr("图片", "Image")),
				loading: "lazy",
				decoding: "async",
				src,
			});
			const button = el("button", {
				class: "msg-image-button",
				type: "button",
				title: tr("查看大图", "View full image"),
			}, img);
			button.addEventListener("click", () => this.#openImage(src, file?.name || tr("图片", "Image")));
			wrap.append(button);
		}
		return wrap;
	}

	#openImage(src, name) {
		const existing = this.renderRoot.querySelector("dialog.image-lightbox");
		if (existing) existing.remove();
		const dialog = el("dialog", { class: "image-lightbox", "aria-label": String(name || tr("图片", "Image")) });
		const img = el("img", { src, alt: String(name || tr("图片", "Image")) });
		dialog.append(img);
		dialog.addEventListener("click", () => dialog.close());
		dialog.addEventListener("close", () => dialog.remove());
		this.renderRoot.append(dialog);
		dialog.showModal();
	}

	#turnStatusTpl(item) {
		const meta = factMeta(item.fact);
		const cancelled = item.status === "cancelled";
		const code = String(meta.error_code || "");
		const detail = String(meta.error || "").trim();
		const title = cancelled ? tr("本轮已取消", "Turn canceled") : friendlyErrorMessage(code, tr("本轮执行失败", "Turn failed"));
		const note = cancelled ? tr("已保留部分输出", "Partial output retained") : code ? `${tr("错误码：", "Error code: ")}${code}` : "";
		const retryText = String(item.retryText || "");
		return html`
			<div class="turn-status ${cancelled ? "cancelled" : "error"}" role=${cancelled ? "status" : "alert"}>
				<span class="turn-status-mark" aria-hidden="true">${cancelled ? icon("stop", 12) : "!"}</span>
				<div class="turn-status-main">
					<div class="turn-status-title">${title}</div>
					${note ? html`<div class="turn-status-note">${note}</div>` : nothing}
					${!cancelled && detail ? html`
						<details class="turn-details">
							<summary>${tr("查看详情", "View details")}</summary>
							<div class="turn-error-text">${detail}</div>
						</details>
					` : nothing}
					${cancelled ? nothing : html`
						<div class="turn-status-actions">
							<button
								class="turn-retry"
								type="button"
								title=${retryText ? tr("重试本轮", "Retry this turn") : tr("缺少原始输入", "Original input unavailable")}
								?disabled=${isBusy() || !retryText}
								@click=${() => this.#retry(retryText)}
							>${tr("重试", "Retry")}</button>
						</div>
					`}
				</div>
			</div>
		`;
	}

	// ---- 草稿（流式） -------------------------------------------------------

	#ensureDraft(turn) {
		const step = turn.progress?.step || 0;
		if (this.#draft?.turn === turn && this.#draft.key === turn.key && this.#draft.step === step) return this.#draft;
		const reasoning = String(turn.assistantReasoning || "");
		const draft = {
			turn,
			step,
			key: turn.key,
			textNode: document.createTextNode(String(turn.assistantText || "")),
			reasoningNode: document.createTextNode(reasoning.slice(0, REASONING_DOM_LIMIT)),
			summaryNode: document.createTextNode(""),
			statusNode: document.createTextNode(this.draftStatusText(turn)),
			truncated: reasoning.length > REASONING_DOM_LIMIT,
			lastSummaryAt: 0,
			details: null,
		};
		this.#draft = draft;
		this.#updateSummary(turn, draft, true);
		return draft;
	}

	// 回合收尾时 store 可能整体替换草稿文本，这里把节点内容对齐到 store。
	#syncDraft(turn) {
		const draft = this.#ensureDraft(turn);
		const text = String(turn.assistantText || "");
		if (draft.textNode.data !== text) draft.textNode.data = text;
		const reasoning = String(turn.assistantReasoning || "").slice(0, REASONING_DOM_LIMIT);
		if (draft.reasoningNode.data !== reasoning) draft.reasoningNode.data = reasoning;
		const status = this.draftStatusText(turn);
		if (draft.statusNode.data !== status) draft.statusNode.data = status;
		return draft;
	}

	#draftTpl(turn) {
		const draft = this.#syncDraft(turn);
		const live = turn.status === "streaming" || turn.status === "stopping";
		const hasReasoning = String(turn.assistantReasoning || "").length > 0;
		// 注意：body 是 white-space: pre-wrap，模板里不能留空白文本节点，
		// 否则流式草稿会出现多余空行。这里保持单行拼接。
		return html`<div class="msg assistant draft ${turn.status}"><div class="body"><details class="reasoning" ?hidden=${!hasReasoning}><summary>${draft.summaryNode}</summary><div class="reasoning-body live">${draft.reasoningNode}</div></details>${draft.textNode}${live ? html`<span class="caret"></span>` : nothing}${turn.status === "error" ? this.#draftErrorTpl(turn) : nothing}</div><div class="draft-status">${draft.statusNode}</div></div>`;
	}

	#draftErrorTpl(turn) {
		const retryText = String(turn.userText || "");
		const code = String(turn.errorCode || "");
		const detail = String(turn.error || "");
		return html`
			<div class="turn-status error" role="alert">
				<span class="turn-status-mark" aria-hidden="true">!</span>
				<div class="turn-status-main">
					<div class="turn-status-title">${friendlyErrorMessage(code, tr("本轮执行失败", "Turn failed"))}</div>
					${code ? html`<div class="turn-status-note">${tr("错误码：", "Error code: ")}${code}</div>` : nothing}
					${detail ? html`
						<details class="turn-details">
							<summary>${tr("查看详情", "View details")}</summary>
							<div class="turn-error-text">${detail}</div>
						</details>
					` : nothing}
					<div class="turn-status-actions">
						<button
							class="turn-retry"
							type="button"
							title=${retryText ? tr("重试本轮", "Retry this turn") : tr("缺少原始输入", "Original input unavailable")}
							?disabled=${isBusy() || !retryText}
							@click=${() => this.#retry(retryText)}
						>${tr("重试", "Retry")}</button>
					</div>
				</div>
			</div>
		`;
	}

	#retry(text) {
		if (!text || isBusy()) return;
		this.pinned = true;
		this.#scrollToBottom();
		sendTurn(text);
	}

	#draftDetails(draft) {
		if (draft.details && draft.details.isConnected) return draft.details;
		draft.details = this.renderRoot.querySelector(".msg.draft details.reasoning");
		return draft.details;
	}

	#updateSummary(turn, draft, force = false) {
		const now = Date.now();
		if (!force && now - draft.lastSummaryAt < 500) return;
		draft.lastSummaryAt = now;
		const live = turn.status === "streaming" || turn.status === "stopping";
		const suffix = draft.truncated ? tr(" · 显示已截断", " · Display truncated") : "";
		const text = reasoningSummaryText(String(turn.assistantReasoning || "").length, live) + suffix;
		if (draft.summaryNode.data !== text) draft.summaryNode.data = text;
	}

	#onChunk(detail) {
		const turn = currentTurn();
		if (!turn || turn.key !== detail.key) return;
		if (this.hidden || !this.isConnected) {
			// 隐藏时不做 DOM 更新，激活后由一次渲染对齐草稿节点。
			this.#dirty = true;
			return;
		}
		const draft = this.#draft;
		if (!draft || draft.key !== detail.key) {
			this.requestUpdate();
			return;
		}
		// 流式增量只写文本节点，绝不重建消息列表。
		if (detail.channel === "thinking") {
			if (!draft.truncated) {
				const remaining = REASONING_DOM_LIMIT - draft.reasoningNode.data.length;
				if (remaining <= 0) {
					draft.truncated = true;
				} else {
					const slice = detail.delta.length > remaining ? detail.delta.slice(0, remaining) : detail.delta;
					draft.reasoningNode.appendData(slice);
					if (detail.delta.length > remaining) draft.truncated = true;
				}
			}
			const details = this.#draftDetails(draft);
			if (details && details.hidden) details.hidden = false;
			this.#updateSummary(turn, draft);
		} else {
			draft.textNode.appendData(detail.delta);
		}
		// 同一帧内的多个流片段共用一次布局读取。
		if (this.pinned && !this.#scrollFrame) {
			this.#scrollFrame = requestAnimationFrame(() => {
				this.#scrollFrame = 0;
				if (this.pinned && this.#draft === draft) this.#scrollToBottom();
			});
		}
	}

	draftStatusText(turn) {
		if (turn.status === "streaming" || turn.status === "stopping") {
			const elapsedMs = Date.now() - Number(turn.startedAt || Date.now());
			const pending = this.#itemsCache?.result.pending || [];
			const base = turnActivity(turn, pending);
			const hint = !pending.length && turn.status === "streaming" && !turn.assistantText && elapsedMs >= REASONING_HINT_AFTER_MS
				? tr(" · 等待时间较长，可停止后重试", " · Taking longer than usual. You can stop and retry.")
				: "";
			const truncated = turn.draftTruncated ? tr(" · 已恢复到最近保存点", " · Restored to the latest checkpoint") : "";
			const progress = turn.progress || {};
			const stepText = progress.step && progress.maxSteps
				? tr(` · 第 ${progress.step}/${progress.maxSteps} 步`, ` · Step ${progress.step}/${progress.maxSteps}`)
				: "";
			const planText = progress.planTotal
				? `${tr(" · 计划 ", " · Plan ")}${progress.planDone}/${progress.planTotal}`
				: "";
			return `${base}${stepText}${planText}${tr(" · 已用时 ", " · Elapsed ")}${this.formatElapsed(elapsedMs)}${hint}${truncated}`;
		}
		if (turn.status === "stopped") return tr("已停止", "Stopped");
		if (turn.status === "done") return tr("已完成", "Completed");
		return tr("本轮失败", "Turn failed");
	}

	formatElapsed(ms) {
		if (ms > 0 && ms < 1000) return `${Math.round(ms)}${tr(" 毫秒", " ms")}`;
		const seconds = Math.max(0, Math.floor(Number(ms || 0) / 1000));
		const minutes = Math.floor(seconds / 60);
		const rest = seconds % 60;
		return minutes > 0 ? `${minutes}${tr(" 分 ", " min ")}${rest}${tr(" 秒", " s")}` : `${rest}${tr(" 秒", " s")}`;
	}

	// 计时器只更新草稿状态行与思考摘要，不碰消息列表。
	#startTick() {
		if (this.tickTimer) return;
		this.tickTimer = setInterval(() => this.updateTick(), 1000);
	}

	#stopTick() {
		if (!this.tickTimer) return;
		clearInterval(this.tickTimer);
		this.tickTimer = 0;
	}

	updateTick() {
		const turn = currentTurn();
		const draft = this.#draft;
		if (!turn || !draft || draft.key !== turn.key) {
			this.#stopTick();
			return;
		}
		const status = this.draftStatusText(turn);
		if (draft.statusNode.data !== status) draft.statusNode.data = status;
		this.#updateSummary(turn, draft);
		if (turn.status !== "streaming" && turn.status !== "stopping") this.#stopTick();
	}

	// ---- 滚动 ---------------------------------------------------------------

	#scrollEl() {
		return this.renderRoot.querySelector(".scroll");
	}

	#onScroll = () => {
		const scroll = this.#scrollEl();
		if (!scroll?.clientHeight) return;
		const distance = scroll.scrollHeight - scroll.scrollTop - scroll.clientHeight;
		const pinned = distance < 80;
		if (pinned !== this.pinned) {
			this.pinned = pinned;
			this.#updateJump();
		}
	};

	#onJump = () => this.#scrollToBottom();

	#scrollToBottom() {
		const scroll = this.#scrollEl();
		this.pinned = true;
		if (scroll) scroll.scrollTop = scroll.scrollHeight;
		this.#updateJump();
	}

	#updateJump() {
		const jump = this.renderRoot.querySelector(".jump");
		if (!jump) return;
		const hasContent = state.messages.length > 0 || !!currentTurn();
		const hidden = this.pinned || !hasContent;
		if (jump.hidden !== hidden) jump.hidden = hidden;
	}

	async #onLoadEarlier() {
		const scroll = this.#scrollEl();
		const before = scroll ? scroll.scrollHeight : 0;
		const top = scroll ? scroll.scrollTop : 0;
		if (state.messagesHasMore) await loadEarlierMessages();
		this.messageWindow += MESSAGE_WINDOW;
		this.pinned = false;
		this.requestUpdate();
		await this.updateComplete;
		const after = scroll ? scroll.scrollHeight : 0;
		if (scroll) scroll.scrollTop = top + Math.max(0, after - before);
		this.#updateJump();
	}

	// ---- 输入 / 发送 --------------------------------------------------------

	#onInput = () => {
		const textarea = this.textarea;
		if (!textarea) return;
		this.autosize();
		this.saveDraft(textarea.value);
		const hasText = textarea.value.trim().length > 0;
		if (hasText !== this.hasText) {
			this.hasText = hasText;
			this.requestUpdate();
		}
	};

	#onKeydown = (event) => {
		if (event.isComposing || event.keyCode === 229) return;
		if (event.key === "Escape" && state.pendingRollbackSeq) {
			event.preventDefault();
			cancelRollback();
			return;
		}
		if (event.key !== "Enter" || event.shiftKey) return;
		event.preventDefault();
		this.#send();
	};

	#onPaste = (event) => {
		const files = [...(event.clipboardData?.files || [])].filter((file) =>
			String(file?.type || "").toLowerCase().startsWith("image/"));
		if (!files.length) return;
		event.preventDefault();
		void this.addAttachments(files);
	};

	#onColumnClick = (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const chip = target.closest("[data-prompt]");
		if (!chip) return;
		const textarea = this.textarea;
		if (!textarea) return;
		textarea.value = String(chip.dataset.prompt || "");
		this.saveDraft(textarea.value);
		this.autosize();
		this.hasText = textarea.value.trim().length > 0;
		this.requestUpdate();
		textarea.focus();
	};

	#onPickFiles = () => {
		this.renderRoot.querySelector('input[type="file"]')?.click();
	};

	#onFilesChange = (event) => {
		const input = event.currentTarget;
		const files = [...(input.files || [])];
		input.value = "";
		void this.addAttachments(files);
	};

	#removeAttachment(index) {
		this.attachments.splice(index, 1);
		this.attachments = [...this.attachments];
		this.requestUpdate();
	}

	// A preview can target only the session it was prepared for. Never
	// consume a rollback, attachments, or an unsent composer draft.
	#sendFromPanel = event => {
		const { text, workspace, sessionId, respond } = event.detail || {};
		if (typeof respond !== "function" || typeof text !== "string" || !text.trim() || event.defaultPrevented) return;
		event.preventDefault();
		if (!workspace || workspace !== state.workspace || sessionId !== state.sessionId) {
			return respond(tr("会话已切换，请重新预览。", "Session changed. Preview again."));
		}
		if (isBusy() || state.pendingRollbackSeq || this.textarea?.value.trim() || this.drafts.get(this.inputKey || "new")?.trim() || this.attachments.length || pendingFollowUps().length) {
			return respond(tr("会话正在运行或有待处理的输入，请先回到对话处理。", "Finish the current turn or resolve pending input in Chat first."));
		}
		this.pinned = true;
		void sendTurn(text, selectedModelForTurn());
		this.dispatchEvent(new CustomEvent("la-activate-mount"));
		respond("");
	};

	#onModelChange = () => {
		// 会话内可随时切换模型：下一次发送生效并写回 session meta。
		const select = this.modelSelect;
		if (select) setSelectedModel(select.value);
	};

	#onStop = () => stopTurn();

	#onNewChat = () => newChat();

	#onCancelRollback = () => cancelRollback();

	#onDismissError = () => clearError();

	async addAttachments(files) {
		if (!files.length) return;
		const key = this.inputKey;
		const unbound = this.#unboundTurn;
		if (!modelSupportsVision(selectedModelForTurn())) {
			reportError(tr("附件", "Attachments"), new Error(tr("当前模型不支持图像输入，请先切换 vision 模型", "Switch to a vision model to attach images.")));
			return;
		}
		try {
			const normalized = await normalizeImageAttachments(files);
			const target = unbound?.sessionId || key;
			if (target !== this.inputKey) {
				this.attachmentDrafts.set(target, [...(this.attachmentDrafts.get(target) || []), ...normalized]);
				return;
			}
			this.attachments = [...this.attachments, ...normalized];
			this.requestUpdate();
		} catch (error) {
			reportError(tr("附件", "Attachments"), error);
		}
	}

	#send = async () => {
		const textarea = this.textarea;
		const text = (textarea?.value || "").trim();
		if (!text || this.inputKey !== (state.sessionId || "new")) return;
		if (isBusy()) {
			if (this.attachments.length || !queueFollowUp(text)) return;
			textarea.value = "";
			this.#onInput();
			textarea.focus();
			return;
		}
		if (!state.workspace && !state.meta?.workspace) {
			reportError(tr("发送", "Send"), new Error(tr("请先选择工作区", "Select a workspace first.")));
			return;
		}
		if (this.attachments.length && !modelSupportsVision(selectedModelForTurn())) {
			reportError(tr("发送", "Send"), new Error(tr("当前模型不支持图像输入，请切换 vision 模型或移除图片", "Switch to a vision model or remove the images.")));
			return;
		}
		const files = this.attachments;
		const rollbackSeq = Number(state.pendingRollbackSeq) || 0;
		const model = this.modelSelect?.value || selectedModelForTurn();
		if (textarea) textarea.value = "";
		this.saveDraft("");
		this.hasText = false;
		this.attachments = [];
		this.autosize();
		this.pinned = true;
		this.requestUpdate();
		const sent = await sendTurn(text, model, files, rollbackSeq);
		if (!sent) {
			// sendTurn 拒绝发送时恢复输入和附件，避免用户内容丢失。
			if (textarea) textarea.value = text;
			this.saveDraft(text);
			this.hasText = true;
			this.attachments = files;
			this.autosize();
			this.requestUpdate();
		}
	};

	saveDraft(value) {
		this.drafts.set(this.inputKey || "new", value);
		writeDraftStore(this.drafts);
	}

	autosize() {
		const textarea = this.textarea;
		if (!textarea) return;
		textarea.style.height = "auto";
		textarea.style.height = `${Math.min(textarea.scrollHeight || 26, 200)}px`;
	}

	#applyDraftInput() {
		if (this.#appliedInputKey === this.inputKey) return false;
		const textarea = this.textarea;
		if (!textarea) return false;
		this.#appliedInputKey = this.inputKey;
		textarea.value = this.drafts.get(this.inputKey) || "";
		this.autosize();
		const hasText = textarea.value.trim().length > 0;
		if (hasText === this.hasText) return false;
		this.hasText = hasText;
		return true;
	}

	#syncModelSelect() {
		const select = this.modelSelect;
		if (!select) return;
		const selected = String(selectedModelForTurn() || "");
		if (select.value !== selected) select.value = selected;
	}

	#scrollActiveTab(activeKey) {
		const tabs = this.renderRoot.querySelectorAll(".session-tab");
		for (const tab of tabs) {
			if (tab.dataset.tabKey !== activeKey) continue;
			tab.querySelector(".tab-select")?.scrollIntoView({ block: "nearest", inline: "nearest" });
			return;
		}
	}

	updated() {
		if (this.#applyDraftInput()) {
			// 草稿切换后发送按钮的可用状态可能变化，补一次渲染。
			this.requestUpdate();
		}
		this.#syncModelSelect();
		const activeKey = state.sessionId || "";
		if (this.lastActiveTabKey !== activeKey) {
			this.lastActiveTabKey = activeKey;
			this.#scrollActiveTab(activeKey);
		}
		if (this.#forceScroll) {
			this.#forceScroll = false;
			this.#scrollToBottom();
		} else if (this.#needsBottom) {
			this.#needsBottom = false;
			if (this.pinned) this.#scrollToBottom();
			else this.#updateJump();
		} else {
			this.#updateJump();
		}
		const turn = currentTurn();
		if (this.#draft && turn && this.#draft.key === turn.key
			&& (turn.status === "streaming" || turn.status === "stopping")) {
			this.#startTick();
		} else {
			this.#stopTick();
		}
	}

	#cachedRow(key, src, extra, build) {
		const hit = this.#rowCache.get(key);
		if (hit && hit.src === src && hit.extra === extra) return hit.tpl;
		const tpl = build();
		this.#rowCache.set(key, { src, extra, tpl });
		return tpl;
	}
}

customElements.define("session-chat", SessionChat);
