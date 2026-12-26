// Sandbox confirmation panel. The Runtime pushes the complete pending list;
// this component only renders it and submits the user's decision.
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat } from "/platform/ui/lit.js";

let language = "zh-CN";
function tr(zh, en) {
	return language === "en" ? en : zh;
}

function describeError(error) {
	return error instanceof Error ? error.message : String(error);
}

function formatRemaining(expiresAt, now) {
	const ms = Number(expiresAt) - now;
	if (!Number.isFinite(ms) || ms <= 0) return tr("已超时", "Expired");
	const seconds = Math.ceil(ms / 1000);
	const time = seconds < 60 ? `${seconds}s` : `${Math.floor(seconds / 60)}m${String(seconds % 60).padStart(2, "0")}s`;
	return tr(`${time} 后超时`, `Expires in ${time}`);
}

function reasonText(item) {
	const reason = item.reason;
	if (!reason) return tr("命中确认策略", "This action requires approval.");
	if (reason === "no rule matched, default action confirm") {
		return tr("未匹配规则，默认需要确认。", "No rule matched. The default action requires approval.");
	}
	const prefix = `matched rule ${item.rule_id}`;
	if (item.rule_id && (reason === prefix || reason.startsWith(prefix + ": "))) {
		return tr("命中规则 ", "Matched rule ") + item.rule_id + reason.slice(prefix.length);
	}
	return reason;
}

export class SandboxConfirm extends PluginElement {
	setLocale(locale) {
		language = locale;
		this.requestUpdate();
	}

	static overlay = true;

	static properties = {
		state: { state: true },
		error: { state: true },
		names: { state: true },
	};

	static styles = css`
		*, *::before, *::after { box-sizing: border-box; }
		:host {
			position: fixed;
			z-index: 30;
			right: 16px;
			bottom: 16px;
			display: block;
			width: min(420px, calc(100vw - 32px));
			max-height: min(60vh, 520px);
			overflow: auto;
			color: var(--la-text, #202124);
			font: 13px/1.45 var(--la-font, system-ui, sans-serif);
		}
		:host([hidden]) { display: none; }
		.panel {
			border: 1px solid color-mix(in srgb, var(--la-warning, #c2721a) 45%, var(--la-border, #e2b77f));
			border-radius: 14px;
			background: var(--la-panel, #fffdf8);
			box-shadow: var(--la-shadow, 0 12px 30px rgb(24 33 43 / 20%));
			overflow: hidden;
		}
		.head {
			display: flex;
			align-items: center;
			gap: 8px;
			padding: 10px 12px;
			border-bottom: 1px solid var(--la-border, #f0dcc0);
			background: var(--la-warning-surface, #fff7ec);
		}
		.head strong { flex: 1; }
		.count { color: var(--la-warning, #8a5a12); font-variant-numeric: tabular-nums; }
		.hint, .error { padding: 0 12px; color: var(--la-muted, #6b7280); font-size: 12px; }
		.error { color: var(--la-danger, #b91c1c); }
		.list { display: grid; gap: 8px; padding: 10px 12px 12px; }
		.item {
			padding: 10px;
			border: 1px solid var(--la-border, #ead7bd);
			border-radius: 9px;
			background: var(--la-layer, #ffffff);
		}
		.item-head { display: flex; align-items: baseline; gap: 6px; }
		.tool { font-weight: 600; overflow-wrap: anywhere; }
		.session { margin-top: 2px; color: var(--la-muted, #6b7280); font-size: 12px; overflow-wrap: anywhere; }
		.reason { margin-top: 6px; color: var(--la-text, #374151); font-size: 12px; overflow-wrap: anywhere; }
		.preview {
			margin-top: 6px;
			padding: 6px 8px;
			border-radius: 6px;
			background: var(--la-code-bg, #f6f2ea);
			color: var(--la-muted, #4b5563);
			font-family: var(--la-mono, ui-monospace, Consolas, monospace);
			font-size: 11px;
			overflow-wrap: anywhere;
		}
		.meta { margin-top: 4px; color: var(--la-faint, #9ca3af); font-size: 11px; }
		.actions { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 9px; }
		button {
			padding: 5px 10px;
			border: 1px solid var(--la-border, #d5dbe1);
			border-radius: 7px;
			background: var(--la-panel, #fff);
			color: inherit;
			font: inherit;
			cursor: pointer;
		}
		button:hover:not(:disabled) { background: var(--la-hover, #f5f7fa); border-color: var(--la-success, #147d64); }
		button:disabled { cursor: not-allowed; opacity: .55; }
		.allow { border-color: var(--la-success, #147d64); color: var(--la-success, #0c604c); }
		.deny { border-color: var(--la-danger, #b91c1c); color: var(--la-danger, #b91c1c); }
	`;

	#tick = 0;
	#loadingNames = new Set();
	#busy = new Set();
	#names = new Map();

