// Tools 设置面板：Provider 列表来自 host.plugins 动态发现，不在前端写死。
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat } from "/platform/ui/lit.js";

let language = "zh-CN";

function useLocale(locale) {
	language = locale;
}

function tr(zh, en) {
	return language === "en" ? en : zh;
}

const STYLES = css`
	:host {
		display: block;
		color: var(--la-text, #1f2329);
	}
	.panel {
		display: flex;
		flex-direction: column;
		gap: 14px;
	}
	.header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}
	.title {
		margin: 0;
		font-size: 15px;
	}
	.hint,
	.empty,
	.plugin {
		color: var(--la-muted, #7a828d);
		font-size: 12px;
	}
	.actions {
		display: flex;
		gap: 8px;
	}
	.providers {
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding: 10px;
		border: 1px solid var(--la-border, #e5e8ec);
		border-radius: 8px;
	}
	.provider {
		display: flex;
		align-items: center;
		gap: 8px;
		padding: 4px;
		cursor: pointer;
	}
	.provider input {
		width: 16px;
		height: 16px;
	}
	.capability {
		font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
		font-size: 13px;
	}
	.timings {
		display: flex;
		flex-wrap: wrap;
		gap: 12px;
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: 4px;
		min-width: 180px;
	}
	.field label {
		color: var(--la-muted, #7a828d);
		font-size: 12px;
	}
	input[type="number"] {
		padding: 6px 8px;
		border: 1px solid var(--la-border, #d6dbe2);
		border-radius: 6px;
		background: var(--la-panel, #fff);
		color: inherit;
	}
	button {
		padding: 6px 12px;
		border: 1px solid var(--la-border, #d6dbe2);
		border-radius: 6px;
		background: var(--la-panel, #fff);
		color: inherit;
		cursor: pointer;
	}
	button.primary {
		border-color: transparent;
		background: var(--la-accent, #4d6bfe);
		color: #fff;
	}
	button:disabled {
		opacity: 0.6;
		cursor: default;
	}
	.status {
		font-size: 12px;
	}
	.status-success {
		color: var(--la-success, #1a7f37);
	}
	.status-error {
		color: var(--la-danger, #b42318);
	}
`;

class ToolsProvidersPanel extends PluginElement {
	setLocale(locale) {
		useLocale(locale);
		this.requestUpdate();
	}

	static properties = {
		values: { state: true },
		loading: { state: true },
		saving: { state: true },
		errorMessage: { state: true },
		status: { state: true },
	};

	static styles = STYLES;

	constructor() {
		super();
		this.values = { providers: [], refresh_ttl_ms: 2000, info_timeout_ms: 1500 };
		this.loading = true;
		this.saving = false;
		this.errorMessage = "";
		this.status = { kind: "", text: "" };
	}

	connectedCallback() {
		super.connectedCallback();
		void this.reload();
	}

