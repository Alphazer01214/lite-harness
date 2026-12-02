import { el } from "./dom.js";
import { openProviderEditor } from "./editor.js";
import {
	deleteProvider,
	duplicateProvider,
	exportPayload,
	modelsOfProvider,
	normalizeValues,
	parseImported,
	ownsDefaultModel,
	reorderList,
	reorderModel,
	setDefaultModel,
} from "./state.js";
import { PANEL_CSS } from "./styles.js";

const bridge = () => {
	const api = globalThis.LiteAgent;
	if (!api) throw new Error("LiteAgent bridge is unavailable");
	return api;
};

const PROBE_KIND_TEXT = {
	ok: "连通正常",
	auth: "鉴权失败",
	http: "HTTP 异常",
	network: "网络不可达",
	parse: "响应解析失败",
};

class LlmProvidersPanel extends HTMLElement {
	constructor() {
		super();
		this.attachShadow({ mode: "open" });
		this.values = normalizeValues(null);
		this.loading = true;
		this.errorMessage = "";
		this.probeResults = new Map();
		this.status = { kind: "", text: "" };
	}

	async connectedCallback() {
		this.shadowRoot.append(el("style", { text: PANEL_CSS }));
		await this.reload();
	}

	async reload() {
		this.loading = true;
		this.render();
		try {
			const payload = await bridge().call("llm", "settings.get", {});
			this.values = normalizeValues(payload);
			this.errorMessage = "";
		} catch (error) {
			this.errorMessage = error instanceof Error ? error.message : String(error);
		} finally {
			this.loading = false;
			this.render();
		}
	}

	async persist(next, { successText = "已保存" } = {}) {
		this.status = { kind: "info", text: "保存中…" };
		this.render();
		try {
			await bridge().call("llm", "settings.save", { values: next });
			this.values = next;
			this.status = { kind: "success", text: successText };
			window.dispatchEvent(new CustomEvent("liteagent:settings-saved", {
				detail: { plugin: "llm-openai" },
			}));
		} catch (error) {
			this.status = { kind: "error", text: error instanceof Error ? error.message : String(error) };
		} finally {
			this.render();
		}
	}

	render() {
		let root;
		try {
			root = this.renderPanel();
		} catch (error) {
			// 渲染失败时把错误显示出来，避免面板停在加载态。
			root = el("div", { class: "panel" },
				el("p", { class: "status-line error", text: `面板渲染失败：${error instanceof Error ? error.message : String(error)}` }));
		}
		this.shadowRoot.replaceChildren(
			this.shadowRoot.querySelector("style") || el("style", { text: PANEL_CSS }),
			root,
		);
	}

	renderPanel() {
		const root = el("div", { class: "panel" });
		if (this.loading) {
			root.append(el("p", { class: "status-line", text: "正在读取供应商配置…" }));
		} else if (this.errorMessage) {
			root.append(el("p", { class: "status-line error", text: `读取失败：${this.errorMessage}` }));
		} else {
			root.append(this.renderHeader(), this.renderList(), this.renderAdvanced(), this.renderFooter());
		}
		return root;
	}

	renderHeader() {
		const fileInput = el("input", {
			type: "file",
			attrs: { accept: "application/json,.json", "aria-hidden": "true" },
			style: "display: none;",
		});
		fileInput.addEventListener("change", () => {
			const file = fileInput.files?.[0];
			fileInput.value = "";
			if (file) this.importFromFile(file);
		});
		return el("div", { class: "panel-header" },
			el("h3", { class: "panel-title", text: "供应商与模型" }),
			el("button", { class: "primary", type: "button", text: "+ 添加供应商", onclick: () => this.openEditor("add", "") }),
			el("button", { type: "button", text: "导出", onclick: () => this.openExportDialog() }),
			el("button", { type: "button", text: "导入", onclick: () => fileInput.click() }),
			fileInput,
		);
	}

	renderFooter() {
		return el("div", { class: "panel-footer" },
			el("span", { class: `status-line ${this.status.kind}`, text: this.status.text }),
			el("button", {
				class: "link", type: "button", text: "刷新",
				style: "margin-left: auto;",
				onclick: () => this.reload(),
			}));
	}

