// 三个面板共享的样式，用 Lit 的 css 模块导出；
// BASE 会被各面板的静态 styles 嵌套复用（css`` 支持嵌套 CSSResult）。
// 颜色全部走 /platform/ui/tokens.js 的令牌，浅/深色随 html[data-theme] 切换。
import { css } from "/platform/ui/lit.js";

export const BASE = css`
:host {
	--sx-font: var(--la-font);
	--sx-mono: var(--la-mono);

	display: block;
	height: 100%;
	min-width: 0;
	color: var(--la-text);
	background: var(--la-bg);
	font: 13px/1.5 var(--la-font);
	-webkit-font-smoothing: antialiased;
}

:host([hidden]) { display: none; }

*, *::before, *::after { box-sizing: border-box; }

button, input, textarea, select { font: inherit; color: inherit; }

button { cursor: pointer; }

button:focus-visible,
input:focus-visible,
textarea:focus-visible,
select:focus-visible {
	outline: 2px solid var(--la-ring);
	outline-offset: 1px;
}

::-webkit-scrollbar { width: 10px; height: 10px; }
::-webkit-scrollbar-thumb {
	border: 2px solid transparent;
	border-radius: 6px;
	background: var(--la-border-strong);
	background-clip: content-box;
}
::-webkit-scrollbar-thumb:hover { background-color: var(--la-faint); }
::-webkit-scrollbar-track { background: transparent; }

.icon-button {
	display: inline-grid;
	place-items: center;
	width: 28px;
	height: 28px;
	padding: 0;
	border: none;
	border-radius: 8px;
	background: transparent;
	color: var(--la-muted);
	flex: none;
}
.icon-button:hover { background: var(--la-hover); color: var(--la-text); }
.icon-button:disabled { opacity: .45; cursor: default; }
`;

