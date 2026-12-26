import { t, stateLabel } from "../i18n/index.js";
import { watchPreferences } from "../preferences.js";
import { LitElement, css, html } from "/platform/ui/lit.js";

const ICONS = {
	settings: html`<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M10 2h4l.7 2.5 2 .9 2.4-1.2 2.8 3-1.3 2.3.8 2.1 2.1.7-1 4-2.6.1-1.5 1.9.4 2.6-3.8 1.5-1.6-2-2.7.1-1.6 2-3.7-1.7.5-2.6-1.6-2-2.6-.2-.8-4 2.4-.9.7-2-1.2-2.4 3-2.8 2.3 1.3 2-.8Z"/><circle cx="12" cy="12" r="3.6"/></svg>`,
	diagnostics: html`<svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M8 2.2 14 13H2L8 2.2Z"></path><path d="M8 6.4v3"></path><path d="M8 11.4h.01"></path></svg>`,
	light: html`<svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" aria-hidden="true"><circle cx="8" cy="8" r="3.1"></circle><path d="M8 1.4v1.4M8 13.2v1.4M1.4 8h1.4M13.2 8h1.4M3.4 3.4l1 1M11.6 11.6l1 1M12.6 3.4l-1 1M4.4 11.6l-1 1"></path></svg>`,
	dark: html`<svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M13.2 9.6A5.6 5.6 0 0 1 6.4 2.8 5.6 5.6 0 1 0 13.2 9.6Z"></path></svg>`,
	chevron: html`<svg class="chevron" viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 6.2 8 10l4-3.8"></path></svg>`,
};

export class LaTopbar extends LitElement {
	static properties = {
		status: { type: String },
		diagnosticCount: { type: Number },
		drawerOpen: { type: Boolean },
		diagnosticsOpen: { type: Boolean },
		versionOpen: { type: Boolean },
		theme: { type: String },
		planHas: { type: Boolean },
		planDone: { type: Number },
		planTotal: { type: Number },
	};

	static styles = css`
		:host {
			display: block;
			flex: none;
		}
		.topbar {
			display: flex;
			align-items: center;
			justify-content: space-between;
			gap: 16px;
			height: 46px;
			padding: 0 12px;
			border-bottom: 1px solid var(--la-border);
			background: var(--la-sidebar);
		}
		.brand {
			display: inline-flex;
			align-items: center;
			gap: 8px;
			min-width: 0;
			height: 32px;
			padding: 0 8px 0 5px;
			margin-left: -5px;
			border: none;
			border-radius: 8px;
			background: transparent;
			color: var(--la-text);
			font: inherit;
			font-weight: 600;
			font-size: 13.5px;
			letter-spacing: -0.01em;
			cursor: pointer;
			transition: background 120ms ease;
		}
		.brand:hover { background: var(--la-hover); }
		.brand[aria-expanded="true"] { background: var(--la-active); }
		.brand:focus-visible {
			outline: 2px solid var(--la-ring);
			outline-offset: 1px;
		}
		.mark {
			width: 26px;
			height: 26px;
			flex: none;
		}
		.chevron {
			flex: none;
			color: var(--la-faint);
			transition: transform 140ms ease, color 120ms ease;
		}
		.brand:hover .chevron { color: var(--la-muted); }
		.brand[aria-expanded="true"] .chevron {
			transform: rotate(180deg);
			color: var(--la-muted);
		}
		@media (prefers-reduced-motion: reduce) {
			.brand { transition: none; }
			.chevron { transition: none; }
		}
		.status {
			display: inline-flex;
			align-items: center;
			gap: 5px;
			color: var(--la-faint);
			font-size: 11px;
			font-weight: 400;
		}
		.status::before {
			content: "";
			width: 6px;
			height: 6px;
			border-radius: 50%;
			background: var(--la-faint);
		}
		.status[data-state="connected"] { color: var(--la-muted); }
		.status[data-state="connected"]::before { background: var(--la-success); }
		.status[data-state="connecting"]::before,
		.status[data-state="reconnecting"]::before { background: var(--la-warning); }
		.status[data-state="closed"]::before { background: var(--la-danger); }
		.actions {
			display: flex;
			align-items: center;
			gap: 4px;
		}
		.toolbar-button {
			display: inline-flex;
			align-items: center;
			gap: 6px;
			height: 30px;
			padding: 0 9px;
			border: none;
			border-radius: 8px;
			background: transparent;
			color: var(--la-muted);
			font: inherit;
			font-size: 12px;
			cursor: pointer;
		}
		.toolbar-button:hover {
			background: var(--la-hover);
			color: var(--la-text);
		}
		@media (max-width: 640px) {
			.topbar { padding: 0 8px; gap: 4px; white-space: nowrap; }
			.actions { gap: 0; }
			.toolbar-button { gap: 4px; padding: 0 6px; height: 36px; }
			.brand > span:nth-child(2), .toolbar-button:disabled { display: none; }
		}
		@media (max-width: 420px) {
			.actions .toolbar-button .count, .brand .status { display: none; }
		}
		.toolbar-button.is-active {
			background: var(--la-active);
			color: var(--la-text);
		}
		.toolbar-button:disabled {
			opacity: 0.45;
			cursor: default;
			background: transparent;
			color: var(--la-faint);
		}
		.toolbar-button:focus-visible {
			outline: 2px solid var(--la-ring);
			outline-offset: 1px;
		}
		.count {
			min-width: 17px;
			padding: 0 5px;
			border-radius: 9px;
			background: var(--la-layer-strong);
			color: var(--la-muted);
			font-size: 10.5px;
			font-weight: 500;
			line-height: 17px;
			text-align: center;
			font-variant-numeric: tabular-nums;
		}
		.toolbar-button.diagnostics.has-items .count {
			background: var(--danger-surface);
			color: var(--la-danger);
		}
		.theme-button {
			width: 30px;
			padding: 0;
			justify-content: center;
		}
	`;

