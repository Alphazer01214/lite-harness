状态：当前实现

# Agent 长任务执行与会话恢复技术日志

日期：2026-12-13
范围：pluginsdk、Agent、Session 与 WebUI、Prompter、LLM OpenAI、Subagent、评测采集器。
基线：`c4f556421bb4`。
实现提交：`7974cfbea3fd`。

## 1. 背景与目标

本轮沿着一次长任务从发起到交付的路径排查问题。
用户在生成期间需要能继续输入、停止任务或切换会话。
工具调用中断后，模型需要知道哪些操作已有结果。
回合结束时，界面、历史记录和子代理返回值应当一致。

1. 事件积压时保留调用终态，区分模型正常结束与意外断流。
2. 长会话按需读取，回退后能用同一序号继续追加。
3. 允许用户排队追问，避免断线后自动执行积压指令。
4. 识别工具重复调用，让最终答复反映已完成和未验证的工作。

## 2. 决策记录

| 决策点 | 结论 | 原因 |
|---|---|---|
| 平台边界 | 保持 Host 和 Frame 协议不变，不新增第三方依赖 | 插件可通过现有能力、事件和会话记录完成协作 |
| 会话持久化 | 沿用 JSONL，打开时重建内存索引 | 避免维护第二份持久化数据及其迁移逻辑 |
| 中断后的工具 | 保存已有结果，缺失结果标记未知 | 工具可能已经执行，自动重放可能重复产生副作用 |
| 运行中的追问 | 由 Session UI 按会话排队，每条发起独立回合 | 不修改正在执行的模型请求，用户能撤回待发内容 |
| 重复探索 | 提供一次性提示，保留工具调用能力 | 轮询与复查也可能多次得到相同结果 |
| 计划检查 | 每回合最多拦截一次，保留模型用量 | 防止计划未更新导致循环，也保留真实调用成本 |

## 3. 问题清单与根因

### 3.1 工具完成后仍缺少结果

SDK 原先把 Event 和 Response 放入同一有界队列。
队列已满时，非阻塞写入可能丢弃最终 Response。
另一个缺口出现在 Agent 内部。
若等所有工具结束后再写入，后续取消会影响先前批次。

### 3.2 长会话漏读与回退风险

首页返回最新一批记录，`next_seq` 却指向下一次写入。
采集器把它当作翻页游标，因而可能漏掉较早的数据。
前端只拉一页就更新总数，也可能掩盖尚未拉取的增量。

旧回退流程先清空原日志，再写入保留的内容。
清空与写入之间发生异常时，原日志无法直接恢复。
另一个问题是未换行的末条记录会与下一条追加内容拼接。

### 3.3 新回合被旧回合清理

同一会话连续发送时，两次请求会复用同一个会话键。
旧回合结束后还要异步刷新列表和正文。
如果这时已开始下一轮，按键删除会误删新回合。
模型步骤复用调用 ID 时，跨步匹配也可能串用工具结果。

### 3.4 过早的答复进入历史

原先在写入助手消息后才检查未完成计划。
即使检查拦下答复，下一步仍能读到这份草稿。
子代理向前查找非空文本时，也可能误取较早的进度说明。

### 3.5 调用成功但任务没有进展

已有失败提醒依赖工具结果的错误标记。
重复检查同一对象时，工具可能每次都成功且输出相同。
这类重复消耗步数，却不会触发失败提醒。

## 4. 设计与实现

### 4.1 取消时保留可核实的结果

假设用户在并行工具执行期间点击停止。
一个工具已返回，另一个工具还没有可用结果。
如果两者都从历史中消失，下一轮就可能重复执行已有副作用的操作。
这次修改分别处理了三个环节。

1. Agent 停止调度后续工具，尽量保存已返回的结果。
2. Session 保留原始记录，聊天面板显示哪些调用未收到结果。
3. Prompter 在模型输入中标记未知结果，提示先核实状态。

缺失记录无法证明操作是否发生。恢复流程不会自动重放这次调用。
相关回归用例见 [工具循环测试](../../../plugins/agent/tool_loop_test.go)、
[历史装配测试](../../../plugins/prompter/history_test.go) 和 [工具状态测试](../../../plugins/session/ui/tool-state.test.js)。

### 4.2 调用与流式响应

