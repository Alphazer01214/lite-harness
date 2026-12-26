状态：当前实现

# Agent

Agent 接收 WebUI 输入，通过 `session`、`llm` 和 `tool` 能力驱动回合。基础对话无需安装或启动 Prompter。

## 方法

| 方法 | 说明 |
|---|---|
| `loop.turn` | 执行一轮用户请求的 Agent Loop |
| `loop.cancel` | 取消当前会话的执行 |
| `agent.settings.get` | 读取 Agent 设置 |
| `agent.settings.save` | 保存 Agent 设置 |
| `plan.info` | 返回 `update_plan` Tool 定义 |
| `plan.update` | 更新当前会话的任务计划 |
| `plan.get` | 读取当前会话的最新计划 |

`loop.turn` 接收 `workspace`、`session_id`、`user_input` 和 `model`。
`compact_result` 保留流式事件，只返回末步答复。
`final_only` 用于仅消费最终文本的调用方。
此模式省略启动、进度和文本事件。
两种模式均返回 `assistant_count`，并照常写入完整历史。
`max_concurrent_tools` 限制同一实例的普通工具并发，默认 32。
该额度与单步并行度同时生效。
委派不占普通工具额度，防止父子互相等待。
未传 `workspace` 时，模型和工具沿用 Session 返回的工作区。
已有会话沿用当前模型，也可在发送时切换。
忙碌会话拒绝新回合时保留原模型。
回退请求先校验附件，再回退并写入新的 `turn_start`。

## Agent Loop

Agent 按 `max_steps` 执行模型与工具循环。

1. 读取 `session.messages` 和可用的 `tool.list`，将基础消息、工具定义、模型选择和回合元数据发给 `llm.stream`。
2. 将助手消息写入 Session。
3. 响应带 `usage` 时追加一条 `type=usage` 的 Fact。
4. 没有 `tool_calls` 时返回最终回答。
5. 有 `tool_calls` 时按批次调用 `tool.call`。
6. 将工具结果写成 `role=tool` 的 message Fact。
7. 工具结果落库后继续下一轮模型调用。

达到 `max_steps` 时只接受最终回答。
若模型仍请求调用工具，返回 `max_steps_exceeded`。
仅有推理、没有正文、附件或工具调用时，返回 `llm_upstream_error`。

## 工具并行

`tool_parallelism=auto` 时，同一模型步内的连续安全调用并发执行；其他调用形成屏障，单独执行。
工具结果始终按 `tool_calls` 原顺序写入 Session，与完成顺序无关。
模型省略调用 ID 时，按整个模型步的调用顺序补齐。
并发上限由 `max_parallel_tools` 控制。
每批结束后依次保存结果，再开始下一批。
每个结果独立写入，避免多个大结果挤进同一帧。
取消时停止调度新工具，已返回的结果仍会尝试保存。
每批保存结果共用 5 秒超时。
并行执行出现致命错误时保留触发取消的原始错误。

默认安全集是 `file_read`、`file_glob`、`file_grep` 和 `subagent`。
`shell_execute`、`python_execute`、`mcp_call`、`file_write` 和 `file_edit` 默认串行。
`subagent` 并行时会共享同一个 workspace；只应并行相互独立、不会同时修改同一批文件的任务。

`serial` 模式完全保持旧的逐调用行为。

## 软预算检查点

Agent 在每个模型步把 `budget` 放进 `llm.stream` 的 `meta`：
`step`、`max_steps`、`elapsed_ms`，以及可选的 `checkpoint` 触发原因。
触发时机：

- 每 10 步；
- 达到步数预算的 50% 和 90%；
- 剩余不超过 3 步；
- 运行时间达到 10、20、30 分钟。

同一检查点在一个 turn 内只触发一次。Agent 只产出原因字符串，Prompter 把它作为一次性消息附加到本次模型请求，不写 runtime context。
计划存在未完成项时，检查点会附带“计划已 N 步未更新”的提醒，要求调用 `update_plan`。
默认在每个模型步开始时发出 `loop.progress` 事件。
事件携带 `step`、`max_steps`、`elapsed_ms` 和计划完成数。
Session UI 在聊天状态中显示“第 N/M 步 · 计划 x/y”。

### 重复操作检查点

在插件中心的 Agent 设置或 `config.json` 中分别配置两个非负整数。0 关闭对应规则。旧配置缺少字段时使用默认值，修改后从下一回合生效。

| 字段 | 默认值 | 连续计数的单位 |
|---|---:|---|
| `checkpoint_repeat_steps` | 8 | 连续 N 个模型步骤执行完全相同的有序工具调用并得到相同结果 |
| `checkpoint_repeat_errors` | 3 | 同一工具连续 N 次返回相同错误，允许参数不同，成功或不同错误会重新计数 |