export const HISTORY_STYLES = css`${BASE}
.history { display: flex; flex-direction: column; height: 100%; background: var(--la-sidebar); }
.head { padding: 12px 12px 8px; flex: none; }
.eyebrow {
	display: flex;
	align-items: center;
	justify-content: space-between;
	padding: 0 4px 10px;
	color: var(--la-muted);
	font-size: 11px;
	letter-spacing: .04em;
}
.count {
	padding: 1px 6px;
	border-radius: 999px;
	background: var(--la-layer-strong);
	color: var(--la-muted);
	font-size: 10px;
	font-variant-numeric: tabular-nums;
}
.new-chat {
	display: flex;
	align-items: center;
	justify-content: center;
	gap: 6px;
	width: 100%;
	height: 38px;
	border: 1px solid var(--la-border);
	border-radius: 12px;
	background: var(--la-panel);
	color: var(--la-text);
	font-size: 13px;
	font-weight: 500;
	box-shadow: 0 1px 2px rgba(15, 23, 42, .04);
	transition: background .12s ease, border-color .12s ease;
}
.new-chat:hover { background: var(--la-hover); border-color: var(--la-border-strong); }
.workspace-row { display: flex; align-items: center; gap: 4px; margin-top: 8px; }
.workspace-select {
	flex: 1;
	min-width: 0;
	height: 32px;
	padding: 0 8px;
	border: 1px solid transparent;
	border-radius: 8px;
	background: transparent;
	color: var(--la-text);
	font-size: 12px;
	cursor: pointer;
}
.workspace-select:hover { background: var(--la-hover); }
.workspace-form {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 8px;
	margin-top: 6px;
	padding: 10px;
	border: 1px solid var(--la-border);
	border-radius: 10px;
	background: var(--la-panel);
	font-size: 12px;
}
.workspace-path { overflow-wrap: anywhere; color: var(--la-muted); max-height: 6em; overflow: auto; }
.workspace-form .path-row { display: flex; gap: 4px; }
.workspace-form input {
	width: 100%;
	min-width: 0;
	height: 28px;
	padding: 0 7px;
	border: 1px solid var(--la-border);
	border-radius: 6px;
	background: var(--la-bg);
}
.workspace-form .confirm { justify-content: flex-end; }
.workspace-form .confirm button { min-height: 28px; font-size: 12px; }
.workspace-form .confirm button[type=submit]:not(.danger) { color: var(--la-accent-strong); }
.search { position: relative; margin: 4px 12px 6px; flex: none; }
.search svg { position: absolute; left: 9px; top: 8px; color: var(--la-faint); pointer-events: none; }
.search input {
	width: 100%;
	height: 32px;
	padding: 0 10px 0 30px;
	border: 1px solid transparent;
	border-radius: 9px;
	background: var(--la-layer-strong);
	color: var(--la-text);
	font-size: 12px;
}
.search input:focus-visible {
	border-color: var(--la-border-strong);
	background: var(--la-panel);
	outline: none;
}
.search input::placeholder { color: var(--la-faint); }
.list { flex: 1; min-height: 0; overflow-y: auto; padding: 2px 8px 12px; }
.group { margin-top: 8px; }
.group-title { padding: 4px 8px; color: var(--la-faint); font-size: 11px; }
.node { display: flex; flex-direction: column; }
.node .children {
	margin-left: 14px;
	padding-left: 5px;
	border-left: 1px solid var(--la-border);
}
.children .row { padding-left: 6px; }
.children .row-title { font-size: 12px; }
.children .row-meta { font-size: 10px; }
.toggle {
	display: grid;
	place-items: center;
	width: 16px;
	height: 16px;
	flex: none;
	margin-left: -3px;
	padding: 0;
	border: none;
	border-radius: 4px;
	background: transparent;
	color: var(--la-faint);
}
.toggle:hover { background: var(--la-hover); color: var(--la-text); }
.toggle svg { transition: transform .12s ease; }
.toggle.open svg { transform: rotate(90deg); }
.row {
	position: relative;
	display: flex;
	flex-direction: column;
	gap: 2px;
	padding: 8px;
	border-radius: 9px;
	cursor: pointer;
}
.row:hover { background: var(--la-hover); }
.row.active { background: var(--la-active); }
.row:focus-visible { outline: 2px solid var(--la-ring); outline-offset: -2px; }
.row-main { display: flex; align-items: center; gap: 6px; min-width: 0; }
.row-title mark { background: color-mix(in srgb, var(--la-accent) 18%, transparent); color: inherit; border-radius: 3px; }
.empty-list button {
	display: block;
	margin: 8px auto;
	padding: 5px 12px;
	border: 1px solid var(--la-border);
	border-radius: 8px;
	background: var(--la-panel);
	color: var(--la-text);
}
.empty-list button:hover { background: var(--la-hover); }
.row-title {
	flex: 1;
	min-width: 0;
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
	font-size: 13px;
	font-weight: 500;
}
.row.active .row-title { color: var(--la-text); }
.row-meta {
	display: flex;
	align-items: center;
	gap: 6px;
	min-height: 24px;
	color: var(--la-muted);
	font-size: 11px;
}
.running-dot {
	width: 6px;
	height: 6px;
	border-radius: 50%;
	background: var(--la-accent);
	animation: sx-pulse 1.2s ease-in-out infinite;
	flex: none;
}
.origin-badge {
	flex: none;
	padding: 1px 5px;
	border: 1px solid var(--la-accent);
	border-radius: 999px;
	color: var(--la-accent-strong);
	font-size: 10px;
	line-height: 1.2;
}
@keyframes sx-pulse { 0%, 100% { opacity: .3; } 50% { opacity: 1; } }
.row-meta > span { flex: 1; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.actions { display: none; gap: 2px; flex: none; }
.row:is(:hover, :focus-within, .active, .confirming) .actions { display: flex; }
.actions .icon-button { width: 24px; height: 24px; border-radius: 6px; }
@media (hover: none), (max-width: 900px) {
	.actions { display: flex; gap: 4px; }
	.actions .icon-button { width: 34px; height: 34px; }
}
.row:hover .actions .icon-button:hover { background: var(--la-panel); box-shadow: 0 1px 2px rgba(15, 23, 42, .08); }
.confirm { display: flex; gap: 4px; }
.confirm button {
	padding: 3px 7px;
	border: 1px solid var(--la-border);
	border-radius: 6px;
	background: var(--la-panel);
	color: var(--la-muted);
	font-size: 11px;
	box-shadow: 0 1px 2px rgba(15, 23, 42, .08);
}
.confirm .danger { color: var(--la-danger); }
.rename-input {
	width: 100%;
	height: 28px;
	padding: 0 7px;
	border: 1px solid var(--la-accent);
	border-radius: 6px;
	background: var(--la-panel);
	font-size: 13px;
}
.empty-list { padding: 28px 12px; text-align: center; color: var(--la-faint); font-size: 12px; line-height: 1.8; white-space: pre-line; }
.status {
	display: flex;
	align-items: flex-start;
	gap: 6px;
	flex: none;
	padding: 8px 12px;
	border-top: 1px solid var(--la-border);
	font-size: 11px;
	line-height: 1.5;
}
.status.error { color: var(--la-danger); background: var(--la-danger-surface); }
.status.notice { color: var(--la-success); background: color-mix(in srgb, var(--la-success) 8%, transparent); }
.status[hidden] { display: none; }
.status span { flex: 1; min-width: 0; word-break: break-word; }
.status .icon-button { width: 20px; height: 20px; border-radius: 4px; }
`;

