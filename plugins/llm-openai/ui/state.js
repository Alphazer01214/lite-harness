import { tr } from "./i18n.js";
// settings.values 的纯函数变换。面板与编辑器共享同一内存模型：
// { providers, models, default_model, request_timeout_ms, stream_idle_timeout_ms, max_concurrent_requests, max_response_bytes }。
// 模型额外保存 thinking_effort 与供应商返回的 thinking_efforts 选项。

export function normalizeValues(payload) {
	const values = payload?.values && typeof payload.values === "object" ? payload.values : payload || {};
	const providers = (Array.isArray(values.providers) ? values.providers : [])
		.filter((item) => item && typeof item === "object")
		.map((item) => ({
			id: String(item.id ?? "").trim(),
			label: String(item.label ?? ""),
			base_url: String(item.base_url ?? "").trim(),
			api_key: String(item.api_key ?? ""),
		}))
		.filter((item) => item.id);
	const models = (Array.isArray(values.models) ? values.models : [])
		.filter((item) => item && typeof item === "object")
		.map((item) => ({
			id: String(item.id ?? "").trim(),
			provider_id: String(item.provider_id ?? "").trim(),
			label: String(item.label ?? ""),
			context_window: Number(item.context_window) > 0 ? Math.floor(Number(item.context_window)) : 0,
			max_tokens: Number(item.max_tokens) > 0 ? Math.floor(Number(item.max_tokens)) : 0,
			thinking_effort: String(item.thinking_effort ?? "").trim(),
			thinking_efforts: normalizeStringList(item.thinking_efforts),
			vision: Boolean(item.vision),
		}))
		.filter((item) => item.id);
	return {
		providers,
		models,
		default_model: String(values.default_model ?? ""),
		request_timeout_ms: positive(values.request_timeout_ms, 1500000),
		stream_idle_timeout_ms: positive(values.stream_idle_timeout_ms, 120000),
		max_concurrent_requests: positive(values.max_concurrent_requests, 16),
		max_response_bytes: positive(values.max_response_bytes, 4194304),
	};
}

function positive(value, fallback) {
	const number = Math.floor(Number(value));
	return Number.isFinite(number) && number > 0 ? number : fallback;
}

function normalizeStringList(value) {
	const values = Array.isArray(value)
		? value
		: String(value ?? "").split(/[\s,]+/);
	const seen = new Set();
	const out = [];
	for (const raw of values) {
		const item = String(raw ?? "").trim();
		if (!item || seen.has(item)) continue;
		seen.add(item);
		out.push(item);
	}
	return out;
}

// modelFromRemote 把供应商返回的模型参数预填为本地模型；字段缺失时保持默认值。
export function modelFromRemote(remote, providerID = "") {
	return applyRemoteModel({
		id: "",
		provider_id: providerID,
		label: "",
		context_window: 0,
		max_tokens: 0,
		thinking_effort: "",
		thinking_efforts: [],
		vision: false,
	}, remote);
}

// applyRemoteModel 显式应用一次拉取结果。已配置模型只更新供应商返回的字段，
// 未返回的上下文/输出上限与手工设置保留，避免覆盖用户调整。
export function applyRemoteModel(model, remote) {
	const source = remote && typeof remote === "object" ? remote : {};
	const next = {
		...model,
		id: String(source.id ?? model.id ?? "").trim(),
		thinking_efforts: normalizeStringList(source.thinking_efforts ?? model.thinking_efforts),
	};
	if (source.label && !next.label) next.label = String(source.label).trim();
	if (Number(source.context_window) > 0) next.context_window = Math.floor(Number(source.context_window));
	if (Number(source.max_tokens) > 0) next.max_tokens = Math.floor(Number(source.max_tokens));
	if (Object.hasOwn(source, "vision")) next.vision = Boolean(source.vision);
	if (String(source.thinking_effort ?? "").trim()) next.thinking_effort = String(source.thinking_effort).trim();
	return next;
}

// 与 Go 端 providerIDFromURL 同规则：取 URL host 作为 provider id。
export function providerIdFromURL(baseUrl) {
	try {
		const host = new URL(String(baseUrl || "")).host.toLowerCase();
		return host || "provider";
	} catch {
		return "provider";
	}
}

export function uniqueId(base, taken) {
	const clean = String(base || "provider").trim() || "provider";
	if (!taken.has(clean)) return clean;
	for (let index = 2; ; index += 1) {
		const candidate = `${clean}-${index}`;
		if (!taken.has(candidate)) return candidate;
	}
}

