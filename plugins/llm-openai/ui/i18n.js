let language = "zh-CN";

export function useLocale(locale) {
	language = locale;
}

export function tr(zh, en) {
	return language === "en" ? en : zh;
}

// The endpoint probe returns a stable kind and a legacy Chinese diagnostic.
export function probeText(probe) {
	const status = probe?.status ? ` (HTTP ${probe.status})` : "";
	const latency = probe?.latency_ms == null ? "" : ` · ${probe.latency_ms} ms`;
	if (language !== "en" && probe?.message) return probe.message + latency;
	switch (probe?.kind) {
		case "ok": return tr("端点可达", "Connected") + latency;
		case "auth": return tr("鉴权失败，请检查 API Key", "Authentication failed. Check your API key.") + status;
		case "http": return tr("HTTP 异常", "Endpoint request failed") + status;
		case "network": return tr("网络不可达", "Cannot reach the endpoint. Check the base URL and network.");
		case "parse": return tr("响应解析失败", "The endpoint returned invalid JSON.");
		default: return probe?.message || tr("检查失败", "Connection check failed");
	}
}
