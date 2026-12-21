import { LitElement, css, html } from "/platform/ui/lit.js";
import { STATE_LABELS } from "./plugin-detail.js";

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
		dialog[open] { display: flex; flex-direction: column; }
		dialog {
			width: min(1020px, 94vw);
			height: min(752px, 90vh);
			padding: 0;
			border: 1px solid var(--la-border);
			border-radius: 18px;
			background: var(--la-panel);
			color: var(--la-text);
			box-shadow: var(--la-shadow);
			overflow: hidden;
		}
		dialog::backdrop {
			background: rgba(15, 17, 21, 0.42);
			backdrop-filter: blur(3px);
		}
		.header {
			display: flex;
			align-items: center;
			justify-content: space-between;
			gap: 12px;
			height: 56px;
			padding: 0 16px;
			border-bottom: 1px solid var(--la-border);
			background: var(--la-panel);
		}
		.heading {
			display: flex;
			align-items: baseline;
			gap: 10px;
			min-width: 0;
		}
		.heading strong {
			font-size: 15px;
			letter-spacing: -0.01em;
		}
		.summary {
			color: var(--la-muted);
			font-size: 12px;
		}
		.header-actions {
			display: flex;
			align-items: center;
			gap: 6px;
		}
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
		.icon-button {
			width: 30px;
			padding: 0;
			font-size: 17px;
			line-height: 1;
			border-color: transparent;
			background: transparent;
			color: var(--la-muted);
		}
		.icon-button:hover {
			background: var(--la-hover);
			color: var(--la-text);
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
			grid-template-columns: 266px minmax(0, 1fr);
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
		.detail-pane { min-width: 0; overflow: auto; padding: 20px 24px; }
		.back { display: none; }
		@media (max-width: 760px) {
			dialog { width: 96vw; height: 94dvh; max-width: 96vw; max-height: 94dvh; }
			.header { padding: 0 12px; }
			.summary { display: none; }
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

	updated(changed) {
		if (!changed.has("open")) return;
		const dialog = this.renderRoot.querySelector("dialog");
		if (!dialog) return;
		if (this.open && !dialog.open) {
			dialog.showModal();
			this.renderRoot.querySelector(".icon-button")?.focus?.({ preventScroll: true });
		} else if (!this.open && dialog.open) {
			dialog.close();
		}
	}

	#close() {
		this.dispatchEvent(new CustomEvent("la-close-plugins", { bubbles: true, composed: true }));
	}

	#selectPlugin(name) {
		if (!name) this.query = "";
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
		const status = store?.actionStatus || { message: "", kind: "info" };
		return html`
			<dialog aria-labelledby="plugin-center-title" @cancel=${(event) => { event.preventDefault(); this.#close(); }} @close=${() => this.#close()}
				@click=${(event) => {
					if (event.target !== event.currentTarget) return;
					const rect = event.currentTarget.getBoundingClientRect();
					const outside = event.clientX < rect.left || event.clientX > rect.right
						|| event.clientY < rect.top || event.clientY > rect.bottom;
					if (outside) this.#close();
				}}
			>
				<header class="header">
					<div class="heading">
						<strong id="plugin-center-title">插件中心</strong>
						<span class="summary">${store?.summary?.() || "0 个插件"}</span>
					</div>
					<div class="header-actions">
						<button type="button" @click=${() => this.#rescan()}>重新扫描</button>
						<button class="icon-button" type="button" aria-label="关闭插件中心" title="关闭插件中心" @click=${() => this.#close()}>×</button>
					</div>
				</header>
				<div class=${`action-status ${status.kind || "info"}`} aria-live="polite">${status.message || ""}</div>
				<div class="body" ?data-detail=${!!selected}>
					<section class="plugin-list" aria-label="插件列表">
						<input type="search" aria-label="搜索插件或能力" placeholder="搜索插件或能力"
							.value=${this.query} @input=${event => { this.query = event.target.value; }}
							@keydown=${event => { if (event.key === "Enter" && !event.isComposing && plugins.length) this.#selectPlugin(plugins[0].name); }}>
						<div class="rows">
							${plugins.map(p => html`
								<button type="button" aria-current=${String(p.name === current)} @click=${() => this.#selectPlugin(p.name)}>
									<i class=${`dot ${p.state}`}></i>
									<span class="label">${p.name}</span>
									<span class="state">${STATE_LABELS[p.state] || p.state}</span>
								</button>
							`)}
							${plugins.length ? null : html`<div class="empty">没有匹配的插件</div>`}
						</div>
					</section>
					<aside class="detail-pane" aria-label="插件详情">
						<button class="back" @click=${() => this.#selectPlugin("")}>‹ 返回列表</button>
						<la-plugin-detail
							.store=${store}
							.selectedId=${this.open ? current : ""}
							.onStart=${this.onStart}
							.onStop=${this.onStop}
							.onAutostart=${this.onAutostart}
							@la-select-instance=${(event) => store?.setSelectedInstance(event.detail?.plugin, event.detail?.instanceId)}
						></la-plugin-detail>
					</aside>
				</div>
			</dialog>
		`;
	}
}

customElements.define("la-plugin-center", LaPluginCenter);
