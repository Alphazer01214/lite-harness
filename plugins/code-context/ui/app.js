import {icon} from './icons.js';
import {createCodeMap, searchNodes} from './model.js';
import {renderRelations} from './relations.js';

export function initCodeMap(rootEl, snapshot, api) {
  const app=rootEl.querySelector(".app");
  const panel = document.createElement("aside");
  panel.id = "inspector";
  // Dialogs and toasts live in a body-level overlay so the right-slot panel
  // can open them even while the center map tab is hidden.
  const overlayHost=document.createElement("div");
  overlayHost.style.cssText="position:fixed;inset:0;pointer-events:none;z-index:2147483000;";
  document.body.appendChild(overlayHost);
  const overlayRoot=overlayHost.attachShadow({mode:"open"});
  const $ = (s) => app.querySelector(s) || panel.querySelector(s) || overlayRoot.querySelector(s);
  const overlayStyle=document.createElement("style");
  overlayStyle.textContent=api.styleText||"";
  overlayRoot.appendChild(overlayStyle);
  const overlayApp=document.createElement("div");
  overlayApp.className="app cc-overlay";
  overlayApp.innerHTML=`<dialog id="dialog" aria-labelledby="dialog-title"></dialog><div id="toast" role="status" hidden></div>`;
  overlayRoot.appendChild(overlayApp);
  const dialog=overlayRoot.querySelector("#dialog");
  const reader = document.createElement("dialog");
  reader.className = "wide reader";
  reader.setAttribute("aria-label", "代码详情");
  reader.innerHTML = `<div class="modal-head"><b>代码详情</b><button class="square" title="关闭详情" aria-label="关闭详情">${icon("close", 19)}</button></div>`;
  overlayApp.append(reader);
  const controller = new AbortController();
  const {signal}=controller;
  const on = (target, event, fn) => target.addEventListener(event,fn,{signal});
  for(const el of app.querySelectorAll("[data-i]"))el.outerHTML=icon(el.dataset.i,el.dataset.s||16);
  const setTheme = (theme) => {
    const dark = (theme || document.documentElement.dataset.theme) === "dark";
    app.dataset.theme = dark ? "dark" : "light";
    overlayApp.dataset.theme = dark ? "dark" : "light";
  };
  setTheme(api.theme);
  on(globalThis, "liteharness:theme-changed", (e) => setTheme(e.detail?.theme));
  const { nodes, pkgs, files, symbols, labels, types } = createCodeMap(snapshot);
  const warnings=snapshot.warnings||[];
  const name=snapshot.name||'代码地图';
  $("#workspace").textContent=name;
  $(".repo").title=`${snapshot.workspace} · 快照说明与导出`;
  $("#warnings").hidden=!warnings.length;
  $("#warnings").textContent=`${warnings.length} 条提示`;
  const stage = $("#stage"),
    canvas = $("#canvas"),
    request = $("#request");
  const esc = (v) =>
    String(v ?? "").replace(
      /[&<>"']/g,
      (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c],
    );
  const fmt = (x) => x.toLocaleString("en-US");
  const symIcon = (n) =>
    n.kind === "package" ? "package" : n.kind === "file" ? "file" : types(n) ? "box" : "func";
  const visibleKids = (n) => (n ? (n.children.length ? n.children : n.methods) : pkgs);
  function action(a, n) {
    return `data-act="${a}" data-id="${esc(n.id)}"`;
  }
  function iconButton(a, n, i, title, cls = "square") {
    return `<button class="${cls}" ${action(a, n)} title="${esc(title)}" aria-label="${esc(title)}">${icon(i, 15)}</button>`;
  }
  let toastTimer, copyTimer;
  function notify(message) {
    if(signal.aborted)return;
    const t = $("#toast");
    (dialog.open ? dialog : reader.open ? reader : overlayApp).append(t);
    clearTimeout(toastTimer);
    t.hidden = false;
    t.textContent = message;
    toastTimer = setTimeout(() => (t.hidden = true), 2400);
  }
  // Only retain local annotations under the corresponding workspace. The request
  // and its targets are private to the current session (including unsent drafts).
  const storagePrefix = "liteharness.code-context.v1.";
  const annotationKey = storagePrefix + JSON.stringify([snapshot.workspace]);
  const taskKey = storagePrefix + JSON.stringify([snapshot.workspace,api.sessionKey]);
  let storageWarned = false;
  function read(key) {
    try {
      if(snapshot.workspace)return JSON.parse(localStorage.getItem(key)) || {};
    } catch {}
    return {};
  }
  function restore(pairs, valid, available = true) {
    if (!Array.isArray(pairs)) return new Map();
    return new Map(pairs.filter(pair => Array.isArray(pair) && typeof pair[0] === "string" &&
      nodes.has(pair[0]) === available && valid(pair[1])));
  }
  const saved = read(taskKey), annotations = read(annotationKey);
  const string=v=>typeof v==="string";
  const notes=restore(annotations.notes,string), pending=restore(annotations.pending,string);
  const validTarget=s=>s&&string(s.note)&&["edit","ref"].includes(s.role);
  const selection=restore(saved.selection,validTarget);
  const missing=restore(saved.selection,validTarget,false);
  let include = saved.include !== false;
  request.value = string(saved.request)?saved.request:"";
  // Hover previews are a browser preference; disabled entirely when off.
  const hoverKey = storagePrefix + "hover";
  let hoverPreview = true;
  try { hoverPreview = localStorage.getItem(hoverKey) !== "0"; } catch {}
  function saveHover(){ try { localStorage.setItem(hoverKey, hoverPreview ? "1" : "0"); } catch {} }
  function saveStorage(key, data) {
    if(!snapshot.workspace)return;
    try { localStorage.setItem(key, JSON.stringify(data)); }
    catch {
      if (!storageWarned) { notify("本地存储不可用，内容仅保留在当前页面"); storageWarned=true; }
    }
  }
  function persist(){
    saveStorage(taskKey,{selection:[...selection,...missing],include,request:request.value});
  }
  function saveAnnotations(){
    // Keep annotations for nodes outside this snapshot, e.g. temporarily removed
    // files or code that failed to parse during an edit.
    const saved=read(annotationKey);
    const preserve=(pairs,updated)=>[...(Array.isArray(pairs)?pairs.filter(p=>Array.isArray(p)&&!nodes.has(p[0])):[]),...updated];
    saveStorage(annotationKey,{notes:preserve(saved.notes,notes),pending:preserve(saved.pending,pending)});
  }
  on(request,"input",persist);
  const initial = pkgs.reduce((m,n)=>!m||n.lines>m.lines?n:m,null);
  let root = null;
  let current = root || initial,
    view = "map",
    tab = "",
    multi = false,
    expanded = false;
  let page=0;
  const pageSize=96;
  let history = [],
    metric = "symbols";
  // Carry only IDs across an in-place refresh. Never reuse old node objects
  // or carry navigation across workspace/session switches.
  const prior = api.position;
  if (prior && nodes.has(prior.current)) {
    current = nodes.get(prior.current);
    root = nodes.get(prior.root) || null;
    if (root !== current && !visibleKids(root).includes(current)) root = current.parent;
    if (root && !visibleKids(root).length) root = current.parent;
    view = prior.view;
    tab = prior.tab;
    metric = prior.metric;
    const children = orderedChildren();
    const index = children.indexOf(current);
    page = index < 0 ? Math.min(prior.page, Math.max(0, Math.ceil(children.length / pageSize) - 1)) : Math.floor(index / pageSize);
  }
  function syncWidth() {
    const width = app.clientWidth || innerWidth;
    app.classList.toggle("compact", width <= 900);
    app.classList.toggle("narrow", width <= 760);
    app.classList.toggle("tiny", width <= 600);
  }
  syncWidth();
  const crumbTrail = () => {
    let p = root,
      out = [];
    while (p) {
      out.unshift(p);
      p = p.parent;
    }
    return out;
  };
  function remember() {
    const last = history.at(-1);
    if (last?.root === root && last.current === current && last.view === view) return;
    history.push({root,current,view,tab,page});
    if (history.length > 80) history.shift();
  }
  function back() {
    if (history.length) {
      ({root,current,view,tab,page}=history.pop());
      render();
    } else if (root || view === "graph") goTo(null);
  }
  function goTo(n) {
    remember();
    root = n;
    page = 0;
    view = "map";
    current = n || initial;
    tab = "";
    render();
  }
  function locate(n, asGraph = false) {
    remember();
    current = n;
    root = n.parent;
    page = Math.max(0,Math.floor(orderedChildren().indexOf(n)/pageSize));
    view = asGraph ? "graph" : "map";
    tab = "";
    render();
    canvas.querySelector(".tile.inspected")?.scrollIntoView({block:"nearest",inline:"nearest"});
  }
  function inspect(n) {
    if (!n) return;
    current = n;
    tab = "";
    if (view === "graph"){root = current.parent; page=Math.max(0,Math.floor(orderedChildren().indexOf(current)/pageSize));}
    updateTitle();
    updateMarks();
    showPanel();
    if (view === "graph") drawGraph();
  }
  function drill(n) {
    if (visibleKids(n).length) goTo(n);
    else locate(n, true);
  }
  function toggle(n, focus = false) {
    if (selection.has(n.id)) selection.delete(n.id);
    else selection.set(n.id, { role: "edit", note: "" });
    if (focus && view === "map" && current !== n) inspect(n);
    changed();
    if (selection.has(n.id)) $("#chips").scrollLeft = $("#chips").scrollWidth;
  }
  function changed() {
    persist();
    showTargets();
    updateMarks();
    if (view === "graph") drawGraph();
  }
  function updateMarks() {
    const checks = [app, panel, dialog].flatMap(el => [...el.querySelectorAll("[data-check]")]);
    for (const el of checks) {
      const id = el.dataset.check,
        selected = selection.has(id);
      if(el.getAttribute("aria-pressed")===String(selected)) continue;
      el.classList.toggle("picked", selected);
      const title = selected ? "移出范围" : "加入范围";
      el.setAttribute("aria-pressed", String(selected));
      el.setAttribute("aria-label", title + " · " + nodes.get(id).name);
      el.title = title;
      el.innerHTML =
        icon(selected ? "check" : "plus", el.classList.contains("big-add") ? 16 : 14) +
        (el.classList.contains("big-add") ? (selected ? "已加入" : "加入范围") : "");
    }
    const parents = new Set();
    for(const id of selection.keys()){
      const n=nodes.get(id);
      for(const p of [n.pkg,n.file,n.receiver]) if(p&&p!==n)parents.add(p);
    }
    for (const el of canvas.querySelectorAll(".tile")) {
      el.classList.toggle("inspected", el.dataset.node === current.id);
      el.classList.toggle("picked", selection.has(el.dataset.node));
      el.classList.toggle("holding", parents.has(nodes.get(el.dataset.node)));
    }
  }
  function showTargets() {
    $("#pending").hidden = !pending.size;
    $("#pending").textContent = pending.size;
    $("#num").textContent = selection.size;
    $("#clear").hidden = $("#configure").hidden = !selection.size && !missing.size;
    $("#configure").textContent = missing.size ? `${missing.size} 项失效` : "逐项要求";
    $("#configure").classList.toggle("invalid", !!missing.size);
    $("#chips").innerHTML =
      [...selection]
        .map(([id, item]) => {
          const n = nodes.get(id);
          return `<span class="chip ${item.role === "ref" ? "reference" : ""}"><button ${action("scope", n)} title="${esc(n.location)} · 编辑单项要求">${icon(symIcon(n), 14)}${item.role === "ref" ? "参考 · " : ""}${esc(n.name)}${item.note ? " ·" : ""}</button>${iconButton("remove", n, "close", "移除 " + n.name, "remove")}</span>`;
        })
        .join("") || '<span class="placeholder">点击图块上的 ＋ 或拖拽框选</span>';
    $("#include").innerHTML =
      `<span class="tick ${include ? "on" : ""}">${include ? icon("check", 12) : ""}</span>附带已确认注释${[...selection.keys()].some((id) => notes.has(id)) ? ` (${[...selection.keys()].filter((id) => notes.has(id)).length})` : ""}`;
    $("#include").setAttribute("aria-pressed", String(include));
  }
  function updateHoverButton() {
    const btn = $("#hover-toggle");
    if (!btn) return;
    btn.setAttribute("aria-pressed", String(hoverPreview));
    const title = hoverPreview ? "悬停查看：开（点击关闭）" : "悬停查看：关（点击开启）";
    btn.title = title;
    btn.setAttribute("aria-label", title);
    btn.innerHTML = icon(hoverPreview ? "eye" : "eyeOff", 15) + "<span>悬停查看</span>";
  }
  function updateTitle() {
    updateHoverButton();
    const trail = crumbTrail(),
      n = root;
    $("#back").disabled = !history.length && !root && view === "map";
    $("#back").hidden = $("#back").disabled;
    $("#crumbs").innerHTML =
      `<button data-act="home">仓库地图</button>` +
      trail
        .map(
          (p) =>
            icon("right", 14) +
            `<button ${action("drill", p)} title="${esc(p.path)}">${esc(p.name)}</button>`,
        )
        .join("");
    $("#crumbs").scrollLeft = $("#crumbs").scrollWidth;
    $("#summary").textContent =
      view === "graph"
        ? `${current.incoming.size} 个上游 · ${current.outgoing.size} 个下游`
        : !n
          ? `${pkgs.length} 个包 · ${files.length} 个文件 · ${fmt(symbols.length)} 个符号`
          : n.kind === "package"
            ? `${n.children.length} 个文件 · ${n.units} 个符号`
            : n.kind === "file"
              ? `${n.units} 个符号`
              : `${n.methods.length} 个方法`;
    for (const name of ["map", "graph"])
      app.querySelector(`[data-act="${name}"]`).setAttribute("aria-pressed", String(view === name));
    $("#multi").setAttribute("aria-pressed", String(multi));
    $("#multi").hidden = view === "graph";
    $("#measure").hidden = view === "graph";
    if(view==="graph")$("#pages").hidden=true;
    $("#detail-name").textContent = current.full;
    $("#detail-open").title = "查看代码详情 · " + current.location;
    $("#tips").innerHTML =
      view === "map"
        ? icon(multi ? "select" : "cursor", 14) +
          (multi ? "多选中 · 单击增减，框选再次点选可取消" : "单击定位 · 双击展开 · 拖拽框选")
        : icon("network", 15) + "点选节点追踪 · 路由为静态推断";
  }
  function render() {
    hideTip();
    updateTitle();
    showPanel();
    showTargets();
    paint();
    canvas.scrollTop = 0;
  }
  // Squarified treemap with a small area floor, so even tiny packages stay clickable.
  function layout(items, width, height) {
    const total = items.reduce((a, n) => a + Math.max(n.lines,1), 0);
    const scale = width * height;
    const floor = root?.line || root?.kind === "file" ? 0.52 : 0.3;
    const queue = items
      .map((n) => ({ n, area: scale * (((1 - floor) * Math.max(n.lines,1)) / (total || 1) + floor / items.length) }))
      .sort((a, b) => b.area - a.area);
    let x = 0,
      y = 0,
      w = width,
      h = height;
    const out = [];
    function ratio(r, sum, side) {
      if (!r.length) return Infinity;
      const k = (sum * sum) / (side * side);
      return Math.max(r[0].area / k, k / r.at(-1).area);
    }
    while (queue.length) {
      const vertical = w >= h,
        side = vertical ? h : w,
        row = [];
      let sum = 0;
      while (queue.length) {
        const next = queue[0];
        if (ratio([...row, next], sum + next.area, side) > ratio(row, sum, side)) break;
        sum += next.area;
        row.push(queue.shift());
      }
      const thick = sum / side;
      let offset = 0;
      for (const { n, area } of row) {
        const len = area / thick;
        out.push({
          n,
          x: x + (vertical ? 0 : offset),
          y: y + (vertical ? offset : 0),
          w: vertical ? thick : len,
          h: vertical ? len : thick,
        });
        offset += len;
      }
      if (vertical) {
        x += thick;
        w -= thick;
      } else {
        y += thick;
        h -= thick;
      }
    }
    return out;
  }
  const heatLevels = 8;
  function intensity(n) {
    return metric === "lines" ? n.lines : metric === "links" || n.line ? n.links : n.units;
  }
  function paint() {
    if (view === "graph") drawGraph();
    else drawMap();
  }
  function orderedChildren(){
    return [...visibleKids(root)].sort((a,b)=>b.lines-a.lines);
  }
  function drawMap() {
    const children=orderedChildren(),pages=Math.ceil(children.length/pageSize);
    $("#pages").hidden=pages<=1;
    $("#pages").innerHTML=pages<=1?"":`<button class="square" aria-label="上一页" data-act="prev" ${page===0?"disabled":""}>${icon("left")}</button><span>${page+1} / ${pages}</span><button class="square" aria-label="下一页" data-act="next" ${page>=pages-1?"disabled":""}>${icon("right")}</button>`;
    const items=children.slice(page*pageSize,(page+1)*pageSize);
    const W = stage.clientWidth,
      H = stage.clientHeight;
    if (!W || !H) return;
    const side = Math.max(H, Math.ceil((items.length * (root ? 14500 : 7800)) / W));
    canvas.className = "map";
    $("#metric").options[0].disabled = !!root?.line || root?.kind === "file";
    $("#metric").value = $("#metric").options[0].disabled && metric === "symbols" ? "links" : metric;
    const values = [...new Set(children.map(intensity))].sort((a, b) => a - b);
    canvas.innerHTML =
      `<div class="tiles" style="height:${side}px">` +
      layout(items, W, side)
        .map(({ n, x, y, w, h }) => {
          const val = intensity(n),
            rank = values.indexOf(val) / Math.max(1, values.length - 1),
            level = Math.round(rank * (heatLevels - 1));
          const details =
            $("#metric").value === "links"
              ? `${n.links} 关联`
              : n.kind === "package"
                ? `${n.children.length} 文件`
                : n.kind === "file"
                  ? `${n.units} 符号`
                  : labels[n.kind];
          const second = `${fmt(n.lines)} 行`;
          const sub = w > 145 ? details + " · " + second : w > 94 && h > 81 ? second : "";
          const size = Math.max(
            12,
            Math.min(root ? 20 : 24, Math.floor(Math.min((w - 24) / (n.name.length * 0.585), 11 + h / 14))),
          );
          const holding = notes.has(n.id) || pending.has(n.id);
          const note = notes.get(n.id) || n.description || "";
          const showNote = !!note && w >= 150 && h >= 96;
          return `<div data-node="${esc(n.id)}" role="button" tabindex="0" aria-label="${esc(labels[n.kind] + " " + n.name)}" class="tile heat-${level} ${w < 130 || h < 85 ? "small" : ""} ${h < 61 ? "mini" : ""} ${showNote ? "has-note" : ""}" style="--size:${size}px;left:${(x / W) * 100}%;top:${y}px;width:calc(${(w / W) * 100}% - 4px);height:${h - 4}px">
      <div class="corner">${holding ? icon(pending.has(n.id) ? "spark" : "note", 13) : ""}<button class="tile-edit" data-act="describe" data-id="${esc(n.id)}" title="描述如何修改" aria-label="描述如何修改 · ${esc(n.name)}">${icon("edit", 13)}</button><button data-check="${esc(n.id)}" ${action("add", n)}></button></div>
      <div class="tiletext"><b class="${h >= 70 ? "wrap" : ""} ${h >= 100 ? "tall" : ""}">${esc(n.name)
        .replace(/([_\-.])/g, "$1<wbr>")
        .replace(/([a-z])([A-Z])/g, "$1<wbr>$2")}</b>${sub && h > 65 ? `<small class="tile-sub">${sub}</small>` : ""}${showNote ? `<small class="tile-note${h >= 150 ? " three" : ""}">${esc(note)}</small>` : ""}</div>
    </div>`;
        })
        .join("") +
      "</div>";
    updateMarks();
  }
  function relationText(reasons) {
    return [...reasons]
      .sort((a, b) => Number(b.startsWith("路由")) - Number(a.startsWith("路由")))
      .join(" · ");
  }
  function adjacent(group) {
    return [...group]
      .map(([id, r]) => {
        const n = nodes.get(id);
        return {
          id,
          name: n.name,
          kind: n.kind,
          sub: relationText(r) + (n.pkg !== current.pkg && n!==n.pkg ? " · " + n.pkg.name : ""),
        };
      })
      .sort((a, b) => Number(b.sub.startsWith("路由")) - Number(a.sub.startsWith("路由")));
  }
  function drawGraph() {
    canvas.className = "graph";
    canvas.replaceChildren();
    renderRelations(canvas, {
      center: {
        id: current.id,
        name: current.name,
        kind: current.kind,
        sub: labels[current.kind] + " · " + fmt(current.lines) + " 行",
      },
      incoming: adjacent(current.incoming),
      outgoing: adjacent(current.outgoing),
      selected: new Set(selection.keys()),
      onFocus: (id) => locate(nodes.get(id), true),
      onToggle: (id) => toggle(nodes.get(id)),
    });
  }

  function row(n, sub = "", act = "locate") {
    return `<div class="row"> <button class="jump" ${action(act, n)} title="${esc(n.full + " · " + n.location)}"><span class="badge ${esc(n.kind)}">${icon(symIcon(n),15)}</span><span class="row-name">${esc(n.name)}${sub ? `<small>${esc(sub)}</small>` : ""}</span>${sub ? "" : `<span class="linecount">${fmt(n.lines)} 行</span>`}</button><button class="row-add" data-check="${esc(n.id)}" ${action("add", n)}></button></div>`;
  }
  // Coalesce only requests in flight. A later visit must check the file again.
  const sources = new Map();
  function getSource(n, maxLines, line = n.line || 1) {
    const end = n.end || 0;
    const key = JSON.stringify([n.path, line, end, maxLines]);
    if (!sources.has(key)) {
      const task = api.source({path: n.path, line, end, max_lines: maxLines});
      sources.set(key, task.finally(() => sources.delete(key)));
    }
    return sources.get(key);
  }
  function renderSource(result, compact = false) {
    const lines = String(result.content ?? "").split("\n");
    const start = result.start || 1;
    return `<div class="source-code${compact ? " compact" : ""}">${lines
      .map((text, i) => `<div class="src-line"><span class="src-no">${start + i}</span><code>${esc(text) || " "}</code></div>`)
      .join("")}</div>`;
  }
  let panelSeq = 0;
  // No file reads for a hidden inspector. A reader or tab opening gives
  // the current section a width and starts its first request.
  const sourceObserver = new ResizeObserver(entries => {
    for (const {target, contentRect} of entries) {
      if (!contentRect.width || !panel.contains(target) || signal.aborted) continue;
      sourceObserver.unobserve(target);
      loadPanelSource(current, panelSeq);
    }
  });
  async function loadPanelSource(n, seq, pages = [n.line || 1]) {
    const wrap = panel.querySelector("#source-wrap");
    if (!wrap) return;
    wrap.innerHTML = '<p class="empty">正在读取源码…</p>';
    try {
      const result = await getSource(n, 400, pages.at(-1));
      if (seq !== panelSeq || !panel.contains(wrap) || signal.aborted) return;
      if (result.start > result.end) throw new Error("源码位置超出文件范围，请重新分析");
      const meta = `${result.start}–${result.end} / 共 ${result.total} 行${result.truncated ? " · 已截取" : ""}`;
      const more = result.end < Math.min(n.end || result.total, result.total);
      wrap.innerHTML = `<div class="source-meta">
        <button class="square" title="上一段" aria-label="上一段" ${pages.length === 1 ? "disabled" : ""}>${icon("left")}</button>
        <span>${esc(meta)}</span>
        <button class="square" title="下一段" aria-label="下一段" ${more ? "" : "disabled"}>${icon("right")}</button>
      </div>${renderSource(result)}`;
      const [prev, next] = wrap.querySelectorAll("button");
      prev.onclick = () => loadPanelSource(n, seq, pages.slice(0, -1));
      next.onclick = () => loadPanelSource(n, seq, [...pages, result.end + 1]);
    } catch (err) {
      if (seq !== panelSeq || !panel.contains(wrap) || signal.aborted) return;
      wrap.innerHTML = `<p class="empty source-error">${esc(err?.message || "源码读取失败")}</p><button class="outline" data-act="refresh">重新分析</button>`;
    }
  }
  function showPanel() {
    sourceObserver.disconnect();
    ++panelSeq;
    const n = current,
      folder = n.kind === "package",
      file = n.kind === "file",
      group = folder || file;
    const hasSource = !folder && (file || !!n.line);
    const sections = [];
    if (hasSource) sections.push(["source", "源码", null]);
    if (folder) sections.push(["files", "文件", n.children.length]);
    if (group) sections.push(["symbols", "符号", n.units]);
    if (n.fields?.length)
      sections.push(["fields", n.kind === "interface" ? "定义" : "字段", n.fields.length]);
    if (n.methods.length) sections.push(["methods", "方法", n.methods.length]);
    sections.push(["related", "关联", n.links]);
    if (file) sections.push(["imports", "导入", n.imports.length + (n.fileImports?.length || 0) + n.external.length]);
    if (!sections.some((t) => t[0] === tab)) tab = sections[0][0];
    const text = notes.get(n.id) || n.description;
    const draftReady = pending.has(n.id);
    const metrics = group
      ? [
          [folder ? n.children.length : fmt(n.lines), folder ? "文件" : "代码行"],
          [n.structs.length, "类型"],
          [n.funcs.length, "函数 / 方法"],
        ]
      : [];
    panel.innerHTML = `<div class="ins-top">
    <div class="eyebrow"><span>${icon(symIcon(n), 16)}${labels[n.kind]}详情</span></div>
    <div class="node-heading"><h2 title="${esc(n.full)}">${esc(n.name)}</h2>${iconButton("copyPath", n, "copy", "复制路径")}</div>
    <button class="path" ${action("locate", n)} title="定位到地图">${esc(n.location)}</button>
    ${group ? `<div class="stats">${metrics.map(([v, k]) => `<span><b>${v}</b>${k}</span>`).join("")}</div>` : `<pre>${esc(n.sig || n.full)}</pre>`}
    <div class="node-actions"><button class="big-add" data-check="${esc(n.id)}" ${action("add", n)}></button>
      <button class="outline describe-action" ${action("describe", n)} title="描述如何修改 ${esc(n.name)}">${icon("edit", 15)}修改要求</button>
      <button class="outline" ${action(view === "graph" ? "position" : root === n ? "relation" : "drill", n)}>${view === "graph" ? icon("map") + "地图定位" : visibleKids(n).length && root !== n ? icon("map") + "展开" + (folder ? "文件" : file ? "符号" : "方法") : icon("network") + "查看关系"}</button></div>
    </div>
    <section class="annotation"><div class="section-title"><span>${icon("note", 15)}${notes.has(n.id) ? "已确认注释" : n.doc ? "源码注释" : "节点注释"}</span><div><button class="ai" ${action("draft", n)}>${icon("spark", 14)}${draftReady ? "审批草稿" : "Agent 起草"}</button>${iconButton("edit", n, "edit", "编辑注释")}</div></div>
    <button class="annotation-text" ${action("edit", n)} title="${esc(text || "添加注释")}">${esc(text || "添加用途、修改注意事项或业务约束…")}</button>
    </section>
    <div class="tabs">${sections.map(([id, title, count]) => `<button class="${tab === id ? "active" : ""}" data-act="tab" data-tab="${id}">${title}${count != null ? `<small>${count}</small>` : ""}</button>`).join("")}<button class="filter" title="筛选列表" aria-label="筛选列表">${icon("search", 15)}</button></div>
    <input id="filter" placeholder="筛选当前列表…" hidden>
    <div class="rows" id="details"></div>`;
    const list = $("#details");
    const title = (name) => `<div class="row-label">${name}</div>`;
    if (tab === "source") {
      list.innerHTML = '<div class="source-wrap" id="source-wrap"></div>';
    } else if (tab === "related") {
      for (const [name, group] of [
        ["上游", n.incoming],
        ["下游", n.outgoing],
      ]) {
        if (group.size)
          list.innerHTML +=
            title(name) +
            adjacent(group)
              .map((x) => row(nodes.get(x.id), x.sub, "relation"))
              .join("");
      }
    } else if (tab === "fields") {
      list.innerHTML = n.fields.map((f) => `<div class="field">${esc(f)}</div>`).join("");
    } else if (tab === "imports") {
      const localFiles = (n.fileImports || []).filter((id) => nodes.has(id)).map((id) => row(nodes.get(id), "仓库内文件"));
      const localPackages = n.imports.filter((id) => nodes.has(id)).map((id) => row(nodes.get(id), "仓库内导入"));
      const external = n.external.map((x) => `<div class="field">${esc(x)}</div>`);
      list.innerHTML = [...localFiles, ...localPackages].join("") + external.join("");
    } else if (tab === "files") {
      list.innerHTML = n.children.map((c) => row(c, "", "browse")).join("");
    } else {
      const renderList = (items) =>
        items.map((m) => row(m, labels[m.kind] + " · " + m.file.name + " L" + m.line)).join("");
      list.innerHTML =
        tab === "methods"
          ? renderList(n.methods)
          : [n.structs, n.funcs]
              .map((group, i) =>
                group.length ? title(i ? "函数与方法" : "结构体、接口与类型") + renderList(group) : "",
              )
              .join("");
    }
    if (!list.innerHTML)
      list.innerHTML = `<p class="empty">${tab === "related" ? "未解析到仓库内的静态关联" : "此处没有可显示的条目"}</p>`;
    const filter = $("#filter");
    filter.oninput = () => {
      const query = filter.value.trim().toLowerCase();
      for (const child of list.children) {
        child.hidden =
          !!query &&
          (child.classList.contains("row-label") || !child.textContent.toLowerCase().includes(query));
      }
    };
    $(".tabs .filter").hidden = tab === "source";
    $(".tabs .filter").onclick = () => {
      filter.hidden = !filter.hidden;
      if (filter.hidden) {
        filter.value = "";
        filter.oninput();
      } else filter.focus();
    };
    filter.onkeydown = (e) => {
      if (e.key === "Escape") {e.preventDefault(); $(".tabs .filter").click();}
    };
    if (tab === "source") sourceObserver.observe($("#source-wrap"));
    updateMarks();
    panel.scrollTop = 0;
  }
  function openDialog(title, body, foot = "", cls = "") {
    hideTip();
    if(dialog.contains($("#toast"))) overlayApp.append($("#toast"));
    dialog.className = cls;
    dialog.innerHTML = `<div class="modal-head"><h3 id="dialog-title">${title}</h3><button class="square" data-act="close" title="关闭" aria-label="关闭">${icon("close", 19)}</button></div><div class="modal-content">${body}</div>${foot ? `<div class="modal-foot">${foot}</div>` : ""}`;
    if (!dialog.open) dialog.showModal();
    $(".modal-content").scrollTop = 0;
    updateMarks();
  }
  function search() {
    openDialog(
      "搜索代码",
      `<label class="searchbox">${icon("search", 18)}<input autocomplete="off" id="query" placeholder="搜索路径、符号、节点 ID 或路由键"></label><div id="hits"></div>`,
      "",
      "search-dialog",
    );
    const q = $("#query");
    function results() {
      const data = searchNodes(nodes, pkgs, q.value);
      $("#hits").innerHTML =
        `<div class="row-label">${data.length > 80 ? "前 80 项 / " : ""}${data.length} 个结果</div>` +
        data
          .slice(0, 80)
          .map((n) => row(n, labels[n.kind] + " · " + n.location, "find"))
          .join("");
      updateMarks();
    }
    q.oninput = results;
    q.onkeydown = (e) => {
      if (e.key === "Enter" && !e.isComposing) {
        e.preventDefault();
        $("#hits .jump")?.click();
      }
    };
    results();
    q.focus();
  }
  let generating = null;
  function draftRequest(targets) {
    if(generating){notify("正在起草注释，完成后可在注释库审批");return}
    const ids=targets.filter(id=>!pending.has(id));
    if(!ids.length){library();notify("已有待审批草稿");return}
    if(ids.length>8){
      openDialog("批量起草注释",`<p>有 ${ids.length} 个目标需要起草。每次最多可选择 8 个，请先调整范围。</p>`,
        '<button class="primary" data-act="scope">调整范围</button>');
      return;
    }
    openDialog("起草节点注释",`<p>将向当前模型发送以下节点的路径、签名、结构和源码注释等信息。批准后才可随选中的节点附带到提示词中。</p>
      <div class="draft-list">${ids.map(id=>{const n=nodes.get(id);return `<div class="modal-node">${esc(n.full)}<small>${esc(n.location)}</small></div>`}).join("")}</div><p role="alert" id="draft-state"></p>`,
      `<button data-act="close" class="outline">取消</button><button class="primary" id="generate">${icon("spark")}生成草稿</button>`);
    const send=$("#generate"), status=$("#draft-state");
    send.onclick=async()=>{
      if(generating || signal.aborted)return;
      generating=ids;
      send.disabled=true;
      send.textContent="正在起草…";
      $(".modal-foot .outline").textContent="稍后审批";
      try{
        const result=await api.draft(ids);
        if(signal.aborted)return;
        const ready=ids.filter(id=>nodes.has(id)&&!pending.has(id)&&typeof result?.[id]==="string"&&result[id].trim());
        if(!ready.length)throw new Error("模型未返回可用的节点注释");
        for(const id of ready) pending.set(id,result[id].trim());
        saveAnnotations();
        showTargets();
        showPanel();
        if(view==="map")drawMap();
        if(dialog.open && send.isConnected){
          if(targets.length===1)edit(nodes.get(ready[0]),true);
          else library();
        }
        if(ready.length<ids.length)notify(`返回 ${ready.length} / ${ids.length} 条草稿，可为其余节点再次起草`);
        else if(!dialog.open||!$("#note"))notify(`${ready.length} 条草稿已存入注释库`);
      }catch(err){
        if(signal.aborted)return;
        const message=err?.message||"起草失败，请重试";
        if(dialog.open&&send.isConnected){
          status.textContent=message;
          send.disabled=false;
          send.textContent="重试";
          $(".modal-foot .outline").textContent="取消";
        }else notify(message);
      }finally{ generating=null; }
    };
  }
  function edit(n, ai = false) {
    if(ai&&!pending.has(n.id)){draftRequest([n.id]);return}
    const text = ai ? pending.get(n.id) : (notes.get(n.id) ?? n.description ?? "");
    openDialog(
      ai ? icon("spark", 18) + " 审批 Agent 草稿" : "编辑节点注释",
      `<div class="modal-node">${esc(n.full)}<small>${esc(n.location)}</small></div>
    ${ai ? `<p>检查模型草稿并按需修改。批准后会替换此节点的已确认注释。</p>${notes.has(n.id) ? `<p class="existing">当前注释　${esc(notes.get(n.id))}</p>` : ""}` : "<p>保存在本浏览器，生成提示词时可附带。原始代码不会被改写。</p>"}
    <textarea id="note" rows="6" placeholder="说明这个节点的职责或修改要求…">${esc(text)}</textarea>`,
      `${ai ? `<button class="danger" ${action("reject", n)}>驳回</button>` : notes.has(n.id) ? `<button class="danger" ${action("dropNote", n)}>移除我的注释</button>` : ""}<span class="spacer"></span><button class="outline" data-act="close">${ai ? "稍后审批" : "取消"}</button><button class="primary" ${action(ai ? "approve" : "save", n)}>${icon("check")}${ai ? "批准并保存" : "保存注释"}</button>`,
    );
    const field = $("#note");
    field.focus();
    if (ai)
      field.oninput = () => {
        pending.set(n.id, field.value);
        saveAnnotations();
      };
  }
  function library() {
    const group = (name, map, act) =>
      map.size
        ? `<div class="row-label">${name} · ${map.size}</div>` +
          [...map]
            .map(([id, t]) => {
              const n = nodes.get(id);
              return `<div class="library-row"><button ${action("find", n)}>${esc(n.full)}<small>${esc(n.path)}</small><p>${esc(t)}</p></button><button class="outline" ${action(act, n)}>${act === "draft" ? "审批" : "编辑"}</button></div>`;
            })
            .join("")
        : "";
    openDialog(
      "注释库",
      group("待审批", pending, "draft") + group("已确认", notes, "edit") ||
        `<p>还没有保存的注释。可在节点详情中添加注释，或让 Agent 起草后审批。</p>`,
      `<button class="outline" data-act="batch">${icon("spark")}为${selection.size ? "选中范围" : "当前节点"}起草</button><span class="spacer"></span><button class="primary" ${action("edit", current)}>${icon("edit")}编辑当前节点</button>`,
    );
  }
  function describe(n) {
    const item = selection.get(n.id);
    openDialog(
      "描述如何修改",
      `<div class="modal-node">${esc(n.full)}<small>${esc(n.location)}</small></div>
      <p>说明希望这个节点如何修改。保存后会加入“允许修改”范围，并作为单项要求进入提示词。</p>
      <textarea id="request-note" rows="5" placeholder="例如：保留现有签名，只补充错误处理…">${esc(item?.note || "")}</textarea>`,
      `<button class="outline" data-act="close">取消</button><span class="spacer"></span><button class="primary" data-act="saveRequest" data-id="${esc(n.id)}">${icon("check")}保存修改要求</button>`,
    );
    setTimeout(() => $("#request-note")?.focus(), 0);
  }
  function scope(focus) {
    const unavailable = missing.size ? `<div class="warning-list"><b>以下目标在当前快照中失效，暂不加入提示词</b>
      ${[...missing].map(([id, item])=>`<div class="library-row"><span>${esc(id)}<p>${esc(item.note)}</p></span>
      <button class="outline" data-act="forget" data-id="${esc(id)}">移除</button></div>`).join("")}</div>` : "";
    const entries = [...selection].map(([id, item]) => {
      const n = nodes.get(id);
      return `<article class="scope-item" data-scope="${esc(id)}"><div><button class="scope-name" ${action("find", n)}>${icon(symIcon(n))}${esc(n.full)}</button><select aria-label="${esc(n.name)} 的用途"><option value="edit">允许修改</option><option value="ref" ${item.role === "ref" ? "selected" : ""}>仅供参考</option></select>${iconButton("removeScope", n, "close", "移除")}</div><small>${esc(n.location)}</small><input placeholder="给这个目标单独提要求（可选）" value="${esc(item.note)}"></article>`;
    });
    openDialog(
      "设置修改范围",
      (unavailable + entries.join("")) || "<p>尚未选中节点。点击图块的 ＋ 或拖动框选，也可以从搜索结果中添加。</p>",
      `<button class="outline" data-act="search">${icon("search")}查找目标</button><span class="spacer"></span><button class="primary" data-act="close">完成</button>`,
    );
    for (const el of dialog.querySelectorAll("[data-scope]")) {
      const id = el.dataset.scope;
      el.oninput = () => {
        selection.set(id, { note: el.querySelector("input").value, role: el.querySelector("select").value });
        persist();showTargets();
      };
      if (id === focus?.id) el.querySelector("input").focus();
    }
  }
  function buildPrompt() {
    const lines = [request.value.trim() || "请根据以下范围分析需要修改的代码，并先说明建议。"];
    for (const role of ["edit", "ref"]) {
      const matches = [...selection].filter(([, s]) => s.role === role);
      if (!matches.length) continue;
      lines.push("", role === "edit" ? "## 希望修改的范围" : "## 仅供参考，请勿修改");
      for (const [id, s] of matches) {
        const n = nodes.get(id);
        lines.push(`- ${labels[n.kind]} ${n.full}（${n.location}）`);
        if (s.note.trim()) lines.push("  单项要求：" + s.note.trim());
        if (include && notes.has(id)) lines.push("  已确认注释：" + notes.get(id));
      }
    }
    if (selection.size)
      lines.push(
        "",
        "请根据当前工作区核对符号和位置。" +
          ([...selection.values()].some((v) => v.role === "edit")
            ? "如需修改范围外的代码，请先说明原因并征得确认。"
            : "当前范围只供分析，请勿修改代码。"),
      );
    return lines.join("\n");
  }
  function preview() {
    openDialog(
      "提示词预览",
      `${missing.size ? `<p role="alert" class="invalid">${missing.size} 个目标已失效，未加入提示词。请核对修改范围。</p>` : ""}<p>${selection.size} 个目标 · 可直接编辑本次提示词。复制后粘贴到会话输入框，发送前可继续修改。</p><textarea id="prompt" rows="14">${esc(buildPrompt())}</textarea>`,
      `<button class="outline" data-act="download">${icon("download")}保存 .md</button><span class="spacer"></span><button class="primary" data-act="copy">${icon("copy")}复制提示词</button>`,
      "wide",
    );
  }
  async function copy(text) {
    try{ await api.copy(text); }
    catch{
      if(signal.aborted)return;
      if(!dialog.open) openDialog("复制路径",'<textarea id="prompt" rows="3">'+esc(text)+'</textarea>');
      $("#prompt")?.select();
      return notify("无法访问剪贴板，请按 Ctrl + C 手动复制");
    }
    if(signal.aborted)return;
    if (dialog.open && dialog.querySelector('[data-act="copy"]')) {
      const b = dialog.querySelector('[data-act="copy"]');
      b.innerHTML = icon("check") + "已复制";
      clearTimeout(copyTimer); copyTimer=setTimeout(() => (b.innerHTML = icon("copy") + "复制提示词"), 1700);
    } else notify("已复制");
  }
  function download(text, name) {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([text], { type: name.endsWith(".json")?"application/json":"text/markdown;charset=utf-8" }));
    a.download = name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 4000);
  }

  function about() {
    openDialog(
      "工作区快照",
      `<div class="modal-node">${esc(name)}<small>${esc(snapshot.workspace)}</small></div>
       <div class="modal-node">${pkgs.length} 个包 · ${files.length} 个文件 · ${fmt(symbols.length)} 个符号<small>${snapshot.backend==="cgr"?"CodeGraph":"Go AST"} · ${fmt(pkgs.reduce((s,n)=>s+n.lines,0))} 行</small></div>
       ${warnings.length?`<div class="warning-list"><b>分析提示</b>${warnings.map(t=>`<p>${esc(t)}</p>`).join("")}</div>`:""}
       <p>关系图显示工作区内解析出的静态依赖。标记为「路由」的关系由 SDK 字符串参数推断，动态分派可能缺失。修改文件或新项目可点击顶部「分析」，非 Go 工作区会自动调用 cgr 建立或同步 CodeGraph 索引。</p>
       <p>源码预览按当前快照中的文件范围读取工作区内容。已确认注释和草稿保存在本浏览器的当前工作区，需求和选中范围按会话分别保存。导出数据仅包含分析快照。</p>`,
      '<button class="outline" data-act="export">' +
        icon("download") +
        '导出 AST 数据</button><span class="spacer"></span><button data-act="close" class="primary">完成</button>',
    );
  }
  function help() {
    openDialog(
      "操作指南",
      `<div class="guide">
  <b>探索代码</b><p>单击选中节点，在右栏「代码详情」查看，或点击图下的「详情」放大阅读。双击进入下一层。叶节点可直接查看关系图。点击上方路径返回，也可按 Ctrl K 搜索名称、路径或符号。</p>
  <b>分析工作区</b><p>点击顶部「分析」重新分析项目；非 Go 工作区会自动调用随包 cgr 建立或同步 CodeGraph 索引。</p>
  <b>悬停查看</b><p>移入包或文件即显示符号列表，超过 ${hoverSymbolLimit} 个时仅显示数量。移入符号可看源码片段。将鼠标移到浮窗内可滚动阅读，按 Esc 收起。顶部「悬停查看」可随时开关。</p>
  <b>阅读热力图</b><p>图块面积按代码行数分配，给小节点保留了最小面积。颜色由浅到深代表数值从少到多，右下角可切换指标；空间充足时图块会显示节点注释。</p>
  <b>圈选目标</b><p>点击图块上的 ＋、按住 Shift 单击，或在图中拖拽框选；已选节点再次被框选会取消。图块右上角的铅笔按钮可直接描述如何修改。按 M 切换多选模式，按 F 放大地图。</p>
  <b>保存注释</b><p>点击铅笔填写注释，或让 Agent 根据节点信息起草。可在注释库一次为 8 个节点起草，随后编辑、驳回或批准。只有已确认的注释会参与生成。</p>
  <b>生成提示词</b><p>输入需求后按 Ctrl Enter 预览，在复制或保存前仍可编辑。</p></div>`,
      '<button class="outline" data-act="about">快照说明</button><span class="spacer"></span><button class="primary" data-act="close">知道了</button>',
    );
  }
  function zoom() {
    expanded = !expanded;
    app.classList.toggle("fullscreen", expanded);
    $("#expand").innerHTML = icon(expanded ? "shrink" : "expand", 17);
    $("#expand").title = expanded ? "退出放大 (Esc)" : "放大地图 (F)";
    $("#expand").setAttribute("aria-label", $("#expand").title);
  }
  const actions = {
    about,
    help,
    back,
    library,
    scope,
    search,
    preview,
    edit: (n) => edit(n),
    drill,
    fullscreen: zoom,
    detail: () => {
      hideTip();
      reader.append(panel);
      reader.showModal();
    },
    home: () => goTo(null),
    prev:()=>{page=Math.max(0,page-1); drawMap();canvas.scrollTop=0;},
    next:()=>{page++;drawMap();canvas.scrollTop=0;},
    close: () => dialog.close(),
    position: (n) => locate(n),
    locate: (n) => locate(n),
    browse: (n) => (visibleKids(n).length ? goTo(n) : locate(n)),
    relation: (n) => locate(n, true),
    find: (n) => {
      dialog.close();
      locate(n);
    },
    select: () => {
      multi = !multi;
      updateTitle();
    },
    graph: () => {
      if (view === "graph") return;
      remember();
      view = "graph";
      render();
    },
    map: () => {
      if (view === "map") return;
      remember();
      view = "map";
      render();
    },
    add: (n,b) => toggle(n, !!b.closest(".tile")),
    remove: (n) => toggle(n),
    removeScope: (n) => {
      toggle(n);
      scope();
    },
    tab: (_, b) => {
      tab = b.dataset.tab;
      showPanel();
    },
    clear: () => {
      selection.clear();
      missing.clear();
      changed();
    },
    forget: (_, b) => {
      missing.delete(b.dataset.id);
      changed();
      scope();
    },
    include: () => {
      include = !include;
      changed();
    },
    draft: (n) => edit(n, true),
    describe: (n) => describe(n),
    saveRequest: (n) => {
      const text = ($("#request-note")?.value || "").trim();
      selection.set(n.id, { role: "edit", note: text });
      dialog.close();
      persist();
      showTargets();
      updateMarks();
      if (view === "graph") drawGraph();
      notify(text ? "已保存修改要求" : "已加入范围");
    },
    hoverToggle: () => {
      hoverPreview = !hoverPreview;
      saveHover();
      if (!hoverPreview) hideTip();
      updateHoverButton();
      notify(hoverPreview ? "悬停查看已开启" : "悬停查看已关闭");
    },
    batch: () => draftRequest(selection.size?[...selection.keys()]:[current.id]),
    export: () => download(JSON.stringify(snapshot, null, 2), "code-context.json"),
    refresh:()=>api.refresh(),
    copyPath: (n) => copy(n.location),
    copy: () => copy($("#prompt").value),
    download: () => download($("#prompt").value, "code-context.md"),
  };
  for (const op of ["approve", "save", "reject", "dropNote"])
    actions[op] = (n) => {
      const text = $("#note").value.trim();
      if (op === "approve" || op === "save") {
        if (!text) {
          $("#note").focus();
          $("#note").placeholder = "请先填写注释";
          return;
        }
        notes.set(n.id, text);
      }
      if (op === "approve" || op === "reject") pending.delete(n.id);
      if (op === "dropNote") notes.delete(n.id);
      dialog.close();
      saveAnnotations();
      render();
      notify(
        { approve: "草稿已批准", reject: "草稿已驳回", save: "注释已保存", dropNote: "个人注释已移除" }[op],
      );
    };
  function handleAction(b) {
    const act = b.dataset.act;
    if (act === "add" && dialog.open) {
      toggle(nodes.get(b.dataset.id));
      return;
    }
    actions[act]?.(nodes.get(b.dataset.id), b);
  }
  // The three surfaces live in different shadow trees. Delegate on each
  // surface, including the dialog after it has been moved outside the map.
  for (const surface of [app, panel, dialog]) {
    on(surface, "click", (e) => {
      const b = e.target.closest("[data-act]");
      if (!b || !surface.contains(b)) return;
      if (surface === panel && reader.open &&
          ["position", "locate", "relation", "drill", "browse", "refresh"].includes(b.dataset.act)) reader.close();
      handleAction(b);
    });
  }
  on(reader.querySelector("button"), "click", () => reader.close());
  on(reader, "close", () => {
    if (reader.contains($("#toast"))) overlayApp.append($("#toast"));
    if (!reader.open) api.panel.restore();
  });
  let drag = null,
    suppressUntil = 0;
  function point(e) {
    const box = stage.getBoundingClientRect();
    return [
      Math.max(0, Math.min(box.width, e.clientX - box.left)),
      Math.max(0, Math.min(box.height, e.clientY - box.top)),
    ];
  }
  on(canvas,"pointerdown", (e) => {
    if (view !== "map" || e.button !== 0 || e.target.closest("button") || e.pointerType === "touch") return;
    if (!e.target.closest(".tiles")) return;
    drag = { start: point(e), active: false, initial: new Set(selection.keys()) };
  });
  on(canvas,"pointermove", (e) => {
    if (!drag) return;
    const [x, y] = point(e),
      [ox, oy] = drag.start;
    if (!drag.active && Math.hypot(x - ox, y - oy) < 6) return;
    if (!drag.active) {
      canvas.setPointerCapture(e.pointerId);
      hideTip();
      drag.active = true;
    }
    const lasso = $("#lasso");
    lasso.hidden = false;
    Object.assign(lasso.style, {
      left: Math.min(x, ox) + "px",
      top: Math.min(y, oy) + "px",
      width: Math.abs(x - ox) + "px",
      height: Math.abs(y - oy) + "px",
    });
    const r = lasso.getBoundingClientRect();
    for (const el of canvas.querySelectorAll(".tile")) {
      const b = el.getBoundingClientRect();
      el.classList.toggle(
        "marking",
        r.left < b.right && r.right > b.left && r.top < b.bottom && r.bottom > b.top,
      );
    }
  });
  function stopDrag(e) {
    if (drag?.active) {
      suppressUntil = performance.now() + 180;
      for (const el of canvas.querySelectorAll(".marking")) {
        const id = el.dataset.node;
        el.classList.remove("marking");
        if (e.type !== "pointerup") continue;
        // Lasso toggles: a second pass over selected tiles removes them.
        if (drag.initial.has(id)) selection.delete(id);
        else selection.set(id, { role: "edit", note: "" });
      }
      $("#lasso").hidden = true;
      changed();
    }
    drag = null;
  }
  on(window,"pointerup", stopDrag);
  on(window,"pointercancel", stopDrag);
  function selectTile(e, tile) {
    const n = nodes.get(tile.dataset.node);
    if (multi || e.shiftKey || e.ctrlKey || e.metaKey) toggle(n, true);
    else inspect(n);
  }
  on(canvas,"click", (e) => {
    if (view !== "map" || e.target.closest("button") || performance.now() < suppressUntil) return;
    const tile = e.target.closest(".tile");
    if (tile) selectTile(e, tile);
  });
  on(canvas,"dblclick", (e) => {
    if (view !== "map" || e.target.closest("button") || multi) return;
    const tile = e.target.closest(".tile");
    if (tile) drill(nodes.get(tile.dataset.node));
  });
  const hoverSymbolLimit = 200;
  const hoverSourceLines = 16;
  const tip = $("#tooltip");
  let hoverTarget = null, hoverSeq = 0;
  function hideTip() {
    hoverTarget = null;
    hoverSeq++;
    tip.hidden = true;
  }
  function positionHover(el, pointerX) {
    const box = el.getBoundingClientRect(), pad = 8, gap = 6;
    const right = innerWidth - box.right - pad - gap, left = box.left - pad - gap;
    // For a tile spanning most of the window, keep the card off the pointer.
    const wide = Math.max(right, left) < 240;
    const onRight = wide ? pointerX < innerWidth / 2 : right >= 340 || right >= left;
    const space = wide ? Math.max(pointerX, innerWidth - pointerX) - pad - 16
                       : onRight ? right : left;
    const width = Math.min(340, space);
    tip.dataset.side = onRight ? "right" : "left";
    tip.style.width = width + "px";
    tip.style.left = (onRight ? Math.min(box.right + gap, innerWidth - pad - width)
                              : Math.max(pad, box.left - gap - width)) + "px";
    const top = box.top + (box.height - tip.offsetHeight) / 2;
    tip.style.top = Math.max(pad, Math.min(innerHeight - pad - tip.offsetHeight, top)) + "px";
  }
  function showHover(el, n, pointerX) {
    const seq = ++hoverSeq;
    hoverTarget = el;
    const note = notes.get(n.id) || n.description || "",
      isContainer = n.kind === "package" || n.kind === "file";
    const meta = `${labels[n.kind]} · ${fmt(n.lines)} 行${n.line ? "" : " · " + fmt(n.units) + " 符号"} · ${n.links} 关联`;
    tip.innerHTML = `<div class="tip-head"><b>${esc(n.full)}</b></div><small>${esc(n.location)}</small><div class="tip-meta">${esc(meta)}</div>${note ? `<p class="tip-note">${esc(note)}</p>` : ""}<div class="tip-body"></div>`;
    tip.hidden = false;
    const body = tip.querySelector(".tip-body");
    if (isContainer) {
      const list = n.all || [];
      if (!list.length) body.innerHTML = `<p class="tip-empty">没有可展示的符号</p>`;
      else if (list.length > hoverSymbolLimit)
        body.innerHTML = `<p class="tip-empty">共 ${list.length} 个符号，数量较多，不展开列表</p>`;
      else
        body.innerHTML = `<div class="tip-symbols">${list
          .map(
            (m) =>
              `<div class="tip-sym" title="${esc(m.location)}"><span class="tip-sym-icon">${icon(symIcon(m), 13)}</span><span class="tip-sym-name">${esc(m.full)}</span><small>${esc(labels[m.kind])}${m.line ? ` · L${m.line}` : ""}</small></div>`,
          )
          .join("")}</div>`;
      positionHover(el, pointerX);
      return;
    }
    body.innerHTML = `<p class="tip-empty">正在读取源码…</p>`;
    positionHover(el, pointerX);
    getSource(n, hoverSourceLines)
      .then((result) => {
        if (seq !== hoverSeq || !hoverPreview || !el.isConnected) return;
        const more = n.end && result.end < n.end;
        body.innerHTML = `${renderSource(result, true)}${more ? `<p class="tip-more">已显示前 ${result.end - result.start + 1} 行 · 单击节点在右侧查看源码</p>` : ""}`;
        positionHover(el, pointerX);
      })
      .catch((err) => {
        if (seq !== hoverSeq || !hoverPreview) return;
        body.innerHTML = `<p class="tip-empty">${esc(err?.message || "源码读取失败")}</p>`;
        positionHover(el, pointerX);
      });
  }
  on(canvas, "pointerover", (e) => {
    if (!hoverPreview || drag || dialog.open || reader.open || e.pointerType === "touch") return;
    const el = e.target.closest(".tile");
    if (el === hoverTarget) return;
    if (!el || e.target.closest("button")) return hideTip();
    const n = nodes.get(el.dataset.node);
    if (n) showHover(el, n, e.clientX);
  });
  on(canvas, "pointerleave", e => {
    if (!tip.contains(e.relatedTarget)) hideTip();
  });
  on(tip, "pointerleave", e => {
    if (!hoverTarget?.contains(e.relatedTarget)) hideTip();
  });
  on(window, "blur", hideTip);
  // After a drill-down the focused tile may have been replaced. Escape must
  // still work when the pointer is reading the card outside the map.
  window.addEventListener("keydown", e => {
    if (e.key !== "Escape" || tip.hidden || e.isComposing) return;
    e.preventDefault();
    e.stopPropagation();
    hideTip();
  }, {capture: true, signal});
  on(canvas,"pointerdown", hideTip);
  on(canvas,"scroll", hideTip);
  $("#metric").onchange = (e) => {
    metric = e.target.value;
    drawMap();
  };
  on(rootEl,"keydown", (e) => {
    if(!app.contains(e.target))return;
    e.stopPropagation();
    if (dialog.open || e.isComposing || e.defaultPrevented||!current) return;
    if (e.key === "Escape" && expanded) {
      e.preventDefault();zoom();
      return;
    }
    if (e.ctrlKey || e.metaKey) {
      if (e.key.toLowerCase() === "k") {
        e.preventDefault();
        search();
      }
      if (e.key === "Enter") {
        e.preventDefault();
        preview();
      }
      return;
    }
    if (e.target.matches("textarea,select,input")) return;
    if (e.key.toLowerCase() === "m" && view === "map") actions.select();
    if (e.key.toLowerCase() === "f") zoom();
    if (e.key === "Escape" && multi){e.preventDefault();actions.select();}
    if (e.target.matches(".tile")) {
      if (e.key === "Enter") {
        e.preventDefault();
        drill(nodes.get(e.target.dataset.node));
      }
      if (e.key === " ") {
        e.preventDefault();
        toggle(nodes.get(e.target.dataset.node), true);
      }
    }
  });
  on(dialog,"close",()=>{if(dialog.contains($("#toast")))overlayApp.append($("#toast"))});
  for (const modal of [reader, dialog]) on(modal,"click", (e) => {
    if (e.target !== modal) return;
    const b = modal.getBoundingClientRect();
    if (e.clientX < b.left || e.clientX > b.right || e.clientY < b.top || e.clientY > b.bottom)
      modal.close();
  });
  if(current){
    api.panel.mount(panel);
    render();
  }
  else {
    app.classList.add("empty-map");
    $(".searchbar").disabled=true;
    $(".note-library").disabled=true;
    $("main").innerHTML=`<div class="empty-workspace">${icon("repo",36)}<h3>工作区中暂无可展示的代码</h3><p>${esc(snapshot.workspace)}</p>
    <p>${esc(warnings[0]||"请确认工作区包含可解析的源文件，或点击「分析」调用 cgr 检查项目。")}</p>
    <div><button class="outline" data-act="about">分析详情</button><button class="primary" data-act="refresh">${icon("refresh")}分析项目</button></div></div>`;
  }
  let paintFrame = 0;
  const observer = new ResizeObserver(() => {
    if(signal.aborted)return;
    syncWidth();
    if(!current)return;
    hideTip();
    cancelAnimationFrame(paintFrame);
    paintFrame = requestAnimationFrame(() => {
      if(!signal.aborted) paint();
    });
  });
  if(current) observer.observe(stage);
  app.focus({preventScroll:true});
  function dispose(){
    controller.abort();
    observer.disconnect();
    sourceObserver.disconnect();
    cancelAnimationFrame(paintFrame);
    if(dialog.open)dialog.close();
    hideTip();
    clearTimeout(toastTimer);
    clearTimeout(copyTimer);
    if(reader.open)reader.close();
    api.panel.unmount(panel);
    overlayHost.remove();
  }
  return {dispose, position: () => ({root: root?.id, current: current?.id, view, tab, metric, page})};
}
