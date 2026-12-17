# Agent 工具化与 Harness 技术日志

状态：当前实现
范围：从“向 agent 添加多模态工具”开始，到 computer-tool、工具链路动态化、多模态会话链路、任务计划 H1、Harness H2–H10，以及一次真实运行后的修复迭代。

## 1. 背景与目标

初始需求是给 Lite Harness 增加桌面与浏览器操作能力，并把它们封装在独立插件里：

1. 桌面控制：截图、鼠标、键盘、窗口。
2. 浏览器控制：启动/连接、导航、快照、点击、输入、截图。
3. 工具不能硬编码 Provider，必须走统一工具目录。
4. 工具结果支持图片，模型能看到截图。
5. 后续要求把任务计划持久化并在 UI 中可见，再逐步补齐 Harness 层的执行策略。

整个过程中坚持两条约束：

- 插件之间不直接 import，不互相调用内部函数。
- 跨插件信息只走 Capability/Method、Session Fact、Host 事件和少量可选请求字段。

---

## 2. 总体架构

```text
WebUI
  └─ Host (Go)
       ├─ Plugin: agent       loop / plan / settings
       ├─ Plugin: session     facts / workspaces / messages
       ├─ Plugin: prompter    prompt + context + compaction
       ├─ Plugin: tools       工具目录与路由
       ├─ Plugin: llm-openai  模型请求
       ├─ Plugin: file-tools  文件工具（含图片读取）
       ├─ Plugin: shell-tools 进程执行（含 detach）
       ├─ Plugin: python      Python 执行
       ├─ Plugin: computer-tool 桌面 + 浏览器
       └─ Plugin: subagent / git-tool / sandbox / ...
```

关键链路：

```text
Agent loop
  → llm.stream (prompter 拦截并装配 messages/tools)
  → 模型返回 tool_calls
  → tool.call (tools 路由到具体 Provider)
  → 工具结果写入 Session message Fact
  → 下一轮 llm.stream 再装配
```

Session 只存事实；Prompter 决定模型可见内容；Agent 只做编排。

---

## 3. 阶段 A：computer-tool 插件

### A1. 工具矩阵

`../../../plugins/computer-tool` 提供 `computer` Capability，共 16 个工具：

| 类别 | 工具 |
|---|---|
| 桌面信息 | `computer_screen_info` |
| 桌面截图 | `computer_screenshot` |
| 鼠标 | `computer_mouse` |
| 键盘 | `computer_keyboard` |
| 窗口 | `computer_window_list`、`computer_window_focus` |
| 浏览器生命周期 | `browser_launch`、`browser_connect`、`browser_close` |
| 浏览器操作 | `browser_navigate`、`browser_snapshot`、`browser_click`、`browser_type`、`browser_press`、`browser_eval`、`browser_screenshot` |

所有工具通过 `computer.info` 暴露定义，`tools` 插件按工具名路由到对应方法。

### A2. 桌面控制

- Windows 原生 API 实现截图、鼠标、键盘、窗口枚举与聚焦。
- 非 Windows 构建仍能加载插件，但桌面方法返回 `platform_unsupported`。
- 截图缩放后记录原图到屏幕的映射；`computer_mouse` 支持 `from_screenshot=true`，把图像坐标换算回虚拟屏幕坐标。
- 截图默认落盘到 `data/screenshots`，并按保留数量清理。

### A3. 浏览器控制

- 自研最小 WebSocket + CDP 客户端，没有新增第三方依赖。
- 浏览器使用独立 profile 与 Job Object 管理生命周期；关闭插件时释放。
- 支持启动、连接、导航、可访问性快照、点击、输入、按键、求值、页面截图。
- 浏览器截图与桌面截图共用同一套图片结果结构。

### A4. 配置与安全

`config.example.json` 控制：

| 键 | 默认 | 说明 |
|---|---|---|
| `inline_screenshots` | `true` | 截图作为图片附件进入工具结果 |
| `save_screenshots` | `true` | 截图落盘 |
| `screenshot_max_width` | `1600` | 截图最大宽度 |
| `screenshot_retention` | `100` | 保留文件数 |

浏览器只允许连接本地 CDP 端点；桌面操作不做权限裁决，由 sandbox 层决定是否放行。

