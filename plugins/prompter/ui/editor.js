import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat } from "/platform/ui/lit.js";
import { panelStyles } from "./styles.js";
import { errorMessage, stringify } from "./client.js";

const labels = {
	system_prompt: "系统",
	runtime_context: "运行环境",
	plan: "计划",
	context_compaction: "压缩摘要",
	checkpoint: "步骤提醒",
	failure_guard: "失败提醒",
	code_advice: "代码建议",
};
const roles = ["user", "assistant", "system", "developer"];
const customKey = () => "c:" + (globalThis.crypto?.randomUUID?.() || Date.now() + "-" + Math.random());
const isRule = (row) => ["checkpoint", "failure_guard", "code_advice"].includes(row.kind);

class PrompterEditor extends PluginElement {
	static properties = {
		sessionId: {},
		model: {},
		section: {},
		view: { state: true },
		busy: { state: true },
		error: { state: true },
		notice: { state: true },
		form: { state: true },
		limit: { state: true },
		expanded: { state: true },
		showRemoved: { state: true },
	};
	static styles = [
		panelStyles,
		css`
		:host { display:flex; flex-direction:column; overflow:hidden; min-height:0; font:inherit; }
		* { box-sizing:border-box; }
		.scroll { flex:1; overflow:auto; min-height:0; padding:0 10px 10px; }
		.bar,.actions,footer { display:flex; align-items:center; flex-wrap:wrap; gap:5px; }
		.bar,footer { padding:8px 10px; font-size:11px; }
		footer { border-top:1px solid var(--border); }
		.bar > span:first-child { flex-basis:100%; color:var(--text-muted); font-variant-numeric:tabular-nums; }
		button,select { font:inherit; padding:4px 7px; min-height:26px; }
		button.primary { background:var(--accent,#4169e1); color:white; border-color:transparent; }
		button.flat { border:0; text-align:left; padding:3px; }
		button.flat:hover { color:var(--accent-strong,#4261cd); }
		input,textarea,select { color:inherit; accent-color:var(--accent,#4261cd); }
		select,input[type=number] { min-width:0; max-width:100%; background:var(--surface); border:1px solid var(--border); border-radius:5px; }
		input[type=number] { width:60px; padding:4px; }
		label { display:flex; align-items:center; gap:4px; cursor:pointer; overflow-wrap:anywhere; }
		input[type=checkbox] { flex:none; margin:0; width:14px; height:14px; cursor:pointer; }
		article { margin:5px 0; background:var(--surface); border:1px solid var(--border,#ddd); border-radius:7px; overflow:hidden; }
		article.off { background:transparent; border-style:dashed; }
		.off .titleline { opacity:.6; }
		.line { display:flex; align-items:center; gap:5px; padding:5px 7px; }
		.titleline { display:flex; align-items:center; flex:1; gap:5px; min-width:0; font-size:11px; }
		.titleline strong { color:var(--accent-strong,#4261cd); }
		.titleline .clip { text-overflow:ellipsis; overflow:hidden; white-space:nowrap; flex:1; }
		.body { border-top:1px solid var(--border); padding:7px; font-size:11px; overflow-wrap:anywhere; }
		.body pre { margin:0 0 6px; max-height:260px; }
		.body label { margin:6px 0; }
		.actions { margin-top:6px; }
		.config { display:flex; flex-direction:column; min-height:0; margin:6px 10px 10px; padding:8px; overflow:auto; gap:6px; }
		.config textarea { flex:1 0 160px; margin:0; }
		.config textarea.args { min-height:95px; flex-basis:95px; }
		.note,.error { padding:6px 10px; font-size:11px; overflow-wrap:anywhere; }
		.note { color:var(--text-muted); }
		.error { margin:4px 10px; }
		.tool { padding:8px; margin:5px 0; border:1px solid var(--border); border-radius:7px; font-size:11px; overflow-wrap:anywhere; }
		.tool label { font-size:12px; font-weight:600; margin-bottom:4px; }
		.batch { font-size:11px; }
		.batch .actions { margin:8px 0; }
		.tag { white-space:nowrap; }
	`,
	];

	steps = [];
	redo = [];
	opened = new Set();
	constructor() {
		super();
		this.limit = 40;
		this.expanded = false;
		this.busy = false;
		this.error = "";
		this.notice = "";
	}

	updated(changes) {
		if (changes.has("model") || changes.has("sessionId")) this.refresh();
	}

