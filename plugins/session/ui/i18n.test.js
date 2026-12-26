import assert from "node:assert/strict";
import test from "node:test";
import { useLocale } from "./i18n.js";
import { dayBucket } from "./dom.js";
import { friendlyErrorMessage, notify, state, tabTitle } from "./store.js";
import { toolStatusText, turnActivity } from "./tool-state.js";

test("switching language refreshes session labels without translating tool data", t => {
	t.after(() => { useLocale("zh-CN"); notify(""); });
	const result = { text: "原始结果", meta: { exit_code: 2 } };
	notify(() => tabTitle(""));
	useLocale("en");
	assert.equal(state.notice, "New chat");
	assert.equal(dayBucket(Date.now()), "Today");
	assert.match(friendlyErrorMessage("llm_config_invalid"), /Settings.*llm-openai/);
	assert.equal(toolStatusText(result).label, "Failed (exit 2)");
	assert.equal(turnActivity({}, ["file_read"]), "Waiting for tool result · file_read");
	useLocale("zh-CN");
	assert.equal(state.notice, "新会话");
	assert.equal(toolStatusText(result).label, "失败（exit 2）");
	assert.equal(result.text, "原始结果");
});
