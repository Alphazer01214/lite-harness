// Draw a single hop at a time. Pages belong to this view, not the code snapshot.
(() => {
  const pages = new WeakMap();
  const css = `
    .cc-rel {
      position:absolute; inset:0; overflow:auto; border:1px solid #292b36;
      border-radius:10px; color:#eeeefa; background-color:#101116;
      background-image:radial-gradient(ellipse at center,#7564bd15,transparent 56%),
                       radial-gradient(#333540 0.85px,transparent 1px);
      background-size:100% 100%,18px 18px;
    }
    .cc-rel * { box-sizing:border-box }
    .cc-rel .cr-scene {
      display:grid; grid-template-columns:1fr 1.05fr 1fr; position:relative;
      width:100%; min-width:600px; max-width:1320px; margin:auto; column-gap:10%;
      min-height:290px; height:100%; padding:12px 2.4% 18px;
    }
    .cc-rel .cr-links { position:absolute; inset:0; width:100%; height:100%; pointer-events:none }
    .cc-rel .cr-column { min-width:0; position:relative; display:flex; flex-direction:column }
    .cc-rel .cr-heading {
      display:flex; align-items:center; gap:7px; height:30px; color:#d4d4de;
      font-size:13px; font-weight:500; white-space:nowrap;
    }
    .cc-rel .cr-heading:before { content:""; background:var(--edge); width:6px; height:6px; border-radius:50% }
    .cc-rel .cr-count { font-size:12px; color:#a7a9b9; font-variant-numeric:tabular-nums }
    .cc-rel button {
      display:flex; justify-content:center; align-items:center; padding:0; border:0;
      cursor:pointer; color:inherit; background:none; border-radius:6px;
    }
    .cc-rel .cr-step {
      width:24px; height:24px; flex:none; background:#22242e; color:#d5d6e3;
      border:1px solid #323541;
    }
    .cc-rel .cr-step:not(:disabled):hover { color:white; background:#3c3d4a }
    .cc-rel .cr-step:disabled { opacity:.36; cursor:default }
    .cc-rel .cr-pages { margin-left:auto; display:flex; align-items:center; gap:5px; font-size:11px; color:#b2b4c7 }
    .cc-rel .cr-stack { display:flex; flex:1; flex-direction:column; justify-content:center; gap:12px }
    .cc-rel .cr-card {
      display:flex; align-items:center; gap:5px; width:100%; height:56px; padding-right:9px;
      background:#1b1d26; border:1px solid #363945; border-radius:10px;
      box-shadow:0 5px 18px #0002; transition:background .12s,border-color .12s;
    }
    .cc-rel .cr-core {
      height:auto; min-height:84px; padding-block:8px;
      border-color:#aa94ef; background:linear-gradient(110deg,#3d3359,#2a2743);
      box-shadow:0 0 0 4px #a089ef14, 0 0 55px #6b46be31;
    }
    .cc-rel .cr-core .cr-name { font-size:15px; white-space:normal; overflow-wrap:anywhere }
    .cc-rel .cr-card.cr-selected { border-color:#c0a9ff; box-shadow:0 0 0 2px #b399ff31 }
    .cc-rel .cr-card:is(:hover,:focus-within) { border-color:var(--edge); background-color:#242632 }
    .cc-rel .cr-main { flex:1; min-width:0; height:100%; text-align:left; padding:4px 0 4px 11px; gap:9px }
    .cc-rel .cr-text { display:block; min-width:0; flex:1 }
    .cc-rel .cr-name,.cc-rel .cr-sub { display:block; white-space:nowrap; overflow:hidden; text-overflow:ellipsis }
    .cc-rel .cr-name { font:600 13px/1.35 ui-monospace,Consolas,monospace; color:#eff1ff }
    .cc-rel .cr-sub { font-size:11px; font-weight:400; color:#a8aec1; margin-top:3px; line-height:1.4 }
    .cc-rel .cr-core .cr-sub { color:#ccc1eb }
    .cc-rel .cr-main svg { color:var(--edge); flex:none }
    .cc-rel .cr-add { flex:none; color:#aaaec0; width:24px; height:24px; background:#ffffff08 }
    .cc-rel .cr-add:hover { color:white; background:#ffffff18 }
    .cc-rel .cr-selected .cr-add { color:#211833; background:#c4acff }
    .cc-rel .cr-empty {
      font-size:12px; color:#9499ac; text-align:center; border:1px dashed #373b48;
      border-radius:10px; padding:18px 5px; background:#15161d;
    }
    .cc-rel .cr-wire { opacity:.74 }
    .cc-rel .cr-wire.cr-highlight { opacity:1; filter:drop-shadow(0 0 3px currentColor) }
    .cc-rel .cr-links:has(.cr-highlight) .cr-wire:not(.cr-highlight) { opacity:.27 }
    .cc-rel .cr-scene { container-type:inline-size }
    @container (max-width:740px) {
      .cc-rel .cr-heading { gap:5px; font-size:12px }
      .cc-rel .cr-card { padding-right:5px }
      .cc-rel .cr-step { width:20px; height:20px }
      .cc-rel .cr-main { gap:5px; padding-left:7px }
      .cc-rel .cr-name { font-size:12px }
      .cc-rel .cr-main svg { width:14px }
      .cc-rel .cr-core .cr-name { font-size:13px }
    }`;

  function element(parent, tag, className, text) {
    const child = document.createElement(tag);
    child.className = className;
    if (text != null) child.textContent = text;
    parent.append(child);
    return child;
  }

  function button(parent, cls, icon, label, action, size = 15) {
    const btn = element(parent, "button", cls);
    btn.type = "button";
    btn.title = label;
    btn.setAttribute("aria-label", label);
    btn.innerHTML = window.icon(icon, size);
    btn.onclick = (evt) => {
      evt.stopPropagation();
      action();
    };
    return btn;
  }

  function card(parent, node, model, core) {
    const selected = model.selected.has(node.id);
    const row = element(parent, "div", "cr-card");
    row.classList.toggle("cr-selected", selected);
    row.classList.toggle("cr-core", core);
    const icon = { file: "file", package: "package", func: "func", method: "func" }[node.kind] || "box";
    const open = button(
      row,
      "cr-main",
      icon,
      [node.name, node.sub].filter(Boolean).join(" · "),
      () => model.onFocus(node.id),
      core ? 21 : 17,
    );
    const text = element(open, "span", "cr-text");
    element(text, "span", "cr-name", node.name);
    if (node.sub) element(text, "span", "cr-sub", node.sub);
    const add = button(
      row,
      "cr-add",
      selected ? "check" : "plus",
      (selected ? "从范围移除 " : "加入范围 ") + node.name,
      () => model.onToggle(node.id),
    );
    add.setAttribute("aria-pressed", String(selected));
    return row;
  }

  function wire(svg, from, to, color, row) {
    const gap = (to.x - from.x) * 0.46;
    const path = `M${from.x} ${from.y} C${from.x + gap} ${from.y},${to.x - gap} ${to.y},${to.x - 6} ${to.y}`;
    const g = document.createElementNS(svg.namespaceURI, "g");
    g.setAttribute("class", "cr-wire");
    g.style.color = color;
    g.innerHTML = `<path d="${path}" fill="none" stroke="currentColor" stroke-width="6" opacity=".10"/>
      <path d="${path}" fill="none" stroke="currentColor" stroke-width="1.5"/>
      <circle cx="${from.x}" cy="${from.y}" r="2.5" fill="currentColor"/>
      <path d="M${to.x - 1} ${to.y}l-7-4v8Z" fill="currentColor"/>`;
    svg.append(g);
    for (const event of ["mouseenter", "focusin", "mouseleave", "focusout"]) {
      row.addEventListener(event, () =>
        g.classList.toggle("cr-highlight", row.matches(":hover,:focus-within")),
      );
    }
  }

  window.renderRelations = function renderRelations(host, model) {
    const { center, incoming, outgoing } = model;
    const old = pages.get(host);
    const state = old?.id === center.id ? old : { id: center.id, left: 0, right: 0 };
    pages.set(host, state);
    const root = document.createElement("div");
    root.className = "cc-rel";
    element(root, "style", "", css);
    const scene = element(root, "div", "cr-scene");
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.classList.add("cr-links");
    svg.setAttribute("aria-hidden", "true");
    scene.append(svg);
    host.replaceChildren(root);
    const capacity = Math.max(3, Math.floor((scene.clientHeight - 56) / 68));
    function column(color) {
      const col = element(scene, "div", "cr-column");
      col.style.setProperty("--edge", color);
      return col;
    }
    function side(key, title, data, color) {
      const col = column(color);
      const heading = element(col, "div", "cr-heading", title);
      element(heading, "span", "cr-count", data.length);
      const count = Math.ceil(data.length / capacity);
      const page = (state[key] = Math.max(0, Math.min(state[key], count - 1)));
      if (count > 1) {
        const controls = element(heading, "div", "cr-pages");
        const step = (delta) => {
          state[key] += delta;
          renderRelations(host, model);
        };
        button(controls, "cr-step", "left", title + "上一页", () => step(-1), 13).disabled = page === 0;
        element(controls, "span", "", `${page + 1}/${count}`);
        button(controls, "cr-step", "right", title + "下一页", () => step(1), 13).disabled =
          page === count - 1;
      }
      const stack = element(col, "div", "cr-stack");
      if (!data.length) element(stack, "div", "cr-empty", "未发现" + title + "关联");
      const rows = data
        .slice(page * capacity, (page + 1) * capacity)
        .map((node) => card(stack, node, model, false));
      return { key, color, rows };
    }
    const left = side("left", "上游", incoming, "#51d8be");
    const middle = column("#c0a4ff");
    const heading = element(middle, "div", "cr-heading", "当前节点");
    heading.style.justifyContent = "center";
    const core = card(element(middle, "div", "cr-stack"), center, model, true);
    const right = side("right", "下游", outgoing, "#b399ff");

    // SVG and cards share coordinates inside the scrolling scene.
    const bounds = scene.getBoundingClientRect();
    function port(row, edge, offset = 0) {
      const box = row.getBoundingClientRect();
      return { x: box[edge] - bounds.left, y: box.top - bounds.top + box.height / 2 + offset };
    }
    for (const { key, color, rows } of [left, right]) {
      const spread = Math.min(56, (rows.length - 1) * 14);
      rows.forEach((row, i) => {
        const y = spread ? spread * (i / (rows.length - 1) - 0.5) : 0;
        if (key === "left") wire(svg, port(row, "right"), port(core, "left", y), color, row);
        else wire(svg, port(core, "right", y), port(row, "left"), color, row);
      });
    }
    if (state !== old) state.scroll = (root.scrollWidth - root.clientWidth) / 2;
    root.scrollLeft = state.scroll || 0;
    root.onscroll = () => {
      state.scroll = root.scrollLeft;
    };
  };
})();
