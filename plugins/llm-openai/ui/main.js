import { probeText, tr, useLocale } from "./i18n.js";
// 自定义设置面板：供应商与模型列表、预设编辑器、导入导出与超时设置。
// entry 文件必须定义 settings.component 声明的 <llm-providers> 标签。
import { PluginElement } from "/platform/ui/base.js";
import { html, repeat } from "/platform/ui/lit.js";
import { openProviderEditor } from "./editor.js";
import {
	addProvider,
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
import { DIALOG_STYLES, PANEL_STYLES } from "./styles.js";

function describeError(error) {
	return error instanceof Error ? error.message : String(error);
}

class LlmProvidersPanel extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		document.querySelector("llm-provider-editor")?.requestUpdate();
		this.requestUpdate();
	}

	static properties = {
		values: { state: true },
		loading: { state: true },
		errorMessage: { state: true },
		probeResults: { state: true },
		status: { state: true },
		importPreview: { state: true },
	};

	static styles = [PANEL_STYLES, DIALOG_STYLES];

	// 模型行用稳定 key：数据里的模型 ID 可能重复，不能直接当 key。
	#modelKeys = new WeakMap();
	#modelKeySeq = 0;

	constructor() {
		super();
		this.values = normalizeValues(null);
		this.loading = true;
		this.errorMessage = "";
		this.probeResults = new Map();
		this.status = { kind: "", text: "" };
		this.importPreview = null;
	}

	connectedCallback() {
		super.connectedCallback();
		void this.reload();
	}

	#call(method, payload) {
		const api = this.bridge;
		if (!api) throw new Error("Lite Harness bridge is unavailable");
		return api.call("llm", method, payload);
	}

	async reload() {
		this.loading = true;
		try {
			const payload = await this.#call("settings.get", {});
			this.values = normalizeValues(payload);
			this.errorMessage = "";
		} catch (error) {
			this.errorMessage = describeError(error);
		} finally {
			this.loading = false;
		}
	}

	async persist(next, { successText = tr("已保存", "Saved") } = {}) {
		this.status = { kind: "info", text: tr("保存中…", "Saving…") };
		try {
			await this.#call("settings.save", { values: next });
			this.values = next;
			this.status = { kind: "success", text: successText };
			window.dispatchEvent(new CustomEvent("liteharness:settings-saved", {
				detail: { plugin: "llm-openai" },
			}));
		} catch (error) {
			this.status = { kind: "error", text: describeError(error) };
		}
	}

	#modelKey(model) {
		let key = this.#modelKeys.get(model);
		if (key === undefined) {
			this.#modelKeySeq += 1;
			key = this.#modelKeySeq;
			this.#modelKeys.set(model, key);
		}
		return key;
	}

	#renderHeader() {
		return html`
			<div class="panel-header">
				<h3 class="panel-title">${tr("供应商与模型", "Providers and models")}</h3>
				<button class="primary" type="button" @click=${() => this.openEditor("add", "")}>${tr("+ 添加供应商", "+ Add provider")}</button>
				<button type="button" @click=${() => this.openExportDialog()}>${tr("导出", "Export")}</button>
				<button type="button" @click=${() => this.#pickImportFile()}>${tr("导入", "Import")}</button>
				<input
					type="file"
					accept="application/json,.json"
					aria-hidden="true"
					style="display: none;"
					@change=${(event) => this.#onImportFileChange(event)}
				>
			</div>
		`;
	}

	#renderFooter() {
		return html`
			<div class="panel-footer">
				<span class=${`status-line ${this.status.kind}`}>${this.status.text}</span>
				<button class="link" type="button" style="margin-left: auto;" @click=${() => this.reload()}>${tr("刷新", "Refresh")}</button>
			</div>
		`;
	}

	#renderList() {
		if (this.values.providers.length === 0) {
			return html`
				<div class="provider-list">
					<div class="empty-state">
						<span>${tr("还没有供应商", "No providers yet")}</span>
						<span class="panel-hint">${tr("从预设开始，选一家填入 API Key 即可使用", "Choose a preset or enter a custom endpoint to get started.")}</span>
					</div>
				</div>
			`;
		}
		return html`
			<div class="provider-list">
				${repeat(
					this.values.providers,
					(provider) => provider.id,
					(provider, index) => this.#renderCard(provider, index),
				)}
			</div>
		`;
	}

	#probeText(probe) {
		if (!probe) return "";
		if (probe.kind === "probing") return tr("检查中…", "Checking…");
		return probeText(probe);
	}

	#renderCard(provider, index) {
		const models = modelsOfProvider(this.values, provider.id);
		const inUse = ownsDefaultModel(this.values, provider.id);
		const probe = this.probeResults.get(provider.id);
		return html`
			<div
				class="provider-card"
				draggable="true"
				data-provider-id=${provider.id}
				@dragstart=${(event) => {
					event.dataTransfer.setData("text/plain", JSON.stringify({ kind: "provider", id: provider.id }));
					event.dataTransfer.effectAllowed = "move";
					event.currentTarget.classList.add("dragging");
				}}
				@dragend=${(event) => event.currentTarget.classList.remove("dragging")}
				@dragover=${(event) => {
					event.preventDefault();
					event.currentTarget.classList.add("drop-target");
				}}
				@dragleave=${(event) => event.currentTarget.classList.remove("drop-target")}
				@drop=${(event) => this.#onProviderDrop(event, index)}
			>
				<div class="provider-head">
					<span class="drag-handle" title=${tr("拖拽排序", "Drag to reorder")}>⠿</span>
					<span class="provider-avatar">${(provider.label || provider.id).charAt(0).toUpperCase()}</span>
					<div style="display: flex; flex-direction: column; gap: 1px; min-width: 0;">
						<span class="provider-name">${provider.label || provider.id}</span>
						<span class="provider-url">${provider.base_url}</span>
					</div>
					${inUse ? html`<span class="badge active">${tr("使用中", "In use")}</span>` : null}
					${!provider.api_key ? html`<span class="badge key-missing">${tr("未配 Key", "No key")}</span>` : null}
					<div class="provider-meta">
						${probe
							? html`<span class=${`probe-status ${probe.kind}`}>${this.#probeText(probe)}</span>`
							: null}
						<button class="link" type="button" @click=${() => this.openEditor("edit", provider.id)}>${tr("编辑", "Edit")}</button>
						<button class="link" type="button" @click=${() => this.duplicate(provider.id)}>${tr("复制", "Duplicate")}</button>
						<button class="link" type="button" title=${tr("连通检查", "Test connection")} @click=${() => this.probe(provider.id)}>${tr("检查", "Test")}</button>
						<button class="link danger" type="button" @click=${() => this.remove(provider)}>${tr("删除", "Delete")}</button>
					</div>
				</div>
				${this.#renderModelRows(provider, models)}
			</div>
		`;
	}

	#onProviderDrop(event, index) {
		event.preventDefault();
		event.currentTarget.classList.remove("drop-target");
		this.#handleDrop(event.dataTransfer.getData("text/plain"), (payload) => {
			const from = this.values.providers.findIndex((item) => item.id === payload.id);
			const to = index;
			if (from < 0) return;
			const next = { ...this.values, providers: reorderList(this.values.providers, from, to) };
			void this.persist(next, { successText: tr("顺序已更新", "Order updated") });
		});
	}

	#renderModelRows(provider, models) {
		if (models.length === 0) {
			return html`
				<div class="model-rows">
					<span class="panel-hint">${tr("该供应商还没有模型，点「编辑」添加或拉取。", "No models yet. Select Edit to add or fetch models.")}</span>
				</div>
			`;
		}
		return html`
			<div class="model-rows">
				${repeat(
					models,
					(model) => this.#modelKey(model),
					(model) => this.#renderModelRow(provider, model),
				)}
			</div>
		`;
	}

	#renderModelRow(provider, model) {
		const isDefault = model.id === this.values.default_model;
		const chips = [
			model.context_window > 0 ? `${tr("上下文 ", "Context: ")}${this.formatNumber(model.context_window)}` : "",
			model.thinking_effort ? `Thinking ${model.thinking_effort}` : "",
			model.vision ? tr("图像输入", "Image input") : "",
		].filter(Boolean).join(" · ");
		return html`
			<div
				class="model-row"
				draggable="true"
				data-model-id=${model.id}
				@dragstart=${(event) => {
					event.dataTransfer.setData("text/plain", JSON.stringify({ kind: "model", id: model.id }));
					event.dataTransfer.effectAllowed = "move";
					event.currentTarget.classList.add("dragging");
				}}
				@dragend=${(event) => event.currentTarget.classList.remove("dragging")}
				@dragover=${(event) => {
					event.preventDefault();
					event.currentTarget.classList.add("drop-target");
				}}
				@dragleave=${(event) => event.currentTarget.classList.remove("drop-target")}
				@drop=${(event) => this.#onModelDrop(event, model)}
			>
				${isDefault
					? html`<span class="default-mark">${tr("● 默认", "● Default")}</span>`
					: html`<button class="link" type="button" @click=${() => this.#setDefaultModel(model.id)}>${tr("○ 设为默认", "○ Set as default")}</button>`}
				<span class="model-name">${model.id}</span>
				${model.label ? html`<span class="model-label">${model.label}</span>` : null}
				${chips ? html`<span class="model-chips">${chips}</span>` : null}
			</div>
		`;
	}

	#setDefaultModel(modelId) {
		void this.persist(setDefaultModel(this.values, modelId), { successText: `${tr("默认模型已切换为 ", "Default model changed to ")}${modelId}` });
	}

	#onModelDrop(event, model) {
		event.preventDefault();
		event.currentTarget.classList.remove("drop-target");
		this.#handleDrop(event.dataTransfer.getData("text/plain"), (payload) => {
			const next = reorderModel(this.values, payload.id, model.id);
			if (next !== this.values) void this.persist(next, { successText: tr("顺序已更新", "Order updated") });
		});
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

	#handleDrop(raw, onPayload) {
		if (!raw) return;
		let payload;
		try {
			payload = JSON.parse(raw);
		} catch {
			return;
		}
		onPayload(payload);
	}

	#renderAdvanced() {
		const timeouts = [
			{ key: "request_timeout_ms", label: tr("请求总超时 (ms)", "Request timeout (ms)") },
			{ key: "stream_idle_timeout_ms", label: tr("流空闲超时 (ms)", "Stream idle timeout (ms)") },
			{ key: "max_concurrent_requests", label: tr("单端点并发上限", "Concurrent requests per endpoint") },
			{ key: "max_response_bytes", label: tr("单次响应上限 (bytes)", "Response limit (bytes)") },
		];
		return html`
			<details class="advanced">
				<summary>${tr("高级设置（并发、超时与响应上限）", "Advanced settings (concurrency, timeouts and response size)")}</summary>
				<div class="advanced-grid">
					${timeouts.map((field) => html`
						<div class="advanced-field">
							<span>${field.label}</span>
							<input
								type="number"
								min="0"
								aria-label=${field.label}
								data-advanced=${field.key}
								.value=${String(this.values[field.key])}
							>
						</div>
					`)}
				</div>
				<div style="display: flex; justify-content: flex-end; padding-bottom: 6px;">
					<button type="button" @click=${() => this.#saveAdvanced()}>${tr("保存高级设置", "Save advanced settings")}</button>
				</div>
			</details>
		`;
	}

	#saveAdvanced() {
		const next = { ...this.values };
		for (const input of this.renderRoot.querySelectorAll("input[data-advanced]")) {
			next[input.dataset.advanced] = Math.floor(Number(input.value)) || 0;
		}
		void this.persist(next, { successText: tr("高级设置已保存", "Advanced settings saved") });
	}

	openEditor(mode, providerID) {
		openProviderEditor({
			mode,
			values: this.values,
			providerID,
			onSave: async ({ provider, models }) => {
				const next = mode === "add"
					? addProvider(this.values, provider, models)
					: this.applyEditedProvider(provider, models);
				await this.persist(next, { successText: mode === "add" ? tr("供应商已添加", "Provider added") : tr("供应商已更新", "Provider updated") });
				if (this.status.kind === "error") throw new Error(this.status.text);
			},
		});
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
		this.probeResults = new Map(this.probeResults).set(providerID, { kind: "probing" });
		try {
			const result = await this.#call("probe", { provider_id: providerID });
			this.probeResults = new Map(this.probeResults).set(providerID, {
				...result,
				kind: result.ok ? "ok" : result.kind,
			});
		} catch (error) {
			this.probeResults = new Map(this.probeResults).set(providerID, {
				ok: false,
				kind: "network",
				message: describeError(error),
			});
		}
	}

	duplicate(providerID) {
		void this.persist(duplicateProvider(this.values, providerID), { successText: tr("已复制供应商", "Provider duplicated") });
	}

	remove(provider) {
		const models = modelsOfProvider(this.values, provider.id);
		const verdict = deleteProvider(this.values, provider.id);
		if (!verdict.ok) {
			this.status = { kind: "error", text: verdict.error };
			return;
		}
		const names = models.map((model) => model.id).join(tr("、", ", "));
		const confirmed = window.confirm(
			names
				? `${tr("删除供应商「", "Deleting “")}${provider.label || provider.id}${tr("」将同时移除模型：", "” also removes these models: ")}${names}${tr("。确定删除？", ". Continue?")}`
				: tr(`删除供应商「${provider.label || provider.id}」？`, `Delete “${provider.label || provider.id}”?`),
		);
		if (!confirmed) return;
		void this.persist(verdict.values, { successText: tr("供应商已删除", "Provider deleted") });
	}

	openExportDialog() {
		const dialog = this.renderRoot.querySelector("dialog.export-dialog");
		const includeKeys = dialog?.querySelector('input[type="checkbox"]');
		// 旧实现每次打开都新建 dialog，勾选框始终默认未选中。
		if (includeKeys) includeKeys.checked = false;
		if (dialog && !dialog.open) dialog.showModal();
	}

	#renderExportDialog() {
		return html`
			<dialog class="dialog llm-provider-dialog export-dialog">
				<div class="dialog-body">
					<div class="dialog-header">
						<h2 class="dialog-title">${tr("导出供应商配置", "Export provider settings")}</h2>
						<button class="link" type="button" @click=${() => this.#closeDialog("dialog.export-dialog")}>${tr("关闭", "Close")}</button>
					</div>
					<label class="remote-model-row">
						<input type="checkbox" aria-label=${tr("包含 API Key", "Include API keys")}>
						<span>${tr("包含 API Key（明文）", "Include API keys in plain text")}</span>
					</label>
					<span class="section-note">${tr("包含 Key 的导出文件请妥善保管，不要提交进仓库。", "Keep files containing keys private. Never commit them to a repository.")}</span>
					<div class="dialog-footer">
						<span class="spacer"></span>
						<button class="primary" type="button" @click=${() => this.#exportJSON()}>${tr("导出 JSON", "Export JSON")}</button>
					</div>
				</div>
			</dialog>
		`;
	}

	#exportJSON() {
		const includeKeys = this.renderRoot.querySelector("dialog.export-dialog input[type=checkbox]")?.checked ?? false;
		const content = JSON.stringify(exportPayload(this.values, { includeKeys }), null, 2);
		this.download(content);
		this.#closeDialog("dialog.export-dialog");
	}

	#renderImportDialog() {
		const preview = this.importPreview;
		const summary = preview?.ok ? preview.summary : null;
		return html`
			<dialog class="dialog llm-provider-dialog import-dialog">
				<div class="dialog-body">
					<div class="dialog-header">
						<h2 class="dialog-title">${tr("确认导入", "Confirm import")}</h2>
						<button class="link" type="button" @click=${() => this.#closeDialog("dialog.import-dialog")}>${tr("关闭", "Close")}</button>
					</div>
					${summary ? html`
						<div class="import-summary">
							<span>${summary.providers} ${tr("个供应商、", summary.providers === 1 ? "provider, " : "providers, ")}${summary.models} ${tr("个模型", summary.models === 1 ? "model" : "models")}</span>
							<span>${summary.containsKeys
								? tr("文件包含明文 API Key，导入后将替换当前配置", "This file contains plain-text API keys that will replace your existing keys.")
								: tr("文件不含 API Key，导入后对应供应商需重新填 Key", "No API keys included. Re-enter keys for the imported providers.")}</span>
							<span>${tr("导入会覆盖当前全部供应商与模型配置", "Import replaces all current providers and models.")}</span>
						</div>
					` : null}
					<div class="dialog-footer">
						<span class="spacer"></span>
						<button type="button" @click=${() => this.#closeDialog("dialog.import-dialog")}>${tr("取消", "Cancel")}</button>
						<button class="primary" type="button" @click=${() => this.#confirmImport()}>${tr("确认导入", "Confirm import")}</button>
					</div>
				</div>
			</dialog>
		`;
	}

	#confirmImport() {
		const preview = this.importPreview;
		if (!preview?.ok) return;
		this.#closeDialog("dialog.import-dialog");
		void this.persist(preview.values, { successText: tr("导入完成", "Import complete") });
	}

	#closeDialog(selector) {
		this.renderRoot.querySelector(selector)?.close();
	}

	#pickImportFile() {
		this.renderRoot.querySelector("input[type=file]")?.click();
	}

	#onImportFileChange(event) {
		const input = event.currentTarget;
		const file = input.files?.[0];
		input.value = "";
		if (file) void this.importFromFile(file);
	}

	async importFromFile(file) {
		let text;
		try {
			text = await file.text();
		} catch (error) {
			this.status = { kind: "error", text: `${tr("读取文件失败：", "Could not read file: ")}${error.message}` };
			return;
		}
		const parsed = parseImported(text);
		if (!parsed.ok) {
			this.status = { kind: "error", text: parsed.error };
			return;
		}
		this.importPreview = parsed;
		// 先把新摘要渲染进 dialog，再打开，避免显示上一次的导入内容。
		await this.updateComplete;
		if (!this.isConnected) return;
		const dialog = this.renderRoot.querySelector("dialog.import-dialog");
		if (dialog && !dialog.open) dialog.showModal();
	}

	download(content) {
		const blob = new Blob([content], { type: "application/json" });
		const url = URL.createObjectURL(blob);
		const anchor = document.createElement("a");
		anchor.href = url;
		anchor.download = "llm-providers-export.json";
		document.body.append(anchor);
		anchor.click();
		anchor.remove();
		URL.revokeObjectURL(url);
	}

	#renderBody() {
		if (this.loading) {
			return html`<p class="status-line">${tr("正在读取供应商配置…", "Loading provider settings…")}</p>`;
		}
		if (this.errorMessage) {
			return html`<p class="status-line error">${tr("读取失败：", "Could not load settings: ")}${this.errorMessage}</p>`;
		}
		return html`
			${this.#renderHeader()}
			${this.#renderList()}
			${this.#renderAdvanced()}
			${this.#renderFooter()}
		`;
	}

	render() {
		try {
			return html`
				<div class="panel">${this.#renderBody()}</div>
				${this.#renderExportDialog()}
				${this.#renderImportDialog()}
			`;
		} catch (error) {
			// 渲染失败时把错误显示出来，避免面板停在加载态。
			return html`
				<div class="panel">
					<p class="status-line error">${tr("面板渲染失败：", "Could not render panel: ")}${describeError(error)}</p>
				</div>
			`;
		}
	}
}

if (!customElements.get("llm-providers")) {
	customElements.define("llm-providers", LlmProvidersPanel);
}
