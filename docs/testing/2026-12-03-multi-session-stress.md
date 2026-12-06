# 多会话真实任务高压实测报告

日期：2026-12-03

## 1. 测试目标

验证多会话并发真实任务下：

- 服务端能否稳定完成 turn、工具调用和会话落库；
- 前端 Session UI 在切换、刷新、记录面板操作时是否出现重复、串会话、卡加载或状态回退；
- 运行时资源占用、`session.info` 延迟和错误日志；
- 检查 facts/messages 的 seq、request_id、turn_end 是否一致。

## 2. 环境与负载

| 项 | 值 |
|---|---|
| 服务 | `dist/liteagent-server.exe`，`http://127.0.0.1:2333` |
| 模型 | `mimo-v2.6-flash` |
| 工作区 | `E:\Projects\my-go-lite-agent` |
| 会话数 | 8 个 stress 会话 |
| 轮次 | 4 轮，共 32 个 turn |
| 工具 | file_read / file_glob 等只读任务 |

每轮提示词：

1. 读取 `go.mod`，只回复 module 名称；
2. 统计 `plugins` 下 `plugin.json` 数量；
3. 阅读 `README.md` 总结 3 条要点；
4. 分别读取 `README.md` 和 `CONTEXT.md`，总结差异。

所有会话使用同一工作区，不修改文件。

## 3. 结果

### 3.1 Turn 成功率与耗时

| 轮次 | 成功 | 最短 | 平均 | 最长 | 并发墙钟 |
|---|---:|---:|---:|---:|---:|
| r1 | 8/8 | 3,525 ms | 4,254 ms | 5,986 ms | 5,988 ms |
| r2 | 8/8 | 2,872 ms | 3,472 ms | 4,267 ms | 4,269 ms |
| r3 | 8/8 | 5,170 ms | 7,086 ms | 13,284 ms | 13,288 ms |
| r4 | 8/8 | 5,883 ms | 8,026 ms | 10,252 ms | 10,257 ms |

合计 32/32 成功，无 `turn_end` 失败。

### 3.2 数据一致性

8 个会话逐项校验：

| 指标 | 结果 |
|---|---|
| facts | 42–43 |
| messages | 16–17 |
| user message | 4 |
| assistant message | 8 |
| turn_end | 4，全部 `status=ok` |
| request_id | 每会话 4 个，互不重复 |
| user/assistant meta | 缺失 0 |
| 重复 user 文本 | 0 |
| fact seq 唯一 / 有序 / 连续 | 全部通过 |
| message seq 唯一 | 全部通过 |

每个会话的 fact 类型分布稳定：`turn_start` 4、`message` 16/17、`context_snapshot` 8、`usage` 8、`turn_end` 4，另有 1 条 `system_prompt` 和 1 条 `runtime_context`。

### 3.3 运行监控

监控线程 1 秒采样，共 31 个样本；`session.info` 延迟使用 `127.0.0.1` 测量：

| 指标 | 值 |
|---|---:|
| RSS 最低 / 最高 | 505.1 / 512.7 MB |
| RSS 首 / 末 | 505.8 / 512.5 MB（+6.7MB） |
| CPU 最高 | 7.7% |
| CPU 平均 | 1.3% |
| session.info p50 | 0 ms（四舍五入） |
| session.info p95 | 19 ms |
| session.info 最大 | 26 ms |
| 采样错误 | 0 |

CPU 为 1 秒瞬时采样，短任务峰值可能被低估；RSS 和调用延迟为直接观测值。

进程内存分布（测试后取样）：

- server + 插件约 200MB：server 21.0、session 15.4、llm-openai 22.9、prompter 23.0、file-tools 14.2、agent 12.3、git-tool 13.5、tools 11.0、computer-tool 10.4、subagent 7.6、shell-tools 7.9、python 7.5；
- `node.exe` 两个进程 82.0MB / 241.9MB，来自浏览器自动化/工具链，不是 Session 状态本身；
- 31 秒窗口内总 RSS 仅增加 6.7MB，未观察到明显泄漏；更长 soak 仍需单独执行。

### 3.4 UI 高压操作

在 8 个 stress 会话存在时：

- 切换到 `my-go-lite-agent` 工作区，8 个 stress 会话全部出现；
- 快速切换 stress-1/2/3/4 标签页；
- 连续 F5 两次；
- 打开记录面板点击“刷新记录”；
- 检查消息区“加载更早”按钮和滚动位置。

结果：

- 无白屏、无卡加载、无控制台错误；
- 标题和消息未串会话；
- 无重复 user 消息；
- 记录面板计数与消息区一致，刷新后历史窗口保留。

## 4. 发现的问题

### P1：服务启动时 plan.get 早于 session 路由注册

服务启动日志中 22:58:28 出现 10 次：

```
TRACE [out] agent ... cap=session method=facts ... err=method_not_found
TRACE [out] agent id=host-1 type=res cap=plan method=get ... err=method_not_found
```

触发链：

1. 服务启动，WebUI 恢复标签页；
2. plan UI 对恢复的会话调用 `plan.get`；
3. agent 的 plan 处理器调用 `session.facts`；
4. 此时 session 插件尚未完成 handler 注册，Host 返回 `no owner for session.facts: method_not_found`。

影响：turn 本身不受影响（32/32 成功），但服务重启后 plan 面板可能短暂为空，直到下一次刷新/事件。

建议：

- WebUI 在恢复标签页/挂载插件 UI 前等待所有 autostart 插件完成 register；
- 或在 Host 启动期返回 `plugin_not_ready`，plan UI 做短退避重试；
- 或在 `plan.get` 内对 `session.facts` 的 `method_not_found` 做一次有限重试。

### P2：prompter `ui.state` 在切换/刷新时 `ui_not_mounted`

日志中共 73 次 `ui_not_mounted`，集中在 UI 切换工作区和刷新期间：

```
prompter ... cap=host method=ui.state ... err=ui_not_mounted
```

影响：prompter 的上下文状态更新可能丢失一帧；当前测试未观察到用户可见异常，但属于可避免的更新丢失。

建议：插件 UI 挂载后再发布 state；或 Host 在 mount 短暂不可用时缓存最后一次 state，挂载时补发。

### P3：session facts/messages 每次调用全量读 JSONL

`readFacts` 每次调用都会读取并解析整个会话文件。8 会话、40 条 facts 时没有明显问题；对 1600 facts 的历史会话，频繁轮询/刷新会变成 O(n) 读放大。建议后续增加按会话缓存或基于 seq 的尾部读取。

### P3：Python `localhost` 的测量假象

首轮监控用 `http://localhost:2333` 测得每次调用约 2 秒；改用 `127.0.0.1` 后为 5–26ms，确认是 Python 在 Windows 上解析 `localhost` 的 IPv6 回退延迟，不是服务端问题。后续压测脚本统一使用 `127.0.0.1`。

## 5. 结论

- 8 会话 × 4 轮真实任务全部成功，无重复 user 消息、无重复 request_id、无 seq 缺口；
- 在并发 turn 期间，`session.info` p95 19ms、最大 26ms，服务端 CPU 峰值 7.7%，内存平稳；
- UI 多会话切换、两次刷新、记录面板刷新未出现串会话或状态回退；
- 主要可行动问题是启动期 `plan.get → session.facts` 的注册顺序竞态，其次是 `ui_not_mounted` 的更新丢失窗口；
- 本次未发现由 Session UI 状态重构引入的新增数据错误。
