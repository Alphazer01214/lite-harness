import { LitElement, css, html } from "/platform/ui/lit.js";

const STATUS_LABELS = {
	connecting: "连接中",
	connected: "已连接",
	reconnecting: "重连中",
	closed: "已断开",
};

const ICONS = {
	plugins: html`<svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="2.2" y="2.2" width="5.1" height="5.1" rx="1.4"></rect><rect x="8.7" y="2.2" width="5.1" height="5.1" rx="1.4"></rect><rect x="2.2" y="8.7" width="5.1" height="5.1" rx="1.4"></rect><rect x="8.7" y="8.7" width="5.1" height="5.1" rx="1.4"></rect></svg>`,
	diagnostics: html`<svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M8 2.2 14 13H2L8 2.2Z"></path><path d="M8 6.4v3"></path><path d="M8 11.4h.01"></path></svg>`,
	light: html`<svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" aria-hidden="true"><circle cx="8" cy="8" r="3.1"></circle><path d="M8 1.4v1.4M8 13.2v1.4M1.4 8h1.4M13.2 8h1.4M3.4 3.4l1 1M11.6 11.6l1 1M12.6 3.4l-1 1M4.4 11.6l-1 1"></path></svg>`,
	dark: html`<svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M13.2 9.6A5.6 5.6 0 0 1 6.4 2.8 5.6 5.6 0 1 0 13.2 9.6Z"></path></svg>`,
};

export class LaTopbar extends LitElement {
	static properties = {
		status: { type: String },
		pluginCount: { type: Number },
		diagnosticCount: { type: Number },
		drawerOpen: { type: Boolean },
		diagnosticsOpen: { type: Boolean },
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
			display: flex;
			align-items: center;
			gap: 8px;
			min-width: 0;
			font-weight: 600;
			font-size: 13.5px;
			letter-spacing: -0.01em;
		}
		.mark {
			display: grid;
			place-items: center;
			width: 22px;
			height: 22px;
			border-radius: 7px;
			background: var(--la-text);
			color: var(--la-bg);
			flex: none;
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
		@media (max-width: 540px) {
			.topbar { padding: 0 8px; gap: 4px; white-space: nowrap; }
			.actions { gap: 0; }
			.toolbar-button { gap: 4px; padding: 0 6px; height: 36px; }
			.brand > span:nth-child(2), .toolbar-button:disabled { display: none; }
		}
		@media (max-width: 420px) {
			.actions .toolbar-button .count { display: none; }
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
		this.status = "connecting";
		this.pluginCount = 0;
		this.diagnosticCount = 0;
		this.drawerOpen = false;
		this.diagnosticsOpen = false;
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
		const label = STATUS_LABELS[this.status] || this.status;
		const dark = this.theme === "dark";
		return html`
			<header class="topbar">
				<div class="brand">
					<span class="mark" aria-hidden="true">
						<svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
							<path d="M3.2 11.6 8 3.4l4.8 8.2"></path>
							<path d="M5.4 11.6h5.2"></path>
						</svg>
					</span>
					<span>Lite Harness</span>
					<span class="status" data-state=${this.status} role="status" aria-live="polite">${label}</span>
				</div>
				<div class="actions">
					${this.planHas ? html`
						<button
							class="toolbar-button plan-button"
							type="button"
							title="任务计划"
							@click=${() => this.#openPlan()}
						><span>任务计划</span><span class="count">${this.planDone}/${this.planTotal}</span></button>
					` : null}
					<button
						class="toolbar-button ${this.drawerOpen ? "is-active" : ""}"
						type="button"
						aria-expanded=${this.drawerOpen ? "true" : "false"}
						title="插件中心：启停、实例与设置（Esc 关闭）"
						@click=${() => this.#toggle("la-toggle-plugins")}
					>${ICONS.plugins}<span>插件</span><span class="count">${this.pluginCount}</span></button>
					<button
						class="toolbar-button diagnostics ${this.diagnosticCount > 0 ? "has-items" : ""} ${this.diagnosticsOpen ? "is-active" : ""}"
						type="button"
						?disabled=${this.diagnosticCount === 0}
						aria-expanded=${this.diagnosticsOpen ? "true" : "false"}
						title=${this.diagnosticCount === 0 ? "诊断：暂无诊断信息" : `诊断：${this.diagnosticCount} 条诊断信息（Esc 关闭）`}
						@click=${() => this.#toggle("la-toggle-diagnostics")}
					>${ICONS.diagnostics}<span>诊断</span><span class="count">${this.diagnosticCount}</span></button>
					<button
						class="toolbar-button theme-button"
						type="button"
						title=${dark ? "切换到浅色模式" : "切换到深色模式"}
						aria-label=${dark ? "切换到浅色模式" : "切换到深色模式"}
						@click=${() => this.#toggle("la-toggle-theme")}
					>${dark ? ICONS.light : ICONS.dark}</button>
				</div>
			</header>
		`;
	}
}

customElements.define("la-topbar", LaTopbar);