	renderList() {
		const list = el("div", { class: "provider-list" });
		if (this.values.providers.length === 0) {
			list.append(el("div", { class: "empty-state" },
				el("span", { text: "还没有供应商" }),
				el("span", { class: "panel-hint", text: "从预设开始，选一家填入 API Key 即可使用" })));
			return list;
		}
		this.values.providers.forEach((provider, index) => {
			list.append(this.renderCard(provider, index));
		});
		return list;
	}

	renderCard(provider, index) {
		const models = modelsOfProvider(this.values, provider.id);
		const inUse = ownsDefaultModel(this.values, provider.id);
		const probe = this.probeResults.get(provider.id);
		const probeLine = probe
			? el("span", {
				class: `probe-status ${probe.kind}`,
				text: probe.kind === "probing" ? "检查中…" : `${PROBE_KIND_TEXT[probe.kind] || probe.kind}${probe.ok ? `（${probe.latency_ms}ms，${probe.message || ""}）` : probe.message ? `：${probe.message}` : ""}`,
			})
			: null;

		const card = el("div", {
			class: "provider-card",
			dataset: { providerId: provider.id },
			attrs: { draggable: "true" },
		});
		card.addEventListener("dragstart", (event) => {
			event.dataTransfer.setData("text/plain", JSON.stringify({ kind: "provider", id: provider.id }));
			event.dataTransfer.effectAllowed = "move";
			card.classList.add("dragging");
		});
		card.addEventListener("dragend", () => card.classList.remove("dragging"));
		card.addEventListener("dragover", (event) => {
			event.preventDefault();
			card.classList.add("drop-target");
		});
		card.addEventListener("dragleave", () => card.classList.remove("drop-target"));
		card.addEventListener("drop", (event) => {
			event.preventDefault();
			card.classList.remove("drop-target");
			this.handleDrop(event.dataTransfer.getData("text/plain"), (payload) => {
				const from = this.values.providers.findIndex((item) => item.id === payload.id);
				const to = index;
				if (from < 0) return;
				const next = { ...this.values, providers: reorderList(this.values.providers, from, to) };
				this.persist(next, { successText: "顺序已更新" });
			});
		});

		card.append(
			el("div", { class: "provider-head" },
				el("span", { class: "drag-handle", text: "⠿", title: "拖拽排序" }),
				el("span", { class: "provider-avatar", text: (provider.label || provider.id).charAt(0).toUpperCase() }),
				el("div", { style: "display: flex; flex-direction: column; gap: 1px; min-width: 0;" },
					el("span", { class: "provider-name", text: provider.label || provider.id }),
					el("span", { class: "provider-url", text: provider.base_url })),
				inUse ? el("span", { class: "badge active", text: "使用中" }) : null,
				!provider.api_key ? el("span", { class: "badge key-missing", text: "未配 Key" }) : null,
				el("div", { class: "provider-meta" },
					probeLine,
					el("button", { class: "link", type: "button", text: "编辑", onclick: () => this.openEditor("edit", provider.id) }),
					el("button", { class: "link", type: "button", text: "复制", onclick: () => this.duplicate(provider.id) }),
					el("button", { class: "link", type: "button", text: "检查", title: "连通检查（不发真实模型请求）", onclick: () => this.probe(provider.id) }),
					el("button", { class: "link danger", type: "button", text: "删除", onclick: () => this.remove(provider) })),
			),
			this.renderModelRows(provider, models),
		);
		return card;
	}

