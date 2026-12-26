import assert from "node:assert/strict";
import test from "node:test";
import { closeIdleTabs, newChat, selectSession, state } from "./store.js";

function setup(t) {
	const previous = globalThis.LiteHarness;
	t.after(() => { globalThis.LiteHarness = previous; });
	newChat();
	const id = t.name;
	const info = { session_id: id, history_id: "original", workspace: "tmp", fact_count: 2, message_count: 1 };
	const files = [{ mime: "image/png", data: "AAAA" }];
	const facts = [{ seq: 1, type: "turn_start" }, { seq: 2, type: "message", role: "user", text_content: id, files }];
	Object.assign(state, { workspace: "tmp", sessions: [info], tabs: [] });
	const reads = [];
	globalThis.LiteHarness = {
		async call(_, kind, { after_seq }) {
			if (kind === "info") return info;
			reads.push([kind, after_seq]);
			if (kind === "facts") return {
				facts: facts.filter(row => row.seq > (after_seq || 0)), total: info.fact_count,
				has_more: facts.length < info.fact_count, history_id: info.history_id,
			};
			return { messages: [{ seq: 3, role: "assistant", text: "new" }], total: info.message_count };
		},
	};
	return { id, reads, info, facts, files };
}

test("image session shares one snapshot and resumes immediately before delta resolves", async t => {
	const { id, reads, info, facts, files } = setup(t);
	await selectSession(id);
	assert.deepEqual(reads, [["facts", undefined]]);
	assert.equal(state.messages[0].files, files);
	assert.equal(state.messages[0].text, id);
	newChat();
	info.message_count++;
	info.fact_count++;
	facts.push({ seq: 3, type: "message", role: "assistant", text_content: "new" });
	const switched = selectSession(id);
	assert.equal(state.messages[0].files, files);
	await switched;
	assert.deepEqual(state.messages.map(m => m.text), [id, "new"]);
	assert.deepEqual(reads.slice(1), [["messages", 2], ["facts", 2]]);
});

test("a changed history cannot restore cached attachments from reused sequence numbers", async t => {
	const { id, info, facts } = setup(t);
	await selectSession(id);
	newChat();
	info.history_id = "replacement";
	facts[1] = { seq: 2, type: "message", role: "user", text_content: "changed" };
	const switched = selectSession(id);
	assert.equal(state.messages.length, 0);
	await switched;
	assert.equal(state.messages[0].text, "changed");
	assert.equal(state.messages[0].files, undefined);
});

test("leaving during a snapshot releases loading flags and ignores its late completion", async t => {
	const { id } = setup(t);
	const gate = Promise.withResolvers();
	const read = globalThis.LiteHarness.call;
	globalThis.LiteHarness.call = async (...args) => {
		if (args[1] === "facts") await gate.promise;
		return read(...args);
	};
	const pending = selectSession(id);
	assert.equal(state.loading.messages, true);
	newChat();
	assert.equal(state.loading.messages, false);
	assert.equal(state.loading.facts, false);
	gate.resolve();
	await pending;
	assert.equal(state.sessionId, "");
	assert.equal(state.messages.length, 0);
});

test("a partial facts page preserves the older messages button", async t => {
	const { id, info, facts, reads } = setup(t);
	facts.shift();
	info.message_count = 2;
	await selectSession(id);
	assert.equal(state.messagesHasMore, true);
	assert.equal(state.messageCount, 2);
	assert.deepEqual(reads, [["facts", undefined]]);
});

test("rapidly reopening the same version shares an in-flight image read", async t => {
	const { id, info, reads } = setup(t);
	info.revision = 2;
	const gate = Promise.withResolvers();
	const read = globalThis.LiteHarness.call;
	globalThis.LiteHarness.call = async (...args) => {
		if (args[1] === "facts") await gate.promise;
		return read(...args);
	};
	const first = selectSession(id);
	newChat();
	const second = selectSession(id);
	gate.resolve();
	await Promise.all([first, second]);
	assert.deepEqual(reads, [["facts", undefined]]);
	assert.equal(state.messages[0].text, id);
	assert.equal(state.loading.messages, false);
});

test("close all retains active work and never removes session records", async t => {
	const { id } = setup(t);
	state.tabs = [id, "other", ""];
	state.sessionId = id;
	state.turns.set("s:" + id, { status: "streaming", key: "s:" + id });
	t.after(() => state.turns.clear());
	await closeIdleTabs();
	assert.deepEqual(state.tabs, [id]);
	assert.equal(state.sessionId, id);
	state.turns.clear();
	await closeIdleTabs();
	assert.deepEqual(state.tabs, []);
	assert.equal(state.sessionId, "");
	assert.equal(state.sessions[0].session_id, id);
});
