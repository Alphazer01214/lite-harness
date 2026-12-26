import { t } from "../i18n/index.js";
import { watchPreferences } from "../preferences.js";
import { LitElement, css, html, repeat } from "/platform/ui/lit.js";

export class LaDiagnostics extends LitElement {
	static properties = {
		items: { attribute: false },
		open: { type: Boolean },
	};

	static styles = css`
		:host {
			position: fixed;
			top: 54px;
			right: 12px;
			z-index: 30;
			width: min(420px, calc(100vw - 24px));
			max-height: calc(100vh - 80px);
			display: block;
		}
		:host([hidden]) {
			display: none;
		}
		.panel {
			border: 1px solid var(--la-border);
			border-radius: 14px;
			background: var(--la-panel);
			box-shadow: var(--la-shadow);
			display: flex;
			flex-direction: column;
			max-height: inherit;
			overflow: hidden;
		}
		.header {
			display: flex;
			align-items: center;
			justify-content: space-between;
			padding: 10px 12px;
			border-bottom: 1px solid var(--la-border);
			background: var(--la-sidebar);
		}
		.header strong { font-size: 13px; }
		.header span {
			font-size: 11px;
			color: var(--la-muted);
			margin-right: 4px;
		}
		.close {
			border: none;
			background: transparent;
			color: var(--la-muted);
			font-size: 17px;
			cursor: pointer;
			line-height: 1;
			border-radius: 6px;
			width: 24px;
			height: 24px;
		}
		.close:hover { background: var(--la-hover); color: var(--la-text); }
		ul {
			list-style: none;
			margin: 0;
			padding: 6px;
			overflow: auto;
		}
		li {
			padding: 8px;
			border-bottom: 1px solid var(--la-border);
			font-size: 12px;
		}
		li:last-child {
			border-bottom: none;
		}
		li strong {
			display: block;
			margin-bottom: 2px;
		}
		.location {
			display: block;
			color: var(--la-muted);
			margin-bottom: 4px;
			word-break: break-all;
			font-size: 11px;
		}
		code {
			display: inline-block;
			margin-bottom: 4px;
			padding: 1px 6px;
			border-radius: 6px;
			background: var(--warning-surface);
			font-family: var(--la-mono);
			font-size: 11px;
			color: var(--la-warning);
		}
		p {
			margin: 4px 0 0;
			color: var(--la-text);
			word-break: break-word;
			line-height: 1.55;
		}
		.empty {
			color: var(--la-muted);
		}
	`;

	constructor() {
		super();
		watchPreferences(this);
		this.items = [];
		this.open = false;
	}

	render() {
		return html`
			<div class="panel" role="region" aria-label=${t("diagnostics")}>
				<div class="header">
					<strong>${t("diagnostics")}</strong>
					<div>
						<span>${t("nonModal")}</span>
						<button class="close" type="button" aria-label=${t("closeDiagnostics")} @click=${() => this.dispatchEvent(new CustomEvent("la-close-diagnostics", { bubbles: true, composed: true }))}>×</button>
					</div>
				</div>
				<ul>
					${this.items.length === 0
						? html`<li class="empty">${t("noDiagnostics")}</li>`
						: repeat(this.items, (item) => `${item.plugin ?? ""}\u0000${item.path ?? ""}\u0000${item.code ?? ""}`, (item) => html`
							<li>
								<strong>${item.plugin || "Host"}</strong>
								<span class="location">${item.path || item.code}</span>
								<code>${item.code}</code>
								<p>${item.count > 1 ? `${item.message} (${item.count})` : item.message}</p>
							</li>
						`)}
				</ul>
			</div>
		`;
	}
}

customElements.define("la-diagnostics", LaDiagnostics);
