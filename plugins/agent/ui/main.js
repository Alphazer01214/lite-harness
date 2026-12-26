// Agent 计划入口：与子代理 / MCP 面板一致，dock 上只放一个按钮，
// 点击后用原生 dialog 展开完整计划。顶部和底部都可以挂载同一个组件。
// 与 Session UI 只通过 liteharness:session-changed 信号协作，不共享 store。
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat } from "/platform/ui/lit.js";

let language = "zh-CN";

function useLocale(locale) {
	language = locale;
}

function tr(zh, en) {
	return language === "en" ? en : zh;
}

const ACTIVE_SESSION_EVENT = "liteharness:session-changed";
const ACTIVE_SESSION_REQUEST = "liteharness:session-request";
const TURN_SETTLED_EVENT = "liteharness:turn-settled";
const PLAN_CHANGED_EVENT = "liteharness:plan-changed";

const STYLES = css`
	:host {
		display: block;
		color: var(--la-text, #1f2329);
	}
	.dock {
		display: flex;
		align-items: center;
		padding: 2px 6px;
	}
	.dock-button {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		padding: 3px 9px;
		border: 1px solid var(--la-border, #e5e8ec);
		border-radius: 7px;
		background: var(--la-panel, #fff);
		color: var(--la-muted, #7a828d);
		font-size: 12px;
		cursor: pointer;
	}
	.dock-button:hover {
		background: var(--la-hover, #eef1f4);
		color: var(--la-text, #1f2329);
	}
	.dock-button[aria-expanded="true"] {
		border-color: var(--la-accent, #4d6bfe);
		background: var(--la-accent-soft, rgba(77, 107, 254, 0.14));
		color: var(--la-accent-strong, #2f4bd8);
	}
	.badge {
		font-variant-numeric: tabular-nums;
	}
	.plan-dialog {
		width: min(620px, calc(100vw - 48px));
		max-height: min(70vh, 640px);
		padding: 0;
		border: 1px solid var(--la-border, #e5e8ec);
		border-radius: 12px;
		background: var(--la-panel, #fff);
		color: var(--la-text, #1f2329);
		box-shadow: 0 18px 48px rgba(15, 17, 21, 0.24);
	}
	.plan-dialog::backdrop {
		background: rgba(15, 17, 21, 0.42);
		backdrop-filter: blur(3px);
	}
	.panel {
		display: flex;
		flex-direction: column;
		gap: 8px;
		padding: 14px 16px 16px;
	}
	.head {
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.title {
		margin: 0;
		font-size: 14px;
		font-weight: 600;
	}
	.progress {
		font-size: 12px;
		color: var(--la-muted, #7a828d);
		font-variant-numeric: tabular-nums;
	}
	.actions {
		margin-left: auto;
		display: flex;
		gap: 6px;
	}
	.actions button {
		padding: 3px 9px;
		border: 1px solid var(--la-border, #e5e8ec);
		border-radius: 6px;
		background: var(--la-panel, #fff);
		color: inherit;
		font-size: 12px;
		cursor: pointer;
	}
	.actions button:hover:not(:disabled) {
		background: var(--la-hover, #eef1f4);
	}
	.actions button:disabled { opacity: .5; cursor: default; }
	.close { padding: 2px 8px; font-size: 15px; line-height: 1.2; }
	.items {
		list-style: none;
		display: flex;
		flex-direction: column;
		gap: 6px;
		margin: 2px 0 0;
		padding: 0;
	}
	.item {
		display: flex;
		align-items: flex-start;
		gap: 8px;
		font-size: 13px;
		line-height: 1.5;
	}
	.dot {
		flex: none;
		width: 8px;
		height: 8px;
		margin-top: 5px;
		border-radius: 50%;
		background: var(--la-border-strong, #d6dbe2);
	}
	.item.completed .dot { background: var(--la-success, #1a7f37); }
	.item.in_progress .dot {
		background: var(--la-accent, #4d6bfe);
		box-shadow: 0 0 0 3px var(--la-accent-soft, rgba(77, 107, 254, 0.14));
	}
	.text { flex: 1; word-break: break-word; }
	.item.completed .text {
		color: var(--la-muted, #7a828d);
		text-decoration: line-through;
	}
	.status {
		flex: none;
		color: var(--la-muted, #7a828d);
		font-size: 11px;
	}
	.note {
		padding-top: 8px;
		border-top: 1px dashed var(--la-border, #e5e8ec);
		color: var(--la-muted, #7a828d);
		font-size: 12px;
	}
	.empty {
		color: var(--la-muted, #7a828d);
		font-size: 12px;
	}
	.error { color: var(--la-danger, #b42318); }
`;