### A5. 多模态结果

截图结果支持：

- `content`：尺寸、来源、坐标映射、落盘路径。
- `meta`：`width`、`height`、`bytes`、`source`、`inline`、`path`、`origin_x/y` 等。
- `files`：`image/png` 附件。

新增截图去重：连续两次截图字节完全一致时，第二次不再附带图片，`meta.duplicate=true`，`content` 说明画面未变化。这样重复全屏轮询不会持续膨胀上下文。

---

## 4. 阶段 B：工具链路动态化

### B1. Provider 声明

- `../../../internal/plugin/manifest.go` 增加 `tool_providers` 字段。
- `../../../internal/host/snapshot.go` 让 `host.plugins` 返回活动插件的 `tool_providers`。
- 各 Provider 在自己 `plugin.json` 声明能力，工具目录不再硬编码插件名。

### B2. Tools 发现

- `../../../plugins/tools/discover.go` 动态发现活动 Provider，再调用 `<capability>.info` 收集工具。
- `config.example.json` 从旧的 `capabilities` 白名单迁移到 `disabled_capabilities`。
- 保存设置后立即失效目录缓存，下一次 `tool.list` 重新构建。

### B3. 设置面板

- `../../../plugins/tools/settings.go` 支持动态 Provider 列表读写。
- `../../../plugins/tools/ui/main.js` 根据运行时发现的 Provider 渲染复选框，不再硬编码字段。
- computer-tool 放入默认启动链路：`autostart=true`、shipped-plugins 的 core 分组、tools 的 `depends_on`。

### B4. 默认链路与构建

- `../../../scripts/shipped-plugins.conf` 把 computer-tool 放入 core 分组，默认随服务启动。
- `../../../plugins/tools/plugin.json` 的 `depends_on` 包含 computer-tool，保证启动顺序。
- `../../../scripts/build.ps1` / `build.sh` 的增量 hash 纳入插件的 `ui/` 目录，UI-only 改动也会刷新 dist 资产。

### B5. 结果校验

`../../../plugins/tools/validation.go` 接受可选 `files`：

- 最多 8 项。
- MIME 必须是 `image/*`。
- 必须带 `data` 或 `url`。
- 单项与整体大小有上限。

---

## 5. 阶段 C：多模态会话链路

```text
工具结果 files
  → tools 校验
  → agent.normalizeToolResultFiles（最多 4 张、单张 5 MiB）
  → Session message Fact.files
  → prompter projectMessages
  → llm-openai: 视觉模型展开为 image_url
                非视觉模型移除工具图片并追加说明
```

相关改动：

- `pluginsdk.File` 增加 `URL`、`Data`、`Mime`、`Name`。
- `../../../plugins/agent` 将工具图片写入 tool message Fact。
- `../../../plugins/session` 持久化 `files`，`session.messages` 原样返回。
- `../../../plugins/llm-openai` 支持多模态 parts；非视觉模型剥离工具图片。
- Session UI 渲染用户附件和工具结果图片，点击可放大。

---

## 6. 阶段 D：任务计划 H1

### D1. 数据模型

- 新增 `plan` Capability，暴露 `update_plan`。
- `plan.update` 写入 `type=plan`、`role=host` 的 Session Fact。
- Fact `meta` 包含 `items`、`note`、`turn_id`。
- item 状态：`pending`、`in_progress`、`completed`。
- `plan.get` 优先读内存缓存，缺失时从 Session facts 恢复。

### D2. 上下文注入

- Prompter 取最新 `plan` Fact，投影为 `<plan>...</plan>` 的 user 前缀消息。
- `contextPrefixCount` 计入 plan。
- 固定 prompt 段落 `## Task plan` 要求多步任务先建计划、状态变化写一行进度、最终逐项核验。

### D3. UI 入口

- bottom dock 只放一个「任务计划」按钮，点击打开原生 `<dialog>`。
- Host topbar 在计划存在时显示「任务计划 x/y」按钮。
- 顶部组件与底部组件通过事件协作：
  - `liteharness:session-changed` / `liteharness:session-request`：跟随活动会话。
  - `liteharness:plan-state`：组件发布进度，topbar 消费。
  - `liteharness:plan-open`：topbar 请求打开 dialog。
