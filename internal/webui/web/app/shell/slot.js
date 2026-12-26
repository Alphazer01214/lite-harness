import { pluginText, applyPluginLocale } from "../i18n/index.js";
import { watchPreferences } from "../preferences.js";
import { LitElement, css, html } from "/platform/ui/lit.js";
import { mountKey } from "../stores/app.js";

const WHEN_DEFINED_TIMEOUT_MS = 10_000;
const TAB_STORAGE_PREFIX = "liteharness.tab.";
const RESYNC_RETRY_DELAYS = [0, 250, 500, 1000, 2000];
const HOST_OVERLAY_TAGS = ["sandbox-confirm"];

export class LaSlot extends LitElement {
	static properties = {
		slotName: { attribute: "slot-name", type: String },
		mounts: { attribute: false },
		registry: { attribute: false },
		plugins: { attribute: false },
		onDiagnostic: { attribute: false },
	};

	static styles = css`
		:host {
			display: flex;
			flex-direction: column;
			min-width: 0;
			min-height: 0;
			background: var(--la-bg);
		}
		.slot-tabs {
			display: flex;
			align-items: center;
			gap: 2px;
			flex: none;
			padding: 6px 10px;
			border-bottom: 1px solid var(--la-border);
			background: var(--la-sidebar);
			overflow-x: auto;
			scrollbar-width: none;
		}
		.slot-tabs::-webkit-scrollbar { display: none; }
		.slot-tabs[hidden] { display: none; }
		.slot-tabs button {
			border: 1px solid transparent;
			border-radius: 8px;
			background: transparent;
			color: var(--la-muted);
			padding: 4px 10px;
			font: inherit;
			font-size: 12px;
			cursor: pointer;
			white-space: nowrap;
		}
		.slot-tabs button:hover {
			background: var(--la-hover);
			color: var(--la-text);
		}
		.slot-tabs button.active {
			background: var(--la-panel);
			border-color: var(--la-border);
			color: var(--la-text);
			box-shadow: 0 1px 2px rgba(15, 23, 42, 0.05);
		}
		.slot-tabs button:focus-visible {
			outline: 2px solid var(--la-ring);
			outline-offset: 1px;
		}
		.slot-members {
			flex: 1;
			min-height: 0;
			display: flex;
			flex-direction: column;
			overflow: hidden;
		}
		.slot-members > * {
			min-height: 0;
		}
		:host([slot-name="bottom"]) .slot-members {
			flex-direction: row;
			align-items: center;
			gap: 6px;
			padding: 4px 10px;
			border-top: 1px solid var(--la-border);
			background: var(--la-sidebar);
			overflow-x: auto;
		}
		:host([slot-name="bottom"]) .slot-members > * {
			flex: none;
			height: auto;
		}
	`;

	#entries = new Map();
	#entryLoads = new Map();
	#tabOrder = new Map();
	#generation = 0;
	#activeKey = "";