function statusLabel(status) {
	if (status === "completed") return tr("已完成", "Completed");
	if (status === "in_progress") return tr("进行中", "In progress");
	return tr("待办", "Pending");
}

class AgentPlanPanel extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		this.requestUpdate();
	}

	static tabTitle = "任务计划";
	static tabOrder = 10;

	static properties = {
		sessionId: { state: true },
		plan: { state: true },
		loading: { state: true },
		error: { state: true },
		dialogOpen: { state: true },
	};

	static styles = STYLES;

	constructor() {
		super();
		this.sessionId = "";
		this.plan = null;
		this.loading = false;
		this.error = "";
		this.dialogOpen = false;
		this.loadSeq = 0;
	}

	connectedCallback() {
		super.connectedCallback();
		globalThis.addEventListener?.(ACTIVE_SESSION_EVENT, this.#onSessionChanged);
		globalThis.addEventListener?.("liteharness:plan-open", this.#onPlanOpen);
		globalThis.addEventListener?.(TURN_SETTLED_EVENT, this.#onTurnSettled);
		globalThis.addEventListener?.(PLAN_CHANGED_EVENT, this.#onPlanChanged);
		this.#requestActiveSession();
	}

	disconnectedCallback() {
		globalThis.removeEventListener?.(ACTIVE_SESSION_EVENT, this.#onSessionChanged);
		globalThis.removeEventListener?.("liteharness:plan-open", this.#onPlanOpen);
		globalThis.removeEventListener?.(TURN_SETTLED_EVENT, this.#onTurnSettled);
		globalThis.removeEventListener?.(PLAN_CHANGED_EVENT, this.#onPlanChanged);
		this.plan = null;
		this.#notifyPlanState();
		super.disconnectedCallback();
	}

	#onPlanOpen = () => this.openDialog();

	get dialog() {
		return this.renderRoot?.querySelector("dialog.plan-dialog") ?? null;
	}

	openDialog() {
		this.dialogOpen = true;
		const dialog = this.dialog;
		if (dialog && !dialog.open) dialog.showModal();
		void this.#load();
	}

	closeDialog() {
		this.dialog?.close();
		this.dialogOpen = false;
	}

	#onSessionChanged = (event) => {
		const id = String(event?.detail?.session_id || "");
		this.#applySession(id);
	};

	// plan 面板不再 2 秒轮询：只在 turn 结束或 Session UI 发现新 plan fact 时拉取。
	#onTurnSettled = (event) => {
		const id = String(event?.detail?.session_id || "");
		if (id && id !== this.sessionId) return;
		if (this.sessionId) void this.#load();
	};

	#onPlanChanged = (event) => {
		const id = String(event?.detail?.session_id || "");
		if (id && id !== this.sessionId) return;
		if (this.sessionId) void this.#load();
	};

	#requestActiveSession() {
		try {
			globalThis.dispatchEvent?.(new CustomEvent(ACTIVE_SESSION_REQUEST));
		} catch {
			// Session UI may mount after this panel; its next change notification wins.
		}
	}

	#applySession(id) {
		if (id === this.sessionId) return;
		this.sessionId = id;
		this.plan = null;
		this.error = "";
		this.loadSeq += 1;
		this.#notifyPlanState();
		if (id) void this.#load();
	}

	#notifyPlanState() {
		const plan = this.plan;
		const completed = plan ? plan.items.filter((item) => item.status === "completed").length : 0;
		try {
			globalThis.dispatchEvent?.(new CustomEvent("liteharness:plan-state", {
				detail: {
					has_plan: Boolean(plan),
					completed,
					total: plan ? plan.items.length : 0,
				},
			}));
		} catch {
			// The Host topbar is optional; a failed event must not break the dock.
		}
	}

	async #load() {
		const id = this.sessionId;
		if (!id) return;
		const seq = ++this.loadSeq;
		const api = this.bridge;
		if (!api) return;
		this.loading = true;
		try {
			const payload = await api.call("plan", "get", { session_id: id });
			if (seq !== this.loadSeq || id !== this.sessionId) return;
			this.plan = normalizePlan(payload?.plan);
			this.error = "";
			this.#notifyPlanState();
		} catch (error) {
			if (seq !== this.loadSeq || id !== this.sessionId) return;
			this.error = error instanceof Error ? error.message : String(error);
		} finally {
			if (seq === this.loadSeq) this.loading = false;
		}
	}

	render() {
		const plan = this.plan;
		const completed = plan?.items?.filter((item) => item.status === "completed").length || 0;
		return html`
			<div class="dock">
				<button
					type="button"
					class="dock-button"
					aria-haspopup="dialog"
					aria-expanded=${this.dialogOpen ? "true" : "false"}
					@click=${() => this.openDialog()}
				>
					${tr("任务计划", "Task plan")}
					${plan ? html`<span class="badge">${completed}/${plan.items.length}</span>` : null}
				</button>
			</div>
			<dialog
				class="plan-dialog"
				aria-label=${tr("任务计划", "Task plan")}
				@close=${() => { this.dialogOpen = false; }}
			>
				<div class="panel">
					<div class="head">
						<h3 class="title">${tr("任务计划", "Task plan")}</h3>
						${plan ? html`<span class="progress">${completed}/${plan.items.length}</span>` : null}
						<div class="actions">
							<button type="button" ?disabled=${!this.sessionId || this.loading} @click=${() => this.#load()}>
								${tr("刷新", "Refresh")}
							</button>
							<button type="button" class="close" aria-label=${tr("关闭", "Close")} @click=${() => this.closeDialog()}>×</button>
						</div>
					</div>
					${this.error ? html`<span class="empty error">${tr("读取计划失败：", "Could not load plan: ")}${this.error}</span>` : null}
					${!this.sessionId
						? html`<span class="empty">${tr("暂无活动会话。", "No active session.")}</span>`
						: !plan
							? html`<span class="empty">${tr("暂无计划。多步任务开始后会显示在这里。", "No plan yet. Multi-step tasks will appear here.")}</span>`
							: html`
								<ul class="items">
									${repeat(plan.items, (item) => item.id, (item) => html`
										<li class=${`item ${item.status}`}>
											<span class="dot" aria-hidden="true"></span>
											<span class="text">${item.text}</span>
											<span class="status">${statusLabel(item.status)}</span>
										</li>
									`)}
								</ul>
								${plan.note ? html`<span class="note">${plan.note}</span>` : null}
							`}
				</div>
			</dialog>
		`;
	}
}

function normalizePlan(plan) {
	if (!plan || !Array.isArray(plan.items)) return null;
	const items = plan.items
		.filter((item) => item && String(item.text || "").trim())
		.map((item, index) => ({
			id: String(item.id || index + 1),
			text: String(item.text || "").trim(),
			status: normalizeStatus(item.status),
		}));
	if (items.length === 0) return null;
	return {
		items,
		note: String(plan.note || ""),
		turn_id: String(plan.turn_id || ""),
	};
}

function normalizeStatus(value) {
	const status = String(value || "").toLowerCase();
	if (status === "completed" || status === "complete" || status === "done") return "completed";
	if (status === "in_progress" || status === "doing" || status === "active") return "in_progress";
	return "pending";
}

if (!customElements.get("agent-plan")) {
	customElements.define("agent-plan", AgentPlanPanel);
}
