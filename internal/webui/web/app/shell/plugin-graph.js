import { LitElement, css, html, svg } from "/platform/ui/lit.js";

export const STATE_LABELS = Object.freeze({
	inactive: "未激活",
	loading: "加载中",
	active: "运行中",
	stopping: "停止中",
	failed: "失败",
	missing: "缺失",
});

const NODE_WIDTH = 180;
const NODE_HEIGHT = 76;
const NODE_GAP_X = 44;
const ROW_GAP = 64;
const MARGIN_X = 40;
const MARGIN_Y = 36;

function displayState(plugin) {
	if (!plugin || plugin.missing) return "missing";
	return plugin.state || "inactive";
}

export function buildRelationshipGraphModel(plugins, includeHost) {
	const items = Array.isArray(plugins) ? plugins : [];
	const names = [...new Set(items.map((plugin) => plugin?.name).filter(Boolean))];
	const byName = new Map(items.filter((plugin) => plugin?.name).map((plugin) => [plugin.name, plugin]));
	for (const plugin of items) {
		for (const dependency of plugin?.depends_on || []) {
			if (dependency && !names.includes(dependency)) names.push(dependency);
		}
	}
	names.sort();

	const depths = new Map();
	const visiting = new Set();
	const depthOf = (name) => {
		if (depths.has(name)) return depths.get(name);
		if (visiting.has(name)) return 0;
		visiting.add(name);
		const dependencies = byName.get(name)?.depends_on || [];
		const depth = dependencies.length === 0
			? 0
			: 1 + Math.max(...dependencies.map((dependency) => depthOf(dependency)));
		visiting.delete(name);
		depths.set(name, depth);
		return depth;
	};
	for (const name of names) depthOf(name);

	const groups = new Map();
	for (const name of names) {
		const depth = depths.get(name) || 0;
		if (!groups.has(depth)) groups.set(depth, []);
		groups.get(depth).push(name);
	}

	const dependencyEdges = [];
	const usedBy = new Map(names.map((name) => [name, []]));
	for (const plugin of items) {
		for (const dependency of plugin?.depends_on || []) {
			if (!plugin?.name || !dependency) continue;
			dependencyEdges.push({ from: plugin.name, to: dependency, type: "depends" });
			if (usedBy.has(dependency)) usedBy.get(dependency).push(plugin.name);
		}
	}

	const depthsInOrder = [...new Set(names.map((name) => depths.get(name) || 0))].sort((a, b) => a - b);
	const baseRow = includeHost ? 1 : 0;
	const rowOf = new Map(depthsInOrder.map((depth, index) => [depth, baseRow + index]));
	const rowCount = baseRow + depthsInOrder.length;
	const maxRowCount = Math.max(1, ...[...groups.values()].map((group) => group.length));
	const width = Math.max(
		NODE_WIDTH + MARGIN_X * 2,
		maxRowCount * NODE_WIDTH + (maxRowCount - 1) * NODE_GAP_X + MARGIN_X * 2,
	);
	const height = MARGIN_Y * 2 + rowCount * NODE_HEIGHT + Math.max(0, rowCount - 1) * ROW_GAP;
	const rowPitch = NODE_HEIGHT + ROW_GAP;
	const rowCenter = (rowIndex) => MARGIN_Y + NODE_HEIGHT / 2 + rowIndex * rowPitch;

	const nodes = [];
	for (const depth of depthsInOrder) {
		const group = groups.get(depth) || [];
		const count = group.length;
		const rowWidth = count * NODE_WIDTH + Math.max(0, count - 1) * NODE_GAP_X;
		const startX = (width - rowWidth) / 2 + NODE_WIDTH / 2;
		const y = rowCenter(rowOf.get(depth));
		group.forEach((name, index) => {
			const plugin = byName.get(name);
			nodes.push({
				id: name,
				kind: "plugin",
				state: displayState(plugin),
				depth,
				x: startX + index * (NODE_WIDTH + NODE_GAP_X),
				y,
				missing: !plugin || plugin.missing === true,
				provides: [...(plugin?.provides || [])],
				dependsOn: [...(plugin?.depends_on || [])],
				usedBy: [...(usedBy.get(name) || [])].sort(),
				mounts: [...(plugin?.mounts || [])],
			});
		});
	}

	const edges = [];
	if (includeHost) {
		nodes.unshift({
			id: "Host",
			kind: "host",
			state: "active",
			depth: -1,
			x: width / 2,
			y: rowCenter(0),
			missing: false,
			provides: [],
			dependsOn: [],
			usedBy: [],
			mounts: [],
		});
		for (const plugin of items) {
			if (!plugin?.name || plugin.missing) continue;
			edges.push({ from: "Host", to: plugin.name, type: "mount" });
		}
	}
	edges.push(...dependencyEdges);

	return { nodes, edges, width, height };
}

