// 同一个调用 ID 可以在后续模型步骤中再次出现。结果只属于紧邻的调用组。
export function pairTools(messages, turn) {
	const groups = new Map();
	const paired = new Set();
	const open = new Map();
	for (const message of messages) {
		if (message.role === "tool") {
			const match = open.get(message.tool_call_id);
			if (match) {
				match.entry.result = message;
				paired.add(message);
				open.delete(message.tool_call_id);
			}
			continue;
		}
		open.clear();
		if (message.role !== "assistant" || !Array.isArray(message.tool_calls)) continue;
		const entries = message.tool_calls.map((call) => ({ call, result: null, pending: false }));
		groups.set(message, entries);
		for (const entry of entries) {
			if (entry.call?.id) open.set(entry.call.id, { message, entry });
		}
	}
	const pending = [];
	if (turn?.status === "streaming" || turn?.status === "stopping") {
		for (const { message, entry } of open.values()) {
			const meta = message.meta || {};
			const current = turn.turnId ? meta.turn_id === turn.turnId
				: turn.requestId && meta.request_id === turn.requestId;
			if (!current || Number(meta.step) < Number(turn.progress?.step)) continue;
			entry.pending = true;
			pending.push(entry.call.function_call?.name || "工具");
		}
	}
	return { groups, paired, pending };
}

export function toolStatusText(result, pending = false) {
	if (!result) return pending
		? { kind: "pending", label: "等待结果" }
		: { kind: "unknown", label: "未收到结果" };
	const text = String(result.text || "");
	const meta = result.meta || {};
	const exit = meta.exit_code ?? (meta.is_error === false ? null : text.match(/^\s*exit_code:\s*(-?\d+)/)?.[1]);
	if (exit != null && Number.isInteger(Number(exit)) && Number(exit) !== 0) {
		return { kind: "error", label: `失败（exit ${exit}）` };
	}
	if (meta.is_error === true || (meta.is_error == null && /^\s*(?:error[:：]|tool_error\[)/i.test(text))) {
		return { kind: "error", label: "失败" };
	}
	return { kind: "ok", label: meta.truncated ? "完成 · 输出已截断" : "完成" };
}

export function turnActivity(turn, pending) {
	if (turn.status === "stopping") return "正在停止";
	if (pending.length === 1) return `等待工具结果 · ${pending[0]}`;
	if (pending.length > 1) return `等待 ${pending.length} 个工具结果`;
	if (turn.assistantText) return "正在生成";
	if (turn.assistantReasoning) return "正在思考";
	return "等待模型响应";
}