| 故障场景 | 处理方式 | 验证入口 |
|---|---|---|
| Event 缓冲已满，最终 Response 可能丢失 | SDK 独立保存终态。调用方先消费已入队事件，再读取结果。 | [SDK 测试](../../../pluginsdk/plugin_test.go) |
| 上游在工具参数传输中断开 | 检查 SSE 数据和结束标志，拒绝不完整的工具调用。 | [模型适配测试](../../../plugins/llm-openai/functions_test.go) |
| 模型因输出上限停止 | 单独报告输出超限，区分 Token 上限和传输错误。 | [模型适配说明](../../../plugins/llm-openai/README.md) |
| 并行工具先后返回或中途失败 | 按调用顺序逐条保存，每批共用 5 秒保存时间。保留最初的致命错误。 | [并行测试](../../../plugins/agent/parallel_test.go) |

终态独立保存解决了缓冲满时的响应丢失。
中间 Event 仍可能丢失，聊天面板需要按会话记录校准。

### 4.3 长会话、回退与上下文

**会话读取。** [Session](../../../plugins/session/README.md) 继续使用 JSONL 作为持久化记录。
打开会话时重建内存偏移索引，分页时只解析命中的行。
带数量限制的请求另有 8 MiB 原始记录预算。
单条记录过大时可以独占一页。
索引随记录数增长，首次打开仍需扫描日志。

**回退与恢复。** 先校验附件，再按指定用户消息回退。
保留内容写入同目录临时文件，同步后替换旧日志。
恢复时隔开未换行的末条记录，避免损坏下一次追加。
回退后前端重载快照，避免把复用的序号误判为旧消息。

**游标方向。** 聊天面板通过 `after_seq` 追平增量。
读取旧记录时，按本页最小序号传入 `before_seq`。
`next_seq` 表示下次写入的序号。
[评测采集器](../../../eval/README.md) 也改为从最新页向前读取。
步数、用量和工具错误按会话累计，终态取最新的 `turn_end`。
采集器检测到游标停滞时报告错误，并保留已有统计。

**模型输入。** [Prompter](../../../plugins/prompter/README.md) 跳过摘要已覆盖的消息。
各页附件共用 8 MiB 内联预算。
消息编码超过 13 MiB 时，优先缩短较早的大型工具输出。
保留首尾和截断标记，原始会话内容保持完整。
这些预算不能保证任意单条超大记录都能通过传输限制。

### 4.4 任务执行与收尾

- **每步可见。** [Agent](../../../plugins/agent/README.md) 在每个模型步开始时报告进度。
  忙碌会话拒绝新请求时，保留原回合使用的模型。
  模型省略调用 ID 时，按整步的调用顺序补齐。
- **减少重复探索。** 相同工具步骤连续出现三次时提醒模型复用证据。
  两个步骤交替重复两次也会触发提醒。
  比较参数和文本结果，忽略 JSON 对象键顺序与调用 ID 变化。
  并行调用按一组计算，保留正常轮询和复查能力。
  失败、缺失和带附件的结果排除在重复判断之外。
- **纠正失败策略。** 失败提醒只统计当前回合。
  同一调用反复失败时，展示去重后的近期错误摘要。
  连续成功两次后重置累计计数。
- **计划保持准确。** 重复提交相同计划时，保留本轮最后一次变更的步号。
  位置编号避开显式 ID，中文条目和备注按 Unicode 码点计数。
  读历史期间到达的新计划优先于旧快照。
- **拦截过早答复。** 尚有未完成项且仍有预算时，最多拦截一次。
  被拦截的草稿保留用量，不进入消息历史和返回结果。
  草稿仍可能在流式输出时短暂可见。
- **交付前核验。** 倒数第二步提醒模型优先完成交付或关键验证。
  最后两步提示未完成项序号及最近一步的失败、截断数。
  最后一步不提供工具，要求依据现有结果说明已验证内容与缺口。
  只有推理、没有正文、附件或工具调用的响应会报错。
- **子代理结果。** [Subagent](../../../plugins/subagent/README.md) 沿用委派的 Execution Context 记录派出和完成。
  计算委派深度时复用父会话信息，并继续检查父链循环。
  末条消息缺少有效最终文本时返回失败，保留原因。

### 4.5 聊天面板

生成期间按 Enter 可将纯文本追问加入当前会话队列。
上一轮成功后依次发送，每条追问独立成轮。
用户可以暂停、取回编辑或移除待发项。图片仍需手动发送。

