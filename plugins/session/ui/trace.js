import { tr, useLocale } from "./i18n.js";
// Facts 面板（Lit 重写）：按会话窗口渲染 facts，列表用 keyed repeat；
// store 的 state 事件只在 facts 版本 / 筛选 / 加载状态变化时才触发渲染。
import { PluginElement } from "/platform/ui/base.js";
import { html, nothing, repeat } from "/platform/ui/lit.js";
import { timeOfDay } from "./dom.js";
import { icon } from "./icons.js";
import { TRACE_STYLES } from "./styles.js";
import { state, on, init, resync as storeResync, refreshCurrent, setFactsFilter, notify, reportError, loadEarlierFacts } from "./store.js";
import { factsExportFilename, serializeFactsExport } from "./facts-export.js";

function matchesFilter(fact, filter) {
	const isMessage = fact?.type === "message";
	if (filter === "message") return isMessage;
	if (filter === "other") return !isMessage;
	return true;
}

async function writeClipboard(text) {
	if (navigator.clipboard?.writeText) {
		try {
			await navigator.clipboard.writeText(text);
			return;
		} catch {
			// Safari may reject clipboard access outside a direct user gesture.
		}
	}
	const textarea = document.createElement("textarea");
	textarea.value = text;
	textarea.setAttribute("readonly", "");
	textarea.style.position = "fixed";
	textarea.style.opacity = "0";
	document.body.append(textarea);
	textarea.select();
	const copied = document.execCommand("copy");
	textarea.remove();
	if (!copied) throw new Error(tr("浏览器不支持复制", "Clipboard unavailable in this browser"));
}

const FACT_WINDOW = 200;
const FACT_PREVIEW_LIMIT = 4096;

function previewText(value) {
	const text = String(value ?? "");
	if (text.length <= FACT_PREVIEW_LIMIT) return text;
	return `${tr("已截断：显示前 ", "Truncated: showing the first ")}${FACT_PREVIEW_LIMIT.toLocaleString()}${tr(" 字符，共 ", " characters · Total: ")}${text.length.toLocaleString()}${tr(" 字符\n", " characters\n")}${text.slice(0, FACT_PREVIEW_LIMIT)}`;
}

function factPreview(fact) {
	if (fact?.type === "message") return previewText(fact.text_content || tr("(空)", "(empty)"));
	if (fact?.text_content) return previewText(fact.text_content);
	if (fact?.meta) {
		try {
			return previewText(JSON.stringify(fact.meta));
		} catch {
			return previewText(fact.meta);
		}
	}
	if (fact?.tool_calls?.length) return `${fact.tool_calls.length}${tr(" 个工具调用", " tool calls")}`;
	return "";
}

