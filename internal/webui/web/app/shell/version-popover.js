import { t } from "../i18n/index.js";
import { watchPreferences } from "../preferences.js";
import { LitElement, css, html } from "/platform/ui/lit.js";

export class LaVersionPopover extends LitElement {
	static properties = {
		app: { attribute: false },
	};

	static styles = css`
		:host {
			position: fixed;
			top: 54px;
			left: 12px;
			z-index: 40;
			width: min(336px, calc(100vw - 24px));
			display: block;
			transform-origin: top left;
			animation: pop-in 140ms ease-out;
		}
		:host([hidden]) {
			display: none;
		}
		@keyframes pop-in {
			from { opacity: 0; transform: translateY(-4px) scale(0.98); }
			to { opacity: 1; transform: translateY(0) scale(1); }
		}
		@media (prefers-reduced-motion: reduce) {
			:host { animation: none; }
		}
		.panel {
			border: 1px solid var(--la-border);
			border-radius: 14px;
			background: var(--la-panel);
			box-shadow: var(--la-shadow);
			overflow: hidden;
		}
		.header {
			display: flex;
			align-items: flex-start;
			gap: 12px;
			padding: 16px 16px 14px;
		}
		.icon {
			width: 46px;
			height: 46px;
			border-radius: 12px;
			flex: none;
			display: block;
			box-shadow: 0 0 0 1px var(--la-border);
		}
		.title {
			flex: 1;
			min-width: 0;
			padding-top: 2px;
		}
		.title strong {
			display: block;
			font-size: 14.5px;
			font-weight: 650;
			letter-spacing: -0.01em;
		}
		.title span {
			display: block;
			margin-top: 3px;
			font-size: 11.5px;
			line-height: 1.45;
			color: var(--la-muted);
		}
		.close {
			width: 26px;
			height: 26px;
			margin: -2px -4px 0 0;
			border: none;
			border-radius: 7px;
			background: transparent;
			color: var(--la-muted);
			font-size: 17px;
			line-height: 1;
			cursor: pointer;
			flex: none;
		}
		.close:hover { background: var(--la-hover); color: var(--la-text); }
		.close:focus-visible { outline: 2px solid var(--la-ring); outline-offset: 1px; }
		.body { padding: 0 16px 14px; }
		.version-row {
			display: flex;
			align-items: center;
			justify-content: space-between;
			gap: 12px;
			padding: 10px 12px;
			border: 1px solid var(--la-border);
			border-radius: 10px;
			background: var(--la-layer);
		}
		.version-row .label {
			font-size: 12px;
			color: var(--la-muted);
		}
		.version-row .value {
			display: inline-flex;
			align-items: center;
			gap: 6px;
			padding: 2px 8px;
			border: 1px solid var(--la-border);
			border-radius: 6px;
			background: var(--la-panel);
			color: var(--la-text);
			font-family: var(--la-mono);
			font-size: 12.5px;
			font-weight: 600;
		}
		.version-row .tag {
			font-family: var(--la-font);
			font-size: 10px;
			font-weight: 500;
			color: var(--la-faint);
		}
		.hint {
			margin: 10px 1px 0;
			font-size: 11.5px;
			line-height: 1.6;
			color: var(--la-muted);
		}
		.release-link {
			margin-top: 12px;
			display: flex;
			align-items: center;
			gap: 9px;
			padding: 10px 12px;
			border: 1px solid var(--la-border);
			border-radius: 10px;
			background: var(--la-panel);
			color: var(--la-text);
			text-decoration: none;
			font-size: 12.5px;
			font-weight: 500;
			transition: background 120ms ease, border-color 120ms ease;
		}
		.release-link:hover {
			background: var(--la-accent-soft);
			border-color: color-mix(in srgb, var(--la-accent) 35%, transparent);
		}
		.release-link:focus-visible { outline: 2px solid var(--la-ring); outline-offset: 1px; }
		.gh { width: 16px; height: 16px; flex: none; color: var(--la-text); }
		.text { flex: 1; min-width: 0; }
		.text small {
			display: block;
			margin-top: 1px;
			font-size: 10.5px;
			font-weight: 400;
			color: var(--la-faint);
			overflow: hidden;
			text-overflow: ellipsis;
			white-space: nowrap;
		}
		.arrow { width: 13px; height: 13px; flex: none; color: var(--la-muted); }
		.footer {
			display: flex;
			align-items: center;
			gap: 6px;
			padding: 9px 16px 11px;
			border-top: 1px solid var(--la-border);
			background: var(--la-sidebar);
			color: var(--la-faint);
			font-size: 10.5px;
		}
		.footer svg { width: 12px; height: 12px; flex: none; }
	`;

	constructor() {
		super();
		watchPreferences(this);
		this.app = { version: "", releases_url: "" };
	}

	#close() {
		this.dispatchEvent(new CustomEvent("la-close-version", { bubbles: true, composed: true }));
	}

	render() {
		const version = String(this.app?.version || "dev");
		const releasesURL = String(this.app?.releases_url || "");
		const displayURL = releasesURL.replace(/^https?:\/\//, "").replace(/\/$/, "");
		return html`
			<div class="panel" role="dialog" aria-label=${t("versionInfo")}>
				<div class="header">
					<img class="icon" src="/app/logo-l-core-tile.svg" alt="">
					<div class="title">
						<strong>Lite Harness</strong>
						<span>${t("tagline")}</span>
					</div>
					<button class="close" type="button" aria-label=${t("versionClose")} @click=${() => this.#close()}>×</button>
				</div>
				<div class="body">
					<div class="version-row">
						<span class="label">${t("version")}</span>
						<span class="value">${version} <span class="tag">host</span></span>
					</div>
					${releasesURL ? html`
						<a
							class="release-link"
							href=${releasesURL}
							target="_blank"
							rel="noopener noreferrer"
						>
							<svg class="gh" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
								<path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82a7.42 7.42 0 0 1 2-.27c.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8Z"/>
							</svg>
							<span class="text">
								${t("releases")}
								<small>${displayURL}</small>
							</span>
							<svg class="arrow" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
								<path d="M5 11 11 5M6.2 5H11v4.8"/>
							</svg>
						</a>
					` : null}
				</div>
				<div class="footer">
					<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
						<rect x="3.2" y="7" width="9.6" height="6.2" rx="1.6"></rect>
						<path d="M5.4 7V5.2a2.6 2.6 0 0 1 5.2 0V7"></path>
					</svg>
				</div>
			</div>
		`;
	}
}

customElements.define("la-version-popover", LaVersionPopover);
