let language = "zh-CN";

export function useLocale(locale) {
	language = locale;
}

export function tr(zh, en) {
	return language === "en" ? en : zh;
}

// These editor validation failures share bad_arguments on the wire. Only
// translate known plugin messages, never user text or upstream output.
const editorErrors = new Map([
	["一次最多修改 10000 项", "Edit at most 10,000 items at a time."],
	["缺少工具名", "Tool name is required."],
	["自定义消息无效", "Invalid custom message."],
	["请按完整消息组移动", "Move the entire message group together."],
	["插入位置已改变", "The insertion point has changed."],
	["自定义消息没有原文", "Custom messages have no original text to restore."],
	["仅可隐藏工具结果", "Only tool results can be hidden."],
	["代码建议由当前代码状态生成，只能排除或恢复", "Generated code suggestions can only be excluded or restored."],
	["不允许拆分工具调用或修改固定角色", "Keep tool calls together and preserve fixed roles."],
	["正文为空，请使用排除或删除", "The message is empty. Exclude or delete it instead."],
	["请通过排除结果移除对应调用", "Exclude the result to remove its tool call."],
	["保留调用 ID 和类型，参数必须为 JSON 对象", "Keep the call ID and type. Arguments must be a JSON object."],
	["附件已改变", "The attachments have changed."],
	["上下文修改总量超过 4 MiB，请精简自定义内容", "Context edits exceed 4 MiB. Reduce the custom content."],
	["找不到消息", "Message not found."],
]);

export function editorError(message) {
	if (language !== "en") return message;
	return editorErrors.get(message) ?? message
		.replace(/^消息 (.+) 已改变，请重新加载$/, "Message $1 has changed. Reload to continue.")
		.replace(/^未知操作 (.+)$/, "Unknown operation: $1");
}