	request(method, extra = {}) {
		return this.bridge.call("prompter", "context." + method, {
			session_id: this.sessionId,
			model: this.model,
			expanded: this.expanded,
			...extra,
		});
	}

	async run(work, refreshing = false) {
		if (this.busy) return;
		this.busy = true;
		this.error = "";
		if (!refreshing) this.notice = "";
		try {
			await work();
		} catch (e) {
			this.error = errorMessage(e);
		} finally {
			this.busy = false;
			if (this.pending) {
				this.pending = false;
				this.refresh();
			}
		}
	}

	refresh() {
		if (!this.isConnected || !this.sessionId) return;
		if (this.busy) {
			this.pending = true;
			return;
		}
		if (this.steps.length || this.form || this.redo.length) return;
		return this.run(async () => {
			this.view = await this.request("preview");
		}, true);
	}

	async preview(steps, redo = [], rebase = false) {
		const expected = this.view.version;
		const next = await this.request("preview", {
			operations: steps.flat(),
			expected: rebase ? undefined : expected,
		});
		if (next.version.history_id !== expected.history_id)
			throw new Error("会话已经回退或重开，请放弃草稿并重新加载。");
		this.steps = steps;
		this.redo = redo;
		this.view = next;
		this.form = null;
		if (rebase) this.notice = "已按最新记录重新预览，请复核后应用。";
	}

	stage(...ops) {
		if (ops.length) return this.run(() => this.preview([...this.steps, ops]));
	}

	commit(reset = false) {
		if (reset && !confirm("恢复默认上下文并清除本会话的自定义消息、工具设置和旧摘要？原始会话将保留。")) return;
		this.run(async () => {
			await this.request(reset ? "reset" : "apply", {
				operations: reset ? [] : this.steps.flat(),
				expected: this.view.version,
			});
			this.steps = [];
			this.redo = [];
			this.form = null;
			this.expanded = false;
			this.view = await this.request("preview");
			this.notice = reset ? "已恢复默认上下文" : "已应用，将用于下次装配。";
		});
	}

	edit(row, before = "") {
		this.run(async () => {
			if (row?.truncated)
				row = await this.request("message", {
					key: row.key,
					operations: this.steps.flat(),
					expected: this.view.version,
				});
			this.form = {
				row,
				before,
				text: row?.text || "",
				role: row?.role || "user",
				args: stringify(row?.tool_calls || []),
				files: new Set(row?.omit_files || []),
			};
			await this.updateComplete;
			this.renderRoot.querySelector("textarea")?.focus();
		});
	}

	saveForm() {
		const { row, before, text, role, args, files } = this.form;
		if (!row) {
			const key = customKey();
			this.opened.add(key);
			return this.stage({ op: "insert", key, before, text, role });
		}
		const op = { op: "edit", key: row.key };
		if (text !== row.text) op.text = text;
		if (role !== row.role) op.role = role;
		if (row.files?.length) op.omit_files = [...files];
		if (row.tool_calls?.length && args !== stringify(row.tool_calls)) {
			try {
				op.tool_calls = JSON.parse(args);
				if (!Array.isArray(op.tool_calls)) throw new Error();
			} catch {
				this.error = "请检查工具调用的 JSON 数组。";
				return;
			}
		}
		return this.stage(op);
	}

	renderForm() {
		const f = this.form;
		const r = f.row;
		const movable = !r || (r.group === r.key && !r.tool_calls?.length);
		return html`<div class="config">
			<div class="actions"><strong>${r ? "编辑" : "添加消息"} ${labels[r?.kind] || ""}</strong>
			${
				movable
					? html`<select aria-label="消息角色" @change=${(e) => (f.role = e.target.value)}>
				${roles.map((role) => html`<option .selected=${f.role === role}>${role}</option>`)}</select>`
					: r.role
			}</div>
			${r && isRule(r) ? html`<span class="muted">仅在触发时使用以下文本，恢复原文可重新启用自动生成。</span>` : null}
			<textarea aria-label="消息正文" spellcheck="false" .value=${f.text} @input=${(e) => (f.text = e.target.value)}></textarea>
			${
				r?.tool_calls?.length
					? html`工具调用 · 保留 ID 和类型
				<textarea class="args" aria-label="工具调用" spellcheck="false" .value=${f.args} @input=${(e) => (f.args = e.target.value)}></textarea>`
					: null
			}
			${r?.files?.map(
				(file, i) => html`<label><input type="checkbox" .checked=${f.files.has(i)}
				@change=${(e) => (e.target.checked ? f.files.add(i) : f.files.delete(i))}>排除附件 ${file.name || i + 1}</label>`,
			)}
			<div class="actions"><button @click=${() => {
				this.form = null;
				this.error = "";
			}}>取消</button>
				<button class="primary" ?disabled=${this.busy} @click=${() => this.saveForm()}>预览修改</button></div>
		</div>`;
	}