- 不修改 Session UI 的 store，不与 Session 耦合。
- `top` slot 由 Host 保留，插件不能挂载。

---

## 7. 阶段 E：Harness H2–H10

| 项 | 实现 |
|---|---|
| H2 阶段与验收门 | 固定段 `## Stages and acceptance`：需求/交付物先转验收项，按 inspect → implement → verify → deliver 推进，最终逐项对照证据 |
| H3 软预算/检查点 | Agent 每步在 `llm.stream meta.budget` 传 step/max_steps/elapsed_ms/checkpoint；触发点为每 10 步、50%/90%、剩余 ≤3 步、10/20/30 分钟 |
| H4 失败切换 | Prompter 从当前 turn 的 message/tool Fact 计算失败守卫：连续失败、同一调用重复失败、单工具累计失败、本 turn 累计失败 |
| H5 工具约束 | 固定段 `## Tool discipline`：只用目录内工具；不可用/重复失败时换方案；文本与图片读取规则；结构化参数优先 |
| H6 视觉验证 | 固定段 `## Visual verification`：能看见截图时先检查再声明完成；不可见时用文本/状态检查并说明跳过项 |
| H7 上下文预算 | 只保留最近 `max_context_images` 张工具图片；MCP 每 server 最多列 12 个工具名 |
| H8 进度可见性 | 计划状态变化必须写一行用户可见进度；计划 UI 显示 x/y；检查点通过 `loop.progress` 事件把步数与计划进度推给聊天状态 |
| H9 环境发现 | 固定段 `## Environment discovery`：先看 workspace、复用路径、避免全盘扫描、quoting 失败换形式 |
| H10 GUI playbook | 固定段 `## GUI automation`：窗口句柄、区域截图、坐标映射、子进程生命周期、失败后重列窗口 |

补充：`## Vision` 段由 `llm.models.list` 的 `capabilities.vision` 决定，告诉模型图片是否可见，禁止用浏览器/HTML 代替读图。

检查点与失败守卫后来改为一次性消息，见第 8 节。

---

## 8. 阶段 F：真实运行问题与修复

一次 2333 端口的真实运行（E:\asm，实验4）暴露了以下问题。除 429 按用户要求跳过外，均已修复。

### F1. file_read 不能读图片，agent 自建预览窗

现象：模型无法检查已有 PNG，写 `preview_img.py` 打开 Tk 窗口，再截桌面；窗口随工具调用结束被回收，反复截不到目标。

修复：

- `file_read` 直接支持图片：识别 png/jpeg/gif/webp，返回图片 `files`，上限 5 MiB。
- Prompt 明确：检查已有图片用 `file_read`，不要浏览器、HTML 或自建预览窗口。
- GUI 段落明确：不要启动看图窗口再截图。

### F2. 计划不更新

现象：42 个模型步只调用一次 `update_plan`，结束时仍为 0/4。

修复：

- 检查点检测本 turn 计划是否超过 8 步未变化，附带“立即调用 update_plan”的提醒。
- 检查点同时发出 `loop.progress` 事件，Session UI 显示“第 N/M 步 · 计划 x/y · 已用时”。
- 最终回答前增加一次性计划门：计划仍有 pending/in_progress 时，拦截最终回答并继续循环，要求完成或如实更新计划。
- 旧 turn 的计划不会拦截新 turn。

### F3. 失败守卫不粘滞

现象：失败-成功-失败交替时，守卫只出现一步就消失，模型回到同一策略。

修复：

- 守卫在 turn 内保持：本 turn 累计失败 ≥3 次即持续渲染。
- 单工具累计失败 ≥3 次也持续触发，不再要求“最近一次仍失败”。
- 文案增加“多个不同调用为同一目标失败时，视为同一失败方法”。

### F4. 检查点/守卫导致 runtime context 频繁重写

现象：一次运行写了 17 次 `runtime_context`。

修复：

- 检查点与失败守卫不再写入 runtime Fact，改为本次模型请求末尾的一次性 user 消息：
  - `<harness_checkpoint>`
  - `<harness_failure_guard>`
- 不进入会话历史，不改变 runtime context 哈希。

### F5. GUI 子进程随工具调用结束被回收

