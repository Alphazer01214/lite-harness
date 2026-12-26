let language = "zh-CN";

export function useLocale(locale) {
	language = locale;
}

export function tr(zh, en) {
	return language === "en" ? en : zh;
}

export async function callCapability(capability, method, payload = {}) {
	const api = globalThis.LiteHarness;
	if (!api || typeof api.call !== "function") {
		throw new Error("Lite Harness bridge is unavailable");
	}
	return api.call(capability, method, payload ?? {});
}

export async function callGit(method, payload = {}) {
	return callCapability("git", method, payload);
}

export function node(tag, className, text) {
	const element = document.createElement(tag);
	if (className) element.className = className;
	if (text !== undefined && text !== null) element.textContent = String(text);
	return element;
}

export function clear(target) {
	target?.replaceChildren?.();
}

export function errorCode(error) {
	return String(error?.code || error?.response?.error_code || "");
}

export function errorMessage(error) {
	const code = errorCode(error);
	const detail = error instanceof Error ? error.message : String(error ?? tr("未知错误", "Unknown error"));
	switch (code) {
		case "git_workspace_missing":
			return tr("还没有选择工作区", "Select a workspace first.");
		case "git_not_repo":
			return tr("当前工作区不是 Git 仓库", "This workspace is not a Git repository.");
		case "git_unavailable":
			return tr("找不到 git 命令", "Git was not found on the server.");
		case "call_deadline_exceeded":
			return tr("Git 操作超时", "Git operation timed out.");
		case "call_cancelled":
			return tr("Git 操作已取消", "Git operation canceled.");
		case "plugin_down":
			return tr("Git 插件未运行", "The Git plugin is not running.");
		case "method_not_found":
			return tr("Git 插件能力不可用", "The Git capability is unavailable.");
		case "git_bad_path":
			return tr(`路径无效：${detail}`, `Invalid path: ${detail}`);
		case "git_bad_branch":
			return detail.includes("current branch") ? tr("不能删除当前分支", "You cannot delete the current branch.") : tr(`分支名无效：${detail}`, `Invalid branch name: ${detail}`);
		default:
			return detail;
	}
}
