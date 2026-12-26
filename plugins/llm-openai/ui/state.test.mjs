import assert from "node:assert/strict";
import test from "node:test";

import {
	addProvider,
	applyRemoteModel,
	deleteProvider,
	duplicateProvider,
	exportPayload,
	modelFromRemote,
	normalizeValues,
	parseImported,
	providerIdFromURL,
	reorderList,
	reorderModel,
	setDefaultModel,
	uniqueId,
} from "./state.js";
import { probeText, useLocale } from "./i18n.js";
import { matchPreset, searchPresets } from "./presets.js";

function sampleValues() {
	return normalizeValues({
		values: {
			providers: [
				{ id: "api.deepseek.com", label: "DeepSeek", base_url: "https://api.deepseek.com/v1", api_key: "sk-1" },
				{ id: "api.openai.com", base_url: "https://api.openai.com/v1", api_key: "sk-2" },
			],
			models: [
				{ id: "deepseek-chat", provider_id: "api.deepseek.com", label: "DeepSeek Chat", context_window: 65536, vision: false },
				{ id: "deepseek-reasoner", provider_id: "api.deepseek.com" },
				{ id: "gpt-4o", provider_id: "api.openai.com", vision: true },
			],
			default_model: "deepseek-chat",
			request_timeout_ms: 900000,
			stream_idle_timeout_ms: 120000,
			max_response_bytes: 4194304,
		},
	});
}

test("normalizeValues trims, drops junk rows and applies defaults", () => {
	const values = normalizeValues({
		values: {
			providers: [{ id: " p1 ", base_url: " https://a.test/v1 ", api_key: " k " }, null, { id: "" }],
			models: [{ id: " m1 ", provider_id: "p1", context_window: -5, vision: 1 }, { id: "" }],
			default_model: "m1",
		},
	});
	assert.deepEqual(values.providers, [{ id: "p1", label: "", base_url: "https://a.test/v1", api_key: " k " }]);
	assert.deepEqual(values.models, [{
		id: "m1",
		provider_id: "p1",
		label: "",
		context_window: 0,
		max_tokens: 0,
		thinking_effort: "",
		thinking_efforts: [],
		vision: true,
	}]);
	assert.equal(values.request_timeout_ms, 1500000);
	assert.equal(sampleValues().request_timeout_ms, 900000);
	assert.equal(values.stream_idle_timeout_ms, 120000);
	assert.equal(values.max_response_bytes, 4194304);
});

test("applyRemoteModel imports provider parameters and preserves manual omissions", () => {
	const remote = modelFromRemote({
		id: "qwen/reasoner",
		label: "Qwen Reasoner",
		context_window: 1048576,
		max_tokens: 65536,
		thinking_effort: "high",
		thinking_efforts: ["low", "high", "xhigh"],
		vision: true,
	}, "p1");
	assert.deepEqual(remote, {
		id: "qwen/reasoner",
		provider_id: "p1",
		label: "Qwen Reasoner",
		context_window: 1048576,
		max_tokens: 65536,
		thinking_effort: "high",
		thinking_efforts: ["low", "high", "xhigh"],
		vision: true,
	});

	const updated = applyRemoteModel({
		...remote,
		context_window: 128000,
		max_tokens: 8192,
		thinking_effort: "low",
		vision: false,
	}, { id: "qwen/reasoner", thinking_efforts: ["high", "xhigh"] });
	assert.equal(updated.context_window, 128000);
	assert.equal(updated.max_tokens, 8192);
	assert.equal(updated.thinking_effort, "low");
	assert.equal(updated.vision, false);
	assert.deepEqual(updated.thinking_efforts, ["high", "xhigh"]);
});

test("providerIdFromURL mirrors the Go rule", () => {
	assert.equal(providerIdFromURL("https://api.deepseek.com/v1"), "api.deepseek.com");
	assert.equal(providerIdFromURL("http://localhost:11434/v1"), "localhost:11434");
	assert.equal(providerIdFromURL("not a url"), "provider");
});

