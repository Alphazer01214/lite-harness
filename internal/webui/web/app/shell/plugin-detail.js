import { t, stateLabel, pluginText, applyPluginLocale } from "../i18n/index.js";
import { watchPreferences } from "../preferences.js";
import { ContextConsumer, LitElement, css, html } from "/platform/ui/lit.js";
import { bridgeContext } from "/platform/ui/context.js";
import {
	collectSettingsValues,
	pluginSettingsAvailability,
	settingsValuesFromResponse,
} from "./settings-form.js";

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
	return `${instance?.instance_id || t("instance")} · G${instance?.generation || 0} · ${stateLabel(instance?.state) || t("unknown")}`;
}

export class LaPluginDetail extends LitElement {
	static properties = {
		store: { attribute: false },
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
		.section { border-top: 1px solid var(--la-border); margin-top: 18px; }
		.section h3 {
			margin: 16px 0 12px;
			font-size: 14px;
			color: var(--la-muted);
			font-weight: 600;
			letter-spacing: 0.05em;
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
			font-size: 21px;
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
		details { margin-top: 12px; font-size: 12px; }
		summary { cursor: pointer; color: var(--la-muted); }
		.autostart {
			background: var(--la-layer);
			border-radius: 10px;
			padding: 12px 14px;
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
		.capabilities {
			display: grid;
			grid-template-columns: minmax(124px, auto) minmax(0, 1fr);
			align-items: baseline;
			column-gap: 16px;
		}
		@media (max-width: 600px) {
			.capabilities { grid-template-columns: minmax(0, 1fr); }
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
			min-height: 23px; word-break: break-all;
			padding: 0 8px;
			border: 1px solid var(--la-border);
			border-radius: 6px;
			background: var(--la-layer);
			font-size: 11px;
			color: var(--la-muted);
			font-family: var(--la-mono);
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
		watchPreferences(this, () => {
			if (this.#customElement) this.#localize(this.#customElement, this.selectedId);
		});
		this.store = null;
		this.selectedId = "";
		this.onStart = null;
		this.onStop = null;
		this.onAutostart = null;
	}

	#localize(element, name) {
		applyPluginLocale(element, name, diagnostic => this.store.addLocalDiagnostic(diagnostic));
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

	updated(changed) {
		if (changed.has("selectedId")) this.renderRoot.querySelector("details")?.removeAttribute("open");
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
			this.#settings.status = { message: availability.message || t("notStarted"), kind: "info" };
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
			this.#localize(element, plugin.name);
			this.#customElement = element;
			root.replaceChildren(element);
		} catch (error) {
			if (!this.isConnected) return;
			this.#settings.error = error instanceof Error ? error.message : String(error);
			this.requestUpdate();
		}
	}

	async #loadSettings(plugin) {
		const request = plugin.settings?.get;
		if (!request?.capability || !request?.method) {
			this.#settings.status = { key: "noGet", kind: "error" };
			this.requestUpdate();
			return;
		}
		if (!this.bridge) return;
		this.#settings.status = { key: "loading", kind: "info" };
		this.requestUpdate();
		try {
			const payload = await this.bridge.call(request.capability, request.method, {});
			if (this.#settingsKey !== `${plugin.name}:${plugin.state}`) return;
			this.#settings.values = settingsValuesFromResponse(payload);
			this.#settings.status = { key: "loaded", kind: "success" };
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
			this.#settings.status = { key: "noSave", kind: "error" };
			this.requestUpdate();
			return;
		}
		if (!this.bridge) return;
		this.#settings.busy = true;
		this.#settings.status = { key: "saving", kind: "info" };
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
					? html`<span class="muted">${options.empty || t("none")}</span>`
					: entries.map((value) => html`<span class="chip">${format(value)}</span>`)}
			</div>
		`;
	}

	render() {
		const store = this.store;
		const plugin = store?.plugin(this.selectedId) || null;
		if (!plugin) return html`<p class="muted">${t("choosePlugin")}</p>`;
		const missing = plugin.missing === true;
		const description = pluginText(plugin.i18n, "description", plugin.description);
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
						<span class=${`badge state-${state}`}>${stateLabel(state)}</span>
						${plugin.enabled === false ? html`<span class="badge state-failed">${t("disabled")}</span>` : null}
					</div>
				</div>
				<div class="header-actions">
					${missing ? null : html`
						<button
							class=${state === "active" ? "danger" : "primary"}
							type="button"
							?disabled=${busy || blocked}
							title=${blocked ? t("blocked", { name: plugin.name }) : `${busy ? stateLabel(state) : t(state === "active" ? "stop" : "start")} ${plugin.name}`}
							@click=${() => this.#action(plugin, state === "active" ? "stop" : "start")}
						>${busy ? (state === "loading" ? t("loading") : t("stopping")) : state === "active" ? t("stop") : t("start")}</button>
					`}
				</div>
			</header>
			${!missing && description ? html`<p class="description">${description}</p>` : null}
			${missing ? null : html`
				<div class="autostart">
					<div>${t("autostart")}<small>${t("nextStart")}</small></div>
					<button type="button" role="switch" aria-label=${`${plugin.name} ${t("autostart")}`}
						aria-checked=${String(!!plugin.autostart)} ?disabled=${this.savingAutostart || !this.onAutostart}
						@click=${() => this.#toggleAutostart(plugin)}></button>
				</div>
			`}
			${!missing && instance?.failure_message
				? html`<div class="failure">${instance.failure_code || "failed"}: ${instance.failure_message}</div>`
				: null}
			<div class="section">
				<h3>${t("instances")}</h3>
				${missing
					? html`<span class="muted">${t("missingInstances")}</span>`
					: instances.length === 0
						? html`<span class="muted">${t("noInstances")}</span>`
						: instances.length === 1
							? html`<span class="meta">${instanceDescription(instances[0])}</span>`
							: html`<select aria-label=${`${plugin.name} ${t("instance")}`} @change=${(event) => this.#selectInstance(plugin.name, event.target.value)}>
								${instances.map((item) => html`<option value=${item.instance_id || ""} ?selected=${item.instance_id === instance?.instance_id}>${instanceDescription(item)}</option>`)}
							</select>`}
				${!missing && instance
					? html`<details><summary>${t("methods")} (${instance.registrations?.length || 0})</summary>
						${this.#chips("", instance.registrations, {
						empty: t("noMethods"),
						format: (item) => `${item?.kind === "consume" ? "Consume" : "Register"} · ${item?.capability || ""}.${item?.method || ""}`,
					})}</details>`
					: null}
			</div>
			<div class="section">
				<h3>${t("capabilities")}</h3>
				<div class="capabilities">
					${this.#chips(t("provides"), plugin.provides, { empty: t("noProvides") })}
					${this.#chips(t("requires"), plugin.requires, { empty: t("noRequires") })}
					${this.#chips(t("consumes"), plugin.consumes, { empty: t("noConsumes") })}
					${this.#chips(t("mounts"), plugin.mounts, {
						empty: t("noMounts"),
						format: (mount) => `${mount?.plugin || this.selectedId}:${mount?.id || ""}`,
					})}
				</div>
			</div>
			${showSettingsHost ? html`
				<div class="section">
					<h3>${t("settings")}</h3>
					${instances.length > 1 ? html`<div class="settings-note">${t("activeNote")}</div>` : null}
					${!availability.available
						? html`<span class="muted">${availability.message}</span>`
						: this.#settings.error
							? html`<span class="settings-error">${t("customError", { error: this.#settings.error })}</span>`
							: custom
								? html`<div class="settings-root"></div>`
								: html`<la-settings-form
									.pluginName=${plugin.name}
									.schema=${schema}
									.i18n=${plugin.i18n}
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
