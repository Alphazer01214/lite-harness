import { el } from "./dom.js";
import { matchPreset, searchPresets } from "./presets.js";
import { normalizeValues, providerIdFromURL, uniqueId } from "./state.js";
import { DIALOG_CSS } from "./styles.js";

const bridge = () => {
	const api = globalThis.LiteAgent;
	if (!api) throw new Error("LiteAgent bridge is unavailable");
	return api;
};

// openProviderEditor 打开添加/编辑供应商的全屏 dialog。
// mode "add" 先选预设再填表单；"edit" 直接进表单。onSave(provider, models) 返回
// Promise，成功后关闭；失败保留表单并显示错误。
export function openProviderEditor({ mode = "add", values, providerID = "", onSave }) {
	const existing = normalizeValues(values);
	const editing = mode === "edit" ? existing.providers.find((item) => item.id === providerID) : null;
	if (mode === "edit" && !editing) throw new Error("provider not found: " + providerID);

	const state = {
		step: mode === "add" ? 1 : 2,
		preset: mode === "edit" ? matchPreset(editing.base_url) : null,
		provider: mode === "edit" ? { ...editing } : { id: "", label: "", base_url: "", api_key: "" },
		models: mode === "edit"
			? existing.models.filter((model) => model.provider_id === providerID).map((model) => ({ ...model }))
			: [],
		dirty: false,
	};

	const dialog = el("dialog", { class: "llm-provider-dialog" });
	const style = el("style", { text: DIALOG_CSS });
	const body = el("div", { class: "dialog-body" });
	dialog.append(style, body);
	document.body.append(dialog);
	dialog.showModal();

	function markDirty() {
		state.dirty = true;
	}

	function close({ force = false } = {}) {
		if (!force && state.dirty && !window.confirm("有未保存的修改，确定关闭？")) return;
		dialog.close();
	}

	dialog.addEventListener("close", () => dialog.remove());
	dialog.addEventListener("cancel", (event) => {
		event.preventDefault();
		close();
	});
	dialog.addEventListener("click", (event) => {
		if (event.target !== dialog) return;
		const rect = dialog.getBoundingClientRect();
		const outside = event.clientX < rect.left || event.clientX > rect.right
			|| event.clientY < rect.top || event.clientY > rect.bottom;
		if (outside) close();
	});

	function render() {
		body.replaceChildren();
		if (state.step === 1) renderPresetStep();
		else renderFormStep();
	}

	function renderPresetStep() {
		const searchInput = el("input", {
			type: "search",
			placeholder: "搜索预设（名称 / 端点）",
			"aria-label": "搜索预设",
			oninput: () => grid.replaceChildren(...presetCards(searchInput.value)),
		});
		const grid = el("div", { class: "preset-grid" });
		grid.replaceChildren(...presetCards(""));

		body.append(
			el("div", { class: "dialog-header" },
				el("h2", { class: "dialog-title", text: "添加供应商" }),
				el("span", { class: "step-tag", text: "第 1 步 · 选择预设" }),
				el("button", { class: "link", type: "button", text: "关闭", onclick: () => close({ force: true }) })),
			el("p", { class: "section-note", text: "预设会自动填入 Base URL；也可以直接选择「自定义供应商」手填。" }),
			searchInput,
			grid,
		);
	}

	function presetCards(query) {
		const cards = searchPresets(query).map((preset) => el("button", {
			class: "preset-card",
			type: "button",
			onclick: () => {
				state.preset = preset;
				state.provider = {
					id: "",
					label: preset.name,
					base_url: preset.base_url,
					api_key: "",
				};
				state.models = preset.models.map((id) => ({
					id, provider_id: "", label: "", context_window: 0, max_tokens: 0, vision: false,
				}));
				markDirty();
				state.step = 2;
				render();
			},
		},
			el("span", { class: "preset-name", text: preset.name }),
			el("span", { class: "preset-url", text: preset.base_url }),
			preset.notes ? el("span", { class: "preset-notes", text: preset.notes }) : null,
		));
		cards.push(el("button", {
			class: "preset-card custom",
			type: "button",
			onclick: () => {
				state.preset = null;
				state.provider = { id: "", label: "", base_url: "", api_key: "" };
				state.models = [];
				markDirty();
				state.step = 2;
				render();
			},
		},
			el("span", { class: "preset-name", text: "自定义供应商" }),
			el("span", { class: "preset-url", text: "手动填写 OpenAI-compatible 端点" }),
		));
		return cards;
	}

	function renderFormStep() {
		const provider = state.provider;
		const errorLine = el("span", { class: "field-error", text: "" });
		const probeLine = el("span", { class: "probe-status", text: "", hidden: true });
		const presetBar = state.preset
			? el("div", { class: "preset-bar" },
				el("span", {}, "预设：", el("strong", { text: state.preset.name })),
				el("span", { class: "preset-url", text: state.preset.base_url }),
				mode === "add"
					? el("button", { class: "link", type: "button", text: "更改", onclick: () => { state.step = 1; render(); } })
					: null)
			: null;

		const nameInput = el("input", {
			type: "text", value: provider.label, placeholder: "显示名，如 DeepSeek",
			oninput: (event) => { provider.label = event.target.value; markDirty(); },
		});
		const urlInput = el("input", {
			type: "text", value: provider.base_url, placeholder: "https://api.deepseek.com/v1",
			oninput: (event) => { provider.base_url = event.target.value.trim(); markDirty(); },
		});
		const keyInput = el("input", {
			type: "text", value: provider.api_key, placeholder: "API Key（明文保存，仅本地 config.json）",
			attrs: { spellcheck: "false" },
			oninput: (event) => { provider.api_key = event.target.value; markDirty(); },
		});

		const probeButton = el("button", {
			type: "button",
			text: "连通检查",
			onclick: async () => {
				if (!provider.base_url) {
					showProbe("probing", "请先填写 Base URL");
					return;
				}
				probeButton.disabled = true;
				showProbe("probing", "检查中…（不发真实模型请求）");
				try {
					const result = await bridge().call("llm", "probe", {
						base_url: provider.base_url,
						api_key: provider.api_key,
					});
					showProbe(result.ok ? "ok" : result.kind, result.message || (result.ok ? "端点可达" : "检查失败"));
				} catch (error) {
					showProbe("network", error instanceof Error ? error.message : String(error));
				} finally {
					probeButton.disabled = false;
				}
			},
		});

		function showProbe(kind, message) {
			probeLine.hidden = false;
			probeLine.className = `probe-status ${kind}`;
			probeLine.textContent = message;
		}

		const modelsTitle = el("div", { class: "models-editor-title" },
			el("strong", { text: "模型" }),
			el("span", { text: `${state.models.length} 个` }),
			el("span", { class: "actions" },
				el("button", { class: "link", type: "button", text: "添加模型", onclick: () => { state.models.push(blankModel()); markDirty(); renderRows(); } }),
				el("button", { class: "link", type: "button", text: "拉取模型", onclick: fetchModels }),
			));

		const rowsHost = el("div");
		const remoteHost = el("div");

		async function fetchModels() {
			if (!provider.base_url) {
				remoteHost.replaceChildren(el("p", { class: "field-error", text: "请先填写 Base URL" }));
				return;
			}
			remoteHost.replaceChildren(el("p", { class: "section-note", text: "正在从端点拉取模型列表…" }));
			try {
				const result = await bridge().call("llm", "models.fetch", {
					base_url: provider.base_url,
					api_key: provider.api_key,
				});
				if (!result.ok) {
					remoteHost.replaceChildren(el("p", { class: "field-error", text: result.message || "拉取失败" }));
					return;
				}
				renderRemoteList(result.models || []);
			} catch (error) {
				remoteHost.replaceChildren(el("p", { class: "field-error", text: error instanceof Error ? error.message : String(error) }));
			}
		}

		function renderRemoteList(models) {
			if (models.length === 0) {
				remoteHost.replaceChildren(el("p", { class: "section-note", text: "端点没有返回模型" }));
				return;
			}
			const existing = new Set(state.models.map((model) => model.id));
			const checkboxes = models.map((remote) => {
				const already = existing.has(remote.id);
				const box = el("input", {
					type: "checkbox",
					attrs: { "aria-label": `添加模型 ${remote.id}` },
				});
				box.checked = false;
				if (already) box.disabled = true;
				return el("label", { class: "remote-model-row" },
					box,
					el("span", { class: "model-name", text: remote.id }),
					already ? el("span", { class: "model-chips", text: "已添加" }) : null,
					remote.owned_by ? el("span", { class: "remote-model-owner", text: remote.owned_by }) : null,
				);
			});
			remoteHost.replaceChildren(
				el("div", { class: "remote-list" }, ...checkboxes),
				el("div", { class: "models-editor-title" },
					el("span", { text: `${models.length} 个远端模型` }),
					el("span", { class: "actions" },
						el("button", {
							class: "link", type: "button", text: "添加所选",
							onclick: () => {
								checkboxes.forEach((row, index) => {
									const box = row.querySelector("input[type=checkbox]");
									if (box?.checked && !existing.has(models[index].id)) {
										state.models.push({
											id: models[index].id,
											provider_id: "",
											label: "",
											context_window: 0,
											max_tokens: 0,
											vision: false,
										});
										existing.add(models[index].id);
									}
								});
								markDirty();
								render();
							},
						}),
						el("button", { class: "link", type: "button", text: "收起", onclick: () => remoteHost.replaceChildren() })),
				),
			);
		}

		function blankModel() {
			return { id: "", provider_id: "", label: "", context_window: 0, max_tokens: 0, vision: false };
		}

		function renderRows() {
			rowsHost.replaceChildren();
			if (state.models.length === 0) {
				rowsHost.append(el("p", { class: "section-note", text: "暂无模型。手动添加，或用「拉取模型」从端点获取。" }));
				return;
			}
			state.models.forEach((model, index) => {
				const idInput = el("input", {
					type: "text", value: model.id, placeholder: "模型 ID（必填）",
					attrs: { "aria-label": `模型 ${index + 1} ID` },
					oninput: (event) => { model.id = event.target.value.trim(); markDirty(); },
				});
				const labelInput = el("input", {
					type: "text", value: model.label, placeholder: "显示名",
					attrs: { "aria-label": `模型 ${index + 1} 显示名` },
					oninput: (event) => { model.label = event.target.value; markDirty(); },
				});
				const contextInput = el("input", {
					type: "number", value: model.context_window || "", min: "0", placeholder: "上下文",
					attrs: { "aria-label": `模型 ${index + 1} 上下文窗口` },
					oninput: (event) => { model.context_window = Math.floor(Number(event.target.value)) || 0; markDirty(); },
				});
				const maxTokensInput = el("input", {
					type: "number", value: model.max_tokens || "", min: "0", placeholder: "0 = 不下发",
					attrs: { "aria-label": `模型 ${index + 1} 最大输出 tokens` },
					oninput: (event) => { model.max_tokens = Math.floor(Number(event.target.value)) || 0; markDirty(); },
				});
				const visionBox = el("input", {
					type: "checkbox",
					attrs: { "aria-label": `模型 ${index + 1} 图像输入`, title: "图像输入" },
				});
				visionBox.checked = Boolean(model.vision);
				visionBox.addEventListener("change", () => { model.vision = visionBox.checked; markDirty(); });
				rowsHost.append(el("div", { class: "model-edit-row" },
					idInput, labelInput, contextInput, maxTokensInput, visionBox,
					el("button", {
						class: "link danger", type: "button", text: "移除",
						onclick: () => { state.models.splice(index, 1); markDirty(); render(); },
					})));
			});
		}

		renderRows();

		const saveButton = el("button", {
			class: "primary",
			type: "button",
			text: mode === "add" ? "保存供应商" : "保存修改",
			onclick: async () => {
				errorLine.textContent = "";
				if (!provider.base_url) {
					errorLine.textContent = "Base URL 不能为空";
					return;
				}
				if (state.models.some((model) => !model.id && (model.label || model.context_window || model.max_tokens || model.vision))) {
					errorLine.textContent = "有模型行缺少模型 ID，请填写或移除";
					return;
				}
				const models = state.models
					.filter((model) => model.id)
					.map((model) => ({ ...model, provider_id: "" }));
				if (mode === "add") {
					const taken = new Set(existing.providers.map((item) => item.id));
					provider.id = uniqueId(providerIdFromURL(provider.base_url), taken);
				}
				if (state.models.length > 0 && new Set(models.map((model) => model.id)).size !== models.length) {
					errorLine.textContent = "模型 ID 重复";
					return;
				}
				saveButton.disabled = true;
				try {
					await onSave({ provider: { ...provider }, models });
					state.dirty = false;
					dialog.close();
				} catch (error) {
					errorLine.textContent = error instanceof Error ? error.message : String(error);
					saveButton.disabled = false;
				}
			},
		});

		body.append(...[
			el("div", { class: "dialog-header" },
				el("h2", { class: "dialog-title", text: mode === "add" ? "添加供应商" : "编辑供应商" }),
				el("span", { class: "step-tag", text: "第 2 步 · 填写配置" }),
				el("button", { class: "link", type: "button", text: "关闭", onclick: () => close() })),
			presetBar,
			el("div", { class: "form-grid" },
				el("div", { class: "form-field" }, el("span", { text: "显示名" }), nameInput),
				el("div", { class: "form-field" }, el("span", { text: "Base URL" }), urlInput),
				el("div", { class: "form-field span-2" },
					el("span", { text: "API Key" }),
					keyInput,
					el("span", { class: "section-note", text: "明文保存在本机 config.json（0600 权限）；连通检查只探测端点可达与鉴权，不发真实模型请求。" })),
			),
			el("div", { class: "form-field span-2", style: "flex-direction: row; align-items: center; gap: 8px;" }, probeButton, probeLine),
			el("div", { class: "models-editor" },
				modelsTitle,
				rowsHost,
				remoteHost),
			el("div", { class: "dialog-footer" },
				errorLine,
				el("span", { class: "spacer" }),
				el("button", { type: "button", text: "取消", onclick: () => close() }),
				saveButton),
		].filter(Boolean));
	}

	render();
	return dialog;
}