test("uniqueId appends numeric suffixes", () => {
	assert.equal(uniqueId("p1", new Set(["p0"])), "p1");
	assert.equal(uniqueId("p1", new Set(["p1"])), "p1-2");
	assert.equal(uniqueId("p1", new Set(["p1", "p1-2"])), "p1-3");
	assert.equal(uniqueId("", new Set()), "provider");
});

test("setDefaultModel ignores unknown models", () => {
	const values = sampleValues();
	assert.equal(setDefaultModel(values, "ghost").default_model, "deepseek-chat");
	assert.equal(setDefaultModel(values, "gpt-4o").default_model, "gpt-4o");
});

test("deleteProvider guards default model and last provider", () => {
	const values = sampleValues();
	assert.equal(deleteProvider(values, "api.deepseek.com").ok, false);
	const blocked = deleteProvider(values, "api.openai.com");
	assert.equal(blocked.ok, true);
	assert.deepEqual(blocked.values.providers.map((provider) => provider.id), ["api.deepseek.com"]);
	assert.deepEqual(blocked.values.models.map((model) => model.id), ["deepseek-chat", "deepseek-reasoner"]);
	assert.equal(deleteProvider(blocked.values, "api.deepseek.com").ok, false);
});

test("duplicateProvider copies provider and models after the original", () => {
	const values = sampleValues();
	const next = duplicateProvider(values, "api.deepseek.com");
	assert.deepEqual(next.providers.map((provider) => provider.id), [
		"api.deepseek.com",
		"api.deepseek.com-copy",
		"api.openai.com",
	]);
	assert.equal(next.providers[1].label, "DeepSeek 副本");
	const copied = next.models.filter((model) => model.provider_id === "api.deepseek.com-copy");
	assert.deepEqual(copied.map((model) => model.id), ["deepseek-chat-copy", "deepseek-reasoner-copy"]);
	assert.equal(copied[0].context_window, 65536);
	assert.equal(next.default_model, "deepseek-chat");
	// 原模型仍在原位置，紧跟其后的是各自的副本。
	assert.deepEqual(next.models.map((model) => model.id), [
		"deepseek-chat",
		"deepseek-chat-copy",
		"deepseek-reasoner",
		"deepseek-reasoner-copy",
		"gpt-4o",
	]);
});

test("duplicateProvider twice keeps ids unique", () => {
	let values = sampleValues();
	values = duplicateProvider(values, "api.deepseek.com");
	values = duplicateProvider(values, "api.deepseek.com");
	const ids = values.providers.map((provider) => provider.id);
	assert.equal(new Set(ids).size, ids.length);
});

test("reorderList moves items within bounds", () => {
	assert.deepEqual(reorderList(["a", "b", "c"], 0, 2), ["b", "c", "a"]);
	assert.deepEqual(reorderList(["a", "b", "c"], 2, 0), ["c", "a", "b"]);
	assert.deepEqual(reorderList(["a"], 0, 5), ["a"]);
	assert.deepEqual(reorderList(["a", "b"], 1, 1), ["a", "b"]);
	assert.deepEqual(reorderList(null, 0, 1), null);
});

test("reorderModel only moves within the same provider", () => {
	const values = sampleValues();
	const next = reorderModel(values, "deepseek-chat", "deepseek-reasoner");
	assert.deepEqual(next.models.map((model) => model.id), ["deepseek-reasoner", "deepseek-chat", "gpt-4o"]);
	assert.equal(reorderModel(values, "deepseek-chat", "gpt-4o"), values);
});

test("exportPayload masks keys by default and can include them", () => {
	const values = sampleValues();
	const masked = exportPayload(values, {});
	assert.equal(masked.providers[0].api_key, "");
	assert.equal(masked.models.length, 3);
	assert.equal(masked.format, "liteharness-llm-providers");
	const plain = exportPayload(values, { includeKeys: true });
	assert.equal(plain.providers[0].api_key, "sk-1");
});

test("parseImported accepts exported payload and reports summary", () => {
	const values = sampleValues();
	const imported = parseImported(JSON.stringify(exportPayload(values, { includeKeys: true })));
	assert.equal(imported.ok, true);
	assert.deepEqual(imported.summary, { providers: 2, models: 3, containsKeys: true });
	assert.equal(imported.values.default_model, "deepseek-chat");
	assert.equal(imported.values.providers[0].api_key, "sk-1");
});

