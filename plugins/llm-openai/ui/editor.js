import { probeText, tr } from "./i18n.js";
// 添加/编辑供应商的全屏 dialog。mode "add" 先选预设再填表单；"edit" 直接进表单。
// onSave({ provider, models }) 返回 Promise，成功后关闭；失败保留表单并显示错误。
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat } from "/platform/ui/lit.js";
import { matchPreset, searchPresets } from "./presets.js";
import {
	applyRemoteModel,
	modelFromRemote,
	normalizeValues,
	providerIdFromURL,
	uniqueId,
} from "./state.js";
import { DIALOG_STYLES } from "./styles.js";

function describeError(error) {
	return error instanceof Error ? error.message : String(error);
}

function formatTokenCount(value) {
	const number = Math.floor(Number(value) || 0);
	if (number >= 1_000_000) return `${Number.isInteger(number / 1_000_000) ? number / 1_000_000 : (number / 1_000_000).toFixed(1)}M`;
	if (number >= 1000) return `${Number.isInteger(number / 1000) ? number / 1000 : (number / 1000).toFixed(1)}K`;
	return String(number);
}

function remoteParameterText(model) {
	const parts = [];
	if (Number(model.context_window) > 0) parts.push(`${tr("上下文 ", "Context: ")}${formatTokenCount(model.context_window)}`);
	if (Number(model.max_tokens) > 0) parts.push(`${tr("输出 ", "Output: ")}${formatTokenCount(model.max_tokens)}`);
	if (model.thinking_effort) parts.push(`Thinking ${model.thinking_effort}`);
	if (model.vision) parts.push(tr("图像", "Vision"));
	return parts.join(" · ");
}

// 模型行需要一个稳定 key：模型 ID 可以暂时为空或重复，不能直接当 key 用。
// key 只存在于编辑态，保存时按字段重建对象，不会写进 settings。
let rowKeySeq = 0;
function nextRowKey() {
	rowKeySeq += 1;
	return rowKeySeq;
}

export class LlmProviderEditor extends PluginElement {
	static properties = {
		mode: { attribute: false },
		values: { attribute: false },
		providerID: { attribute: false },
		onSave: { attribute: false },
		step: { state: true },
		preset: { state: true },
		provider: { state: true },
		models: { state: true },
		presetQuery: { state: true },
		error: { state: true },
		probe: { state: true },
		probing: { state: true },
		remote: { state: true },
		fetchingModels: { state: true },
		saving: { state: true },
		apiKeyVisible: { state: true },
		fieldErrors: { state: true },
		modelErrors: { state: true },
	};

	static styles = [
		DIALOG_STYLES,
		css`
			:host { display: contents; }
		`,
	];

	#existing = null;
	#dialogEl = null;
	#initialized = false;
	dirty = false;

	constructor() {
		super();
		this.mode = "add";
		this.values = null;
		this.providerID = "";
		this.onSave = null;
		this.step = 1;
		this.preset = null;
		this.provider = { id: "", label: "", base_url: "", api_key: "" };
		this.models = [];
		this.presetQuery = "";
		this.error = "";
		this.probe = null;
		this.probing = false;
		this.remote = null;
		this.fetchingModels = false;
		this.saving = false;
		this.apiKeyVisible = false;
		this.fieldErrors = {};
		this.modelErrors = {};
	}

	connectedCallback() {
		if (!this.#initialized) this.#initialize();
		super.connectedCallback();
	}

	#initialize() {
		const existing = normalizeValues(this.values);
		const editing = this.mode === "edit"
			? existing.providers.find((item) => item.id === this.providerID)
			: null;
		this.#existing = existing;
		this.step = this.mode === "add" ? 1 : 2;
		this.preset = this.mode === "edit" ? matchPreset(editing?.base_url) : null;
		this.provider = this.mode === "edit" && editing
			? { ...editing }
			: { id: "", label: "", base_url: "", api_key: "" };
		this.models = this.mode === "edit"
			? existing.models
				.filter((model) => model.provider_id === this.providerID)
				.map((model) => ({ ...model, key: nextRowKey() }))
			: [];
		this.dirty = false;
		this.#initialized = true;
	}

