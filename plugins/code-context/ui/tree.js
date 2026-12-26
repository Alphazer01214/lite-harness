import {icon} from "./icons.js";
import {tr, relationLabel} from "./i18n.js";
import {renderRelations} from "./relations.js";

const chunk = 120;
const relationKinds = ["导入", "调用", "引用", "拥有方法", "路由"];

function branch(node) {
  return node.children.length ? node.children : node.methods;
}

function el(parent, tag, cls, label) {
  const child = document.createElement(tag);
  child.className = cls;
  if (label) child.textContent = label;
  parent.append(child);
  return child;
}

function control(parent, cls, name, title, click) {
  const b = el(parent, "button", cls);
  b.type = "button";
  b.title = title;
  b.setAttribute("aria-label", title);
  b.innerHTML = icon(name, 14);
  b.onclick = click;
  return b;
}

export function graphState() {
  return {
    expanded: new Set(), limits: new Map(), pages: new Map(),
    filter: "", onlyRelated: false, showTree: true, drawer: false,
    scroll: 0, current: null,
  };
}

export function renderWorkspace(host, state, model) {
  const {current, packages, labels, selected, onFocus, onToggle, onDescribe} = model;
  const compact = host.clientWidth < 680;
  const moved = state.current !== current.id;
  if (moved) {
    state.current = current.id;
    state.drawer = false;
    for (let p = current.parent; p; p = p.parent) state.expanded.add(p.id);
  }
  const filter = entry => !state.filter || entry.reasons.some(reason => reason === state.filter ||
    (state.filter === "路由" && reason.startsWith("路由 · ")));
  const incoming = model.incoming.filter(filter);
  const outgoing = model.outgoing.filter(filter);
  const upstream = new Set(incoming.map(n => n.id));
  const downstream = new Set(outgoing.map(n => n.id));
  const context = new Set([current.id]);
  for (const node of [current, ...incoming, ...outgoing]) {
    for (let n = node; n; n = n.parent) context.add(n.id);
  }
  const redraw = () => renderWorkspace(host, state, model);
  host.replaceChildren();
  const toolbar = el(host, "div", "graph-bar");
  const visible = compact ? state.drawer : state.showTree;
  const toggle = control(toolbar, "tree-toggle", "folder", tr("目录树", "Code tree"), () => {
    if (compact) state.drawer = !state.drawer;
    else state.showTree = !state.showTree;
    redraw();
  });
  toggle.setAttribute("aria-pressed", String(visible));
  toggle.append(tr("目录树", "Tree"));
  const select = el(toolbar, "select", "graph-filter");
  select.setAttribute("aria-label", tr("关联类型", "Relationship type"));
  select.add(new Option(tr("全部关联", "All links"), ""));
  for (const kind of relationKinds) select.add(new Option(relationLabel(kind), kind));
  select.value = state.filter;
  select.onchange = () => { state.filter = select.value; redraw(); };
  if (visible) {
    const label = el(toolbar, "label", "related-only");
    const check = el(label, "input", "");
    check.type = "checkbox";
    check.checked = state.onlyRelated;
    label.append(tr("仅相关", "Related only"));
    check.onchange = () => { state.onlyRelated = check.checked; redraw(); };
  }
  const edit = control(toolbar, "graph-edit", "edit", tr("描述当前节点的修改要求", "Describe changes to this node"), () => onDescribe(current));
  edit.append(tr("修改要求", "Describe"));
  const body = el(host, "div", "graph-body");
  if (visible) {
    const tree = el(body, "nav", "code-tree" + (compact ? " overlay" : ""));
    tree.setAttribute("aria-label", tr("代码层级", "Code hierarchy"));
    let active;
    const path = new Set();
    for (let p = current; p; p = p.parent) path.add(p.id);
    const draw = (children, depth, owner) => {
      const list = state.onlyRelated ? children.filter(n => context.has(n.id)) : children;
      const limit = state.limits.get(owner) || chunk;
      // Always include the current path, even after jumping deep into a large package.
      const shown = list.slice(0, limit);
      if (list.length > limit) {
        const target = list.find(n => path.has(n.id));
        if (target && !shown.includes(target)) shown.push(target);
      }
      for (const n of shown) {
        const children = branch(n);
        const expanded = state.expanded.has(n.id);
        const row = el(tree, "div", "tree-row");
        row.style.setProperty("--level", depth);
        if (upstream.has(n.id)) row.classList.add("upstream");
        if (downstream.has(n.id)) row.classList.add("downstream");
        if (current === n) { active = row; row.classList.add("current"); }
        if (children.length && (!state.onlyRelated || children.some(c => context.has(c.id)))) {
          const fold = control(row, "tree-fold", expanded ? "down" : "right",
            (expanded ? tr("收起 ", "Collapse ") : tr("展开 ", "Expand ")) + n.name, () => {
              if (expanded) state.expanded.delete(n.id);
              else state.expanded.add(n.id);
              redraw();
            });
          fold.setAttribute("aria-expanded", String(expanded));
        } else el(row, "span", "tree-fold");
        const title = labels[n.kind] + " · " + n.full + " · " + n.location;
        const name = control(row, "tree-name", n.kind === "package" ? "folder" : n.kind === "file" ? "file" : "func",
          title, () => {
            state.drawer = false;
            if (children.length) state.expanded.add(n.id);
            if (current === n) redraw();
            onFocus(n.id);
          });
        name.setAttribute("aria-current", String(n === current));
        el(name, "span", "", n.kind === "package" && n.path !== "." ? n.path : n.full);
        const picked = selected.has(n.id);
        const add = control(row, "tree-add", picked ? "check" : "plus",
          (picked ? tr("移出范围 ", "Remove from scope: ") : tr("加入范围 ", "Add to scope: ")) + n.name,
          () => onToggle(n.id));
        add.setAttribute("aria-pressed", String(picked));
        if (expanded && children.length) draw(children, depth + 1, n.id);
      }
      if (list.length > shown.length) {
        const more = el(tree, "button", "tree-more", tr("显示更多", "Show more") + ` (${list.length - shown.length})`);
        more.onclick = () => { state.limits.set(owner, limit + chunk); redraw(); };
      }
    };
    draw(packages, 0, null);
    tree.scrollTop = state.scroll;
    if (active && moved) {
      const box = tree.getBoundingClientRect(), item = active.getBoundingClientRect();
      if (item.top < box.top || item.bottom > box.bottom) tree.scrollTop += item.top - box.top - box.height / 3;
    }
    tree.onscroll = () => { state.scroll = tree.scrollTop; };
  }
  const graph = el(body, "div", "graph-view");
  renderRelations(graph, {...model, incoming, outgoing, pages: state.pages, filter: state.filter});
}
