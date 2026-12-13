import assert from "node:assert/strict";
import test from "node:test";
import { FollowUps } from "./follow-ups.js";
import { sessionState } from "./session-state.js";
import {
	beginRollback, cancelRollback, currentTurn, followUpsActive, newChat, pauseFollowUps,
	pendingFollowUps, queueFollowUp, removeFollowUp, resumeFollowUps, selectSession,
	sendTurn, state, stopTurn,
} from "./store.js";

const flush = () => new Promise(resolve => setImmediate(resolve));

function setup(t) {
	const previous = globalThis.LiteHarness;
	const sessions = [t.name, t.name + "-other"].map(session_id => ({ session_id, workspace: "ws", model: "m" }));
	const id = sessions[0].session_id;
	sessionState.reset(id);
	Object.assign(state, { sessionId: id, workspace: "ws", meta: sessions[0], tabs: [id], pendingRollbackSeq: 0 });
	const requests = [];
	globalThis.LiteHarness = {
		call: async (_, method, payload, event) => {
			switch (method) {
			case "turn": {
				const request = Promise.withResolvers();
				requests.push({ ...request, payload, event, finish: () => request.resolve({ session_id: payload.session_id }) });
				return request.promise;
			}
			case "cancel": return {};
			case "list": return { sessions };
			case "info": return sessions.find(s => s.session_id === payload.session_id);
			case "facts": case "messages": return { [method]: [], total: 0 };
			default: throw new Error(method);
			}
		},
	};
	t.after(async () => {
		pauseFollowUps();
		for (const request of requests) request.finish();
		await flush();
		state.turns.clear();
		globalThis.LiteHarness = previous;
	});
	return { id, requests };
}

test("only pending text survives reload, even with duplicate entries", () => {
	const saved = new Map();
	const storage = {
		getItem: key => saved.get(key),
		setItem: (key, value) => saved.set(key, value),
		removeItem: key => saved.delete(key),
	};
	const q = new FollowUps(storage);
	q.add("a", "same");
	q.add("a", "same");
	q.add("b", "other");
	const item = q.items("a")[1];
	assert.ok(q.remove("a", item));
	assert.equal(q.remove("a", item), false);
	assert.deepEqual(new FollowUps(storage).items("a"), [{ text: "same" }]);
	q.clear("a");
	assert.deepEqual(new FollowUps(storage).items("a"), []);
	assert.deepEqual(q.items("b"), [{ text: "other" }]);
	storage.setItem = () => { throw new Error("quota"); };
	q.add("b", "more");
	assert.equal(q.items("b").length, 2);
	assert.deepEqual(new FollowUps(storage).items("b"), []);
});

test("successful turns drain exactly one follow-up at a time", async t => {
	const { id, requests } = setup(t);
	assert.equal(queueFollowUp("idle"), false);
	const sent = sendTurn("start");
	assert.ok(queueFollowUp(" next "));
	assert.ok(queueFollowUp("skip"));
	assert.ok(queueFollowUp("last"));
	removeFollowUp(pendingFollowUps()[1]);
	assert.equal(requests.length, 1);
	requests[0].finish();
	await sent;
	assert.equal(requests[1].payload.user_input, "next");
	assert.equal(requests[1].payload.session_id, id);
	assert.equal(requests[1].payload.model, "m");
	assert.equal(currentTurn().userText, "next");
	assert.equal(pendingFollowUps().length, 1);
	requests[1].finish();
	await flush();
	assert.equal(requests[2].payload.user_input, "last");
	assert.equal(new Set(requests.map(r => r.payload.request_id)).size, 3);
	requests[2].finish();
	await flush();
	assert.equal(currentTurn(), null);
	assert.equal(pendingFollowUps().length, 0);
});

test("a new step discards blocked drafts and ignores delayed progress and older messages", async t => {
	const { requests } = setup(t);
	const sent = sendTurn("start");
	const { event, payload } = requests[0];
	const step = n => event({ method: "progress", payload: { step: n } });
	const chunk = delta => event({ method: "chunk", payload: { channel: "content", delta } });
	step(1);
	chunk("premature");
	event({ method: "chunk", payload: { channel: "thinking", delta: "first" } });
	const original = globalThis.LiteHarness.call;
	globalThis.LiteHarness.call = async (...args) => args[1] === "messages" ? {
		total: 1, messages: [{ seq: 1, role: "assistant", text: "same", meta: { request_id: payload.request_id, step: 1 } }],
	} : original(...args);
	step(2);
	chunk("same answer");
	step(2);
	step(1);
	await flush();
	assert.equal(currentTurn().progress.step, 2);
	assert.equal(currentTurn().assistantReasoning, "");
	assert.equal(currentTurn().assistantText, "same answer");
	requests[0].finish();
	await sent;
});

