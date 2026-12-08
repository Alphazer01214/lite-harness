// 主题选择：默认跟随系统，手动切换后持久化到 localStorage。
// 样式令牌见 /platform/ui/tokens.js；data-theme 写在 <html> 上。
const STORAGE_KEY = "liteharness.theme";
const THEME_EVENT = "liteharness:theme-changed";

const media = globalThis.matchMedia?.("(prefers-color-scheme: dark)") || null;

export function themeChoice() {
	try {
		const value = globalThis.localStorage?.getItem(STORAGE_KEY);
		return value === "light" || value === "dark" ? value : "";
	} catch {
		return "";
	}
}

export function resolvedTheme() {
	const choice = themeChoice();
	if (choice) return choice;
	return media?.matches ? "dark" : "light";
}

export function currentTheme() {
	return document.documentElement.dataset.theme === "dark" ? "dark" : "light";
}

export function applyTheme(theme) {
	document.documentElement.dataset.theme = theme === "dark" ? "dark" : "light";
}

export function setTheme(theme) {
	const next = theme === "dark" ? "dark" : "light";
	applyTheme(next);
	try {
		globalThis.localStorage?.setItem(STORAGE_KEY, next);
	} catch {
		// 持久化失败不影响本次会话。
	}
	globalThis.dispatchEvent?.(new CustomEvent(THEME_EVENT, { detail: { theme: next } }));
}

export function toggleTheme() {
	setTheme(currentTheme() === "dark" ? "light" : "dark");
	return currentTheme();
}

export function initTheme() {
	applyTheme(resolvedTheme());
	media?.addEventListener?.("change", (event) => {
		if (themeChoice()) return;
		applyTheme(event.matches ? "dark" : "light");
		globalThis.dispatchEvent?.(new CustomEvent(THEME_EVENT, { detail: { theme: currentTheme() } }));
	});
	return currentTheme();
}

export { THEME_EVENT };
