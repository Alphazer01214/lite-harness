// 面板与对话框样式。组件跑在 Shadow DOM 里，继承 :root 的 CSS 变量。
// 旧壳提供 --text / --surface 等变量，新平台提供 --la-* 令牌；这里把两套
// 变量对齐成同一组别名，让面板在旧页面和新 Lit 壳里保持原有视觉。
import { css } from "/platform/ui/lit.js";

const THEME = css`
	:host {
		--text: var(--la-text, #1f2329);
		--text-muted: var(--la-muted, #7a828d);
		--surface: var(--la-panel, #ffffff);
		--surface-muted: var(--la-bg, #eef1f4);
		--border: var(--la-border, #e5e8ec);
		--border-strong: var(--la-border, #d6dbe2);
		--accent: var(--la-accent, #4d6bfe);
		--accent-strong: var(--la-accent, #2f4bd8);
		--accent-soft: color-mix(in srgb, var(--accent) 14%, transparent);
		--danger: var(--la-danger, #b42318);
		--danger-surface: color-mix(in srgb, var(--danger) 10%, transparent);
		--warning: var(--la-warning, #a15c00);
		--warning-surface: color-mix(in srgb, var(--warning) 12%, transparent);
		--success: var(--la-success, #1a7f37);
	}
`;

export const PANEL_STYLES = css`
	${THEME}

	:host {
		display: block;
	}

	.panel {
		display: flex;
		flex-direction: column;
		gap: 12px;
		min-height: 200px;
	}

	.panel-header {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
	}

	.panel-title {
		font-size: 13px;
		font-weight: 600;
		margin: 0 auto 0 0;
		color: var(--text);
	}

	.panel-hint {
		color: var(--text-muted);
		font-size: 12px;
	}

	button {
		font: inherit;
		border: 1px solid var(--border-strong);
		background: var(--surface);
		color: var(--text);
		border-radius: 6px;
		padding: 5px 10px;
		cursor: pointer;
	}

	button:hover:not(:disabled) { border-color: var(--accent); color: var(--accent-strong); }
	button:disabled { opacity: 0.5; cursor: not-allowed; }

	button.primary {
		background: var(--accent);
		border-color: var(--accent);
		color: #fff;
	}
	button.primary:hover:not(:disabled) { background: var(--accent-strong); color: #fff; }

	button.link {
		border: none;
		background: none;
		padding: 3px 6px;
		color: var(--text-muted);
	}
	button.link:hover:not(:disabled) { color: var(--accent-strong); }

	button.danger { color: var(--danger); }
	button.danger:hover:not(:disabled) { border-color: var(--danger); background: var(--danger-surface); }

	.provider-list {
		display: flex;
		flex-direction: column;
		gap: 10px;
	}

	.provider-card {
		border: 1px solid var(--border);
		border-radius: 10px;
		background: var(--surface);
		padding: 10px 12px;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.provider-card.drop-target { border-color: var(--accent); background: var(--accent-soft); }
	.provider-card.dragging { opacity: 0.5; }

	.provider-head {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
	}

	.provider-head > div[style] {
		flex: 1 1 150px;
	}

	.drag-handle {
		cursor: grab;
		color: var(--text-muted);
		font-size: 14px;
		user-select: none;
		padding: 2px 4px;
		border-radius: 4px;
	}
	.drag-handle:hover { background: var(--surface-muted); }

	.provider-avatar {
		width: 28px;
		height: 28px;
		flex: none;
		border-radius: 8px;
		background: var(--accent-soft);
		color: var(--accent-strong);
		display: flex;
		align-items: center;
		justify-content: center;
		font-weight: 600;
		font-size: 13px;
	}

	.provider-name {
		font-weight: 600;
		color: var(--text);
	}

	.provider-url {
		color: var(--text-muted);
		font-size: 12px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		max-width: 260px;
	}

	.badge {
		flex: none;
		font-size: 11px;
		border-radius: 999px;
		padding: 1px 8px;
		border: 1px solid var(--border-strong);
		color: var(--text-muted);
	}

	.badge.active {
		background: var(--accent-soft);
		border-color: var(--accent);
		color: var(--accent-strong);
	}

	.badge.key-missing {
		background: var(--warning-surface);
		border-color: var(--warning);
		color: var(--warning);
	}

	.provider-meta {
		display: flex;
		align-items: center;
		gap: 2px;
		margin-left: auto;
		flex-wrap: wrap;
		justify-content: flex-end;
	}

	.provider-meta .link {
		white-space: nowrap;
	}

	.probe-status {
		font-size: 12px;
		border-radius: 6px;
		padding: 3px 8px;
	}
	.probe-status.ok { color: var(--success); background: color-mix(in srgb, var(--success) 14%, transparent); }
	.probe-status.auth, .probe-status.network, .probe-status.parse, .probe-status.http {
		color: var(--danger);
		background: var(--danger-surface);
	}
	.probe-status.probing { color: var(--text-muted); background: var(--surface-muted); }

	.model-rows {
		display: flex;
		flex-direction: column;
		border-top: 1px dashed var(--border);
		padding-top: 8px;
		gap: 4px;
	}

	.model-row {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 12px;
		padding: 2px 4px;
		border-radius: 6px;
	}
	.model-row.drop-target { background: var(--accent-soft); }
	.model-row.dragging { opacity: 0.5; }

	.model-name { color: var(--text); }
	.model-label { color: var(--text-muted); }
	.model-chips { color: var(--text-muted); font-size: 11px; }

	.default-mark { color: var(--accent-strong); font-weight: 600; }

	.model-actions { margin-left: auto; display: flex; gap: 4px; }

	.panel-footer {
		display: flex;
		align-items: center;
		gap: 8px;
	}

	.status-line { font-size: 12px; color: var(--text-muted); }
	.status-line.success { color: var(--success); }
	.status-line.error { color: var(--danger); }

	details.advanced {
		border: 1px solid var(--border);
		border-radius: 10px;
		background: var(--surface);
		padding: 8px 12px;
	}

	details.advanced summary {
		cursor: pointer;
		color: var(--text-muted);
		font-size: 12px;
		user-select: none;
	}

	.advanced-grid {
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: 8px;
		padding: 10px 0 4px;
	}

	.advanced-field {
		display: flex;
		flex-direction: column;
		gap: 4px;
		font-size: 12px;
		color: var(--text-muted);
	}

	input, select {
		font: inherit;
		border: 1px solid var(--border-strong);
		border-radius: 6px;
		padding: 5px 8px;
		background: var(--surface);
		color: var(--text);
		width: 100%;
	}

	input:focus, select:focus { border-color: var(--accent); outline: none; }

	.empty-state {
		border: 1px dashed var(--border-strong);
		border-radius: 10px;
		padding: 24px;
		text-align: center;
		color: var(--text-muted);
		display: flex;
		flex-direction: column;
		gap: 10px;
		align-items: center;
	}
`;

