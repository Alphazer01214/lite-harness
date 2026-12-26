import { t, stateLabel } from "../i18n/index.js";
import { watchPreferences, initPreferences } from "../preferences.js";
import { ContextProvider, LitElement, css, html } from "/platform/ui/lit.js";
import { bridgeContext } from "/platform/ui/context.js";
import { bridge } from "../bridge/instance.js";
import { AppStore, mountKey } from "../stores/app.js";
import { MountRegistry } from "./mount-registry.js";
import { THEME_EVENT, currentTheme, toggleTheme } from "./theme.js";
import "./topbar.js";
import "./slot.js";
import "./resizer.js";
import "./diagnostics.js";
import "./settings-center.js";
import "./version-popover.js";

class LaApp extends LitElement {
	static properties = {
		status: { state: true },
		panel: { state: true },
		settingsOpen: { state: true },
		diagnosticsOpen: { state: true },
		versionOpen: { state: true },
		theme: { state: true },
	};

	static styles = css`
		:host {
			display: flex;
			flex-direction: column;
			height: 100vh;
			height: 100dvh;
			background: var(--la-bg);
			color: var(--la-text);
		}
		.workspace {
			flex: 1;
			min-height: 0;
			display: grid;
			grid-template-columns: minmax(180px, var(--la-left-width, 232px)) auto minmax(360px, 1fr) auto minmax(200px, var(--la-right-width, 280px));
			background: var(--la-border);
			gap: 1px;
		}
		.slot-left,
		.slot-center,
		.slot-right {
			min-width: 0;
			min-height: 0;
			overflow: hidden;
			background: var(--la-bg);
		}
		.slot-bottom {
			flex: 0 0 auto;
			max-height: 40vh;
			display: none;
			background: var(--la-sidebar);
		}
		.slot-bottom.has-mounts {
			display: flex;
		}
		.panels { display: none; }
		@media (max-width: 900px) {
			.panels {
				display: flex;
				flex: none;
				gap: 4px;
				padding: 4px 8px;
				background: var(--la-sidebar);
				border-bottom: 1px solid var(--la-border);
			}
			.panels button {
				flex: 1;
				height: 36px;
				border: 0;
				border-radius: 8px;
				background: transparent;
				color: var(--la-muted);
				font: inherit;
				font-size: 13px;
				cursor: pointer;
			}
			.panels button:hover { background: var(--la-hover); }
			.panels button[aria-pressed="true"] {
				background: var(--la-active);
				color: var(--la-text);
				font-weight: 600;
			}
			.workspace { grid-template: minmax(0, 1fr) / minmax(0, 1fr); }
			la-resizer, .workspace la-slot:not(.current) { display: none; }
		}
		.notice {
			padding: 6px 14px;
			border-bottom: 1px solid var(--la-border);
			color: var(--la-danger);
			font-size: 12px;
		}
	`;

	store = null;
	registry = null;

	#provider = new ContextProvider(this, { context: bridgeContext, initialValue: bridge });
	#offStore = null;
	#offStatus = null;
	#offDiagnostic = null;
	#offUI = null;
	#offResync = null;
	#notice = "";

