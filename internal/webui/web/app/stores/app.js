import { stateLabel, t } from "../i18n/index.js";

const SUMMARY_ORDER = ["active", "inactive", "loading", "stopping", "failed", "missing"];
const WIDTH_LIMITS = Object.freeze({
	left: Object.freeze([180, 480]),
	right: Object.freeze([200, 640]),
});
const DEFAULT_WIDTHS = Object.freeze({ left: 232, right: 280 });
const UNAVAILABLE_STATES = new Set(["inactive", "failed", "stopping"]);

function clampWidth(side, width) {
	const limits = WIDTH_LIMITS[side];
	const value = Math.round(Number(width));
	if (!limits) return Number.isFinite(value) ? value : 0;
	if (!Number.isFinite(value)) return DEFAULT_WIDTHS[side];
	return Math.min(limits[1], Math.max(limits[0], value));
}

function readStoredWidth(side) {
	try {
		const raw = globalThis.localStorage?.getItem(`liteharness.layout.${side}`);
		if (raw === null || raw === undefined || raw === "") return DEFAULT_WIDTHS[side];
		return clampWidth(side, raw);
	} catch {
		return DEFAULT_WIDTHS[side];
	}
}

function diagnosticKey(diagnostic) {
	return [diagnostic?.plugin ?? "", diagnostic?.path ?? "", diagnostic?.code ?? ""].join("\u0000");
}

export function mountKey(mount) {
	return `${mount?.plugin ?? ""}:${mount?.id ?? ""}`;
}

export class AppStore {
	app = { version: "", releases_url: "" };
	plugins = [];
	mounts = [];
	serverDiagnostics = [];
	localDiagnostics = [];
	selectedPlugin = "";
	selectedInstances = new Map();
	actionStatus = { message: "", kind: "info" };
	leftWidth = readStoredWidth("left");
	rightWidth = readStoredWidth("right");

	#listeners = new Set();

	subscribe(listener) {
		this.#listeners.add(listener);
		return () => this.#listeners.delete(listener);
	}

	#notify() {
		for (const listener of [...this.#listeners]) listener();
	}

	setBootstrap(payload) {
		this.app = {
			desktop: Boolean(payload?.app?.desktop),
			version: String(payload?.app?.version ?? ""),
			releases_url: String(payload?.app?.releases_url ?? ""),
		};
		this.plugins = Array.isArray(payload?.plugins) ? payload.plugins : [];
		this.mounts = Array.isArray(payload?.mounts) ? payload.mounts : [];
		this.serverDiagnostics = Array.isArray(payload?.diagnostics) ? payload.diagnostics : [];
		if (!this.plugins.some((plugin) => plugin?.name === this.selectedPlugin)) {
			this.selectedPlugin = "";
		}
		for (const [name, instanceID] of [...this.selectedInstances]) {
			const plugin = this.plugins.find((item) => item?.name === name);
			const instances = Array.isArray(plugin?.instances) ? plugin.instances : [];
			if (!instances.some((instance) => instance?.instance_id === instanceID)) {
				this.selectedInstances.delete(name);
			}
		}
		this.#notify();
	}

	plugin(name) {
		return this.plugins.find((item) => item?.name === name) || null;
	}

	mountsForSlot(slotName) {
		const unavailable = new Set(
			this.plugins
				.filter((plugin) => UNAVAILABLE_STATES.has(plugin?.state))
				.map((plugin) => plugin.name),
		);
		return this.mounts.filter((spec) => {
			if (spec?.slot !== slotName) return false;
			const plugin = spec?.mount?.plugin ?? spec?.plugin;
			return !unavailable.has(plugin);
		});
	}

	setSelectedPlugin(name) {
		const next = String(name || "");
		if (next === this.selectedPlugin) return;
		this.selectedPlugin = next;
		if (this.actionStatus.plugin) this.actionStatus = {};
		this.#notify();
	}

	setSelectedInstance(pluginName, instanceID) {
		if (!pluginName) return;
		this.selectedInstances.set(pluginName, String(instanceID || ""));
		this.#notify();
	}

	setActionStatus(message, kind = "info", plugin = "") {
		if (plugin && plugin !== (this.selectedPlugin || this.plugins[0]?.name)) return;
		this.actionStatus = { message, kind, plugin };
		this.#notify();
	}

	addLocalDiagnostic(diagnostic) {
		if (!diagnostic) return;
		this.localDiagnostics.push(diagnostic);
		this.#notify();
	}

	diagnostics() {
		const merged = new Map();
		for (const diagnostic of [...this.serverDiagnostics, ...this.localDiagnostics]) {
			const key = diagnosticKey(diagnostic);
			const existing = merged.get(key);
			if (existing) {
				existing.count += 1;
				continue;
			}
			merged.set(key, { ...diagnostic, count: 1 });
		}
		return [...merged.values()];
	}

	summary() {
		if (this.plugins.length === 0) return t("count", { n: 0 });
		const counts = new Map();
		for (const plugin of this.plugins) {
			const state = plugin?.missing ? "missing" : (plugin?.state || "inactive");
			counts.set(state, (counts.get(state) || 0) + 1);
		}
		const parts = [t("count", { n: this.plugins.length })];
		for (const state of SUMMARY_ORDER) {
			const count = counts.get(state) || 0;
			if (count > 0) parts.push(`${count} ${stateLabel(state)}`);
		}
		return parts.join(" · ");
	}

	resetWidths() {
		for (const side of ["left", "right"]) this.setWidth(side, DEFAULT_WIDTHS[side], true);
	}

	setWidth(side, width, persist = false) {
		if (side !== "left" && side !== "right") return;
		const next = clampWidth(side, width);
		if (side === "left") this.leftWidth = next;
		else this.rightWidth = next;
		if (persist) {
			try {
				globalThis.localStorage?.setItem(`liteharness.layout.${side}`, String(next));
			} catch {
				// Width persistence is best effort.
			}
		}
		this.#notify();
	}
}
