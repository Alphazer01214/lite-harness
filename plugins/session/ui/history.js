import { tr, useLocale } from "./i18n.js";
// 会话历史面板（Lit 重写）：会话/子会话用 keyed repeat 渲染，
// 只有列表数据（会话、查询、展开、运行状态）真正变化时才重新渲染。
import { PluginElement } from "/platform/ui/base.js";
import { html, nothing, repeat } from "/platform/ui/lit.js";
import { relativeTime, dayBucket, shortPath } from "./dom.js";
import { icon } from "./icons.js";
import { HISTORY_STYLES } from "./styles.js";
import {
	state,
	on,
	init,
	resync as storeResync,
	selectSession,
	newChat,
	selectWorkspace,
	addWorkspace,
	pickWorkspaceDirectory,
	renameWorkspace,
	removeWorkspace,
	renameSession,
	togglePin,
	deleteSession,
	isSessionRunning,
	clearError,
	notify,
} from "./store.js";

function sessionTitle(session) {
	return String(session?.title || "").trim() || tr("未命名会话", "Untitled chat");
}

function sessionTimestamp(session) {
	return Number(session?.last_ts || session?.created_at || 0);
}

function sessionMeta(session, childCount = 0) {
	const count = Number(session?.fact_count) || 0;
	const parts = [count > 0 ? `${count}${tr(" 条记录", count === 1 ? " event" : " events")}` : tr("空会话", "Empty chat")];
	if (childCount > 0) parts.push(`${childCount}${tr(" 个子会话", childCount === 1 ? " child session" : " child sessions")}`);
	const time = relativeTime(sessionTimestamp(session));
	if (time) parts.push(time);
	return parts.join(" · ");
}

function buildTree(sessions) {
	const byId = new Map();
	for (const session of sessions) byId.set(session.session_id, session);
	const childrenOf = new Map();
	const roots = [];
	for (const session of sessions) {
		const parentId = String(session.parent_session_id || "");
		const parent = parentId ? byId.get(parentId) : null;
		if (parent && parent.session_id !== session.session_id) {
			const kids = childrenOf.get(parent.session_id);
			if (kids) kids.push(session);
			else childrenOf.set(parent.session_id, [session]);
		} else {
			roots.push(session);
		}
	}
	// 子会话按创建时间正序排列，父会话的下级按委派顺序阅读。
	for (const kids of childrenOf.values()) {
		kids.sort((a, b) => (Number(a.created_at) || 0) - (Number(b.created_at) || 0)
			|| String(a.session_id).localeCompare(String(b.session_id)));
	}
	return { roots, childrenOf };
}

// 搜索命中的会话保留其祖先路径，并展开命中节点的整棵子树。
function searchVisible(sessions, childrenOf, query) {
	if (!query) return null;
	const byId = new Map();
	for (const session of sessions) byId.set(session.session_id, session);
	const direct = sessions.filter((session) => sessionTitle(session).toLowerCase().includes(query));
	const visible = new Set();
	for (const session of direct) {
		let cursor = session;
		while (cursor && !visible.has(cursor.session_id)) {
			visible.add(cursor.session_id);
			cursor = byId.get(cursor.parent_session_id);
		}
	}
	const stack = direct.map((session) => session.session_id);
	while (stack.length) {
		const kids = childrenOf.get(stack.pop()) || [];
		for (const kid of kids) {
			if (visible.has(kid.session_id)) continue;
			visible.add(kid.session_id);
			stack.push(kid.session_id);
		}
	}
	return visible;
}