	constructor() {
		super();
		watchPreferences(this);
		this.status = bridge.status;
		this.panel = "center";
		this.settingsOpen = false;
		this.diagnosticsOpen = false;
		this.versionOpen = false;
		this.theme = currentTheme();
		this.store = new AppStore();
		this.registry = new MountRegistry();
		this.onAutostart = (plugin) => this.#managePlugin(plugin, "autostart");
		this.onStart = (plugin) => { void this.#managePlugin(plugin, "start"); };
		this.onStop = (plugin) => { void this.#managePlugin(plugin, "stop"); };
		this.onRescan = () => { void this.#rescan(); };
	}

	connectedCallback() {
		super.connectedCallback();
		this.#offStatus = bridge.onStatus((status) => {
			this.status = status;
		});
		this.#offStore = this.store.subscribe(() => this.requestUpdate());
		this.#offDiagnostic = bridge.onDiagnostic((diagnostic) => this.store.addLocalDiagnostic(diagnostic));
		this.#offUI = bridge.onUI((frame) => this.#dispatchUI(frame));
		this.#offResync = bridge.onResync(() => {
			void this.#refresh({ resync: true });
		});
		globalThis.addEventListener(THEME_EVENT, this.#onTheme);
		document.addEventListener("keydown", this.#onKeyDown);
		document.addEventListener("click", this.#onDocumentClick);
		void this.#refresh();
	}

	disconnectedCallback() {
		super.disconnectedCallback();
		this.#offStatus?.();
		this.#offStore?.();
		this.#offDiagnostic?.();
		this.#offUI?.();
		this.#offResync?.();
		this.#offStatus = null;
		this.#offStore = null;
		this.#offDiagnostic = null;
		this.#offUI = null;
		this.#offResync = null;
		globalThis.removeEventListener(THEME_EVENT, this.#onTheme);
		document.removeEventListener("keydown", this.#onKeyDown);
		document.removeEventListener("click", this.#onDocumentClick);
	}

	#onTheme = () => {
		this.theme = currentTheme();
	};

	#onKeyDown = (event) => {
		if (event.key !== "Escape") return;
		if (this.versionOpen) {
			this.versionOpen = false;
			return;
		}
		if (this.settingsOpen) return;
		if (this.diagnosticsOpen) {
			this.diagnosticsOpen = false;
		} else if (!event.defaultPrevented && !event.isComposing && this.panel !== "center" &&
			!event.composedPath().some(node => node.matches?.("input, textarea, select, [contenteditable], [role=dialog]"))) {
			this.panel = "center";
		}
	};

	#onDocumentClick = (event) => {
		if (!this.diagnosticsOpen && !this.versionOpen) return;
		const path = event.composedPath?.() || [];
		const inTopbar = path.some((node) => node?.tagName === "LA-TOPBAR");
		if (this.diagnosticsOpen && !path.some((node) => node?.tagName === "LA-DIAGNOSTICS") && !inTopbar) {
			this.diagnosticsOpen = false;
		}
		if (this.versionOpen && !path.some((node) => node?.tagName === "LA-VERSION-POPOVER") && !inTopbar) {
			this.versionOpen = false;
		}
	};

	#dispatchUI(frame) {
		if (!frame?.mount) return;
		const element = this.registry.get(mountKey(frame.mount));
		if (!element) return;
		if (frame.kind === "state" && typeof element.setData === "function") {
			element.setData(frame.payload);
		} else if (frame.kind === "command" && typeof element.runCommand === "function") {
			element.runCommand(frame.command, frame.payload);
		}
	}

	async #slots() {
		await this.updateComplete;
		return [...this.renderRoot.querySelectorAll("la-slot")];
	}

