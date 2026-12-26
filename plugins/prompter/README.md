状态：当前实现

# Prompter

Prompter 是可选的模型请求装配器。插件通过 `Consume` 接手 `session.create` 和 `llm.stream`，放行时调用 `Proceed`。同时通过 `Register` 提供 `prompter`、`skill` 和 `mcp` 能力。

带会话的模型调用按 Session Facts 重新投影消息、按工具目录重新装配工具，覆盖调用方的基础内容，保留请求元数据及显式指定的超时和推理强度。无会话的请求及压缩辅助请求原样放行。停用时由 Provider 直接接收 [Agent 的基础请求](../agent/README.md#下游请求)。

## 历史增量缓存

按会话缓存模型可见的历史 Fact。
每个实例最多缓存 64 个会话，估算预算为 32 MiB。
只在 `history_id` 一致时复用历史。
下次从前一次的 `next_seq - 1` 开始读取增量。
回退、压缩、跨页增量均重新装配。
包含附件的历史不进入缓存。

## 方法

| 方法 | 说明 |
|---|---|
| `session.create` | 补初始 `system_prompt`、`runtime_context` 两类 Fact |
| `llm.stream` | 装配 messages/tools 后 `Proceed`；可选读取 `meta.budget.checkpoint` |
| `prompter.context.get` | 返回最近一次或派生的 LLM 可见上下文和用量 |
| `prompter.context.preview` | 根据当前历史和可选草稿预览下一次装配 |
| `prompter.context.message` | 读取一条待编辑消息的完整正文 |
| `prompter.context.apply` / `prompter.context.reset` | 按版本应用修改或恢复默认 |
| `prompter.compact` | 手动压缩指定会话，返回压缩前后估算和覆盖范围 |
| `prompter.resources.list` | 返回 Skills / MCP 状态 |
| `prompter.resources.refresh` | 重新扫描 Skills、重连 MCP |
| `prompter.settings.get/save` | 读写设置 |
| `prompter.mcp.config.get/save` | 读写 MCP server JSON 配置 |
| `skill.info/read` | 向 Tools 暴露 `skill_read`，按需读取 SKILL.md |
| `mcp.info/call` | 向 Tools 暴露 `mcp_call`，调用 stdio MCP server |

## 上下文编辑

在右栏「上下文」中展开消息即可编辑、插入、移动、删除或恢复。勾选表示排除，取消勾选后恢复参与。
删除的条目可通过「显示已删除」找回。批量操作支持按角色、序号范围或整轮选择。
「工具」分区控制本会话提供给模型的工具目录，工具执行权限仍由原有执行链管理。
新会话可先点「创建会话并编辑」，首次输入直接沿用该会话。

「预览修改」只更新草稿，可撤销、重做或放弃。点击「应用修改」才会持久化，下一次装配开始使用，包括运行中回合的下一模型步。
切换会话或刷新页面前应先应用需要保留的修改。版本冲突时可在最新记录上复核，回退或重开日志后须重新加载。
已发出的请求无法撤回。排除针对指定来源，其他消息中独立引用的文字仍然可见。
聊天气泡和原始 Facts 保留，记录面板也能看到编辑记录。删除上下文条目不会清除本地日志。

- 系统提示、运行环境、计划、步骤提醒和失败提醒按类型覆盖，直至恢复。覆盖运行环境后，该段文字不再随环境自动更新。代码建议可以排除或恢复，内容由当前代码状态决定。
- 计划编辑只改变模型输入，Agent 的计划状态和执行逻辑保持原样。步骤提醒与失败提醒仅在触发时使用自定义内容。
- 普通消息可修改正文和角色。图片可逐个排除。工具调用与结果按模型步骤成组移动，调用 ID 和类型保持不变。
- 排除一条工具结果会移除对应调用，保留同组其余调用。隐藏结果会保留调用和占位文字，移除结果正文及附件。
- 自动和手动压缩都使用编辑后的消息及工具。可直接编辑或排除摘要，也可展开被覆盖的历史。修改被覆盖消息会使旧摘要失效，后续装配按需重新压缩。
- 模板可导入和导出自定义消息、系统与运行规则和工具排除项。导入先预览，分享前请检查私人内容。

详细字段见[编辑接口](communication.md#22-上下文编辑接口)。

## 代码建议

启用 Code Context 后，右栏「上下文」的动态提示区可预览本会话的 Go 代码建议。勾选「代码建议」并应用修改即可停用自动提示，仍可保留手动查询工具。未启用或未就绪时，原有对话和工具流程照常运行。

Prompter 在普通 Agent 步完成可见性过滤、压缩和必需提醒后，按需请求一次 [code-context.advise](../code-context/README.md#advise)。候选来自当前回合的精确代码标识和可见的文件读写结果。按模型步骤配对工具调用 ID，忽略失败、截断、隐藏、排除和手工改写的相关证据。仅传送必要标识、路径、行范围及摘要。模型目录需保留 `file_read` 与 `code_explore`，排除 `code_impact` 后也会省略变更调用方建议。

- 每次子请求超时 50 ms，无同步重试。方法缺失、停用、响应异常或超时都跳过提示。父请求取消仍正常传播。普通闲聊、最后一步、压缩辅助调用和无会话的模型请求不触发。
- 预算取压缩阈值前剩余空间与 160 个估算 tokens 的较小值。窗口未知且未设 `max_context_tokens` 时跳过。按完整条目选择，优先保留过期读段的来源序号。
- 提示以 `<code_context>` 临时消息附在请求末尾，纳入上次装配和快照哈希，不写入消息历史或运行环境。已送出建议按会话、历史代、回合和证据版本去重。预览只读取去重状态。修改上下文、压缩、回退或切换回合后重新判断。

## 上下文查看

`prompter.context.get` 返回：

- `source=live` 表示最近一次 `llm.stream` 装配的 messages/tools。每个实例最多缓存 8 个会话，每个会话保留最近一份。
- `source=derived`：缓存不存在时，从 `session.facts` 和 `tool.list` 重新派生；只读，不写 Fact。
- `source=none`：还没有装配过上下文。

上下文预览保留附件描述，省略二进制数据和内联图片地址。
省略时标记 `omitted=true`，模型输入和会话原图不变。

`usage` 取自会话最近一条 `usage` Fact：`prompt_tokens`、`completion_tokens`、`total_tokens`。
`context_window` 来自 `llm.models.list`，有真实用量时同时返回百分比。
live 视图只采用与装配 `turn_id` 一致的用量；派生视图采用最近一条 `usage` Fact。
面板顶部显示当前上下文占用。悬停、点击或聚焦用量条可查看会话累计、输入、输出及可用的缓存统计。编辑区另列文本和工具定义的 token 估算，不含未来输入、图片折算及尚未触发的动态提示。
`session_usage` 来自 [Session 的会话用量](../session/README.md#会话用量)。
面板分别展示本次输入占用和会话累计。
缓存命中计入输入，累计值不参与窗口预算。
消息正文按单条 16 KiB、总量 1 MiB 截断，并通过 `truncated` 标记。

## 会话历史

从最新页向前读取，只保留摘要未覆盖的消息。
系统提示、运行时上下文、计划、摘要和用量分别取最新记录。
同一回合内，重复的长工具输出只完整投影一次。
仅处理至少 1 KiB 且完全相同的纯文本结果。
后续结果引用首次出现的序号，保留工具调用配对。
跨页附件共用 8 MiB 内联预算。
消息编码超过 13 MiB 时，优先缩短较早的大型工具输出。
保留首尾和截断标记，Session 原文保持完整。

工具结果缺失时，仅在模型输入中标记执行状态未知。
提示模型先核实当前状态，再考虑重试。
没有对应调用的工具结果不进入模型输入。
工具标记失败或截断时，模型收到对应的文字提示。
重复失败只统计当前回合，按模型步骤匹配工具调用。
比较参数时忽略 JSON 对象键顺序和多余空白。

达到模型步数上限时，工具目录为空。
最后一步提示模型按实际结果核对交付物。
模型需区分已验证、失败和未验证的内容。
此时不再追加要求调用工具的检查点和失败提醒。

## 压缩

每次 `llm.stream` 装配出 messages 后、写入快照前检查预算。预算取 `max(最近一条 usage 的 prompt_tokens, 字符估算)`。最近一次压缩或编辑之前的 usage 已失效，只用估算。窗口取 `min(模型 context_window, max_context_tokens)`，阈值为 `窗口 × compact_threshold`。

超过阈值时：

1. 保留最近 `retain_recent_tokens`（默认窗口的 16%）对应的尾部。切点回退到最近的 user 消息，因此不会切开工具调用与工具结果的配对，也不会压缩当前回合。
2. 用嵌套 `llm.stream` 做一次辅助调用：重放当前 system、运行时上下文和被压区间，压缩指令作为最后一条 user 消息；payload 带 `purpose=compaction`，Prompter 看到该字段直接放行到 provider，避免递归。工具表随请求保留，用于复用前缀缓存。
3. 只接受 `<summary>` 块，`<analysis>` 块不落库。校验八节齐全、`Primary Request and Intent` 非空、无工具调用、比被压内容短且不超过 `compact_max_chars`。
4. 校验失败退回确定性摘要（角色 + 正文首段 + 工具名，按 `compact_max_chars` 截断）。调用出错或输出截断时保留旧摘要，不落库。
5. 追加一条 `context_compaction` Fact，`meta.covered_to_seq` 记录覆盖到哪条消息。投影时隐藏 `seq <= covered_to_seq` 的普通消息，并在原位置插入一条 user 检查点消息（preamble + `<compacted-summary>`）。旧消息仍在 Session 日志里，只是不进模型输入。
6. 压缩后估算仍高于阈值时，`meta.over_budget` 记为真并继续本轮请求，不阻断用户任务。

压缩只改变之后的模型输入。Context 面板的 `usage` 仍显示最近一次真实请求的用量，直到下一轮写入新的 `usage` Fact。

手动压缩用 `prompter.compact`，请求 `{"session_id": "s-1"}`。手动路径跳过阈值检查，但仍按同一保留预算切段；没有可压缩区间时返回 `compacted=false` 和原因。

配置项写在 `config.json`：

| 键 | 默认 | 说明 |
|---|---|---|
| `compact_enabled` | `true` | 关闭后只保留手动压缩 |
| `max_context_tokens` | `0` | 非 0 时作为窗口上限；0 表示使用模型配置 |
| `compact_threshold` | `0.8` | 触发阈值占窗口比例，取值 0 到 1 |
| `retain_recent_tokens` | `0` | 保留尾部 token 数；0 表示窗口的 16% |
| `compact_max_chars` | `12000` | 摘要最大字符数；模型摘要超限也退回确定性摘要 |
| `max_context_images` | `4` | 模型上下文中保留的最近工具图片数，范围 0～16；0 使用默认值 |

## Skills

- `skills_global_dir`：全局目录，绝对路径。
- `skills_workspace_dir`：workspace 内相对目录，默认 `.liteharness/skills`。
- 扫描 `<skills-dir>/<name>/SKILL.md`；frontmatter 读取 `name`、`description`，正文不主动注入。
- 初始只把 name/description 渲染到 runtime context；模型用 `skill_read` 加载完整 SKILL.md。
- workspace skill 覆盖同名 global skill；同一层重复名记为诊断。
- 两个目录都为空时，回退到旧配置的静态 `skills` 列表（只显示描述，不提供 `skill_read`）。

## MCP

server 配置使用 Claude 的 `mcpServers` 结构，直接写在 `config.json` 顶层：

```json
{
  "mcpServers": {
    "filesystem": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "."],
      "env": {"KEY": "value"}
    }
  }
}
```

- `mcp_enabled` 默认开启，只在需要全局停用时写成 `false`；`mcp_timeout_ms` 是全局超时。
- `command`、`args`、`env` 与 Claude 配置一致；`type` 省略时按 stdio 处理，`url`/`headers` 会被解析。
- 当前只实现 stdio。`type` 为 `http`/`sse` 的 server 保留在配置中并显示 `error`，不影响其他 server。
- 启用且有 `command` 的 stdio server 会启动子进程，完成 initialize、`tools/list`，然后进入 connected。
- runtime context 只列 connected server 和工具名；模型通过通用 `mcp_call` 调用。
- `mcp_call` 参数：`server`、`tool`、`arguments`。
- server 状态、工具和错误显示在底部 MCP / Skills 面板；JSON 配置也在该面板编辑。
- 旧的 `mcp_servers` 数组、server 内的 `name` 和 `transport` 字段不再接受，插件启动时报配置错误。
- 可选扩展字段：`description`、`enabled`、`cwd`、`timeout_ms`、`tools`。
- 当前不实现 HTTP transport、per-tool 工具定义和自动重连；配置保存或 `resources.refresh` 会重连。

## 运行时策略

runtime context 除环境、Skills 和 MCP 外，固定包含以下策略段：

| 段落 | 内容 |
|---|---|
| `## Task plan` | 多步任务先 `update_plan`；状态变化时给用户一行进度；最终逐项核验 |
| `## Stages and acceptance` | 把需求和交付物转成验收项；检查、实现、验证后再交付 |
| `## Tool discipline` | 只用目录内工具；不可用或重复失败时换方案；文本工具不读图片 |
| `## Visual verification` | 能看见截图时先检查再声明完成；否则说明跳过了哪些视觉验证 |
| `## Environment discovery` | 先看 workspace；避免全盘递归搜索；命令 quoting 失败时换调用形式 |
| `## GUI automation` | 窗口句柄随调用变化；优先窗口/区域截图；使用截图坐标映射；注意子进程回收 |
| `## Vision` | 按 `llm.models.list` 的 `capabilities.vision` 告知模型图片是否可见；不可见时禁止用浏览器/HTML 继续尝试看图 |

两个按需段落：

- `## Checkpoint` 由 Agent 通过 `meta.budget.checkpoint` 提供预算提醒，Prompter 负责措辞。
- `## Failure guard`：Prompter 从当前 turn 的 message / tool Fact 计算；连续 3 次失败、同一调用失败 2 次、单一工具失败至少 3 次，或累计失败至少 3 次时出现。守卫附带最近 3 次失败调用的参数与输出摘要（压缩成单行并截断），让模型直接看到具体命令和错误。守卫在 turn 内保持粘滞，不因单次成功消失；但连续 2 次工具调用成功后累计计数清零，避免长 turn 里历史失败一直触发。

Prompter 另检查本轮最近四个完整工具步骤。
连续三步相同，或两步交替重复两次时，提示复用结果或换一种检查方式。
比较工具名、参数、结果文本和截断标记，忽略调用 ID 的变化。
一组并行调用按一步计算。失败、缺失或带附件的结果不触发重复提醒。
提醒不阻止调用，也不缓存执行结果。

倒数第二步提醒模型优先完成交付或关键验证。
最后两步提示本轮未完成的计划序号、最近一步的失败和截断数。
最后一步只要求依据现有证据回答，不再建议调用工具。

检查点与失败守卫以一次性 user 消息附在模型请求末尾。
它们不进入会话历史，也不触发 `runtime_context` 重写。

图片预算：投影 messages 时只保留最近 `max_context_images` 张工具图片，更早的工具图片替换为一行省略说明；用户附件不裁。Session 中的原图不受影响。
MCP 提示预算：每个 server 在 runtime context 最多列出 12 个工具名，其余以 `+N more` 表示；工具定义本身仍按目录进入模型 tools 列表。MCP 段落同时提示“只在任务领域匹配时使用，不要用它探索”。

## UI

上下文、编辑器、MCP / Skills 面板和设置字段跟随[平台界面语言](../../ARCHITECTURE.md#插件界面国际化)。系统提示词、实际上下文、工具定义和 MCP JSON 保持原文。

| 组件 | slot | 说明 |
|---|---|---|
| `prompter-context` | `right` | LLM 可见上下文：用量摘要、消息、工具和快照 |
| `prompter-resources` | `bottom` | 底部 dock 按钮；点击打开浮层，查看状态和 MCP JSON 配置 |

`prompter-resources` 声明 `static overlay`，不参与 slot tab 分组。
组件通过 `setData` 接收轻量状态推送，通过 `resync()` 重新拉取完整数据。
完整 messages 不放进 `ui.state`。
回合结束后 Session Chat 广播 `liteharness:turn-settled`，Context 面板据此刷新用量。
Context 面板提供上下文与快照视图。返回 `experimental` 标记时还会展示自由组装和工具启停标签。没有装配缓存时显示推导结果。
上次装配只读，可以展开正文、思考过程和工具调用。Provider 还会处理图片和协议字段，历史思考过程不会写入 OpenAI 请求正文。
Context 面板消费 Session UI 的 `liteharness:session-changed` 信号。
切换会话后，面板只请求当前会话的上下文，不再展示上一个会话的缓存。
面板挂载时会广播 `liteharness:session-request`，向 Session UI 查询当前活动会话。

## Facts

| 类型 | Role | 内容 |
|---|---|---|
| `system_prompt` | `system` | 静态轨全文，`meta.hash` 记录内容哈希 |
| `runtime_context` | `user` | `<runtime_context>` 包裹的环境、skills、MCP |
| `context_compaction` | `host` | 检查点正文与 `covered_to_seq`；投影为一条 user 消息 |
| `context_overrides` | `host` | 当前会话全部自定义项及顺序，取最新一条，按[分支继承规则](../session/README.md#回退与分支)处理 |
| `plan` | `host` | 最新任务计划；投影为一条 user 消息，正文用 `<plan>` 包裹 |
| `context_snapshot` | `host` | 本次实际送出的 surface seqs、hash、消息数；不投影 |
| `compaction_usage` | `host` | 摘要调用上报的用量，校验失败也记录 |
| `usage` | `host` | Agent 写入的真实用量；Prompter 只读，不投影 |

运行时上下文固定包含 `## Task plan`、验收门、工具纪律、视觉验证、环境发现和 GUI 自动化规则。
步骤提醒与失败提醒按需追加为一次性消息。
最新 `plan` 置于历史末尾、步骤提示之前。
计划更新时，之前的消息前缀保持不变。
压缩时计划不作为用户回合的切点。
默认运行环境正文变化时才写入新的 `runtime_context` Fact。

## 配置

`config.json` 可选；缺省使用内嵌的 `config.example.json`。

- `prompt_sections`、`skills`、`mcpServers`、压缩配置：写在 `config.json` 里。
- `skills_global_dir`、`skills_workspace_dir`、`mcp_enabled`（默认开启）、`mcp_timeout_ms`、`max_context_images`：通过 settings 修改，下一次调用生效。
- 压缩配置通过 `config.json` 修改；settings 保存时保留这些字段。
- `mcpServers`：通过底部面板的 JSON 编辑器修改，结构与 Claude 配置一致。

`prompt_sections` 仍在进程启动时读取。

## 失败行为

- 配置非法：插件启动失败，消费链回落到 Provider。
- Skills/MCP 单项错误：写入 resources 状态，不阻断其他资源。
- 未注册 `tool.list` 时使用空工具目录。其他工具目录错误、会话读取、渲染或装配失败会返回错误。
- UI 状态推送失败（例如没有浏览器连接）忽略。

## 非职责

不持有会话历史；除压缩辅助调用外不调用模型；不定义模型 provider；不做 MCP HTTP。
压缩只影响模型输入，不删除 Session 中的原消息。