切换会话、回退、停止、失败、断线恢复或刷新后，队列暂停。
同一浏览器标签页刷新后可手动继续。
存储不可用时，待发内容只保存在内存中。
文本和图片草稿按会话隔离，图片不持久化到浏览器存储。

前端按回合身份清理旧请求，按模型步隔离正文和推理草稿。
旧步骤的迟到消息不会覆盖新草稿。
工具卡片按相邻步骤匹配结果，优先采用结构化错误和截断标记。
相关测试覆盖[排队追问](../../../plugins/session/ui/follow-ups.test.js)和[跨页增量](../../../plugins/session/ui/delta.test.js)。

## 5. 文件改动清单

实现提交涉及以下 43 个代码、测试与模块说明文件。
路径均相对于仓库根目录。

| 目录 | 改动 | 实现与说明 | 回归测试 |
|---|---|---|---|
| `pluginsdk/` | 归因 Event 与终态 Response 分开交付 | [plugin.go](../../../pluginsdk/plugin.go) | [plugin_test.go](../../../pluginsdk/plugin_test.go) |
| `plugins/llm-openai/` | 流式结束标志、异常中断与输出上限 | [README.md](../../../plugins/llm-openai/README.md)、[functions.go](../../../plugins/llm-openai/functions.go)、[types.go](../../../plugins/llm-openai/types.go) | [functions_test.go](../../../plugins/llm-openai/functions_test.go) |
| `plugins/session/` | 偏移索引、双向分页、回退和日志恢复 | [README.md](../../../plugins/session/README.md)、[functions.go](../../../plugins/session/functions.go)、[page.go](../../../plugins/session/page.go)、[store.go](../../../plugins/session/store.go) | [store_test.go](../../../plugins/session/store_test.go) |
| `plugins/session/ui/` | 跨页增量、草稿校准、工具卡片和追问队列 | [chat.js](../../../plugins/session/ui/chat.js)、[follow-ups.js](../../../plugins/session/ui/follow-ups.js)、[store.js](../../../plugins/session/ui/store.js)、[styles.js](../../../plugins/session/ui/styles.js)、[tool-state.js](../../../plugins/session/ui/tool-state.js) | [delta.test.js](../../../plugins/session/ui/delta.test.js)、[follow-ups.test.js](../../../plugins/session/ui/follow-ups.test.js)、[tool-state.test.js](../../../plugins/session/ui/tool-state.test.js) |
| `plugins/agent/` | 工具调度、结果保存、计划更新和交付检查 | [README.md](../../../plugins/agent/README.md)、[functions.go](../../../plugins/agent/functions.go)、[plan.go](../../../plugins/agent/plan.go) | [functions_test.go](../../../plugins/agent/functions_test.go)、[parallel_test.go](../../../plugins/agent/parallel_test.go)、[plan_test.go](../../../plugins/agent/plan_test.go)、[tool_loop_test.go](../../../plugins/agent/tool_loop_test.go) |
| `plugins/prompter/` | 历史装配、重复检测、上下文预算和收尾提示 | [README.md](../../../plugins/prompter/README.md)、[context.go](../../../plugins/prompter/context.go)、[context_view.go](../../../plugins/prompter/context_view.go)、[functions.go](../../../plugins/prompter/functions.go)、[history.go](../../../plugins/prompter/history.go)、[progress.go](../../../plugins/prompter/progress.go)、[prompt.go](../../../plugins/prompter/prompt.go)、[types.go](../../../plugins/prompter/types.go) | [history_test.go](../../../plugins/prompter/history_test.go)、[progress_test.go](../../../plugins/prompter/progress_test.go)、[step_test.go](../../../plugins/prompter/step_test.go) |
| `plugins/subagent/` | 委派深度、执行上下文和最终答复判定 | [README.md](../../../plugins/subagent/README.md)、[runner.go](../../../plugins/subagent/runner.go) | [runner_test.go](../../../plugins/subagent/runner_test.go) |
| `eval/` | 按页采集会话指标和最近终态 | [README.md](../../../eval/README.md)、[agentbench/metrics.go](../../../eval/agentbench/metrics.go) | [agentbench/metrics_test.go](../../../eval/agentbench/metrics_test.go) |

## 6. 验证记录

### 6.1 环境

- 平台：Windows amd64。
- 工具链：Go 1.25.6、Node.js 24.19.0。
- 前端：Chrome 无头模式，使用可控的响应顺序。
- 插件：使用 `dist/` 构建产物，六步联调使用固定模型响应。

