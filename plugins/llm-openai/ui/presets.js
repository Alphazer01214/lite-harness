// 内置供应商预设：选预设自动填 base_url，models 是建议起步项（可留空用「拉取模型」）。
export const PRESETS = [
	{ id: "openai", name: "OpenAI", base_url: "https://api.openai.com/v1", models: ["gpt-4o", "gpt-4o-mini"], notes: "" },
	{ id: "deepseek", name: "DeepSeek", base_url: "https://api.deepseek.com/v1", models: ["deepseek-chat", "deepseek-reasoner"], notes: "" },
	{ id: "moonshot", name: "Moonshot Kimi", base_url: "https://api.moonshot.cn/v1", models: [], notes: "" },
	{ id: "zhipu", name: "智谱 GLM", base_url: "https://open.bigmodel.cn/api/paas/v4", models: [], notes: "" },
	{ id: "dashscope", name: "通义千问 DashScope", base_url: "https://dashscope.aliyuncs.com/compatible-mode/v1", models: [], notes: "OpenAI-compatible 模式端点" },
	{ id: "openrouter", name: "OpenRouter", base_url: "https://openrouter.ai/api/v1", models: [], notes: "" },
	{ id: "siliconflow", name: "SiliconFlow 硅基流动", base_url: "https://api.siliconflow.cn/v1", models: [], notes: "" },
	{ id: "ollama", name: "Ollama 本地", base_url: "http://localhost:11434/v1", models: [], notes: "需本地运行 Ollama，API Key 可留空" },
	{ id: "lmstudio", name: "LM Studio 本地", base_url: "http://localhost:1234/v1", models: [], notes: "需本地启动 LM Studio 服务，API Key 可留空" },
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