export function modelsOfProvider(values, providerId) {
	return values.models.filter((model) => model.provider_id === providerId);
}

export function providerOfModel(values, modelId) {
	const model = values.models.find((item) => item.id === modelId);
	if (!model) return null;
	return values.providers.find((provider) => provider.id === model.provider_id) || null;
}

export function ownsDefaultModel(values, providerId) {
	return modelsOfProvider(values, providerId).some((model) => model.id === values.default_model);
}

// A valid catalog always needs a default. The first provider has no
// previous selection to preserve.
export function addProvider(values, provider, models) {
	return {
		...values,
		providers: [...values.providers, provider],
		default_model: values.default_model || models[0]?.id || "",
		models: [...values.models, ...models.map(model => ({ ...model, provider_id: provider.id }))],
	};
}

export function setDefaultModel(values, modelId) {
	if (!values.models.some((model) => model.id === modelId)) return values;
	return { ...values, default_model: modelId };
}

// deleteProvider 移除供应商及其旗下模型。默认模型所在供应商与最后一个供应商不可删。
// 返回 { ok, values?, error? }，调用方负责确认提示。
export function deleteProvider(values, providerId) {
	if (ownsDefaultModel(values, providerId)) {
		return { ok: false, error: tr("该供应商包含当前默认模型，请先把其他模型设为默认", "This provider owns the default model. Set another model as default first.") };
	}
	if (values.providers.length <= 1) {
		return { ok: false, error: tr("至少保留一个供应商", "Keep at least one provider.") };
	}
	return {
		ok: true,
		values: {
			...values,
			providers: values.providers.filter((provider) => provider.id !== providerId),
			models: values.models.filter((model) => model.provider_id !== providerId),
		},
	};
}

// duplicateProvider 复制供应商与旗下模型（id 加后缀保证唯一），排在原供应商之后。
export function duplicateProvider(values, providerId) {
	const index = values.providers.findIndex((provider) => provider.id === providerId);
	if (index < 0) return values;
	const provider = values.providers[index];
	const takenProviders = new Set(values.providers.map((item) => item.id));
	const takenModels = new Set(values.models.map((item) => item.id));
	const nextProviderID = uniqueId(`${provider.id}-copy`, takenProviders);
	const copiedModels = modelsOfProvider(values, providerId).map((model) => {
		const id = uniqueId(`${model.id}-copy`, takenModels);
		takenModels.add(id);
		return { ...model, id, provider_id: nextProviderID };
	});
	const providers = [...values.providers];
	providers.splice(index + 1, 0, { ...provider, id: nextProviderID, label: provider.label ? `${provider.label}${tr(" 副本", " copy")}` : "" });
	const models = values.models.flatMap((model) =>
		model.provider_id === providerId ? [model, copiedModels.shift()] : [model]);
	return { ...values, providers, models };
}

// reorderList 移动 providers 顺序；models 顺序影响目录展示（拖拽排序的数据面）。
export function reorderList(list, from, to) {
	if (!Array.isArray(list)) return list;
	const index = Number(from);
	const target = Number(to);
	if (!Number.isInteger(index) || !Number.isInteger(target)) return list;
	if (index < 0 || index >= list.length || target < 0 || target >= list.length || index === target) return list;
	const next = [...list];
	const [item] = next.splice(index, 1);
	next.splice(target, 0, item);
	return next;
}

// 卡片内拖拽模型时，只在同一 provider 的连续区段内移动（models 是全局列表）。
export function reorderModel(values, modelId, targetModelId) {
	const from = values.models.findIndex((model) => model.id === modelId);
	const to = values.models.findIndex((model) => model.id === targetModelId);
	if (from < 0 || to < 0) return values;
	if (values.models[from].provider_id !== values.models[to].provider_id) return values;
	return { ...values, models: reorderList(values.models, from, to) };
}

// 导出：默认脱敏（api_key 置空并标记），勾选后带明文 key。
export function exportPayload(values, { includeKeys = false } = {}) {
	const payload = {
		format: "liteharness-llm-providers",
		version: 1,
		providers: values.providers.map((provider) => ({
			...provider,
			api_key: includeKeys ? provider.api_key : "",
		})),
		models: values.models.map((model) => ({ ...model })),
		default_model: values.default_model,
		request_timeout_ms: values.request_timeout_ms,
		stream_idle_timeout_ms: values.stream_idle_timeout_ms,
		max_concurrent_requests: values.max_concurrent_requests,
		max_response_bytes: values.max_response_bytes,
	};
	return payload;
}

