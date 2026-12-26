import { editorError, tr } from "./i18n.js";
import { PluginElement } from "/platform/ui/base.js";
import { css, html, repeat } from "/platform/ui/lit.js";
import { panelStyles } from "./styles.js";
import { errorMessage, stringify } from "./client.js";

const labels = {
	get system_prompt() { return tr("系统", "System"); },
	get runtime_context() { return tr("运行环境", "Runtime"); },
	get plan() { return tr("计划", "Plan"); },
	get context_compaction() { return tr("压缩摘要", "Compaction summary"); },
	get checkpoint() { return tr("步骤提醒", "Step reminder"); },
	get failure_guard() { return tr("失败提醒", "Failure reminder"); },
	get code_advice() { return tr("代码建议", "Code suggestions"); },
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
			this.error = e?.code === "session_conflict"
				? tr("会话已更新，请在最新版本中复核修改", "The session has changed. Review your edits against the latest version.")
				: editorError(errorMessage(e));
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
			throw new Error(tr("会话已经回退或重开，请放弃草稿并重新加载。", "The session was rolled back or reopened. Discard the draft and reload."));
		this.steps = steps;
		this.redo = redo;
		this.view = next;
		this.form = null;
		if (rebase) this.notice = tr("已按最新记录重新预览，请复核后应用。", "Preview updated with the latest events. Review before applying.");
	}

	stage(...ops) {
		if (ops.length) return this.run(() => this.preview([...this.steps, ops]));
	}

	commit(reset = false) {
		if (reset && !confirm(tr("恢复默认上下文并清除本会话的自定义消息、工具设置和旧摘要？原始会话将保留。", "Restore default context and clear custom messages, tool settings and previous summaries for this session? The original session will be kept."))) return;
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
			this.notice = reset ? tr("已恢复默认上下文", "Default context restored") : tr("已应用，将用于下次装配。", "Changes will apply to the next request.");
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
				this.error = tr("请检查工具调用的 JSON 数组。", "Check the JSON array of tool calls.");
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
			<div class="actions"><strong>${r ? tr("编辑", "Edit") : tr("添加消息", "Add message")} ${labels[r?.kind] || ""}</strong>
			${
				movable
					? html`<select aria-label=${tr("消息角色", "Message role")} @change=${(e) => (f.role = e.target.value)}>
				${roles.map((role) => html`<option .selected=${f.role === role}>${role}</option>`)}</select>`
					: r.role
			}</div>
			${r && isRule(r) ? html`<span class="muted">${tr("仅在触发时使用以下文本，恢复原文可重新启用自动生成。", "This text is used only when triggered. Restore the original to enable automatic generation.")}</span>` : null}
			<textarea aria-label=${tr("消息正文", "Message text")} spellcheck="false" .value=${f.text} @input=${(e) => (f.text = e.target.value)}></textarea>
			${
				r?.tool_calls?.length
					? html`${tr("工具调用 · 保留 ID 和类型", "Tool calls · Keep IDs and types")}
				<textarea class="args" aria-label=${tr("工具调用", "Tool calls")} spellcheck="false" .value=${f.args} @input=${(e) => (f.args = e.target.value)}></textarea>`
					: null
			}
			${r?.files?.map(
				(file, i) => html`<label><input type="checkbox" .checked=${f.files.has(i)}
				@change=${(e) => (e.target.checked ? f.files.add(i) : f.files.delete(i))}>${tr("排除附件", "Exclude attachments")} ${file.name || i + 1}</label>`,
			)}
			<div class="actions"><button @click=${() => {
				this.form = null;
				this.error = "";
			}}>${tr("取消", "Cancel")}</button>
				<button class="primary" ?disabled=${this.busy} @click=${() => this.saveForm()}>${tr("预览修改", "Preview changes")}</button></div>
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
		return html`<details class="batch"><summary>${tr("批量操作与模板", "Batch actions and templates")}</summary>
			<div class="actions">
				<select aria-label=${tr("按角色选择", "Select by role")}><option value="">${tr("全部对话", "All messages")}</option>${[...roles, "tool"].map((r) => html`<option>${r}</option>`)}</select>
				<input aria-label=${tr("起始序号", "Start index")} type="number" min="1" placeholder=${tr("从 #", "From #")}>
				<input aria-label=${tr("结束序号", "End index")} type="number" min="1" placeholder=${tr("至 #", "To #")}>
			</div>
			<div class="actions"><button @click=${() => this.batch(true)}>${tr("批量排除", "Exclude selected")}</button>
			<button @click=${() => this.batch(false)}>${tr("批量恢复", "Restore selected")}</button>
			<button @click=${() => this.commit(true)} ?disabled=${!this.view.customized || this.busy}>${tr("恢复默认", "Restore defaults")}</button></div>
			<div class="actions">
				<button @click=${() => this.exportTemplate()}>${tr("导出模板", "Export template")}</button>
				<button @click=${(e) => e.target.nextElementSibling.click()}>${tr("导入模板", "Import template")}</button>
				<input type="file" hidden accept=".json" @change=${(e) => this.importTemplate(e.target)}>
			</div>
			<span class="muted">${tr("模板仅包含自定义消息、已改的系统与运行规则及工具排除项。分享前请检查其中的私人信息。", "Templates include custom messages, edited system and runtime rules, and tool exclusions. Check for private information before sharing.")}</span>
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
			if (file.size > 4 * 1024 * 1024) throw new Error(tr("模板不能超过 4 MiB", "Templates cannot exceed 4 MiB."));
			const { version, operations } = JSON.parse(await file.text());
			if (version !== 1 || !Array.isArray(operations)) throw new Error(tr("模板格式不正确", "Invalid template format"));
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
					throw new Error(tr("模板操作不受支持", "Unsupported template operation"));
				return { op, key: keys.get(key) || key, text, role, value };
			});
			await this.preview([...this.steps, ops]);
			this.notice = tr("模板已载入，请检查后应用。", "Template loaded. Review before applying.");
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
				? tr("按需自动生成", "Generated on demand")
				: r.tool_calls?.length
					? tr("工具调用 × ", "Tool calls × ") + r.tool_calls.length
					: r.truncated
						? tr("正文已截断", "Content truncated")
						: tr("空消息", "Empty message"));
		const off = r.excluded || blocked || r.deleted || r.covered;
		return html`<article class=${off ? "off" : ""}>
			<div class="line">
				<input type="checkbox" title=${tr("勾选排除", "Check to exclude")} aria-label=${tr("排除 ", "Exclude ") + label + " " + (r.seq || key)}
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
					${off || r.changed || custom ? html`<span class="tag">${r.deleted ? tr("已删除", "Deleted") : blocked ? tr("随组排除", "Excluded with group") : r.excluded ? tr("已排除", "Excluded") : r.covered ? tr("已压缩", "Compacted") : custom ? tr("自定义", "Custom") : r.hide_result ? tr("已隐藏", "Hidden") : tr("已修改", "Edited")}</span>` : null}
					<span>${open ? "⌄" : "›"}</span>
				</button>
			</div>
			${
				open
					? html`<div class="body">
				<pre>${r.text || text}</pre>
				${r.kind === "code_advice" ? html`<div class="muted">${tr("按需提示 Go 代码位置、阅读成本和过期读段。勾选排除并应用后，本会话停用自动建议，仍可主动查询。", "Suggests Go code locations, reading costs and outdated excerpts. Exclude and apply to turn off automatic suggestions for this session. Manual queries still work.")}</div>` : null}
				${r.truncated ? html`<div class="muted">${tr("此处仅为预览，编辑时加载全文。", "Preview only. Edit to load the full text.")}</div>` : null}
				${r.tool_calls?.length ? html`<pre>${stringify(r.tool_calls)}</pre>` : null}
				${r.files?.map((file, i) => html`<div>${r.omit_files?.includes(i) ? tr("已排除附件", "Attachments excluded") : tr("附件", "Attachments")} · ${file.name || i + 1}</div>`)}
				${r.tool_call_id ? html`<div class="muted">${r.tool_call_id} ${tr("· 排除将同时移除对应调用，隐藏仅替换结果。", "· Excluding also removes the call. Hiding replaces only the result.")}</div>` : null}
				${r.covered ? html`<div>${tr("修改这条历史会使旧摘要失效。", "Editing this event invalidates the existing summary.")}</div>` : null}
				<div class="actions">
					${!r.deleted && r.kind !== "code_advice" ? html`<button @click=${() => this.edit(r)}>${tr("编辑", "Edit")}</button>` : null}
					${!custom && (r.changed || r.excluded) ? html`<button @click=${() => this.stage({ op: "restore", key })}>${tr("恢复原文", "Restore original")}</button>` : null}
					${r.role === "tool" ? html`<button @click=${() => this.stage({ op: "hide", key, value: !r.hide_result })}>${r.hide_result ? tr("显示结果", "Show result") : tr("隐藏结果", "Hide result")}</button>` : null}
					<button @click=${() => this.stage({ op: "delete", key, value: !r.deleted })}>${r.deleted ? tr("还原", "Restore") : tr("删除", "Delete")}</button>
					${
						index >= 0
							? html`
						<button @click=${() => this.edit(null, key)}>${tr("前插", "Insert before")}</button>
						<button @click=${() => this.edit(null, groups[index + 1] || "")}>${tr("后插", "Insert after")}</button>
						<button ?disabled=${index === 0} @click=${() => this.stage({ op: "move", key, before: groups[index - 1] })}>${tr("上移", "Move up")}</button>
						<button ?disabled=${index + 1 === groups.length} @click=${() => this.stage({ op: "move", key, before: groups[index + 2] || "" })}>${tr("下移", "Move down")}</button>`
							: null
					}
					${r.turn ? html`<button @click=${() => this.stage(...this.view.rows.filter((x) => x.turn === r.turn).map((x) => ({ op: "exclude", key: x.key, value: !r.excluded })))}>${r.excluded ? tr("恢复整轮", "Restore turn") : tr("排除整轮", "Exclude turn")}</button>` : null}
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
			${removed ? html`<button class="flat" @click=${() => (this.showRemoved = !this.showRemoved)}>${this.showRemoved ? tr("收起", "Collapse") : tr("显示", "Show")}${tr("已删除的", " deleted")} ${removed} ${tr("条", "messages")}</button>` : null}
			${
				this.view.covered_to_seq
					? html`<button class="flat" @click=${() =>
							this.run(async () => {
								this.expanded = !this.expanded;
								this.limit = this.expanded ? Math.max(this.limit, history.length + 40) : 40;
								await this.preview(this.steps, this.redo);
							})}>${this.expanded ? tr("收起", "Collapse") : tr("展开", "Expand")}${tr("已压缩历史 · 至 #", " compacted history · Through #")}${this.view.covered_to_seq}</button>`
					: null
			}
			${repeat(
				list,
				(r) => r.key,
				(r) => html`
				${r === history[start] && start > 0 ? html`<button class="flat" @click=${() => (this.limit += 40)}>${tr("显示更早的消息（", "Show earlier messages (")}${start}${tr("）", ")")}</button>` : null}
				${r.kind === "checkpoint" ? html`<div class="section-title">${tr("动态提示 · 仅在触发时加入", "Dynamic prompts · Included only when triggered")}</div>` : null}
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
				<span>${tr("预计", "Estimated")} ${v.estimated_tokens.toLocaleString()}${v.window ? " / " + v.window.toLocaleString() : ""} tokens · ${v.count} ${tr("条 ·", "messages ·")} ${count} ${tr("个工具", "tools")}</span>
				${
					tools
						? html`<span>${tr("勾选的工具将从模型目录排除", "Checked tools will be excluded from the model’s tool list.")}</span>`
						: html`
					<button @click=${() => this.edit(null)} ?disabled=${this.busy}>${tr("＋ 添加消息", "+ Add message")}</button>
					<span class="spacer"></span><span>${tr("勾选排除 ·", "Check to exclude ·")} ${v.rows.filter((r) => r.excluded).length} ${tr("条", "messages")}</span>`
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
					<details><summary>${tr("参数", "Arguments")}</summary><pre>${stringify(t.parameters)}</pre></details>
				</div>`,
							)
						: this.renderRows()
				}
			</div>
			${v.invalidated ? html`<div class="note">${tr("应用后旧摘要失效，将按修改后的历史重新计算。", "Applying changes invalidates the existing summary. It will be recalculated from the edited history.")}</div>` : null}
			${
				dirty || this.redo.length
					? html`<footer>
				<button ?disabled=${!dirty || this.busy} @click=${() => this.run(() => this.preview(this.steps.slice(0, -1), [...this.redo, this.steps.at(-1)]))}>${tr("撤销", "Undo")}</button>
				<button ?disabled=${!this.redo.length || this.busy} @click=${() => this.run(() => this.preview([...this.steps, this.redo.at(-1)], this.redo.slice(0, -1)))}>${tr("重做", "Redo")}</button>
				<button ?disabled=${this.busy} @click=${() => this.discard()}>${tr("放弃", "Discard")}</button>
				<span class="spacer"></span>
				<button class="primary" ?disabled=${!dirty || this.busy} @click=${() => this.commit()}>${tr("应用修改", "Apply changes")}</button>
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
						})}>${tr("按最新记录复核", "Review latest events")}</button>
					<button @click=${() => this.discard()}>${tr("放弃并刷新", "Discard and refresh")}</button></div>`
						: null
				}
			</div>`
					: null
			}
			${this.notice ? html`<div class="note" role="status">${this.notice}</div>` : null}
			${this.form ? this.renderForm() : this.view ? this.renderView() : this.busy ? html`<div class="note">${tr("正在读取上下文…", "Loading context…")}</div>` : null}
		`;
	}
}

customElements.define("prompter-editor", PrompterEditor);
