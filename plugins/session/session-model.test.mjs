import assert from "node:assert/strict";
import test from "node:test";

import {
	state,
	selectedModelForTurn,
	modelSupportsVision,
	setSelectedModel,
	normalizeImageAttachments,
} from "./ui/store.js";

function resetModelState() {
	state.selectedModel = "";
	state.defaultModel = "";
	state.meta = null;
	state.modelTouched = false;
	state.pendingRollbackSeq = 0;
	state.models = [];
}

test("selectedModelForTurn prioritizes user selection over session meta", () => {
	resetModelState();
	state.selectedModel = "model-b";
	state.meta = { model: "model-a" };
	assert.equal(selectedModelForTurn(), "model-b");

	// 用户未选择时回落到会话 meta。
	resetModelState();
	state.meta = { model: "model-a" };
	assert.equal(selectedModelForTurn(), "model-a");

	// 都没有时用默认模型。
	resetModelState();
	state.defaultModel = "model-c";
	assert.equal(selectedModelForTurn(), "model-c");
});

test("setSelectedModel marks the choice as touched", () => {
	resetModelState();
	setSelectedModel("model-b");
	assert.equal(state.selectedModel, "model-b");
	assert.equal(state.modelTouched, true);
});

test("modelSupportsVision reads the model catalog", () => {
	resetModelState();
	state.models = [
		{ id: "text-model", capabilities: { vision: false } },
		{ id: "vision-model", capabilities: { vision: true } },
	];
	assert.equal(modelSupportsVision("vision-model"), true);
	assert.equal(modelSupportsVision("text-model"), false);
	assert.equal(modelSupportsVision("unknown"), false);
	// 缺省 capabilities 视为不支持。
	state.models = [{ id: "bare" }];
	assert.equal(modelSupportsVision("bare"), false);
});

test("normalizeImageAttachments accepts structured images and rejects others", async () => {
	const ok = await normalizeImageAttachments([
		{ name: "a.png", mime: "image/png", data: "aGk=" },
	]);
	assert.equal(ok.length, 1);
	assert.equal(ok[0].data, "aGk=");

	// 非图片结构化附件被静默过滤。
	const filtered = await normalizeImageAttachments([
		{ name: "a.txt", mime: "text/plain", data: "aGk=" },
	]);
	assert.deepEqual(filtered, []);

	// 原生 File 非 image/* 直接报错。
	await assert.rejects(
		() => normalizeImageAttachments([{ name: "a.txt", type: "text/plain", size: 1 }]),
		/仅支持图片附件/,
	);

	// 空输入返回空数组。
	assert.deepEqual(await normalizeImageAttachments([]), []);
});