function edgeGeometry(edge, from, to) {
	const halfWidth = NODE_WIDTH / 2;
	const halfHeight = NODE_HEIGHT / 2;
	if (edge.type === "mount") {
		const startX = from.x;
		const startY = from.y + halfHeight;
		const endX = to.x;
		const endY = to.y - halfHeight;
		const bendY = (startY + endY) / 2;
		return {
			path: `M ${startX} ${startY} C ${startX} ${bendY}, ${endX} ${bendY}, ${endX} ${endY}`,
			labelX: (startX + endX) / 2,
			labelY: bendY,
		};
	}
	const startX = from.x;
	const startY = from.y - halfHeight;
	const endX = to.x;
	const endY = to.y + halfHeight;
	const bendY = (startY + endY) / 2;
	return {
		path: `M ${startX} ${startY} C ${startX} ${bendY}, ${endX} ${bendY}, ${endX} ${endY}`,
		labelX: (startX + endX) / 2,
		labelY: bendY,
	};
}

function nodeDescription(node) {
	if (node.kind === "host") return "Host 平台内核";
	const state = node.missing ? "缺失" : (STATE_LABELS[node.state] || node.state);
	const capabilities = node.provides.length > 0 ? node.provides.join("、") : "无 Capability";
	return `${node.id}，${state}，Capability ${capabilities}`;
}

export class LaPluginGraph extends LitElement {
	static properties = {
		plugins: { attribute: false },
		selectedId: { attribute: false },
	};

	static styles = css`
		:host {
			display: block;
			overflow: auto;
			border: 1px solid var(--la-border);
			border-radius: var(--la-radius);
			background: var(--la-sidebar);
		}
		svg {
			display: block;
			min-width: 100%;
		}
		:host([actual-size]) svg { width: var(--graph-width); }
		.graph-node {
			fill: var(--la-panel);
			stroke: var(--la-border);
			stroke-width: 1;
		}
		.graph-node.graph-active {
			stroke: var(--la-success);
		}
		.graph-node.graph-loading,
		.graph-node.graph-stopping {
			stroke: var(--la-warning);
		}
		.graph-node.graph-failed,
		.graph-node.graph-missing {
			stroke: var(--la-danger);
		}
		.graph-node.graph-host {
			stroke: var(--la-accent);
		}
		.graph-node-group {
			cursor: pointer;
		}
		.graph-node-group:focus-visible {
			outline: none;
		}
		.graph-node-group:focus-visible .graph-node {
			stroke: var(--la-accent);
			stroke-width: 2;
		}
		.graph-node-group.is-selected .graph-node {
			stroke: var(--la-accent);
			stroke-width: 2;
		}
		.graph-node-group.is-muted {
			opacity: 0.45;
		}
		.graph-title {
			fill: var(--la-text);
			font-size: 13px;
			font-weight: 600;
		}
		.graph-state {
			fill: var(--la-muted);
			font-size: 11px;
		}
		.graph-detail {
			fill: var(--la-muted);
			font-size: 10px;
		}
		.graph-edge {
			stroke: var(--la-border-strong);
			stroke-width: 1.4;
		}
		.graph-edge-depends {
			stroke-dasharray: none;
		}
		.graph-edge-mount {
			stroke-dasharray: 5 4;
		}
		.graph-edge.is-active {
			stroke: var(--la-accent);
		}
		.graph-edge.is-muted {
			opacity: 0.3;
		}
		.graph-edge-label {
			fill: var(--la-muted);
			font-size: 10px;
		}
		.graph-edge-label.is-active {
			fill: var(--la-accent);
		}
		.graph-arrow {
			fill: var(--la-border-strong);
		}
		.empty {
			margin: 0;
			padding: 24px;
			color: var(--la-muted);
			text-align: center;
		}
	`;

	constructor() {
		super();
		this.plugins = [];
		this.selectedId = "";
	}

	centerView() {
		const node = this.renderRoot.querySelector(".is-selected") || this.renderRoot.querySelector('[data-plugin="Host"]');
		if (node) node.scrollIntoView({ block: "nearest", inline: "center" });
	}

