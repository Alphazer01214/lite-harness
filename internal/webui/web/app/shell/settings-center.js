import { LitElement, css, html, svg } from "/platform/ui/lit.js";
import { t } from "../i18n/index.js";
import { hasSaveError, preference, setPreference, watchPreferences } from "../preferences.js";
import "./plugin-center.js";

const icons = {
	interface: svg`<rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8m-4-4v4"/>`,
	host: svg`<rect x="3" y="4" width="18" height="6" rx="2"/><rect x="3" y="14" width="18" height="6" rx="2"/><path d="M7 7h1m-1 10h1"/>`,
	plugins: svg`<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><path d="M14 17.5h7m-3.5-3.5v7"/>`,
};

class LaSettingsCenter extends LitElement {
	static properties = {
		open: { type: Boolean },
		store: { attribute: false },
		onStart: { attribute: false },
		onStop: { attribute: false },
		onAutostart: { attribute: false },
		onRescan: { attribute: false },
		section: { state: true },
		inPage: { state: true },
		visitedPlugins: { state: true },
	};

	static styles = css`
		dialog {
			width: min(1180px, 94vw); height: min(780px, 90dvh);
			padding: 0; overflow: hidden; color: var(--la-text); background: var(--la-panel);
			border: 1px solid var(--la-border); border-radius: 18px; box-shadow: var(--la-shadow);
			font-size: 14px;
		}
		dialog[open] { display: flex; flex-direction: column; }
		dialog::backdrop { background: rgba(15,17,21,.42); backdrop-filter: blur(3px); }
		header, button, .row { display: flex; align-items: center; gap: 10px; }
		header { padding: 10px 16px 10px 22px; border-bottom: 1px solid var(--la-border); font-size: 16px; }
		button, select {
			font: inherit; font-size: 13px; cursor: pointer; border-radius: 8px; padding: 8px 12px;
			background: var(--la-panel); color: inherit; border: 1px solid var(--la-border);
		}
		button:hover { background: var(--la-hover); }
		:focus-visible { outline: 2px solid var(--la-ring); }
		.close, nav button, .back { background: transparent; border: 0; }
		.close { margin-left: auto; font-size: 21px; padding: 0 10px; height: 34px; }
		.body { display: grid; grid-template-columns: 174px minmax(0,1fr); grid-template-rows: minmax(0,1fr); flex: 1; min-height: 0; }
		nav { background: var(--la-sidebar); padding: 16px 10px; border-right: 1px solid var(--la-border); overflow: auto; }
		nav h3 { margin: 8px 12px; font-size: 11px; letter-spacing: .06em; color: var(--la-muted); text-transform: uppercase; }
		nav h3:not(:first-child) { margin-top: 24px; }
		nav button { width: 100%; min-height: 38px; margin: 2px 0; }
		nav button[aria-current=true] { background: var(--la-accent-soft); color: var(--la-accent-strong); font-weight: 600; }
		nav span { margin-left: auto; font-size: 12px; font-variant-numeric: tabular-nums; }
		section { padding: 30px clamp(18px, 4vw, 56px); overflow: auto; }
		article { max-width: 790px; margin: auto; }
		h2 { margin: 0; font-size: 21px; letter-spacing: -.02em; }
		p, small { display: block; color: var(--la-muted); font-size: 13px; line-height: 1.55; }
		p { margin: 6px 0 26px; }
		small { margin-top: 5px; }
		.row { padding: 21px 0; border-top: 1px solid var(--la-border); justify-content: space-between; flex-wrap: wrap; }
		.row > .copy { flex: 1 1 200px; }
		.row > span { overflow-wrap: anywhere; }
		.row > span:last-child { color: var(--la-muted); }
		select { min-width: 155px; }
		.themes { display: flex; gap: 10px; }
		.themes button { flex-direction: column; padding: 5px 5px 8px; gap: 6px; color: var(--la-muted); }
		.themes button[aria-pressed=true] { background: var(--la-accent-soft); border-color: var(--la-accent); color: var(--la-accent-strong); }
		.preview { display: flex; width: clamp(60px, 19vw, 94px); height: 54px; overflow: hidden; border-radius: 5px; border: 1px solid var(--la-border); }
		.preview i { flex: 1; background: linear-gradient(90deg, #edf0f5 25%, #fff 25%); }
		.preview i.dark { background: linear-gradient(90deg, #20232a 25%, #30343c 25%); color: white; }
		.preview i::before, .preview i::after { content: ""; display: block; height: 4px; margin: 13px 12% 0 34%; border-radius: 2px; background: #5185f5; }
		.preview i::after { background: #8c98ad66; margin-top: 6px; margin-right: 24%; box-shadow: 0 10px #8c98ad66; }
		.error { color: var(--la-danger); }
		.back, [hidden] { display: none; }
		@media (max-width: 1030px) {
			.body { grid-template-columns: minmax(0,1fr); grid-template-rows: auto minmax(0,1fr); }
			nav { display: flex; gap: 6px; padding: 4px 12px; border: 0; border-bottom: 1px solid var(--la-border); }
			nav button { width: auto; }
			nav h3 { display: none; }
		}
		@media (max-width: 780px) {
			dialog { width: 96vw; height: 94dvh; max-width: 96vw; max-height: 94dvh; }
			header { padding: 8px 12px; }
			.body { display: flex; flex-direction: column; }
			nav, nav h3 { display: block; }
			nav button { width: 100%; min-height: 46px; }
			nav, la-plugin-center, section { flex: 1; }
			.body[data-page] nav, .body:not([data-page]) > :not(nav) { display: none; }
			.back { display: flex; }
			.back + strong { display: none; }
			section { padding-top: 18px; }
		}
	`;

