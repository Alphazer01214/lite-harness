import { tr } from "./i18n.js";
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
			pending.push(entry.call.function_call?.name || tr("工具", "Tool"));
		}
	}
	return { groups, paired, pending };
}

export function toolStatusText(result, pending = false) {
	if (!result) return pending
		? { kind: "pending", label: tr("等待结果", "Waiting for result") }
		: { kind: "unknown", label: tr("未收到结果", "No result received") };
	const text = String(result.text || "");
	const meta = result.meta || {};
	const exit = meta.exit_code ?? (meta.is_error === false ? null : text.match(/^\s*exit_code:\s*(-?\d+)/)?.[1]);
	if (exit != null && Number.isInteger(Number(exit)) && Number(exit) !== 0) {
		return { kind: "error", label: tr(`失败（exit ${exit}）`, `Failed (exit ${exit})`) };
	}
	if (meta.is_error === true || (meta.is_error == null && /^\s*(?:error[:：]|tool_error\[)/i.test(text))) {
		return { kind: "error", label: tr("失败", "Failed") };
	}
	return { kind: "ok", label: meta.truncated ? tr("完成 · 输出已截断", "Done · Output truncated") : tr("完成", "Done") };
}

export function turnActivity(turn, pending) {
	if (turn.status === "stopping") return tr("正在停止", "Stopping");
	if (pending.length === 1) return `${tr("等待工具结果 · ", "Waiting for tool result · ")}${pending[0]}`;
	if (pending.length > 1) return `${tr("等待 ", "Waiting for ")}${pending.length}${tr(" 个工具结果", " tool results")}`;
	if (turn.assistantText) return tr("正在生成", "Generating");
	if (turn.assistantReasoning) return tr("正在思考", "Thinking");
	return tr("等待模型响应", "Waiting for model response");
}

// Group only the projected rows. The message list, raw facts and retry
// anchors must remain unchanged. A final answer stays outside the disclosure.
export function groupExecution(items) {
	const result = [];
	let group;
	for (const item of items) {
		const msg = item.message;
		if (msg?.role !== "assistant" || item.kind !== "message") {
			group = null;
			result.push(item);
			continue;
		}
		const hasTools = Boolean(item.tools?.length);
		if (item.turnId && group?.turnId && item.turnId !== group.turnId) group = null;
		if (hasTools || msg.reasoning) {
			if (!group) {
				group = { kind: "execution", key: "steps:" + item.key, turnId: item.turnId,
					rows: [], calls: 0, failures: 0, pending: false };
				result.push(group);
			}
			group.turnId ||= item.turnId;
			group.rows.push(hasTools ? item : { ...item, key: item.key + ":reason", message: { ...msg, text: "" } });
			for (const entry of item.tools || []) {
				group.calls++;
				group.pending ||= entry.pending;
				if (toolStatusText(entry.result, entry.pending).kind === "error") group.failures++;
			}
			if (hasTools || !String(msg.text || "").trim()) continue;
		}
		result.push(msg.reasoning ? { ...item, message: { ...msg, reasoning: "" } } : item);
		group = null;
	}
	return result;
}