	firstUpdated() {
		this.#dialogEl = this.renderRoot.querySelector("dialog");
		this.#dialogEl?.showModal();
	}

	#markDirty() {
		this.dirty = true;
	}

	#updateProviderField(field, value) {
		this.provider = { ...this.provider, [field]: value };
		if (this.fieldErrors[field]) {
			const fieldErrors = { ...this.fieldErrors };
			delete fieldErrors[field];
			this.fieldErrors = fieldErrors;
		}
		if (field === "base_url" || field === "api_key") {
			this.probe = null;
			this.remote = null;
		}
		this.#markDirty();
	}

	#updateModel(model, patch) {
		this.models = this.models.map((item) => item === model ? { ...item, ...patch } : item);
		if (this.modelErrors[model.key]) {
			const modelErrors = { ...this.modelErrors };
			delete modelErrors[model.key];
			this.modelErrors = modelErrors;
		}
		this.#markDirty();
	}

	#baseURLError() {
		const baseURL = this.provider.base_url.trim();
		if (!baseURL) return tr("请填写 Base URL", "Enter a base URL.");
		try {
			const parsed = new URL(baseURL);
			if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return tr("请输入完整的 http(s) 地址", "Enter a complete HTTP or HTTPS URL.");
		} catch {
			return tr("请输入完整的 http(s) 地址", "Enter a complete HTTP or HTTPS URL.");
		}
		return "";
	}

	#validateDraft() {
		const fieldErrors = {};
		const modelErrors = {};
		const baseURLError = this.#baseURLError();
		if (baseURLError) fieldErrors.base_url = baseURLError;

		const seen = new Map();
		const otherModelIDs = new Set(
			(this.#existing?.models || [])
				.filter((model) => model.provider_id !== this.providerID)
				.map((model) => model.id),
		);
		for (const model of this.models) {
			const id = model.id.trim();
			if (!id && (model.label || model.context_window || model.max_tokens || model.thinking_effort || (model.thinking_efforts || []).length > 0 || model.vision)) {
				modelErrors[model.key] = tr("请填写模型 ID，或移除此行", "Enter a model ID or remove this row.");
				continue;
			}
			if (!id) continue;
			if (seen.has(id)) {
				modelErrors[model.key] = tr("模型 ID 重复", "Duplicate model ID");
				modelErrors[seen.get(id)] = tr("模型 ID 重复", "Duplicate model ID");
			} else {
				seen.set(id, model.key);
				if (otherModelIDs.has(id)) modelErrors[model.key] = tr("模型 ID 已被其他供应商使用", "Another provider already uses this model ID.");
			}
		}

		return {
			ok: Object.keys(fieldErrors).length === 0 && Object.keys(modelErrors).length === 0,
			fieldErrors,
			modelErrors,
		};
	}

	#close({ force = false } = {}) {
		if (!force && this.dirty && !window.confirm(tr("有未保存的修改，确定关闭？", "Discard unsaved changes and close?"))) return;
		this.#finish();
	}

	// 有些嵌入式浏览表面不派发 dialog close 事件，所以主动移除元素，
	// @close 只作为兜底。
	#finish() {
		this.#dialogEl?.close();
		this.remove();
	}

	#onCancel(event) {
		event.preventDefault();
		this.#close();
	}

	#onClose() {
		this.remove();
	}

	#onDialogClick(event) {
		if (event.target !== this.#dialogEl) return;
		const rect = this.#dialogEl.getBoundingClientRect();
		const outside = event.clientX < rect.left || event.clientX > rect.right
			|| event.clientY < rect.top || event.clientY > rect.bottom;
		if (outside) this.#close();
	}

	async #call(method, payload) {
		const api = this.bridge;
		if (!api) throw new Error("Lite Harness bridge is unavailable");
		return api.call("llm", method, payload);
	}

	#blankModel() {
		return {
			id: "",
			provider_id: "",
			label: "",
			context_window: 0,
			max_tokens: 0,
			thinking_effort: "",
			thinking_efforts: [],
			vision: false,
			key: nextRowKey(),
		};
	}

	#choosePreset(preset) {
		this.preset = preset;
		if (preset) {
			this.provider = {
				id: "",
				label: preset.name,
				base_url: preset.base_url,
				api_key: "",
			};
			this.models = preset.models.map((id) => ({
				id,
				provider_id: "",
				label: "",
				context_window: 0,
				max_tokens: 0,
				thinking_effort: "",
				thinking_efforts: [],
				vision: false,
				key: nextRowKey(),
			}));
		} else {
			this.provider = { id: "", label: "", base_url: "", api_key: "" };
			this.models = [];
		}
		// 换预设等于换了一份全新草稿，清掉上一轮的检查结果与错误。
		this.remote = null;
		this.probe = null;
		this.error = "";
		this.fieldErrors = {};
		this.modelErrors = {};
		this.#markDirty();
		this.step = 2;
	}

	#backToPresets() {
		this.presetQuery = "";
		this.step = 1;
	}

	#addModel() {
		this.models = [...this.models, this.#blankModel()];
		this.#markDirty();
	}

	#removeModel(model) {
		this.models = this.models.filter((item) => item !== model);
		this.#markDirty();
	}

	async #runProbe() {
		const baseURLError = this.#baseURLError();
		this.fieldErrors = { ...this.fieldErrors, base_url: baseURLError };
		if (baseURLError) {
			this.probe = null;
			return;
		}
		this.probing = true;
		this.probe = { kind: "probing", message: tr("正在检查连接…", "Checking connection…") };
		try {
			const result = await this.#call("probe", {
				base_url: this.provider.base_url,
				api_key: this.provider.api_key,
			});
			this.probe = {
				kind: result?.ok ? "ok" : result?.kind,
				message: probeText(result),
			};
		} catch (error) {
			this.probe = { kind: "network", message: describeError(error) };
		} finally {
			this.probing = false;
		}
	}

	async #fetchModels() {
		const baseURLError = this.#baseURLError();
		this.fieldErrors = { ...this.fieldErrors, base_url: baseURLError };
		if (baseURLError) {
			this.remote = null;
			return;
		}
		this.fetchingModels = true;
		this.remote = { kind: "note", text: tr("正在从端点拉取模型列表…", "Fetching models from the endpoint…") };
		try {
			const result = await this.#call("models.fetch", {
				base_url: this.provider.base_url,
				api_key: this.provider.api_key,
			});
			if (!result?.ok) {
				this.remote = { kind: "error", text: probeText(result) };
				return;
			}
			this.remote = {
				kind: "list",
				models: (result.models || []).map((model) => ({ ...model, checked: false })),
			};
		} catch (error) {
			this.remote = { kind: "error", text: describeError(error) };
		} finally {
			this.fetchingModels = false;
		}
	}

	#addSelectedRemote() {
		const existing = new Map(this.models.map((model) => [model.id, model]));
		const additions = [];
		const updates = new Map();
		for (const remote of this.remote?.models || []) {
			if (!remote.checked) continue;
			const model = existing.get(remote.id);
			if (model) {
				updates.set(model.id, { ...applyRemoteModel(model, remote), key: model.key });
				continue;
			}
			const addition = { ...modelFromRemote(remote, ""), key: nextRowKey() };
			existing.set(addition.id, addition);
			additions.push(addition);
		}
		if (updates.size > 0 || additions.length > 0) {
			this.models = this.models.map((model) => updates.get(model.id) || model).concat(additions);
			this.#markDirty();
		}
		// 保留远端列表并回显“已应用”，方便继续勾选剩余模型。
		this.remote = {
			...this.remote,
			models: (this.remote?.models || []).map((model) => ({ ...model, checked: false })),
		};
	}

	#save = async () => {
		this.error = "";
		const validation = this.#validateDraft();
		this.fieldErrors = validation.fieldErrors;
		this.modelErrors = validation.modelErrors;
		if (!validation.ok) {
			this.error = tr("请先修正标记的配置项", "Fix the highlighted fields first.");
			return;
		}
		const provider = this.provider;
		const models = this.models
			.filter((model) => model.id)
			.map((model) => ({
				id: model.id,
				provider_id: "",
				label: model.label,
				context_window: model.context_window,
				max_tokens: model.max_tokens,
				thinking_effort: model.thinking_effort,
				thinking_efforts: model.thinking_efforts,
				vision: model.vision,
			}));
		if (!models.length && !this.#existing?.models?.length) {
			this.error = tr("请先添加或拉取至少一个模型。", "Add or fetch at least one model before saving.");
			return;
		}
		if (this.mode === "add") {
			const taken = new Set((this.#existing?.providers || []).map((item) => item.id));
			provider.id = uniqueId(providerIdFromURL(provider.base_url), taken);
		}
		this.saving = true;
		try {
			await this.onSave?.({
				provider: {
					id: provider.id,
					label: provider.label,
					base_url: provider.base_url,
					api_key: provider.api_key,
				},
				models,
			});
			this.dirty = false;
			this.#finish();
		} catch (error) {
			this.error = describeError(error);
			this.saving = false;
		}
	};

	#renderPresetStep() {
		const presets = searchPresets(this.presetQuery);
		return html`
			<div class="provider-dialog-content preset-step">
				<div class="dialog-header">
					<h2 class="dialog-title">${tr("添加供应商", "Add provider")}</h2>
					<span class="step-tag active">${tr("第 1 步 / 共 2 步 · 选择预设", "Step 1 of 2 · Choose a preset")}</span>
					<button class="link" type="button" @click=${() => this.#close({ force: true })}>${tr("关闭", "Close")}</button>
				</div>
				<input
					type="search"
					placeholder=${tr("搜索预设（名称 / 端点）", "Search presets by name or endpoint")}
					aria-label=${tr("搜索预设", "Search presets")}
					.value=${this.presetQuery}
					@input=${(event) => { this.presetQuery = event.target.value; }}
				>
				<div class="preset-grid">
					${repeat(presets, (preset) => preset.id, (preset) => html`
						<button class="preset-card" type="button" @click=${() => this.#choosePreset(preset)}>
							<span class="preset-name">${preset.name}</span>
							<span class="preset-url">${preset.base_url}</span>
							${preset.notes ? html`<span class="preset-notes">${preset.notes}</span>` : null}
						</button>
					`)}
					<button class="preset-card custom" type="button" @click=${() => this.#choosePreset(null)}>
						<span class="preset-name">${tr("自定义供应商", "Custom provider")}</span>
						<span class="preset-url">${tr("手动填写 OpenAI-compatible 端点", "Enter an OpenAI-compatible endpoint manually")}</span>
					</button>
				</div>
			</div>
		`;
	}

	#renderModelRow(model, index) {
		const error = this.modelErrors[model.key];
		const providerEfforts = model.thinking_efforts || [];
		const effortOptions = [...new Set(providerEfforts.length > 0
			? [...providerEfforts, model.thinking_effort].filter(Boolean)
			: ["none", "minimal", "low", "medium", "high", "xhigh", "max"])];
		const effortListID = `thinking-effort-options-${model.key}`;
		return html`
			<div class="model-edit-card ${error ? "invalid" : ""}">
				<div class="model-edit-main">
					<span class="model-index">${index + 1}</span>
					<label class="model-field model-id-field">
						<span>${tr("模型 ID", "Model ID")}</span>
						<input
							type="text"
							.value=${model.id}
							placeholder=${tr("例如 deepseek-chat", "e.g. deepseek-chat")}
							aria-label=${`${tr("模型 ", "Model ")}${index + 1} ID`}
							aria-invalid=${error ? "true" : "false"}
							@input=${(event) => this.#updateModel(model, { id: event.target.value })}
						>
					</label>
					<label class="model-field">
						<span>${tr("显示名（可选）", "Display name (optional)")}</span>
						<input
							type="text"
							.value=${model.label}
							placeholder=${tr("例如 DeepSeek Chat", "e.g. DeepSeek Chat")}
							aria-label=${`${tr("模型 ", "Model ")}${index + 1}${tr(" 显示名", " display name")}`}
							@input=${(event) => this.#updateModel(model, { label: event.target.value })}
						>
					</label>
					<label class="model-field compact">
						<span>${tr("上下文窗口", "Context window")}</span>
						<input
							type="number"
							.value=${model.context_window || ""}
							min="0"
							placeholder="0"
							aria-label=${`${tr("模型 ", "Model ")}${index + 1}${tr(" 上下文窗口", " context window")}`}
							@input=${(event) => this.#updateModel(model, { context_window: Math.max(0, Math.floor(Number(event.target.value)) || 0) })}
						>
					</label>
					<label class="model-field compact">
						<span>${tr("最大输出", "Max output")}</span>
						<input
							type="number"
							.value=${model.max_tokens || ""}
							min="0"
							placeholder="0 = ${tr("不下发", "Omit")}"
							aria-label=${`${tr("模型 ", "Model ")}${index + 1}${tr(" 最大输出 tokens", " max output tokens")}`}
							@input=${(event) => this.#updateModel(model, { max_tokens: Math.max(0, Math.floor(Number(event.target.value)) || 0) })}
						>
					</label>
					<label class="model-field compact">
						<span>Thinking effort</span>
						<input
							type="text"
							.value=${model.thinking_effort || ""}
							list=${effortListID}
							placeholder=${tr("空 = 不下发", "Optional")}
							aria-label=${`${tr("模型 ", "Model ")}${index + 1} Thinking effort`}
							@input=${(event) => this.#updateModel(model, { thinking_effort: event.target.value.trim() })}
						>
					</label>
					<datalist id=${effortListID}>
						${effortOptions.map((value) => html`<option value=${value}></option>`)}
					</datalist>
					<button
						class="remove-model"
						type="button"
						title=${tr("移除此模型", "Remove this model")}
						aria-label=${`${tr("移除模型 ", "Remove model ")}${index + 1}`}
						@click=${() => this.#removeModel(model)}
					>×</button>
				</div>
				<div class="model-edit-options">
					<label class="vision-option">
						<input
							type="checkbox"
							.checked=${Boolean(model.vision)}
							aria-label=${`${tr("模型 ", "Model ")}${index + 1}${tr(" 图像输入", " image input")}`}
							@change=${(event) => this.#updateModel(model, { vision: event.target.checked })}
						>
						<span>${tr("支持图像输入", "Supports image input")}</span>
					</label>
				</div>
				${error ? html`<p class="field-error model-error" role="alert">${error}</p>` : null}
			</div>
		`;
	}

	#renderModels() {
		return html`
			<div class="models-editor">
				<div class="models-editor-title">
					<div class="models-heading">
						<strong>${tr("模型列表", "Model list")}</strong>
						<span>${this.models.length} ${tr("个模型", this.models.length === 1 ? "model" : "models")}</span>
					</div>
					<div class="actions">
						<button type="button" @click=${() => this.#addModel()}>${tr("+ 添加模型", "+ Add model")}</button>
						<button type="button" ?disabled=${this.fetchingModels} @click=${() => this.#fetchModels()}>
							${this.fetchingModels ? tr("拉取中…", "Fetching…") : tr("从端点拉取", "Fetch models")}
						</button>
					</div>
				</div>
				<p class="section-note">${tr("模型 ID 必填；显示名和能力参数可以稍后补充。", "Model ID is required. Display name and capabilities can be set later.")}</p>
				<div class="model-edit-list">
					${this.models.length === 0
						? html`
							<div class="empty-models">
								<strong>${tr("还没有模型", "No models yet")}</strong>
								<span>${tr("手动添加一个，或从端点拉取可用模型。", "Add a model manually or fetch available models from the endpoint.")}</span>
							</div>
						`
						: repeat(this.models, (model) => model.key, (model, index) => this.#renderModelRow(model, index))}
				</div>
				${this.#renderRemote()}
			</div>
		`;
	}

	#renderRemote() {
		const remote = this.remote;
		if (!remote) return null;
		if (remote.kind === "note") return html`<p class="remote-status note" aria-live="polite">${remote.text}</p>`;
		if (remote.kind === "error") return html`<p class="remote-status error" role="alert">${remote.text}</p>`;
		const models = remote.models || [];
		if (models.length === 0) return html`<p class="remote-status note">${tr("端点没有返回模型", "The endpoint returned no models.")}</p>`;
		const existing = new Set(this.models.map((model) => model.id));
		const selectedCount = models.filter((model) => model.checked).length;
		return html`
			<div class="remote-picker">
				<div class="remote-picker-header">
					<div>
						<strong>${tr("端点返回的模型", "Available models")}</strong>
						<span>${tr(`已选 ${selectedCount} 项`, `Selected: ${selectedCount}`)}</span>
					</div>
					<button class="link" type="button" @click=${() => { this.remote = null; }}>${tr("收起", "Collapse")}</button>
				</div>
				<div class="remote-list">
					${repeat(models, (model, index) => `${model.id}\u0000${index}`, (model) => {
						const already = existing.has(model.id);
						return html`
							<label class="remote-model-row ${already ? "already" : ""}">
								<input
									type="checkbox"
									aria-label=${`${already ? tr("更新", "Update ") : tr("添加", "Add ")}${tr("模型 ", "Model ")}${model.id}`}
									.checked=${model.checked}
									@change=${(event) => {
										this.remote = {
											...this.remote,
											models: this.remote.models.map((item) => item === model ? { ...item, checked: event.target.checked } : item),
										};
									}}
								>
								<span class="model-name">${model.id}</span>
								${already ? html`<span class="model-chips">${tr("已配置 · 可更新", "Configured · Update available")}</span>` : null}
								${remoteParameterText(model) ? html`<span class="model-chips">${remoteParameterText(model)}</span>` : null}
								${model.owned_by ? html`<span class="remote-model-owner">${model.owned_by}</span>` : null}
							</label>
						`;
					})}
				</div>
				<div class="remote-picker-footer">
					<span>${models.length} ${tr("个远端模型", models.length === 1 ? "remote model" : "remote models")}</span>
					<button class="primary" type="button" ?disabled=${selectedCount === 0} @click=${() => this.#addSelectedRemote()}>
						${tr("应用所选", "Apply selected")}${selectedCount ? tr(`（${selectedCount}）`, ` (${selectedCount})`) : ""}
					</button>
				</div>
			</div>
		`;
	}

	#renderFormStep() {
		const provider = this.provider;
		return html`
			<div class="provider-dialog-content form-step">
				<div class="dialog-header">
					<h2 class="dialog-title">${this.mode === "add" ? tr("添加供应商", "Add provider") : tr("编辑供应商", "Edit provider")}</h2>
					<span class="step-tag active">${tr("第 2 步 / 共 2 步 · 填写配置", "Step 2 of 2 · Configure provider")}</span>
					<button class="link" type="button" @click=${() => this.#close()}>${tr("关闭", "Close")}</button>
				</div>
				${this.preset ? html`
					<div class="preset-bar">
						<div>
							<span>${tr("当前预设", "Preset")}</span>
							<strong>${this.preset.name}</strong>
						</div>
						<span class="preset-url">${this.preset.base_url}</span>
						${this.mode === "add"
							? html`<button class="link" type="button" @click=${() => this.#backToPresets()}>${tr("更改", "Change")}</button>`
							: null}
					</div>
				` : null}

				<section class="form-section">
					<div class="section-heading">
						<div>
							<h3>${tr("连接信息", "Connection")}</h3>
							<p>${tr("填写 OpenAI-compatible 端点；本地端点可以不填 API Key。", "Enter an OpenAI-compatible endpoint. Local endpoints may not require an API key.")}</p>
						</div>
						<button type="button" ?disabled=${this.probing} @click=${() => this.#runProbe()}>
							${this.probing ? tr("检查中…", "Checking…") : tr("连通检查", "Test connection")}
						</button>
					</div>
					<div class="form-grid">
						<div class="form-field">
							<label class="form-label" for="provider-label">${tr("显示名", "Display name")}</label>
							<input
								id="provider-label"
								type="text"
								.value=${provider.label}
								placeholder=${tr("例如 DeepSeek", "e.g. DeepSeek")}
								@input=${(event) => this.#updateProviderField("label", event.target.value)}
							>
						</div>
						<div class="form-field">
							<label class="form-label" for="provider-base-url">Base URL <em>${tr("必填", "Required")}</em></label>
							<input
								id="provider-base-url"
								type="url"
								.value=${provider.base_url}
								placeholder="https://api.deepseek.com/v1"
								aria-invalid=${this.fieldErrors.base_url ? "true" : "false"}
								@input=${(event) => this.#updateProviderField("base_url", event.target.value)}
							>
							${this.fieldErrors.base_url
								? html`<span class="field-error" role="alert">${this.fieldErrors.base_url}</span>`
								: html`<span class="field-note">${tr("需包含 http:// 或 https://。", "Include http:// or https://.")}</span>`}
						</div>
						<div class="form-field span-2">
							<label class="form-label" for="provider-api-key">API Key</label>
							<span class="input-with-action">
								<input
									id="provider-api-key"
									type=${this.apiKeyVisible ? "text" : "password"}
									.value=${provider.api_key}
									placeholder=${tr("sk-…（本地端点可留空）", "sk-… (optional for local endpoints)")}
									autocomplete="off"
									spellcheck="false"
									@input=${(event) => this.#updateProviderField("api_key", event.target.value)}
								>
								<button
									type="button"
									class="input-action"
									aria-label=${this.apiKeyVisible ? tr("隐藏 API Key", "Hide API key") : tr("显示 API Key", "Show API key")}
									aria-pressed=${this.apiKeyVisible ? "true" : "false"}
									@click=${() => { this.apiKeyVisible = !this.apiKeyVisible; }}
								>${this.apiKeyVisible ? tr("隐藏", "Hide") : tr("显示", "Show")}</button>
							</span>
						</div>
					</div>
					<div class="connection-row">
						<span>${tr("连接状态", "Connection status")}</span>
						<span class="probe-status ${this.probe?.kind || "idle"}" aria-live="polite">
							${this.probe?.message || tr("尚未检查", "Not checked")}
						</span>
					</div>
				</section>

				<section class="form-section models-section">
					<div class="section-heading">
						<div>
							<h3>${tr("模型配置", "Models")}</h3>
							<p>${this.#existing?.default_model
						? tr("保存后可将其中一个模型设为默认模型。", "After saving, you can set a default model.")
						: tr("首个模型将成为默认模型。", "The first model will become the default.")}</p>
						</div>
					</div>
					${this.#renderModels()}
				</section>

				<div class="dialog-footer form-footer">
					<span class="form-error" ?hidden=${!this.error} role="alert">${this.error}</span>
					<span class="spacer"></span>
					<button type="button" ?disabled=${this.saving} @click=${() => this.#close()}>${tr("取消", "Cancel")}</button>
					<button class="primary" type="button" ?disabled=${this.saving || this.probing || this.fetchingModels} @click=${() => this.#save()}>
						${this.saving ? tr("保存中…", "Saving…") : this.mode === "add" ? tr("保存供应商", "Save provider") : tr("保存修改", "Save changes")}
					</button>
				</div>
			</div>
		`;
	}

	render() {
		return html`
			<dialog
				class="dialog llm-provider-dialog"
				@cancel=${(event) => this.#onCancel(event)}
				@click=${(event) => this.#onDialogClick(event)}
				@close=${() => this.#onClose()}
			>
				<div class="dialog-body provider-dialog-body">
					${this.step === 1 ? this.#renderPresetStep() : this.#renderFormStep()}
				</div>
			</dialog>
		`;
	}
}

// openProviderEditor 返回已挂到 body 的编辑器元素；表单关闭后元素自行移除。
export function openProviderEditor({ mode = "add", values, providerID = "", onSave }) {
	const existing = normalizeValues(values);
	if (mode === "edit" && !existing.providers.some((item) => item.id === providerID)) {
		throw new Error("provider not found: " + providerID);
	}
	const element = document.createElement("llm-provider-editor");
	element.mode = mode;
	element.values = existing;
	element.providerID = providerID;
	element.onSave = onSave;
	document.body.append(element);
	return element;
}

if (!customElements.get("llm-provider-editor")) {
	customElements.define("llm-provider-editor", LlmProviderEditor);
}
