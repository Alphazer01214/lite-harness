import { ContextConsumer, LitElement, css, html, repeat } from "/platform/ui/lit.js";
import { bridgeContext } from "/platform/ui/context.js";
import {
	collectSettingsValues,
	pluginSettingsAvailability,
	settingsValuesFromResponse,
} from "./settings-form.js";

const STATE_LABELS = Object.freeze({
	inactive: "未激活",
	loading: "加载中",
	active: "运行中",
	stopping: "停止中",
	failed: "失败",
	missing: "缺失",
});

const customEntryLoads = new Map();

function displayState(plugin, instance) {
	if (!plugin || plugin.missing) return "missing";
	return instance?.state || plugin?.state || "inactive";
}

function selectedInstance(plugin, store) {
	const instances = Array.isArray(plugin?.instances) ? plugin.instances : [];
	const selectedID = store?.selectedInstances?.get(plugin?.name) || plugin?.selected_instance_id;
	return instances.find((instance) => instance?.instance_id === selectedID)
		|| instances.find((instance) => instance?.instance_id === plugin?.selected_instance_id)
		|| instances[0]
		|| null;
}

function instanceDescription(instance) {
	return `${instance?.instance_id || "实例"} · G${instance?.generation || 0} · ${STATE_LABELS[instance?.state] || instance?.state || "未知"}`;
}

export class LaPluginDetail extends LitElement {
	static properties = {
		store: { attribute: false },
		model: { attribute: false },
		selectedId: { type: String },
		onStart: { attribute: false },
		onStop: { attribute: false },
		onAutostart: { attribute: false },
		savingAutostart: { state: true },
	};

