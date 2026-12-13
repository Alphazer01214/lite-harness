状态：当前实现

# 会话用量、上下文复用与长程实测

2026-12-13 · [运行时数据流图](../../runtime-flow.html) · [前一轮记录](2026-12-13-agent-execution-session-recovery-technical-log.md)

## 1. 改动范围

旧面板只显示最近一次请求的用量。
历史装配只取最新 usage，无法据此计算累计值。
这次把统计放在已有日志索引旁，沿用现有插件接口。
Host、protocol、pluginsdk 和依赖清单均未修改。
已有 JSONL 在打开时恢复统计，无需迁移。
旧记录没有保存的缓存数据无法补算。

## 2. 从模型响应到面板

| 环节 | 改了什么 | 实现入口 |
|---|---|---|
| 供应商 | 从流末尾的 usage 提取缓存命中量 | [readSSE](../../../plugins/llm-openai/functions.go) |
| 常规调用 | 将 cached_tokens 写入 usage Fact 的 meta | [appendUsage](../../../plugins/agent/functions.go) |
| 摘要调用 | 在校验摘要前记录 compaction_usage | [requestCompactionSummary](../../../plugins/prompter/compact.go) |
| 累计 | 过滤无效数据，区分当前窗口与历史消耗 | [usageIndex](../../../plugins/session/usage.go) |
| 存储 | 追加、恢复和回退时同步索引 | [store](../../../plugins/session/store.go) |
| 读取 | 通过 session.info 为实时和派生视图补充用量 | [contextViewFor](../../../plugins/prompter/context_view.go) |
| 展示 | 轮询更新标题栏，回合结束刷新上下文 | [Chat](../../../plugins/session/ui/chat.js) · [Context](../../../plugins/prompter/ui/context.js) |

### 缓存口径

优先读 prompt_tokens_details.cached_tokens。
其次读 prompt_cache_hit_tokens，再读顶层 cached_tokens。
指针保留显式零值。负数和超过输入量的命中值无效。
缺少总量时用输入加输出。命中量已包含在输入中。
累计命中率按输入加权，最后四舍五入到一位小数。

例如三次输入为 100、300、200，命中为 0、260、未报。
累计输入为 600，命中率为 260 ÷ 400 = 65%。
分母为零时面板显示“缓存未上报”。
只有返回并成功记录的调用才能计入统计。
详见 [Session 字段](../../../plugins/session/README.md#会话用量)。

### 一致性与成本

追加批次在局部副本上累加，写入成功后发布。
恢复和回退复用现有扫描，分支复用初始事实追加。
父会话不重复累计子会话的后续消耗。
统计反映保留的历史，回退后会减少，不能用于结算。
单会话索引占用固定空间，取累计值无需扫描历史。

session.info 和 session.list 都返回 session_usage。
info 还返回最近常规调用的 latest_usage。
实时视图校验 turn_id，累计值独立于当前回合。
摘要用量只计入累计，写入失败会记日志。
上下文百分比仍以最近常规输入和模型窗口计算。
[接口示例](../../../plugins/prompter/communication.md) 说明了两类字段。

## 3. 上下文优化

参考 [OpenAI 前缀缓存](https://developers.openai.com/api/docs/guides/prompt-caching/) 和 [Anthropic 上下文工程](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents)。

1. [消息投影](../../../plugins/prompter/context.go) 将计划移至历史末尾、步骤提示之前。计划更新保留前面的历史。压缩切段时排除尾部计划，避免误切当前回合。
2. [工具结果去重](../../../plugins/prompter/history.go) 在配对后按文本精确匹配。仅处理同回合内至少 1 KiB 的纯文本。带文件或推理的结果跳过。保留首次正文，后续引用首次序号。用户消息重置索引，Session 原文不变。
3. [工作区回退](../../../plugins/agent/functions.go) 修复了实测中出现的 workspace_required。ensureSession 返回会话元数据。请求省略工作区时，回合记录、模型和工具统一使用会话工作区。显式传入值仍优先。

## 4. 验证记录

### 构建与回归

在项目根目录执行以下命令。构建保留 dist 运行数据。

~~~powershell
go test ./...
go vet ./...
node --test plugins/session/*.test.mjs plugins/session/ui/*.test.js plugins/llm-openai/ui/*.test.mjs
./scripts/build.ps1 -Only agent,session,llm-openai,prompter
~~~

Go 测试、静态检查和 43 项前端测试通过。
独立用例中，两份重复的 8 KiB 文本估算从 4,096 降到 2,061 token。
此数字仅覆盖重复输出部分。
在 dist 核对两份已有日志，以及新增会话的三个读取接口。
分支保留 57,694 token，回退后为 40,217。
父会话仍为 77,196。临时分支已清理。

### 真实场景

使用 deepseek-v4.1-flash。下表是独立会话的供应商数据。

| 场景 | 调用 | 输入 | 输出 | 总量 | 命中 | 命中率 |
|---|---:|---:|---:|---:|---:|---:|
| 三轮文件核验 | 9 | 75,435 | 1,761 | 77,196 | 71,040 | 94.2% |
| 长程首轮 | 26 | 626,708 | 32,841 | 659,549 | 591,104 | 94.3% |
| 长程含修复轮 | 49 | 1,707,228 | 57,163 | 1,764,391 | 1,645,312 | 96.4% |

末行包含首轮，不能相加。命中率没有同条件对照组。
三轮测试包含首轮工作区缺失产生的调用。
修复后省略工作区也能读取文件并回忆核验编号。
重复读取保留两份原文，第二份投影从 2,026 缩至 50 字符。
浏览器核对了两个面板，切换工作区后旧值消失。

### 长程任务 RUN-7319

要求 Agent 编写标准库 Go CLI，流式审计会话 JSONL。
任务包括分组、测试、样例、中文说明及实际命令验证。
产物保留在本地 .tmp-e2e/audit7319/，未纳入发布。
真实会话、供应商配置和临时产物均不随本文提交。

首轮约 172 秒，调用工具 48 次，完成六项计划。
Agent 自行修复了未初始化的 map 和测试断言。
自测通过后，外部验收仍发现两处偏差。

| 输入 | 首次表现 | 修复后 |
|---|---|---|
| 无会话头，记录自身带不同模型 | 全归 unknown | 按每条 meta.model 分组 |
| 合法数组、标量和 null | 计作坏行 | 忽略，仅统计语法错误 |

原会话收到反例后自行修复。两轮合计 83 次工具调用，5 次报错。
最终 15 个测试通过，语句覆盖率 89.3%。
独立构建、vet、样例与 README 对照均通过。
另测了 2.5 MB 长行、舍入、零命中及模型冲突。
最终仍能回忆验收编号。测试仅代表一次任务。

## 5. 尚未覆盖

默认模型未配置窗口，手动压缩返回 model context window is unknown。
因此未验证真实摘要调用的成本与压缩后记忆。
单次输入从 7,862 增至 56,502 token。
修复轮要求 12 步，实际使用 23 步。
后续可评估窗口配置、硬预算和独立验收机制。
