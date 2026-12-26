import {tr} from "./i18n.js";

// The generated snapshot stays serializable. UI state, derived relationships and
// annotations are separate so an exported AST never includes a user's notes.
export function createCodeMap(snapshot) {
  const labels = {
    get package() { return tr("包", "Package"); },
    get file() { return tr("文件", "File"); },
    get struct() { return tr("结构体", "Struct"); },
    get interface() { return tr("接口", "Interface"); },
    get type() { return tr("类型", "Type"); },
    get method() { return tr("方法", "Method"); },
    get func() { return tr("函数", "Function"); },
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
    n.location = n.path + (n.line ? "#L" + n.line + "-L" + (n.end || n.line) : "");
    if (n.line) n.lines = Math.max(1, (n.end || n.line) - n.line + 1);
    if (parent) parent.children.push(n);
    nodes.set(n.id, n);
    return n;
  };
  for (const p of snapshot.packages || []) {
    const pkg = make(p, "package", null);
    pkgs.push(pkg);
    for (const f of p.files || []) {
      const file = make({...f, imports:f.imports || [], external:f.external || []}, "file", pkg);
      files.push(file);
      for (const s of f.symbols || []) {
        const node = make(s, s.kind, file);
        symbols.push(node);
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
    edge(a.pkg, b.pkg, kind);
  }
  const destinations = new Map();
  for (const f of files) {
    for (const path of f.imports || []) edge(f.pkg, nodes.get(path), "导入");
    for (const path of f.fileImports || []) edge(nodes.get(f.id), nodes.get(path), "导入");
  }
  for (const s of symbols) {
    const rec = nodes.get(s.receiverId);
    if (rec) {
      rec.methods.push(s);
      s.receiver = rec;
      relate(rec, s, "拥有方法");
    }
    for (const id of s.calls || []) relate(s, nodes.get(id), "调用");
    for (const id of s.refs || []) relate(s, nodes.get(id), "引用");
    for (const r of s.routes || []) {
      if (r.kind === "call" || !nodes.has(r.handler)) continue;
      if (!destinations.has(r.key)) destinations.set(r.key, []);
      destinations.get(r.key).push(nodes.get(r.handler));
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
    n.description = n.doc || "";
    n.searchText = [n.id, n.full, n.location, ...(n.routes || []).map(r => r.key)].join(" ").toLowerCase();
  }
  return {nodes,pkgs,files,symbols,labels,types};
}

export function searchNodes(nodes, packages, query) {
  const key = query.trim().replaceAll("\\", "/");
  if (!key) return packages;
  if (nodes.has(key)) return [nodes.get(key)];
  const text = key.toLowerCase(), words = text.split(/\s+/), last = words.at(-1);
  const score = n => {
    const name = n.name.toLowerCase();
    if (n.full.toLowerCase() === text || n.id.toLowerCase() === text) return 20;
    return Number(name === last) * 8 + Number(name.startsWith(last)) * 4 +
      Number(name.includes(last)) * 2 + Number(!n.line);
  };
  return [...nodes.values()]
    .filter(n => words.every(word => n.searchText.includes(word)))
    .sort((a,b) => score(b) - score(a));
}