export const CHAT_STYLES = css`${BASE}
.chat { display: flex; flex-direction: column; height: 100%; background: var(--la-bg); container-type: inline-size; }
.tabs-bar {
	display: flex;
	align-items: center;
	gap: 4px;
	flex: none;
	height: 42px;
	min-width: 0;
	padding: 6px 12px 0;
	border-bottom: 1px solid var(--la-border);
	background: var(--la-bg);
}
.tabs-bar[hidden] { display: none; }
.tabs-list {
	display: flex;
	align-items: center;
	gap: 4px;
	flex: 1;
	min-width: 0;
	overflow-x: auto;
	overflow-y: hidden;
	scrollbar-width: none;
}
.tabs-list::-webkit-scrollbar { display: none; }
.session-tab {
	display: flex;
	align-items: center;
	gap: 2px;
	flex: none;
	max-width: 220px;
	height: 30px;
	padding: 0 4px 0 10px;
	border: 1px solid transparent;
	border-radius: 8px;
	background: transparent;
	color: var(--la-muted);
}
.session-tab:hover { background: var(--la-hover); color: var(--la-text); }
.session-tab.active {
	background: var(--la-layer);
	color: var(--la-text);
	border-color: var(--la-border);
}
.tab-select {
	display: flex;
	align-items: center;
	gap: 5px;
	min-width: 0;
	max-width: 180px;
	height: 100%;
	padding: 0;
	border: none;
	background: transparent;
	color: inherit;
	font-size: 12px;
}
.tab-label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tab-running {
	width: 6px;
	height: 6px;
	flex: none;
	border-radius: 50%;
	background: var(--la-accent);
	animation: sx-tab-pulse 1.2s ease-in-out infinite;
}
@keyframes sx-tab-pulse { 50% { opacity: .35; } }
.tab-close {
	display: grid;
	place-items: center;
	width: 20px;
	height: 20px;
	flex: none;
	padding: 0;
	border: none;
	border-radius: 5px;
	background: transparent;
	color: inherit;
	opacity: .55;
}
.tab-close:hover { background: var(--la-hover); opacity: 1; }
.tab-close:disabled { opacity: .3; cursor: default; }
.tab-add {
	display: grid;
	place-items: center;
	width: 28px;
	height: 28px;
	flex: none;
	padding: 0;
	border: none;
	border-radius: 8px;
	background: transparent;
	color: var(--la-muted);
}
.tab-add:disabled { opacity: .4; cursor: default; }
.tab-add:hover:not(:disabled) { background: var(--la-hover); color: var(--la-text); }
.head {
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 12px;
	flex: none;
	height: 56px;
	padding: 0 22px;
	border-bottom: 1px solid var(--la-border);
}
.head-main { min-width: 0; display: flex; flex-direction: column; gap: 1px; }
.head-title {
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
	font-size: 14.5px;
	font-weight: 600;
	letter-spacing: -.01em;
}
.head-meta {
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
	color: var(--la-muted);
	font-size: 11px;
}
.banner {
	display: flex;
	align-items: flex-start;
	gap: 8px;
	margin: 8px 20px 0;
	padding: 8px 10px;
	border: 1px solid color-mix(in srgb, var(--la-danger) 30%, transparent);
	border-radius: 10px;
	background: var(--la-danger-surface);
	color: var(--la-danger);
	font-size: 12px;
}
.banner span { flex: 1; min-width: 0; word-break: break-word; }
.banner[hidden] { display: none; }
.banner .icon-button { width: 20px; height: 20px; border-radius: 4px; color: var(--la-danger); }
.stage { position: relative; display: flex; flex: 1; min-height: 0; }
.scroll { flex: 1; min-width: 0; overflow-y: auto; overflow-x: hidden; overscroll-behavior: contain; }
.column {
	display: flex;
	flex-direction: column;
	gap: 18px;
	max-width: 820px;
	margin: 0 auto;
	padding: 28px 28px 24px;
}
.empty {
	display: flex;
	flex-direction: column;
	align-items: center;
	justify-content: center;
	min-height: 46vh;
	gap: 8px;
	text-align: center;
}
.empty h1 { margin: 0; font-size: 24px; font-weight: 600; letter-spacing: -.01em; }
.loading-history { padding: 24px 0; text-align: center; color: var(--la-muted); }
.empty p { margin: 0; color: var(--la-muted); font-size: 13px; }
.chips { display: flex; flex-wrap: wrap; justify-content: center; gap: 8px; margin-top: 14px; }
.chip {
	padding: 6px 12px;
	border: 1px solid var(--la-border);
	border-radius: 999px;
	background: var(--la-panel);
	color: var(--la-text);
	font-size: 12px;
}
.chip:hover { background: var(--la-hover); border-color: var(--la-border-strong); }
.load-earlier {
	align-self: center;
	padding: 6px 12px;
	border: 1px solid var(--la-border);
	border-radius: 999px;
	background: var(--la-panel);
	color: var(--la-muted);
	font-size: 12px;
}
.load-earlier:hover { background: var(--la-hover); border-color: var(--la-border-strong); color: var(--la-text); }
.more-note { margin-top: 6px; color: var(--la-faint); font-size: 11px; }
.more-note[hidden] { display: none; }
.msg.other .body .load-full {
	display: block;
	margin-top: 6px;
	padding: 3px 9px;
	border: 1px solid var(--la-border);
	border-radius: 6px;
	background: var(--la-panel);
	color: var(--la-accent-strong);
	font: 11px/1.5 var(--la-font);
	white-space: normal;
}
.msg.other .body .load-full:hover { background: var(--la-hover); }
.msg { display: flex; min-width: 0; }
.msg.user { flex-direction: row-reverse; align-items: center; gap: 6px; }
.msg.user .bubble {
	min-width: 0;
	max-width: 78%;
	padding: 10px 14px;
	border-radius: 18px;
	background: var(--la-user-bubble);
	font-size: 14px;
	line-height: 22px;
	overflow-wrap: anywhere;
}
.msg.user .bubble-text { white-space: pre-wrap; }
.msg.user .msg-actions {
	display: flex;
	flex: none;
	gap: 2px;
	opacity: 0;
	pointer-events: none;
}
.msg.user:hover .msg-actions,
.msg.user:focus-within .msg-actions { opacity: 1; pointer-events: auto; }
.msg-action {
	display: grid;
	place-items: center;
	width: 26px;
	height: 26px;
	padding: 0;
	border: none;
	border-radius: 7px;
	background: transparent;
	color: var(--la-faint);
	cursor: pointer;
}
.msg-action:hover { background: var(--la-hover); color: var(--la-text); }
.msg-action:focus-visible { outline: 2px solid var(--la-ring); outline-offset: 1px; }
.msg-images { display: flex; flex-wrap: wrap; gap: 6px; }
.msg-images + .bubble-text { margin-top: 6px; }
.msg-image-omitted {
	display: inline-flex;
	align-items: center;
	padding: 6px 10px;
	border: 1px dashed var(--la-border);
	border-radius: 10px;
	color: var(--la-muted);
	font-size: 12px;
}
.msg-image-button {
	display: block;
	max-width: 100%;
	padding: 0;
	border: none;
	background: transparent;
	border-radius: 12px;
	overflow: hidden;
	cursor: zoom-in;
}
.msg-image {
	display: block;
	max-width: min(100%, 300px);
	max-height: 220px;
	border-radius: 12px;
	border: 1px solid var(--la-border);
	object-fit: cover;
}
.image-lightbox {
	max-width: 92vw;
	max-height: 90vh;
	padding: 0;
	border: none;
	border-radius: 14px;
	background: transparent;
	overflow: visible;
}
.image-lightbox::backdrop { background: rgba(0, 0, 0, .62); }
.image-lightbox img {
	display: block;
	max-width: 90vw;
	max-height: 88vh;
	border-radius: 12px;
	cursor: zoom-out;
}
.msg.assistant { flex-direction: column; align-items: flex-start; }
.msg.assistant .body {
	font-size: 14px;
	line-height: 24px;
	white-space: pre-wrap;
	word-break: break-word;
	max-width: 100%;
}
.msg.assistant .reasoning {
	margin: 0 0 12px;
	border: 1px solid var(--la-border);
	border-radius: 10px;
	background: var(--la-layer);
	color: var(--la-muted);
	overflow: hidden;
}
.msg.assistant .reasoning[hidden] { display: none; }
.msg.assistant .reasoning summary {
	cursor: pointer;
	padding: 8px 10px;
	color: var(--la-muted);
	font-size: 12px;
	font-weight: 600;
	user-select: none;
}
.msg.assistant .reasoning summary::marker { color: var(--la-faint); }
.msg.assistant .reasoning-body {
	padding: 0 12px 10px;
	max-height: 360px;
	overflow: auto;
	font-size: 13px;
	line-height: 21px;
	white-space: pre-wrap;
	word-break: break-word;
}
.msg.assistant .reasoning-body .md-p { margin: 0 0 8px; }
.msg.assistant .reasoning-body .md-p:last-child { margin-bottom: 0; }
.msg.assistant .reasoning-full {
	display: block;
	margin-top: 6px;
	padding: 3px 9px;
	border: 1px solid var(--la-border);
	border-radius: 6px;
	background: var(--la-panel);
	color: var(--la-accent-strong);
	font: 11px/1.5 var(--la-font);
}
.msg.assistant .reasoning-full:hover { background: var(--la-hover); }
.msg.assistant .md-p { margin: 0 0 10px; }
.msg.assistant .md-p:last-child { margin-bottom: 0; }
.msg.assistant .md-heading { margin: 14px 0 8px; font-size: 15px; font-weight: 600; }
.msg.assistant .md-list { margin: 0 0 10px; padding-left: 20px; }
.msg.assistant .md-list li { margin: 2px 0; white-space: pre-wrap; }
.msg.assistant .md-quote {
	margin: 0 0 10px;
	padding-left: 10px;
	border-left: 3px solid var(--la-border-strong);
	color: var(--la-muted);
}
.msg.assistant .md-code {
	margin: 0 0 12px;
	padding: 0;
	border: 1px solid var(--la-border);
	border-radius: 10px;
	background: var(--la-code-bg);
	overflow: auto;
	font: 12px/1.6 var(--la-mono);
	font-family: var(--la-mono);
}
.msg.assistant .md-code code {
	display: block;
	padding: 10px 12px;
	white-space: pre;
}
.md-code-head {
	position: sticky;
	left: 0;
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 8px;
	padding: 5px 10px;
	border-bottom: 1px solid var(--la-border);
	background: var(--la-layer);
}
.md-code-lang { color: var(--la-faint); font-size: 10.5px; letter-spacing: .03em; }
.md-copy {
	padding: 2px 8px;
	border: 1px solid var(--la-border);
	border-radius: 6px;
	background: var(--la-panel);
	color: var(--la-muted);
	font-size: 10.5px;
	cursor: pointer;
}
.md-copy:hover { color: var(--la-text); background: var(--la-hover); }
.md-inline {
	padding: 1px 4px;
	border-radius: 4px;
	background: var(--la-layer-strong);
	font-family: var(--la-mono);
	font-size: .92em;
}
.msg.assistant a { color: var(--la-accent-strong); text-decoration: none; }
.msg.assistant a:hover { text-decoration: underline; }
.md-table-wrap { margin: 0 0 12px; max-width: 100%; overflow: auto; }
.md-table {
	border-collapse: collapse;
	font-size: 13px;
	line-height: 1.5;
	min-width: 60%;
}
.md-table th,
.md-table td {
	min-width: 4em;
	padding: 6px 10px;
	border: 1px solid var(--la-border);
	text-align: left;
	vertical-align: top;
}
.md-table th {
	background: var(--la-layer);
	font-weight: 600;
}
.md-table tr:nth-child(2n) td { background: color-mix(in srgb, var(--la-layer) 55%, transparent); }
.md-image { margin: 0 0 12px; }
.md-image img {
	display: block;
	max-width: 100%;
	border-radius: 10px;
	border: 1px solid var(--la-border);
}
.md-image figcaption {
	margin-top: 4px;
	color: var(--la-faint);
	font-size: 11px;
}
.md-inline-image {
	max-width: 100%;
	border-radius: 8px;
	vertical-align: middle;
}
.msg.other { justify-content: flex-start; }
.msg.other .body {
	max-width: 100%;
	padding: 8px 10px;
	border: 1px solid var(--la-border);
	border-radius: 10px;
	background: var(--la-layer);
	color: var(--la-muted);
	font: 12px/1.6 var(--la-mono);
	white-space: pre-wrap;
	word-break: break-word;
}
.tool-group { display: flex; flex-direction: column; gap: 8px; margin-top: 10px; white-space: normal; }
.msg.assistant .body > .tool-group:first-child { margin-top: 0; }
.tool-card {
	border: 1px solid var(--la-border);
	border-radius: 12px;
	background: var(--la-panel);
	overflow: hidden;
}
.tool-card[open] { background: var(--la-panel); }
.tool-head {
	display: flex;
	align-items: center;
	gap: 8px;
	padding: 8px 12px;
	cursor: pointer;
	user-select: none;
	list-style: none;
	color: var(--la-muted);
	background: var(--la-layer);
}
.tool-head::-webkit-details-marker { display: none; }
.tool-head:hover { background: var(--la-hover); }
.tool-icon {
	display: inline-grid;
	place-items: center;
	width: 24px;
	height: 24px;
	flex: none;
	border-radius: 7px;
	background: var(--la-panel);
	border: 1px solid var(--la-border);
	color: var(--la-muted);
}
.tool-name {
	flex: none;
	max-width: 180px;
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
	color: var(--la-text);
	font-family: var(--la-mono);
	font-size: 12px;
	font-weight: 600;
}
.tool-summary {
	flex: 1;
	min-width: 0;
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
	color: var(--la-muted);
	font-family: var(--la-mono);
	font-size: 11.5px;
}
.tool-meta { display: inline-flex; align-items: center; gap: 6px; flex: none; }
.tool-duration { color: var(--la-faint); font-size: 10.5px; font-variant-numeric: tabular-nums; }
.tool-status {
	padding: 1px 7px;
	border-radius: 999px;
	font-size: 10.5px;
	line-height: 16px;
	background: var(--la-layer-strong);
	color: var(--la-muted);
}
.tool-status.ok { background: color-mix(in srgb, var(--la-success) 10%, transparent); color: var(--la-success); }
.tool-status.error { background: var(--la-danger-surface); color: var(--la-danger); }
.tool-status.pending { background: var(--la-accent-soft); color: var(--la-accent-strong); }
.tool-chevron { display: inline-grid; place-items: center; color: var(--la-faint); transition: transform .15s ease; }
.tool-card[open] .tool-chevron { transform: rotate(90deg); }
.tool-body {
	display: flex;
	flex-direction: column;
	gap: 10px;
	padding: 10px 12px 12px;
	border-top: 1px solid var(--la-border);
	white-space: normal;
}
.tool-section-title {
	margin-bottom: 4px;
	color: var(--la-faint);
	font-size: 10.5px;
	letter-spacing: .04em;
}
.tool-pre {
	margin: 0;
	padding: 8px 10px;
	max-height: 300px;
	overflow: auto;
	border-radius: 8px;
	background: var(--la-code-bg);
	color: var(--la-text);
	font: 11.5px/1.55 var(--la-mono);
	white-space: pre-wrap;
	word-break: break-word;
}
.tool-result .tool-pre { max-height: 320px; }
.tool-section .msg-images { margin: 4px 0 8px; }
.tool-expand {
	margin-top: 6px;
	padding: 3px 9px;
	border: 1px solid var(--la-border);
	border-radius: 6px;
	background: var(--la-panel);
	color: var(--la-accent-strong);
	font-size: 11px;
}
.tool-expand:hover { background: var(--la-hover); }
.tool-empty { color: var(--la-faint); font-size: 12px; }
.msg.tool-orphan .tool-card { margin-top: 0; }
.execution { min-width: 0; color: var(--la-muted); }
.execution > summary {
	display: flex; align-items: center; gap: 7px; width: fit-content; cursor: pointer;
	list-style: none; font-size: 12px; line-height: 24px; user-select: none;
}
.execution > summary::-webkit-details-marker { display: none; }
.execution > summary:hover { color: var(--la-text); }
.execution > summary svg { transition: transform .15s; }
.execution[open] > summary svg { transform: rotate(90deg); }
.execution .pending { color: var(--la-accent-strong); }
.execution .error { color: var(--la-danger); }
.steps { margin: 6px 0 0 6px; padding-left: 14px; border-left: 1px solid var(--la-border); }
.steps .body { width: 100%; font-size: 13px; }
.steps .tool-group { margin: 0; gap: 1px; }
.steps .tool-card, .msg.assistant .reasoning { background: transparent; border: none; margin: 0; }
.steps .tool-head, .msg.assistant .reasoning summary {
	padding: 5px 6px; font-size: 12px; background: transparent; font-weight: 400; border-radius: 6px;
}
.steps .tool-head:hover, .msg.assistant .reasoning summary:hover { background: var(--la-hover); }
.steps .tool-icon { width: 16px; height: 16px; border: none; background: none; }
.steps .tool-status.ok { background: none; color: var(--la-muted); }
.steps .tool-body { border: none; padding: 6px; color: var(--la-text); }
.steps .tool-section { min-width: 0; }
.steps .tool-card, .steps .tool-head { min-width: 0; }
.steps .tool-name { max-width: 36%; }

.draft-status { display: flex; align-items: center; gap: 6px; margin-top: 8px; color: var(--la-muted); font-size: 12px; }
.draft.stopped .draft-status { color: var(--la-warning); }
.draft.error .draft-status { color: var(--la-danger); }
.caret {
	display: inline-block;
	width: 7px;
	height: 16px;
	margin-left: 2px;
	border-radius: 1px;
	background: var(--la-accent);
	vertical-align: -2px;
	animation: sx-blink 1s steps(2, start) infinite;
}
@keyframes sx-blink { 50% { opacity: 0; } }
.error-row {
	padding: 8px 10px;
	border: 1px solid color-mix(in srgb, var(--la-danger) 30%, transparent);
	border-radius: 10px;
	background: var(--la-danger-surface);
	color: var(--la-danger);
	font-size: 13px;
	word-break: break-word;
}
.turn-status {
	display: flex;
	align-items: flex-start;
	gap: 8px;
	padding: 9px 10px;
	border: 1px solid color-mix(in srgb, var(--la-danger) 30%, transparent);
	border-radius: 10px;
	background: var(--la-danger-surface);
	color: var(--la-danger);
	font-size: 12px;
	line-height: 1.5;
}
.turn-status.cancelled {
	border-color: color-mix(in srgb, var(--la-warning) 35%, transparent);
	background: var(--la-warning-surface);
	color: var(--la-warning);
}
.turn-status-mark {
	display: grid;
	place-items: center;
	width: 18px;
	height: 18px;
	flex: none;
	border-radius: 50%;
	background: rgba(220, 38, 38, .1);
	font-size: 11px;
	font-weight: 700;
}
.turn-status.cancelled .turn-status-mark { background: rgba(194, 114, 26, .1); }
.turn-status-main { display: flex; flex-direction: column; gap: 4px; flex: 1; min-width: 0; }
.turn-status-title { font-size: 12px; font-weight: 600; }
.turn-status-note { color: inherit; opacity: .75; }
.turn-status-actions { display: flex; align-items: center; gap: 6px; }
.turn-retry {
	padding: 3px 9px;
	border: 1px solid color-mix(in srgb, var(--la-danger) 30%, transparent);
	border-radius: 6px;
	background: var(--la-panel);
	color: var(--la-danger);
	font-size: 11px;
}
.turn-retry:hover { background: var(--la-hover); }
.turn-retry:disabled { opacity: .5; cursor: default; }
.turn-details { color: inherit; font-size: 11px; }
.turn-details summary { cursor: pointer; opacity: .85; }
.turn-error-text {
	margin-top: 4px;
	padding: 6px 8px;
	max-height: 160px;
	overflow: auto;
	border-radius: 6px;
	background: rgba(220, 38, 38, .06);
	font: 11px/1.5 var(--la-mono);
	white-space: pre-wrap;
	word-break: break-word;
}
.jump {
	position: absolute;
	right: 24px;
	bottom: 14px;
	width: 32px;
	height: 32px;
	border: 1px solid var(--la-border);
	border-radius: 50%;
	background: var(--la-panel);
	color: var(--la-muted);
	box-shadow: var(--la-shadow);
	display: grid;
	place-items: center;
}
.jump:hover { color: var(--la-text); }
.jump[hidden] { display: none; }
.composer { flex: none; padding: 10px 24px 12px; background: var(--la-bg); }
.follow-ups {
	max-width: 820px;
	margin: 0 auto 6px;
	padding: 4px 12px;
	border-radius: 12px;
	background: var(--la-hover);
	color: var(--la-muted);
	font-size: 12px;
}
.follow-up-list { max-height: min(16vh, 120px); overflow-y: auto; }
.follow-up { display: flex; align-items: center; gap: 6px; }
.follow-up span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.follow-up-list span { color: var(--la-text); }
.follow-up button, .enqueue { padding: 5px 6px; border: none; border-radius: 8px; color: var(--la-accent); font-size: 12px; white-space: nowrap; background: transparent; }
.follow-up button:hover, .enqueue:hover { background: var(--la-hover); }
.follow-up button:disabled, .enqueue:disabled { color: var(--la-faint); cursor: default; background: transparent; }
.card {
	max-width: 820px;
	margin: 0 auto;
	padding: 12px 12px 10px 14px;
	border: 1px solid var(--la-border);
	border-radius: 20px;
	background: var(--la-panel);
	box-shadow: var(--la-shadow-soft);
	transition: border-color .15s ease, box-shadow .15s ease;
}
.card:focus-within { border-color: color-mix(in srgb, var(--la-accent) 45%, var(--la-border)); box-shadow: 0 10px 28px color-mix(in srgb, var(--la-accent) 12%, transparent); }
.card textarea {
	display: block;
	width: 100%;
	min-height: 26px;
	max-height: 200px;
	padding: 2px 0 4px;
	border: none;
	outline: none;
	resize: none;
	background: transparent;
	font-size: 14px;
	line-height: 22px;
}
.card textarea::placeholder { color: var(--la-faint); }
.model-select {
	min-width: 0;
	min-width: 0;
	max-width: 220px;
	height: 28px;
	padding: 0 24px 0 8px;
	border: 1px solid transparent;
	border-radius: 8px;
	background: transparent;
	color: var(--la-muted);
	font-size: 12px;
	cursor: pointer;
	appearance: none;
	background-image: linear-gradient(45deg, transparent 50%, currentColor 50%), linear-gradient(135deg, currentColor 50%, transparent 50%);
	background-position: calc(100% - 12px) 12px, calc(100% - 8px) 12px;
	background-size: 4px 4px, 4px 4px;
	background-repeat: no-repeat;
}
.model-select:hover { background-color: var(--la-hover); color: var(--la-text); }
.model-select:disabled { cursor: not-allowed; opacity: .55; background-color: transparent; }
.actions { display: flex; align-items: center; gap: 6px; margin-top: 4px; }
.actions .spacer { flex: 1; }
.send, .stop {
	display: grid;
	place-items: center;
	width: 32px;
	height: 32px;
	border-radius: 50%;
	flex: none;
}
.send { border: none; background: var(--la-text); color: var(--la-bg); }
.send:hover { opacity: .85; }
.send:disabled { background: var(--la-layer-strong); color: var(--la-faint); cursor: default; opacity: 1; }
.stop { border: 1px solid var(--la-border); background: var(--la-panel); color: var(--la-text); }
.stop:hover { background: var(--la-hover); }
.stop[hidden], .send[hidden] { display: none; }
.footer { padding-top: 8px; text-align: center; color: var(--la-faint); font-size: 11px; }
.input-row { display: flex; align-items: flex-end; gap: 6px; }
.input-row textarea { flex: 1; }
.attach {
	flex: none;
	width: 30px;
	height: 30px;
	border: 1px solid transparent;
	border-radius: 8px;
	background: transparent;
	color: var(--la-muted);
	cursor: pointer;
	display: inline-grid;
	place-items: center;
}
.attach:hover:not(:disabled) { background: var(--la-hover); color: var(--la-text); }
.attach:disabled { opacity: 0.4; cursor: not-allowed; }
.attachments { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 8px; }
.attachment-chip {
	display: inline-flex;
	align-items: center;
	gap: 6px;
	border: 1px solid var(--la-border);
	border-radius: 9px;
	background: var(--la-layer);
	padding: 3px 4px 3px 4px;
	font-size: 11px;
	color: var(--la-text);
	max-width: 220px;
}
.attachment-thumb {
	width: 22px;
	height: 22px;
	border-radius: 6px;
	object-fit: cover;
	border: 1px solid var(--la-border);
}
.attachment-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding-left: 2px; }
.attachment-remove {
	flex: none;
	width: 18px;
	height: 18px;
	border: none;
	border-radius: 5px;
	background: transparent;
	color: var(--la-muted);
	cursor: pointer;
	font: 12px/1 var(--la-font);
	padding: 0;
}
.attachment-remove:hover { background: var(--la-hover); color: var(--la-danger); }
.rollback-banner {
	display: flex;
	align-items: center;
	gap: 8px;
	margin-bottom: 8px;
	padding: 6px 9px;
	border: 1px solid var(--la-accent);
	background: var(--la-accent-soft);
	border-radius: 8px;
	font-size: 12px;
	color: var(--la-accent-strong);
}
.rollback-banner .rollback-text { flex: 1; min-width: 0; }
.rollback-text div { color: var(--la-text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rollback-banner .rollback-cancel {
	border: none;
	background: transparent;
	color: var(--la-accent-strong);
	cursor: pointer;
	font: 12px/1 var(--la-font);
	padding: 8px 4px;
}
@container (max-width: 540px) {
	.tabs-bar { padding: 0 8px; }
	.head { height: 50px; padding: 0 14px; gap: 8px; }
	.column { padding: 16px 14px; gap: 14px; }
	.md-table th, .md-table td { padding: 6px; }
	.composer { padding: 6px 10px 8px; }
	.card { padding: 10px 10px 8px 12px; border-radius: 16px; }
	.card textarea { max-height: min(26dvh, 200px); }
	.footer { padding-top: 5px; }
	.msg.user { flex-direction: column; align-items: flex-end; gap: 2px; }
	.msg.user .bubble { max-width: 90%; border-radius: 15px; }
	.msg.user .msg-actions { opacity: 1; pointer-events: auto; }
	.msg-action { display: flex; align-items: center; gap: 4px; padding: 0 8px; width: auto; height: 32px; color: var(--la-muted); }
	.msg-action::after { content: attr(aria-label); font-size: 12px; }
	.jump { right: 14px; }
	.send, .stop, .attach { width: 36px; height: 36px; }
}
@media (hover: none) {
	.msg.user .msg-actions { opacity: 1; pointer-events: auto; }
}
`;

