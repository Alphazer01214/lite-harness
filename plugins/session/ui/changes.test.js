import test from "node:test";
import assert from "node:assert/strict";
import { applySessionChanges, refreshSessions, state } from "./store.js";
import { sessionState } from "./session-state.js";

const flush = () => new Promise(resolve => setImmediate(resolve));
const summary = (revision, id = "active") => ({
	session_id: id, history_id: "a", workspace: "ws", revision,
	fact_count: revision, message_count: revision, last_ts: revision,
});

function setup(t) {
	const old = globalThis.LiteHarness;
	t.after(() => { globalThis.LiteHarness = old; });
	sessionState.reset("active");
	sessionState.installFacts([{ seq: 1 }], { total: 1 });
	sessionState.installMessages([{ seq: 1 }], { total: 1 });
	Object.assign(state, { sessionId: "active", workspace: "ws", meta: summary(1), sessions: [summary(1)] });
	sessionState.applyTo(state);
	const requests = [];
	globalThis.LiteHarness = {
		call: async (_, method, payload) => {
			requests.push([method, payload.session_id, payload.after_seq]);
			const seq = (payload.after_seq || 0) + 1;
			return { [method]: [{ seq, text: "new" }], total: seq };
		},
	};
	return requests;
}

test("only the active session fetches a delta, stale and duplicate pushes are quiet", async t => {
	const calls = setup(t);
	applySessionChanges({ sessions: [summary(2), summary(9, "background")] });
	await flush();
	applySessionChanges({ sessions: [summary(2), summary(1)] });
	await flush();
	assert.deepEqual(calls, [["messages", "active", 1], ["facts", "active", 1]]);
	assert.equal(state.meta.revision, 2);
	assert.equal(state.sessions[0].session_id, "background");
	assert.equal(state.messages.length, 2);
});

test("a notification during a read catches up from the committed cursor", async t => {
	const calls = setup(t);
	const original = globalThis.LiteHarness.call;
	const gate = Promise.withResolvers();
	globalThis.LiteHarness.call = async (...args) => {
		if (args[1] === "facts") await gate.promise;
		return original(...args);
	};
	applySessionChanges({ sessions: [summary(2)] });
	applySessionChanges({ sessions: [summary(3)] });
	await flush();
	gate.resolve();
	await flush();
	assert.equal(state.messages.length, 3);
	assert.equal(state.facts.length, 3);
	assert.deepEqual(calls.map(x => x[2]), [1, 1, 2, 2]);
});

test("rollback with reused sequence replaces both views", async t => {
	const calls = setup(t);
	const change = { ...summary(2), history_id: "b", message_count: 1, fact_count: 1 };
	const original = globalThis.LiteHarness.call;
	globalThis.LiteHarness.call = async (...args) => args[1] === "info" ? change : original(...args);
	applySessionChanges({ sessions: [change] });
	await flush();
	assert.equal(state.messages[0].text, "new");
	assert.equal(state.facts[0].text, "new");
	assert.deepEqual(calls.map(x => x[2]), [undefined, undefined]);
});

test("in-flight list does not revert updates or resurrect deleted rows", async t => {
	setup(t);
	const gate = Promise.withResolvers();
	globalThis.LiteHarness.call = () => gate.promise;
	const done = refreshSessions();
	applySessionChanges({ sessions: [summary(5, "other")], deleted: ["old"] });
	gate.resolve({ sessions: [summary(1), summary(1, "old")] });
	await done;
	assert.deepEqual(state.sessions.map(x => x.session_id), ["other", "active"]);
});