export class SessionTrace extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		this.requestUpdate();
	}

	static tabTitle = "记录";
	static tabOrder = 10;
	static styles = TRACE_STYLES;

	#dirty = false;
	#observer = null;
	#ui = null;
	// 上一次渲染读取到的 facts 版本，用来过滤无关的 state 事件。
	#seen = { facts: null, filter: "", sessionId: null, total: -1, loading: null };

	constructor() {
		super();
		this.off = [];
		this.expanded = new Set();
		this.selected = new Set();
		this.selectionSessionId = "";
		this.factWindow = FACT_WINDOW;
		this.factWindowSession = "";
		this.factWindowFilter = "";
		this.#ui = { refresh: icon("refresh", 15) };
	}

	connectedCallback() {
		super.connectedCallback();
		this.off.push(on("state", () => this.#onState()));
		this.off.push(on("progress", () => this.renderLiveCount()));
		this.#observer = new MutationObserver(() => this.#onVisibility());
		this.#observer.observe(this, { attributes: true, attributeFilter: ["hidden"] });
		this.addEventListener("liteharness:tab-show", this.#onVisibility);
		this.#remember();
		init();
	}

	disconnectedCallback() {
		this.removeEventListener("liteharness:tab-show", this.#onVisibility);
		this.#observer?.disconnect();
		this.#observer = null;
		for (const off of this.off) off();
		this.off = [];
		super.disconnectedCallback();
	}

	resync() {
		return storeResync();
	}

	#onVisibility = () => {
		if (this.hidden || !this.isConnected) return;
		if (this.#dirty) {
			this.#dirty = false;
			this.requestUpdate();
		}
	};

	#schedule() {
		if (!this.isConnected) return;
		if (this.hidden) {
			this.#dirty = true;
			return;
		}
		this.requestUpdate();
	}

	#remember() {
		this.#seen = {
			facts: state.facts,
			filter: state.factsFilter,
			sessionId: state.sessionId,
			total: state.factsTotal,
			loading: state.loading.facts,
		};
	}

	#onState() {
		const seen = this.#seen;
		if (seen.facts === state.facts
			&& seen.filter === state.factsFilter
			&& seen.sessionId === state.sessionId
			&& seen.total === state.factsTotal
			&& seen.loading === state.loading.facts) {
			return;
		}
		this.#remember();
		this.#schedule();
	}

	// 轮询只改总数徽标，不动 facts 列表。
	renderLiveCount() {
		if (this.hidden) return;
		const badge = this.renderRoot.querySelector(".count");
		if (!badge) return;
		const loaded = state.facts.length;
		const total = Number(state.factsTotal) || loaded;
		const value = loaded === total ? String(total) : `${loaded}/${total}`;
		if (badge.textContent !== value) badge.textContent = value;
	}

	// ---- 渲染 ---------------------------------------------------------------

	render() {
		if (this.selectionSessionId !== state.sessionId) {
			this.selectionSessionId = state.sessionId;
			this.selected.clear();
			this.expanded.clear();
		}
		const facts = state.facts;
		const messages = facts.filter((fact) => fact?.type === "message").length;
		const others = facts.length - messages;
		const visible = facts.filter((fact) => matchesFilter(fact, state.factsFilter));
		if (this.factWindowSession !== state.sessionId || this.factWindowFilter !== state.factsFilter) {
			this.factWindowSession = state.sessionId;
			this.factWindowFilter = state.factsFilter;
			this.factWindow = FACT_WINDOW;
		}
		const shown = visible.slice(Math.max(0, visible.length - this.factWindow));
		const hiddenCount = visible.length - shown.length;
		const selectedCount = facts.filter((fact) => this.selected.has(Number(fact?.seq))).length;
		const selectedVisible = visible.filter((fact) => this.selected.has(Number(fact?.seq))).length;
		const ready = Boolean(state.sessionId);
		const loading = state.loading.facts;
		const allChecked = visible.length > 0 && selectedVisible === visible.length;
		const indeterminate = selectedVisible > 0 && selectedVisible < visible.length;
		const counts = { all: facts.length, message: messages, other: others };
		const labels = { all: tr("全部", "All"), message: tr("消息", "Messages"), other: tr("非消息", "Other") };
		return html`
			<div class="trace">
				<div class="head">
					<span class="head-title">${tr("记录", "Events")}</span>
					<span class="count">${facts.length === (Number(state.factsTotal) || facts.length) ? facts.length : `${facts.length}/${state.factsTotal}`}</span>
					<button class="icon-button" type="button" title=${tr("刷新记录", "Refresh events")} ?disabled=${!ready || loading} @click=${this.#onRefresh}>${this.#ui.refresh}</button>
				</div>
				<div class="filters">
					${["all", "message", "other"].map((value) => html`
						<button
							class="filter${state.factsFilter === value ? " active" : ""}"
							type="button"
							data-filter=${value}
							@click=${this.#onFilter}
						>${`${labels[value]} ${counts[value]}`}</button>
					`)}
				</div>
				<div class="selection-bar">
					<label class="select-all">
						<input
							class="select-all-box"
							type="checkbox"
							aria-label=${tr("全选当前筛选结果", "Select all filtered events")}
							.checked=${allChecked}
							.indeterminate=${indeterminate}
							?disabled=${!ready || loading || visible.length === 0}
							@change=${this.#onSelectAll}
						/>
						<span>${tr("全选", "Select all")}</span>
					</label>
					<span class="selection-count">${selectedCount > 0 ? `${tr("已选 ", "")}${selectedCount} / ${facts.length}` : tr("未选择", "None")}</span>
					<div class="selection-actions">
						<button class="text-button" type="button" ?disabled=${selectedCount === 0} @click=${this.#clearSelection}>${tr("清空", "Clear")}</button>
						<button class="text-button" type="button" title=${tr("复制已选 facts JSON", "Copy selected facts as JSON")} ?disabled=${selectedCount === 0 || loading} @click=${this.#copySelected}>${tr("复制", "Copy")}</button>
						<button class="export-button" type="button" title=${tr("导出已选 facts", "Export selected facts")} ?disabled=${selectedCount === 0 || loading} @click=${this.#exportSelected}>${tr("导出", "Export")}</button>
					</div>
				</div>
				<div class="list" @click=${this.#onListClick} @keydown=${this.#onListKey}>
					${this.#listBody(ready, facts, visible, shown, hiddenCount, loading, state.factsHasMore)}
				</div>
			</div>
		`;
	}

	#listBody(ready, facts, visible, shown, hiddenCount, loading, serverMore = false) {
		if (!ready) {
			return html`<div class="empty">${tr("选择或新建一个会话后，这里会显示它的全部 facts。", "Select or start a session to see its events here.")}</div>`;
		}
		if (facts.length === 0) {
			return html`<div class="empty${loading ? " loading" : ""}">${loading ? tr("加载中…", "Loading…") : tr("当前会话还没有 facts。", "No events in this session yet.")}</div>`;
		}
		if (visible.length === 0) {
			return html`<div class="empty">${tr("这个分类下没有 facts。", "No events in this category.")}</div>`;
		}
		const earlier = hiddenCount > 0 || serverMore;
		return html`
			${earlier ? html`
				<button class="load-earlier" type="button" @click=${this.#onLoadEarlier}>${hiddenCount > 0 ? tr(`加载更早的 ${hiddenCount} 条`, `Load earlier events (${hiddenCount})`) : tr("加载更早的记录", "Load earlier events")}</button>
			` : nothing}
			${repeat(shown, (fact) => `f:${fact.seq}`, (fact) => this.#factTpl(fact))}
		`;
	}

	#factTpl(fact) {
		const seq = Number(fact?.seq) || 0;
		const open = this.expanded.has(seq);
		const selected = this.selected.has(seq);
		return html`
			<div class="fact${fact?.type === "message" ? " message" : ""}${open ? " open" : ""}${selected ? " selected" : ""}" data-seq=${seq}>
				<div class="fact-main">
					<input
						class="select-box"
						type="checkbox"
						aria-label=${`${tr("选择 fact #", "Select event #")}${seq}`}
						data-select-seq=${seq}
						.checked=${selected}
						@change=${this.#onRowSelect}
					/>
					<div class="fact-head" data-seq=${seq} role="button" tabindex="0" aria-expanded=${String(open)}>
						<span class="seq">#${seq}</span>
						<span class="type${fact?.type === "message" ? " message" : ""}">${String(fact?.type || "unknown")}</span>
						${fact?.role ? html`<span class="role">${String(fact.role)}</span>` : nothing}
						<span class="time">${timeOfDay(fact?.timestamp)}</span>
						<span class="chevron">${icon("chevron", 12)}</span>
					</div>
				</div>
				<div class="preview">${factPreview(fact)}</div>
				${open ? html`<pre class="raw">${JSON.stringify(fact.files?.length ? {
					...fact, files: fact.files.map(({ data, ...file }) => data ? { ...file, omitted: true } : file),
				} : fact, null, 2)}</pre>` : nothing}
			</div>
		`;
	}

	// ---- 交互 ---------------------------------------------------------------

	#onRefresh = () => refreshCurrent();

	#onFilter = (event) => setFactsFilter(event.currentTarget.dataset.filter);

	#onRowSelect = (event) => {
		const seq = Number(event.currentTarget.dataset.selectSeq) || 0;
		this.#setSelected(seq, event.currentTarget.checked);
	};

	#onSelectAll = (event) => this.#toggleVisibleSelection(event.currentTarget.checked);

	#onListClick = (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const head = target.closest(".fact-head[data-seq]");
		if (!head) return;
		this.#toggle(Number(head.dataset.seq));
	};

	#onListKey = (event) => {
		const head = event.target.closest?.(".fact-head[data-seq]");
		if (!head) return;
		if (event.key !== "Enter" && event.key !== " ") return;
		event.preventDefault();
		this.#toggle(Number(head.dataset.seq));
	};

	#toggle(seq) {
		if (!seq) return;
		if (this.expanded.has(seq)) this.expanded.delete(seq);
		else this.expanded.add(seq);
		this.#remember();
		this.requestUpdate();
	}

	#setSelected(seq, selected) {
		if (!seq) return;
		if (selected) this.selected.add(seq);
		else this.selected.delete(seq);
		this.#remember();
		this.requestUpdate();
	}

	#toggleVisibleSelection(select) {
		const visible = state.facts.filter((fact) => matchesFilter(fact, state.factsFilter));
		for (const fact of visible) {
			const seq = Number(fact?.seq);
			if (!seq) continue;
			if (select) this.selected.add(seq);
			else this.selected.delete(seq);
		}
		this.#remember();
		this.requestUpdate();
	}

	#clearSelection = () => {
		this.selected.clear();
		this.#remember();
		this.requestUpdate();
	};

	async #onLoadEarlier() {
		const list = this.renderRoot.querySelector(".list");
		const before = list ? list.scrollHeight : 0;
		const top = list ? list.scrollTop : 0;
		if (state.factsHasMore) await loadEarlierFacts();
		this.factWindow += FACT_WINDOW;
		this.#remember();
		this.requestUpdate();
		await this.updateComplete;
		const after = list ? list.scrollHeight : 0;
		if (list) list.scrollTop = top + Math.max(0, after - before);
	}

	selectedFacts() {
		return state.facts.filter((fact) => this.selected.has(Number(fact?.seq)));
	}

	#copySelected = async () => {
		const facts = this.selectedFacts();
		if (!state.sessionId || facts.length === 0) return;
		try {
			await writeClipboard(serializeFactsExport(state.sessionId, facts));
			notify(`${tr("已复制 ", "Copied ")}${facts.length}${tr(" 条 facts", " facts")}`);
		} catch (error) {
			reportError(tr("复制 Facts", "Copy facts"), error);
		}
	};

	#exportSelected = () => {
		const facts = this.selectedFacts();
		if (!state.sessionId || facts.length === 0) return;
		try {
			const exportedAt = new Date();
			const blob = new Blob([serializeFactsExport(state.sessionId, facts, exportedAt)], {
				type: "application/json;charset=utf-8",
			});
			const url = URL.createObjectURL(blob);
			const link = document.createElement("a");
			link.href = url;
			link.download = factsExportFilename(state.sessionId, facts.length, exportedAt);
			document.body.append(link);
			link.click();
			link.remove();
			setTimeout(() => URL.revokeObjectURL(url), 0);
			notify(`${tr("已导出 ", "Exported ")}${facts.length}${tr(" 条 facts", " facts")}`);
		} catch (error) {
			reportError(tr("导出 Facts", "Export facts"), error);
		}
	};

	updated() {
		this.#remember();
	}
}

customElements.define("session-trace", SessionTrace);