export const TRACE_STYLES = css`${BASE}
.trace { display: flex; flex-direction: column; height: 100%; background: var(--la-sidebar); }
.head {
	display: flex;
	align-items: center;
	gap: 8px;
	flex: none;
	height: 54px;
	padding: 0 14px;
	border-bottom: 1px solid var(--la-border);
}
.head-title { font-size: 13px; font-weight: 600; }
.count {
	padding: 1px 6px;
	border-radius: 999px;
	background: var(--la-layer-strong);
	color: var(--la-muted);
	font-size: 10px;
	font-variant-numeric: tabular-nums;
}
.head .icon-button { margin-left: auto; }
.filters {
	display: flex;
	flex-wrap: wrap;
	gap: 2px;
	flex: none;
	margin: 10px 12px 8px;
	padding: 2px;
	border-radius: 9px;
	background: var(--la-layer-strong);
}
.filter {
	flex: 1 0 auto;
	white-space: nowrap;
	padding: 0 4px;
	height: 26px;
	border: none;
	border-radius: 7px;
	background: transparent;
	color: var(--la-muted);
	font-size: 12px;
}
.filter.active {
	background: var(--la-panel);
	color: var(--la-text);
	box-shadow: 0 1px 2px rgba(15, 23, 42, .08);
}
.selection-bar {
	display: flex;
	flex-wrap: wrap;
	align-items: center;
	gap: 8px;
	flex: none;
	min-height: 34px;
	margin: 0 12px 8px;
	color: var(--la-muted);
	font-size: 11px;
}
.select-all { white-space: nowrap; display: inline-flex; align-items: center; gap: 5px; cursor: pointer; }
.select-all-box, .select-box { width: 14px; height: 14px; margin: 0; accent-color: var(--la-accent); cursor: pointer; }
.selection-count { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.selection-actions { display: flex; align-items: center; gap: 4px; margin-left: auto; }
.text-button, .export-button {
	height: 26px;
	padding: 0 6px;
	border: 1px solid var(--la-border);
	border-radius: 7px;
	background: var(--la-panel);
	color: var(--la-muted);
	font-size: 11px;
}
.text-button:hover, .export-button:hover { background: var(--la-hover); color: var(--la-text); }
.export-button { border-color: color-mix(in srgb, var(--la-accent) 50%, transparent); color: var(--la-accent-strong); }
.text-button:disabled, .export-button:disabled { opacity: .45; cursor: default; }
.load-earlier {
	display: block;
	margin: 6px auto 10px;
	padding: 5px 12px;
	border: 1px solid var(--la-border);
	border-radius: 999px;
	background: var(--la-panel);
	color: var(--la-muted);
	font-size: 11px;
}
.load-earlier:hover { background: var(--la-hover); border-color: var(--la-border-strong); color: var(--la-text); }
.list { flex: 1; min-height: 0; overflow-y: auto; padding: 0 10px 16px; }
.fact { border-bottom: 1px solid var(--la-border); padding: 7px 4px; }
.fact.selected { background: var(--la-accent-soft); border-radius: 8px; border-bottom-color: transparent; }
.fact-main { display: flex; align-items: center; gap: 5px; min-width: 0; }
.fact-head {
	display: flex;
	align-items: center;
	gap: 6px;
	flex: 1;
	min-width: 0;
	cursor: pointer;
	border-radius: 6px;
}
.fact-head:focus-visible { outline: 2px solid var(--la-ring); outline-offset: 1px; }
.seq {
	width: 34px;
	flex: none;
	color: var(--la-faint);
	font: 11px/1.5 var(--la-mono);
	font-variant-numeric: tabular-nums;
}
.type {
	flex: none;
	padding: 1px 6px;
	border-radius: 999px;
	background: var(--la-layer-strong);
	color: var(--la-muted);
	font-size: 10px;
}
.type.message { background: var(--la-accent-soft); color: var(--la-accent-strong); }
.role { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--la-muted); font-size: 11px; }
.time { margin-left: auto; flex: none; color: var(--la-faint); font-size: 10px; font-variant-numeric: tabular-nums; }
.chevron { flex: none; color: var(--la-faint); transition: transform .15s ease; }
.fact.open .chevron { transform: rotate(90deg); }
.preview {
	display: -webkit-box;
	-webkit-line-clamp: 2;
	-webkit-box-orient: vertical;
	overflow: hidden;
	margin: 3px 0 0 24px;
	color: var(--la-muted);
	font-size: 11px;
	line-height: 1.55;
	white-space: pre-wrap;
	word-break: break-word;
}
.fact.message .preview { color: var(--la-text); }
.raw {
	margin: 8px 0 2px 24px;
	padding: 8px;
	max-height: 320px;
	overflow: auto;
	border-radius: 8px;
	background: var(--la-code-bg);
	color: var(--la-text);
	font: 11px/1.55 var(--la-mono);
	white-space: pre-wrap;
	word-break: break-word;
}
.empty:not(.loading) { padding: 40px 14px; text-align: center; color: var(--la-faint); font-size: 12px; line-height: 1.8; }
`;
