import { LitElement, css, html } from "/platform/ui/lit.js";
import "./plugin-detail.js";
import { t, stateLabel } from "../i18n/index.js";
import { watchPreferences } from "../preferences.js";

export class LaPluginCenter extends LitElement {
	static properties = {
		store: { attribute: false },
		open: { type: Boolean },
		query: { state: true },
		onStart: { attribute: false },
		onStop: { attribute: false },
		onAutostart: { attribute: false },
		onRescan: { attribute: false },
	};

	static styles = css`
		:host { display: flex; flex-direction: column; min-width: 0; min-height: 0; }
		:host([hidden]) { display: none; }
		.header { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 10px 14px; border-bottom: 1px solid var(--la-border); }
		.summary { color: var(--la-muted); font-size: 12px; }
		button {
			display: inline-flex;
			align-items: center;
			justify-content: center;
			height: 30px;
			padding: 0 11px;
			border: 1px solid var(--la-border);
			border-radius: 9px;
			background: var(--la-panel);
			color: var(--la-text);
			font: inherit;
			font-size: 12px;
			cursor: pointer;
		}
		button:hover:not(:disabled) {
			background: var(--la-hover);
		}
		button:disabled {
			opacity: 0.5;
			cursor: default;
		}
		.action-status {
			min-height: 20px;
			padding: 5px 16px 3px;
			font-size: 12px;
			color: var(--la-muted);
		}
		.action-status:empty { display: none; }
		.action-status.error {
			color: var(--la-danger);
		}
		.action-status.success {
			color: var(--la-success);
		}
		.body {
			display: grid;
			grid-template-columns: 246px minmax(0, 1fr);
			flex: 1;
			min-height: 0;
		}
		.plugin-list {
			display: flex;
			flex-direction: column;
			min-height: 0;
			background: var(--la-sidebar);
			border-right: 1px solid var(--la-border);
		}
		input {
			min-width: 0;
			margin: 14px 14px 10px;
			padding: 9px 12px;
			background: var(--la-panel);
			border: 1px solid var(--la-border);
			color: inherit;
			border-radius: 9px;
			font: inherit;
			font-size: 13px;
		}
		input:focus-visible, button:focus-visible { outline: 2px solid var(--la-accent); }
		.rows { overflow: auto; padding: 0 9px 12px; }
		.rows button {
			width: 100%;
			height: 42px;
			margin-top: 2px;
			gap: 10px;
			background: transparent;
			border: 0;
			font-size: 13px;
		}
		.rows button[aria-current="true"] {
			background: var(--la-accent-soft);
			color: var(--la-accent-strong);
			font-weight: 600;
		}
		.label { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
		.dot { flex: none; width: 7px; height: 7px; border-radius: 50%; background: var(--la-faint); }
		.active { background: var(--la-success); }
		.failed { background: var(--la-danger); }
		.loading, .stopping { background: var(--la-warning); }
		.state { margin-left: auto; color: var(--la-muted); font-size: 11px; flex: none; font-weight: 400; }
		.empty { text-align: center; padding: 32px 8px; color: var(--la-muted); font-size: 13px; }
		la-plugin-detail[hidden] { display: none !important; }
		.detail-pane { min-width: 0; overflow: auto; padding: 20px 24px; }
		.back { display: none; }
		@media (max-width: 780px) {
			.body { grid-template-columns: minmax(0, 1fr); }
			.plugin-list { border: none; }
			.body[data-detail] .plugin-list, .body:not([data-detail]) .detail-pane { display: none; }
			.detail-pane { padding: 12px; }
			.back { display: inline-flex; margin-bottom: 12px; }
			.rows button { height: 46px; }
		}
	`;

	constructor() {
		super();
		watchPreferences(this);
		this.store = null;
		this.open = false;
		this.query = "";
		this.onStart = null;
		this.onStop = null;
		this.onAutostart = null;
		this.onRescan = null;
	}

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

	#selectPlugin(name) {
		this.store?.setSelectedPlugin(name);
		this.renderRoot.querySelector(".detail-pane").scrollTop = 0;
	}

	#rescan() {
		this.onRescan?.();
	}

	render() {
		const store = this.store;
		const query = this.query.trim().toLowerCase();
		const plugins = (store?.plugins || []).filter(p =>
			[p.name, ...(p.provides || []), ...(p.requires || []), ...(p.consumes || [])]
				.some(value => value.toLowerCase().includes(query)));
		const selected = store?.selectedPlugin || "";
		const current = selected || store?.plugins?.[0]?.name || "";
		const filtered = current && !plugins.some(plugin => plugin.name === current);
		const status = store?.actionStatus || {};
		const message = status.plugin && (filtered || status.plugin !== current) ? "" : status.message;
		return html`
			<header class="header">
				<span class="summary">${store?.summary?.()}</span>
				<button type="button" @click=${() => this.#rescan()}>${t("rescan")}</button>
			</header>
			<div class=${`action-status ${status.kind || "info"}`} aria-live="polite">${typeof message === "function" ? message() : message || ""}</div>
			<div class="body" ?data-detail=${!!selected}>
				<section class="plugin-list" aria-label=${t("list")}>
					<input type="search" aria-label=${t("search")} placeholder=${t("search")}
						.value=${this.query} @input=${event => { this.query = event.target.value; }}
						@keydown=${event => { if (event.key === "Enter" && !event.isComposing && plugins.length) this.#selectPlugin(plugins[0].name); }}>
					<div class="rows">
						${plugins.map(p => html`
							<button type="button" aria-current=${String(p.name === current)} @click=${() => this.#selectPlugin(p.name)}>
								<i class=${`dot ${p.state}`}></i>
								<span class="label">${p.name}</span>
								<span class="state">${stateLabel(p.state)}</span>
							</button>
						`)}
						${plugins.length ? null : html`<div class="empty">${t("empty")}</div>`}
					</div>
				</section>
				<aside class="detail-pane" aria-label=${t("detail")}>
					<button class="back" @click=${() => this.#selectPlugin("")}>‹ ${t("backList")}</button>
					${filtered ? html`<p class="empty" role="status">${t("filteredPlugin", { name: current })}</p>` : null}
					<la-plugin-detail ?hidden=${!!filtered}
						.store=${store}
						.selectedId=${this.open ? current : ""}
						.onStart=${this.onStart}
						.onStop=${this.onStop}
						.onAutostart=${this.onAutostart}
						@la-select-instance=${(event) => store?.setSelectedInstance(event.detail?.plugin, event.detail?.instanceId)}
					></la-plugin-detail>
				</aside>
			</div>
		`;
	}
}

customElements.define("la-plugin-center", LaPluginCenter);