	batch(exclude) {
		const panel = this.renderRoot.querySelector(".batch");
		const role = panel.querySelector("select").value;
		const [min, max] = [...panel.querySelectorAll("input")].map((n) => Number(n.value));
		const rows = this.view.rows.filter(
			(r) =>
				r.group &&
				!r.deleted &&
				!r.covered &&
				(!role || r.role === role) &&
				(!min || r.seq >= min) &&
				(!max || r.seq <= max) &&
				!!r.excluded !== exclude,
		);
		this.stage(...rows.map((r) => ({ op: "exclude", key: r.key, value: exclude })));
	}

	renderBatch() {
		return html`<details class="batch"><summary>批量操作与模板</summary>
			<div class="actions">
				<select aria-label="按角色选择"><option value="">全部对话</option>${[...roles, "tool"].map((r) => html`<option>${r}</option>`)}</select>
				<input aria-label="起始序号" type="number" min="1" placeholder="从 #">
				<input aria-label="结束序号" type="number" min="1" placeholder="至 #">
			</div>
			<div class="actions"><button @click=${() => this.batch(true)}>批量排除</button>
			<button @click=${() => this.batch(false)}>批量恢复</button>
			<button @click=${() => this.commit(true)} ?disabled=${!this.view.customized || this.busy}>恢复默认</button></div>
			<div class="actions">
				<button @click=${() => this.exportTemplate()}>导出模板</button>
				<button @click=${(e) => e.target.nextElementSibling.click()}>导入模板</button>
				<input type="file" hidden accept=".json" @change=${(e) => this.importTemplate(e.target)}>
			</div>
			<span class="muted">模板仅包含自定义消息、已改的系统与运行规则及工具排除项。分享前请检查其中的私人信息。</span>
		</details>`;
	}

	exportTemplate() {
		this.run(async () => {
			const operations = [];
			for (let row of this.view.rows) {
				if (
					row.deleted ||
					row.covered ||
					(row.group && !row.key.startsWith("c:")) ||
					["plan", "context_compaction"].includes(row.kind)
				)
					continue;
				if (row.changed) {
					if (row.truncated)
						row = await this.request("message", {
							key: row.key,
							operations: this.steps.flat(),
							expected: this.view.version,
						});
					operations.push({ op: row.group ? "insert" : "edit", key: row.key, text: row.text, role: row.role });
				}
				if (row.excluded) operations.push({ op: "exclude", key: row.key, value: true });
			}
			for (const key of this.view.disabled_tools || []) operations.push({ op: "tool", key, value: true });
			const link = document.createElement("a");
			link.download = "context-template.json";
			link.href = URL.createObjectURL(
				new Blob([JSON.stringify({ version: 1, operations }, null, 2)], { type: "application/json" }),
			);
			link.click();
			setTimeout(() => URL.revokeObjectURL(link.href), 1000);
		});
	}

	importTemplate(input) {
		const file = input.files[0];
		input.value = "";
		if (!file) return;
		this.run(async () => {
			if (file.size > 4 * 1024 * 1024) throw new Error("模板不能超过 4 MiB");
			const { version, operations } = JSON.parse(await file.text());
			if (version !== 1 || !Array.isArray(operations)) throw new Error("模板格式不正确");
			const keys = new Map();
			const ops = operations.map(({ op, key, text, role, value }) => {
				if (op === "insert") keys.set(key, customKey());
				else if (
					op !== "tool" &&
					(!["edit", "exclude"].includes(op) ||
						(!(key === "code_advice" && op === "exclude") &&
							!["system_prompt", "runtime_context", "checkpoint", "failure_guard"].includes(key) &&
							!keys.has(key)))
				)
					throw new Error("模板操作不受支持");
				return { op, key: keys.get(key) || key, text, role, value };
			});
			await this.preview([...this.steps, ops]);
			this.notice = "模板已载入，请检查后应用。";
		});
	}