第一步或第一次错误计为 1。工具调用按模型声明顺序比较，忽略调用 ID、JSON 对象键顺序和并发完成顺序。结果比较正文、附件、错误标志、错误码和截断标志，忽略耗时等运行元数据。例如连续两步都按顺序读取 A 和 B 且结果相同，步数阈值为 2 时第三步请求收到提醒。单步中三个相同的工具错误可触发错误规则。

同一段连续重复只在达到阈值时触发一次，多条规则命中合并到下一次模型请求的 `budget.checkpoint`。仅在本轮内保留计数和摘要，提醒不含参数或错误正文。规则不打断在途请求，不触发重试，也不另写计划或历史。当前可分别启用预设条件和调整阈值，不执行用户脚本。

## Plan

Agent 通过 `plan` Capability 暴露 `update_plan` 工具。
`plan.update` 接收 `items` 和可选 `note`，写入 `type=plan` 的 Fact。
Fact 的 `role` 为 `host`，`meta` 包含 `items`、`note` 和 `turn_id`。
`items` 状态为 `pending`、`in_progress` 或 `completed`。
条目和备注上限分别为 200 和 1000 个 Unicode 码点。
省略或重复的条目 ID 会避开显式 ID，按位置分配可用编号。
同一活动回合再次提交相同条目和备注时，直接返回已有计划。
这类重试不追加计划 Fact，也不重置计划变更步数。

最新 `plan` Fact 由 Prompter 注入模型上下文。
Agent UI 提供 `agent-plan` 组件，挂载在 bottom slot。
计划面板、状态标签和设置表单跟随[平台界面语言](../../ARCHITECTURE.md#插件界面国际化)。计划条目、备注和模型指令保留原文。
入口是按钮而不是常驻列表，与子代理 / MCP 面板一致：

- 有活动计划时，Host 顶栏显示「任务计划」按钮。
- bottom dock 同样显示「任务计划」按钮。
- 点击任一按钮都会展开同一个原生 dialog。

组件通过 `liteharness:session-changed` 跟随活动会话，收到计划变更或回合结束信号时调用 `plan.get`，不依赖 Session UI 的内部 store。
组件发布 `liteharness:plan-state` 供 Host 顶栏显示进度，并监听 `liteharness:plan-open` 打开 dialog。
top slot 由 Host 保留，插件组件不能挂载。

`plan.update` 只记录计划，不改变 Agent Loop。

## 计划门

当模型给出最终回答（没有 tool_calls）而本 turn 的计划仍有 `pending` 或 `in_progress` 项时，
Agent 会插入一次“最终回答被拦截”的检查点并继续循环：
模型需要完成剩余项，或调用 `update_plan` 如实记录已完成/受阻状态。
同一 turn 只拦截一次，避免死循环；旧 turn 的计划不会拦截新 turn。
拦截发生在写入助手消息之前，保留本步用量。
草稿可能在流式输出时短暂可见。
它不会进入会话历史，也不会出现在 `loop.turn` 返回的消息中。

## Usage

`usage` Fact 的 `role` 为 `host`。
`meta` 包含 `turn_id`、`step`、`model`、`prompt_tokens`、`completion_tokens` 和 `total_tokens`。
每次模型调用记录一条；供应商未返回 `usage` 时不写 Fact。
命中数据随 `cached_tokens` 写入，保留零值。
Agent 不估算 token。

## 下游请求

每步从 `session.messages` 取最新一页（最多 128 条，另受 Session 分页字节限制）。基础消息保留有序的工具调用和相邻匹配的结果，跳过没有配对的记录、展示用思考内容和已省略的附件。当页面只剩本轮中间步骤时补上当前用户输入。Agent 只使用 `tool.list` 返回的名称、说明和参数定义。最后一步或未注册 `tool.list` 时不提供工具。

`llm.stream` 的 `meta` 包含 `session_id`、`turn_id`、`workspace`、`model` 和可选的 `budget`。
可选的 [Prompter](../prompter/README.md) 通过 Consumer 改写请求。停用后 Provider 直接使用基础历史和工具目录，Prompter 的上下文编辑、排除、压缩及检查点提示不会生效。已排除的历史消息仍在 Session 中，停用前需考虑它们可能再次出现在模型输入中。

助手消息的 `text`、`reasoning` 和 `tool_calls` 都写回 Session。
工具结果保留 `tool_call_id`、`is_error`、`truncated`、`meta` 和图片 `files`。
`files` 只接收 `image/*`，单张不超过 5 MiB，最多 4 张。

## Settings

| 字段 | 说明 |
|---|---|
| `max_steps` | 一次 `loop.turn` 的模型调用次数上限，正整数 |
| `tool_parallelism` | `serial` 或 `auto`，默认 `auto` |
| `max_parallel_tools` | 同时执行的工具数上限，默认 4，范围 1～8 |
| `parallel_safe_tools` | 可并行的工具名列表，默认 `file_read`、`file_glob`、`file_grep`、`subagent` |

设置持久化到插件目录的 `config.json`。
`parallel_safe_tools` 目前只支持配置文件修改，不在设置表单中展示。
保存设置时会保留未提交的字段。

