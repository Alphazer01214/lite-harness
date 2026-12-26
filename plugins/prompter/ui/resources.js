import { tr, useLocale } from "./i18n.js";
// MCP / Skills dock: a single button that opens a modal dialog listing Skills
// and MCP servers, plus the raw mcpServers JSON editor. It only reads state
// (resources.list / mcp.config.get) and writes config on explicit save.
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat, when, classMap } from "/platform/ui/lit.js";
import { errorMessage, formatNumber, formatTime } from "./client.js";
import { panelStyles } from "./styles.js";

const DOCK_CSS = css`
:host {
	display: block;
	height: 100%;
	overflow: visible;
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
.resources-dialog {
	width: min(980px, calc(100vw - 40px));
	max-height: min(760px, calc(100vh - 40px));
	padding: 0;
	border: 1px solid var(--border);
	border-radius: 16px;
	background: var(--surface);
	color: var(--text);
	box-shadow: 0 24px 70px rgba(0, 0, 0, .32);
	overflow: hidden;
}
.resources-dialog::backdrop { background: rgba(15, 17, 21, .42); backdrop-filter: blur(3px); }
.resources-dialog .panel {
	max-height: min(760px, calc(100vh - 40px));
	overflow: auto;
}
.resources-dialog .head { position: sticky; top: 0; z-index: 1; padding-bottom: 8px; background: var(--surface); }
.close-button {
	margin-left: 4px;
	padding: 2px 7px;
	font-size: 15px;
	line-height: 1.2;
}
`;

function renderSkill(skill) {
	return html`
		<div class="item">
			<div class="item-head">
				<span class="item-name">${skill.name || "unknown"}</span>
				<span class="tag">${skill.source || "config"}</span>
				<span class="tag">${skill.enabled ? tr("已启用", "Enabled") : tr("已禁用", "Disabled")}</span>
			</div>
			${skill.description ? html`<div class="item-desc">${skill.description}</div>` : null}
			${skill.path ? html`<div class="item-path">${skill.path}</div>` : null}
			${skill.error ? html`<div class="error">${skill.error}</div>` : null}
		</div>
	`;
}

function renderServer(server) {
	const tools = Array.isArray(server.tools) ? server.tools : [];
	return html`
		<div class="item">
			<div class="item-head">
				<span class="item-name">${server.name || "unknown"}</span>
				<span class="tag">${server.status === "connected" ? tr("已连接", "Connected") : server.status || "unknown"}</span>
				${server.transport ? html`<span class="tag">${server.transport}</span>` : null}
				<span class="tag">${server.enabled ? tr("已启用", "Enabled") : tr("已禁用", "Disabled")}</span>
			</div>
			${server.description ? html`<div class="item-desc">${server.description}</div>` : null}
			${tools.length > 0
				? html`
					<ul class="tools">
						${repeat(tools, (tool, index) => `${tool?.name || "tool"}-${index}`, (tool) => html`
							<li>${tool.description ? `${tool.name}: ${tool.description}` : tool.name}</li>
						`)}
					</ul>
				`
				: null}
			${server.last_error ? html`<div class="error">${server.last_error}</div>` : null}
		</div>
	`;
}

function kv(key, value) {
	return html`<span class="kv"><span class="k">${key}</span><span class="v">${value}</span></span>`;
}