// 编辑器与导入/导出 dialog 共用。dialog 挂在组件自己的 Shadow DOM 里，
// showModal() 会把它放进 top layer，仍然全屏居中。
export const DIALOG_STYLES = css`
	${THEME}

	.dialog {
		border: none;
		border-radius: 12px;
		background: var(--surface);
		color: var(--text);
		width: min(680px, 92vw);
		max-height: 88vh;
		padding: 0;
		box-shadow: 0 16px 48px rgba(0, 0, 0, 0.18);
	}

	.dialog::backdrop { background: rgba(15, 20, 30, 0.35); }

	.dialog-body {
		display: flex;
		flex-direction: column;
		padding: 16px 18px;
		gap: 12px;
		max-height: 88vh;
		overflow: auto;
	}

	.dialog-header {
		display: flex;
		align-items: center;
		gap: 8px;
	}

	.dialog-title { font-size: 14px; font-weight: 600; margin: 0 auto 0 0; }

	.step-tag {
		font-size: 11px;
		color: var(--accent-strong);
		background: var(--accent-soft);
		border-radius: 999px;
		padding: 1px 8px;
	}

	.preset-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(190px, 1fr));
		gap: 8px;
	}

	.preset-card {
		text-align: left;
		border: 1px solid var(--border);
		border-radius: 10px;
		background: var(--surface);
		padding: 10px 12px;
		cursor: pointer;
		display: flex;
		flex-direction: column;
		gap: 3px;
	}

	.preset-card:hover { border-color: var(--accent); }
	.preset-card.custom { grid-column: 1 / -1; }

	.preset-name { font-weight: 600; font-size: 13px; }
	.preset-url { color: var(--text-muted); font-size: 11px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.preset-notes { color: var(--text-muted); font-size: 11px; }

	.preset-bar {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 12px;
		color: var(--text-muted);
		background: var(--surface-muted);
		border-radius: 8px;
		padding: 6px 10px;
	}

	.preset-bar strong { color: var(--text); }

	.form-grid {
		display: grid;
		grid-template-columns: 1fr 2fr;
		gap: 8px 12px;
		align-items: center;
	}

	.form-field { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: var(--text-muted); }
	.form-field.span-2 { grid-column: 1 / -1; }

	.field-error { color: var(--danger); font-size: 11px; }

	.models-editor {
		border: 1px solid var(--border);
		border-radius: 10px;
		padding: 10px 12px;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.models-editor-title {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 12px;
		color: var(--text-muted);
	}
	.models-editor-title strong { color: var(--text); font-weight: 600; }
	.models-editor-title .actions { margin-left: auto; display: flex; gap: 6px; }

	.model-edit-row {
		display: grid;
		grid-template-columns: 1.4fr 1fr 0.8fr 0.8fr auto auto;
		gap: 6px;
		align-items: center;
	}

	.model-edit-row input[type="checkbox"] { width: auto; }

	.remote-model-row {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 12px;
		padding: 3px 6px;
		border-radius: 6px;
	}
	.remote-model-row:hover { background: var(--surface-muted); }
	.remote-model-owner { color: var(--text-muted); font-size: 11px; margin-left: auto; }

	.remote-list {
		max-height: 180px;
		overflow: auto;
		border: 1px dashed var(--border-strong);
		border-radius: 8px;
		padding: 4px;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}

	.dialog-footer {
		display: flex;
		align-items: center;
		gap: 8px;
		margin-top: 4px;
	}

	.dialog-footer .spacer { flex: 1; }

	.section-note { font-size: 11px; color: var(--text-muted); }

	.import-summary {
		border: 1px dashed var(--border-strong);
		border-radius: 8px;
		padding: 10px 12px;
		font-size: 12px;
		color: var(--text-muted);
		display: flex;
		flex-direction: column;
		gap: 4px;
	}
`;