	constructor() {
		super();
		watchPreferences(this);
		this.status = "connecting";
		this.diagnosticCount = 0;
		this.drawerOpen = false;
		this.diagnosticsOpen = false;
		this.versionOpen = false;
		this.theme = "light";
		this.planHas = false;
		this.planDone = 0;
		this.planTotal = 0;
	}

	connectedCallback() {
		super.connectedCallback();
		globalThis.addEventListener?.("liteharness:plan-state", this.#onPlanState);
	}

	disconnectedCallback() {
		globalThis.removeEventListener?.("liteharness:plan-state", this.#onPlanState);
		super.disconnectedCallback();
	}

	#onPlanState = (event) => {
		const detail = event?.detail || {};
		this.planHas = Boolean(detail.has_plan);
		this.planDone = Number(detail.completed) || 0;
		this.planTotal = Number(detail.total) || 0;
	};

	#toggle(type) {
		this.dispatchEvent(new CustomEvent(type, { bubbles: true, composed: true }));
	}

	#openPlan() {
		try {
			globalThis.dispatchEvent?.(new CustomEvent("liteharness:plan-open"));
		} catch {
			// The plan dock may not be mounted yet; nothing to open.
		}
	}

	render() {
		const label = stateLabel(this.status);
		const dark = this.theme === "dark";
		return html`
			<header class="topbar">
				<button
					class="brand"
					type="button"
					aria-expanded=${this.versionOpen ? "true" : "false"}
					aria-haspopup="dialog"
					aria-controls="la-version-popover"
					title=${t("versionTitle")}
					@click=${() => this.#toggle("la-toggle-version")}
				>
					<img class="mark" src="/app/logo-l-core-tile.svg" alt="">
					<span>Lite Harness</span>
					${ICONS.chevron}
					<span class="status" data-state=${this.status} role="status" aria-live="polite">${label}</span>
				</button>
				<div class="actions">
					<button
						class="toolbar-button diagnostics ${this.diagnosticCount > 0 ? "has-items" : ""} ${this.diagnosticsOpen ? "is-active" : ""}"
						type="button"
						?disabled=${this.diagnosticCount === 0}
						aria-expanded=${this.diagnosticsOpen ? "true" : "false"}
						title=${this.diagnosticCount === 0 ? t("noDiagnostics") : t("diagnosticsCount", { n: this.diagnosticCount })}
						@click=${() => this.#toggle("la-toggle-diagnostics")}
					>${ICONS.diagnostics}<span>${t("diagnostics")}</span><span class="count">${this.diagnosticCount}</span></button>
					<button
						class="toolbar-button theme-button"
						type="button"
						title=${dark ? t("toLight") : t("toDark")}
						aria-label=${dark ? t("toLight") : t("toDark")}
						@click=${() => this.#toggle("la-toggle-theme")}
					>${dark ? ICONS.light : ICONS.dark}</button>
					<button
						class="toolbar-button ${this.drawerOpen ? "is-active" : ""}"
						type="button"
						aria-expanded=${this.drawerOpen ? "true" : "false"}
						aria-haspopup="dialog" title=${t("settings")}
						@click=${() => this.#toggle("la-toggle-settings")}
					>${ICONS.settings}<span>${t("settings")}</span></button>
				</div>
			</header>
		`;
	}
}

customElements.define("la-topbar", LaTopbar);
