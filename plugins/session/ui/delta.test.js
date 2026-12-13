import assert from "node:assert/strict";
import test from "node:test";
import { sessionState } from "./session-state.js";
import { refreshCurrent, state } from "./store.js";

test("catch up every page without losing the older history button", async (t) => {
	const id = "s-delta";
	sessionState.reset(id);
	state.sessionId = id;
	const initial = [{ seq: 3 }];
	sessionState.installFacts(initial, { total: 3, hasMore: true });
	sessionState.installMessages(initial, { total: 3, hasMore: true });
	const requests = { messages: [], facts: [] };
	const previous = globalThis.LiteHarness;
	t.after(() => { globalThis.LiteHarness = previous; });
	globalThis.LiteHarness = {
		call: async (_, kind, { after_seq: after, limit }) => {
			if (kind === "info") return { session_id: id };
			requests[kind].push(after);
			const count = Math.min(404 - after, limit);
			const rows = Array.from({ length: count }, (_, i) => ({ seq: after + i + 1 }));
			return { [kind]: rows, total: 404, has_more: after + count < 404 };
		},
	};
	await refreshCurrent();
	for (const kind of ["messages", "facts"]) {
		assert.deepEqual(requests[kind], [3, 203, 403]);
		assert.equal(state[kind].length, 402);
		assert.equal(state[kind].at(-1).seq, 404);
		assert.equal(state[kind + "HasMore"], true);
	}
	sessionState.assertInvariants();
});
