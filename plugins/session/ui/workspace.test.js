import assert from "node:assert/strict";
import test from "node:test";
import {
	addWorkspace, clearError, currentTurn, notify, removeWorkspace, renameWorkspace, state,
} from "./store.js";

const first = { path: "/one", name: "One" };
const second = { path: "/two", name: "Two" };

function setup(t, call) {
	const previous = globalThis.LiteHarness;
	globalThis.LiteHarness = { call };
	Object.assign(state, {
		workspace: first.path, workspaces: [first, second], sessionId: "s1", tabs: ["s1"],
		sessions: [{ session_id: "s1", workspace: first.path }], turns: new Map(),
	});
	t.after(() => {
		globalThis.LiteHarness = previous;
		notify("");
		clearError();
	});
}

test("renaming keeps the current session and uses the saved name", async t => {
	setup(t, async (cap, method, params) => {
		assert.deepEqual([cap, method, params], ["workspace", "update", { path: "/one", name: "Project" }]);
		return { workspace: { ...first, name: "Project" } };
	});
	assert.equal(await renameWorkspace(first.path, " Project "), true);
	assert.equal(state.workspaces[0].name, "Project");
	assert.equal(state.sessionId, "s1");
	assert.deepEqual(state.tabs, ["s1"]);
});

test("removal follows the server selection, clears the last workspace and restores history on add", async t => {
	setup(t, async (cap, method, params) => {
		if (cap === "session" && method === "list") {
			return { sessions: [{ session_id: params.workspace === first.path ? "s1" : "s2" }] };
		}
		if (method === "delete") {
			return { deleted: true, path: params.path, selected: params.path === first.path ? second.path : "" };
		}
		assert.equal(method, "create");
		return { workspace: first, selected: first.path, created: true };
	});
	state.turns.set("new:1", { key: "new:1", workspace: first.path });
	await removeWorkspace(first.path);
	assert.equal(state.workspace, second.path);
	assert.deepEqual(state.sessions, [{ session_id: "s2" }]);
	assert.equal(currentTurn(), null);
	await removeWorkspace(second.path);
	assert.equal(state.workspace, "");
	assert.equal(state.sessionId, "");
	assert.deepEqual(state.tabs, []);
	assert.deepEqual(state.sessions, []);
	assert.deepEqual(state.workspaces, []);
	await addWorkspace(first.path);
	assert.equal(state.workspace, first.path);
	assert.deepEqual(state.sessions, [{ session_id: "s1" }]);
});

test("failed removal keeps selection, sessions and tabs", async t => {
	setup(t, async () => { throw new Error("write failed"); });
	assert.equal(await removeWorkspace(first.path), false);
	assert.match(state.error, /write failed/);
	assert.equal(state.workspace, first.path);
	assert.equal(state.sessions[0].session_id, "s1");
	assert.deepEqual(state.tabs, ["s1"]);
	assert.equal(state.loading.workspace, false);
});