	renderModelRows(provider, models) {
		const host = el("div", { class: "model-rows" });
		if (models.length === 0) {
			host.append(el("span", { class: "panel-hint", text: "该供应商还没有模型，点「编辑」添加或拉取。" }));
			return host;
		}
		models.forEach((model) => {
			const isDefault = model.id === this.values.default_model;
			const chips = [
				model.context_window > 0 ? `上下文 ${this.formatNumber(model.context_window)}` : "",
				model.vision ? "图像输入" : "",
			].filter(Boolean).join(" · ");
			const row = el("div", {
				class: "model-row",
				dataset: { modelId: model.id },
				attrs: { draggable: "true" },
			});
			row.addEventListener("dragstart", (event) => {
				event.dataTransfer.setData("text/plain", JSON.stringify({ kind: "model", id: model.id }));
				event.dataTransfer.effectAllowed = "move";
				row.classList.add("dragging");
			});
			row.addEventListener("dragend", () => row.classList.remove("dragging"));
			row.addEventListener("dragover", (event) => {
				event.preventDefault();
				row.classList.add("drop-target");
			});
			row.addEventListener("dragleave", () => row.classList.remove("drop-target"));
			row.addEventListener("drop", (event) => {
				event.preventDefault();
				row.classList.remove("drop-target");
				this.handleDrop(event.dataTransfer.getData("text/plain"), (payload) => {
					const next = reorderModel(this.values, payload.id, model.id);
					if (next !== this.values) this.persist(next, { successText: "顺序已更新" });
				});
			});
			row.append(...[
				isDefault
					? el("span", { class: "default-mark", text: "● 默认" })
					: el("button", { class: "link", type: "button", text: "○ 设为默认", onclick: () => this.persist(setDefaultModel(this.values, model.id), { successText: `默认模型已切换为 ${model.id}` }) }),
				el("span", { class: "model-name", text: model.id }),
				model.label ? el("span", { class: "model-label", text: model.label }) : null,
				chips ? el("span", { class: "model-chips", text: chips }) : null,
			].filter(Boolean));
			host.append(row);
		});
		return host;
	}

	// 上下文窗口展示：大数用 K/M 缩写，小数留原值。
	formatNumber(value) {
		const number = Math.floor(Number(value) || 0);
		if (number >= 1_000_000) {
			const millions = number / 1_000_000;
			return `${Number.isInteger(millions) ? millions : millions.toFixed(1)}M`;
		}
		if (number >= 1000) {
			const thousands = number / 1000;
			return `${Number.isInteger(thousands) ? thousands : thousands.toFixed(1)}K`;
		}
		return String(number);
	}

	handleDrop(raw, onPayload) {
		if (!raw) return;
		let payload;
		try {
			payload = JSON.parse(raw);
		} catch {
			return;
		}
		onPayload(payload);
	}

	renderAdvanced() {
		const timeouts = [
			{ key: "request_timeout_ms", label: "请求总超时 (ms)" },
			{ key: "stream_idle_timeout_ms", label: "流空闲超时 (ms)" },
			{ key: "max_response_bytes", label: "单次响应上限 (bytes)" },
		];
		const inputs = new Map();
		const grid = el("div", { class: "advanced-grid" },
			...timeouts.map((field) => {
				const input = el("input", {
					type: "number",
					min: "0",
					value: String(this.values[field.key]),
					attrs: { "aria-label": field.label },
				});
				inputs.set(field.key, input);
				return el("div", { class: "advanced-field" }, el("span", { text: field.label }), input);
			}));
		return el("details", { class: "advanced" },
			el("summary", { text: "高级设置（超时与响应上限）" }),
			grid,
			el("div", { style: "display: flex; justify-content: flex-end; padding-bottom: 6px;" },
				el("button", {
					type: "button", text: "保存高级设置",
					onclick: () => {
						const next = { ...this.values };
						for (const [key, input] of inputs) {
							next[key] = Math.floor(Number(input.value)) || 0;
						}
						this.persist(next, { successText: "高级设置已保存" });
					},
				})));
	}

	openEditor(mode, providerID) {
		openProviderEditor({
			mode,
			values: this.values,
			providerID,
			onSave: async ({ provider, models }) => {
				const next = mode === "add"
					? this.applyNewProvider(provider, models)
					: this.applyEditedProvider(provider, models);
				await this.persist(next, { successText: mode === "add" ? "供应商已添加" : "供应商已更新" });
				if (this.status.kind === "error") throw new Error(this.status.text);
			},
		});
	}

	applyNewProvider(provider, models) {
		return {
			...this.values,
			providers: [...this.values.providers, provider],
			models: [...this.values.models, ...models.map((model) => ({ ...model, provider_id: provider.id }))],
		};
	}

	applyEditedProvider(provider, models) {
		const index = this.values.providers.findIndex((item) => item.id === provider.id);
		const providers = [...this.values.providers];
		if (index < 0) providers.push(provider);
		else providers[index] = provider;
		const rest = this.values.models.filter((model) => model.provider_id !== provider.id);
		return {
			...this.values,
			providers,
			models: [...rest, ...models.map((model) => ({ ...model, provider_id: provider.id }))],
		};
	}