现象：`python_execute` 返回 `is_error=true` 且 `process_error: WaitDelay expired`；GUI 窗口一打开就被回收。

修复：

- `shell_execute` / `python_execute` 新增 `detach=true`：启动后立即返回，不等待、不捕获输出、不加入 Job Object，进程可跨工具调用存活。
- 非 detach 模式遇到 `exec.ErrWaitDelay`：命令退出码为 0 时不再标记失败，返回 `meta.child_processes_reaped=true` 并说明子进程已回收。
- 超时结果首行写明 `process timed out after N ms`。

### F6. MCP 噪声

现象：装配任务第一步调用了 `mcp_call server=rea` 的逆向工具，返回 `target_unavailable`。

修复：MCP 段落增加“可选、领域专用，只在任务明确匹配时使用，不要用它探索”。

### F7. 重复全屏截图

修复：computer-tool 对连续相同截图去重，第二次不再附带图片；GUI 段强调优先窗口/区域截图。

### F8. Trace 面板显示“还没有 facts”

现象：新会话运行中，记录面板显示计数 55，但正文是“当前会话还没有 facts”。

修复：新会话 `started` 事件后立即 `refreshCurrent()`，加载 baseline facts；turn 结束时仍会全量刷新。

### F9. 429

按用户要求跳过，不在本轮修改。

---

## 9. 低耦合设计约定

| 信息 | 传递方式 | 说明 |
|---|---|---|
| 工具定义 | `tool_providers` + `<capability>.info` | Tools 不硬编码 Provider |
| 工具调用 | `tool.call` → 工具名路由 | Agent 不认识具体插件 |
| 计划 | `plan` Fact | Agent 写，Prompter 投影，UI 通过 `plan.get` 读取 |
| 预算检查点 | `llm.stream meta.budget` | Agent 决定时机，Prompter 决定措辞 |
| 失败守卫 | Session tool Fact | Prompter 计算，不依赖具体工具实现 |
| 图片 | `pluginsdk.File` + `files` | 工具产出，Agent 落库，LLM/UI 消费 |
| 计划 UI | Host 事件 | `plan-state` / `plan-open` / `session-changed` |

没有新增插件之间的 Go import，也没有把某个 Provider 的工具名写进 Agent 主循环。

---

## 10. 配置与开关

| 插件 | 键 | 默认 | 说明 |
|---|---|---|---|
| computer-tool | `inline_screenshots` | `true` | 截图附带图片 |
| computer-tool | `save_screenshots` | `true` | 截图落盘 |
| computer-tool | `screenshot_max_width` | `1600` | 截图最大宽度 |
| computer-tool | `screenshot_retention` | `100` | 保留文件数 |
| prompter | `max_context_images` | `4` | 模型上下文保留的最近工具图片数，0–16 |
| prompter | `compact_enabled` | `true` | 自动压缩开关 |
| prompter | `max_context_tokens` | `0` | 窗口上限，0 使用模型配置 |
| agent | `max_steps` | 128 | 单 turn 模型调用上限 |
| agent | `tool_parallelism` | `auto` | 工具并行模式 |
| agent | `max_parallel_tools` | 4 | 并行上限 |
| shell-tools | `detach`（调用参数） | `false` | 启动后立即返回，进程存活 |
| python | `detach`（调用参数） | `false` | 透传给 shell-tools |

---

## 11. 测试与验证

已覆盖：

- `file_read` 文本、行范围、截断、图片附件。
- `shell_execute` detach 立即返回；超时与输出截断。
- `computer_screenshot` 重复截图检测。
- 失败守卫：同一调用重复失败、连续失败、累计失败粘滞、无失败不触发。
- 图片预算裁剪：只裁工具图片，不裁用户附件。
- 检查点调度：每 10 步、50%/90%、最后 3 步、10/20/30 分钟。
- 计划提示与 turn 过滤；计划门相关辅助函数。
- 一次性 hint 消息渲染。
- 多模态上下文投影与计划注入。

验证命令：

```text
go test ./...
go vet ./...
node --check plugins/session/ui/chat.js
node --check plugins/session/ui/store.js
```

全部通过。

构建验证：

```text
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build.ps1 -Only file-tools,shell-tools,python,computer-tool,prompter,agent,session
```

