import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat, when, classMap } from "/platform/ui/lit.js";
import { errorMessage, tr, useLocale } from "./client.js";

const ACTIVE_SESSION_EVENT = "liteharness:session-changed";
const DIFF_LINE_LIMIT = 2000;

function clockTime(value) {
	if (!value) return "";
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return "";
	return date.toLocaleTimeString([], { hour12: false });
}

function statusMeta(status) {
	switch (status) {
		case "M": return ["M", tr("修改", "Modified"), "st-M"];
		case "A": return ["A", tr("新增", "Added"), "st-A"];
		case "D": return ["D", tr("删除", "Deleted"), "st-D"];
		case "R": return ["R", tr("重命名", "Renamed"), "st-R"];
		case "C": return ["C", tr("复制", "Copied"), "st-C"];
		case "T": return ["T", tr("类型变更", "Type changed"), "st-M"];
		case "?": return ["?", tr("未跟踪", "Untracked"), "st-untracked"];
		case "U": return ["!", tr("冲突", "Conflict"), "st-U"];
		default: return [status || "?", status || tr("变更", "Changed"), "st-untracked"];
	}
}

function diffLineClass(line) {
	if (line.startsWith("@@")) return "hunk";
	if (line.startsWith("+++") || line.startsWith("---") ||
		line.startsWith("diff --git") || line.startsWith("index ") ||
		line.startsWith("new file mode") || line.startsWith("deleted file mode") ||
		line.startsWith("similarity index") || line.startsWith("rename from") || line.startsWith("rename to")) {
		return "meta";
	}
	if (line.startsWith("+")) return "add";
	if (line.startsWith("-")) return "del";
	return "";
}

function diffLineValue(line) {
	return line === "" ? " " : line;
}

