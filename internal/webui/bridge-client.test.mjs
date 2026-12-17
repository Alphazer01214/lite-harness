import assert from "node:assert/strict";
import test from "node:test";
import { BridgeClient } from "./web/app/bridge/client.js";

test("background jobs keep their results and resume on the same connection", async t => {
	const sent = [];
	const socket = { readyState: 1, send: raw => sent.push(JSON.parse(raw)), close() {} };
	const ids = [];
	let connections = 0;
	const client = new BridgeClient({
		webSocketFactory() { connections++; return socket; },
		fetchImpl: async (_, options) => {
			ids.push(JSON.parse(options.body).id);
			return new Response("{}", { status: 202 });
		},
	});
	t.after(() => client.close());
	client.connect();
	const incoming = frame => socket.onmessage({ data: JSON.stringify(frame) });
	socket.onopen();
	incoming({ type: "hello" });
	const received = [];
	const jobs = ["a", "b"].map(task => client.call("worker", "start", { task }, e => received.push(e)));
	await new Promise(resolve => setImmediate(resolve));
	const [a, b] = ids;
	const push = (id, frame) => incoming({ channel: "call:" + id, call_id: id, ...frame });
	push(a, { type: "event", seq: 1, event: "one" });
	client.setCallDetail(a, false);
	assert.deepEqual(sent.at(-1), { type: "subscribe", channel: "call:" + a, result_only: true, after: 1 });
	client.setCallDetail(b, false);
	push(b, { type: "result", response: { payload: "B" } });
	client.setCallDetail(a, true);
	assert.deepEqual(sent.at(-1), { type: "subscribe", channel: "call:" + a, after: 1 });
	push(a, { type: "event", seq: 1, event: "duplicate" });
	push(a, { type: "event", seq: 2, event: "two" });
	push(a, { type: "result", response: { payload: "A" } });
	assert.deepEqual(await Promise.all(jobs), ["A", "B"]);
	assert.deepEqual(received, ["one", "two"]);
	assert.equal(connections, 1);
});