// 导入：接受本插件导出的 JSON，也接受 settings.values 形状或旧版扁平 config.json。
// 返回 { ok, values?, error?, summary? }，调用方先预览再落盘。
export function parseImported(text) {
	let payload;
	try {
		payload = JSON.parse(String(text || ""));
	} catch (error) {
		return { ok: false, error: `${tr("JSON 解析失败：", "Invalid JSON: ")}${error.message}` };
	}
	if (payload && payload.format === "liteharness-llm-providers" && Array.isArray(payload.providers)) {
		return finishImport(normalizeValues(payload));
	}
	if (Array.isArray(payload?.providers)) {
		return finishImport(normalizeValues(payload));
	}
	if (Array.isArray(payload?.models) && payload.models.some((model) => model?.base_url)) {
		return finishImport(migrateLegacyValues(payload));
	}
	if (typeof payload?.base_url === "string" && typeof payload?.model === "string" && payload.base_url.trim()) {
		return finishImport(normalizeValues(migrateSingleValues(payload)));
	}
	return { ok: false, error: tr("不是本插件导出的供应商配置文件", "Not a valid provider configuration file.") };
}

// 最早的单端点格式：顶层 base_url + api_key + model。
function migrateSingleValues(payload) {
	const providerID = providerIdFromURL(payload.base_url);
	const modelID = String(payload.model ?? "").trim();
	return {
		providers: [{
			id: providerID,
			label: providerIdFromURL(payload.base_url),
			base_url: String(payload.base_url).trim(),
			api_key: String(payload.api_key ?? ""),
		}],
		models: [{
			id: modelID,
			provider_id: providerID,
			label: "",
			context_window: 0,
			max_tokens: 0,
			thinking_effort: "",
			thinking_efforts: [],
			vision: false,
		}],
		default_model: modelID,
		request_timeout_ms: 0,
		stream_idle_timeout_ms: 0,
		max_response_bytes: 0,
	};
}

function migrateLegacyValues(payload) {
	const providers = [];
	const byKey = new Map();
	const models = (payload.models || []).map((item) => {
		const key = `${String(item.base_url ?? "").trim()}\u0000${String(item.api_key ?? "")}`;
		let providerID = byKey.get(key);
		if (!providerID) {
			providerID = uniqueId(providerIdFromURL(item.base_url), new Set(byKey.values()));
			byKey.set(key, providerID);
			providers.push({
				id: providerID,
				label: providerIdFromURL(item.base_url),
				base_url: String(item.base_url ?? "").trim(),
				api_key: String(item.api_key ?? ""),
			});
		}
		return {
			id: String(item.id ?? "").trim(),
			provider_id: providerID,
			label: String(item.label ?? ""),
			context_window: Number(item.context_window) || 0,
			max_tokens: Number(item.max_tokens) || 0,
			thinking_effort: String(item.thinking_effort ?? "").trim(),
			thinking_efforts: normalizeStringList(item.thinking_efforts),
			vision: Boolean(item.vision ?? item.capabilities?.vision),
		};
	}).filter((model) => model.id);
	return {
		providers,
		models,
		default_model: String(payload.default_model ?? ""),
		request_timeout_ms: Number(payload.request_timeout_ms) || 0,
		stream_idle_timeout_ms: Number(payload.stream_idle_timeout_ms) || 0,
		max_concurrent_requests: positive(payload.max_concurrent_requests, 16),
		max_response_bytes: Number(payload.max_response_bytes) || 0,
	};
}

function finishImport(values) {
	if (values.providers.length === 0) return { ok: false, error: tr("导入文件没有供应商", "No providers in the imported file.") };
	if (values.models.length === 0) return { ok: false, error: tr("导入文件没有模型", "No models in the imported file.") };
	const knownProviders = new Set(values.providers.map((provider) => provider.id));
	const knownModels = new Set(values.models.map((model) => model.id));
	const orphaned = values.models.filter((model) => !knownProviders.has(model.provider_id)).length;
	if (orphaned > 0) return { ok: false, error: `${orphaned}${tr(" 个模型引用了不存在的供应商", " models reference an unknown provider.")}` };
	const defaultModel = knownModels.has(values.default_model)
		? values.default_model
		: values.models[0].id;
	return {
		ok: true,
		values: { ...values, default_model: defaultModel },
		summary: {
			providers: values.providers.length,
			models: values.models.length,
			containsKeys: values.providers.some((provider) => provider.api_key !== ""),
		},
	};
}