export class GitToolBoard extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		this.requestUpdate();
	}

	static tabTitle = "Git";
	static tabOrder = 15;

	static properties = {
		workspace: { state: true },
		status: { state: true },
		branches: { state: true },
		error: { state: true },
		actionError: { state: true },
		loading: { state: true },
		busy: { state: true },
		view: { state: true },
		branchesOpen: { state: true },
		newBranchOpen: { state: true },
		newBranchName: { state: true },
		confirmBranch: { state: true },
		openDiff: { state: true },
		updatedAt: { state: true },
		diffs: { state: true },
		diffLoading: { state: true },
		diffErrors: { state: true },
	};

	static styles = css`
		:host {
			display: block;
			height: 100%;
			min-height: 0;
			overflow: hidden;
			color: inherit;
			font: 12px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
		}
		/* The shell hides inactive tabs; keep the attribute authoritative over :host. */
		:host([hidden]) { display: none; }
		.panel {
			display: flex;
			flex-direction: column;
			height: 100%;
			min-height: 0;
		}
		.head {
			flex: none;
			display: flex;
			align-items: center;
			gap: 6px;
			padding: 10px 12px 8px;
			border-bottom: 1px solid var(--border, #e5e8ec);
		}
		.title { font-size: 13px; font-weight: 600; }
		.head .spacer { flex: 1; }
		.head .updated {
			color: var(--text-muted, #7a828d);
			font-size: 10px;
			white-space: nowrap;
		}
		.head button {
			flex: none;
			width: 24px;
			height: 24px;
			padding: 0;
			border: 1px solid rgba(127, 127, 127, .3);
			border-radius: 6px;
			background: transparent;
			color: inherit;
			font: inherit;
			font-size: 13px;
			line-height: 1;
			cursor: pointer;
		}
		.head button:hover:not(:disabled) { background: var(--surface-muted, #eef1f4); }
		.head button:disabled { opacity: .45; cursor: default; }
		.error {
			margin: 8px 10px 0;
			padding: 6px 8px;
			border: 1px solid color-mix(in srgb, var(--danger) 35%, transparent);
			border-radius: 6px;
			background: var(--danger-surface, #fff5f5);
			color: var(--danger, #b42318);
			font-size: 11px;
			white-space: pre-wrap;
			overflow-wrap: anywhere;
		}
		.error button {
			margin-top: 4px;
			padding: 1px 8px;
			border: 1px solid currentColor;
			border-radius: 5px;
			background: transparent;
			color: inherit;
			font: inherit;
			font-size: 10px;
			cursor: pointer;
		}
		.scroll {
			flex: 1 1 auto;
			min-height: 0;
			overflow: auto;
		}
		.body {
			display: flex;
			flex-direction: column;
			gap: 8px;
			padding: 8px 10px 14px;
		}
		.empty {
			padding: 26px 14px;
			color: var(--text-muted, #7a828d);
			font-size: 11px;
			line-height: 1.6;
			text-align: center;
		}
		.empty-path {
			margin-top: 6px;
			color: var(--text-muted, #7a828d);
			font: 10px/1.5 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
			overflow-wrap: anywhere;
			opacity: .7;
		}

		.branches {
			border: 1px solid var(--border, #e5e8ec);
			border-radius: 8px;
			background: var(--surface, #fff);
			overflow: hidden;
		}
		.branch-head {
			display: flex;
			align-items: stretch;
		}
		.branch-toggle {
			flex: 1 1 auto;
			min-width: 0;
			display: flex;
			align-items: center;
			gap: 6px;
			padding: 7px 9px;
			border: 0;
			background: transparent;
			color: inherit;
			font: inherit;
			text-align: left;
			cursor: pointer;
		}
		.branch-toggle:hover { background: var(--surface-muted, #eef1f4); }
		.branch-mark { flex: none; color: var(--accent, #4d6bfe); font-size: 13px; }
		.branch-name {
			overflow: hidden;
			color: var(--text, #1f2329);
			font-size: 12px;
			font-weight: 600;
			text-overflow: ellipsis;
			white-space: nowrap;
		}
		.branch-upstream {
			margin-left: auto;
			max-width: 42%;
			overflow: hidden;
			color: var(--text-muted, #7a828d);
			font-size: 10px;
			text-overflow: ellipsis;
			white-space: nowrap;
		}
		.branch-chevron {
			flex: none;
			color: var(--text-muted, #7a828d);
			font-size: 12px;
			transition: transform .15s ease;
		}
		.branches.open .branch-chevron { transform: rotate(90deg); }
		.branch-add {
			flex: none;
			width: 28px;
			border: 0;
			border-left: 1px solid var(--border, #e5e8ec);
			background: transparent;
			color: inherit;
			font: inherit;
			font-size: 16px;
			cursor: pointer;
		}
		.branch-add:hover:not(:disabled) { background: var(--surface-muted, #eef1f4); }
		.branch-add:disabled { opacity: .45; cursor: default; }
		.branch-tag {
			flex: none;
			padding: 0 4px;
			border-radius: 4px;
			background: var(--surface-muted, #eef1f4);
			color: var(--text-muted, #7a828d);
			font-size: 9px;
			font-weight: 400;
		}
		.branch-list {
			max-height: 200px;
			overflow: auto;
			border-top: 1px solid var(--border, #e5e8ec);
		}
		.branch-row {
			display: flex;
			align-items: center;
			padding: 1px 3px;
		}
		.branch-pick {
			flex: 1 1 auto;
			min-width: 0;
			display: flex;
			align-items: baseline;
			gap: 6px;
			padding: 5px 6px;
			border: 0;
			border-radius: 5px;
			background: transparent;
			color: inherit;
			font: inherit;
			font-size: 11px;
			text-align: left;
			cursor: pointer;
		}
		.branch-pick:hover:not(:disabled) { background: var(--surface-muted, #eef1f4); }
		.branch-pick:disabled { opacity: .55; cursor: default; }
		.branch-row.current .branch-pick {
			background: var(--accent-soft, #eef3ff);
			color: var(--accent-strong, #2f4bd8);
			font-weight: 600;
		}
		.branch-row.current .branch-name { color: inherit; }
		.branch-pick .branch-name { font-size: 11px; }
		.branch-remove {
			flex: none;
			width: 22px;
			height: 22px;
			border: 0;
			border-radius: 4px;
			background: transparent;
			color: var(--text-muted, #7a828d);
			font: inherit;
			font-size: 13px;
			cursor: pointer;
		}
		.branch-remove:hover { background: var(--danger-surface, #fff5f5); color: var(--danger, #b42318); }
		.branch-remove:disabled { opacity: .45; cursor: default; }
		.branch-confirm {
			display: flex;
			flex-wrap: wrap;
			align-items: center;
			gap: 5px;
			padding: 6px 8px;
			border-top: 1px solid var(--border, #e5e8ec);
			color: var(--danger, #b42318);
			font-size: 11px;
		}
		.branch-confirm button {
			padding: 1px 7px;
			border: 1px solid currentColor;
			border-radius: 5px;
			background: transparent;
			color: inherit;
			font: inherit;
			font-size: 10px;
			cursor: pointer;
		}
		.branch-confirm button.danger { background: var(--danger, #b42318); color: #fff; }
		.branch-form {
			display: flex;
			gap: 4px;
			padding: 6px;
			border-top: 1px solid var(--border, #e5e8ec);
		}
		.branch-form input {
			flex: 1 1 auto;
			min-width: 0;
			height: 26px;
			padding: 0 7px;
			border: 1px solid var(--border, #e5e8ec);
			border-radius: 5px;
			background: transparent;
			color: inherit;
			font: inherit;
			font-size: 11px;
		}
		.branch-form input:focus { outline: 2px solid var(--accent, #4d6bfe); outline-offset: 0; }
		.branch-form button {
			padding: 2px 8px;
			border: 1px solid rgba(127, 127, 127, .3);
			border-radius: 5px;
			background: transparent;
			color: inherit;
			font: inherit;
			font-size: 11px;
			cursor: pointer;
		}
		.branch-form button:hover:not(:disabled) { background: var(--surface-muted, #eef1f4); }
		.branch-form button:disabled { opacity: .5; cursor: default; }
		.action-error {
			padding: 5px 8px;
			border-top: 1px solid color-mix(in srgb, var(--danger) 30%, transparent);
			background: var(--danger-surface, #fff5f5);
			color: var(--danger, #b42318);
			font-size: 11px;
			white-space: pre-wrap;
			overflow-wrap: anywhere;
		}

		.summary {
			display: flex;
			flex-wrap: wrap;
			align-items: center;
			gap: 5px;
			color: var(--text-muted, #7a828d);
			font-size: 10px;
		}
		.chip {
			padding: 1px 5px;
			border-radius: 999px;
			background: var(--surface-muted, #eef1f4);
			color: var(--text-muted, #7a828d);
			font-size: 10px;
			white-space: nowrap;
		}
		.chip.ahead { color: var(--success); background: color-mix(in srgb, var(--success) 12%, transparent); }
		.chip.behind { color: var(--warning); background: var(--warning-surface); }
		.summary .add { color: var(--success); }
		.summary .del { color: var(--danger, #b42318); }
		.summary .clean { color: var(--success); }

		.view-tabs {
			display: flex;
			gap: 2px;
			padding: 2px;
			border: 1px solid var(--border, #e5e8ec);
			border-radius: 7px;
			background: var(--surface-muted, #eef1f4);
		}
		.view-tab {
			flex: 1 1 50%;
			display: inline-flex;
			align-items: center;
			justify-content: center;
			gap: 4px;
			padding: 4px 6px;
			border: 0;
			border-radius: 5px;
			background: transparent;
			color: var(--text-muted, #7a828d);
			font: inherit;
			font-size: 11px;
			cursor: pointer;
		}
		.view-tab.active {
			background: var(--surface, #fff);
			color: var(--text, #1f2329);
			font-weight: 600;
			box-shadow: 0 1px 2px rgba(15, 23, 42, .06);
		}
		.view-tab .count {
			min-width: 14px;
			padding: 0 4px;
			border-radius: 999px;
			background: rgba(127, 127, 127, .12);
			font-size: 10px;
			line-height: 14px;
			font-weight: 400;
			text-align: center;
		}
		.files {
			display: flex;
			flex-direction: column;
			gap: 5px;
		}
		.file {
			border: 1px solid var(--border, #e5e8ec);
			border-radius: 7px;
			background: var(--surface, #fff);
			overflow: hidden;
		}
		.file-main {
			display: flex;
			align-items: center;
			gap: 6px;
			width: 100%;
			padding: 6px 8px;
			border: 0;
			background: transparent;
			color: inherit;
			font: inherit;
			text-align: left;
			cursor: pointer;
		}
		.file-main:hover { background: var(--surface-muted, #eef1f4); }
		.file-status {
			flex: none;
			width: 18px;
			height: 18px;
			border-radius: 4px;
			font-size: 10px;
			font-weight: 700;
			line-height: 18px;
			text-align: center;
			background: var(--surface-muted, #eef1f4);
			color: var(--text-muted, #7a828d);
		}
		.st-M { background: var(--warning-surface); color: var(--warning); }
		.st-A { background: color-mix(in srgb, var(--success) 12%, transparent); color: var(--success); }
		.st-D { background: var(--danger-surface, #fff5f5); color: var(--danger, #b42318); }
		.st-R, .st-C { background: var(--accent-soft, #eef3ff); color: var(--accent-strong, #2f4bd8); }
		.st-U { background: var(--danger-surface, #fff5f5); color: var(--danger, #b42318); }
		.st-untracked { background: var(--surface-muted, #eef1f4); color: var(--text-muted, #7a828d); }
		.file-path {
			display: flex;
			flex: 1 1 auto;
			min-width: 0;
			overflow: hidden;
			color: var(--text, #1f2329);
			font-size: 11px;
			text-overflow: ellipsis;
			white-space: nowrap;
		}
		.directory, .basename { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
		.directory { flex: 0 1 auto; color: var(--text-muted, #7a828d); }
		.basename { flex: none; max-width: 100%; }
		.file-stats {
			flex: none;
			display: inline-flex;
			gap: 4px;
			font: 10px/1.4 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
		}
		.file-stats .add { color: var(--success); }
		.file-stats .del { color: var(--danger, #b42318); }
		.file-stats .binary { color: var(--text-muted, #7a828d); }
		.file-chevron {
			flex: none;
			color: var(--text-muted, #7a828d);
			font-size: 12px;
			transition: transform .15s ease;
		}
		.file.open .file-chevron { transform: rotate(90deg); }
		.diff-wrap {
			border-top: 1px solid var(--border, #e5e8ec);
			background: var(--surface-muted, #eef1f4);
		}
		.diff-note {
			padding: 8px;
			color: var(--text-muted, #7a828d);
			font-size: 11px;
			line-height: 1.5;
		}
		.diff-error {
			padding: 8px;
			color: var(--danger, #b42318);
			font-size: 11px;
			white-space: pre-wrap;
			overflow-wrap: anywhere;
		}
		.diff {
			max-height: 340px;
			overflow: auto;
			padding: 4px 0;
			font: 10px/1.55 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
		}
		.diff-line {
			min-width: max-content;
			padding: 0 8px;
			white-space: pre;
		}
		.diff-line.add { background: color-mix(in srgb, var(--success) 12%, transparent); color: var(--success); }
		.diff-line.del { background: color-mix(in srgb, var(--danger) 12%, transparent); color: var(--danger); }
		.diff-line.hunk { background: var(--accent-soft, #eef3ff); color: var(--accent-strong, #2f4bd8); }
		.diff-line.meta { color: var(--text-muted, #7a828d); }
		.diff-note.truncated { border-top: 1px solid var(--border, #e5e8ec); }
	`;

	#focusBranchInput = false;
	#loadingPromise = null;
	#pending = false;
	#loadSeq = 0;
	#refreshTimer = 0;

	constructor() {
		super();
		this.workspace = "";
		this.status = null;
		this.branches = null;
		this.error = "";
		this.actionError = "";
		this.loading = false;
		this.busy = false;
		this.view = "unstaged";
		this.branchesOpen = false;
		this.newBranchOpen = false;
		this.newBranchName = "";
		this.confirmBranch = "";
		this.openDiff = "";
		this.diffs = new Map();
		this.diffLoading = new Set();
		this.diffErrors = new Map();
		this.updatedAt = 0;
		this.onSessionChanged = (event) => this.applyWorkspace(event?.detail?.workspace);
		this.onTurnSettled = () => {
			if (this.hidden) return;
			this.schedule();
		};
		this.onTabShow = () => this.load();
	}

	connectedCallback() {
		super.connectedCallback();
		this.addEventListener("liteharness:tab-show", this.onTabShow);
		globalThis.addEventListener?.(ACTIVE_SESSION_EVENT, this.onSessionChanged);
		globalThis.addEventListener?.("liteharness:turn-settled", this.onTurnSettled);
		this.load();
	}

	disconnectedCallback() {
		this.removeEventListener("liteharness:tab-show", this.onTabShow);
		globalThis.removeEventListener?.(ACTIVE_SESSION_EVENT, this.onSessionChanged);
		globalThis.removeEventListener?.("liteharness:turn-settled", this.onTurnSettled);
		clearTimeout(this.#refreshTimer);
		super.disconnectedCallback();
	}

	schedule(delay = 250) {
		clearTimeout(this.#refreshTimer);
		this.#refreshTimer = setTimeout(() => this.load(), delay);
	}

	applyWorkspace(value) {
		const next = String(value || "");
		if (next === this.workspace) return;
		this.workspace = next;
		this.resetWorkspaceState();
		if (!next) return;
		this.load();
	}

	resetWorkspaceState() {
		this.status = null;
		this.branches = null;
		this.error = "";
		this.actionError = "";
		this.view = "unstaged";
		this.branchesOpen = false;
		this.newBranchOpen = false;
		this.newBranchName = "";
		this.confirmBranch = "";
		this.busy = false;
		this.diffs = new Map();
		this.diffLoading = new Set();
		this.diffErrors = new Map();
		this.openDiff = "";
		this.updatedAt = 0;
		this.#loadSeq += 1;
	}

	// The shell may push a state hint; the Git panel only needs the workspace
	// path and otherwise re-reads git through the plugin's own methods.
	setData(state) {
		const value = state?.workspace;
		if (value === undefined || value === null) return;
		this.applyWorkspace(typeof value === "string" ? value : String(value?.path || ""));
	}

	async callCapability(capability, method, payload = {}) {
		const bridge = this.bridge;
		if (!bridge || typeof bridge.call !== "function") {
			throw new Error("Lite Harness bridge is unavailable");
		}
		return bridge.call(capability, method, payload ?? {});
	}

	async callGit(method, payload = {}) {
		return this.callCapability("git", method, payload);
	}

	async currentWorkspace() {
		try {
			const current = await this.callCapability("workspace", "current", {});
			return String(current?.workspace?.path || "");
		} catch {
			return "";
		}
	}

	resync() {
		return this.load();
	}

	runCommand(command) {
		if (command === "refresh" || command === "git.refresh") this.load();
	}

	async load() {
		if (!this.isConnected) return undefined;
		if (this.loading) {
			this.#pending = true;
			return this.#loadingPromise;
		}
		const seq = ++this.#loadSeq;
		this.loading = true;
		this.#loadingPromise = (async () => {
			let workspace = this.workspace;
			if (!workspace) {
				workspace = await this.currentWorkspace();
				if (seq !== this.#loadSeq) return;
				this.workspace = workspace;
			}
			if (!workspace) {
				this.status = null;
				this.branches = null;
				this.error = "";
				return;
			}
			const status = await this.callGit("status", { workspace });
			if (seq !== this.#loadSeq || workspace !== this.workspace) return;
			this.status = status && typeof status === "object" ? status : null;
			if (this.status?.repo) {
				const branches = await this.callGit("branches", { workspace });
				if (seq !== this.#loadSeq || workspace !== this.workspace) return;
				this.branches = branches && typeof branches === "object" ? branches : null;
			} else {
				this.branches = null;
			}
			this.error = "";
			this.actionError = "";
			this.updatedAt = Date.now();
			this.clearDiffs();
		})()
			.catch((error) => {
				if (seq !== this.#loadSeq) return;
				this.error = error;
			})
			.finally(() => {
				this.loading = false;
				if (this.#pending) {
					this.#pending = false;
					this.load();
				}
			});
		return this.#loadingPromise;
	}

	clearDiffs() {
		this.diffs = new Map();
		this.diffLoading = new Set();
		this.diffErrors = new Map();
		this.openDiff = "";
	}

	updated() {
		if (!this.#focusBranchInput) return;
		this.#focusBranchInput = false;
		this.renderRoot.querySelector(".branch-form input")?.focus();
	}

	toggleBranches() {
		this.branchesOpen = !this.branchesOpen;
		this.confirmBranch = "";
	}

	toggleNewBranch() {
		this.newBranchOpen = !this.newBranchOpen;
		this.confirmBranch = "";
		this.#focusBranchInput = this.newBranchOpen;
	}

	selectView(view) {
		if (this.view === view) return;
		this.view = view;
		this.openDiff = "";
	}

	onBranchKeydown(event) {
		if (event.isComposing) return;
		if (event.key === "Enter") {
			event.preventDefault();
			this.createBranch();
		} else if (event.key === "Escape") {
			event.preventDefault();
			this.newBranchOpen = false;
			this.newBranchName = "";
		}
	}

	toggleDiff(entry, staged, key) {
		if (this.openDiff === key) {
			this.openDiff = "";
			return;
		}
		this.openDiff = key;
		if (!entry.binary && !this.diffs.has(key) && !this.diffLoading.has(key)) {
			void this.fetchDiff(entry, staged, key);
		}
	}

	async fetchDiff(entry, staged, key) {
		const workspace = this.workspace;
		const loading = new Set(this.diffLoading);
		loading.add(key);
		this.diffLoading = loading;
		try {
			const diff = await this.callGit("diff", {
				workspace,
				path: entry.path,
				orig_path: entry.orig_path || "",
				staged,
				untracked: entry.status === "?",
			});
			if (workspace !== this.workspace) return;
			const diffs = new Map(this.diffs);
			diffs.set(key, diff && typeof diff === "object" ? diff : null);
			this.diffs = diffs;
		} catch (error) {
			if (workspace !== this.workspace) return;
			const errors = new Map(this.diffErrors);
			errors.set(key, error);
			this.diffErrors = errors;
		} finally {
			if (workspace === this.workspace) {
				const next = new Set(this.diffLoading);
				next.delete(key);
				this.diffLoading = next;
			}
		}
	}

	async checkout(name) {
		if (this.busy || !name) return;
		this.busy = true;
		this.actionError = "";
		try {
			await this.callGit("checkout", { workspace: this.workspace, branch: name });
			this.branchesOpen = false;
			this.confirmBranch = "";
			await this.load();
		} catch (error) {
			this.actionError = error;
		} finally {
			this.busy = false;
		}
	}

	async createBranch() {
		const name = String(this.newBranchName || "").trim();
		if (this.busy || !name) return;
		this.busy = true;
		this.actionError = "";
		try {
			await this.callGit("branch.create", { workspace: this.workspace, name });
			this.newBranchOpen = false;
			this.newBranchName = "";
			this.branchesOpen = false;
			await this.load();
		} catch (error) {
			this.actionError = error;
		} finally {
			this.busy = false;
		}
	}

	async deleteBranch(name) {
		if (this.busy || !name) return;
		this.busy = true;
		this.actionError = "";
		try {
			await this.callGit("branch.delete", { workspace: this.workspace, name });
			this.confirmBranch = "";
			await this.load();
		} catch (error) {
			this.actionError = error;
		} finally {
			this.busy = false;
		}
	}

	render() {
		return html`
			<div class="panel">
				<header class="head">
					<span class="title">Git</span>
					<span class="spacer"></span>
					<span class="updated">${this.loading ? tr("更新中…", "Updating…") : this.updatedAt ? clockTime(this.updatedAt) : ""}</span>
					<button
						type="button"
						title=${tr("刷新 Git 状态", "Refresh Git status")}
						aria-label=${tr("刷新 Git 状态", "Refresh Git status")}
						?disabled=${this.loading || this.busy}
						@click=${() => this.load()}
					>↻</button>
				</header>
				${this.renderError()}
				<div class="scroll">
					<div class="body">${this.renderBody()}</div>
				</div>
			</div>
		`;
	}

	renderError() {
		if (!this.error) return null;
		// Keep the banner's children adjacent: `.error` is pre-wrap, so template
		// newlines would show up as extra blank lines.
		return html`<div class="error"><div>${errorMessage(this.error)}</div><button type="button" @click=${() => this.load()}>${tr("重试", "Retry")}</button></div>`;
	}

	renderBody() {
		if (!this.workspace) {
			return html`<div class="empty">${tr("选择一个工作区后查看 Git 状态。", "Select a workspace to view Git status.")}</div>`;
		}
		if (this.loading && !this.status) {
			return html`<div class="empty">${tr("加载中…", "Loading…")}</div>`;
		}
		if (this.status && !this.status.repo) {
			return html`
				<div class="empty">
					${tr("当前工作区不是 Git 仓库。", "This workspace is not a Git repository.")}
					<div class="empty-path">${this.workspace}</div>
				</div>
			`;
		}
		if (!this.status) {
			return html`<div class="empty">${tr("暂时没有读到 Git 状态。", "Git status is not available yet.")}</div>`;
		}
		return html`
			${this.renderBranches()}
			${this.renderSummary()}
			${this.renderViewTabs()}
			${this.renderFiles()}
		`;
	}

	renderBranches() {
		const status = this.status;
		const current = status?.branch || this.branches?.current || "";
		const detached = Boolean(status?.detached && !status?.unborn);
		const branches = Array.isArray(this.branches?.branches) ? this.branches.branches : [];
		return html`
			<div class=${classMap({ branches: true, open: this.branchesOpen })}>
				<div class="branch-head">
					<button
						class="branch-toggle"
						type="button"
						title=${tr("展开或收起本地分支", "Show or hide local branches")}
						@click=${() => this.toggleBranches()}
					>
						<span class="branch-mark">⑂</span>
						<span class="branch-name">${detached ? "detached HEAD" : (current || tr("未知分支", "Unknown branch"))}</span>
						${when(status?.unborn, () => html`<span class="branch-tag">${tr("无提交", "No commits")}</span>`)}
						${when(status?.upstream, () => html`<span class="branch-upstream">${status.upstream}</span>`)}
						<span class="branch-chevron">›</span>
					</button>
					<button
						class="branch-add"
						type="button"
						title=${tr("新建分支", "New branch")}
						?disabled=${this.busy}
						@click=${() => this.toggleNewBranch()}
					>+</button>
				</div>
				${when(this.branchesOpen, () => html`
					<div class="branch-list">
						${branches.length === 0
							? html`<div class="empty">${tr("还没有本地分支。", "No local branches yet.")}</div>`
							: repeat(branches, (branch) => branch.name, (branch) => this.renderBranch(branch))}
					</div>
				`)}
				${when(this.newBranchOpen, () => this.renderBranchForm())}
				${when(this.actionError, () => html`<div class="action-error">${errorMessage(this.actionError)}</div>`)}
			</div>
		`;
	}

	renderBranch(branch) {
		if (this.confirmBranch === branch.name) return this.renderBranchConfirm(branch);
		return html`
			<div class=${classMap({ "branch-row": true, current: Boolean(branch.current) })}>
				<button
					class="branch-pick"
					type="button"
					?disabled=${this.busy}
					title=${branch.subject ? `${branch.name} · ${branch.subject}` : branch.name}
					@click=${() => {
						if (!branch.current) this.checkout(branch.name);
					}}
				>
					<span class="branch-name">${branch.name}</span>
					${when(branch.current, () => html`<span class="branch-tag">${tr("当前", "Current")}</span>`)}
					${when(branch.upstream, () => html`<span class="branch-upstream">${branch.upstream}</span>`)}
				</button>
				${when(!branch.current, () => html`
					<button
						class="branch-remove"
						type="button"
						title=${tr(`删除 ${branch.name}`, `Delete ${branch.name}`)}
						?disabled=${this.busy}
						@click=${() => {
							this.confirmBranch = branch.name;
						}}
					>×</button>
				`)}
			</div>
		`;
	}

	renderBranchConfirm(branch) {
		return html`
			<div class="branch-confirm">
				<span>${tr(`删除 ${branch.name}？`, `Delete ${branch.name}?`)}</span>
				<button
					class="danger"
					type="button"
					?disabled=${this.busy}
					@click=${() => this.deleteBranch(branch.name)}
				>${tr("删除", "Delete")}</button>
				<button
					type="button"
					?disabled=${this.busy}
					@click=${() => {
						this.confirmBranch = "";
					}}
				>${tr("取消", "Cancel")}</button>
			</div>
		`;
	}

	renderBranchForm() {
		return html`
			<div class="branch-form">
				<input
					type="text"
					placeholder=${tr("新分支名", "New branch name")}
					.value=${this.newBranchName}
					?disabled=${this.busy}
					@input=${(event) => {
						this.newBranchName = event.target.value;
					}}
					@keydown=${(event) => this.onBranchKeydown(event)}
				>
				<button
					type="button"
					?disabled=${this.busy}
					@click=${() => this.createBranch()}
				>${tr("创建", "Create")}</button>
			</div>
		`;
	}

	renderSummary() {
		const status = this.status;
		const staged = Array.isArray(status?.staged) ? status.staged : [];
		const unstaged = Array.isArray(status?.unstaged) ? status.unstaged : [];
		const entries = [...staged, ...unstaged];
		const paths = new Set(entries.map((entry) => entry.path));
		const insertions = entries.reduce((sum, entry) => sum + (Number(entry.insertions) || 0), 0);
		const deletions = entries.reduce((sum, entry) => sum + (Number(entry.deletions) || 0), 0);
		return html`
			<div class="summary">
				${when(Number(status?.ahead) > 0, () => html`<span class="chip ahead">↑${status.ahead}</span>`)}
				${when(Number(status?.behind) > 0, () => html`<span class="chip behind">↓${status.behind}</span>`)}
				${paths.size === 0
					? html`<span class="clean">${tr("工作区干净", "Working tree clean")}</span>`
					: html`
						<span class="chip">${paths.size} ${tr("个文件", paths.size === 1 ? "file" : "files")}</span>
						${when(insertions > 0, () => html`<span class="add">+${insertions}</span>`)}
						${when(deletions > 0, () => html`<span class="del">−${deletions}</span>`)}
					`}
			</div>
		`;
	}

	renderViewTabs() {
		const staged = Array.isArray(this.status?.staged) ? this.status.staged.length : 0;
		const unstaged = Array.isArray(this.status?.unstaged) ? this.status.unstaged.length : 0;
		return html`
			<div class="view-tabs">
				${this.renderViewTab("unstaged", tr("工作区", "Unstaged"), unstaged)}
				${this.renderViewTab("staged", tr("暂存", "Staged"), staged)}
			</div>
		`;
	}

	renderViewTab(value, label, count) {
		return html`
			<button
				class=${classMap({ "view-tab": true, active: this.view === value })}
				type="button"
				@click=${() => this.selectView(value)}
			>
				<span>${label}</span>
				<span class="count">${count}</span>
			</button>
		`;
	}

	renderFiles() {
		const entries = Array.isArray(this.status?.[this.view]) ? this.status[this.view] : [];
		return html`
			<div class="files">
				${entries.length === 0
					? html`<div class="empty">${this.view === "staged" ? tr("暂存区没有变更。", "No staged changes.") : tr("工作区没有未暂存变更。", "No unstaged changes.")}</div>`
					: repeat(entries, (entry) => `${this.view}:${entry.path}`, (entry) => this.renderFile(entry))}
			</div>
		`;
	}

	renderFile(entry) {
		const split = Math.max(entry.path.lastIndexOf("/"), entry.path.lastIndexOf("\\")) + 1;
		const staged = this.view === "staged";
		const key = `${staged ? "staged" : "unstaged"}:${entry.path}`;
		const open = this.openDiff === key;
		const [label, description, className] = statusMeta(entry.status);
		const insertions = Number(entry.insertions) || 0;
		const deletions = Number(entry.deletions) || 0;
		return html`
			<div class=${classMap({ file: true, open })}>
				<button
					class="file-main"
					type="button"
					title=${entry.orig_path ? `${entry.orig_path} → ${entry.path}` : entry.path}
					aria-expanded=${open ? "true" : "false"}
					@click=${() => this.toggleDiff(entry, staged, key)}
				>
					<span title=${description} aria-label=${description} class=${`file-status ${className}`}>${label}</span>
					<span class="file-path"><span class="directory">${entry.path.slice(0, split)}</span><span class="basename">${entry.path.slice(split)}</span></span>
					${insertions > 0 || deletions > 0
						? html`
							<span class="file-stats">
								${insertions > 0 ? html`<span class="add">+${entry.insertions}</span>` : null}
								${deletions > 0 ? html`<span class="del">−${entry.deletions}</span>` : null}
							</span>
						`
						: entry.binary
							? html`<span class="file-stats binary">BIN</span>`
							: null}
					<span class="file-chevron">›</span>
				</button>
				${when(open, () => this.renderDiff(entry, staged, key))}
			</div>
		`;
	}

	renderDiff(entry, staged, key) {
		return html`<div class="diff-wrap">${this.renderDiffContent(entry, staged, key)}</div>`;
	}

	renderDiffContent(entry, staged, key) {
		if (entry.binary) {
			return html`<div class="diff-note">${tr("二进制文件，无法显示文本 diff。", "No text diff for binary files.")}</div>`;
		}
		if (this.diffLoading.has(key)) {
			return html`<div class="diff-note">${tr("加载中…", "Loading…")}</div>`;
		}
		const error = this.diffErrors.get(key);
		if (error) {
			return html`<div class="diff-error">${errorMessage(error)}</div>`;
		}
		const diff = this.diffs.get(key);
		if (!diff) {
			return html`<div class="diff-note">${tr("还没有读到 diff。", "Diff not available yet.")}</div>`;
		}
		if (diff.untracked || entry.status === "?") {
			return html`<div class="diff-note">${tr("未跟踪文件没有可比较的 diff。", "No diff for an untracked file.")}</div>`;
		}
		const text = String(diff.diff || "");
		if (!text.trim()) {
			return html`<div class="diff-note">${tr("没有文本差异。", "No text changes.")}</div>`;
		}
		const lines = text.split(/\r?\n/);
		const shown = lines.slice(0, DIFF_LINE_LIMIT);
		return html`
			<div class="diff">
				${repeat(shown, (line, index) => index, (line) => html`
					<div class=${`diff-line ${diffLineClass(line)}`.trim()}>${diffLineValue(line)}</div>
				`)}
			</div>
			${when(diff.truncated, () => html`<div class="diff-note truncated">${tr("diff 已截断。", "Diff truncated.")}</div>`)}
			${when(lines.length > DIFF_LINE_LIMIT, () => html`<div class="diff-note truncated">${tr(`仅显示前 ${DIFF_LINE_LIMIT} 行。`, `Showing only the first ${DIFF_LINE_LIMIT} lines.`)}</div>`)}
		`;
	}
}

customElements.define("git-tool-board", GitToolBoard);