	constructor() {
		super();
		watchPreferences(this);
		this.addController({
			hostConnected: () => this.#subscribe(),
			hostDisconnected: () => this.#offStore?.(),
		});
		this.section = "interface";
		this.inPage = false;
		this.visitedPlugins = false;
	}

	#offStore;

	#subscribe() {
		this.#offStore?.();
		this.#offStore = this.store?.subscribe(() => this.requestUpdate());
	}

	updated(changed) {
		if (changed.has("store")) this.#subscribe();
		if (!changed.has("open")) return;
		const dialog = this.renderRoot.querySelector("dialog");
		if (this.open) dialog.showModal();
		else dialog.close();
	}

	#close() {
		this.dispatchEvent(new CustomEvent("la-close-settings"));
	}

	#nav(id) {
		return html`<button aria-current=${String(id === this.section)} @click=${() => {
			this.section = id;
			this.inPage = true;
			if (id === "plugins") this.visitedPlugins = true;
		}}>
			<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" aria-hidden="true">${icons[id]}</svg>
			${t(id)}${id === "plugins" ? html`<span>${this.store.plugins.length}</span>` : null}
		</button>`;
	}

	#interface() {
		return html`<article>
			<h2>${t("interface")}</h2>
			<p>${t("interfaceHelp")}</p>
			<div class="row">
				<div class="copy"><label for="locale">${t("language")}</label><small>${t("languageHelp")}</small></div>
				<select id="locale" @change=${event => setPreference("locale", event.target.value)}>
					${[["auto", t("auto")], ["en", "English"], ["zh-CN", "简体中文"]].map(([key, title]) =>
						html`<option value=${key} ?selected=${preference("locale") === key}>${title}</option>`)}
				</select>
			</div>
			<div class="row">
				<span id="theme">${t("theme")}</span>
				<div class="themes" role="group" aria-labelledby="theme">
					${["auto", "light", "dark"].map(key => html`<button aria-pressed=${String(preference("theme") === key)}
						@click=${() => setPreference("theme", key)}>
						<span class="preview" aria-hidden="true">
							${key !== "dark" ? html`<i></i>` : null}
							${key !== "light" ? html`<i class="dark"></i>` : null}
						</span>
						${t(key)}
					</button>`)}
				</div>
			</div>
			<div class="row">
				<div>${t("layout")}<small>${t("left")} ${this.store.leftWidth} px · ${t("right")} ${this.store.rightWidth} px</small></div>
				<button @click=${() => this.store.resetWidths()}>${t("reset")}</button>
			</div>
			${hasSaveError() ? html`<p class="error" role="alert">${t("saveError")}</p>` : null}
		</article>`;
	}

	#host() {
		const app = this.store.app;
		return html`<article>
			<h2>${t("host")}</h2>
			<p>${t("hostHelp")}</p>
			<div class="row">${t("mode")}<span>${t(app.desktop ? "desktop" : "server")}</span></div>
			<div class="row">${t("address")}<span>${location.origin}</span></div>
			<div class="row">${t("version")}<span>${app.version || "dev"}</span></div>
		</article>`;
	}

	render() {
		return html`
			<dialog aria-label=${t("settings")} @cancel=${event => { event.preventDefault(); this.#close(); }}
				@click=${event => {
					if (event.target !== event.currentTarget) return;
					const rect = event.currentTarget.getBoundingClientRect();
					if (event.clientX < rect.left || event.clientX > rect.right ||
						event.clientY < rect.top || event.clientY > rect.bottom) this.#close();
				}}>
				<header>
					${this.inPage ? html`<button class="back" @click=${() => { this.inPage = false; }}>‹ ${t("back")}</button>` : null}
					<strong>${t("settings")}</strong>
					<button autofocus class="close" aria-label=${t("close")} @click=${this.#close}>×</button>
				</header>
				<div class="body" ?data-page=${this.inPage}>
					<nav aria-label=${t("settings")}>
						<h3>${t("platform")}</h3>
						${this.#nav("interface")}
						${this.#nav("host")}
						<h3>${t("extensions")}</h3>
						${this.#nav("plugins")}
					</nav>
					<section ?hidden=${this.section === "plugins"}>
						${this.section === "host" ? this.#host() : this.#interface()}
					</section>
					<la-plugin-center ?hidden=${this.section !== "plugins"}
						.store=${this.store} .open=${this.open && this.visitedPlugins}
						.onStart=${this.onStart} .onStop=${this.onStop} .onAutostart=${this.onAutostart}
						.onRescan=${this.onRescan}></la-plugin-center>
				</div>
			</dialog>
		`;
	}
}

customElements.define("la-settings-center", LaSettingsCenter);
