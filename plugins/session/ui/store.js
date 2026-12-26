import { tr } from "./i18n.js";
import { sessionState } from "./session-state.js";
import { FollowUps } from "./follow-ups.js";

// 用于确认页面实际加载的是哪一版 store.js（热更新/缓存排查）。
globalThis.__LITEHARNESS_SESSION_STORE__ = "2026-12-04-echo-dedupe-2";

const bridge = () => {
	const api = globalThis.LiteHarness;
	if (!api) throw new Error("Lite Harness bridge is unavailable");
	return api;
};

function newRequestID() {
	if (globalThis.crypto?.randomUUID) return `req-${globalThis.crypto.randomUUID()}`;
	return `req-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

// 把归一化状态同步到兼容旧组件的派生视图。
// 组件仍然读 state.facts / state.messages，但只有本文件能写。
function syncSessionState() {
	sessionState.applyTo(state);
}

const UNARY_TIMEOUT_MS = 15000;

// 所有短请求都带超时：一次挂起的 session.info / messages 不能把轮询
// 或 loading 状态永久卡住，否则只能靠整页刷新恢复。
async function call(capability, method, payload, timeoutMs = UNARY_TIMEOUT_MS) {
	const request = bridge().call(capability, method, payload ?? {});
	let timer = 0;
	const timeout = new Promise((_, reject) => {
		timer = setTimeout(() => {
			const error = new Error(`${capability}.${method} timed out`);
			error.code = "client_timeout";
			reject(error);
		}, timeoutMs);
	});
	try {
		return await Promise.race([request, timeout]);
	} finally {
		clearTimeout(timer);
	}
}

async function listCallsSafe(timeoutMs = 5000) {
	const api = bridge();
	if (typeof api.listCalls !== "function") return null;
	let timer = 0;
	const timeout = new Promise((resolve) => {
		timer = setTimeout(() => resolve(null), timeoutMs);
	});
	try {
		return await Promise.race([api.listCalls(), timeout]);
	} catch {
		return null;
	} finally {
		clearTimeout(timer);
	}
}

// hostCallRunning 判断一个浏览器 job 流断开后，Host 侧的 call 是否仍在运行。
// 是则继续 watch/replay，而不是把 turn 当成失败或结束。
async function hostCallRunning(callId) {
	if (!callId) return false;
	const payload = await listCallsSafe();
	if (!payload) return false;
	const call = (Array.isArray(payload.calls) ? payload.calls : [])
		.find((item) => String(item?.call_id || "") === String(callId));
	return String(call?.status || "") === "running";
}

// 会话页按窗口请求：一次只拉最新一页，避免截图/长文本把响应撑爆帧上限。
const MESSAGE_PAGE = 80;
const FACTS_PAGE = 200;

// 只保留最近两个打开的会话窗口。复用附件引用，不序列化或写入浏览器存储。
const recentViews = new Map();

function rememberView() {
	const id = state.sessionId;
	if (!id || !state.tabs.includes(id) || !state.meta?.history_id || state.meta.session_id !== id
		|| !state.messages.length || !state.facts.length || sessionState.factsGap) return;
	const messages = state.messages.slice(-MESSAGE_PAGE);
	const facts = state.facts.slice(-FACTS_PAGE);
	let remaining = 16 * 1024 * 1024;
	for (const row of [...messages, ...facts]) {
		remaining -= (row.text || row.text_content || "").length + (row.reasoning || "").length;
		for (const file of row.files || []) remaining -= file.data?.length || 0;
		if (remaining < 0) return;
	}
	recentViews.delete(id);
	recentViews.set(id, {
		history: state.meta.history_id, workspace: state.workspace, messages, facts,
		messageCount: state.messageCount, factsTotal: state.factsTotal,
		moreMessages: state.messagesHasMore || messages.length < state.messages.length,
		moreFacts: state.factsHasMore || facts.length < state.facts.length,
	});
	if (recentViews.size > 2) recentViews.delete(recentViews.keys().next().value);
}

function switchView(id, info) {
	rememberView();
	const view = recentViews.get(id);
	recentViews.delete(id);
	sessionState.reset(id);
	// 旧请求的 finally 已被 epoch 隔离，不能让它的加载标志阻塞新窗口。
	state.loading.messages = state.loading.facts = false;
	const restore = view && view.workspace === state.workspace && view.history === info?.history_id;
	if (restore) {
		sessionState.installMessages(view.messages, { total: view.messageCount, hasMore: view.moreMessages });
		sessionState.installFacts(view.facts, { total: view.factsTotal, hasMore: view.moreFacts });
	}
	syncSessionState();
	return restore;
}

export const state = {
	ready: false,
	epoch: 0,
	workspaces: [],
	workspace: "",
	sessions: [],
	sessionId: "",
	tabs: [],
	meta: null,
	messages: [],
	messagesHasMore: false,
	messageCount: 0,
	facts: [],
	factsHasMore: false,
	factsTotal: 0,
	factsFilter: "all",
	models: [],
	defaultModel: "",
	selectedModel: "",
	// modelTouched 标记用户在会话内主动切换过模型：loadMeta 不再覆盖选择，
	// 选中的模型随下一次 sendTurn 下发并由 agent 写回 session meta。
	modelTouched: false,
	// pendingRollbackSeq 非零时，下一次发送先就地回退到该 user message。
	pendingRollbackSeq: 0,
	turns: new Map(),
	loading: { workspace: false, sessions: false, messages: false, facts: false, models: false },
	error: "",
	get notice() { return noticeText(); },
};

const bus = new Map();

export function on(type, handler) {
	let handlers = bus.get(type);
	if (!handlers) {
		handlers = new Set();
		bus.set(type, handlers);
	}
	handlers.add(handler);
	return () => handlers.delete(handler);
}

// 跨插件面板共享的“当前活动会话”信号：Session UI 在状态变化时广播，
// 其他插件组件通过 session-request 主动查询一次，避免挂载顺序问题。
const ACTIVE_SESSION_EVENT = "liteharness:session-changed";
const ACTIVE_SESSION_REQUEST = "liteharness:session-request";

let publishedSession = { session_id: "", workspace: "" };

function publishActiveSession(force = false) {
	const detail = {
		session_id: String(state.sessionId || ""),
		workspace: String(state.workspace || ""),
		model: selectedModelForTurn(),
	};
	if (!force
		&& detail.session_id === publishedSession.session_id
		&& detail.model === publishedSession.model
		&& detail.workspace === publishedSession.workspace) {
		return;
	}
	publishedSession = detail;
	try {
		globalThis.dispatchEvent?.(new CustomEvent(ACTIVE_SESSION_EVENT, { detail }));
	} catch {
		// 广播只驱动其他面板的可选刷新。
	}
}

globalThis.addEventListener?.(ACTIVE_SESSION_REQUEST, () => publishActiveSession(true));

// A plugin can request an editable session before the first user input.
// Session Chat retains ownership of selection, tabs and the current model.
let preparingSession = false;
globalThis.addEventListener?.("liteharness:session-prepare", async () => {
	if (preparingSession || state.sessionId || isBusy()) return;
	if (!state.workspace) return reportError(tr("创建会话", "Create session"), new Error(tr("请先选择工作区", "Select a workspace first.")));
	const epoch = selectionSeq;
	preparingSession = true;
	try {
		const meta = await call("session", "create", {
			workspace: state.workspace, model: selectedModelForTurn(), title: tr("新会话", "New chat"), origin: "agent",
		});
		await refreshSessions();
		if (epoch === selectionSeq && !state.sessionId && !isBusy() && state.workspace === meta.workspace) {
			await selectSession(meta.session_id);
		}
	} catch (error) {
		reportError(tr("创建会话", "Create session"), error);
	} finally {
		preparingSession = false;
	}
});

function emit(type, detail) {
	if (type === "state") publishActiveSession();
	const handlers = bus.get(type);
	if (!handlers) return;
	for (const handler of [...handlers]) handler(detail);
}

function notifyPlanChanged(sessionId) {
	try {
		globalThis.dispatchEvent?.(new CustomEvent("liteharness:plan-changed", {
			detail: { session_id: String(sessionId || "") },
		}));
	} catch {
		// plan 面板是可选消费者，事件失败不影响会话状态。
	}
}

function notifyTurnSettled(sessionId, status) {
	try {
		globalThis.dispatchEvent?.(new CustomEvent("liteharness:turn-settled", {
			detail: { session_id: String(sessionId || ""), status },
		}));
	} catch {
		// The event only drives optional cross-component refreshes.
	}
}

function errorMessage(error) {
	return error instanceof Error ? error.message : String(error ?? tr("未知错误", "Unknown error"));
}

const ERROR_MESSAGES = {
	get llm_config_invalid() { return tr("请在设置 → 插件 → llm-openai 中配置模型。", "Configure a model in Settings → Plugins → llm-openai."); },
	get session_conflict() { return tr("会话已更新，请刷新后重试", "The session has changed. Refresh and try again."); },
	get workspace_invalid() { return tr("请填写服务端已存在的目录绝对路径", "Enter an absolute path to an existing directory on the server."); },
	get workspace_not_found() { return tr("工作区不存在，请重新添加", "Workspace not found. Add it again."); },
	get llm_upstream_error() { return tr("模型服务请求失败，请检查模型端点或网络", "Model request failed. Check the endpoint and network connection."); },
	get llm_timeout() { return tr("模型响应超时，请重试或换用更快的模型", "Model timed out. Retry or choose a faster model."); },
	get llm_output_limit_exceeded() { return tr("模型输出超过上限，请缩小任务后重试", "Model output exceeded the limit. Try a smaller task."); },
	get llm_vision_unsupported() { return tr("当前模型不支持图像输入，请切换 vision 模型或移除图片", "Switch to a vision model or remove the images."); },
	get call_deadline_exceeded() { return tr("操作超时，请重试", "Request timed out. Try again."); },
	get turn_busy() { return tr("该会话已有一轮正在运行", "A turn is already running in this session."); },
	get max_steps_exceeded() { return tr("达到最大步数限制，请缩小任务后重试", "Step limit reached. Try a smaller task."); },
	get tool_call_invalid() { return tr("模型工具调用格式无效", "Invalid tool call from the model."); },
	get plugin_down() { return tr("所需插件未运行，请在插件面板检查", "A required plugin is stopped. Check Settings → Plugins."); },
	get plugin_not_mounted() { return tr("所需插件未挂载", "A required plugin is not mounted."); },
	get method_not_found() { return tr("插件能力不可用", "Plugin capability unavailable"); },
	get bad_arguments() { return tr("请求参数无效", "Invalid request parameters"); },
	get bad_payload() { return tr("请求内容无效", "Invalid request payload"); },
	get handler_error() { return tr("执行失败", "Execution failed"); },
};

export function errorCode(error) {
	return String(error?.code || error?.response?.error_code || "");
}

export function friendlyErrorMessage(code, fallback = tr("执行失败", "Execution failed")) {
	return ERROR_MESSAGES[String(code || "")] || fallback;
}

export function reportError(scope, error) {
	const code = errorCode(error);
	const detail = errorMessage(error);
	const text = code && ERROR_MESSAGES[code] ? `${friendlyErrorMessage(code)}${tr("（", " (")}${code}${tr("）", ")")}` : detail;
	state.error = `${scope}${tr("：", ": ")}${text}`;
	emit("error", { scope, error });
	emit("state");
}

export function clearError() {
	if (!state.error) return;
	state.error = "";
	emit("state");
}

let noticeText = () => "";
let noticeTimer = 0;

export function notify(text) {
	noticeText = typeof text === "function" ? text : () => String(text || "");
	clearTimeout(noticeTimer);
	if (state.notice) {
		noticeTimer = setTimeout(() => {
			noticeText = () => "";
			emit("state");
		}, 4000);
	}
	emit("state");
}

const TAB_STORAGE_KEY = "liteharness.session.tabs.v1";

function tabStorage() {
	try {
		return globalThis.sessionStorage || null;
	} catch {
		return null;
	}
}

function readTabStore() {
	const storage = tabStorage();
	if (!storage) return {};
	try {
		const parsed = JSON.parse(storage.getItem(TAB_STORAGE_KEY) || "{}");
		return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : {};
	} catch {
		return {};
	}
}

function writeTabStore(store) {
	const storage = tabStorage();
	if (!storage) return;
	try {
		storage.setItem(TAB_STORAGE_KEY, JSON.stringify(store));
	} catch {
		// 存储不可用时退化为仅内存状态。
	}
}

function normalizeTabs(tabs) {
	const seen = new Set();
	const result = [];
	for (const key of Array.isArray(tabs) ? tabs : []) {
		if (typeof key !== "string") continue;
		if (seen.has(key)) continue;
		seen.add(key);
		result.push(key);
	}
	return result;
}

function saveTabState(workspace = state.workspace) {
	if (!workspace) return;
	const store = readTabStore();
	store[workspace] = {
		tabs: normalizeTabs(state.tabs),
		active: state.sessionId,
	};
	writeTabStore(store);
}

function loadTabState(workspace) {
	if (!workspace) return null;
	const value = readTabStore()[workspace];
	if (!value || !Array.isArray(value.tabs)) return null;
	return {
		tabs: normalizeTabs(value.tabs),
		active: typeof value.active === "string" ? value.active : "",
	};
}

function rememberTab(key) {
	const tabs = normalizeTabs([...state.tabs, key]);
	if (tabs.length === state.tabs.length) return;
	state.tabs = tabs;
	saveTabState();
}

function resetCurrent() {
	autoFollowUpTurn = null;
	selectionSeq += 1;
	switchView("", null);
	state.sessionId = "";
	pauseInactiveWatches();
	state.meta = null;
	state.selectedModel = state.defaultModel;
	state.modelTouched = false;
	state.pendingRollbackSeq = 0;
	state.error = "";
}

let initPromise = null;

export function init() {
	if (!initPromise) initPromise = bootstrap();
	return initPromise;
}

async function bootstrap() {
	try {
		bindCallLifecycle();
		await Promise.all([loadWorkspaces(), loadModels()]);
		state.ready = true;
		emit("state");
		await refreshSessions();
		await restoreTabState();
		await recoverCalls();
	} catch (error) {
		reportError(tr("初始化", "Initialization"), error);
	}
}

let resyncPromise = null;

export function resync() {
	if (resyncPromise) return resyncPromise;
	resyncPromise = (async () => {
		try {
			const [changed] = await Promise.all([loadWorkspaces(), loadModels()]);
			await refreshSessions();
			if (changed) await restoreTabState();
			if (state.sessionId) {
				const next = findSession(state.sessionId);
				const reset = !!state.meta?.history_id && next && next.history_id !== state.meta.history_id;
				if (reset) {
					sessionState.reset(state.sessionId);
					syncSessionState();
					state.meta = next;
				}
				await refreshCurrent({ snapshot: reset });
			}
			await recoverCalls();
		} catch (error) {
			reportError(tr("同步", "Sync"), error);
		} finally {
			resyncPromise = null;
		}
	})();
	return resyncPromise;
}

async function loadModels() {
	state.loading.models = true;
	emit("state");
	try {
		const payload = await call("llm", "models.list", {});
		state.models = Array.isArray(payload?.models) ? payload.models : [];
		state.defaultModel = String(payload?.default_model || state.models[0]?.id || "");
		const keepSelection = state.modelTouched && state.models.some(model => model.id === state.selectedModel);
		if (!keepSelection) state.selectedModel = state.meta?.model || state.defaultModel;
	} catch (error) {
		reportError(tr("模型列表", "Model list"), error);
	} finally {
		state.loading.models = false;
		emit("state");
	}
}

function changeWorkspace(path) {
	if (state.workspace === path) return false;
	saveTabState();
	resetCurrent();
	state.workspace = path;
	state.tabs = [];
	state.sessions = [];
	return true;
}

async function loadWorkspaces() {
	const previous = state.workspaces;
	const payload = await call("workspace", "list", {});
	if (previous !== state.workspaces) return;
	state.workspaces = Array.isArray(payload?.workspaces) ? payload.workspaces : [];
	const changed = changeWorkspace(payload?.selected || "");
	emit("state");
	return changed;
}

export async function refreshSessions() {
	state.loading.sessions = true;
	emit("state");
	try {
		await syncSessions();
	} catch (error) {
		reportError(tr("会话列表", "Sessions"), error);
	} finally {
		state.loading.sessions = false;
		emit("state");
	}
}

let listing = null;

async function syncSessions() {
	const workspace = state.workspace;
	if (listing?.workspace === workspace) return listing.promise;
	const request = { workspace, changes: new Map() };
	listing = request;
	request.promise = (async () => {
		const payload = await call("session", "list", sessionListRequest(workspace));
		if (listing !== request || workspace !== state.workspace) return;
		const sessions = new Map((payload?.sessions || []).map(item => [item.session_id, item]));
		// A push received during a slow list request supersedes its snapshot.
		for (const [id, info] of request.changes) {
			if (!info) sessions.delete(id);
			else if (!olderSummary(info, sessions.get(id))) sessions.set(id, info);
		}
		state.sessions = [...sessions.values()];
		if (request.changes.size) state.sessions.sort(compareSessions);
		await pruneTabs();
	})().finally(() => { if (listing === request) listing = null; });
	return request.promise;
}

export function sessionListRequest(workspace) {
	const payload = { include_subagents: true };
	if (workspace) payload.workspace = workspace;
	return payload;
}

async function pruneTabs() {
	if (!state.tabs.length) return;
	const previous = state.tabs;
	const activeMissing = Boolean(
		state.sessionId
		&& !findSession(state.sessionId)
		&& !isSessionRunning(state.sessionId));
	let next = previous.filter((key) =>
		key === "" || isSessionRunning(key) || Boolean(findSession(key)) || (key === state.sessionId && !activeMissing));
	if (activeMissing) {
		const index = previous.indexOf(state.sessionId);
		next = next.filter((key) => key !== state.sessionId);
		state.tabs = normalizeTabs(next);
		saveTabState();
		const fallback = state.tabs[index] ?? state.tabs[index - 1] ?? state.tabs[0] ?? "";
		if (fallback === "") newChat();
		else await selectSession(fallback);
		emit("state");
		return;
	}
	if (next.length !== previous.length) {
		state.tabs = normalizeTabs(next);
		saveTabState();
		emit("state");
	}
}

async function restoreTabState() {
	const saved = loadTabState(state.workspace);
	if (!saved) return;
	const tabs = saved.tabs.filter((key) => key === "" || Boolean(findSession(key)));
	let active = saved.active;
	if (active && active !== "" && !findSession(active)) active = "";
	if (active && !tabs.includes(active)) tabs.push(active);
	if (!tabs.length) return;
	state.tabs = normalizeTabs(tabs);
	saveTabState();
	emit("state");
	if (active && active !== "") {
		await selectSession(active);
		return;
	}
	if (active === "" && state.tabs.includes("")) {
		resetCurrent();
		emit("state");
		saveTabState();
		return;
	}
	const first = state.tabs[0];
	if (first) await activateTab(first);
}

export function tabTitle(key) {
	if (!key) return tr("新会话", "New chat");
	if (state.sessionId === key && state.meta?.title) return String(state.meta.title);
	const session = findSession(key);
	return String(session?.title || tr("会话", "Session")).trim() || tr("会话", "Session");
}

export async function activateTab(key) {
	const target = String(key ?? "");
	if (!target) {
		newChat();
		return;
	}
	await selectSession(target);
}

export function tabRunning(key) {
	if (key) return isSessionRunning(key);
	return [...state.turns.values()].some(turn => turn.key.startsWith("new:")
		&& (!turn.workspace || turn.workspace === state.workspace)
		&& (turn.status === "streaming" || turn.status === "stopping"));
}

export async function closeIdleTabs() {
	const keep = state.tabs.filter(tabRunning);
	if (keep.length === state.tabs.length) return;
	const closed = state.tabs.filter(key => !keep.includes(key));
	state.tabs = keep;
	if (!keep.length) resetCurrent();
	else if (!keep.includes(state.sessionId)) await activateTab(keep[0]);
	for (const key of closed) recentViews.delete(key);
	saveTabState();
	emit("state");
}

export function closeTab(key) {
	const target = String(key ?? "");
	if (tabRunning(target)) return false;
	const index = state.tabs.indexOf(target);
	if (index < 0) return false;
	recentViews.delete(target);
	const wasActive = target === state.sessionId;
	state.tabs = state.tabs.filter((_, itemIndex) => itemIndex !== index);
	saveTabState();
	if (!wasActive) {
		emit("state");
		return true;
	}
	const fallback = state.tabs[index] ?? state.tabs[index - 1] ?? "";
	if (fallback === "") newChat();
	else selectSession(fallback);
	return true;
}

let selectionSeq = 0;

export function newChat() {
	rememberTab("");
	resetCurrent();
	emit("state");
	saveTabState();
}

export async function selectSession(id) {
	const sessionId = String(id || "");
	if (!sessionId) return;
	rememberTab(sessionId);
	if (sessionId === state.sessionId) {
		saveTabState();
		return;
	}
	autoFollowUpTurn = null;
	selectionSeq += 1;
	const seq = selectionSeq;
	const info = findSession(sessionId);
	const restored = switchView(sessionId, info);
	state.sessionId = sessionId;
	pauseInactiveWatches();
	state.meta = info;
	state.selectedModel = state.meta?.model || state.defaultModel;
	state.modelTouched = false;
	state.pendingRollbackSeq = 0;
	state.error = "";
	saveTabState();
	emit("state");
	const epoch = sessionState.epoch;
	await refreshCurrent({ snapshot: !restored });
	if (seq !== selectionSeq || !sessionState.isCurrent(epoch, sessionId)) return;
	const turn = state.turns.get(`s:${sessionId}`);
	if (turn) {
		reconcileTurnMessages(turn);
		if (turn.status === "error" || turn.status === "stopped") {
			const lastUser = findUserMessageForTurn(turn);
			const terminal = terminalTurnEnd();
			if (turn.userPersisted && lastUser && terminal
				&& Number(terminal.seq) > Number(lastUser.seq)) {
				state.turns.delete(turn.key);
			}
		}
		if (turn.status === "streaming" || turn.status === "stopping") {
			if (turn.recovered && !turn.watchActive && !turn.finished) void watchRecoveredCall(turn);
		}
		emit("state");
	} else {
		// 页面恢复或切换回来时，本地可能没有 turn 对象；主动查一次 Host
		// 的 running call，避免只加载一次快照后丢失流式事件。
		void ensureRunningTurn(sessionId);
	}
}

// ensureRunningTurn 在选中会话时补一次 running call 发现。
async function ensureRunningTurn(sessionId) {
	const api = bridge();
	if (!sessionId || typeof api.listCalls !== "function") return;
	let payload;
	try {
		payload = await api.listCalls();
	} catch {
		return;
	}
	const call = (Array.isArray(payload?.calls) ? payload.calls : []).find((item) =>
		item
		&& String(item.session_id || "") === sessionId
		&& String(item.status || "") === "running"
		&& String(item.capability || "") === "loop"
		&& String(item.method || "") === "turn");
	if (call) recoverCall(call);
}

function findSession(id) {
	return state.sessions.find((session) => session?.session_id === id) || null;
}

let callLifecycleBound = false;

function findTurnByCall(callId) {
	for (const turn of state.turns.values()) {
		if (turn?.callId === callId) return turn;
	}
	return null;
}

function latestAssistantMessage() {
	return [...state.messages].reverse().find((message) => message?.role === "assistant") || null;
}

function messageMeta(message) {
	const meta = message?.meta;
	if (!meta) return {};
	if (typeof meta === "object") return meta;
	try {
		return JSON.parse(meta) || {};
	} catch {
		return {};
	}
}

function messageRequestID(message) {
	return String(messageMeta(message).request_id || messageMeta(message).requestId || "");
}

function messageTurnID(message) {
	return String(messageMeta(message).turn_id || messageMeta(message).turnId || "");
}

function findTurnBySessionId(id) {
	if (!id) return null;
	return state.turns.get(`s:${id}`) || null;
}

function findUserMessageForTurn(turn) {
	if (!turn) return null;
	const requestId = String(turn.requestId || "");
	const turnId = String(turn.turnId || "");
	// 外部调用方（评测脚本等）不写 request_id，且原文可能带尾随换行；
	// 统一按去空白文本对账，避免 pending echo 与落库消息同时显示。
	const text = String(turn.userText || "").trim();
	for (let i = state.messages.length - 1; i >= 0; i--) {
		const message = state.messages[i];
		if (message?.role !== "user") continue;
		const mid = messageRequestID(message);
		const mturn = messageTurnID(message);
		if (requestId && mid === requestId) return message;
		if (turnId && mturn === turnId) return message;
		if (!mid && String(message.text || "").trim() === text) return message;
	}
	return null;
}

function latestAssistantMessageForTurn(turn) {
	if (!turn) return latestAssistantMessage();
	const requestId = String(turn.requestId || "");
	const turnId = String(turn.turnId || "");
	for (let i = state.messages.length - 1; i >= 0; i--) {
		const message = state.messages[i];
		if (message?.role !== "assistant") continue;
		const step = Number(messageMeta(message).step);
		if (step && turn.progress?.step && step !== turn.progress.step) continue;
		const mid = messageRequestID(message);
		const mturn = messageTurnID(message);
		if (requestId && mid === requestId) return message;
		if (!requestId && !mid && turnId && mturn === turnId) return message;
	}
	return requestId ? null : latestAssistantMessage();
}

// A persisted assistant message covers every chunk up to its own end: chunks
// may already contain later steps when polling lags. Cut the draft at the last
// occurrence of the persisted text and keep only what streams after it.
function stripPersistedDraft(turn, last = latestAssistantMessageForTurn(turn)) {
	if (!turn || !last) return;
	turn.lastAssistantSeq = Math.max(Number(turn.lastAssistantSeq) || 0, Number(last.seq) || 0);
	const text = String(last.text || "");
	const reasoning = String(last.reasoning || "");
	const draftText = String(turn.assistantText || "");
	const draftReasoning = String(turn.assistantReasoning || "");
	if (text && draftText) {
		const index = draftText.lastIndexOf(text);
		if (index >= 0) turn.assistantText = draftText.slice(index + text.length);
	}
	if (reasoning && draftReasoning) {
		const index = draftReasoning.lastIndexOf(reasoning);
		if (index >= 0) turn.assistantReasoning = draftReasoning.slice(index + reasoning.length);
	}
}

// reconcileTurnMessages 用 durable 消息校准当前 turn：
// - user message 命中 request_id 后，pending echo 转正；
// - assistant message 命中后，草稿只保留尚未落库的后缀。
function reconcileTurnMessages(turn) {
	if (!turn) return;
	if (findUserMessageForTurn(turn)) turn.userPersisted = true;
	const assistant = latestAssistantMessageForTurn(turn);
	if (assistant) stripPersistedDraft(turn, assistant);
}

function bindCallLifecycle() {
	if (callLifecycleBound) return;
	const api = bridge();
	if (typeof api.onCall !== "function") return;
	callLifecycleBound = true;
	api.onCall((frame) => {
		const payload = frame?.payload && typeof frame.payload === "object" ? frame.payload : {};
		if (payload.phase !== "finished") return;
		const callId = String(payload.call_id || "");
		if (!callId) return;
		const turn = findTurnByCall(callId);
		if (!turn || !turn.recovered || turn.finished) return;
		void finishRecoveredTurn(turn, "done");
	});
}

// Rebuild page-local running turns from the host call registry. This is the
// only path that recovers a turn whose original HTTP stream belonged to a
// previous page instance.
async function recoverCalls() {
	const api = bridge();
	if (typeof api.listCalls !== "function") return;
	let payload;
	try {
		payload = await api.listCalls();
	} catch {
		return;
	}
	const calls = Array.isArray(payload?.calls) ? payload.calls : [];
	const statusByCall = new Map();
	for (const call of calls) {
		const callId = String(call?.call_id || "");
		if (callId) statusByCall.set(callId, String(call.status || ""));
	}
	for (const call of calls) {
		if (call?.capability !== "loop" || call?.method !== "turn") continue;
		if (String(call.status || "") !== "running") continue;
		const callId = String(call.call_id || "");
		if (!callId) continue;
		const request = call.request && typeof call.request === "object" ? call.request : {};
		// call.session_id 是 Host 从 loop.started 里固化到元数据的归属，
		// 即使 replay 被裁剪也不会丢；request.session_id 在新会话里是空串。
		const sessionId = String(call.session_id || request.session_id || "");
		const existing = findTurnByCall(callId) || (sessionId ? state.turns.get(`s:${sessionId}`) : null);
		if (existing) {
			if (existing.watchFailed && !existing.finished && !existing.watchActive) {
				existing.watchFailed = false;
				void watchRecoveredCall(existing);
			}
			continue;
		}
		recoverCall(call);
	}
	for (const turn of [...state.turns.values()]) {
		if (!turn?.recovered || turn.finished || !turn.callId) continue;
		const status = statusByCall.get(turn.callId);
		if (status === "running") continue;
		// Terminal or vanished host record: stop presenting a live draft. Its
		// durable messages (or turn_end) are the source of truth.
		void finishRecoveredTurn(turn, status ? "done" : "lost");
	}
}

function recoverCall(call) {
	const callId = String(call.call_id || "");
	const request = call.request && typeof call.request === "object" ? call.request : {};
	const sessionId = String(call.session_id || request.session_id || "");
	const key = sessionId ? `s:${sessionId}` : `new:${callId}`;
	if (state.turns.has(key) || findTurnByCall(callId)) return;
	const turn = {
		key,
		sessionId,
		workspace: request.workspace || findSession(sessionId)?.workspace,
		callId,
		requestId: String(request.request_id || ""),
		turnId: "",
		userText: String(request.user_input || "").trim(),
		assistantText: "",
		assistantReasoning: "",
		status: "streaming",
		error: "",
		errorCode: "",
		startedAt: Number(call.started_at) || Date.now(),
		userPersisted: false,
		lastAssistantSeq: 0,
		lastCallSeq: 0,
		recovered: true,
		replaying: false,
		finished: false,
		watchActive: false,
		watchFailed: false,
	};
	state.turns.set(key, turn);
	emit("state");
	if (sessionId && findSession(sessionId)) {
		rememberTab(sessionId);
		// 只为当前会话（或页面还没有活动会话时）建立 watch/数据绑定。
		// 其他 running 会话只保留 turn 状态，等用户切过去再 watch，
		// 避免多个长连接占满浏览器连接池。
		if (state.sessionId === sessionId || !state.sessionId) {
			void watchRecoveredCall(turn);
			void attachRecoveredSession(turn);
		}
	}
}

// attachRecoveredSession binds a recovered turn to its durable snapshot.
// The session id comes from call metadata, so this works even when the replay
// buffer no longer contains the loop.started event that announced it.
async function attachRecoveredSession(turn) {
	const sessionId = turn.sessionId;
	if (!sessionId || turn.finished || (turn.workspace && turn.workspace !== state.workspace)) return;
	await refreshSessions();
	if (turn.finished || !findSession(sessionId)) return;
	rememberTab(sessionId);
	if (state.sessionId === sessionId) {
		await refreshRecoveredSession(turn);
		return;
	}
	if (!state.sessionId && state.tabs.length <= 1) {
		// 全新的页面（没有恢复的标签页）：直接落到正在运行的会话。
		await selectSession(sessionId);
		return;
	}
	emit("state");
}

// 切换会话时释放非活动会话的 watch 长连接。Host 侧 call 不受影响，
// 切回来时会重新 watch 并从 lastCallSeq 续传。
function pauseInactiveWatches() {
	for (const turn of state.turns.values()) {
		if (!turn.recovered && turn.callId && turn.sessionId) {
			globalThis.LiteHarness?.setCallDetail?.(turn.callId,
				turn.sessionId === state.sessionId && !globalThis.document?.hidden);
		}
		if (!turn?.watchActive || !turn.sessionId) continue;
		if (turn.sessionId === state.sessionId && !globalThis.document?.hidden) continue;
		turn.watchFailed = true;
		turn.watchAbort?.abort();
	}
}

async function watchRecoveredCall(turn) {
	const api = bridge();
	if (typeof api.watchCall !== "function" || turn.finished) return;
	if (turn.watchActive || globalThis.document?.hidden) return;
	if (state.sessionId && turn.sessionId && state.sessionId !== turn.sessionId) return;
	clearTimeout(turn.watchRetry);
	turn.watchFailed = false;
	turn.watchActive = true;
	const controller = new AbortController();
	turn.watchAbort = controller;
	try {
		await api.watchCall(
			turn.callId,
			(frame) => handleRecoveredCallFrame(turn, frame),
			{ after: Number(turn.lastCallSeq) || 0, signal: controller.signal },
		);
		if (turn.finished || controller.signal.aborted) return;
		// 流断开不等于 Host call 结束。先核对 call 状态；仍在运行就交给
		// 延时重试 watch，而不是把 turn 删掉导致页面只能靠刷新恢复。
		if (await hostCallRunning(turn.callId)) {
			turn.watchFailed = true;
			emit("state");
			return;
		}
		await finishRecoveredTurn(turn, "closed");
	} catch (error) {
		if (turn.finished || controller.signal.aborted) return;
		turn.watchFailed = true;
		emit("state");
	} finally {
		turn.watchActive = false;
		if (turn.watchAbort === controller) turn.watchAbort = null;
		if (!turn.finished && turn.watchFailed && !globalThis.document?.hidden && state.sessionId === turn.sessionId) {
			turn.watchRetry = setTimeout(() => {
				if (state.turns.get(turn.key) === turn) void watchRecoveredCall(turn);
			}, 2000);
		}
	}
}

function updateTurnProgress(turn, payload) {
	const step = Number(payload.step) || 0;
	const previous = turn.progress?.step || 0;
	if (step < previous) return;
	// 每步单独维护流式草稿。下一步开始后，上一条内容以落库消息为准，
	// 计划门拦下的草稿不会与后续答复拼接。
	const changed = previous > 0 && step > previous;
	const hadDraft = turn.assistantText || turn.assistantReasoning;
	if (changed) {
		turn.assistantText = "";
		turn.assistantReasoning = "";
	}
	turn.progress = {
		step,
		maxSteps: Number(payload.max_steps) || 0,
		planDone: Number(payload.plan_done) || 0,
		planTotal: Number(payload.plan_total) || 0,
	};
	if (changed && hadDraft && !turn.replaying && turn.sessionId && currentTurn() === turn && !globalThis.document?.hidden) {
		void loadNewMessages(turn.sessionId);
	}
	emit("state");
}

function handleRecoveredCallFrame(turn, frame) {
	if (turn.finished) return;
	const type = String(frame?.type || "");
	if (type === "replay") {
		const startedAt = Number(frame.started_at);
		if (startedAt) turn.startedAt = startedAt;
		turn.replaying = true;
		if (frame.session_id) void bindRecoveredSession(turn, String(frame.session_id));
		if (frame.truncated) {
			turn.draftTruncated = true;
			// 裁剪后的 replay 只是半截草稿，拼进消息列表会造成重复或缺口：
			// 丢弃它，以持久化快照为准，只接收 replay_end 之后的增量。
			turn.assistantText = "";
			turn.assistantReasoning = "";
		}
		emit("state");
		return;
	}
	if (type === "replay_end") {
		turn.replaying = false;
		reconcileTurnMessages(turn);
		emit("state");
		return;
	}
	if (type === "ping") return;
	if (type === "result") {
		void finishRecoveredTurn(turn, frame.status === "failed" ? "error" : "done");
		return;
	}
	if (type !== "event") return;
	const seq = Number(frame.seq) || 0;
	if (seq > 0 && seq <= (turn.lastCallSeq || 0)) return;
	if (seq > 0) turn.lastCallSeq = seq;
	if (turn.replaying && turn.draftTruncated) return;
	const event = frame.event;
	if (!event || event.type !== "evt") return;
	let payload = event.payload;
	if (typeof payload === "string") {
		try {
			payload = JSON.parse(payload);
		} catch {
			payload = {};
		}
	}
	if (!payload || typeof payload !== "object") payload = {};
	if (event.method === "progress") return updateTurnProgress(turn, payload);
	if (event.method === "started") {
		if (payload.turn_id) turn.turnId = String(payload.turn_id);
		if (payload.request_id) turn.requestId = String(payload.request_id);
		const sessionId = String(payload.session_id || "");
		if (sessionId) void bindRecoveredSession(turn, sessionId);
		return;
	}
	if (event.method !== "chunk") return;
	const channel = payload.channel === "thinking" ? "thinking" : payload.channel === "content" ? "content" : "";
	const delta = typeof payload.delta === "string" ? payload.delta : "";
	if (!channel || !delta) return;
	if (channel === "thinking") turn.assistantReasoning += delta;
	else turn.assistantText += delta;
	if (currentTurn() === turn) emit("chunk", { key: turn.key, channel, delta });
}

async function bindRecoveredSession(turn, sessionId) {
	if (turn.finished || !sessionId || turn.sessionId === sessionId) return;
	adopt(turn, sessionId);
	await attachRecoveredSession(turn);
}

async function refreshRecoveredSession(turn) {
	const sessionId = turn.sessionId;
	if (!sessionId) return;
	const seq = selectionSeq;
	const epoch = sessionState.epoch;
	await Promise.all([
		loadMeta(sessionId, seq, epoch),
		loadNewMessages(sessionId, seq, epoch),
		loadNewFacts(sessionId, seq, epoch),
	]);
	if (seq !== selectionSeq || state.sessionId !== sessionId) return;
	reconcileTurnMessages(turn);
	emit("state");
}

async function finishRecoveredTurn(turn, reason) {
	if (!turn || turn.finished) return;
	turn.finished = true;
	clearTimeout(turn.watchRetry);
	turn.watchAbort?.abort();
	turn.watchAbort = null;
	const sessionId = turn.sessionId;
	if (sessionId && state.sessionId === sessionId) {
		await waitForIdleLoads();
		if (state.sessionId === sessionId) await refreshCurrent();
	}
	notifyTurnSettled(sessionId, reason);
	if (state.turns.get(turn.key) === turn) state.turns.delete(turn.key);
	emit("state");
	if (reason === "error" && sessionId && state.sessionId === sessionId) {
		// The terminal turn_end fact carries the user-visible error; nothing
		// page-local remains to render.
		emit("progress");
	}
}

// 同一会话的 meta / messages / facts 会被选择、恢复、推送并发刷新。
// token 只保护“加载中”状态归谁；数据是否落库由 epoch + sessionId 决定。
let metaLoadToken = 0;
let messagesLoadToken = 0;
let factsLoadToken = 0;

async function loadMeta(id, seq = selectionSeq, epoch = sessionState.epoch) {
	if (!sessionState.isCurrent(epoch, id)) return;
	const token = ++metaLoadToken;
	try {
		const info = await call("session", "info", { session_id: id });
		if (seq !== selectionSeq || token !== metaLoadToken || !sessionState.isCurrent(epoch, id)) return;
		if (olderSummary(info, state.meta)) return;
		const reset = state.meta?.history_id && info.history_id !== state.meta.history_id;
		state.meta = info;
		if (reset) requestCatchUp(info, true);
		// 不用 info.message_count 推进 totals：它只用于侧边栏计数。
		// 只有载入对应消息后才推进总数，避免“计数先涨、内容没加载”掩盖增量。
		// 用户已主动切换模型时不覆盖；meta 会在下一次发送后由 agent 同步。
		if (!state.modelTouched) {
			state.selectedModel = info.model || state.selectedModel || state.defaultModel;
		}
		emit("state");
	} catch (error) {
		if (seq === selectionSeq && token === metaLoadToken && sessionState.isCurrent(epoch, id)) {
			reportError(tr("会话信息", "Session details"), error);
		}
	}
}

async function loadMessages(id, seq, epoch, factsRequest) {
	const token = ++messagesLoadToken;
	if (!sessionState.isCurrent(epoch, id)) return;
	state.loading.messages = true;
	emit("state");
	try {
		// 完整的 facts 页已含全部消息及原图，避免再次传输、解析同一份 Base64。
		const page = await factsRequest;
		if (seq !== selectionSeq || token !== messagesLoadToken || !sessionState.isCurrent(epoch, id)) return;
		let payload;
		const rows = page?.history_id && Array.isArray(page.facts)
			? page.facts.filter(f => f.type === "message" && f.role) : null;
		const complete = rows && !page.has_more && page.facts.length === page.total;
		// 分页时只有同一历史、同一长度的摘要才能提供准确的消息总数。
		const knownTail = rows?.length && page.history_id === state.meta?.history_id &&
			page.total === state.meta.fact_count && state.meta.message_count >= rows.length;
		if (complete || knownTail) {
			const total = complete ? rows.length : state.meta.message_count;
			payload = {
				messages: rows.slice(-MESSAGE_PAGE).map(f => ({ ...f, text: f.text_content || "" })),
				total,
				has_more: total > Math.min(rows.length, MESSAGE_PAGE),
			};
		} else {
			payload = await call("session", "messages", { session_id: id, limit: MESSAGE_PAGE });
		}
		if (seq !== selectionSeq || token !== messagesLoadToken || !sessionState.isCurrent(epoch, id)) return;
		sessionState.installMessages(payload?.messages, {
			total: payload?.total,
			hasMore: payload?.has_more,
		});
		syncSessionState();
		reconcileTurnMessages(findTurnBySessionId(id));
		emit("state");
	} catch (error) {
		if (seq === selectionSeq && token === messagesLoadToken && sessionState.isCurrent(epoch, id)) {
			reportError(tr("消息", "Messages"), error);
		}
	} finally {
		if (seq === selectionSeq && token === messagesLoadToken && sessionState.isCurrent(epoch, id)) {
			state.loading.messages = false;
			queueMicrotask(drainChanges);
			emit("state");
		}
	}
}

const snapshotReads = new Map();

function readSnapshot(id) {
	const info = state.meta;
	const read = () => call("session", "facts", { session_id: id, limit: FACTS_PAGE });
	if (!info?.history_id || info.session_id !== id || info.revision == null) return read();
	// 在首屏返回前快速切出又切回时，共用相同版本的读取，不共用写入权限。
	const key = JSON.stringify([state.workspace, id, info.history_id, info.revision]);
	if (!snapshotReads.has(key)) {
		snapshotReads.set(key, read().finally(() => snapshotReads.delete(key)));
	}
	return snapshotReads.get(key);
}

async function loadFacts(id, seq = selectionSeq, epoch = sessionState.epoch) {
	const token = ++factsLoadToken;
	if (!sessionState.isCurrent(epoch, id)) return;
	state.loading.facts = true;
	emit("state");
	try {
		const payload = await readSnapshot(id);
		if (seq !== selectionSeq || token !== factsLoadToken || !sessionState.isCurrent(epoch, id)) return;
		sessionState.installFacts(payload?.facts, {
			total: payload?.total,
			hasMore: payload?.has_more,
		});
		syncSessionState();
		emit("state");
		return payload;
	} catch (error) {
		if (seq === selectionSeq && token === factsLoadToken && sessionState.isCurrent(epoch, id)) {
			reportError("Facts", error);
		}
	} finally {
		if (seq === selectionSeq && token === factsLoadToken && sessionState.isCurrent(epoch, id)) {
			state.loading.facts = false;
			queueMicrotask(drainChanges);
			emit("state");
		}
	}
}

// 首次加载取最新窗口。已有游标时，连续取完正向分页再统一更新总数。
async function loadDelta(id, kind, cursor, current) {
	const rows = [];
	for (;;) {
		const page = await call("session", kind, {
			session_id: id,
			...(cursor > 0 ? { after_seq: cursor } : {}),
			limit: FACTS_PAGE,
		});
		if (!current()) return null;
		const items = page?.[kind] || [];
		rows.push(...items);
		if (!cursor || !page?.has_more) return { ...page, [kind]: rows };
		const next = Number(items.at(-1)?.seq);
		if (!(next > cursor)) throw new Error(tr("会话增量游标未推进", "The session update cursor did not advance."));
		cursor = next;
	}
}

// loadNewMessages 从当前 message cursor 之后增量拉取；不替换已加载窗口。
async function loadNewMessages(id, seq = selectionSeq, epoch = sessionState.epoch) {
	if (!sessionState.isCurrent(epoch, id) || state.loading.messages) return null;
	const cursor = sessionState.messagesCursor;
	const token = ++messagesLoadToken;
	state.loading.messages = true;
	emit("state");
	try {
		const current = () => seq === selectionSeq && token === messagesLoadToken && sessionState.isCurrent(epoch, id);
		const payload = await loadDelta(id, "messages", cursor, current);
		if (!payload || !current()) return null;
		let added = 0;
		if (cursor > 0) {
			added = sessionState.mergeMessages(payload?.messages);
		} else {
			sessionState.installMessages(payload?.messages, {
				total: payload?.total,
				hasMore: payload?.has_more,
			});
			added = sessionState.messagesBySeq.size;
		}
		sessionState.setTotals({ messages: payload?.total });
		// after_seq 的 has_more 表示“还有更新的消息”，不是“还有更早历史”；
		// 不能覆盖 messagesHasMore，否则会隐藏加载更早按钮。
		if (cursor === 0) sessionState.setHasMore({ messages: payload?.has_more });
		syncSessionState();
		reconcileTurnMessages(findTurnBySessionId(id));
		if (added > 0) emit("state");
		return added;
	} catch (error) {
		if (seq === selectionSeq && token === messagesLoadToken && sessionState.isCurrent(epoch, id)) {
			reportError(tr("消息", "Messages"), error);
		}
		return null;
	} finally {
		if (seq === selectionSeq && token === messagesLoadToken && sessionState.isCurrent(epoch, id)) {
			state.loading.messages = false;
			queueMicrotask(drainChanges);
			emit("state");
		}
	}
}

// loadNewFacts 从当前 fact cursor 之后增量拉取；不替换已加载窗口。
async function loadNewFacts(id, seq = selectionSeq, epoch = sessionState.epoch) {
	if (!sessionState.isCurrent(epoch, id) || state.loading.facts) return null;
	const cursor = sessionState.factsCursor;
	const token = ++factsLoadToken;
	state.loading.facts = true;
	emit("state");
	try {
		const current = () => seq === selectionSeq && token === factsLoadToken && sessionState.isCurrent(epoch, id);
		const payload = await loadDelta(id, "facts", cursor, current);
		if (!payload || !current()) return null;
		let added = 0;
		if (cursor > 0) {
			added = sessionState.mergeFacts(payload?.facts);
		} else {
			sessionState.installFacts(payload?.facts, {
				total: payload?.total,
				hasMore: payload?.has_more,
			});
			added = sessionState.factsBySeq.size;
		}
		sessionState.setTotals({ facts: payload?.total });
		// 同上：after_seq 的 has_more 只表示还有更新的一页。
		if (cursor === 0) sessionState.setHasMore({ facts: payload?.has_more });
		syncSessionState();
		if (added > 0) {
			const incoming = Array.isArray(payload?.facts) ? payload.facts : [];
			if (incoming.some((fact) => fact?.type === "plan")) notifyPlanChanged(id);
			emit("state");
		}
		return added;
	} catch (error) {
		if (seq === selectionSeq && token === factsLoadToken && sessionState.isCurrent(epoch, id)) {
			reportError("Facts", error);
		}
		return null;
	} finally {
		if (seq === selectionSeq && token === factsLoadToken && sessionState.isCurrent(epoch, id)) {
			state.loading.facts = false;
			queueMicrotask(drainChanges);
			emit("state");
		}
	}
}

// loadEarlierMessages 取当前最早消息之前的一页并前插；返回新增条数。
export async function loadEarlierMessages() {
	if (!state.sessionId || !state.messagesHasMore || state.loading.messages) return 0;
	const oldest = Number(sessionState.messagesView()[0]?.seq) || 0;
	if (!oldest) return 0;
	const id = state.sessionId;
	const seq = selectionSeq;
	const epoch = sessionState.epoch;
	const token = ++messagesLoadToken;
	try {
		const payload = await call("session", "messages", {
			session_id: id,
			before_seq: oldest,
			limit: MESSAGE_PAGE,
		});
		if (seq !== selectionSeq || token !== messagesLoadToken || !sessionState.isCurrent(epoch, id)) return 0;
		const fresh = sessionState.prependMessages(payload?.messages);
		sessionState.setHasMore({ messages: payload?.has_more });
		sessionState.setTotals({ messages: payload?.total });
		syncSessionState();
		reconcileTurnMessages(findTurnBySessionId(id));
		emit("state");
		return fresh;
	} catch (error) {
		if (sessionState.isCurrent(epoch, id)) reportError(tr("更早消息", "Earlier messages"), error);
		return 0;
	}
}

// loadEarlierFacts 取当前最早 fact 之前的一页并前插；返回新增条数。
export async function loadEarlierFacts() {
	if (!state.sessionId || !state.factsHasMore || state.loading.facts) return 0;
	const oldest = Number(sessionState.factsView()[0]?.seq) || 0;
	if (!oldest) return 0;
	const id = state.sessionId;
	const seq = selectionSeq;
	const epoch = sessionState.epoch;
	const token = ++factsLoadToken;
	try {
		const payload = await call("session", "facts", {
			session_id: id,
			before_seq: oldest,
			limit: FACTS_PAGE,
		});
		if (seq !== selectionSeq || token !== factsLoadToken || !sessionState.isCurrent(epoch, id)) return 0;
		const fresh = sessionState.prependFacts(payload?.facts);
		sessionState.setHasMore({ facts: payload?.has_more });
		sessionState.setTotals({ facts: payload?.total });
		syncSessionState();
		emit("state");
		return fresh;
	} catch (error) {
		if (sessionState.isCurrent(epoch, id)) reportError(tr("更早记录", "Earlier events"), error);
		return 0;
	}
}

// waitForIdleLoads 等待进行中的分页/快照加载结束，避免 turn 结束时
// 增量请求被 in-flight 的加载挡住，导致最终消息没有及时落库。
async function waitForIdleLoads(timeoutMs = 2000) {
	const started = Date.now();
	while (Date.now() - started < timeoutMs) {
		if (!state.loading.messages && !state.loading.facts) return;
		await new Promise((resolve) => setTimeout(resolve, 50));
	}
}

export async function refreshCurrent({ snapshot = false } = {}) {
	if (!state.sessionId) return;
	const id = state.sessionId;
	const seq = selectionSeq;
	const epoch = sessionState.epoch;
	if (snapshot || sessionState.factsCursor === 0) {
		const facts = loadFacts(id, seq, epoch);
		await Promise.all([loadMeta(id, seq, epoch), loadMessages(id, seq, epoch, facts)]);
		return;
	}
	await Promise.all([
		loadMeta(id, seq, epoch),
		loadNewMessages(id, seq, epoch),
		loadNewFacts(id, seq, epoch),
	]);
}

async function manageWorkspace(scope, method, params) {
	if (state.loading.workspace) return false;
	state.loading.workspace = true;
	clearError();
	emit("state");
	try {
		const result = await call("workspace", method, params);
		const record = result.workspace;
		const path = record?.path || result.path;
		state.workspaces = state.workspaces.filter(item => item.path !== path);
		if (record) state.workspaces.unshift(record);
		if (changeWorkspace(result.selected ?? state.workspace)) {
			emit("state");
			if (state.workspace) {
				await refreshSessions();
				await restoreTabState();
			}
		}
		if (method === "create") notify(() => `${result.created ? tr("已添加工作区：", "Added workspace: ") : tr("已选择工作区：", "Selected workspace: ")}${record.name}`);
		if (method === "update") notify(() => tr("已重命名工作区", "Workspace renamed"));
		if (method === "delete") notify(() => tr("已移除工作区，文件和会话已保留", "Workspace removed. Files and sessions were kept."));
		return true;
	} catch (error) {
		reportError(scope, error);
		return false;
	} finally {
		state.loading.workspace = false;
		emit("state");
	}
}

export function selectWorkspace(path) {
	if (!path || path === state.workspace) return;
	return manageWorkspace(tr("切换工作区", "Switch workspace"), "select", { path });
}

export function addWorkspace(path, name = "") {
	return manageWorkspace(tr("添加工作区", "Add workspace"), "create", { path: path.trim(), name: name.trim() });
}

export function renameWorkspace(path, name) {
	return manageWorkspace(tr("重命名工作区", "Rename workspace"), "update", { path, name: name.trim() });
}

export function removeWorkspace(path) {
	return manageWorkspace(tr("移除工作区", "Remove workspace"), "delete", { path });
}

export async function pickWorkspaceDirectory() {
	clearError();
	try {
		const picked = await bridge().pickDirectory();
		if (!picked?.cancelled) return picked?.path;
	} catch (error) {
		reportError(tr("选择目录", "Choose folder"), error);
	}
}

export async function renameSession(id, title) {
	const value = String(title || "").trim();
	if (!value) return;
	clearError();
	try {
		await call("session", "update", { session_id: id, title: value });
		await refreshSessions();
		if (state.sessionId === id) await loadMeta(id, selectionSeq);
	} catch (error) {
		reportError(tr("重命名", "Rename"), error);
	}
}

export async function togglePin(id) {
	const session = findSession(id);
	if (!session) return;
	clearError();
	try {
		await call("session", "update", { session_id: id, pinned: !session.pinned });
		await refreshSessions();
	} catch (error) {
		reportError(tr("置顶", "Pin"), error);
	}
}

export async function deleteSession(id) {
	clearError();
	const target = String(id || "");
	const index = state.tabs.indexOf(target);
	const wasActive = state.sessionId === target;
	try {
		await call("session", "delete", { session_id: target });
		followUps.clear(target);
		state.tabs = state.tabs.filter((key) => key !== target);
		saveTabState();
		if (wasActive) {
			const fallback = state.tabs[index] ?? state.tabs[index - 1] ?? "";
			if (fallback === "") newChat();
			else await selectSession(fallback);
		}
		await refreshSessions();
	} catch (error) {
		reportError(tr("删除会话", "Delete session"), error);
	}
}

export function setFactsFilter(filter) {
	const next = ["all", "message", "other"].includes(filter) ? filter : "all";
	if (next === state.factsFilter) return;
	state.factsFilter = next;
	emit("state");
}

export function setSelectedModel(model) {
	const id = String(model || "");
	if (!id || id === state.selectedModel) return;
	state.selectedModel = id;
	state.modelTouched = true;
	emit("state");
}

// selectedModelForTurn 是发送时真正下发的模型：用户选择优先，
// 其次会话 meta，最后默认模型。会话内切换由 agent 写回 meta。
export function selectedModelForTurn() {
	return String(state.selectedModel
		|| state.meta?.model
		|| state.defaultModel
		|| "");
}

export function modelSupportsVision(modelId) {
	const id = String(modelId || selectedModelForTurn());
	const model = state.models.find((item) => String(item?.id || "") === id);
	return Boolean(model?.capabilities?.vision);
}

// maxImageBytes 与 agent 端 normalizeImageFiles 的上限一致（5MB）。
const maxImageBytes = 5 * 1024 * 1024;

// normalizeImageAttachments 校验并转换浏览器 File 为跨端 File 结构。
// 仅接受图片；读取为 base64 data 供 session 存储与 LLM 投递。
export async function normalizeImageAttachments(files) {
	if (!Array.isArray(files) || files.length === 0) return [];
	const out = [];
	for (const file of files) {
		if (file && typeof file === "object" && typeof file.data === "string") {
			// 已是结构化附件（如恢复的草稿），只做基本校验。
			if (String(file.mime || "").toLowerCase().startsWith("image/")) out.push(file);
			continue;
		}
		const name = String(file?.name || "image");
		const mime = String(file?.type || "");
		if (!mime.toLowerCase().startsWith("image/")) {
			throw new Error(`${tr("仅支持图片附件：", "Only image attachments are supported: ")}${name}`);
		}
		if (file.size > maxImageBytes) {
			throw new Error(`${tr("图片超过 5MB 上限：", "Image exceeds the 5 MB limit: ")}${name}`);
		}
		const data = await new Promise((resolve, reject) => {
			const reader = new FileReader();
			reader.onload = () => resolve(String(reader.result || "").split(",")[1] || "");
			reader.onerror = () => reject(new Error(`${tr("读取图片失败：", "Could not read image: ")}${name}`));
			reader.readAsDataURL(file);
		});
		out.push({ name, mime, data });
	}
	return out;
}

export function beginRollback(seq) {
	const value = Number(seq) || 0;
	if (value <= 0) return;
	autoFollowUpTurn = null;
	state.pendingRollbackSeq = value;
	emit("state");
}

export function cancelRollback() {
	if (!state.pendingRollbackSeq) return;
	state.pendingRollbackSeq = 0;
	emit("state");
}

// forkFrom 从指定 user message 创建分支会话并切换过去；原会话保持不动。
export async function forkFrom(seq) {
	const sessionId = state.sessionId;
	const value = Number(seq) || 0;
	if (!sessionId || value <= 0) return;
	clearError();
	try {
		const payload = await call("session", "fork", { session_id: sessionId, after_seq: value });
		const newId = String(payload?.session_id || "");
		if (!newId) throw new Error(tr("分支创建失败", "Could not create branch"));
		await refreshSessions();
		state.pendingRollbackSeq = 0;
		await selectSession(newId);
		notify(`${tr("已创建分支会话：", "Created branch: ")}${payload?.title || newId}`);
	} catch (error) {
		reportError(tr("分支回退", "Branch session"), error);
	}
}

let newTurnSeq = 0;

export function currentTurn() {
	if (state.sessionId) return state.turns.get(`s:${state.sessionId}`) || null;
	let latest = null;
	for (const turn of state.turns.values()) {
		if (turn.key.startsWith("new:") && (!turn.workspace || turn.workspace === state.workspace)) latest = turn;
	}
	return latest;
}

export function isSessionRunning(id) {
	const turn = state.turns.get(`s:${id}`);
	return !!turn && (turn.status === "streaming" || turn.status === "stopping");
}

export function isBusy() {
	const turn = currentTurn();
	return !!turn && (turn.status === "streaming" || turn.status === "stopping");
}

const followUps = new FollowUps(tabStorage());
let autoFollowUpTurn = null;

export function pendingFollowUps() {
	return followUps.items(state.sessionId);
}

export function followUpsActive() {
	return !!autoFollowUpTurn && autoFollowUpTurn === currentTurn();
}

export function queueFollowUp(text) {
	const input = String(text || "").trim();
	const turn = currentTurn();
	if (!input || !state.sessionId || state.pendingRollbackSeq || turn?.status !== "streaming") return false;
	if (!pendingFollowUps().length && !turn.recovered) autoFollowUpTurn = turn;
	followUps.add(state.sessionId, input);
	emit("state");
	return true;
}

export function removeFollowUp(item) {
	if (!followUps.remove(state.sessionId, item)) return false;
	if (!pendingFollowUps().length) autoFollowUpTurn = null;
	emit("state");
	return true;
}

export function pauseFollowUps() {
	autoFollowUpTurn = null;
	emit("state");
}

export function resumeFollowUps() {
	const first = pendingFollowUps()[0];
	if (!first || state.pendingRollbackSeq) return;
	if (!isBusy()) {
		void submitTurn(first.text, "", [], 0, first);
		return;
	}
	const turn = currentTurn();
	if (turn.status !== "streaming" || turn.recovered) return;
	autoFollowUpTurn = turn;
	emit("state");
}

function adopt(turn, sessionId) {
	if (!sessionId || turn.sessionId === sessionId) return;
	const wasNew = turn.key.startsWith("new:");
	const oldKey = turn.key;
	turn.sessionId = sessionId;
	turn.key = `s:${sessionId}`;
	state.turns.delete(oldKey);
	state.turns.set(turn.key, turn);
	if (wasNew && (!turn.workspace || turn.workspace === state.workspace)) {
		const newIndex = state.tabs.indexOf("");
		if (newIndex >= 0) {
			state.tabs.splice(newIndex, 1, sessionId);
		} else if (!state.tabs.includes(sessionId)) {
			state.tabs.push(sessionId);
		}
		state.tabs = normalizeTabs(state.tabs);
		if (!state.sessionId) state.sessionId = sessionId;
		saveTabState();
	}
	// 新会话从空 sessionId 绑定到真实 id 时，SessionState 也必须跟着换绑；
	// 否则 isCurrent(epoch, id) 永远为 false，增量消息/facts 全部被丢弃，
	// 界面只能看到 turn 草稿，刷新后才出现工具调用。
	if (state.sessionId === sessionId && sessionState.sessionId !== sessionId) {
		sessionState.reset(sessionId);
		syncSessionState();
	}
}

function terminalTurnEnd() {
	let latest = null;
	for (const fact of state.facts) {
		if (fact?.type !== "turn_end") continue;
		const status = String(fact.meta?.status || "");
		if (status !== "error" && status !== "cancelled") continue;
		if (!latest || Number(fact.seq) > Number(latest.seq)) latest = fact;
	}
	return latest;
}



// State carries summaries only. One active view can have outstanding reads.
// A newer notification must survive a concurrent snapshot or cursor read.
let pendingChange = null;
let changeRetry = 0;
let retryDelay = 250;

function requestCatchUp(info, snapshot = false) {
	if (state.sessionId !== info.session_id) return;
	const epoch = sessionState.epoch;
	pendingChange = { info, epoch, snapshot: snapshot || (pendingChange?.epoch === epoch && pendingChange.snapshot) };
	clearTimeout(changeRetry);
	retryDelay = 250;
	drainChanges();
}

function drainChanges() {
	if (!pendingChange || globalThis.document?.hidden) return;
	const { info, epoch, snapshot } = pendingChange;
	const id = info.session_id;
	if (!sessionState.isCurrent(epoch, id)) {
		pendingChange = null;
		return;
	}
	if (!snapshot && (state.loading.messages || state.loading.facts)) return;
	pendingChange = null;
	if (snapshot) {
		// Sequence numbers can be reused after rollback. Fence stale pages.
		sessionState.reset(id);
		syncSessionState();
		void refreshCurrent({ snapshot: true });
		return;
	}
	const jobs = [];
	if (info.message_count > sessionState.messagesTotal) jobs.push(loadNewMessages(id));
	if (info.fact_count > sessionState.factsTotal) jobs.push(loadNewFacts(id));
	if (!jobs.length) return;
	void Promise.all(jobs).then(results => {
		if (!results.includes(null) || !sessionState.isCurrent(epoch, id) || pendingChange) return;
		// Retry failed reads only. A healthy stream needs no timer.
		clearTimeout(changeRetry);
		changeRetry = setTimeout(() => {
			if (!sessionState.isCurrent(epoch, id) || pendingChange) return;
			pendingChange = { info: state.meta || info, epoch, snapshot: false };
			drainChanges();
		}, retryDelay);
		retryDelay = Math.min(30000, retryDelay * 2);
	});
}

globalThis.document?.addEventListener?.("visibilitychange", () => {
	pauseInactiveWatches();
	const turn = currentTurn();
	if (turn?.recovered && !globalThis.document.hidden) void watchRecoveredCall(turn);
	drainChanges();
});

function olderSummary(info, previous) {
	return previous && info.history_id === previous.history_id && info.revision < previous.revision;
}

function compareSessions(a, b) {
	return Number(!!b.pinned) - Number(!!a.pinned) || b.last_ts - a.last_ts ||
		b.created_at - a.created_at || b.session_id.localeCompare(a.session_id);
}

export function applySessionChanges(batch) {
	if (batch?.resync) return resync();
	const deleted = new Set(batch?.deleted || []);
	const updates = (batch?.sessions || []).filter(info => info.session_id && info.workspace === state.workspace);
	if (!updates.length && !deleted.size) return;
	const byID = new Map(state.sessions.map(item => [item.session_id, item]));
	let changed = false;
	for (const id of deleted) {
		recentViews.delete(id);
		listing?.changes.set(id, null);
		if (byID.delete(id)) changed = true;
	}
	for (const info of updates) {
		const id = info.session_id;
		const previous = byID.get(id);
		if (olderSummary(info, previous)) continue;
		listing?.changes.set(id, info);
		if (id === state.sessionId && !olderSummary(info, state.meta)) {
			const reset = state.meta?.history_id && info.history_id !== state.meta.history_id;
			metaLoadToken++;
			state.meta = info;
			if (!state.modelTouched) state.selectedModel = info.model || state.selectedModel || state.defaultModel;
			requestCatchUp(info, reset);
		}
		if (previous && previous.history_id === info.history_id && previous.revision === info.revision) continue;
		byID.set(id, info);
		changed = true;
		if (info.origin === "subagent" && info.parent_session_id === state.sessionId) {
			globalThis.dispatchEvent?.(new CustomEvent("liteharness:child-summary", { detail: info }));
		}
	}
	if (!changed) return;
	state.sessions = [...byID.values()].sort(compareSessions);
	if (deleted.size) void pruneTabs();
	emit("state");
}

export function sendTurn(text, model = "", files = [], rollbackSeq = 0) {
	return submitTurn(text, model, files, rollbackSeq);
}

async function submitTurn(text, model, files, rollbackSeq, queuedItem) {
	const input = String(text || "").trim();
	if (!input || isBusy()) return false;
	const workspace = state.meta?.workspace || state.workspace;
	if (!workspace) {
		reportError(tr("发送", "Send"), new Error(tr("请先选择工作区", "Select a workspace first.")));
		return false;
	}
	clearError();

	// 通过发送前检查后同步取出队首，不能消费回退标记或重复发送同一条。
	if (queuedItem && (state.pendingRollbackSeq || pendingFollowUps()[0] !== queuedItem
		|| !followUps.remove(state.sessionId, queuedItem))) return false;
	const previous = currentTurn();
	if (previous) state.turns.delete(previous.key);

	const sessionId = state.sessionId;
	const selectedModel = String(model || selectedModelForTurn());
	const attachments = Array.isArray(files) ? files : [];
	const boundary = Number(rollbackSeq) || Number(state.pendingRollbackSeq) || 0;
	// 回退标记随本次请求消费；失败时用户需重新点「重新开始」。
	state.pendingRollbackSeq = 0;
	const key = sessionId ? `s:${sessionId}` : `new:${++newTurnSeq}`;
	const requestId = newRequestID();
	const turn = {
		key,
		sessionId,
		workspace,
		callId: "",
		requestId,
		turnId: "",
		userText: input,
		assistantText: "",
		assistantReasoning: "",
		status: "streaming",
		error: "",
		errorCode: "",
		startedAt: Date.now(),
		userPersisted: false,
		lastAssistantSeq: 0,
		lastCallSeq: 0,
		recovered: false,
		finished: false,
	};
	state.turns.set(key, turn);
	autoFollowUpTurn = queuedItem && pendingFollowUps().length ? turn : null;
	emit("state");

	try {
		const result = await bridge().call(
			"loop",
			"turn",
			{
				workspace,
				session_id: sessionId,
				user_input: input,
				compact_result: true,
				model: selectedModel,
				request_id: requestId,
				...(attachments.length ? { files: attachments } : {}),
				...(boundary > 0 ? { rollback_seq: boundary } : {}),
			},
			(event) => {
				const payload = event?.payload || {};
				if (event?.id && !turn.callId) turn.callId = String(event.id);
				if (event?.method === "started" && payload.session_id) {
					if (payload.turn_id) turn.turnId = String(payload.turn_id);
					if (payload.request_id) turn.requestId = String(payload.request_id);
					adopt(turn, String(payload.session_id));
					pauseInactiveWatches();
					emit("state");
					// 新会话在 started 时已有 baseline facts；先加载一次，
					// 避免记录面板在整个 turn 内显示“还没有 facts”。
					if (state.sessionId === turn.sessionId && !globalThis.document?.hidden) {
						void refreshCurrent({ snapshot: boundary > 0 });
					}
					return;
				}
				if (event?.method === "progress") {
					updateTurnProgress(turn, payload);
					return;
				}
				if (event?.method !== "chunk") return;
				const channel = payload.channel === "thinking" ? "thinking" : payload.channel === "content" ? "content" : "";
				if (!channel) return;
				const delta = typeof payload.delta === "string" ? payload.delta : "";
				if (!delta) return;
				if (channel === "thinking") turn.assistantReasoning += delta;
				else turn.assistantText += delta;
				if (currentTurn() === turn) emit("chunk", { key: turn.key, channel, delta });
			},
		);

		const resultId = typeof result?.session_id === "string" && result.session_id
			? result.session_id
			: turn.sessionId;
		if (resultId) adopt(turn, resultId);
		const assistantMessages = Array.isArray(result?.messages)
			? result.messages.filter((message) => message?.role === "assistant")
			: [];
		// 只把本轮最后一条 assistant 消息作为草稿。整轮拼接会让多步工具调用
		// 的文字全部堆到会话末尾；之前的步骤已经按顺序落库渲染。
		const finalAssistant = [...assistantMessages].reverse().find((message) =>
			String(message.text || "").trim() || String(message.reasoning || "").trim());
		if (finalAssistant) {
			turn.assistantText = String(finalAssistant.text || "").trim();
			turn.assistantReasoning = String(finalAssistant.reasoning || "").trim();
		}
		turn.status = "done";
		reconcileTurnMessages(turn);
		// 模型已由 agent 写回 session meta，解除本地选择的保护。
		if (currentTurn() === turn) state.modelTouched = false;
		emit("state");

		// A short turn can finish before the coalesced create notification.
		if (resultId && currentTurn() === turn && !findSession(resultId)) await refreshSessions();
		if (resultId && currentTurn() === turn) {
			await waitForIdleLoads();
			if (currentTurn() === turn) await refreshCurrent({ snapshot: boundary > 0 });
			reconcileTurnMessages(turn);
		}
		notifyTurnSettled(resultId, "done");
		if (autoFollowUpTurn === turn) {
			autoFollowUpTurn = null;
			if (resultId === state.sessionId && currentTurn() === turn) resumeFollowUps();
		}
		// 只有 durable assistant 消息已经落地（或草稿为空）才移除 turn；
		// 否则保留最终草稿，避免增量尚未加载时内容从界面消失。
		const durableAssistant = latestAssistantMessageForTurn(turn);
		if (state.turns.get(turn.key) === turn && (currentTurn() !== turn || durableAssistant || (!turn.assistantText && !turn.assistantReasoning))) {
			state.turns.delete(turn.key);
		}
		emit("state");
	} catch (error) {
		const cancelled = error?.code === "call_cancelled" || turn.status === "stopping";
		// 浏览器的 job HTTP 流断开时，Host 侧 turn 可能还在继续。此时
		// 不要把它标成 error 或删除，改为恢复 watch 并同步已落库消息。
		const running = !cancelled && turn.callId && await hostCallRunning(turn.callId);
		// 核对 Host 状态期间也可能有新追问入队，核对结束后再解除自动发送。
		if (autoFollowUpTurn === turn) autoFollowUpTurn = null;
		if (running) {
			turn.recovered = true;
			turn.watchFailed = false;
			turn.finished = false;
			emit("state");
			void watchRecoveredCall(turn);
			return true;
		}
		const stopped = cancelled || turn.status === "stopping";
		turn.status = stopped ? "stopped" : "error";
		turn.error = stopped ? "" : errorMessage(error);
		turn.errorCode = stopped ? "" : errorCode(error);
		emit("state");
		if (turn.sessionId && currentTurn() === turn) {
			await waitForIdleLoads();
			if (currentTurn() === turn) await refreshCurrent({ snapshot: boundary > 0 });
			reconcileTurnMessages(turn);
		}
		notifyTurnSettled(turn.sessionId, turn.status);
		const lastUser = findUserMessageForTurn(turn);
		const terminal = terminalTurnEnd();
		const persisted = Boolean(
			turn.userPersisted
			&& lastUser
			&& terminal
			&& Number(terminal.seq) > Number(lastUser.seq));
		const visible = turn.sessionId ? state.sessionId === turn.sessionId : state.sessionId === "";
		if (persisted && state.turns.get(turn.key) === turn) {
			state.turns.delete(turn.key);
			emit("state");
		} else {
			emit("state");
			if (visible && stopped) notify(() => tr("已停止生成", "Generation stopped"));
		}
	}
	return true;
}

export async function stopTurn() {
	const turn = currentTurn();
	if (!turn || turn.status !== "streaming") return;
	if (!turn.sessionId) {
		reportError(tr("停止", "Stop"), new Error(tr("会话尚未建立，无法停止", "Cannot stop before the session starts.")));
		return;
	}
	turn.status = "stopping";
	autoFollowUpTurn = null;
	emit("state");
	try {
		await call("loop", "cancel", { session_id: turn.sessionId });
	} catch (error) {
		turn.status = "streaming";
		reportError(tr("停止", "Stop"), error);
	}
}

export function workspaceLabel(path = state.workspace) {
	const workspace = state.workspaces.find((entry) => entry.path === path);
	if (workspace?.name) return workspace.name;
	const parts = String(path || "").split(/[\\/]+/).filter(Boolean);
	return parts.length ? parts[parts.length - 1] : tr("未选择工作区", "No workspace selected");
}
