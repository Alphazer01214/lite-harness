import assert from "node:assert/strict";
import test from "node:test";
import { pairTools, toolStatusText, turnActivity } from "./tool-state.js";

const assistant = (step, ids) => ({
	role: "assistant",
	meta: { step, turn_id: "turn" },
	tool_calls: ids.map(id => ({ id, function_call: { name: "read_" + id } })),
});
const result = (id, text) => ({ role: "tool", tool_call_id: id, text });
const live = { status: "streaming", turnId: "turn", progress: { step: 2 } };

test("reused call ids stay within the originating model step", () => {
	const first = assistant(1, ["x", "y"]);
	const second = assistant(2, ["x", "y"]);
	const messages = [first, result("x", "old"), second, result("x", "new")];
	const { groups, pending, paired } = pairTools(messages, live);
	assert.equal(paired.size, 2);
	assert.equal(groups.get(first)[0].result.text, "old");
	assert.equal(groups.get(second)[0].result.text, "new");
	assert.equal(groups.get(first)[1].pending, false);
	assert.equal(groups.get(second)[1].pending, true);
	assert.deepEqual(pending, ["read_y"]);
	assert.match(turnActivity(live, pending), /read_y/);
});

test("a cancelled turn or a new model step never leaves an old spinner", () => {
	const call = assistant(1, ["x"]);
	for (const turn of [null, live, { ...live, status: "stopped" }, { ...live, turnId: "next" }]) {
		const { groups, pending } = pairTools([call], turn);
		assert.equal(pending.length, 0);
		assert.equal(toolStatusText(null, groups.get(call)[0].pending).kind, "unknown");
	}
	const orphan = result("x", "own row");
	assert.equal(pairTools([call, { role: "user" }, orphan], live).paired.has(orphan), false);
});

test("structured tool outcomes take precedence over output text", () => {
	assert.equal(toolStatusText({ text: "ok", meta: { is_error: true } }).kind, "error");
	assert.equal(toolStatusText({ text: "Error: example", meta: { is_error: false } }).kind, "ok");
	assert.equal(toolStatusText({ text: "exit_code: 1", meta: { is_error: false } }).kind, "ok");
	assert.equal(toolStatusText({ text: "exit_code: 2" }).kind, "error");
	assert.match(toolStatusText({ meta: { truncated: true } }).label, /截断/);
	assert.equal(turnActivity({ status: "stopping" }, ["a"]), "正在停止");
	assert.equal(turnActivity(live, []), "等待模型响应");
});