dist 已重建 7 个目标，退出码 0。

---

## 12. 已知限制与未完成

- 429 上游限流未处理，按用户要求跳过。
- `computer_window_list` 对部分 GUI 框架窗口枚举不稳定；本轮通过 `file_read` 图片和 `detach` 绕过预览窗口需求。
- 浏览器工具与桌面工具共用 `computer` Capability；此前个别方法名映射问题属于底层工具问题，未在本轮修改。
- MCP 只实现 stdio；HTTP/SSE 保留配置但不连接。
- 非视觉模型的用户附件仍会明确报错；工具图片则被移除并提示。
- 计划门每 turn 最多拦截一次，避免死循环；仍可能产生一次过早回答再纠正。

---

## 13. 文件索引

### computer-tool

- `../../../plugins/computer-tool/plugin.json`
- `../../../plugins/computer-tool/info.go`
- `../../../plugins/computer-tool/handlers.go`
- `plugins/computer-tool/desktop*.go`
- `plugins/computer-tool/browser*.go`
- `../../../plugins/computer-tool/websocket.go`
- `../../../plugins/computer-tool/result.go`
- `../../../plugins/computer-tool/config.go`
- `../../../plugins/computer-tool/README.md`

### 工具链路

- `../../../internal/plugin/manifest.go`
- `../../../internal/host/snapshot.go`
- `../../../plugins/tools/discover.go`
- `../../../plugins/tools/catalog.go`
- `../../../plugins/tools/settings.go`
- `../../../plugins/tools/validation.go`
- `../../../plugins/tools/ui/main.js`

### 多模态

- `../../../pluginsdk/messages.go`
- `../../../plugins/agent/functions.go`
- `../../../plugins/session/store.go`
- `../../../plugins/session/functions.go`
- `../../../plugins/prompter/context.go`
- `../../../plugins/llm-openai/functions.go`
- `../../../plugins/session/ui/chat.js`
- `../../../plugins/session/ui/styles.js`

### 计划

- `../../../plugins/agent/plan.go`
- `../../../plugins/agent/plugin.go`
- `../../../plugins/agent/main.go`
- `../../../plugins/agent/plugin.json`
- `../../../plugins/agent/ui/main.js`
- `../../../internal/webui/web/app/shell/topbar.js`

### Harness 与本次修复

- `../../../plugins/prompter/prompt.go`
- `../../../plugins/prompter/functions.go`
- `../../../plugins/prompter/types.go`
- `../../../plugins/prompter/config.go`
- `../../../plugins/prompter/settings.go`
- `../../../plugins/agent/functions.go`
- `../../../plugins/agent/types.go`
- `../../../plugins/file-tools/read.go`
- `../../../plugins/file-tools/types.go`
- `../../../plugins/shell-tools/runner.go`
- `../../../plugins/shell-tools/types.go`
- `../../../plugins/python/execute.go`
- `../../../plugins/python/types.go`
- `../../../plugins/session/ui/store.js`

---

## 14. 关键接口速查

### `llm.stream` 可选预算

```json
{
  "meta": {
    "session_id": "s-1",
    "turn_id": "t-1",
    "workspace": "E:\\asm",
    "model": "model-a",
    "budget": {
      "step": 10,
      "max_steps": 128,
      "elapsed_ms": 120000,
      "checkpoint": "step 10/128; the plan has not changed for 8 steps"
    }
  }
}
```

### 计划 Fact

```json
{
  "type": "plan",
  "role": "host",
  "text_content": "任务计划（0/2 已完成）...",
  "meta": {
    "items": [
      {"id": "1", "text": "检查环境", "status": "in_progress"},
      {"id": "2", "text": "生成截图", "status": "pending"}
    ],
    "note": "",
    "turn_id": "t-1"
  }
}
```

### 工具图片结果

```json
{
  "content": "Image file read: shots/01.png (image/png, 12345 bytes). The image is attached to this result.",
  "is_error": false,
  "truncated": false,
  "meta": {"path": "shots/01.png", "size": 12345, "mime": "image/png", "image": true},
  "files": [
    {"name": "01.png", "mime": "image/png", "data": "<base64>", "url": ""}
  ]
}
```