	#call(method, payload) {
		const api = this.bridge;
		if (!api) throw new Error("Lite Harness bridge is unavailable");
		return api.call("tool", method, payload);
	}

	async reload() {
		this.loading = true;
		try {
			const payload = await this.#call("settings.get", {});
			const values = payload?.values ?? payload ?? {};
			this.values = {
				providers: (Array.isArray(values.providers) ? values.providers : [])
					.filter((item) => item && item.capability)
					.map((item) => ({
						capability: String(item.capability),
						plugin: String(item.plugin || ""),
						enabled: Boolean(item.enabled),
					})),
				refresh_ttl_ms: Number(values.refresh_ttl_ms) || 2000,
				info_timeout_ms: Number(values.info_timeout_ms) || 1500,
			};
			this.errorMessage = values.discovery_error
				? `${tr("Provider 发现失败：", "Provider discovery failed: ")}${values.discovery_error}`
				: "";
			this.status = { kind: "", text: "" };
		} catch (error) {
			this.errorMessage = error instanceof Error ? error.message : String(error);
		} finally {
			this.loading = false;
		}
	}

	#setEnabled(capability, enabled) {
		this.values = {
			...this.values,
			providers: this.values.providers.map((provider) =>
				provider.capability === capability ? { ...provider, enabled } : provider),
		};
	}

	#setTiming(key, value) {
		this.values = { ...this.values, [key]: value };
	}

	async save() {
		this.saving = true;
		this.status = { kind: "", text: tr("保存中…", "Saving…") };
		try {
			const providers = this.values.providers.map((provider) => ({
				capability: provider.capability,
				enabled: Boolean(provider.enabled),
			}));
			await this.#call("settings.save", {
				values: {
					providers,
					refresh_ttl_ms: Number(this.values.refresh_ttl_ms) || 2000,
					info_timeout_ms: Number(this.values.info_timeout_ms) || 1500,
				},
			});
			this.status = { kind: "success", text: tr("已保存", "Saved") };
			window.dispatchEvent(new CustomEvent("liteharness:settings-saved", {
				detail: { plugin: "tools" },
			}));
		} catch (error) {
			this.status = {
				kind: "error",
				text: error instanceof Error ? error.message : String(error),
			};
		} finally {
			this.saving = false;
		}
	}

	#renderProviders() {
		if (this.loading) {
			return html`<span class="hint">${tr("读取 Provider…", "Loading providers…")}</span>`;
		}
		if (this.values.providers.length === 0) {
			return html`<span class="empty">${tr("没有发现活动的 Tool Provider。启动 Provider 插件后点击“重新发现”。", "No active tool providers. Start a provider plugin and select Rescan.")}</span>`;
		}
		return repeat(
			this.values.providers,
			(provider) => provider.capability,
			(provider) => html`
				<label class="provider">
					<input
						type="checkbox"
						.checked=${provider.enabled}
						@change=${(event) => this.#setEnabled(provider.capability, event.target.checked)}
					>
					<span class="capability">${provider.capability}</span>
					${provider.plugin ? html`<span class="plugin">${provider.plugin}</span>` : null}
				</label>
			`,
		);
	}

	render() {
		return html`
			<div class="panel">
				<div class="header">
					<h3 class="title">${tr("工具 Provider", "Tool providers")}</h3>
					<div class="actions">
						<button type="button" ?disabled=${this.loading || this.saving} @click=${() => this.reload()}>
							${tr("重新发现", "Rescan")}
						</button>
						<button class="primary" type="button" ?disabled=${this.loading || this.saving} @click=${() => this.save()}>
							${this.saving ? tr("保存中…", "Saving…") : tr("保存", "Save")}
						</button>
					</div>
				</div>
				<span class="hint">
					${tr("Provider 从 Host 动态发现。取消勾选会写入 disabled_capabilities，新 Provider 默认启用。", "Providers are discovered through the Host. Unchecked capabilities are saved in disabled_capabilities. New providers are enabled by default.")}
				</span>
				${this.errorMessage ? html`<span class="status status-error">${this.errorMessage}</span>` : null}
				<div class="providers">${this.#renderProviders()}</div>
				<div class="timings">
					<div class="field">
						<label for="tools-ttl">${tr("目录刷新间隔 (ms)", "Catalog refresh interval (ms)")}</label>
						<input
							id="tools-ttl"
							type="number"
							min="1"
							.value=${String(this.values.refresh_ttl_ms)}
							@input=${(event) => this.#setTiming("refresh_ttl_ms", event.target.value)}
						>
					</div>
					<div class="field">
						<label for="tools-info-timeout">${tr("Provider info 超时 (ms)", "Provider info timeout (ms)")}</label>
						<input
							id="tools-info-timeout"
							type="number"
							min="1"
							.value=${String(this.values.info_timeout_ms)}
							@input=${(event) => this.#setTiming("info_timeout_ms", event.target.value)}
						>
					</div>
				</div>
				${this.status.text
					? html`<span class=${`status status-${this.status.kind || "info"}`}>${this.status.text}</span>`
					: null}
			</div>
		`;
	}
}

if (!customElements.get("tools-providers")) {
	customElements.define("tools-providers", ToolsProvidersPanel);
}