### 6.2 步骤与结果

| 场景 | 操作 | 结果 |
|---|---|---|
| 静态检查与单元测试 | 运行 `go vet` 和全仓 Go 测试 | 通过 |
| 并发读写 | 对 SDK、五个插件和评测采集器运行竞态检查 | 7 个包通过 |
| 前端回归 | 运行 Node.js 测试与改动模块语法检查 | 43 项测试通过，无跳过。5 个模块语法检查通过。 |
| 回合切换 | 暂停旧回合的列表刷新，发送新消息，再释放旧请求 | 新回合保留，待发追问保持暂停 |
| 断线恢复 | 查询 Host 状态时加入追问，再返回成功的重放结果 | 追问留在队列，等待手动继续 |
| 浏览器交互 | 检查输入法组合键、取回编辑、跨会话附件与跨步草稿 | 组合输入未误发，草稿和附件未串用，最终答复仅显示一次 |
| 会话读写 | 追加、向前翻页、回退、复用序号追加、读取增量 | 返回新内容，历史按序读取 |
| 六步联调 | 建立计划，重复检查三次，先返回过早答复，再报告部分完成 | 重复提醒生效，过早答复未落库，六次用量均保留 |
| 最后一步 | 提供未完成项及失败、截断的工具结果 | 提示列出未完成项和结果计数，工具目录为空 |

## 7. 已知限制与遗留

1. 最终 Response 有单独的存放位置。中间 Event 仍可能丢失。
2. 会话首次打开仍需扫描 JSONL。索引内存随记录数增长。
3. 追问队列只支持纯文本。浏览器存储不可用时，刷新会丢失待发项。
4. 计划检查只能防止被拦截的草稿落库。流式正文可能短暂可见。
5. 最后一轮保留了运行中的实例，另行编译新版 Agent 和 Prompter。
   构建曾提示缺少 `model-context` 的插件清单和 `plugins/README.md`。
   这两条警告未阻止插件构建与联调。
6. 未运行付费模型评测或压力测试。
   任务完成率、Token 节省量和长会话延迟仍待测量。

## 8. 运行与复现

### 8.1 自动化检查

以下 PowerShell 命令可在仓库根目录复跑自动化检查。
浏览器和插件联调属于开发期间的独立检查。

```powershell
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./pluginsdk ./plugins/agent ./plugins/llm-openai ./plugins/prompter ./plugins/session ./plugins/subagent ./eval/agentbench
$tests = @(rg --files internal plugins -g '*.test.js' -g '*.test.mjs')
node --test $tests
foreach ($name in 'chat.js', 'store.js', 'styles.js', 'follow-ups.js', 'tool-state.js') {
    node --check "plugins/session/ui/$name"
}
```

### 8.2 定向复现

在仓库根目录运行以下命令。
每组命令分别覆盖终态交付、回退恢复、过早答复和重复探索。

```powershell
go test -count=1 ./pluginsdk -run TestResponseSurvivesFullEventQueue
go test -count=1 ./plugins/session -run 'TestRecoverySeparatesUnterminatedTail|TestIndexedPageByteLimitAndReopen|TestTruncateSessionRollsBackFacts'
go test -count=1 ./plugins/agent -run TestPlanGateDiscardsOnlyPrematureAnswerAndKeepsUsage
go test -count=1 ./plugins/prompter -run 'TestRepeatHintsUseCompleteStepsOnly|TestFinalStepsUseCurrentPlanAndLatestEvidence'
```

### 8.3 追问与切换会话

1. 在已有会话中发起一个持续生成的回合。
2. 等待开始生成，输入两条纯文本追问，分别按 Enter。
3. 取回第二条。确认第一条仍在队列中，状态为已暂停。
4. 切到另一会话，再返回。确认草稿和队列仍属于原会话。
5. 等原回合结束，确认没有自动发送。点击「继续发送」。
6. 确认只有第一条进入新回合，第二条仍在输入框中。

## 9. 参考

- [Agent 工具化与 Harness 技术日志](agent-tooling-technical-log.md)
- [WebUI 调用恢复实现日志](2026-11-10-webui-call-recovery-implementation-log.md)
- [Session UI 前端状态正确性](session-ui-state-correctness.md)
- [WebUI 主题与交互大修技术日志](2026-12-02-ui-theme-toolcall-overhaul.md)
- [评测规程](../../../BENCHMARK.md)
