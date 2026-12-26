import { tr } from "./i18n.js";
// 内置供应商预设：选预设自动填 base_url，models 是建议起步项（可留空用「拉取模型」）。
export const PRESETS = [
	{ id: "openai", name: "OpenAI", base_url: "https://api.openai.com/v1", models: ["gpt-4o", "gpt-4o-mini"], notes: "" },
	{ id: "deepseek", name: "DeepSeek", base_url: "https://api.deepseek.com/v1", models: ["deepseek-chat", "deepseek-reasoner"], notes: "" },
	{ id: "moonshot", name: "Moonshot Kimi", base_url: "https://api.moonshot.cn/v1", models: [], notes: "" },
	{ id: "zhipu", get name() { return tr("智谱 GLM", "Zhipu GLM"); }, base_url: "https://open.bigmodel.cn/api/paas/v4", models: [], notes: "" },
	{ id: "dashscope", get name() { return tr("通义千问 DashScope", "Qwen DashScope"); }, base_url: "https://dashscope.aliyuncs.com/compatible-mode/v1", models: [], get notes() { return tr("OpenAI-compatible 模式端点", "OpenAI-compatible endpoint"); } },
	{ id: "openrouter", name: "OpenRouter", base_url: "https://openrouter.ai/api/v1", models: [], notes: "" },
	{ id: "siliconflow", get name() { return tr("SiliconFlow 硅基流动", "SiliconFlow"); }, base_url: "https://api.siliconflow.cn/v1", models: [], notes: "" },
	{ id: "ollama", get name() { return tr("Ollama 本地", "Ollama (local)"); }, base_url: "http://localhost:11434/v1", models: [], get notes() { return tr("需本地运行 Ollama，API Key 可留空", "Run Ollama locally. No API key required."); } },
	{ id: "lmstudio", get name() { return tr("LM Studio 本地", "LM Studio (local)"); }, base_url: "http://localhost:1234/v1", models: [], get notes() { return tr("需本地启动 LM Studio 服务，API Key 可留空", "Start the local LM Studio server. No API key required."); } },
];

// matchPreset 按协议 host 归一化匹配 base_url，编辑已有供应商时高亮来源预设。
export function matchPreset(baseUrl, presets = PRESETS) {
	const host = hostOf(baseUrl);
	if (!host) return null;
	return presets.find((preset) => hostOf(preset.base_url) === host) || null;
}

export function searchPresets(query, presets = PRESETS) {
	const keyword = String(query || "").trim().toLowerCase();
	if (!keyword) return presets;
	return presets.filter((preset) =>
		[preset.name, preset.id, preset.base_url, preset.notes]
			.some((field) => String(field || "").toLowerCase().includes(keyword)));
}

function hostOf(url) {
	try {
		return new URL(String(url || "")).host.toLowerCase() || "";
	} catch {
		return "";
	}
}
