import assert from "node:assert/strict";
import test from "node:test";
import en from "./web/app/i18n/en.js";
import zh from "./web/app/i18n/zh-CN.js";
import { applyPluginLocale, displayField, pluginText, t } from "./web/app/i18n/index.js";
import { getLocale, resolveLocale, setPreference } from "./web/app/preferences.js";

test("shell dictionaries have matching keys and placeholders", () => {
	assert.deepEqual(Object.keys(en).sort(), Object.keys(zh).sort());
	const params = text => (text.match(/\{\w+\}/g) || []).sort();
	for (const key of Object.keys(en)) {
		assert.ok(en[key] && zh[key], key);
		assert.deepEqual(params(en[key]), params(zh[key]), key);
	}
});

test("preference wins over system language, with English fallback", () => {
	assert.equal(resolveLocale("auto", "zh-Hans"), "zh-CN");
	assert.equal(resolveLocale("auto", "de-DE"), "en");
	assert.equal(resolveLocale("en", "zh-CN"), "en");
	assert.equal(resolveLocale("zh-CN", "en-GB"), "zh-CN");
	setPreference("locale", "en");
	assert.equal(t("started", { name: "example" }), "Started example");
	setPreference("locale", "unsupported");
	assert.equal(getLocale(), "en");
});

test("plugin text respects fallbacks and never changes keys, values or the schema", () => {
	setPreference("locale", "en");
	const i18n = {
		default_locale: "zh-CN",
		messages: {
			en: { "settings.list.items.mode.label": "Mode", "settings.list.items.mode.options.a": "Auto" },
			"zh-CN": { "mounts.home.title": "主页" },
		},
	};
	const item = { key: "mode", label: "模式", options: [{ value: "a", label: "自动" }] };
	const field = { key: "list", item_fields: [item] };
	const result = displayField(i18n, field).item_fields[0];
	assert.equal(result.key, "mode");
	assert.equal(result.label, "Mode");
	assert.deepEqual(result.options[0], { value: "a", label: "Auto" });
	assert.equal(item.options[0].label, "自动");
	assert.equal(pluginText(i18n, "mounts.home.title", "Home"), "主页");
	assert.equal(pluginText(i18n, "description", "Example"), "Example");
	assert.equal(displayField(undefined, field), field);
});

test("legacy components and failed locale hooks are isolated", async () => {
	setPreference("locale", "zh-CN");
	const legacy = {};
	applyPluginLocale(legacy, "legacy");
	assert.equal(legacy.lang, "zh-CN");
	const errors = [];
	for (const setLocale of [() => { throw Error("sync"); }, async () => { throw Error("async"); }]) {
		applyPluginLocale({ setLocale }, "bad", diagnostic => errors.push(diagnostic.message));
	}
	let seen;
	applyPluginLocale({ setLocale(locale) { seen = locale; } }, "ok");
	await Promise.resolve();
	assert.equal(seen, "zh-CN");
	assert.deepEqual(errors, ["sync", "async"]);
});