	renderRow(r, groups, blocked) {
		const open = this.opened.has(r.key);
		const key = r.key;
		const custom = key.startsWith("c:");
		const label = labels[r.kind] || r.role;
		const index = groups.indexOf(key);
		const rule = isRule(r);
		const text =
			r.text ||
			(rule
				? "按需自动生成"
				: r.tool_calls?.length
					? "工具调用 × " + r.tool_calls.length
					: r.truncated
						? "正文已截断"
						: "空消息");
		const off = r.excluded || blocked || r.deleted || r.covered;
		return html`<article class=${off ? "off" : ""}>
			<div class="line">
				<input type="checkbox" title="勾选排除" aria-label=${"排除 " + label + " " + (r.seq || key)}
					.checked=${!!r.excluded || blocked} ?disabled=${blocked || r.deleted || this.busy}
					@click=${(e) => {
						e.preventDefault();
						this.stage({ op: "exclude", key, value: e.target.checked });
					}}>
				<button class="flat titleline" aria-expanded=${String(open)}
					@click=${() => {
						open ? this.opened.delete(key) : this.opened.add(key);
						this.requestUpdate();
					}}>
					<strong>${label}</strong>${r.seq ? html`<span class="muted">#${r.seq}</span>` : null}
					<span class="clip">${text.slice(0, 160)}</span>
					${off || r.changed || custom ? html`<span class="tag">${r.deleted ? "已删除" : blocked ? "随组排除" : r.excluded ? "已排除" : r.covered ? "已压缩" : custom ? "自定义" : r.hide_result ? "已隐藏" : "已修改"}</span>` : null}
					<span>${open ? "⌄" : "›"}</span>
				</button>
			</div>
			${
				open
					? html`<div class="body">
				<pre>${r.text || text}</pre>
				${r.kind === "code_advice" ? html`<div class="muted">按需提示 Go 代码位置、阅读成本和过期读段。勾选排除并应用后，本会话停用自动建议，仍可主动查询。</div>` : null}
				${r.truncated ? html`<div class="muted">此处仅为预览，编辑时加载全文。</div>` : null}
				${r.tool_calls?.length ? html`<pre>${stringify(r.tool_calls)}</pre>` : null}
				${r.files?.map((file, i) => html`<div>${r.omit_files?.includes(i) ? "已排除附件" : "附件"} · ${file.name || i + 1}</div>`)}
				${r.tool_call_id ? html`<div class="muted">${r.tool_call_id} · 排除将同时移除对应调用，隐藏仅替换结果。</div>` : null}
				${r.covered ? html`<div>修改这条历史会使旧摘要失效。</div>` : null}
				<div class="actions">
					${!r.deleted && r.kind !== "code_advice" ? html`<button @click=${() => this.edit(r)}>编辑</button>` : null}
					${!custom && (r.changed || r.excluded) ? html`<button @click=${() => this.stage({ op: "restore", key })}>恢复原文</button>` : null}
					${r.role === "tool" ? html`<button @click=${() => this.stage({ op: "hide", key, value: !r.hide_result })}>${r.hide_result ? "显示结果" : "隐藏结果"}</button>` : null}
					<button @click=${() => this.stage({ op: "delete", key, value: !r.deleted })}>${r.deleted ? "还原" : "删除"}</button>
					${
						index >= 0
							? html`
						<button @click=${() => this.edit(null, key)}>前插</button>
						<button @click=${() => this.edit(null, groups[index + 1] || "")}>后插</button>
						<button ?disabled=${index === 0} @click=${() => this.stage({ op: "move", key, before: groups[index - 1] })}>上移</button>
						<button ?disabled=${index + 1 === groups.length} @click=${() => this.stage({ op: "move", key, before: groups[index + 2] || "" })}>下移</button>`
							: null
					}
					${r.turn ? html`<button @click=${() => this.stage(...this.view.rows.filter((x) => x.turn === r.turn).map((x) => ({ op: "exclude", key: x.key, value: !r.excluded })))}>${r.excluded ? "恢复整轮" : "排除整轮"}</button>` : null}
				</div>
			</div>`
					: null
			}
		</article>`;
	}

	renderRows() {
		const rows = this.view.rows;
		const owners = new Set(
			rows.filter((r) => r.group === r.key && (r.excluded || r.deleted)).map((r) => r.key),
		);
		const groups = rows.filter((r) => r.group === r.key).map((r) => r.key);
		const removed = rows.filter((r) => r.deleted).length;
		const filtered = rows.filter((r) => this.showRemoved || !r.deleted);
		const history = filtered.filter((r) => r.group);
		const start = Math.max(0, history.length - this.limit);
		const shown = new Set(history.slice(start));
		const list = filtered.filter((r) => !r.group || shown.has(r));
		return html`
			${this.renderBatch()}
			${removed ? html`<button class="flat" @click=${() => (this.showRemoved = !this.showRemoved)}>${this.showRemoved ? "收起" : "显示"}已删除的 ${removed} 条</button>` : null}
			${
				this.view.covered_to_seq
					? html`<button class="flat" @click=${() =>
							this.run(async () => {
								this.expanded = !this.expanded;
								this.limit = this.expanded ? Math.max(this.limit, history.length + 40) : 40;
								await this.preview(this.steps, this.redo);
							})}>${this.expanded ? "收起" : "展开"}已压缩历史 · 至 #${this.view.covered_to_seq}</button>`
					: null
			}
			${repeat(
				list,
				(r) => r.key,
				(r) => html`
				${r === history[start] && start > 0 ? html`<button class="flat" @click=${() => (this.limit += 40)}>显示更早的消息（${start}）</button>` : null}
				${r.kind === "checkpoint" ? html`<div class="section-title">动态提示 · 仅在触发时加入</div>` : null}
				${this.renderRow(r, groups, r.group !== r.key && owners.has(r.group))}`,
			)}
		`;
	}

	renderView() {
		const v = this.view;
		const dirty = this.steps.length > 0;
		const tools = this.section === "tools";
		const off = new Set(v.disabled_tools || []);
		const count = v.tools.filter((t) => !off.has(t.name)).length;
		return html`
			<div class="bar">
				<span>预计 ${v.estimated_tokens.toLocaleString()}${v.window ? " / " + v.window.toLocaleString() : ""} tokens · ${v.count} 条 · ${count} 个工具</span>
				${
					tools
						? html`<span>勾选的工具将从模型目录排除</span>`
						: html`
					<button @click=${() => this.edit(null)} ?disabled=${this.busy}>＋ 添加消息</button>
					<span class="spacer"></span><span>勾选排除 · ${v.rows.filter((r) => r.excluded).length} 条</span>`
				}
			</div>
			<div class="scroll">
				${
					tools
						? repeat(
								v.tools,
								(t) => t.name,
								(t) => html`<div class="tool">
					<label><input type="checkbox" .checked=${off.has(t.name)} ?disabled=${this.busy}
						@click=${(e) => {
							e.preventDefault();
							this.stage({ op: "tool", key: t.name, value: e.target.checked });
						}}>${t.name}</label>
					<span class="muted">${t.description}</span>
					<details><summary>参数</summary><pre>${stringify(t.parameters)}</pre></details>
				</div>`,
							)
						: this.renderRows()
				}
			</div>
			${v.invalidated ? html`<div class="note">应用后旧摘要失效，将按修改后的历史重新计算。</div>` : null}
			${
				dirty || this.redo.length
					? html`<footer>
				<button ?disabled=${!dirty || this.busy} @click=${() => this.run(() => this.preview(this.steps.slice(0, -1), [...this.redo, this.steps.at(-1)]))}>撤销</button>
				<button ?disabled=${!this.redo.length || this.busy} @click=${() => this.run(() => this.preview([...this.steps, this.redo.at(-1)], this.redo.slice(0, -1)))}>重做</button>
				<button ?disabled=${this.busy} @click=${() => this.discard()}>放弃</button>
				<span class="spacer"></span>
				<button class="primary" ?disabled=${!dirty || this.busy} @click=${() => this.commit()}>应用修改</button>
			</footer>`
					: null
			}
		`;
	}

	discard() {
		this.form = null;
		this.steps = [];
		this.redo = [];
		this.refresh();
	}

	render() {
		return html`
			${
				this.error
					? html`<div class="error" role="alert">${this.error}
				${
					this.view
						? html`<div class="actions">
					<button @click=${() =>
						this.run(async () => {
							const form = this.form;
							await this.preview(this.steps, this.redo, true);
							this.form = form;
						})}>按最新记录复核</button>
					<button @click=${() => this.discard()}>放弃并刷新</button></div>`
						: null
				}
			</div>`
					: null
			}
			${this.notice ? html`<div class="note" role="status">${this.notice}</div>` : null}
			${this.form ? this.renderForm() : this.view ? this.renderView() : this.busy ? html`<div class="note">正在读取上下文…</div>` : null}
		`;
	}
}

customElements.define("prompter-editor", PrompterEditor);