	async #resyncSlots() {
		const slots = await this.#slots();
		await Promise.all(slots.map((slot) => slot.resync?.()));
	}

	async #refresh({ resync = false } = {}) {
		try {
			// The HTTP listener can be ready before plugin routes are registered.
			const initial = await bridge.bootstrap();
			initPreferences(initial.app?.desktop);
			const payload = await this.#waitForSettled(initial);
			this.store.setBootstrap(payload);
			this.#notice = "";
			if (resync) await this.#resyncSlots();
		} catch (error) {
			this.#notice = error instanceof Error ? error.message : String(error);
			this.store.addLocalDiagnostic({
				plugin: "host",
				path: "/bridge/bootstrap",
				code: "ui_bootstrap_failed",
				message: this.#notice,
			});
		}
	}

	async #parseManagement(response) {
		let payload = null;
		try {
			payload = await response.json();
		} catch {
			payload = null;
		}
		if (!response.ok) {
			throw new Error(payload?.error?.message || t("httpError", { status: response.status }));
		}
		return payload;
	}

	async #waitForSettled(payload, name) {
		const deadline = Date.now() + 5000;
		while (Date.now() < deadline && payload?.plugins?.some(entry =>
			entry.state === "loading" && (!name || entry.name === name))) {
			await new Promise((resolve) => setTimeout(resolve, 150));
			try {
				payload = await bridge.bootstrap();
			} catch {
				return payload;
			}
		}
		return payload;
	}

	async #managePlugin(plugin, action) {
		if (!plugin?.name) return;
		const saving = action === "autostart";
		const params = { name: plugin.name };
		this.store.setActionStatus(() => t("action." + action, params), "info", plugin.name);
		try {
			const response = await fetch(`/bridge/plugins/${encodeURIComponent(plugin.name)}/${action}`, {
				method: "POST",
				headers: { Accept: "application/json", "Content-Type": "application/json" },
				body: saving ? JSON.stringify({ autostart: !plugin.autostart }) : undefined,
			});
			let payload = await this.#parseManagement(response);
			if (action === "start") payload = await this.#waitForSettled(payload, plugin.name);
			if (payload) this.store.setBootstrap(payload);
			if (saving) {
				this.store.setActionStatus(() => t(plugin.autostart ? "autoOff" : "autoOn", params), "success", plugin.name);
				return;
			}
			await this.#resyncSlots();
			const state = payload?.plugins?.find((entry) => entry.name === plugin.name)?.state;
			if (action === "start" && state !== "active") {
				this.store.setActionStatus(() => t("incomplete", { ...params, state: stateLabel(state) || t("unknown") }), "error", plugin.name);
				return;
			}
			this.store.setActionStatus(() => t(action === "start" ? "started" : "stopped", params), "success", plugin.name);
		} catch (error) {
			this.store.setActionStatus(error instanceof Error ? error.message : String(error), "error", plugin.name);
		}
	}

	async #rescan() {
		this.store.setActionStatus(() => t("scanning"), "info");
		try {
			const response = await fetch("/bridge/plugins/rescan", {
				method: "POST",
				headers: { Accept: "application/json" },
			});
			const payload = await this.#parseManagement(response);
			this.store.setBootstrap(payload);
			await this.#resyncSlots();
			this.store.setActionStatus(() => t("scanned", { n: payload.plugins?.length || 0 }), "success");
		} catch (error) {
			this.store.setActionStatus(error instanceof Error ? error.message : String(error), "error");
		}
	}

	#toggleSettings() {
		this.diagnosticsOpen = false;
		this.versionOpen = false;
		this.settingsOpen = !this.settingsOpen;
	}

	#toggleDiagnostics() {
		if (this.store.diagnostics().length === 0) return;
		this.settingsOpen = false;
		this.versionOpen = false;
		this.diagnosticsOpen = !this.diagnosticsOpen;
	}

	#toggleVersion() {
		this.settingsOpen = false;
		this.diagnosticsOpen = false;
		this.versionOpen = !this.versionOpen;
	}

	#onResize(event) {
		const { side, width, persist } = event.detail || {};
		this.store.setWidth(side, width, persist);
	}

	render() {
		const store = this.store;
		const diagnostics = store.diagnostics();
		const bottomMounts = store.mountsForSlot("bottom");
		const workspaceStyle = `--la-left-width:${store.leftWidth}px;--la-right-width:${store.rightWidth}px`;
		return html`
			<la-topbar
				.status=${this.status}
				.diagnosticCount=${diagnostics.length}
				.drawerOpen=${this.settingsOpen}
				.diagnosticsOpen=${this.diagnosticsOpen}
				.versionOpen=${this.versionOpen}
				.theme=${this.theme}
				@la-toggle-settings=${() => this.#toggleSettings()}
				@la-toggle-diagnostics=${() => this.#toggleDiagnostics()}
				@la-toggle-version=${() => this.#toggleVersion()}
				@la-toggle-theme=${() => { this.theme = toggleTheme(); }}
			></la-topbar>
			${this.#notice ? html`<div class="notice">${this.#notice}</div>` : null}
			<nav class="panels" aria-label=${t("panels")}>
				${[["left", t("left")], ["center", t("center")], ["right", t("right")]].map(([side, label]) => html`
					<button aria-pressed=${this.panel === side} @click=${() => { this.panel = side; }}>${label}</button>
				`)}
			</nav>
			<div class="workspace" style=${workspaceStyle} @la-show-center=${() => { this.panel = "center"; }}>
				<la-slot class="slot-left ${this.panel === "left" ? "current" : ""}" slot-name="left" .mounts=${store.mountsForSlot("left")} .registry=${this.registry} .plugins=${store.plugins} .onDiagnostic=${(diagnostic) => store.addLocalDiagnostic(diagnostic)}></la-slot>
				<la-resizer side="left" .width=${store.leftWidth} @la-resize=${(event) => this.#onResize(event)}></la-resizer>
				<la-slot class="slot-center ${this.panel === "center" ? "current" : ""}" slot-name="center" .mounts=${store.mountsForSlot("center")} .registry=${this.registry} .plugins=${store.plugins} .onDiagnostic=${(diagnostic) => store.addLocalDiagnostic(diagnostic)}></la-slot>
				<la-resizer side="right" .width=${store.rightWidth} @la-resize=${(event) => this.#onResize(event)}></la-resizer>
				<la-slot class="slot-right ${this.panel === "right" ? "current" : ""}" slot-name="right" .mounts=${store.mountsForSlot("right")} .registry=${this.registry} .plugins=${store.plugins} .onDiagnostic=${(diagnostic) => store.addLocalDiagnostic(diagnostic)}></la-slot>
			</div>
			<la-slot class="slot-bottom ${bottomMounts.length ? "has-mounts" : ""}" slot-name="bottom" .mounts=${bottomMounts} .registry=${this.registry} .plugins=${store.plugins} .onDiagnostic=${(diagnostic) => store.addLocalDiagnostic(diagnostic)}></la-slot>
			<la-settings-center
				.store=${store}
				.open=${this.settingsOpen}
				.onStart=${this.onStart}
				.onStop=${this.onStop}
				.onAutostart=${this.onAutostart}
				.onRescan=${this.onRescan}
				@la-close-settings=${() => { this.settingsOpen = false; }}
			></la-settings-center>
			<la-diagnostics
				.items=${diagnostics}
				.open=${this.diagnosticsOpen}
				?hidden=${!this.diagnosticsOpen}
				@la-close-diagnostics=${() => { this.diagnosticsOpen = false; }}
			></la-diagnostics>
			<la-version-popover
				id="la-version-popover"
				.app=${store.app}
				?hidden=${!this.versionOpen}
				@la-close-version=${() => { this.versionOpen = false; }}
			></la-version-popover>
		`;
	}
}

customElements.define("la-app", LaApp);
