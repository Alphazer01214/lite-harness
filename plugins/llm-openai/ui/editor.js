// 添加/编辑供应商的全屏 dialog。mode "add" 先选预设再填表单；"edit" 直接进表单。
// onSave({ provider, models }) 返回 Promise，成功后关闭；失败保留表单并显示错误。
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat } from "/platform/ui/lit.js";
import { matchPreset, searchPresets } from "./presets.js";
import { normalizeValues, providerIdFromURL, uniqueId } from "./state.js";
import { DIALOG_STYLES } from "./styles.js";

function describeError(error) {
	return error instanceof Error ? error.message : String(error);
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
		saving: { state: true },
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
		this.saving = false;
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

	#close({ force = false } = {}) {
		if (!force && this.dirty && !window.confirm("有未保存的修改，确定关闭？")) return;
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
		if (!this.provider.base_url) {
			this.probe = { kind: "probing", message: "请先填写 Base URL" };
			return;
		}
		this.probing = true;
		this.probe = { kind: "probing", message: "检查中…（不发真实模型请求）" };
		try {
			const result = await this.#call("probe", {
				base_url: this.provider.base_url,
				api_key: this.provider.api_key,
			});
			this.probe = {
				kind: result?.ok ? "ok" : result?.kind,
				message: result?.message || (result?.ok ? "端点可达" : "检查失败"),
			};
		} catch (error) {
			this.probe = { kind: "network", message: describeError(error) };
		} finally {
			this.probing = false;
		}
	}

	async #fetchModels() {
		if (!this.provider.base_url) {
			this.remote = { kind: "error", text: "请先填写 Base URL" };
			return;
		}
		this.remote = { kind: "note", text: "正在从端点拉取模型列表…" };
		try {
			const result = await this.#call("models.fetch", {
				base_url: this.provider.base_url,
				api_key: this.provider.api_key,
			});
			if (!result?.ok) {
				this.remote = { kind: "error", text: result?.message || "拉取失败" };
				return;
			}
			this.remote = {
				kind: "list",
				models: (result.models || []).map((model) => ({ ...model, checked: false })),
			};
		} catch (error) {
			this.remote = { kind: "error", text: describeError(error) };
		}
	}

	#addSelectedRemote() {
		const existing = new Set(this.models.map((model) => model.id));
		const additions = [];
		for (const remote of this.remote?.models || []) {
			if (!remote.checked || existing.has(remote.id)) continue;
			existing.add(remote.id);
			additions.push({
				id: remote.id,
				provider_id: "",
				label: "",
				context_window: 0,
				max_tokens: 0,
				vision: false,
				key: nextRowKey(),
			});
		}
		if (additions.length > 0) this.models = [...this.models, ...additions];
		this.#markDirty();
		// 旧实现只重建表单，远端列表随之消失；这里保持一致。
		this.remote = null;
	}

	#save = async () => {
		this.error = "";
		const provider = this.provider;
		if (!provider.base_url) {
			this.error = "Base URL 不能为空";
			return;
		}
		if (this.models.some((model) => !model.id && (model.label || model.context_window || model.max_tokens || model.vision))) {
			this.error = "有模型行缺少模型 ID，请填写或移除";
			return;
		}
		const models = this.models
			.filter((model) => model.id)
			.map((model) => ({
				id: model.id,
				provider_id: "",
				label: model.label,
				context_window: model.context_window,
				max_tokens: model.max_tokens,
				vision: model.vision,
			}));
		if (this.mode === "add") {
			const taken = new Set((this.#existing?.providers || []).map((item) => item.id));
			provider.id = uniqueId(providerIdFromURL(provider.base_url), taken);
		}
		if (this.models.length > 0 && new Set(models.map((model) => model.id)).size !== models.length) {
			this.error = "模型 ID 重复";
			return;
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
			<div class="dialog-header">
				<h2 class="dialog-title">添加供应商</h2>
				<span class="step-tag">第 1 步 · 选择预设</span>
				<button class="link" type="button" @click=${() => this.#close({ force: true })}>关闭</button>
			</div>
			<p class="section-note">预设会自动填入 Base URL；也可以直接选择「自定义供应商」手填。</p>
			<input
				type="search"
				placeholder="搜索预设（名称 / 端点）"
				aria-label="搜索预设"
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
					<span class="preset-name">自定义供应商</span>
					<span class="preset-url">手动填写 OpenAI-compatible 端点</span>
				</button>
			</div>
		`;
	}

	#renderModelRow(model, index) {
		return html`
			<div class="model-edit-row">
				<input
					type="text"
					.value=${model.id}
					placeholder="模型 ID（必填）"
					aria-label=${`模型 ${index + 1} ID`}
					@input=${(event) => { model.id = event.target.value.trim(); this.#markDirty(); }}
				>
				<input
					type="text"
					.value=${model.label}
					placeholder="显示名"
					aria-label=${`模型 ${index + 1} 显示名`}
					@input=${(event) => { model.label = event.target.value; this.#markDirty(); }}
				>
				<input
					type="number"
					.value=${model.context_window || ""}
					min="0"
					placeholder="上下文"
					aria-label=${`模型 ${index + 1} 上下文窗口`}
					@input=${(event) => { model.context_window = Math.floor(Number(event.target.value)) || 0; this.#markDirty(); }}
				>
				<input
					type="number"
					.value=${model.max_tokens || ""}
					min="0"
					placeholder="0 = 不下发"
					aria-label=${`模型 ${index + 1} 最大输出 tokens`}
					@input=${(event) => { model.max_tokens = Math.floor(Number(event.target.value)) || 0; this.#markDirty(); }}
				>
				<input
					type="checkbox"
					.checked=${Boolean(model.vision)}
					aria-label=${`模型 ${index + 1} 图像输入`}
					title="图像输入"
					@change=${(event) => { model.vision = event.target.checked; this.#markDirty(); }}
				>
				<button class="link danger" type="button" @click=${() => this.#removeModel(model)}>移除</button>
			</div>
		`;
	}

	#renderModels() {
		return html`
			<div class="models-editor-title">
				<strong>模型</strong>
				<span>${this.models.length} 个</span>
				<span class="actions">
					<button class="link" type="button" @click=${() => this.#addModel()}>添加模型</button>
					<button class="link" type="button" @click=${() => this.#fetchModels()}>拉取模型</button>
				</span>
			</div>
			<div>
				${this.models.length === 0
					? html`<p class="section-note">暂无模型。手动添加，或用「拉取模型」从端点获取。</p>`
					: repeat(this.models, (model) => model.key, (model, index) => this.#renderModelRow(model, index))}
			</div>
			<div>${this.#renderRemote()}</div>
		`;
	}

	#renderRemote() {
		const remote = this.remote;
		if (!remote) return null;
		if (remote.kind === "note") return html`<p class="section-note">${remote.text}</p>`;
		if (remote.kind === "error") return html`<p class="field-error">${remote.text}</p>`;
		const models = remote.models || [];
		if (models.length === 0) return html`<p class="section-note">端点没有返回模型</p>`;
		const existing = new Set(this.models.map((model) => model.id));
		return html`
			<div class="remote-list">
				${repeat(models, (model, index) => `${model.id}\u0000${index}`, (model) => {
					const already = existing.has(model.id);
					return html`
						<label class="remote-model-row">
							<input
								type="checkbox"
								aria-label=${`添加模型 ${model.id}`}
								.checked=${model.checked}
								?disabled=${already}
								@change=${(event) => { model.checked = event.target.checked; }}
							>
							<span class="model-name">${model.id}</span>
							${already ? html`<span class="model-chips">已添加</span>` : null}
							${model.owned_by ? html`<span class="remote-model-owner">${model.owned_by}</span>` : null}
						</label>
					`;
				})}
			</div>
			<div class="models-editor-title">
				<span>${models.length} 个远端模型</span>
				<span class="actions">
					<button class="link" type="button" @click=${() => this.#addSelectedRemote()}>添加所选</button>
					<button class="link" type="button" @click=${() => { this.remote = null; }}>收起</button>
				</span>
			</div>
		`;
	}

	#renderFormStep() {
		const provider = this.provider;
		return html`
			<div class="dialog-header">
				<h2 class="dialog-title">${this.mode === "add" ? "添加供应商" : "编辑供应商"}</h2>
				<span class="step-tag">第 2 步 · 填写配置</span>
				<button class="link" type="button" @click=${() => this.#close()}>关闭</button>
			</div>
			${this.preset ? html`
				<div class="preset-bar">
					<span>预设：<strong>${this.preset.name}</strong></span>
					<span class="preset-url">${this.preset.base_url}</span>
					${this.mode === "add"
						? html`<button class="link" type="button" @click=${() => this.#backToPresets()}>更改</button>`
						: null}
				</div>
			` : null}
			<div class="form-grid">
				<div class="form-field">
					<span>显示名</span>
					<input
						type="text"
						.value=${provider.label}
						placeholder="显示名，如 DeepSeek"
						@input=${(event) => { provider.label = event.target.value; this.#markDirty(); }}
					>
				</div>
				<div class="form-field">
					<span>Base URL</span>
					<input
						type="text"
						.value=${provider.base_url}
						placeholder="https://api.deepseek.com/v1"
						@input=${(event) => { provider.base_url = event.target.value.trim(); this.#markDirty(); }}
					>
				</div>
				<div class="form-field span-2">
					<span>API Key</span>
					<input
						type="text"
						.value=${provider.api_key}
						placeholder="API Key（明文保存，仅本地 config.json）"
						spellcheck="false"
						@input=${(event) => { provider.api_key = event.target.value; this.#markDirty(); }}
					>
					<span class="section-note">明文保存在本机 config.json（0600 权限）；连通检查只探测端点可达与鉴权，不发真实模型请求。</span>
				</div>
			</div>
			<div class="form-field span-2" style="flex-direction: row; align-items: center; gap: 8px;">
				<button type="button" ?disabled=${this.probing} @click=${() => this.#runProbe()}>连通检查</button>
				<span class="probe-status ${this.probe?.kind || ""}" ?hidden=${!this.probe}>${this.probe?.message || ""}</span>
			</div>
			<div class="models-editor">${this.#renderModels()}</div>
			<div class="dialog-footer">
				<span class="field-error">${this.error}</span>
				<span class="spacer"></span>
				<button type="button" @click=${() => this.#close()}>取消</button>
				<button class="primary" type="button" ?disabled=${this.saving} @click=${() => this.#save()}>
					${this.mode === "add" ? "保存供应商" : "保存修改"}
				</button>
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
				<div class="dialog-body">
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