	static styles = css`
		:host {
			display: block;
			overflow: auto;
			padding: 2px 2px 8px;
		}
		.overview h3,
		.section h3 {
			margin: 16px 0 8px;
			font-size: 11px;
			color: var(--la-muted);
			font-weight: 600;
			letter-spacing: 0.05em;
		}
		.overview-title {
			display: block;
			margin-top: 4px;
			font-size: 15px;
		}
		.overview-hint {
			color: var(--la-muted);
			font-size: 12px;
			line-height: 1.6;
			margin: 6px 0 12px;
		}
		.stats {
			display: flex;
			flex-wrap: wrap;
			gap: 6px;
		}
		.badge {
			display: inline-flex;
			align-items: center;
			gap: 4px;
			padding: 1px 8px;
			border-radius: 9px;
			border: 1px solid var(--la-border);
			font-size: 11px;
			color: var(--la-muted);
			background: var(--la-layer);
		}
		.badge.state-active {
			color: var(--la-success);
			border-color: color-mix(in srgb, var(--la-success) 45%, transparent);
			background: color-mix(in srgb, var(--la-success) 9%, transparent);
		}
		.badge.state-loading,
		.badge.state-stopping {
			color: var(--la-warning);
			border-color: color-mix(in srgb, var(--la-warning) 45%, transparent);
			background: color-mix(in srgb, var(--la-warning) 10%, transparent);
		}
		.badge.state-failed,
		.badge.state-missing {
			color: var(--la-danger);
			border-color: color-mix(in srgb, var(--la-danger) 45%, transparent);
			background: var(--la-danger-surface);
		}
		.links {
			display: flex;
			flex-wrap: wrap;
			gap: 6px;
		}
		.header {
			display: flex;
			flex-wrap: wrap;
			align-items: flex-start;
			justify-content: space-between;
			gap: 12px;
			margin-top: 4px;
		}
		.identity {
			display: flex;
			flex-direction: column;
			gap: 6px;
			min-width: 0;
		}
		.name-row {
			display: flex;
			align-items: baseline;
			gap: 8px;
			min-width: 0;
		}
		.name {
			overflow-wrap: anywhere;
			font-size: 17px;
			letter-spacing: -0.01em;
		}
		.version {
			color: var(--la-faint);
			font-size: 11px;
			font-family: var(--la-mono);
		}
		.badges {
			display: flex;
			gap: 6px;
		}
		.header-actions {
			display: flex;
			gap: 6px;
			flex: none;
		}
		button {
			height: 28px;
			padding: 0 10px;
			border: 1px solid var(--la-border);
			border-radius: 8px;
			background: var(--la-panel);
			color: var(--la-text);
			font: inherit;
			font-size: 12px;
			cursor: pointer;
		}
		button:not([role="switch"]):hover:not(:disabled) {
			background: var(--la-hover);
		}
		button:disabled {
			opacity: 0.5;
			cursor: default;
		}
		button.primary {
			border-color: var(--la-accent);
			color: var(--la-accent-strong);
		}
		button.danger {
			border-color: color-mix(in srgb, var(--la-danger) 45%, transparent);
			color: var(--la-danger);
		}
		.autostart {
			display: flex;
			align-items: center;
			justify-content: space-between;
			gap: 12px;
			margin-top: 12px;
			font-size: 13px;
		}
		.autostart small { display: block; margin-top: 3px; color: var(--la-muted); }
		button[role="switch"] {
			flex: none;
			width: 34px;
			height: 20px;
			padding: 3px;
			border: 0;
			border-radius: 12px;
			background: var(--la-muted);
		}
		button[role="switch"]::before {
			content: "";
			display: block;
			width: 14px;
			height: 14px;
			border-radius: 50%;
			background: white;
		}
		button[role="switch"][aria-checked="true"] { background: var(--la-accent); }
		button[role="switch"][aria-checked="true"]::before { transform: translateX(14px); }
		button[role="switch"]:hover:not(:disabled) { filter: brightness(0.9); }
		.description {
			margin: 10px 0;
			color: var(--la-muted);
			font-size: 12px;
			line-height: 1.6;
		}
		.failure {
			padding: 8px 10px;
			border: 1px solid color-mix(in srgb, var(--la-danger) 40%, transparent);
			background: var(--la-danger-surface);
			border-radius: 8px;
			color: var(--la-danger);
			font-size: 12px;
			margin-bottom: 10px;
		}
		.meta {
			color: var(--la-muted);
			font-size: 12px;
		}
		select {
			border: 1px solid var(--la-border);
			border-radius: 8px;
			background: var(--la-panel);
			color: var(--la-text);
			padding: 5px 8px;
			font: inherit;
			font-size: 12px;
			max-width: 100%;
		}
		.chips {
			display: flex;
			flex-wrap: wrap;
			gap: 5px;
			margin: 4px 0 6px;
		}
		.chips-label {
			display: block;
			font-size: 11px;
			color: var(--la-muted);
			margin-top: 8px;
		}
		.chip {
			display: inline-flex;
			align-items: center;
			height: 22px;
			padding: 0 8px;
			border: 1px solid var(--la-border);
			border-radius: 999px;
			background: var(--la-layer);
			font-size: 11px;
			color: var(--la-muted);
			font-family: var(--la-mono);
		}
		button.chip {
			cursor: pointer;
			background: var(--la-panel);
		}
		button.chip:hover {
			border-color: var(--la-accent);
			color: var(--la-accent-strong);
			background: var(--la-accent-soft);
		}
		.muted {
			color: var(--la-muted);
			font-size: 12px;
		}
		.settings-note {
			color: var(--la-muted);
			font-size: 11px;
			margin-bottom: 6px;
		}
		.settings-error {
			color: var(--la-danger);
			font-size: 12px;
		}
	`;

