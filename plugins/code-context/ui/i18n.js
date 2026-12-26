let language = "zh-CN";

export function useLocale(locale) {
  language = locale;
}

export function tr(zh, en) {
  return language === "en" ? en : zh;
}

// Bind only the packaged controls, before inserting any workspace content.
export function bindTemplate(app) {
  const bindings = [];
  for (const el of app.querySelectorAll("[data-en]")) {
    const zh = el.textContent;
    bindings.push(() => { el.textContent = tr(zh, el.dataset.en); });
  }
  for (const attr of ["title", "aria-label", "placeholder"]) {
    for (const el of app.querySelectorAll(`[data-en-${attr}]`)) {
      const zh = el.getAttribute(attr);
      const en = el.getAttribute("data-en-" + attr);
      bindings.push(() => el.setAttribute(attr, tr(zh, en)));
    }
  }
  return () => bindings.forEach(update => update());
}

export function relationLabel(reason) {
  if (language !== "en") return reason;
  if (reason.startsWith("路由 · ")) return "Route · " + reason.slice("路由 · ".length);
  return ({ "路由": "Route", "导入": "Import", "拥有方法": "Owns method", "调用": "Call", "引用": "Reference" })[reason] ?? reason;
}

const errors = {
  code_snapshot_expired: "The snapshot is out of date. Analyze the workspace again.",
  code_source_unavailable: "The source file is missing or cannot be read.",
  code_draft_invalid: "The model returned invalid notes. Nothing was saved. Try again.",
  code_workspace_invalid: "Choose a registered workspace that matches the current session.",
  code_snapshot_large: "Code data exceeds 12 MiB. Choose a smaller workspace.",
  llm_config_invalid: "Configure a model in Settings → Plugins → llm-openai.",
  llm_upstream_error: "Model request failed. Check the endpoint and network.",
};

export function mapError(error) {
  const message = error?.message || String(error);
  const code = error?.code || error?.response?.error_code;
  if (language !== "en") return message;
  return errors[code] || warningText(message);
}

// Translate known analyzer diagnostics. Keep paths, external messages and
// exported snapshot data intact.
const warnings = new Map([
  ["未发现 Go 代码，且工作区根目录没有 .cgr 索引；点击「分析」可由随包 cgr 建立索引并分析非 Go 项目。", "No Go files or .cgr index found. Select Analyze to build a CodeGraph index for this workspace."],
  ["工作区扫描已达条目上限，仅展示已解析的部分", "Workspace entry limit reached. Showing a partial map."],
  ["Go 文件扫描已达数量或大小上限，仅展示已解析的部分", "Go scan limit reached. Showing a partial map."],
  ["还有其他文件未能完整解析", "More files could not be fully parsed."],
  ["工作区不是目录", "The workspace must be a directory."],
  ["请配置 cgr 可执行文件的绝对路径", "Set an absolute path for the cgr executable."],
  ["CodeGraph 导出需要 PATH 中有支持 -json 的 sqlite3", "CodeGraph export requires sqlite3 with -json support on PATH."],
  ["CodeGraph 索引根目录或导出版本与当前工作区不匹配", "The CodeGraph index root or export version does not match the workspace."],
  ["工作区根目录没有本地 .cgr/ 索引", "No .cgr index in the workspace root."],
  ["工作区根目录缺少有效的 .cgr/manifest", "Missing or invalid .cgr/manifest in the workspace root."],
  ["CodeGraph manifest 格式无效", "Invalid CodeGraph manifest."],
  ["CodeGraph 索引过大，请选择较小的工作区", "CodeGraph index too large. Choose a smaller workspace."],
  ["CodeGraph 锁目录无效", "Invalid CodeGraph lock directory."],
  ["CodeGraph 索引分段路径无效", "Invalid CodeGraph segment path."],
  ["CodeGraph 索引分段缺失或无效", "Missing or invalid CodeGraph segment."],
  ["CodeGraph 锁文件无效", "Invalid CodeGraph lock file."],
]);

export function warningText(message) {
  if (language !== "en" || !message) return message;
  if (warnings.has(message)) return warnings.get(message);
  for (const [prefix, label] of [
    ["CodeGraph 不可用，已改用 Go 分析。", "CodeGraph unavailable. Using the Go analyzer. "],
    ["CodeGraph 索引同步失败，当前显示现有索引：", "CodeGraph sync failed. Showing the existing index. "],
    ["CodeGraph 索引同步失败，已改用 Go 分析。", "CodeGraph sync failed. Using the Go analyzer. "],
  ]) {
    if (message.startsWith(prefix)) return label + warningText(message.slice(prefix.length));
  }
  return message
    .replace(/^已跳过 (\d+) 个缺失或可能已变更的文件，请点击「分析」或运行 cgr sync 更新 CodeGraph 索引后刷新。$/, "Skipped $1 missing or changed files. Select Analyze or run cgr sync and refresh.")
    .replace(/^cgr (\S+) 失败：/, "cgr $1 failed: ")
    .replace(/^cgr 导出失败，请检查索引和 SQLite 导出支持：/, "cgr export failed. Check the index and SQLite export support: ")
    .replace(/^读取 CodeGraph SQLite 快照失败，请检查数据规模和 sqlite3 的 -json 支持：/, "Cannot read CodeGraph SQLite snapshot. Check the data size and sqlite3 -json support: ")
    .replace(/^读取 CodeGraph JSON 失败：/, "Cannot read CodeGraph JSON: ")
    .replace(/ 的模块路径不唯一，已跳过相关跨包解析$/, " has an ambiguous module path. Cross-package resolution skipped.")
    .replace(/^无法访问 /, "Cannot access ")
    .replace(/^无法打开 /, "Cannot open ")
    .replace(/^无法读取 /, "Cannot read ")
    .replace(/^文件超过 1 MiB，已跳过 /, "File exceeds 1 MiB. Skipped ")
    .replace(/^语法不完整，仅解析可用声明 /, "Incomplete syntax. Only valid declarations were parsed in ")
    .replace(/^同一目录有多个包，已跳过 /, "Multiple packages in one directory. Skipped ");
}
