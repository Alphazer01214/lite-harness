import { getLocale } from "../preferences.js";
import en from "./en.js";
import zh from "./zh-CN.js";

export function t(key, params = {}) {
	const messages = getLocale() === "zh-CN" ? zh : en;
	return (messages[key] ?? en[key] ?? key).replace(/\{(\w+)\}/g, (_, name) => params[name] ?? "");
}

export function stateLabel(state) {
	return Object.hasOwn(en, "state." + state) ? t("state." + state) : state;
}

export function pluginText(i18n, key, fallback) {
	const locale = getLocale();
	const text = i18n?.messages?.[locale]?.[key];
	if (typeof text === "string" && text) return text;
	const defaultText = i18n?.messages?.[i18n?.default_locale]?.[key];
	return typeof defaultText === "string" && defaultText ? defaultText : fallback;
}

// Localize only the view. Never replace the form schema or reset its draft.
export function displayField(i18n, field, prefix = "settings") {
	if (!i18n?.messages) return field;
	const path = `${prefix}.${field.key}`;
	return {
		...field,
		label: pluginText(i18n, path + ".label", field.label),
		description: pluginText(i18n, path + ".description", field.description),
		options: field.options?.map(option => ({
			...option, label: pluginText(i18n, path + ".options." + option.value, option.label),
		})),
		item_fields: field.item_fields?.map(item => displayField(i18n, item, path + ".items")),
	};
}

export function applyPluginLocale(element, plugin, report) {
	const locale = getLocale();
	const fail = error => report?.({
		plugin, path: element.localName, code: "ui_locale_failed",
		message: error instanceof Error ? error.message : String(error),
	});
	try {
		element.lang = locale;
		Promise.resolve(element.setLocale?.(locale)).catch(fail);
	} catch (error) {
		fail(error);
	}
}
