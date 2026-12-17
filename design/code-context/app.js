(() => {
  "use strict";
  const $ = (s) => document.querySelector(s);
  const { nodes, pkgs, files, symbols, labels, draft, types } = createCodeMap(CODE_DATA);
  const stage = $("#stage"),
    canvas = $("#canvas"),
    panel = $("#inspector"),
    dialog = $("#dialog"),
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
  let toastTimer;
  function notify(message) {
    const t = $("#toast");
    clearTimeout(toastTimer);
    t.hidden = false;
    t.textContent = message;
    toastTimer = setTimeout(() => (t.hidden = true), 2400);
  }
  const key = "liteharness.code-context.prototype.v1";
  let saved = {};
  try {
    saved = JSON.parse(localStorage.getItem(key)) || {};
  } catch {}
  const restore = (p) => new Map((saved[p] || []).filter(([id]) => nodes.has(id)));
  const notes = restore("notes"),
    pending = restore("pending"),
    selection = restore("selection");
  let include = saved.include !== false;
  request.value = saved.request || "";
  let storageWarned = false;
  function persist() {
    try {
      localStorage.setItem(
        key,
        JSON.stringify({
          notes: [...notes],
          pending: [...pending],
          selection: [...selection],
          include,
          request: request.value,
        }),
      );
    } catch {
      if (!storageWarned) {
        notify("本地存储不可用，内容仅保留在当前页面");
        storageWarned = true;
      }
    }
  }
  request.addEventListener("input", persist);
  let current = nodes.get("plugins/prompter") || pkgs[0],
    root = null,
    view = "map",
    tab = "",
    multi = false,
    expanded = false;
  let history = [],
    metric = "symbols";
  const isNarrow = () => innerWidth <= 820;
  function presentPanel(open = true) {
    document.body.classList.toggle("detail-open", open && isNarrow() && !expanded);
    if (open && isNarrow()) panel.scrollTop = 0;
  }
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
    history.push({ root, current, view, tab });
    if (history.length > 80) history.shift();
  }
  function back() {
    if (history.length) {
      ({ root, current, view, tab } = history.pop());
      render();
    } else if (root || view === "graph") goTo(null);
  }
  function goTo(n) {
    presentPanel(false);
    remember();
    root = n;
    view = "map";
    current = n || nodes.get("plugins/prompter") || pkgs[0];
    tab = "";
    render();
  }
  function locate(n, asGraph = false) {
    remember();
    current = n;
    root = n.parent;
    view = asGraph ? "graph" : "map";
    tab = "";
    render();
    presentPanel(false);
    requestAnimationFrame(() =>
      canvas.querySelector(".tile.inspected")?.scrollIntoView({ block: "nearest", inline: "nearest" }),
    );
  }
  function inspect(n) {
    if (!n) return;
    current = n;
    tab = "";
    if (view === "graph") root = current.parent;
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
    if (focus && view === "map") inspect(n);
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
    for (const el of document.querySelectorAll("[data-check]")) {
      const id = el.dataset.check,
        selected = selection.has(id);
      el.classList.toggle("picked", selected);
      const title = selected ? "移出范围" : "加入范围";
      el.setAttribute("aria-pressed", String(selected));
      el.setAttribute("aria-label", title + " · " + nodes.get(id).name);
      el.title = title;
      el.innerHTML =
        icon(selected ? "check" : "plus", el.classList.contains("big-add") ? 16 : 14) +
        (el.classList.contains("big-add") ? (selected ? "已加入" : "加入范围") : "");
    }
    for (const el of canvas.querySelectorAll(".tile")) {
      el.classList.toggle("inspected", el.dataset.node === current.id);
      el.classList.toggle("picked", selection.has(el.dataset.node));
      el.classList.toggle("holding", hasSelectedChild(nodes.get(el.dataset.node)));
    }
  }
  function hasSelectedChild(n) {
    if (n.kind !== "package" && n.kind !== "file" && !types(n)) return false;
    return [...selection.keys()].some((id) => {
      const child = nodes.get(id);
      return child !== n && (child.pkg === n || child.file === n || child.receiver === n);
    });
  }
  function showTargets() {
    $("#pending").hidden = !pending.size;
    $("#pending").textContent = pending.size;
    $("#num").textContent = selection.size;
    $("#clear").hidden = !selection.size;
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
  function updateTitle() {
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
    $("#mobile-detail").textContent = current.name + " · 详情";
    for (const name of ["map", "graph"])
      document.querySelector(`[data-act="${name}"]`).setAttribute("aria-pressed", String(view === name));
    $("#multi").setAttribute("aria-pressed", String(multi));
    $("#multi").hidden = view === "graph";
    $("#measure").hidden = view === "graph";
    $("#tips").innerHTML =
      view === "map"
        ? icon(multi ? "select" : "cursor", 14) +
          (multi ? "多选中 · 单击增减目标，拖动框选" : "单击查看 · 双击展开 · 拖拽框选")
        : icon("network", 15) + "点选节点继续追踪 · 路由为静态推断";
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
    const total = items.reduce((a, n) => a + n.lines, 0);
    const scale = width * height;
    const floor = root?.line || root?.kind === "file" ? 0.52 : 0.3;
    const queue = items
      .map((n) => ({ n, area: scale * (((1 - floor) * n.lines) / (total || 1) + floor / items.length) }))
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
  const heat = [
    "#1b5a5a",
    "#1e666b",
    "#22677f",
    "#28578a",
    "#364f94",
    "#4c4699",
    "#6346af",
    "#784bc1",
    "#9055d4",
  ];
  function intensity(n) {
    return metric === "lines" ? n.lines : metric === "links" || n.line ? n.links : n.units;
  }
  function paint() {
    if (view === "graph") drawGraph();
    else drawMap();
  }
  function drawMap() {
    const items = visibleKids(root);
    const W = stage.clientWidth,
      H = stage.clientHeight;
    if (!W || !H) return;
    const side = Math.max(H, Math.ceil((items.length * (root ? 14500 : 7800)) / W));
    canvas.className = "map";
    $("#metric").options[0].disabled = !!root?.line || root?.kind === "file";
    $("#metric").value = $("#metric").options[0].disabled && metric === "symbols" ? "links" : metric;
    const values = [...new Set(items.map(intensity))].sort((a, b) => a - b);
    canvas.innerHTML =
      `<div class="tiles" style="height:${side}px">` +
      layout(items, W, side)
        .map(({ n, x, y, w, h }) => {
          const val = intensity(n),
            rank = values.indexOf(val) / Math.max(1, values.length - 1);
          const tone = heat[Math.round(rank * (heat.length - 1))];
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
          return `<div data-node="${esc(n.id)}" role="button" tabindex="0" aria-label="${esc(labels[n.kind] + " " + n.name)}" class="tile ${w < 130 || h < 85 ? "small" : ""} ${h < 61 ? "mini" : ""}" style="--color:${tone};--size:${size}px;left:${(x / W) * 100}%;top:${y}px;width:calc(${(w / W) * 100}% - 4px);height:${h - 4}px">
      <div class="corner">${holding ? icon(pending.has(n.id) ? "spark" : "note", 13) : ""}<button data-check="${esc(n.id)}" ${action("add", n)}></button></div>
      <div class="tiletext"><b class="${h >= 70 ? "wrap" : ""} ${h >= 100 ? "tall" : ""}">${esc(n.name)
        .replace(/([_\-.])/g, "$1<wbr>")
        .replace(/([a-z])([A-Z])/g, "$1<wbr>$2")}</b>${sub && h > 65 ? `<small>${sub}</small>` : ""}</div>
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
          sub: relationText(r) + (n.pkg !== current.pkg && n.line ? " · " + n.pkg.name : ""),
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
    return `<div class="row"> <button class="jump" ${action(act, n)} title="${esc(n.full + " · " + n.location)}"><span class="badge ${n.kind}">${n.kind === "file" ? "Go" : icon(symIcon(n), 15)}</span><span class="row-name">${esc(n.name)}${sub ? `<small>${esc(sub)}</small>` : ""}</span>${sub ? "" : `<span class="linecount">${fmt(n.lines)} 行</span>`}</button><button class="row-add" data-check="${esc(n.id)}" ${action("add", n)}></button></div>`;
  }
  function showPanel() {
    const n = current,
      folder = n.kind === "package",
      file = n.kind === "file",
      group = folder || file;
    const sections = [];
    if (folder) sections.push(["files", "文件", n.children.length]);
    if (group) sections.push(["symbols", "符号", n.units]);
    if (n.fields?.length)
      sections.push(["fields", n.kind === "interface" ? "定义" : "字段", n.fields.length]);
    if (n.methods.length) sections.push(["methods", "方法", n.methods.length]);
    sections.push(["related", "关联", n.links]);
    if (file) sections.push(["imports", "导入", n.imports.length + n.external.length]);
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
    <div class="eyebrow"><span>${icon(symIcon(n), 16)}${labels[n.kind]}详情</span>${iconButton("hide", n, "close", "收起详情", "square hide-detail")}</div>
    <div class="node-heading"><h2 title="${esc(n.full)}">${esc(n.name)}</h2>${iconButton("copyPath", n, "copy", "复制路径")}</div>
    <button class="path" ${action("locate", n)} title="定位到地图">${esc(n.location)}</button>
    ${group ? `<div class="stats">${metrics.map(([v, k]) => `<span><b>${v}</b>${k}</span>`).join("")}</div>` : `<pre>${esc(n.sig || n.full)}</pre>`}
    <div class="node-actions"><button class="big-add" data-check="${esc(n.id)}" ${action("add", n)}></button>
      <button class="outline" ${action(view === "graph" ? "position" : root === n ? "relation" : "drill", n)}>${view === "graph" ? icon("map") + "地图定位" : visibleKids(n).length && root !== n ? icon("map") + "展开" + (folder ? "文件" : file ? "符号" : "方法") : icon("network") + "查看关系"}</button></div>
    </div>
    <section class="annotation"><div class="section-title"><span>${icon("note", 15)}${notes.has(n.id) ? "已确认注释" : n.doc ? "源码注释" : folder ? "包简介" : "节点注释"}</span><div><button class="ai" ${action("draft", n)}>${icon("spark", 14)}${draftReady ? "审批草稿" : "Agent 起草"}</button>${iconButton("edit", n, "edit", "编辑注释")}</div></div>
    <button class="annotation-text" ${action("edit", n)} title="${esc(text || "添加注释")}">${esc(text || "添加用途、修改注意事项或业务约束…")}</button>
    </section>
    <div class="tabs">${sections.map(([id, title, count]) => `<button class="${tab === id ? "active" : ""}" data-act="tab" data-tab="${id}">${title}<small>${count}</small></button>`).join("")}<button class="filter" title="筛选列表" aria-label="筛选列表">${icon("search", 15)}</button></div>
    <input id="filter" placeholder="筛选当前列表…" hidden>
    <div class="rows" id="details"></div>`;
    const list = $("#details");
    const title = (name) => `<div class="row-label">${name}</div>`;
    if (tab === "related") {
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
      list.innerHTML =
        n.imports
          .filter((id) => nodes.has(id))
          .map((id) => row(nodes.get(id), "仓库内导入"))
          .join("") + n.external.map((x) => `<div class="field">${esc(x)}</div>`).join("");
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
    $(".tabs .filter").onclick = () => {
      filter.hidden = !filter.hidden;
      if (filter.hidden) {
        filter.value = "";
        filter.oninput();
      } else filter.focus();
    };
    filter.onkeydown = (e) => {
      if (e.key === "Escape") $(".tabs .filter").click();
    };
    updateMarks();
    panel.scrollTop = 0;
  }
  function openDialog(title, body, foot = "", cls = "") {
    hideTip();
    dialog.className = cls;
    dialog.innerHTML = `<div class="modal-head"><h3>${title}</h3><button class="square" data-act="close" title="关闭" aria-label="关闭">${icon("close", 19)}</button></div><div class="modal-content">${body}</div>${foot ? `<div class="modal-foot">${foot}</div>` : ""}`;
    if (!dialog.open) dialog.showModal();
    updateMarks();
  }
  function search() {
    openDialog(
      "搜索代码",
      `<label class="searchbox">${icon("search", 18)}<input autocomplete="off" id="query" placeholder="输入包名、路径或符号，例如 callLLM"></label><div id="hits"></div>`,
      "",
      "search-dialog",
    );
    const q = $("#query");
    function results() {
      const words = q.value.toLowerCase().trim().split(/\s+/);
      const data = q.value.trim()
        ? [...nodes.values()]
            .filter((n) => words.every((w) => (n.path + " " + n.full).toLowerCase().includes(w)))
            .sort((a, b) => score(b) - score(a))
        : pkgs;
      function score(n) {
        const s = n.name.toLowerCase(),
          word = words.at(-1);
        return (
          Number(s === word) * 8 +
          Number(s.startsWith(word)) * 4 +
          Number(s.includes(word)) * 2 +
          Number(!n.line)
        );
      }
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
  function edit(n, ai = false) {
    if (ai && !pending.has(n.id)) {
      pending.set(n.id, draft(n));
      persist();
      showTargets();
      showPanel();
    }
    const text = ai ? pending.get(n.id) : (notes.get(n.id) ?? n.description ?? "");
    openDialog(
      ai ? icon("spark", 18) + " 审批 Agent 草稿" : "编辑节点注释",
      `<div class="modal-node">${esc(n.full)}<small>${esc(n.location)}</small></div>
    ${ai ? `<p>演示草稿由本地快照生成，未调用模型。批准后才可附在提示词中。</p>${notes.has(n.id) ? `<p class="existing">当前注释　${esc(notes.get(n.id))}</p>` : ""}` : "<p>保存在本浏览器，生成提示词时可附带。原始代码不会被改写。</p>"}
    <textarea id="note" rows="6" placeholder="说明这个节点的职责或修改要求…">${esc(text)}</textarea>`,
      `${ai ? `<button class="danger" ${action("reject", n)}>驳回</button>` : notes.has(n.id) ? `<button class="danger" ${action("dropNote", n)}>移除我的注释</button>` : ""}<span class="spacer"></span><button class="outline" data-act="close">${ai ? "稍后审批" : "取消"}</button><button class="primary" ${action(ai ? "approve" : "save", n)}>${icon("check")}${ai ? "批准并保存" : "保存注释"}</button>`,
    );
    const field = $("#note");
    field.focus();
    if (ai)
      field.oninput = () => {
        pending.set(n.id, field.value);
        persist();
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
  function scope(focus) {
    const entries = [...selection].map(([id, item]) => {
      const n = nodes.get(id);
      return `<article class="scope-item" data-scope="${esc(id)}"><div><button class="scope-name" ${action("find", n)}>${icon(symIcon(n))}${esc(n.full)}</button><select aria-label="${esc(n.name)} 的用途"><option value="edit">允许修改</option><option value="ref" ${item.role === "ref" ? "selected" : ""}>仅供参考</option></select>${iconButton("removeScope", n, "close", "移除")}</div><small>${esc(n.location)}</small><input placeholder="给这个目标单独提要求（可选）" value="${esc(item.note)}"></article>`;
    });
    openDialog(
      "设置修改范围",
      entries.join("") || "<p>尚未选中节点。点击图块的 ＋ 或拖动框选，也可以从搜索结果中添加。</p>",
      `<button class="outline" data-act="search">${icon("search")}查找目标</button><span class="spacer"></span><button class="primary" data-act="close">完成</button>`,
    );
    for (const el of dialog.querySelectorAll("[data-scope]")) {
      const id = el.dataset.scope;
      el.oninput = () => {
        selection.set(id, { note: el.querySelector("input").value, role: el.querySelector("select").value });
        changed();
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
      `<p>${selection.size} 个目标 · 可直接编辑本次提示词。复制后粘贴至 Agent，Demo 不会发送请求。</p><textarea id="prompt" rows="14">${esc(buildPrompt())}</textarea>`,
      `<button class="outline" data-act="download">${icon("download")}保存 .md</button><span class="spacer"></span><button class="primary" data-act="copy">${icon("copy")}复制提示词</button>`,
      "wide",
    );
  }
  async function copy(text) {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      const field = document.createElement("textarea");
      (dialog.open ? dialog : document.body).append(field);
      field.value = text;
      field.select();
      const ok = document.execCommand("copy");
      field.remove();
      if (!ok) {
        $("#prompt")?.select();
        return notify("请按 Ctrl + C 手动复制");
      }
    }
    if (dialog.open && dialog.querySelector('[data-act="copy"]')) {
      const b = dialog.querySelector('[data-act="copy"]');
      b.innerHTML = icon("check") + "已复制";
      setTimeout(() => (b.innerHTML = icon("copy") + "复制提示词"), 1700);
    } else notify("已复制");
  }
  function download(text, name) {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
    a.download = name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 4000);
  }

  function about() {
    openDialog(
      "Lite Harness · 代码快照",
      `<div class="modal-node">${pkgs.length} 个包 · ${files.length} 个文件 · ${fmt(symbols.length)} 个符号<small>Go / ${esc(CODE_DATA.goos)} · ${esc(CODE_DATA.goarch)} · ${fmt(pkgs.reduce((s, n) => s + n.lines, 0))} 行</small></div><p>此原型展示一次 Go AST 和类型分析的结果，覆盖当前构建目标的生产代码，未包含测试、前端资源及其他平台的专用实现。</p><p>包按目录划分。关系图使用仓库内的导入、静态调用、引用和方法归属。标记为「路由」的关系由 SDK 字符串参数推断，不代表实际运行轨迹。动态分派可能缺失。</p><p>文件和符号的位置来自静态快照。注释、草稿与所选范围保存在浏览器本地，导出的结构数据不包含这些内容。</p>`,
      '<button class="outline" data-act="export">' +
        icon("download") +
        '导出 AST 数据</button><span class="spacer"></span><button data-act="close" class="primary">完成</button>',
    );
  }
  function help() {
    openDialog(
      "操作指南",
      `<div class="guide">
  <b>探索代码</b><p>单击查看节点，双击进入下一层。叶节点可直接查看关系图。点击上方路径返回，也可按 Ctrl K 搜索名称、路径或符号。</p>
  <b>阅读热力图</b><p>图块面积按代码行数分配，给小节点保留了最小面积。颜色从青绿到紫色代表数值从少到多，右下角可切换指标。</p>
  <b>圈选目标</b><p>点击图块的 ＋、按住 Shift 单击，或在图中拖拽框选。按 M 切换多选模式，按 F 放大地图。点击已选标签可单独提要求或设为仅供参考。</p>
  <b>保存注释</b><p>节点说明来自快照或演示简介，点击铅笔保存个人注释。Agent 起草为离线模拟，可编辑、驳回或批准。仅已保存的注释可附带到提示词。</p>
  <b>生成提示词</b><p>输入需求后按 Ctrl Enter 预览，在复制或保存前仍可编辑。</p></div>`,
      '<button class="outline" data-act="about">快照说明</button><span class="spacer"></span><button class="primary" data-act="close">知道了</button>',
    );
  }
  function zoom() {
    expanded = !expanded;
    document.body.classList.toggle("fullscreen", expanded);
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
    home: () => goTo(null),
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
    add: (n) => toggle(n, true),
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
      changed();
    },
    include: () => {
      include = !include;
      changed();
    },
    draft: (n) => edit(n, true),
    batch: () => {
      for (const id of selection.size ? selection.keys() : [current.id])
        if (!pending.has(id)) pending.set(id, draft(nodes.get(id)));
      persist();
      showTargets();
      showPanel();
      library();
    },
    export: () => download(JSON.stringify(CODE_DATA, null, 2), "lite-harness-ast.json"),
    copyPath: (n) => copy(n.location),
    copy: () => copy($("#prompt").value),
    download: () => download($("#prompt").value, "code-context.md"),
    hide: () => presentPanel(false),
    detail: () => presentPanel(),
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
      persist();
      render();
      notify(
        { approve: "草稿已批准", reject: "草稿已驳回", save: "注释已保存", dropNote: "个人注释已移除" }[op],
      );
    };
  document.addEventListener("click", (e) => {
    const b = e.target.closest("[data-act]");
    if (!b) return;
    const act = b.dataset.act;
    if (act === "add" && dialog.open) {
      toggle(nodes.get(b.dataset.id));
      return;
    }
    actions[act]?.(nodes.get(b.dataset.id), b);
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
  canvas.addEventListener("pointerdown", (e) => {
    if (view !== "map" || e.button !== 0 || e.target.closest("button") || e.pointerType === "touch") return;
    if (!e.target.closest(".tiles")) return;
    drag = { start: point(e), active: false };
  });
  canvas.addEventListener("pointermove", (e) => {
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
        if (e.type === "pointerup" && !selection.has(id)) selection.set(id, { role: "edit", note: "" });
      }
      $("#lasso").hidden = true;
      changed();
    }
    drag = null;
  }
  window.addEventListener("pointerup", stopDrag);
  window.addEventListener("pointercancel", stopDrag);
  function selectTile(e, tile) {
    const n = nodes.get(tile.dataset.node);
    if (multi || e.shiftKey || e.ctrlKey || e.metaKey) toggle(n, true);
    else inspect(n);
    if (isNarrow() && !multi) presentPanel();
  }
  canvas.addEventListener("click", (e) => {
    if (view !== "map" || e.target.closest("button") || performance.now() < suppressUntil) return;
    const tile = e.target.closest(".tile");
    if (tile) selectTile(e, tile);
  });
  canvas.addEventListener("dblclick", (e) => {
    if (view !== "map" || e.target.closest("button") || multi) return;
    const tile = e.target.closest(".tile");
    if (tile) drill(nodes.get(tile.dataset.node));
  });
  let tipTimer;
  function hideTip() {
    clearTimeout(tipTimer);
    $("#tooltip").hidden = true;
  }
  canvas.addEventListener("pointerover", (e) => {
    const el = e.target.closest(".tile");
    hideTip();
    if (!el || drag || e.target.closest("button") || e.pointerType === "touch") return;
    tipTimer = setTimeout(() => {
      if (!el.isConnected || drag) return;
      const n = nodes.get(el.dataset.node),
        tip = $("#tooltip");
      tip.innerHTML = `<b>${esc(n.full)}</b><small>${esc(n.location)}</small><span>${fmt(n.lines)} 行 ${n.line ? "" : " · " + n.units + " 符号"} · ${n.links} 关联</span>${notes.has(n.id) ? `<p>${esc(notes.get(n.id))}</p>` : ""}`;
      tip.hidden = false;
      tip.style.left = Math.max(5, Math.min(e.clientX + 15, innerWidth - tip.offsetWidth - 10)) + "px";
      tip.style.top =
        (e.clientY + tip.offsetHeight + 25 < innerHeight
          ? e.clientY + 18
          : e.clientY - tip.offsetHeight - 12) + "px";
    }, 600);
  });
  canvas.addEventListener("pointerleave", hideTip);
  canvas.addEventListener("pointerdown", hideTip);
  canvas.addEventListener("scroll", hideTip);
  $("#metric").onchange = (e) => {
    metric = e.target.value;
    drawMap();
  };
  document.addEventListener("keydown", (e) => {
    if (dialog.open || e.isComposing) return;
    if (e.key === "Escape" && expanded) {
      zoom();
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
    if (e.key === "Escape" && multi) actions.select();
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
  dialog.addEventListener("click", (e) => {
    if (e.target !== dialog) return;
    const b = dialog.getBoundingClientRect();
    if (e.clientX < b.left || e.clientX > b.right || e.clientY < b.top || e.clientY > b.bottom)
      dialog.close();
  });
  render();
  new ResizeObserver(() => {
    hideTip();
    paint();
  }).observe(stage);
})();