test("parseImported migrates legacy flat config", () => {
	const imported = parseImported(JSON.stringify({
		models: [
			{ id: "deepseek-chat", base_url: "https://api.deepseek.com/v1", api_key: "sk-a", context_window: 65536 },
			{ id: "gpt-4o", base_url: "https://api.openai.com/v1", api_key: "sk-b", vision: true },
		],
		default_model: "gpt-4o",
	}));
	assert.equal(imported.ok, true);
	assert.deepEqual(imported.values.providers.map((provider) => provider.id), ["api.deepseek.com", "api.openai.com"]);
	assert.equal(imported.values.default_model, "gpt-4o");
});

test("parseImported falls back to first model when default is unknown", () => {
	const imported = parseImported(JSON.stringify({
		providers: [{ id: "p1", base_url: "https://a.test/v1" }],
		models: [{ id: "m1", provider_id: "p1" }],
		default_model: "ghost",
	}));
	assert.equal(imported.ok, true);
	assert.equal(imported.values.default_model, "m1");
});

test("parseImported migrates the oldest single-endpoint format", () => {
	const imported = parseImported(JSON.stringify({
		base_url: "https://api.stepfun.com/step_plan/v1",
		api_key: "sk-single",
		model: "step-5-preview",
	}));
	assert.equal(imported.ok, true);
	assert.deepEqual(imported.values.providers.map((provider) => provider.id), ["api.stepfun.com"]);
	assert.deepEqual(imported.values.models.map((model) => model.id), ["step-5-preview"]);
	assert.equal(imported.values.default_model, "step-5-preview");
	assert.equal(imported.values.providers[0].api_key, "sk-single");
});

test("parseImported rejects foreign JSON and orphaned models", () => {
	assert.equal(parseImported("not json").ok, false);
	assert.equal(parseImported(JSON.stringify({ foo: 1 })).ok, false);
	const orphaned = parseImported(JSON.stringify({
		providers: [{ id: "p1", base_url: "https://a.test/v1" }],
		models: [{ id: "m1", provider_id: "ghost" }],
	}));
	assert.equal(orphaned.ok, false);
	assert.match(orphaned.error, /不存在的供应商/);
});

test("preset matching and search", () => {
	assert.equal(matchPreset("https://api.deepseek.com/v1").id, "deepseek");
	assert.equal(matchPreset("https://unknown.test/v1"), null);
	assert.equal(matchPreset(""), null);
	assert.ok(searchPresets("deepseek").some((preset) => preset.id === "deepseek"));
	assert.ok(searchPresets("localhost").some((preset) => preset.id === "ollama"));
	assert.equal(searchPresets("").length, 9);
});

test("endpoint concurrency survives export and import", () => {
	const values = sampleValues();
	assert.equal(values.max_concurrent_requests, 16);
	values.max_concurrent_requests = 5;
	assert.equal(normalizeValues(exportPayload(values)).max_concurrent_requests, 5);
});

test("the first provider chooses a default without overriding later selections", () => {
	const empty = normalizeValues({});
	const first = addProvider(empty, { id: "first" }, [{ id: "one" }, { id: "two" }]);
	assert.equal(first.default_model, "one");
	assert.equal(first.models[0].provider_id, "first");
	assert.equal(empty.models.length, 0);
	const next = addProvider(setDefaultModel(first, "two"), { id: "second" }, [{ id: "three" }]);
	assert.equal(next.default_model, "two");
});

test("preset names and probe diagnostics follow the active language", t => {
	t.after(() => useLocale("zh-CN"));
	const preset = matchPreset("http://localhost:11434/v1");
	const failure = { kind: "auth", status: 401, message: "鉴权失败" };
	useLocale("en");
	assert.equal(preset.name, "Ollama (local)");
	assert.match(probeText(failure), /Authentication failed.*401/);
	assert.match(probeText({ kind: "ok", latency_ms: 12 }), /Connected.*12 ms/);
	useLocale("zh-CN");
	assert.equal(preset.name, "Ollama 本地");
	assert.equal(probeText(failure), failure.message);
});