	constructor() {
		super();
		this.state = { revision: 0, pending: [] };
		this.error = "";
		this.names = new Map();
	}

	connectedCallback() {
		super.connectedCallback();
		void this.refresh();
	}

	disconnectedCallback() {
		globalThis.clearInterval(this.#tick);
		this.#tick = 0;
		super.disconnectedCallback();
	}

	async call(method, payload = {}) {
		if (!this.bridge) throw new Error("Lite Harness bridge is unavailable");
		return this.bridge.call("sandbox", method, payload);
	}

	resync() {
		return this.refresh();
	}

	async refresh() {
		try {
			const out = await this.call("pending.list", {});
			this.error = "";
			this.setData({ revision: this.state.revision, pending: out?.pending || [] });
		} catch (error) {
			this.error = describeError(error);
			this.requestUpdate();
		}
	}

	async #refreshNames() {
		const ids = new Set((this.state.pending || []).map((item) => item.session_id).filter(Boolean));
		if (ids.size === 0) return;
		let changed = false;
		for (const id of ids) {
			if (this.#names.has(id) || this.#loadingNames.has(id)) continue;
			this.#loadingNames.add(id);
			try {
				const info = await this.bridge.call("session", "info", { session_id: id });
				this.#names.set(id, String(info?.title || "").trim() || id);
			} catch {
				this.#names.set(id, id);
			} finally {
				this.#loadingNames.delete(id);
			}
			changed = true;
		}
		if (changed) {
			this.names = new Map(this.#names);
			this.requestUpdate();
		}
	}

	setData(state) {
		const next = state || { revision: 0, pending: [] };
		if (Number.isFinite(next.revision) && Number.isFinite(this.state?.revision)
			&& next.revision < this.state.revision) return;
		this.state = next;
		void this.#refreshNames();
	}

	updated() {
		this.hidden = this.#live().length === 0;
		if (this.hidden || !this.isConnected) {
			globalThis.clearInterval(this.#tick);
			this.#tick = 0;
		} else if (!this.#tick) {
			this.#tick = globalThis.setInterval(() => this.requestUpdate(), 1000);
		}
	}

	#live() {
		const now = Date.now();
		return (Array.isArray(this.state?.pending) ? this.state.pending : [])
			.filter((item) => Number(item.expires_at) > now);
	}

	metaText(item) {
		const parts = [];
		if (item.rule_id) parts.push(tr(`规则 ${item.rule_id}`, `Rule ${item.rule_id}`));
		parts.push(formatRemaining(item.expires_at, Date.now()));
		return parts.join(" · ");
	}

	async #decide(item, decision) {
		if (this.#busy.has(item.token)) return;
		this.#busy.add(item.token);
		this.error = "";
		this.requestUpdate();
		try {
			await this.call("decide", { token: item.token, decision });
			this.#busy.delete(item.token);
			this.state = {
				...this.state,
				pending: (this.state.pending || []).filter((entry) => entry.token !== item.token),
			};
		} catch (error) {
			this.#busy.delete(item.token);
			this.error = describeError(error);
			this.requestUpdate();
			await this.refresh();
			return;
		}
		this.requestUpdate();
	}

	render() {
		const live = this.#live();
		if (!live.length) return null;
		return html`
			<section class="panel" aria-label=${tr("待确认的工具调用", "Pending tool calls")}>
				<div class="head">
					<strong>${tr("工具调用确认", "Approve tool calls")}</strong>
					<span class="count">${live.length > 0 ? tr(`${live.length} 项`, `${live.length} pending`) : ""}</span>
					<button type="button" title=${tr("刷新待确认列表", "Refresh pending requests")} @click=${() => this.refresh()}>${tr("刷新", "Refresh")}</button>
				</div>
				<div class="error" aria-live="polite">${this.error}</div>
				<div class="list">
					${repeat(live, (item) => item.token, (item) => html`
						<article class="item">
							<div class="item-head">
								<span class="tool">${item.tool || [item.capability, item.method].filter(Boolean).join(".") || tr("未知工具", "Unknown tool")}</span>
							</div>
							${item.session_id ? html`<div class="session">${tr("会话：", "Session: ")}${this.#names.get(item.session_id) || item.session_id}</div>` : null}
							<div class="reason">${reasonText(item)}</div>
							${item.arguments_preview ? html`<div class="preview">${item.arguments_preview}</div>` : null}
							<div class="meta">${this.metaText(item)}</div>
							<div class="actions">
								<button class="allow" type="button" ?disabled=${this.#busy.has(item.token)} @click=${() => this.#decide(item, "allow")}>${tr("允许一次", "Allow once")}</button>
								<button class="deny" type="button" ?disabled=${this.#busy.has(item.token)} @click=${() => this.#decide(item, "deny")}>${tr("拒绝", "Deny")}</button>
							</div>
						</article>
					`)}
				</div>
			</section>
		`;
	}
}

customElements.define("sandbox-confirm", SandboxConfirm);