	#bridgeConsumer = new ContextConsumer(this, {
		context: bridgeContext,
		subscribe: true,
		callback: () => this.requestUpdate(),
	});
	#settingsKey = "";
	#settings = { values: {}, status: { message: "", kind: "info" }, busy: false, custom: false, error: "" };
	#customElement = null;
	#offStore = null;

	willUpdate(changed) {
		if (!changed.has("store")) return;
		this.#offStore?.();
		this.#offStore = this.store?.subscribe?.(() => this.requestUpdate()) || null;
	}

	disconnectedCallback() {
		super.disconnectedCallback();
		this.#offStore?.();
		this.#offStore = null;
	}

	get bridge() {
		return this.#bridgeConsumer.value ?? null;
	}

	constructor() {
		super();
		this.store = null;
		this.model = null;
		this.selectedId = "";
		this.onStart = null;
		this.onStop = null;
		this.onAutostart = null;
	}

	#selectPlugin(name) {
		this.dispatchEvent(new CustomEvent("la-select-plugin", {
			bubbles: true,
			composed: true,
			detail: { name },
		}));
	}

	#selectInstance(pluginName, instanceID) {
		this.dispatchEvent(new CustomEvent("la-select-instance", {
			bubbles: true,
			composed: true,
			detail: { plugin: pluginName, instanceId: instanceID },
		}));
	}

	async #toggleAutostart(plugin) {
		this.savingAutostart = true;
		try {
			await this.onAutostart(plugin);
		} finally {
			this.savingAutostart = false;
		}
	}

	#action(plugin, action) {
		const handler = action === "stop" ? this.onStop : this.onStart;
		handler?.(plugin);
	}

	updated() {
		this.#syncSettings();
	}

	#syncSettings() {
		const store = this.store;
		const plugin = this.selectedId ? store?.plugin(this.selectedId) : null;
		const key = plugin ? `${plugin.name}:${plugin.state}` : "";
		if (key === this.#settingsKey) return;
		this.#settingsKey = key;
		this.#settings = {
			values: {},
			status: { message: "", kind: "info" },
			busy: false,
			custom: Boolean(plugin?.settings?.component && plugin?.ui?.entry),
			error: "",
		};
		this.#customElement = null;
		if (!plugin) return;
		const availability = pluginSettingsAvailability(plugin);
		if (!availability.available) {
			this.#settings.status = { message: availability.message || "插件未启动", kind: "info" };
			this.requestUpdate();
			return;
		}
		if (this.#settings.custom) {
			this.requestUpdate();
			void this.updateComplete.then(() => this.#mountCustomSettings(plugin));
			return;
		}
		void this.#loadSettings(plugin);
	}

	async #mountCustomSettings(plugin) {
		const tag = plugin.settings.component;
		try {
			if (!customElements.get(tag)) {
				const url = `/plugins/${encodeURIComponent(plugin.name)}/${plugin.ui.entry}`;
				let load = customEntryLoads.get(url);
				if (!load) {
					load = import(url);
					customEntryLoads.set(url, load);
					load.catch(() => customEntryLoads.delete(url));
				}
				await load;
				await customElements.whenDefined(tag);
			}
			if (this.#settingsKey !== `${plugin.name}:${plugin.state}`) return;
			let root = this.renderRoot.querySelector(".settings-root");
			if (!root) {
				await this.updateComplete;
				root = this.renderRoot.querySelector(".settings-root");
			}
			if (!root) return;
			const element = document.createElement(tag);
			element.dataset.customPanel = plugin.name;
			this.#customElement = element;
			root.replaceChildren(element);
		} catch (error) {
			if (!this.isConnected) return;
			this.#settings.error = `自定义设置面板加载失败：${error instanceof Error ? error.message : String(error)}`;
			this.requestUpdate();
		}
	}

	async #loadSettings(plugin) {
		const request = plugin.settings?.get;
		if (!request?.capability || !request?.method) {
			this.#settings.status = { message: "Settings.get 未配置", kind: "error" };
			this.requestUpdate();
			return;
		}
		if (!this.bridge) return;
		this.#settings.status = { message: "加载中…", kind: "info" };
		this.requestUpdate();
		try {
			const payload = await this.bridge.call(request.capability, request.method, {});
			if (this.#settingsKey !== `${plugin.name}:${plugin.state}`) return;
			this.#settings.values = settingsValuesFromResponse(payload);
			this.#settings.status = { message: "已加载", kind: "success" };
		} catch (error) {
			this.#settings.status = {
				message: error instanceof Error ? error.message : String(error),
				kind: "error",
			};
		}
		this.requestUpdate();
	}

	async #saveSettings(event) {
		const plugin = this.store?.plugin(this.selectedId);
		const request = plugin?.settings?.save;
		if (!plugin || !request?.capability || !request?.method) {
			this.#settings.status = { message: "Settings.save 未配置", kind: "error" };
			this.requestUpdate();
			return;
		}
		if (!this.bridge) return;
		this.#settings.busy = true;
		this.#settings.status = { message: "保存中…", kind: "info" };
		this.requestUpdate();
		try {
			const values = event.detail?.values || collectSettingsValues(plugin.settings?.schema, {});
			await this.bridge.call(request.capability, request.method, { values });
			try {
				globalThis.dispatchEvent?.(new CustomEvent("liteharness:settings-saved", {
					detail: { plugin: plugin.name },
				}));
			} catch {
				// Cross-component refresh is optional.
			}
			this.#settings.busy = false;
			await this.#loadSettings(plugin);
		} catch (error) {
			this.#settings.busy = false;
			this.#settings.status = {
				message: error instanceof Error ? error.message : String(error),
				kind: "error",
			};
			this.requestUpdate();
		}
	}

	#chips(label, values, options = {}) {
		const entries = Array.isArray(values) ? values.filter(Boolean) : [];
		const format = typeof options.format === "function" ? options.format : (value) => value;
		return html`
			<span class="chips-label">${label}</span>
			<div class="chips">
				${entries.length === 0
					? html`<span class="muted">${options.empty || "无"}</span>`
					: entries.map((value) => options.onSelect
						? html`<button class="chip" type="button" title=${`查看 ${format(value)}`} @click=${() => options.onSelect(value)}>${format(value)}</button>`
						: html`<span class="chip">${format(value)}</span>`)}
			</div>
		`;
	}

	#renderOverview() {
		const store = this.store;
		const plugins = store?.plugins || [];
		const counts = new Map();
		for (const plugin of plugins) {
			const state = plugin?.missing ? "missing" : (plugin?.state || "inactive");
			counts.set(state, (counts.get(state) || 0) + 1);
		}
		const configurable = plugins.filter((plugin) =>
			!plugin?.missing && Array.isArray(plugin?.settings?.schema) && plugin.settings.schema.length > 0);
		return html`
			<div class="overview">
				<strong class="overview-title">选择一个插件节点</strong>
				<p class="overview-hint">点击左侧图中的节点，查看状态、实例、依赖和设置。点击空白处清除选择。</p>
				<div class="stats">
					${counts.size === 0
						? html`<span class="muted">暂无插件</span>`
						: ["active", "loading", "inactive", "stopping", "failed", "missing"]
							.filter((state) => counts.has(state))
							.map((state) => html`<span class=${`badge state-${state}`}>${counts.get(state)} ${STATE_LABELS[state]}</span>`)}
				</div>
				<div class="section">
					<h3>可配置插件</h3>
					<div class="links">
						${configurable.length === 0
							? html`<span class="muted">暂无插件声明设置。</span>`
							: configurable.map((plugin) => html`
								<button class="chip" type="button" title=${`查看 ${plugin.name} 的设置`} @click=${() => this.#selectPlugin(plugin.name)}>${plugin.name}</button>
							`)}
					</div>
				</div>
			</div>
		`;
	}

	render() {
		const store = this.store;
		if (!this.selectedId) return this.#renderOverview();
		const node = (this.model?.nodes || []).find((item) => item.id === this.selectedId && item.kind === "plugin");
		if (!node) return this.#renderOverview();
		const plugin = store?.plugin(this.selectedId) || null;
		const missing = !plugin || plugin.missing === true;
		const instance = missing ? null : selectedInstance(plugin, store);
		const state = missing ? "missing" : displayState(plugin, instance);
		const busy = state === "loading" || state === "stopping";
		const blocked = !missing && state !== "active" && plugin?.enabled === false;
		const instances = Array.isArray(plugin?.instances) ? plugin.instances : [];
		const schema = Array.isArray(plugin?.settings?.schema) ? plugin.settings.schema : [];
		const custom = Boolean(plugin?.settings?.component && plugin?.ui?.entry);
		const availability = pluginSettingsAvailability(plugin);
		const showSettingsHost = !missing && plugin && (custom || schema.length > 0);
		return html`
			<header class="header">
				<div class="identity">
					<div class="name-row">
						<strong class="name">${this.selectedId}</strong>
						${plugin?.version ? html`<span class="version">${plugin.version}</span>` : null}
					</div>
					<div class="badges">
						<span class=${`badge state-${state}`}>${missing ? "缺失" : (STATE_LABELS[state] || state)}</span>
						${!missing ? html`<span class=${`badge ${plugin.enabled === false ? "state-failed" : "state-active"}`}>${plugin.enabled === false ? "禁用" : "启用"}</span>` : null}
					</div>
				</div>
				<div class="header-actions">
					${missing ? null : html`
						<button
							class=${state === "active" ? "danger" : "primary"}
							type="button"
							?disabled=${busy || blocked}
							title=${busy ? `${plugin.name} ${state === "loading" ? "加载中" : "停止中"}` : blocked ? `${plugin.name} 已禁用，无法启动` : state === "active" ? `停止 ${plugin.name}` : `启动 ${plugin.name}`}
							@click=${() => this.#action(plugin, state === "active" ? "stop" : "start")}
						>${busy ? (state === "loading" ? "加载中…" : "停止中…") : state === "active" ? "停止" : "启动"}</button>
					`}
					<button type="button" @click=${() => this.#selectPlugin("")}>清除选择</button>
				</div>
			</header>
			${!missing && plugin?.description ? html`<p class="description">${plugin.description}</p>` : null}
			${missing ? null : html`
				<div class="autostart">
					<div>自启动<small>下次启动服务时生效。关闭后仍可能随依赖方启动。</small></div>
					<button type="button" role="switch" aria-label=${`${plugin.name} 自启动`}
						aria-checked=${String(!!plugin.autostart)} ?disabled=${this.savingAutostart || !this.onAutostart}
						@click=${() => this.#toggleAutostart(plugin)}></button>
				</div>
			`}
			${!missing && instance?.failure_message
				? html`<div class="failure">${instance.failure_code || "failed"}: ${instance.failure_message}</div>`
				: null}
			<div class="section">
				<h3>实例</h3>
				${missing
					? html`<span class="muted">未在插件目录中发现该依赖，没有可展示的实例。</span>`
					: instances.length === 0
						? html`<span class="muted">暂无实例。</span>`
						: instances.length === 1
							? html`<span class="meta">${instanceDescription(instances[0])}</span>`
							: html`<select aria-label=${`${plugin.name} 实例`} @change=${(event) => this.#selectInstance(plugin.name, event.target.value)}>
								${instances.map((item) => html`<option value=${item.instance_id || ""} ?selected=${item.instance_id === instance?.instance_id}>${instanceDescription(item)}</option>`)}
							</select>`}
				${!missing && instance
					? this.#chips("注册方法（Registration）", instance.registrations, {
						empty: "无注册方法",
						format: (item) => `${item?.capability || ""}.${item?.method || ""}`,
					})
					: null}
			</div>
			<div class="section">
				<h3>关系</h3>
				${this.#chips("Capability", node.provides, { empty: "无 Capability" })}
				${this.#chips("硬依赖", node.dependsOn, { empty: "无硬依赖", onSelect: (value) => this.#selectPlugin(value) })}
				${this.#chips("被依赖", node.usedBy, { empty: "无依赖方", onSelect: (value) => this.#selectPlugin(value) })}
				${this.#chips("UI 挂载（Mount）", node.mounts, {
					empty: "无 UI 挂载",
					format: (mount) => `${mount?.plugin || this.selectedId}:${mount?.id || ""}`,
				})}
			</div>
			${showSettingsHost ? html`
				<div class="section">
					<h3>设置</h3>
					${instances.length > 1 ? html`<div class="settings-note">设置作用于当前活跃实例，不随实例选择改变。</div>` : null}
					${!availability.available
						? html`<span class="muted">${availability.message}</span>`
						: this.#settings.error
							? html`<span class="settings-error">${this.#settings.error}</span>`
							: custom
								? html`<div class="settings-root"></div>`
								: html`<la-settings-form
									.pluginName=${plugin.name}
									.schema=${schema}
									.values=${this.#settings.values}
									.status=${this.#settings.status}
									.busy=${this.#settings.busy}
									@la-settings-save=${(event) => this.#saveSettings(event)}
								></la-settings-form>`}
				</div>
			` : null}
		`;
	}
}

customElements.define("la-plugin-detail", LaPluginDetail);