test("turn failure pauses remaining items and resume cannot consume rollback", async t => {
	const { requests } = setup(t);
	const sent = sendTurn("start");
	queueFollowUp("next");
	requests[0].reject(new Error("failed"));
	await sent;
	assert.equal(followUpsActive(), false);
	beginRollback(4);
	resumeFollowUps();
	assert.equal(requests.length, 1);
	assert.equal(state.pendingRollbackSeq, 4);
	cancelRollback();
	resumeFollowUps();
	resumeFollowUps();
	assert.equal(requests.length, 2);
	assert.equal(requests[1].payload.rollback_seq, undefined);
	assert.equal(pendingFollowUps().length, 0);
});

test("stop pauses even if the server returns success", async t => {
	const { requests } = setup(t);
	const sent = sendTurn("start");
	queueFollowUp("later");
	await stopTurn();
	assert.equal(queueFollowUp("stopping"), false);
	requests[0].finish();
	await sent;
	assert.equal(requests.length, 1);
	assert.equal(pendingFollowUps().length, 1);
});

test("switching sessions disarms the old queue and never steals a new chat", async t => {
	const { id, requests } = setup(t);
	const sent = sendTurn("start");
	queueFollowUp("later");
	await selectSession(id + "-other");
	assert.deepEqual(pendingFollowUps(), []);
	await selectSession(id);
	assert.equal(followUpsActive(), false);
	assert.equal(pendingFollowUps()[0].text, "later");
	newChat();
	state.modelTouched = true;
	requests[0].finish();
	await sent;
	assert.equal(state.sessionId, "");
	assert.equal(state.modelTouched, true);
	assert.equal(requests.length, 1);
});

test("manual submit during old turn cleanup preserves the new turn", async t => {
	const { requests } = setup(t);
	const sent = sendTurn("old");
	queueFollowUp("later");
	const original = globalThis.LiteHarness.call;
	const loading = Promise.withResolvers();
	globalThis.LiteHarness.call = async (...args) => {
		if (args[1] === "list") await loading.promise;
		return original(...args);
	};
	requests[0].finish();
	await flush();
	const next = sendTurn("manual");
	loading.resolve();
	await sent;
	assert.equal(currentTurn().userText, "manual");
	assert.equal(followUpsActive(), false);
	requests[1].finish();
	await next;
	assert.equal(requests.length, 2);
	assert.equal(pendingFollowUps().length, 1);
});

test("manual pause survives new items until explicit continuation", async t => {
	const { requests } = setup(t);
	const sent = sendTurn("start");
	queueFollowUp("later");
	pauseFollowUps();
	queueFollowUp("again");
	assert.equal(followUpsActive(), false);
	resumeFollowUps();
	assert.equal(followUpsActive(), true);
	pauseFollowUps();
	requests[0].finish();
	await sent;
	assert.equal(requests.length, 1);
});

test("disconnect pauses items added while checking host state, even after successful replay", async t => {
	const { requests } = setup(t);
	const lookup = Promise.withResolvers();
	const watch = Promise.withResolvers();
	globalThis.LiteHarness.listCalls = () => lookup.promise;
	globalThis.LiteHarness.watchCall = async (_, onFrame) => onFrame(await watch.promise);
	const sent = sendTurn("start");
	currentTurn().callId = "running";
	requests[0].reject(new Error("stream disconnected"));
	await flush();
	assert.ok(queueFollowUp("later"));
	lookup.resolve({ calls: [{ call_id: "running", status: "running" }] });
	await sent;
	assert.ok(currentTurn().recovered);
	resumeFollowUps();
	assert.equal(followUpsActive(), false);
	watch.resolve({ type: "result", status: "done" });
	await flush();
	assert.equal(currentTurn(), null);
	assert.equal(requests.length, 1);
	assert.equal(pendingFollowUps()[0].text, "later");
});
