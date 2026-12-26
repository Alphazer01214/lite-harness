const valid = { locale: ["auto", "en", "zh-CN"], theme: ["auto", "light", "dark"] };
const media = globalThis.matchMedia?.("(prefers-color-scheme: dark)");
const changed = new EventTarget();
let ready = false;
let desktop = false;
let pending = Promise.resolve();
const dirty = new Set();
let saveFailed = false;

function read(key) {
	try {
		const value = globalThis.localStorage?.getItem("liteharness." + key);
		if (valid[key].includes(value)) return value;
	} catch { /* Storage may be disabled. */ }
	return "auto";
}

const values = { locale: read("locale"), theme: read("theme") };
export const preference = key => values[key];
export const hasSaveError = () => saveFailed;

export function resolveLocale(choice, language) {
	if (choice === "en" || choice === "zh-CN") return choice;
	return /^zh(-|$)/i.test(language || "") ? "zh-CN" : "en";
}
export const getLocale = () => resolveLocale(values.locale, globalThis.navigator?.language);
export const resolvedTheme = () => values.theme === "auto" ? (media?.matches ? "dark" : "light") : values.theme;
export const THEME_EVENT = "liteharness:theme-changed";

function notify() {
	changed.dispatchEvent(new Event("change"));
}

function apply() {
	const root = globalThis.document?.documentElement;
	if (!root) return;
	root.lang = getLocale();
	const theme = resolvedTheme();
	if (theme !== root.dataset.theme) {
		root.dataset.theme = theme;
		globalThis.dispatchEvent(new CustomEvent(THEME_EVENT, { detail: { theme } }));
	}
	notify();
}

export function initPreferences(saved) {
	if (ready) return;
	ready = true;
	desktop = Boolean(saved);
	if (desktop) {
		for (const key of Object.keys(valid)) {
			if (!dirty.has(key) && valid[key].includes(saved[key])) values[key] = saved[key];
		}
		if (dirty.size) saveDesktop();
	}
	apply();
}

function saveDesktop() {
	const body = JSON.stringify(values);
	// Serialize writes so an earlier choice cannot overwrite a later click.
	pending = pending.then(async () => {
		try {
			const response = await fetch("/bridge/interface", {
				method: "PUT", headers: { "Content-Type": "application/json" }, body, keepalive: true,
			});
			saveFailed = !response.ok;
		} catch {
			saveFailed = true;
		}
		notify();
	});
}

export function setPreference(key, value) {
	if (!Object.hasOwn(valid, key) || !valid[key].includes(value)) return;
	values[key] = value;
	dirty.add(key);
	if (desktop) saveDesktop();
	else {
		try {
			globalThis.localStorage.setItem("liteharness." + key, value);
			saveFailed = false;
		} catch {
			saveFailed = true;
		}
	}
	apply();
}

// Lit controller for shell components, including those inside shadow roots.
export function watchPreferences(host, onLocale) {
	let last;
	const update = () => {
		const locale = getLocale();
		if (last !== locale) {
			last = locale;
			onLocale?.(locale);
		}
		host.requestUpdate();
	};
	host.addController({
		hostConnected() { changed.addEventListener("change", update); update(); },
		hostDisconnected() { changed.removeEventListener("change", update); },
	});
}

apply();
globalThis.addEventListener?.("languagechange", apply);
media?.addEventListener("change", apply);