export class PrompterResources extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		this.requestUpdate();
	}

	static overlay = true;
	static tabTitle = "MCP / Skills";
	static tabOrder = 10;

	static properties = {
		data: { state: true },
		error: { state: true },
		loading: { state: true },
		loaded: { state: true },
		dialogOpen: { state: true },
		configText: { state: true },
		configStatus: { state: true },
	};

	static styles = [panelStyles, DOCK_CSS];

	#onSettingsSaved = () => {
		if (this.dialogOpen) this.resync();
	};

	constructor() {
		super();
		this.data = null;
		this.error = "";
		this.loading = false;
		this.loadingPromise = null;
		this.pending = false;
		this.refreshTimer = 0;
		this.mcpConfig = null;
		this.configDirty = false;
		this.configError = "";
		this.loaded = false;
		this.dialogOpen = false;
		this.configText = "";
		this.configStatus = { text: "", kind: "" };
		this.state = null;
	}

	connectedCallback() {
		super.connectedCallback();
		globalThis.addEventListener?.("liteharness:settings-saved", this.#onSettingsSaved);
	}

	disconnectedCallback() {
		globalThis.removeEventListener?.("liteharness:settings-saved", this.#onSettingsSaved);
		clearTimeout(this.refreshTimer);
		// Removing the host also drops the modal; keep the dock state truthful.
		this.dialogOpen = false;
		super.disconnectedCallback();
	}

	get #dialog() {
		return this.renderRoot.querySelector("dialog.resources-dialog");
	}

	async openDialog() {
		this.dialogOpen = true;
		await this.updateComplete;
		const dialog = this.#dialog;
		if (dialog && !dialog.open) dialog.showModal();
		void this.resync();
	}

	closeDialog() {
		this.#dialog?.close();
	}

	async resync() {
		if (!this.dialogOpen) return undefined;
		if (this.loading) {
			this.pending = true;
			return this.loadingPromise;
		}
		this.loading = true;
		this.loadingPromise = this.load()
			.then((result) => {
				this.data = result.payload;
				if (result.config) this.mcpConfig = result.config;
				this.error = "";
			})
			.catch((error) => {
				this.error = errorMessage(error);
			})
			.finally(() => {
				this.loading = false;
				this.loaded = true;
				if (this.configError) this.configStatus = { text: this.configError, kind: "error" };
				// Re-rendering the textarea must not clobber unsaved user edits.
				if (!this.configDirty) {
					this.configText = JSON.stringify(this.mcpConfig ?? { mcpServers: {} }, null, 2);
				}
				if (this.pending) {
					this.pending = false;
					this.resync();
				}
			});
		return this.loadingPromise;
	}

	async load() {
		let workspace = "";
		try {
			const current = await this.bridge?.call?.("workspace", "current", {});
			workspace = current?.workspace?.path || "";
		} catch {
			// The resources panel still works without an active workspace.
		}
		const payload = await this.call("resources.list", workspace ? { workspace } : {});
		let config = null;
		try {
			config = await this.call("mcp.config.get", {});
			this.configError = "";
		} catch (error) {
			this.configError = errorMessage(error);
		}
		return { payload, config };
	}

	async refresh() {
		try {
			await this.call("resources.refresh", {});
		} catch {
			// A failed refresh still reloads the visible state below.
		}
		return this.resync();
	}

	async saveMCPConfig() {
		if (!this.dialogOpen) return;
		this.configStatus = { text: "Saving…", kind: "info" };
		try {
			const text = this.#dialog?.querySelector("textarea")?.value ?? "";
			const value = JSON.parse(text || "{}");
			if (!value || typeof value !== "object" || Array.isArray(value) ||
				!value.mcpServers || typeof value.mcpServers !== "object" || Array.isArray(value.mcpServers)) {
				throw new Error('config must contain an "mcpServers" object');
			}
			await this.call("mcp.config.save", value);
			this.configDirty = false;
			this.mcpConfig = value;
			this.configText = JSON.stringify(value, null, 2);
			this.configError = "";
			this.configStatus = { text: "Saved", kind: "ok" };
			await this.resync();
		} catch (error) {
			this.configStatus = { text: errorMessage(error), kind: "error" };
		}
	}

	setData(state) {
		if (!state || !this.dialogOpen) return;
		this.state = state;
		clearTimeout(this.refreshTimer);
		this.refreshTimer = setTimeout(() => this.resync(), 250);
	}

	runCommand(command) {
		if ((command === "refresh" || command === "resources.refresh") && this.dialogOpen) {
			this.refresh();
		}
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

	render() {
		const data = this.data;
		const skills = Array.isArray(data?.skills) ? data.skills : [];
		const servers = Array.isArray(data?.mcp?.servers) ? data.mcp.servers : [];
		const skillErrors = Array.isArray(data?.skill_errors) ? data.skill_errors : [];
		// Empty placeholders appear only after the first load attempt, matching
		// the pre-Lit panel that rendered nothing before its first resync.
		const showEmpty = this.loaded || Boolean(this.error);
		const status = this.configStatus || { text: "", kind: "" };
		return html`
			<div class="dock">
				<button
					type="button"
					class="dock-button"
					aria-haspopup="dialog"
					aria-expanded=${this.dialogOpen ? "true" : "false"}
					@click=${() => this.openDialog()}
				>MCP / Skills</button>
			</div>
			<dialog
				class="resources-dialog"
				aria-label="MCP / Skills"
				@close=${() => { this.dialogOpen = false; }}
			>
				<div class="panel">
					<div class="head">
						<span class="title">MCP / Skills</span>
						<span class="spacer"></span>
						<span class="muted">${data?.updated_at ? formatTime(data.updated_at) : ""}</span>
						<button type="button" ?disabled=${this.loading} @click=${() => this.refresh()}>${tr("刷新", "Refresh")}</button>
						<button type="button" class="close-button" aria-label=${tr("关闭", "Close")} @click=${() => this.closeDialog()}>×</button>
					</div>
					<div class="dirs">
						${data
							? html`
								${kv(tr("全局目录", "Global directory"), data.skills_global_dir || tr("禁用", "Disabled"))}
								${kv(tr("工作区目录", "Workspace directory"), data.skills_workspace_dir || tr("禁用", "Disabled"))}
								${kv("MCP", data.mcp?.enabled ? tr("启用", "Enabled") : tr("禁用", "Disabled"))}
								${kv(tr("超时", "Timeout"), `${formatNumber(data.mcp?.timeout_ms)} ms`)}
							`
							: null}
					</div>
					<div class="error" ?hidden=${!this.error}>${this.error}</div>
					<div class="grid">
						<section>
							<h3 class="section-title">Skills</h3>
							<div>
								${when(skills.length === 0 && showEmpty, () => html`<div class="empty">${tr("未发现 Skills。", "No skills found.")}</div>`)}
								${repeat(skills, (skill) => skill.path || `${skill.source || "config"}:${skill.name || "unknown"}`, (skill) => renderSkill(skill))}
								${repeat(skillErrors, (_issue, index) => `skill-error-${index}`, (issue) => html`<div class="error">${issue}</div>`)}
							</div>
						</section>
						<section>
							<h3 class="section-title">MCP Servers</h3>
							<div>
								${when(servers.length === 0 && showEmpty, () => html`<div class="empty">${tr("未配置 MCP 服务器。", "No MCP servers configured.")}</div>`)}
								${repeat(servers, (server, index) => server.name || `server-${index}`, (server) => renderServer(server))}
							</div>
						</section>
					</div>
					<details class="config">
						<summary>${tr("MCP JSON 配置", "MCP JSON configuration")}</summary>
						<textarea
							spellcheck="false"
							placeholder='{"mcpServers":{}}'
							.value=${this.configText}
							@input=${() => { this.configDirty = true; }}
						></textarea>
						<div class="config-actions">
							<button type="button" @click=${() => this.saveMCPConfig()}>${tr("保存配置", "Save configuration")}</button>
							<span class=${classMap({
								"config-status": true,
								ok: status.kind === "ok",
								error: status.kind === "error",
								info: status.kind === "info",
							})}>${status.text}</span>
						</div>
						<div class="hint">${tr("修改 mcpServers（Claude 格式）。MCP 开关与超时在插件设置中配置。", "Edit mcpServers in Claude format. Configure MCP and timeouts in plugin settings.")}</div>
					</details>
				</div>
			</dialog>
		`;
	}
}

customElements.define("prompter-resources", PrompterResources);
