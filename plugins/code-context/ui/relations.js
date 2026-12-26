import {tr} from "./i18n.js";
// Draw a single hop at a time. Pages belong to this view, not the code snapshot.
import {icon as iconSVG} from "./icons.js";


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
    btn.innerHTML = iconSVG(icon,size);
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
      (selected ? tr("从范围移除 ", "Remove from scope: ") : tr("加入范围 ", "Add to scope: ")) + node.name,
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

  export function renderRelations(host, model) {
    const { center, incoming, outgoing } = model;
    const key = JSON.stringify([center.id, model.filter]);
    const old = model.pages.get(key);
    const state = old || { left: 0, right: 0 };
    model.pages.set(key, state);
    const root = document.createElement("div");
    root.className = "cc-rel";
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
        button(controls, "cr-step", "left", title + tr("上一页", " · previous page"), () => step(-1), 13).disabled = page === 0;
        element(controls, "span", "", `${page + 1}/${count}`);
        button(controls, "cr-step", "right", title + tr("下一页", " · next page"), () => step(1), 13).disabled =
          page === count - 1;
      }
      const stack = element(col, "div", "cr-stack");
      if (!data.length) element(stack, "div", "cr-empty", tr(`未发现${title}关联`, `No ${title.toLowerCase()} links`));
      const rows = data
        .slice(page * capacity, (page + 1) * capacity)
        .map((node) => card(stack, node, model, false));
      return { key, color, rows };
    }
    const left = side("left", tr("上游", "Upstream"), incoming, "var(--rel-up)");
    const middle = column("var(--rel-core)");
    const heading = element(middle, "div", "cr-heading", tr("当前节点", "Current node"));
    heading.style.justifyContent = "center";
    const core = card(element(middle, "div", "cr-stack"), center, model, true);
    const right = side("right", tr("下游", "Downstream"), outgoing, "var(--rel-down)");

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
    if (!old) state.scroll = (root.scrollWidth - root.clientWidth) / 2;
    root.scrollLeft = state.scroll || 0;
    root.onscroll = () => {
      state.scroll = root.scrollLeft;
    };
}
