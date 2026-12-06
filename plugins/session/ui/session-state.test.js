import test from "node:test";
import assert from "node:assert/strict";
import { SessionState } from "./session-state.js";

function fact(seq, type = "message") {
	return { seq, type, role: "assistant", text_content: `f${seq}` };
}

test("install snapshot is atomic and duplicate merge is idempotent", () => {
	const state = new SessionState();
	state.reset("s1");
	state.installFacts([fact(1), fact(2), fact(3)], { total: 10, hasMore: true });
	assert.deepEqual(state.factsView().map((item) => item.seq), [1, 2, 3]);
	assert.equal(state.factsCursor, 3);
	assert.equal(state.factsTotal, 10);
	assert.equal(state.factsHasMore, true);

	assert.equal(state.mergeFacts([fact(2), fact(3)]), 0);
	assert.equal(state.mergeFacts([fact(4)]), 1);
	assert.deepEqual(state.factsView().map((item) => item.seq), [1, 2, 3, 4]);
	assert.equal(state.factsCursor, 4);
	assert.equal(state.factsGap, false);
});

test("fact gap is detected but does not drop data", () => {
	const state = new SessionState();
	state.reset("s1");
	state.installFacts([fact(1), fact(2)], { total: 2 });
	state.mergeFacts([fact(5)]);
	assert.equal(state.factsGap, true);
	assert.deepEqual(state.factsView().map((item) => item.seq), [1, 2, 5]);
	assert.equal(state.factsCursor, 5);
});

test("message merge and prepend keep order without duplicates", () => {
	const state = new SessionState();
	state.reset("s1");
	state.installMessages(
		[
			{ seq: 4, role: "assistant", text: "a" },
			{ seq: 6, role: "user", text: "b" },
		],
		{ total: 5, hasMore: true },
	);
	assert.deepEqual(state.messagesView().map((item) => item.seq), [4, 6]);
	assert.equal(state.messagesCursor, 6);

	state.prependMessages([
		{ seq: 2, role: "user", text: "old" },
		{ seq: 4, role: "assistant", text: "a" },
	]);
	assert.deepEqual(state.messagesView().map((item) => item.seq), [2, 4, 6]);
	assert.equal(state.messagesBySeq.size, 3);
	assert.equal(state.messagesTotal, 5);
});

test("reset increments epoch and clears normalized state", () => {
	const state = new SessionState();
	state.reset("s1");
	const epoch = state.epoch;
	state.installFacts([fact(1)], { total: 1 });
	state.reset("s2");
	assert.equal(state.epoch, epoch + 1);
	assert.equal(state.sessionId, "s2");
	assert.equal(state.factsBySeq.size, 0);
	assert.equal(state.factsCursor, 0);
	assert.equal(state.isCurrent(epoch, "s1"), false);
	assert.equal(state.isCurrent(state.epoch, "s2"), true);
});

test("applyTo produces the legacy derived view", () => {
	const state = new SessionState();
	state.reset("s1");
	state.installFacts([fact(2), fact(1)], { total: 2 });
	state.installMessages([{ seq: 1, role: "user", text: "hi" }], { total: 3 });
	const target = {};
	state.applyTo(target);
	assert.deepEqual(target.facts.map((item) => item.seq), [1, 2]);
	assert.equal(target.factsTotal, 2);
	assert.equal(target.messageCount, 3);
	assert.equal(target.messages[0].text, "hi");
	state.assertInvariants();
});
