import { resolvedTheme, setPreference } from "../preferences.js";
export { THEME_EVENT, resolvedTheme as currentTheme } from "../preferences.js";

export function toggleTheme() {
	setPreference("theme", resolvedTheme() === "dark" ? "light" : "dark");
	return resolvedTheme();
}
