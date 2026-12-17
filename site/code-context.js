(() => {
  const root = document.querySelector("[data-cc-demo]");
  if (!root) return;

  const NODES = {
    callLLM: {
      name: "callLLM",
      kind: "方法",
      path: "plugins/agent/functions.go#L355-L392",
      pos: "a",
      heat: 7,
      meta: "方法 · 38 行",
      note: "负责发起 llm.stream，并通过 CallWithCallback 将 llm.chunk 转发为 loop.chunk。",
      confirmedNote: "负责发起 llm.stream，并把 chunk 归因转发到 loop.turn。",
      lines: [
        ["355", "func (p *plugin) callLLM(ctx context.Context, callerID, sessionID, turnID,"],
        ["356", "    workspace, model string, budget llmBudgetMeta, finalOnly bool) (*llmStreamResp, error) {"],
        ["357", "    payload, err := json.Marshal(llmStreamReq{"],
        ["358", "        Model: model,"],
        ["359", "        Meta:  llmStreamMeta{SessionId: sessionID, TurnId: turnID, Workspace: workspace},"],
        ["360", "    })"],
        ["361", "    if err != nil { return nil, err }"],
        ["362", "    var callback func(*pluginsdk.Event)"],
        ["363", "    if !finalOnly {"],
        ["364", "        callback = func(ev *pluginsdk.Event) {"],
        ["365", "            _ = p.sdk.EmitWithID(callerID, \"loop\", \"chunk\", ev.Payload)"],
        ["366", "        }"],
        ["367", "    }"],
        ["368", "    raw, err := p.sdk.CallWithCallback(ctx, \"llm\", \"stream\", payload, callback)"],
        ["369", "    // … decode llmStreamResp"],
        ["392", "}"]
      ]
    },
    prompterStream: {
      name: "handleStream",
      kind: "方法",
      path: "plugins/prompter/handlers.go#L18-L23",
      pos: "b",
      heat: 5,
      meta: "llm.stream · Consumer",
      note: "抢占 llm.stream 的 Consumer：装配消息、工具与上下文，再调用 Request.Proceed 交给 Provider。",
      confirmedNote: "",
      lines: [
        ["18", "func (p *plugin) handleStream(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {"],
        ["19", "    if err := p.consumeLLMStream(ctx, req); err != nil {"],
        ["20", "        return nil, err"],
        ["21", "    }"],
        ["22", "    return nil, nil"],
        ["23", "}"]
      ]
    },
    llmStream: {
      name: "handleStream",
      kind: "方法",
      path: "plugins/llm-openai/functions.go#L64-L214",
      pos: "c",
      heat: 4,
      meta: "llm.stream · Provider",
      note: "请求 OpenAI-compatible 端点，读取 SSE，合并 thinking/content 分片后发送 llm.chunk。",
      confirmedNote: "",
      lines: [
        ["64", "func (p *plugin) stream(ctx context.Context, req *pluginsdk.Request, in *streamReq) (*streamResp, error) {"],
        ["65", "    if len(in.Messages) == 0 {"],
        ["66", "        return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, \"messages is required\")"],
        ["67", "    }"],
        ["68", "    model, provider, err := cfg.model(in.Model)"],
        ["69", "    // … buildChatRequest(model.ID, messages, tools, ...)"],
        ["160", "    p.sdk.EmitWithID(req.ID, \"llm\", \"chunk\", thinkingPayload)"],
        ["167", "    p.sdk.EmitWithID(req.ID, \"llm\", \"chunk\", contentPayload)"],
        ["214", "}"]
      ]
    },
    toolsCall: {
      name: "handleCall",
      kind: "方法",
      path: "plugins/tools/functions.go#L26-L88",
      pos: "d",
      heat: 3,
      meta: "tool.call",
      note: "按动态工具目录把 tool.call 路由到目标 capability.method，并校验 toolResult 包络。",
      confirmedNote: "",
      lines: [
        ["26", "func (p *plugin) call(ctx context.Context, req *pluginsdk.Request, in *callRequest) (json.RawMessage, error) {"],
        ["27", "    if !toolNamePattern.MatchString(in.Name) { … }"],
        ["53", "    tool, ok := current.ByName[in.Name]"],
        ["54", "    if !ok { /* refresh catalog once */ }"],
        ["77", "    raw, err = p.sdk.CallInContext(ctx, req.ContextID, tool.Capability, tool.Method, payload)"],
        ["84", "    if err := validateToolResult(raw); err != nil { … }"]
      ]
    },
    sessionFacts: {
      name: "handleFacts",
      kind: "方法",
      path: "plugins/session/handlers.go",
      pos: "e",
      heat: 3,
      meta: "session.facts",
      note: "按序号与类型分页读取 Facts；Prompter 用它增量装配模型可见上下文。",
      confirmedNote: "",
      lines: [
        ["1", "// session.facts"],
        ["2", "req:  { session_id, after_seq?, before_seq?, limit?, types? }"],
        ["3", "resp: { history_id, facts, next_seq, total, has_more }"],
        ["4", "// 首行 meta，后续每行一条 Fact；回退/分支会改变 history_id 或 revision"]
      ]
    },
    codeContextSnapshot: {
      name: "handleSnapshot",
      kind: "方法",
      path: "plugins/code-context/main.go",
      pos: "f",
      heat: 2,
      meta: "code-context.snapshot",
      note: "校验工作区，分析 Go AST 或读取工作区 CodeGraph 索引，返回带 revision 的结构化快照。",
      confirmedNote: "",
      lines: [
        ["1", "// code-context.snapshot"],
        ["2", "Go AST: go/parser + go/types 部分类型检查"],
        ["3", "CodeGraph: workspace/.cgr → cgr export --sqlite"],
        ["4", "返回 packages/files/symbols + revision；不写工作区"]
      ]
    }
  };

  const DEFAULT_SCOPE = () => new Map([
    ["callLLM", {
      role: "edit",
      requirement: "保留现有签名，只在 Agent 侧补充超时与一次重试；继续转发 loop.chunk。"
    }],
    ["prompterStream", {role: "ref", requirement: ""}],
    ["llmStream", {role: "ref", requirement: ""}]
  ]);
  const DEFAULT_REQUEST = "给 callLLM 增加可配置的超时与一次重试，保持现有调用签名和流式事件不变。";

  const mapEl = root.querySelector("#ccMap");
  const detailKind = root.querySelector("#ccDetailKind");
  const detailName = root.querySelector("#ccDetailName");
  const detailPath = root.querySelector("#ccDetailPath");
  const detailNote = root.querySelector("#ccDetailNote");
  const sourceEl = root.querySelector("#ccSource");
  const requirementEl = root.querySelector("#ccRequirement");
  const overallEl = root.querySelector("#ccOverall");
  const scopeEl = root.querySelector("#ccScope");
  const promptEl = root.querySelector("#ccPrompt");
  const copyStateEl = root.querySelector("#ccCopyState");
  const modeEdit = root.querySelector("#ccModeEdit");
  const modeRef = root.querySelector("#ccModeRef");
  const modeRemove = root.querySelector("#ccModeRemove");

  let selected = "callLLM";
  let scope = DEFAULT_SCOPE();

  const esc = (value) => String(value ?? "").replace(/[&<>"']/g, (ch) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"
  }[ch]));

  function renderMap() {
    mapEl.innerHTML = Object.entries(NODES).map(([id, node]) => {
      const item = scope.get(id);
      const roleClass = item ? (item.role === "ref" ? " is-ref" : " is-edit") : "";
      const selectedClass = id === selected ? " is-selected" : "";
      return `<div class="cc-tile cc-heat-${node.heat} cc-pos-${node.pos}${roleClass}${selectedClass}" role="button" tabindex="0" data-cc-tile data-id="${esc(id)}" aria-pressed="${id === selected}" aria-label="${esc(node.name + " · " + node.meta)}">
        <div class="cc-tile-top">
          <span class="cc-tile-kind">${esc(node.kind)}</span>
          <span class="cc-tile-actions">
            <button type="button" class="cc-icon-btn" data-cc-edit="${esc(id)}" title="描述如何修改" aria-label="描述如何修改 ${esc(node.name)}">✎</button>
            <button type="button" class="cc-icon-btn${item ? " is-picked" : ""}" data-cc-add="${esc(id)}" title="${item ? "移出范围" : "加入范围"}" aria-label="${item ? "移出范围" : "加入范围"} ${esc(node.name)}">${item ? "✓" : "＋"}</button>
          </span>
        </div>
        <strong class="cc-tile-name">${esc(node.name)}</strong>
        <span class="cc-tile-meta">${esc(node.meta)}</span>
        ${node.heat >= 5 ? `<small class="cc-tile-note">${esc(node.note)}</small>` : ""}
      </div>`;
    }).join("");

    mapEl.querySelectorAll("[data-cc-tile]").forEach((tile) => {
      const id = tile.dataset.id;
      tile.addEventListener("click", () => {
        selected = id;
        renderAll();
      });
      tile.addEventListener("keydown", (event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          selected = id;
          renderAll();
        }
      });
    });
    mapEl.querySelectorAll("[data-cc-add]").forEach((button) => {
      button.addEventListener("click", (event) => {
        event.stopPropagation();
        const id = button.dataset.ccAdd;
        selected = id;
        if (scope.has(id)) scope.delete(id);
        else scope.set(id, {role: "edit", requirement: ""});
        renderAll();
      });
    });
    mapEl.querySelectorAll("[data-cc-edit]").forEach((button) => {
      button.addEventListener("click", (event) => {
        event.stopPropagation();
        const id = button.dataset.ccEdit;
        selected = id;
        if (!scope.has(id)) scope.set(id, {role: "edit", requirement: ""});
        else if (scope.get(id).role === "ref") scope.get(id).role = "edit";
        renderAll();
        requirementEl.focus();
      });
    });
  }

  function renderDetail() {
    const node = NODES[selected];
    detailKind.textContent = node.kind;
    detailName.textContent = node.name;
    detailPath.textContent = node.path;
    detailNote.textContent = node.note;
    sourceEl.innerHTML = node.lines.map(([line, code]) =>
      `<span class="cc-line"><i>${esc(line)}</i><code>${esc(code)}</code></span>`
    ).join("");
    const item = scope.get(selected);
    requirementEl.value = item?.requirement || "";
    modeEdit.classList.toggle("is-active", !!item && item.role === "edit");
    modeRef.classList.toggle("is-active", !!item && item.role === "ref");
    modeEdit.setAttribute("aria-pressed", String(!!item && item.role === "edit"));
    modeRef.setAttribute("aria-pressed", String(!!item && item.role === "ref"));
    modeRemove.disabled = !item;
  }

  function renderScope() {
    if (!scope.size) {
      scopeEl.innerHTML = `<span class="cc-scope-empty">还没有选择节点。点击图块右上角 ＋ 加入范围。</span>`;
      return;
    }
    scopeEl.innerHTML = [...scope.entries()].map(([id, item]) => {
      const node = NODES[id];
      const cls = item.role === "ref" ? "is-ref" : "is-edit";
      return `<button type="button" class="cc-chip ${cls}${id === selected ? " is-selected" : ""}" data-cc-chip="${esc(id)}">
        <span>${item.role === "ref" ? "参考" : "修改"}</span>${esc(node.name)}
      </button>`;
    }).join("");
    scopeEl.querySelectorAll("[data-cc-chip]").forEach((chip) => {
      chip.addEventListener("click", () => {
        selected = chip.dataset.ccChip;
        renderAll();
      });
    });
  }

  function buildPrompt() {
    const request = overallEl.value.trim() || "（未填写整体需求）";
    const edits = [];
    const refs = [];
    for (const [id, item] of scope) {
      const node = NODES[id];
      const base = `- ${node.kind} ${node.name}（${node.path}）`;
      if (item.role === "ref") {
        refs.push(base);
      } else {
        let text = base;
        if (item.requirement && item.requirement.trim()) text += `\n  要求：${item.requirement.trim()}`;
        if (node.confirmedNote) text += `\n  已确认注释：${node.confirmedNote}`;
        edits.push(text);
      }
    }
    const lines = [];
    lines.push("# 代码修改请求", "");
    lines.push("## 允许修改");
    lines.push(edits.length ? edits.join("\n") : "（当前没有选择允许修改的节点）");
    if (refs.length) {
      lines.push("", "## 仅供参考，不要修改");
      lines.push(refs.join("\n"));
    }
    if (!refs.length) lines.push("", "## 仅供参考，不要修改", "（无）");
    lines.push("", "## 整体需求", request);
    lines.push("", "## 约束");
    lines.push("- 请根据当前工作区核对符号和位置，不要修改范围外文件。");
    lines.push("- 修改前先确认调用方与返回值契约；修改后运行相关测试并在回答中说明验证结果。");
    return lines.join("\n");
  }

  function renderPrompt() {
    promptEl.textContent = buildPrompt();
  }

  function renderAll() {
    renderMap();
    renderDetail();
    renderScope();
    renderPrompt();
  }

  function setRole(role) {
    if (role === "remove") {
      scope.delete(selected);
    } else {
      const current = scope.get(selected);
      scope.set(selected, {role, requirement: current?.requirement || ""});
    }
    renderAll();
  }

  modeEdit.addEventListener("click", () => setRole("edit"));
  modeRef.addEventListener("click", () => setRole("ref"));
  modeRemove.addEventListener("click", () => setRole("remove"));

  requirementEl.addEventListener("input", () => {
    if (!scope.has(selected)) scope.set(selected, {role: "edit", requirement: ""});
    scope.get(selected).requirement = requirementEl.value;
    renderMap();
    renderScope();
    renderPrompt();
  });

  overallEl.addEventListener("input", renderPrompt);

  const resetButton = root.querySelector("[data-cc-reset]");
  if (resetButton) {
    resetButton.addEventListener("click", () => {
      selected = "callLLM";
      scope = DEFAULT_SCOPE();
      overallEl.value = DEFAULT_REQUEST;
      copyStateEl.textContent = "";
      renderAll();
    });
  }

  const copyButton = root.querySelector("[data-cc-copy]");
  if (copyButton) {
    copyButton.addEventListener("click", async () => {
      const text = buildPrompt();
      try {
        if (navigator.clipboard?.writeText) {
          await navigator.clipboard.writeText(text);
        } else {
          const area = document.createElement("textarea");
          area.value = text;
          area.className = "copy-fallback";
          area.setAttribute("readonly", "");
          document.body.appendChild(area);
          area.select();
          const ok = document.execCommand("copy");
          area.remove();
          if (!ok) throw new Error("copy failed");
        }
        copyStateEl.textContent = "已复制";
      } catch {
        copyStateEl.textContent = "复制失败，请手动选择";
      }
      window.setTimeout(() => {
        if (copyStateEl.textContent === "已复制") copyStateEl.textContent = "";
      }, 1800);
    });
  }

  renderAll();
})();