	#select(name) {
		this.dispatchEvent(new CustomEvent("la-select-plugin", {
			bubbles: true,
			composed: true,
			detail: { name },
		}));
	}

	#onNodeKey(event, name) {
		if (event.key !== "Enter" && event.key !== " ") return;
		event.preventDefault();
		this.#select(name);
	}

	render() {
		const model = buildRelationshipGraphModel(this.plugins, true);
		if (model.nodes.length === 0) {
			return html`<p class="empty">暂无可视化的插件依赖</p>`;
		}
		const selectedId = this.selectedId || "";
		const nodeIndex = new Map(model.nodes.map((node) => [node.id, node]));
		const related = new Set();
		if (selectedId) {
			related.add(selectedId);
			for (const edge of model.edges) {
				if (edge.from === selectedId) related.add(edge.to);
				if (edge.to === selectedId) related.add(edge.from);
			}
		}
		// SVG 子片段必须用 svg 模板渲染：嵌套在 html 模板里会被解析成
		// HTML 命名空间元素，节点和文字都不会显示。
		return html`
			<svg
				style=${`--graph-width:${model.width}px`}
				viewBox="0 0 ${model.width} ${model.height}"
				role="group"
				aria-label="Host 与插件关系图"
				@click=${(event) => {
					if (event.target === event.currentTarget) this.#select("");
				}}
			>
				<title>Host 与插件关系图</title>
				<desc>实线箭头表示硬依赖，虚线箭头表示 Host 装载。点击插件查看详情，点击空白清除选择。</desc>
				<defs>
					${["depends", "mount"].map((type) => svg`
						<marker
							id="plugin-arrow-${type}"
							viewBox="0 0 10 10"
							refX="9"
							refY="5"
							markerWidth="7"
							markerHeight="7"
							orient="auto-start-reverse"
						>
							<path d="M 0 0 L 10 5 L 0 10 z" class="graph-arrow"></path>
						</marker>
					`)}
				</defs>
				${model.edges.map((edge) => {
					const from = nodeIndex.get(edge.from);
					const to = nodeIndex.get(edge.to);
					if (!from || !to) return null;
					const geometry = edgeGeometry(edge, from, to);
					const active = selectedId && (edge.from === selectedId || edge.to === selectedId);
					const className = `graph-edge graph-edge-${edge.type}${active ? " is-active" : ""}${selectedId && !active ? " is-muted" : ""}`;
					return svg`
						<path
							d=${geometry.path}
							fill="none"
							class=${className}
							marker-end=${`url(#plugin-arrow-${edge.type})`}
						></path>
						${edge.type === "depends" && active ? svg`
							<text
								x=${geometry.labelX}
								y=${geometry.labelY}
								text-anchor="middle"
								class="graph-edge-label is-active"
							>硬依赖</text>
						` : null}
					`;
				})}
				${model.nodes.map((node) => {
					const isSelected = node.id === selectedId;
					const isRelated = related.has(node.id);
					const className = `graph-node-group${isSelected ? " is-selected" : ""}${selectedId && !isRelated ? " is-muted" : ""}`;
					return svg`
						<g
							transform=${`translate(${node.x} ${node.y})`}
							data-plugin=${node.id}
							class=${className}
							role=${node.kind === "plugin" ? "button" : "img"}
							tabindex=${node.kind === "plugin" ? "0" : "-1"}
							aria-label=${nodeDescription(node)}
							aria-current=${isSelected ? "true" : "false"}
							@click=${(event) => {
								if (node.kind !== "plugin") return;
								event.stopPropagation();
								this.#select(node.id);
							}}
							@keydown=${(event) => {
								if (node.kind === "plugin") this.#onNodeKey(event, node.id);
							}}
						>
							<rect
								x=${-NODE_WIDTH / 2}
								y=${-NODE_HEIGHT / 2}
								width=${NODE_WIDTH}
								height=${NODE_HEIGHT}
								rx="10"
								class=${`graph-node graph-${node.kind === "host" ? "host" : node.state}`}
							></rect>
							<text x="0" y="-16" text-anchor="middle" class="graph-title">${node.id}</text>
							<text x="0" y="4" text-anchor="middle" class="graph-state">
								${node.kind === "host" ? "平台内核" : node.missing ? "缺失" : (STATE_LABELS[node.state] || node.state)}
							</text>
							<text x="0" y="22" text-anchor="middle" class="graph-detail">
								${node.kind === "host"
									? "装载、路由、UI Push"
									: node.provides.length > 0 ? node.provides.join(" · ") : `${node.mounts.length} 个 UI Mount`}
							</text>
						</g>
					`;
				})}
			</svg>
		`;
	}
}

customElements.define("la-plugin-graph", LaPluginGraph);