export class SessionHistory extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		this.requestUpdate();
	}

	static styles = HISTORY_STYLES;

	#workspaceAction = "";
	#workspaceTarget = "";
	#sig = "";
	#dirty = false;
	#observer = null;
	#ui = null;

	constructor() {
		super();
		this.off = [];
		this.query = "";
		this.editing = "";
		this.confirming = "";
		this.collapsed = new Set();
		this.#ui = {
			plus15: icon("plus", 15),
			folder: icon("folder", 16),
			edit: icon("edit", 15),
			trash: icon("trash", 15),
			search: icon("search", 14),
			x12: icon("x", 12),
		};
	}

	connectedCallback() {
		super.connectedCallback();
		this.off.push(on("state", () => this.#onState()));
		this.off.push(on("progress", () => this.#onState()));
		this.#observer = new MutationObserver(() => this.#onVisibility());
		this.#observer.observe(this, { attributes: true, attributeFilter: ["hidden"] });
		this.addEventListener("liteharness:tab-show", this.#onVisibility);
		this.#sig = this.#signature();
		init();
	}

	disconnectedCallback() {
		this.removeEventListener("liteharness:tab-show", this.#onVisibility);
		this.#observer?.disconnect();
		this.#observer = null;
		for (const off of this.off) off();
		this.off = [];
		super.disconnectedCallback();
	}

	resync() {
		return storeResync();
	}

	// 隐藏面板只记脏标记，激活时再渲染一次。
	#onVisibility = () => {
		if (this.hidden || !this.isConnected) return;
		if (this.#dirty) {
			this.#dirty = false;
			this.requestUpdate();
		}
	};

	#schedule() {
		if (!this.isConnected) return;
		if (this.hidden) {
			this.#dirty = true;
			return;
		}
		this.requestUpdate();
	}

	#touch() {
		this.requestUpdate();
	}

	#onState() {
		if (this.#workspaceTarget !== state.workspace && this.#workspaceAction !== "add") {
			this.#workspaceAction = "";
		}
		const sig = this.#signature();
		if (sig === this.#sig) return;
		this.#sig = sig;
		this.#schedule();
	}

	// 列表签名覆盖渲染读到的全部外部状态，避免无关 state 事件触发重排。
	#signature() {
		return JSON.stringify({
			workspace: state.workspace,
			workspaceBusy: state.loading.workspace,
			workspaces: state.workspaces.map((workspace) => `${workspace.path}\u0000${workspace.name || ""}`),
			error: state.error,
			notice: state.notice,
			query: this.query,
			editing: this.editing,
			confirming: this.confirming,
			active: state.sessionId,
			loading: state.loading.sessions && state.sessions.length === 0,
			collapsed: [...this.collapsed].sort(),
			sessions: state.sessions.map((session) => [
				session.session_id,
				session.parent_session_id || "",
				session.origin || "",
				session.title || "",
				!!session.pinned,
				Number(session.fact_count) || 0,
				Number(session.last_ts || session.created_at) || 0,
				isSessionRunning(session.session_id),
			]),
		});
	}

	// ---- 渲染 ---------------------------------------------------------------

	render() {
		return html`
			<div class="history">
				<div class="head">
					<div class="eyebrow">
						<span>${tr("会话", "Sessions")}</span>
						<span class="count">${state.sessions.length}</span>
					</div>
					<button class="new-chat" type="button" @click=${this.#onNewChat}>
						${this.#ui.plus15}
						<span>${tr("新建会话", "New chat")}</span>
					</button>
					${this.#workspaceTpl()}
				</div>
				<div class="search">
					${this.#ui.search}
					<input type="search" placeholder=${tr("搜索会话", "Search sessions")} aria-label=${tr("搜索会话", "Search sessions")}
						@input=${this.#onSearchInput} @keydown=${this.#onSearchKey} />
				</div>
				${this.#listTpl()}
				${this.#statusTpl()}
			</div>
		`;
	}

	#workspaceTpl() {
		const workspaces = Array.isArray(state.workspaces) ? state.workspaces : [];
		const current = workspaces.find(item => item.path === state.workspace);
		const busy = state.loading.workspace;
		const action = this.#workspaceAction;
		const adding = action === "add";
		const removing = action === "remove";
		const label = adding ? tr("添加", "Add") : removing ? tr("移除", "Remove") : tr("重命名", "Rename");
		return html`
			<div class="workspace-row">
				<select class="workspace-select" aria-label=${tr("选择工作区", "Select workspace")} title=${state.workspace || tr("选择工作区", "Select workspace")}
					?disabled=${busy || !workspaces.length} @change=${this.#onWorkspaceChange}>
					${current ? nothing : html`<option value="">${tr("未选择工作区", "No workspace selected")}</option>`}
					${repeat(workspaces, item => item.path, item => html`
						<option value=${item.path} title=${item.path}>${item.name || shortPath(item.path)}</option>
					`)}
				</select>
				<button class="icon-button" type="button" title=${tr("添加工作区", "Add workspace")} ?disabled=${busy}
					@click=${() => this.#workspaceForm("add")}>${this.#ui.folder}</button>
				${current ? html`
					<button class="icon-button" type="button" title=${tr("重命名工作区", "Rename workspace")} ?disabled=${busy}
						@click=${() => this.#workspaceForm("rename")}>${this.#ui.edit}</button>
					<button class="icon-button" type="button" title=${tr("移除工作区", "Remove workspace")} ?disabled=${busy}
						@click=${() => this.#workspaceForm("remove")}>${this.#ui.trash}</button>
				` : nothing}
			</div>
			${!action || (!adding && !current) ? nothing : html`
				<form class="workspace-form" @submit=${this.#submitWorkspace}
					@keydown=${event => { if (event.key === "Escape" && !busy) this.#workspaceForm(""); }}>
					<strong>${label}${tr("工作区", " workspace")}</strong>
					${adding ? html`
						<div class="path-row">
							<input name="path" aria-label=${tr("工作区路径", "Workspace path")} placeholder=${tr("目录绝对路径", "Absolute directory path")} required pattern=".*\\S.*" />
							<button type="button" class="icon-button" title=${tr("选择目录", "Choose folder")} ?disabled=${busy}
								@click=${this.#pickDirectory}>${icon("folder")}</button>
						</div>
					` : html`<span class="workspace-path">${current.path}</span>`}
					${removing ? html`<span>${tr("文件和会话会保留，重新添加此目录即可恢复。", "Files and sessions will be kept. Add this directory again to restore them.")}</span>` : html`
						<input name="label" aria-label=${tr("工作区名称", "Workspace name")} placeholder=${adding ? tr("名称（可选）", "Name (optional)") : tr("工作区名称", "Workspace name")}
							.value=${adding ? "" : current.name} ?required=${!adding} pattern=".*\\S.*" />
					`}
					<div class="confirm">
						<button type="button" ?disabled=${busy} @click=${() => this.#workspaceForm("")}>${tr("取消", "Cancel")}</button>
						<button type="submit" class=${removing ? "danger" : ""} ?disabled=${busy}>
							${removing ? tr("确认移除", "Confirm removal") : adding ? tr("添加", "Add") : tr("保存", "Save")}
						</button>
					</div>
				</form>
			`}
		`;
	}

	#statusTpl() {
		const message = state.error || state.notice;
		return html`
			<div class="status ${state.error ? "error" : "notice"}" ?hidden=${!message}>
				<span>${message || ""}</span>
				<button class="icon-button" type="button" title=${tr("关闭", "Close")} @click=${this.#onDismissStatus}>${this.#ui.x12}</button>
			</div>
		`;
	}

	#listTpl() {
		const query = this.query.toLowerCase();
		const { roots, childrenOf } = buildTree(state.sessions);
		const visible = searchVisible(state.sessions, childrenOf, query);
		const shown = visible ? roots.filter((root) => visible.has(root.session_id)) : roots;
		if (shown.length === 0) {
			const text = state.loading.sessions && state.sessions.length === 0
				? tr("加载中…", "Loading…")
				: state.sessions.length === 0
					? tr("还没有会话\n点击上方「新建会话」开始。", "No sessions yet.\nSelect “New chat” above to start.")
					: tr("没有匹配的会话。", "No matching sessions.");
			return html`<div class="list"><div class="empty-list" role="status">${text}${state.sessions.length && query
				? html`<button type="button" @click=${this.#clearSearch}>${tr("清除搜索", "Clear search")}</button>`
				: nothing}</div></div>`;
		}
		const ctx = { childrenOf, visible, query };
		const pinned = shown.filter((session) => session.pinned);
		const groups = [];
		if (pinned.length) groups.push({ label: tr("置顶", "Pin"), sessions: pinned });
		const buckets = new Map();
		for (const session of shown) {
			if (session.pinned) continue;
			const bucket = dayBucket(sessionTimestamp(session));
			if (!buckets.has(bucket)) buckets.set(bucket, []);
			buckets.get(bucket).push(session);
		}
		for (const label of [tr("今天", "Today"), tr("昨天", "Yesterday"), tr("7 天内", "Last 7 days"), tr("更早", "Earlier")]) {
			const items = buckets.get(label);
			if (items?.length) groups.push({ label, sessions: items });
		}
		return html`
			<div class="list" @click=${this.#onListClick} @keydown=${this.#onListKey}>
				${repeat(groups, (group) => group.label, (group) => html`
					<div class="group">
						<div class="group-title">${group.label}</div>
						${repeat(group.sessions, (session) => session.session_id, (session) => this.#nodeTpl(session, ctx))}
					</div>
				`)}
			</div>
		`;
	}

	#nodeTpl(session, ctx) {
		const id = session.session_id;
		const total = ctx.childrenOf.get(id) || [];
		let kids = total;
		if (ctx.visible) kids = kids.filter((kid) => ctx.visible.has(kid.session_id));
		const open = Boolean(ctx.query) || !this.collapsed.has(id);
		const toggle = !ctx.query && kids.length > 0;
		return html`
			<div class="node">
				${this.#rowTpl(session, { childCount: total.length, toggle, open })}
				${kids.length && open ? html`
					<div class="children">
						${repeat(kids, (kid) => kid.session_id, (kid) => this.#nodeTpl(kid, ctx))}
					</div>
				` : nothing}
			</div>
		`;
	}

	#rowTpl(session, tree = {}) {
		const id = session.session_id;
		const active = state.sessionId === id;
		const running = isSessionRunning(id);
		if (this.editing === id) {
			return html`
				<div class="row${active ? " active" : ""}" data-id=${id} role="button" tabindex="0">
					<div class="row-main">
						<input
							class="rename-input"
							.value=${sessionTitle(session)}
							aria-label=${tr("重命名会话", "Rename session")}
							@keydown=${(event) => this.#onRenameKey(event, id)}
							@blur=${() => this.#onRenameBlur(id)}
						/>
					</div>
				</div>
			`;
		}
		const confirming = this.confirming === id;
		const title = sessionTitle(session);
		const match = this.query ? title.toLowerCase().indexOf(this.query.toLowerCase()) : -1;
		const meta = sessionMeta(session, tree.childCount);
		const actions = confirming
			? html`
				<div class="actions">
					<div class="confirm">
						<button class="danger" type="button" data-action="confirm-delete" data-id=${id}>${tr("删除", "Delete")}</button>
						<button type="button" data-action="cancel-delete" data-id=${id}>${tr("取消", "Cancel")}</button>
					</div>
				</div>
			`
			: html`
				<div class="actions">
					${session.origin === "subagent" ? nothing : html`
						<button
							class="icon-button"
							type="button"
							title=${session.pinned ? tr("取消置顶", "Unpin") : tr("置顶", "Pin")}
							data-action="pin"
							data-id=${id}
						>${icon("bookmark", 14)}</button>
					`}
					<button class="icon-button" type="button" title=${tr("重命名", "Rename")} data-action="rename" data-id=${id}>${icon("edit", 14)}</button>
					<button
						class="icon-button"
						type="button"
						title=${running ? tr("生成中不可删除", "Cannot delete while generating") : tr("删除会话", "Delete session")}
						data-action="delete"
						data-id=${id}
						?disabled=${running}
					>${icon("trash", 14)}</button>
				</div>
			`;
		return html`
			<div class="row${active ? " active" : ""}${confirming ? " confirming" : ""}" data-id=${id}
				?data-match=${match >= 0} role="button" tabindex="0">
				<div class="row-main">
					${tree.toggle ? html`
						<button
							class="toggle${tree.open ? " open" : ""}"
							type="button"
							title=${tree.open ? tr("收起子会话", "Collapse child sessions") : tr("展开子会话", "Expand child sessions")}
							data-action="toggle"
							data-id=${id}
							aria-expanded=${tree.open ? "true" : "false"}
						>${icon("chevron", 12)}</button>
					` : nothing}
					${running ? html`<span class="running-dot" title=${tr("正在生成", "Generating")}></span>` : nothing}
					${session.origin === "subagent" ? html`
						<span
							class="origin-badge"
							title=${session.parent_session_id ? `${tr("父会话：", "Parent: ")}${session.parent_session_id}` : "Subagent session"}
						>${tr("子代理", "Subagent")}</span>
					` : nothing}
					<span class="row-title" title=${title}>${match < 0 ? title : html`${title.slice(0, match)}<mark>${title.slice(match, match + this.query.length)}</mark>${title.slice(match + this.query.length)}`}</span>
				</div>
				<div class="row-meta"><span title=${meta}>${meta}</span>${actions}</div>
			</div>
		`;
	}

	// ---- 交互 ---------------------------------------------------------------

	#onSearchInput = (event) => {
		this.query = event.currentTarget.value.trim();
		this.#touch();
	};

	#clearSearch = () => {
		const input = this.renderRoot.querySelector('input[type="search"]');
		input.value = "";
		this.query = "";
		this.#touch();
		input.focus();
	};

	#onSearchKey = (event) => {
		if (event.isComposing || !this.query) return;
		if (event.key === "Escape") {
			event.preventDefault();
			this.#clearSearch();
		} else if (event.key === "Enter") {
			event.preventDefault();
			const first = this.renderRoot.querySelector(".row[data-match]");
			if (first) this.#openChat(first.dataset.id);
		}
	};

	#onWorkspaceChange = (event) => {
		this.#workspaceForm("");
		selectWorkspace(event.currentTarget.value);
	};

	async #workspaceForm(action) {
		this.#workspaceAction = action;
		this.#workspaceTarget = state.workspace;
		this.#touch();
		await this.updateComplete;
		const input = this.renderRoot.querySelector(".workspace-form input");
		input?.focus();
		input?.select();
	}

	#pickDirectory = async (event) => {
		const input = event.currentTarget.form.elements.path;
		const path = await pickWorkspaceDirectory();
		if (path) input.value = path;
	};

	#submitWorkspace = async (event) => {
		event.preventDefault();
		const fields = event.currentTarget.elements;
		const action = this.#workspaceAction;
		if (!action || (action !== "add" && state.workspace !== this.#workspaceTarget)) return;
		const saved = action === "add"
			? await addWorkspace(fields.path.value, fields.label.value)
			: action === "rename"
				? await renameWorkspace(state.workspace, fields.label.value)
				: await removeWorkspace(state.workspace);
		if (saved) this.#workspaceForm("");
	};

	#onNewChat = () => this.#openChat();

	#openChat(id) {
		this.editing = "";
		this.confirming = "";
		this.dispatchEvent(new CustomEvent("la-show-center", { bubbles: true, composed: true }));
		if (id) selectSession(id);
		else newChat();
		this.#touch();
	}

	#onDismissStatus = () => {
		if (state.error) clearError();
		else notify("");
	};

	#onListClick = (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const actionNode = target.closest("[data-action]");
		if (actionNode) {
			event.stopPropagation();
			const id = actionNode.dataset.id || "";
			switch (actionNode.dataset.action) {
				case "toggle":
					if (this.collapsed.has(id)) this.collapsed.delete(id);
					else this.collapsed.add(id);
					this.#touch();
					break;
				case "pin":
					togglePin(id);
					break;
				case "rename":
					this.editing = id;
					this.confirming = "";
					this.#touch();
					break;
				case "delete":
					this.editing = "";
					this.confirming = id;
					this.#touch();
					break;
				case "cancel-delete":
					this.confirming = "";
					this.#touch();
					break;
				case "confirm-delete":
					this.confirming = "";
					this.#touch();
					deleteSession(id);
					break;
				default:
					break;
			}
			return;
		}
		const row = target.closest(".row[data-id]");
		if (!row) return;
		this.#openChat(row.dataset.id);
	};

	#onListKey = (event) => {
		if (event.target instanceof HTMLInputElement) return;
		const row = event.target.closest?.(".row[data-id]");
		if (!row || row !== event.target) return;
		if (event.key === "Enter" || event.key === " ") {
			event.preventDefault();
			this.#openChat(row.dataset.id);
		}
	};

	#onRenameKey = (event, id) => {
		if (event.isComposing) return;
		if (event.key === "Enter") {
			event.preventDefault();
			this.#commitRename(id, event.currentTarget.value);
		} else if (event.key === "Escape") {
			event.preventDefault();
			this.editing = "";
			this.#touch();
		}
	};

	#onRenameBlur = (id) => {
		if (this.editing === id) {
			this.editing = "";
			this.#touch();
		}
	};

	#commitRename(id, value) {
		if (this.editing !== id) return;
		this.editing = "";
		this.#touch();
		renameSession(id, value);
	}

	updated() {
		const select = this.renderRoot.querySelector(".workspace-select");
		if (select && select.value !== state.workspace) select.value = state.workspace;
		if (this.editing) {
			const input = this.renderRoot.querySelector(".rename-input");
			if (input && document.activeElement !== input) {
				input.focus();
				input.select();
			}
		}
		this.#sig = this.#signature();
	}
}

customElements.define("session-history", SessionHistory);