	async probe(providerID) {
		this.probeResults.set(providerID, { kind: "probing" });
		this.render();
		try {
			const result = await bridge().call("llm", "probe", { provider_id: providerID });
			this.probeResults.set(providerID, { ...result, kind: result.ok ? "ok" : result.kind });
		} catch (error) {
			this.probeResults.set(providerID, {
				ok: false, kind: "network",
				message: error instanceof Error ? error.message : String(error),
			});
		}
		this.render();
	}

	duplicate(providerID) {
		this.persist(duplicateProvider(this.values, providerID), { successText: "已复制供应商" });
	}

	remove(provider) {
		const models = modelsOfProvider(this.values, provider.id);
		const verdict = deleteProvider(this.values, provider.id);
		if (!verdict.ok) {
			this.status = { kind: "error", text: verdict.error };
			this.render();
			return;
		}
		const names = models.map((model) => model.id).join("、");
		const confirmed = window.confirm(
			names
				? `删除供应商「${provider.label || provider.id}」将同时移除模型：${names}。确定删除？`
				: `删除供应商「${provider.label || provider.id}」？`,
		);
		if (!confirmed) return;
		this.persist(verdict.values, { successText: "供应商已删除" });
	}

	openExportDialog() {
		const dialog = el("dialog", { class: "llm-provider-dialog" });
		const includeKeys = el("input", { type: "checkbox", attrs: { "aria-label": "包含 API Key" } });
		const note = el("span", { class: "section-note", text: "包含 Key 的导出文件请妥善保管，不要提交进仓库。" });
		dialog.append(
			el("div", { class: "dialog-body" },
				el("div", { class: "dialog-header" },
					el("h2", { class: "dialog-title", text: "导出供应商配置" }),
					el("button", { class: "link", type: "button", text: "关闭", onclick: () => dialog.close() })),
				el("label", { class: "remote-model-row" }, includeKeys, el("span", { text: "包含 API Key（明文）" })),
				note,
				el("div", { class: "dialog-footer" },
					el("span", { class: "spacer" }),
					el("button", {
						class: "primary", type: "button", text: "导出 JSON",
						onclick: () => {
							this.download(JSON.stringify(exportPayload(this.values, { includeKeys: includeKeys.checked }), null, 2));
							dialog.close();
						},
					}))),
		);
		document.body.append(dialog);
		dialog.showModal();
		dialog.addEventListener("close", () => dialog.remove());
	}

	async importFromFile(file) {
		let text;
		try {
			text = await file.text();
		} catch (error) {
			this.status = { kind: "error", text: `读取文件失败：${error.message}` };
			this.render();
			return;
		}
		const parsed = parseImported(text);
		if (!parsed.ok) {
			this.status = { kind: "error", text: parsed.error };
			this.render();
			return;
		}
		const dialog = el("dialog", { class: "llm-provider-dialog" });
		const summary = parsed.summary;
		dialog.append(
			el("div", { class: "dialog-body" },
				el("div", { class: "dialog-header" },
					el("h2", { class: "dialog-title", text: "确认导入" }),
					el("button", { class: "link", type: "button", text: "关闭", onclick: () => dialog.close() })),
				el("div", { class: "import-summary" },
					el("span", { text: `${summary.providers} 个供应商、${summary.models} 个模型` }),
					el("span", { text: summary.containsKeys ? "文件包含明文 API Key，导入后将替换当前配置" : "文件不含 API Key，导入后对应供应商需重新填 Key" }),
					el("span", { text: "导入会覆盖当前全部供应商与模型配置" })),
				el("div", { class: "dialog-footer" },
					el("span", { class: "spacer" }),
					el("button", { type: "button", text: "取消", onclick: () => dialog.close() }),
					el("button", {
						class: "primary", type: "button", text: "确认导入",
						onclick: async () => {
							dialog.close();
							await this.persist(parsed.values, { successText: "导入完成" });
						},
					}))),
		);
		document.body.append(dialog);
		dialog.showModal();
		dialog.addEventListener("close", () => dialog.remove());
	}

	download(content) {
		const blob = new Blob([content], { type: "application/json" });
		const url = URL.createObjectURL(blob);
		const anchor = el("a", { attrs: { href: url, download: "llm-providers-export.json" } });
		document.body.append(anchor);
		anchor.click();
		anchor.remove();
		URL.revokeObjectURL(url);
	}
}

customElements.define("llm-providers", LlmProvidersPanel);
