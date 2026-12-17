// The generated snapshot stays serializable. UI state, derived relationships and
// annotations are separate so an exported AST never includes a user's notes.
window.createCodeMap = function (snapshot) {
  const labels = {
    package: "包",
    file: "文件",
    struct: "结构体",
    interface: "接口",
    type: "类型",
    method: "方法",
    func: "函数",
  };
  const descriptions = {
    prompter: "装配模型请求，管理系统提示、工具目录、上下文编辑与历史压缩。",
    session: "保存会话事实与工作区信息，支持会话回退、分支和历史查询。",
    agent: "驱动模型与工具之间的执行循环，跟踪任务计划、步数预算与取消请求。",
    "llm-openai": "将模型请求转换为 OpenAI 兼容格式，处理流式响应和用量。",
    "file-tools": "在工作区内读取、查找和修改文件，并检查路径边界与写入冲突。",
    "git-tool": "查询本地 Git 状态与文件差异，管理工作区分支。",
    "shell-tools": "在指定工作区执行进程，处理超时、取消和输出截断。",
    "computer-tool": "提供桌面窗口、画面和输入操作相关工具。",
    tools: "发现活动工具提供者，维护工具目录并按名称分派调用。",
    sandbox: "按规则裁决工具请求，处理确认、改写、拒绝与审计。",
    subagent: "创建独立子会话并委派任务，管理并发、深度与结果回传。",
    host: "管理插件进程、调用路由、生命周期与执行上下文。",
    webui: "提供 Web 界面资源和浏览器桥接，转发调用与状态变化。",
    plugin: "发现插件，解析清单、挂载点和诊断信息。",
    logging: "为平台运行提供日志记录支持。",
    pluginsdk: "供插件注册能力、发起调用、处理请求与推送状态。",
    protocol: "定义平台通信使用的数据帧、消息类型与编码规则。",
    python: "为 Agent 提供在工作区中运行 Python 的工具。",
    "lite-harness-server": "启动 Lite Harness 服务并连接平台的各个运行模块。",
  };
  const nodes = new Map(),
    pkgs = [],
    files = [],
    symbols = [];
  const make = (data, kind, parent) => {
    const n = { ...data, kind, parent, children: [], incoming: new Map(), outgoing: new Map(), methods: [] };
    n.pkg = parent?.pkg || n;
    n.file = kind === "file" ? n : parent?.file;
    n.path = n.file?.id || n.id;
    n.full = n.recv ? n.recv + "." + n.name : n.name;
    n.location = n.path + (n.line ? "#L" + n.line + "-L" + n.end : "");
    if (n.line) n.lines = Math.max(1, n.end - n.line + 1);
    if (parent) parent.children.push(n);
    nodes.set(n.id, n);
    return n;
  };
  const receivers = new Map();
  for (const p of snapshot.packages) {
    const pkg = make(p, "package", null);
    pkgs.push(pkg);
    for (const f of p.files) {
      const file = make(f, "file", pkg);
      files.push(file);
      for (const s of f.symbols || []) {
        const node = make(s, s.kind, file);
        symbols.push(node);
        if (["type", "struct", "interface"].includes(s.kind)) receivers.set(pkg.id + "#" + s.name, node);
      }
    }
  }
  const edge = (a, b, label) => {
    if (!a || !b || a === b) return;
    if (!a.outgoing.has(b.id)) {
      const reasons = new Set();
      a.outgoing.set(b.id, reasons);
      b.incoming.set(a.id, reasons);
    }
    a.outgoing.get(b.id).add(label);
  };
  function relate(a, b, kind) {
    if (!a || !b) return;
    edge(a, b, kind);
    edge(a.file, b.file, kind);
    if (kind.startsWith("路由")) edge(a.pkg, b.pkg, kind);
  }
  const destinations = new Map();
  for (const f of files) for (const path of f.imports || []) edge(f.pkg, nodes.get(path), "导入");
  for (const s of symbols) {
    const rec = receivers.get(s.pkg.id + "#" + (s.recv || "").replace(/^\*/, "").split("[")[0]);
    if (rec) {
      rec.methods.push(s);
      s.receiver = rec;
      relate(rec, s, "拥有方法");
    }
    for (const id of s.calls || []) relate(s, nodes.get(id), "调用");
    for (const id of s.refs || []) relate(s, nodes.get(id), "引用");
    for (const r of s.routes || []) {
      if (r.kind === "call") continue;
      if (!destinations.has(r.key)) destinations.set(r.key, []);
      destinations.get(r.key).push(nodes.get(r.handler) || s);
    }
  }
  for (const s of symbols)
    for (const r of s.routes || []) {
      if (r.kind !== "call") continue;
      for (const target of destinations.get(r.key) || []) relate(s, target, "路由 · " + r.key);
    }
  const types = (n) => ["struct", "interface", "type"].includes(n.kind);
  for (const n of nodes.values()) {
    n.all =
      n.kind === "package"
        ? n.children.flatMap((f) => f.children)
        : n.kind === "file"
          ? n.children
          : n.methods;
    n.units = n.all.length;
    n.links = new Set([...n.incoming.keys(), ...n.outgoing.keys()]).size;
    n.structs = n.all.filter(types);
    n.funcs = n.all.filter((s) => !types(s));
    n.description = n.kind === "package" ? descriptions[n.name] : n.doc;
  }
  function draft(n) {
    const sample = (a, f = (x) => x.name) => a.slice(0, 3).map(f).join("、");
    const lines = [];
    if (n.description) lines.push(n.description);
    if (n.kind === "package") {
      const targets = [...n.outgoing].filter(([, r]) => r.has("导入")).map(([id]) => nodes.get(id));
      if (targets.length) lines.push(`仓库内直接依赖 ${sample(targets)}。`);
      const biggest = [...n.children].sort((a, b) => b.units - a.units)[0];
      if (biggest) lines.push(`可从 ${biggest.name} 开始阅读，包含 ${biggest.units} 个符号。`);
    } else if (n.kind === "file") {
      lines.push(`属于 ${n.pkg.name} 包。`);
      if (n.structs.length) lines.push(`定义 ${sample(n.structs)} 等类型。`);
      if (n.funcs.length) lines.push(`主要入口包括 ${sample(n.funcs, (x) => x.full)}。`);
    } else {
      if (!n.description) lines.push(`${n.full} 是 ${n.pkg.name} 包中的${labels[n.kind]}。`);
      if (n.methods.length) lines.push(`相关方法包括 ${sample(n.methods)}。`);
      if (n.fields?.length) lines.push(`成员包括 ${sample(n.fields, String)}。`);
      const callers = [...n.incoming].filter(([, r]) => r.has("调用")).map(([id]) => nodes.get(id));
      const calls = (n.calls || []).map((id) => nodes.get(id)).filter(Boolean);
      if (callers.length) lines.push(`由 ${sample(callers)} 调用。`);
      if (calls.length) lines.push(`内部调用 ${sample(calls)}。`);
      if (n.routes?.length) lines.push(`涉及 ${sample(n.routes, (r) => r.key)}。`);
    }
    return lines.join(" ");
  }
  return { nodes, pkgs, files, symbols, labels, draft, types };
};
