// 全局主题令牌，参考 deepseek-harness 的中性色阶。
// 浅色为默认，documentElement[data-theme="dark"] 切换深色；
// 旧插件使用的 --text/--surface/--accent 与会话面板的 --sx-* 都映射到这里，
// 插件无需改动即可跟随主题。
const TOKENS = `:root {
  color-scheme: light;
  --la-font: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif;
  --la-mono: "SF Mono", "JetBrains Mono", "Fira Code", Consolas, "PingFang SC", "Microsoft YaHei", monospace;
  --la-bg: #ffffff;
  --la-sidebar: #f9fafb;
  --la-panel: #ffffff;
  --la-layer: #f5f7fa;
  --la-layer-strong: #edf0f4;
  --la-border: rgba(0, 0, 0, 0.10);
  --la-border-strong: rgba(0, 0, 0, 0.16);
  --la-text: #0f1115;
  --la-muted: #61666b;
  --la-faint: #81858c;
  --la-accent: #4176e6;
  --la-accent-strong: #2563eb;
  --la-accent-soft: #eaf3ff;
  --la-success: #16a34a;
  --la-danger: #dc2626;
  --la-warning: #c2721a;
  --la-user-bubble: #edf3fe;
  --la-code-bg: #f9fafb;
  --la-hover: rgba(38, 49, 72, 0.06);
  --la-active: rgba(38, 49, 72, 0.10);
  --la-ring: rgba(65, 118, 230, 0.35);
  --la-shadow: 0 12px 32px rgba(15, 23, 42, 0.12);
  --la-shadow-soft: 0 8px 24px rgba(15, 23, 42, 0.06);
  --la-radius: 12px;
  --la-radius-lg: 20px;

  --text: var(--la-text);
  --text-muted: var(--la-muted);
  --surface: var(--la-panel);
  --surface-muted: var(--la-layer);
  --background: var(--la-bg);
  --border: var(--la-border);
  --border-strong: var(--la-border-strong);
  --accent: var(--la-accent);
  --accent-strong: var(--la-accent-strong);
  --accent-soft: var(--la-accent-soft);
  --danger: var(--la-danger);
  --danger-surface: color-mix(in srgb, var(--la-danger) 9%, transparent);
  --warning: var(--la-warning);
  --warning-surface: color-mix(in srgb, var(--la-warning) 12%, transparent);
  --success: var(--la-success);

  --sx-font: var(--la-font);
  --sx-mono: var(--la-mono);
  --sx-bg: var(--la-bg);
  --sx-surface: var(--la-panel);
  --sx-side: var(--la-sidebar);
  --sx-text: var(--la-text);
  --sx-muted: var(--la-muted);
  --sx-faint: var(--la-faint);
  --sx-border: var(--la-border);
  --sx-border-strong: var(--la-border-strong);
  --sx-hover: var(--la-hover);
  --sx-active: var(--la-accent-soft);
  --sx-accent: var(--la-accent);
  --sx-accent-strong: var(--la-accent-strong);
  --sx-accent-soft: var(--la-accent-soft);
  --sx-danger: var(--la-danger);
  --sx-user-bubble: var(--la-user-bubble);
}

:root[data-theme="dark"] {
  color-scheme: dark;
  --la-bg: #151517;
  --la-sidebar: #1b1b1c;
  --la-panel: #232324;
  --la-layer: #2c2c2e;
  --la-layer-strong: #353638;
  --la-border: rgba(255, 255, 255, 0.10);
  --la-border-strong: rgba(255, 255, 255, 0.18);
  --la-text: #f9fafb;
  --la-muted: #adb2b8;
  --la-faint: #81858c;
  --la-accent: #5686fe;
  --la-accent-strong: #7aaaff;
  --la-accent-soft: rgba(86, 134, 254, 0.16);
  --la-success: #4ed17e;
  --la-danger: #f25a5a;
  --la-warning: #f7ad31;
  --la-user-bubble: #2c2c2e;
  --la-code-bg: #1b1b1c;
  --la-hover: rgba(255, 255, 255, 0.08);
  --la-active: rgba(255, 255, 255, 0.12);
  --la-ring: rgba(86, 134, 254, 0.45);
  --la-shadow: 0 18px 50px rgba(0, 0, 0, 0.5);
  --la-shadow-soft: 0 8px 30px rgba(0, 0, 0, 0.35);
  --danger-surface: color-mix(in srgb, var(--la-danger) 16%, transparent);
  --warning-surface: color-mix(in srgb, var(--la-warning) 16%, transparent);
}

html,
body {
  height: 100%;
  margin: 0;
  background: var(--la-bg);
  color: var(--la-text);
  font-family: var(--la-font);
  font-size: 14px;
}

* {
  box-sizing: border-box;
}

* {
  scrollbar-width: thin;
  scrollbar-color: var(--la-border-strong) transparent;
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

::selection {
  background: color-mix(in srgb, var(--la-accent) 24%, transparent);
}`;

if (typeof document !== "undefined" && !document.querySelector("style[data-la-tokens]")) {
	const style = document.createElement("style");
	style.dataset.laTokens = "";
	style.textContent = TOKENS;
	document.head.append(style);
}
