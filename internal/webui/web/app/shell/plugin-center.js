import { LitElement, css, html } from "/platform/ui/lit.js";
import { buildRelationshipGraphModel } from "./plugin-graph.js";
import "./plugin-detail.js";

const EDGE_LABELS = Object.freeze({ mount: "装载", depends: "硬依赖" });

export class LaPluginCenter extends LitElement {
	static properties = {
		store: { attribute: false },
		open: { type: Boolean },
		onStart: { attribute: false },
		onStop: { attribute: false },
		onRescan: { attribute: false },
	};

	static styles = css`
		dialog {
			width: min(1120px, 94vw);
			height: min(780px, 90vh);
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
			background: var(--la-sidebar);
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
		.action-status[hidden] { display: none; }
		.action-status.error {
			color: var(--la-danger);
		}
		.action-status.success {
			color: var(--la-success);
		}
		.body {
			display: grid;
			grid-template-columns: minmax(0, 1.35fr) minmax(340px, 0.95fr);
			gap: 16px;
			padding: 4px 16px 16px;
			height: calc(100% - 84px);
			min-height: 0;
		}
		.graph-pane {
			display: flex;
			flex-direction: column;
			gap: 10px;
			min-height: 0;
		}
		.graph-toolbar {
			display: flex;
			flex-wrap: wrap;
			align-items: center;
			justify-content: space-between;
			gap: 8px;
			font-size: 11px;
			color: var(--la-muted);
		}
		.legend {
			display: flex;
			flex-wrap: wrap;
			gap: 12px;
		}
		.legend span {
			display: inline-flex;
			align-items: center;
			gap: 5px;
		}
		.dot {
			display: inline-block;
			width: 8px;
			height: 8px;
			border-radius: 50%;
			border: 1.5px solid var(--la-border-strong);
			background: var(--la-panel);
		}
		.dot.active {
			border-color: var(--la-success);
			background: var(--la-success);
		}
		.dot.inactive {
			border-color: var(--la-border-strong);
		}
		.dot.failed {
			border-color: var(--la-danger);
			background: var(--la-danger);
		}
		.line {
			display: inline-block;
			width: 18px;
			border-top: 1.4px solid var(--la-border-strong);
		}
		.line.dashed {
			border-top-style: dashed;
		}
		la-plugin-graph {
			flex: 1;
			min-height: 0;
		}
		details {
			font-size: 12px;
			color: var(--la-muted);
		}
		details summary {
			cursor: pointer;
			user-select: none;
		}
		details ul {
			margin: 6px 0 0;
			padding-left: 18px;
			max-height: 120px;
			overflow: auto;
		}
		.detail-pane {
			min-height: 0;
			overflow: auto;
			border-left: 1px solid var(--la-border);
			padding: 2px 4px 2px 16px;
		}
	`;

	constructor() {
		super();
		this.store = null;
		this.open = false;
		this.onStart = null;
		this.onStop = null;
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
		this.store?.setSelectedPlugin(name);
	}

	#rescan() {
		this.onRescan?.();
	}

	render() {
		const store = this.store;
		const plugins = store?.plugins || [];
		const model = buildRelationshipGraphModel(plugins, true);
		const status = store?.actionStatus || { message: "", kind: "info" };
		const edgeOrder = { mount: 0, depends: 1 };
		const edges = [...model.edges].sort((a, b) =>
			(edgeOrder[a.type] - edgeOrder[b.type]) || `${a.from}:${a.to}`.localeCompare(`${b.from}:${b.to}`));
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
				<div class="body">
					<section class="graph-pane" aria-label="插件依赖图">
						<div class="graph-toolbar">
							<div class="legend" aria-label="关系图例">
								<span><i class="dot active"></i>运行中</span>
								<span><i class="dot inactive"></i>未激活</span>
								<span><i class="dot failed"></i>失败或缺失</span>
								<span><i class="line"></i>硬依赖</span>
								<span><i class="line dashed"></i>装载</span>
							</div>
							<span>点击节点查看详情，点击空白清除选择。</span>
						</div>
						<la-plugin-graph
							.plugins=${plugins}
							.selectedId=${store?.selectedPlugin || ""}
							@la-select-plugin=${(event) => this.#selectPlugin(event.detail?.name || "")}
						></la-plugin-graph>
						<details>
							<summary>关系列表 <span>${edges.length}</span></summary>
							<ul>
								${edges.length === 0
									? html`<li class="muted">暂无关系</li>`
									: edges.map((edge) => html`<li>${edge.from} —${EDGE_LABELS[edge.type] || edge.type}→ ${edge.to}</li>`)}
							</ul>
						</details>
					</section>
					<aside class="detail-pane" aria-label="插件详情">
						<la-plugin-detail
							.store=${store}
							.model=${model}
							.selectedId=${store?.selectedPlugin || ""}
							.onStart=${this.onStart}
							.onStop=${this.onStop}
							@la-select-plugin=${(event) => this.#selectPlugin(event.detail?.name || "")}
							@la-select-instance=${(event) => store?.setSelectedInstance(event.detail?.plugin, event.detail?.instanceId)}
						></la-plugin-detail>
					</aside>
				</div>
			</dialog>
		`;
	}
}

customElements.define("la-plugin-center", LaPluginCenter);