	constructor() {
		super();
		watchPreferences(this, () => {
			for (const { element, spec } of this.#entries.values()) applyPluginLocale(element, spec.mount.plugin, this.onDiagnostic);
		});
		this.slotName = "";
		this.mounts = [];
		this.registry = null;
		this.onDiagnostic = null;
	}

	willUpdate(changed) {
		if (!changed.has("mounts") && !changed.has("slotName")) return;
		const mounts = Array.isArray(this.mounts) ? this.mounts : [];
		this.#tabOrder = new Map(mounts.map((spec, index) => [mountKey(spec.mount), index]));
		void this.updateComplete.then(() => this.#reconcile(mounts));
	}

	async #reconcile(mounts) {
		const generation = ++this.#generation;
		const wanted = new Map(mounts.map((spec) => [mountKey(spec.mount), spec]));
		for (const [key, entry] of [...this.#entries]) {
			if (wanted.has(key)) continue;
			entry.element.remove();
			this.#entries.delete(key);
			this.registry?.delete(key);
		}
		await Promise.all(
			[...wanted]
				.filter(([key]) => !this.#entries.has(key))
				.map(([key, spec]) => this.#loadMount(key, spec, generation)),
		);
		if (generation !== this.#generation) return;
		this.#reconcileTabs();
		this.requestUpdate();
	}

	async #loadMount(key, spec, generation) {
		try {
			await this.#ensureEntry(spec.entry);
			await this.#whenDefined(spec.tag);
			if (generation !== this.#generation || this.#entries.has(key)) return;
			const container = this.renderRoot.querySelector(".slot-members");
			if (!container) return;
			const element = document.createElement(spec.tag);
			element.dataset.mountKey = key;
			element.addEventListener("la-activate-mount", () => {
				if (this.#entries.get(key)?.element === element) this.#activate(key);
			});
			applyPluginLocale(element, spec.mount.plugin, this.onDiagnostic);
			container.append(element);
			const ctor = customElements.get(spec.tag);
			this.#entries.set(key, {
				spec,
				element,
				overlay: ctor?.overlay === true || HOST_OVERLAY_TAGS.includes(spec.tag),
				title: typeof ctor?.tabTitle === "string" && ctor.tabTitle ? ctor.tabTitle : (spec.mount?.plugin || ""),
				order: Number.isFinite(ctor?.tabOrder) ? ctor.tabOrder : 0,
			});
			this.registry?.set(key, element);
		} catch (error) {
			this.onDiagnostic?.({
				plugin: spec.mount?.plugin,
				path: spec.entry,
				code: "ui_mount_failed",
				message: error instanceof Error ? error.message : String(error),
			});
		}
	}

	#ensureEntry(entry) {
		let load = this.#entryLoads.get(entry);
		if (!load) {
			load = import(entry);
			this.#entryLoads.set(entry, load);
			load.catch(() => {
				if (this.#entryLoads.get(entry) === load) this.#entryLoads.delete(entry);
			});
		}
		return load;
	}

	#whenDefined(tag) {
		if (!tag) return Promise.reject(new Error("mount tag is required"));
		if (customElements.get(tag)) return Promise.resolve();
		let timer;
		const timeout = new Promise((_, reject) => {
			timer = setTimeout(
				() => reject(new Error(`custom element ${tag} definition timed out`)),
				WHEN_DEFINED_TIMEOUT_MS,
			);
		});
		return Promise.race([customElements.whenDefined(tag), timeout]).finally(() => {
			clearTimeout(timer);
		});
	}

	#members() {
		const members = [...this.#entries.entries()].filter(([, entry]) => !entry.overlay);
		members.sort((a, b) =>
			(a[1].order - b[1].order) ||
			((this.#tabOrder.get(a[0]) ?? Number.MAX_SAFE_INTEGER) -
				(this.#tabOrder.get(b[0]) ?? Number.MAX_SAFE_INTEGER)));
		return members;
	}

	#reconcileTabs() {
		const members = this.#members();
		let stored = "";
		try {
			stored = globalThis.localStorage?.getItem(TAB_STORAGE_PREFIX + this.slotName) || "";
		} catch {
			stored = "";
		}
		const next = members.some(([key]) => key === stored) ? stored : (members[0]?.[0] || "");
		const changed = next !== this.#activeKey;
		this.#activeKey = next;
		if (next) {
			try {
				globalThis.localStorage?.setItem(TAB_STORAGE_PREFIX + this.slotName, next);
			} catch {
				// Tab persistence is best effort.
			}
		}
		for (const [key, entry] of this.#entries) {
			if (entry.overlay) {
				entry.element.hidden = false;
				entry.element.style.display = "";
				continue;
			}
			const visible = key === next;
			entry.element.hidden = !visible;
			entry.element.style.display = visible ? "" : "none";
		}
		if (changed && next) {
			this.#entries.get(next)?.element.dispatchEvent?.(new Event("liteharness:tab-show"));
			for (const [key, entry] of this.#entries) {
				if (key === next || entry.overlay) continue;
				entry.element.dispatchEvent?.(new Event("liteharness:tab-hide"));
			}
		}
	}

	#activate(key) {
		if (key === this.#activeKey) return;
		try {
			globalThis.localStorage?.setItem(TAB_STORAGE_PREFIX + this.slotName, key);
		} catch {
			// Switching still works this session without persistence.
		}
		this.#reconcileTabs();
		this.requestUpdate();
	}

	async resync() {
		await Promise.all([...this.#entries.values()].map((entry) => this.#resyncEntry(entry)));
		this.requestUpdate();
	}

	async #resyncEntry(entry) {
		let lastError;
		for (const delay of RESYNC_RETRY_DELAYS) {
			if (delay > 0) await new Promise((resolve) => setTimeout(resolve, delay));
			try {
				if (typeof entry.element.resync === "function") {
					await entry.element.resync();
					return;
				}
				await this.#remount(entry);
				return;
			} catch (error) {
				lastError = error;
			}
		}
		this.onDiagnostic?.({
			plugin: entry.spec.mount?.plugin,
			path: entry.spec.entry,
			code: "ui_resync_failed",
			message: lastError instanceof Error ? lastError.message : String(lastError),
		});
	}

	async #remount(entry) {
		const key = mountKey(entry.spec.mount);
		entry.element.remove();
		this.#entries.delete(key);
		this.registry?.delete(key);
		await this.#loadMount(key, entry.spec, this.#generation);
		this.#reconcileTabs();
	}

	#title(entry) {
		const { plugin, id } = entry.spec.mount;
		const i18n = this.plugins?.find(item => item.name === plugin)?.i18n;
		return pluginText(i18n, `mounts.${id}.title`, entry.title);
	}

	render() {
		const members = this.#members();
		return html`
			<div class="slot-tabs" role="tablist" ?hidden=${members.length < 2}>
				${members.map(([key, entry]) => html`
					<button
						type="button"
						class=${key === this.#activeKey ? "active" : ""}
						aria-selected=${key === this.#activeKey ? "true" : "false"}
						@click=${() => this.#activate(key)}
					>${this.#title(entry)}</button>
				`)}
			</div>
			<div class="slot-members"></div>
		`;
	}
}

customElements.define("la-slot", LaSlot);
