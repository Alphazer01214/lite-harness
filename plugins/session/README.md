状态：当前实现

# Session

Session 保存工作区、会话元数据和事实记录。

## 界面语言

历史、聊天和记录面板跟随[平台界面语言](../../ARCHITECTURE.md#插件界面国际化)。切换语言时保留输入草稿和当前会话。已有会话标题、消息、附件、工具输出和导出的原始 Facts 保留原文。

## 工作区管理

在会话侧栏选择工作区。点击文件夹图标可添加目录，铅笔图标可修改显示名，垃圾桶图标可确认移除当前工作区。

- `workspace.create` 接受服务端已存在目录的绝对路径 `path` 和可选的 `name`，也可在界面中使用服务端的目录选择器。路径解析符号链接后作为唯一标识。重复添加会选中已有工作区。
- `workspace.update` 按 `path` 修改非空显示名 `name`，磁盘目录和会话归属不变。
- `workspace.delete` 按 `path` 从列表移除工作区，保留目录、文件和所有会话。移除当前项后，自动选中最近更新的剩余工作区。移除最后一项后清空当前选择。
- `workspace.list` 返回可见工作区和当前路径 `selected`。`workspace.select` 按路径切换，`workspace.current` 返回当前项。

注册表 `sessions/workspaces.json` 的 v3 格式兼容读取 v1 和 v2，并记录已移除项。重启扫描历史会话或后台创建会话时，已移除的工作区保持隐藏。重新添加同一目录可恢复原会话，未填写名称时沿用原显示名。移除工作区不会取消运行中的回合。

## 创建与初始 facts

`session.create` 可带 `facts`。
Session 在建日志后、注册会话前按序写入这批事实。
写入失败时删除刚创建的文件并返回错误。
Session 只要求 `type` 非空。
会话统计从已保存的事实派生，保留原始记录。

## 会话用量

`session.info` 和 `session.list` 的会话项提供 `session_usage`。
没有有效用量记录时省略此字段。
聊天标题栏展示累计用量和缓存命中率。

| 字段 | 说明 |
|---|---|
| `requests` | 已上报用量的调用次数 |
| `prompt_tokens`、`completion_tokens` | 累计输入、输出 |
| `total_tokens` | 累计总量，单次缺失时用输入加输出 |
| `cached_tokens` | 累计缓存命中量，已包含在输入中 |
| `cache_prompt_tokens` | 有有效缓存数据的调用的输入总量 |
| `cache_hit_percent` | 命中量除以上一项的百分比，保留一位小数 |

分母为零时省略缓存字段。明确上报零命中时显示 0%。
`session.info.latest_usage` 单独返回最近的常规请求用量。
统计包含 `usage` 和 `compaction_usage`，后者只影响累计。
追加成功后增量更新，重启和回退时按保留历史重建。
分支计入复制的历史，各会话独立统计。
父会话不合并子会话的后续消耗。

## 会话模型

`session.create` 可写入 `model`。
`session.info` 和会话列表返回该字段。
`session.info` 和会话列表同时返回 `message_count`，它统计可投影为聊天气泡的 message Facts。
已有会话可通过 `session.update` 切换模型。
模型设置保存后，新会话使用最新默认模型。当前会话已手选且仍在目录中的模型优先于默认值。
发送 `loop.turn` 时把所选模型 ID 写入 `model`。

## 运行期元数据

Session 写入后通知 `chat` Mount。
每 100 ms 合并一批已变更的会话摘要和删除标识。
积压超过 256 个会话或 1 MiB 时请求重新同步。
`revision` 表示当前历史内的写入版本。
`history_id` 在回退或重开日志时改变。
`session.info` 和 `session.list` 均返回这两个字段。
`session.facts` 也返回 `history_id`。
`session.append` 可选传入 `expected: {history_id, revision}`。版本检查和整批追加在同一把锁内完成，不匹配时返回 `session_conflict`。
空闲一分钟后释放日志句柄，保留偏移索引。
后台会话只更新摘要，前台会话才补读详情。
消息或 Facts 增加时，按 `after_seq` 连续读取增量。
追平后统一更新总数，并保留已加载的历史。
回退时重新加载快照，避免复用旧序号。
当前页面暂存最近两个已打开的会话窗口。
切回时校验工作区和历史标识，先显示缓存再补读增量。
完整 Facts 页可直接生成消息列表，避免重复传输图片。
记录面板折叠附件数据，复制和导出仍使用原记录。
已完成的工具调用和工具结果因此在回合结束前就能显示。
新持久化的助手消息会从本地 draft 中剥掉对应前缀，避免与流式文本重复。

## 跨组件刷新

回合结束（完成、失败、取消或恢复调用收尾）后，Session Chat 广播 `liteharness:turn-settled`。
事件 `detail` 包含 `session_id` 和 `status`。
Context 面板据此刷新真实 token 用量。

当前活动会话或所选模型变化时，Session UI 广播 `liteharness:session-changed`。
事件 `detail` 包含 `session_id`、`workspace` 和 `model`。
活动会话包括选中会话、新建会话、恢复标签和删除后的回退。
其他插件的面板消费该信号，按会话刷新自己的视图。

晚于信号挂载的组件可以广播 `liteharness:session-request`。
Session UI 收到后立即重播当前活动会话，避免挂载顺序导致状态缺失。
其他面板可广播 `liteharness:session-prepare`。空白标签页空闲时，Session Chat 会按当前工作区和模型提前创建会话并选中，便于首轮发送前编辑。

## 刷新与运行态恢复

WebSocket 上的后台回合仅订阅结果。
切回前台后按已收到的序号恢复事件。
重连后重新校准会话列表和当前会话。
子会话变更通过 `liteharness:child-summary` 通知活动父会话的面板。
Host 在回合结束后短期保留回放。
刷新后 Session Chat 调用 `Lite Harness.listCalls()`，找出 `loop.turn` 的运行中调用。
`Lite Harness.watchCall()` 重放已缓冲的 `started` 和 `chunk` 事件，恢复运行标记、已用时间与在途文本。
停止按钮继续走现有 `loop.cancel`。
请求里没有 `session_id` 的新会话，在重放收到 `started` 后绑定到真实会话。
Call 结束时，`/bridge/ui` 的 `call` 生命周期或 attach 的 `result` 触发消息刷新并移除本地 draft。
Host 重启或调用记录消失时，恢复出的本地 turn 会被收尾，不会长期显示“生成中”。
缓冲被截断时，draft 状态显示“部分输出未恢复”，完整步骤仍以持久化消息为准。

## 会话选项卡

Session Chat 顶部显示已打开会话的选项卡。
新建会话标签在第一次 `loop.turn` 返回 `session_id` 后替换为真实会话。
标签状态按工作区保存在 `sessionStorage`。
刷新后恢复标签和当前标签。
「关闭全部标签」只关闭空闲标签，保留运行中或正在停止的回合。关闭标签不会删除历史会话。

## 从其他面板发送

Session Chat 监听窗口事件 `liteharness:session-send`。发起方在用户确认预览后提供 `text`、`workspace`、`sessionId` 和回调 `respond`。工作区和会话须与当前选择一致。存在运行中的回合、回退标记、草稿、附件或排队追问时，Session 返回提示，保留原输入。接受后按当前模型发起正常回合，并切换到对话页签。回调的空字符串表示请求已受理，后续执行结果在对话中显示。

## 会话树

Session History 调用 `session.list` 时带 `include_subagents`。
顶层会话按置顶和时间分组。
`origin=subagent` 的子会话按 `parent_session_id` 嵌套在父会话下，并带有“子代理”标记。
父会话行显示子会话数量，可用行首箭头展开或收起。
子会话可以单独打开，查看自己的消息和 Facts。
子会话按创建时间正序排列。
搜索匹配会话标题，命中子会话时保留其祖先路径。
按 Enter 打开首个标题匹配项，按 Esc 清除搜索。
窄屏下新建或选中会话后自动显示主视图。
子会话行不提供置顶操作。
父会话的 `subagent_spawned` / `subagent_finished` Facts 仍保留 `child_session_id`，可追踪派发关系。

## 回退与分支

聊天区跟随最新消息时，调整窗口或输入框大小会保持在底部。
向上翻阅历史时，可用「回到最新」恢复跟随。

鼠标悬停或键盘聚焦用户消息时显示两个操作。
窄屏和触屏设备常显这两个操作。

- 重新开始：下一次 `loop.turn` 带 `rollback_seq`。agent 调用 `session.truncate`
  就地回退到边界消息，继承指定状态后记录新输入。被丢弃的分支不保留。
- 由此分支：调用 `session.fork`，把该消息为止的 facts 复制为新子会话。
  原会话保持不动，父会话 meta 登记分支列表。

两个操作的边界都必须是 user message，保证工具调用与结果成对保留。
两者均允许非消息类 `role=host` 状态记录设置 `inherit_on_branch=true`。
边界之后每种类型只继承最新一条标记记录的正文与元数据，追加在保留历史之后。
`inherited_through` 记录可引用的最大原始序号，多次回退取较小值。状态所属插件须忽略超出边界的旧引用。
普通消息、用量和执行记录沿用原有边界。继承状态的元数据会保存在日志中。
运行中的 turn 不能回退。
回退提示会显示目标消息摘要。在输入框按 Esc 可取消回退并保留草稿。

## 会话内切换模型

回合空闲时可切换模型。切换后的模型随下一次发送下发，
agent 检测到与 `session.meta.model` 不一致时调用 `session.update` 写回。
之后的 prompter 装配、compact 预算都跟随新模型。

## 排队追问

会话建立且正在生成时，按 Enter 或点击「排队」可追加纯文本追问，Shift+Enter 换行。
每条追问在上一轮成功后作为独立回合依次发送，使用发送时的会话模型。带图片的草稿需手动发送。
可随时暂停、移除待发项，或在输入框为空时「取回」编辑，取回会暂停剩余队列。

切换会话、回退、停止、失败或断线恢复都会暂停队列。确认后点击「继续发送」即可恢复。
待发文本按会话保存在当前浏览器标签页的 sessionStorage 中，刷新后需要手动继续。
存储不可用时仅保存在内存中。恢复中的回合需先结束才能继续发送。

## 回合终态

流式正文和推理草稿按模型步分开显示。
进入下一步后，前一步只显示已写入会话的内容。
迟到的旧进度和旧消息不会覆盖当前步骤的草稿。

Session Chat 根据 `turn_end` 事实渲染失败和取消终态。
失败回合显示稳定错误码、友好文案和重试按钮；原始错误只在“查看详情”中展示。
失败回合只在聊天区内联展示，不再同时弹出顶部 banner。
重试会重发该回合的用户输入，不清空输入框草稿。
取消回合显示“本轮已取消”，并保留已经写入的助手消息。


## 消息 reasoning

message fact 可保存 `reasoning`。
`session.messages` 把它随助手消息返回。
Session Chat 将同一回合的思考过程和工具调用汇总为可展开的时间线，最终回答单独显示。摘要展示调用次数、可用的回合耗时及失败次数。展开后可按步骤查看思考过程和工具结果。
思考正文首次展开时才做 Markdown 渲染；超过 32 KiB 默认只渲染前 32 KiB。
运行中的推理正文最多写入 32 KiB DOM，超出后提示“显示已截断”。
生成中的推理 summary 会附加“生成中”和已用时；长时间只推理时提示可停止后重试。

## 工具消息

message fact 可保存 `tool_calls` 和 `tool_call_id`。
Agent 用 `role=tool` 的 message Fact 保存工具结果。
工具结果的 `is_error`、`truncated` 和 `meta` 保留在 Fact 中。
工具结果携带的图片 `files` 会在工具卡片里直接显示缩略图，点击可放大；原图随 Fact 持久化。
工具结果按相邻模型步骤配对，允许后续步骤复用调用 ID。
卡片优先读取结构化错误和截断标记。
聊天区按已加载的消息显示当前步骤等待的工具。
回合结束后，未配对的调用显示“未收到结果”。

## 大输出与长会话

Session 以 JSONL 保存记录，打开时重建内存偏移索引。
追加和回退同步更新索引，分页只解析命中的行。
回退时先写入并同步临时文件，再替换旧日志。
恢复时隔开未换行的末行，保留原始内容。

`session.facts` 和 `session.messages` 在 `limit > 0` 时分页。
每页按原始记录大小限制在 8 MiB，超大的单条记录单独返回。
无游标时返回最新页，按最小序号传 `before_seq` 读取更早记录。
传正数 `after_seq` 时，按最大序号继续向后读取。
`has_more` 表示当前方向仍有数据。
`next_seq` 是下次写入的序号。

Session Chat 对工具消息正文按 8 KiB 截断。
截断时显示省略字符数和“展开全文”按钮。
展开后才把完整正文写入 DOM。

Session Chat 默认渲染最近 80 个时间线条目。
Session Trace 默认渲染最近 200 条 Facts。
顶部“加载更早”按钮扩大窗口，并保持当前滚动位置。

## Facts 复制与导出

Session Trace 支持逐条多选 facts。
全选只作用于当前筛选结果。
复制和导出只包含已选 facts。
两者使用相同的 JSON 内容。
JSON 包含 `session_id`、`exported_at`、`fact_count` 和 `facts`。
