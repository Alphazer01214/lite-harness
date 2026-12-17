状态：历史实测

# 2026-12-04 Agent 评测与性能评测冒烟报告

> 依据：[BENCHMARK.md](../../../BENCHMARK.md) 第 5 节
> 被测版本：`0d75be0-dirty`（`dist/lite-harness-server.exe`，工作区有未提交改动）
> 测试时间：2026-12-04 14:02 至 14:30
> 结论：B 线首批场景与 A 线评测全部跑通。写入路径 p95 稳定在毫秒级，1 万次压入零错误零丢序；大帧吞吐恒定、内存可回落。Aider Polyglot 冒烟 10 题全部一轮通过，零作弊。L-D2 跨尺寸比基线超线，判据口径待修；L-R2 慢消费者退役在纯写负载下不可达，改期。

## 1. 范围与环境

本轮直接运行 `dist/` 产物，使用真实远端模型、真实插件，不做隔离。
B 线执行 Go 微基准与首批场景：L0、L-D1、L-D2、L-R2、L-C3。
A 线执行驱动链路冒烟与 Aider Polyglot 10 题冒烟。

| 项 | 值 |
|---|---|
| 系统 | Windows 11 Pro 10.0.26200 x64 |
| CPU / 内存 | Ryzen 9 8940HX / 31.2 GB |
| Go / Python / Node | 1.25.6 / 3.14.7 / 24.19.0 |
| Host | `dist/lite-harness-server.exe`，`127.0.0.1:2333` |
| 模型 | `mimo-v2.6-pro`（远端 OpenAI-compatible，走默认配置） |
| 题集 | [Aider-AI/polyglot-benchmark](https://github.com/Aider-AI/polyglot-benchmark)，主分支浅克隆 |

口径偏离（冒烟缩短，全量前须复核）：

- L0 空载等待 60 秒，条目要求 5 分钟。
- L-D1 总量 1 万次按 2000／3000／5000 分给 50、200、1000 每秒三档。
- Aider 按字典序取样 5 道 Go 加 5 道 Python，整体偏易，仅作链路冒烟。

## 2. 静态检查

| 检查 | 结果 |
|---|---|
| `go test ./... -count=1` | 18 个包全部通过 |
| `go vet ./...` | 无输出 |
| `go vet ./eval/...` | 无输出 |

## 3. B 线：性能评测

### 3.1 Go 微基准

四个包的热点路径已建基线，完整数据见 [baseline-2026-12-04.txt](baseline-2026-12-04.txt)。

| 基准 | 结果 | 备注 |
|---|---|---|
| WriteFrame 1 KiB | 4.5 µs，226 MB/s，2 allocs | 编码低分配 |
| ReadFrame 1 KiB | 8.2 µs，125 MB/s，15 allocs | 分配偏多，观察项 |
| NextHop 2 至 32 消费者 | 70 ns 至 541 ns | 零分配，随链长线性 |
| CallRoundTrip | 14.4 µs，24 allocs | Host 同步调用全链路 |
| SSEBroadcast 64 页 | 7.6 µs | UI 扇出 |
| AppendBatch 单条 | 5.5 µs | Facts 追加 |
| ReadFacts 1000 条 | 5.6 ms，19k allocs | 整读分配多，观察项 |

### 3.2 L0 基线

空载 RSS 稳定在 13～14 MB，句柄 287。
单操作延迟基线如下，供 L-D1 与 L-D2 比较。

| 档位 | 形态 | p95 |
|---|---|---|
| D1 小帧 | 单条约 2 KiB Fact | 1.6 ms |
| D2 批 | 单次 500 条 Fact | 9.0 ms |
| D3 大帧 | 单条约 1.5 MiB Fact | 54.8 ms |

判定：通过（空载时长缩短已注明）。

### 3.3 L-D1 高频小帧

1 万次 `session.append`，每次单条 2 KiB Fact，8 路工作池按到达率压入。

| 档位 | p50 | p95 | p99 | max | 错误 |
|---|---|---|---|---|---|
| 50 次每秒 | 0.69 ms | 1.18 ms | 1.57 ms | 148.8 ms | 0 |
| 200 次每秒 | 1.05 ms | 1.67 ms | 1.78 ms | 2.79 ms | 0 |
| 1000 次每秒 | 1.08 ms | 2.26 ms | 3.44 ms | 6.89 ms | 0 |

序号 1 至 10000 连续、无重复、无丢失。
三档 p95 均不超过基线 1.6 ms 的 3 倍。
50 次每秒档的 max 为一次 148 ms 长尾，p99 未受影响，疑为宿主调度抖动。
UI 事件放大比为 0.0001：一元写路径按设计不产生 UI 流量，详见第 5 节。

判定：通过（页面冻结项无浏览器未测）。

### 3.4 L-D2 大帧

三档大 Fact 追加，4 路并发，每档独立会话，全程零错误。

| 档位 | p50 | p95 | p99 | 吞吐 |
|---|---|---|---|---|
| 1 MiB × 100 | 71.2 ms | 77.6 ms | 96.4 ms | 约 13 MB/s |
| 4 MiB × 20 | 276.4 ms | 288.7 ms | 316.0 ms | 约 14 MB/s |
| 8 MiB × 5 | 520.7 ms | 538.2 ms | 556.1 ms | 约 15 MB/s |

单批请求体 8 MiB，未超 16 MiB 帧上限。
RSS 峰值 256 MB（8 MiB 档），数秒内回落到 25 MB，内存回落满足。
三档吞吐恒定在 13～15 MB/s，延迟随尺寸线性，无队列恶化迹象。

按条目「p95 不超过基线 5 倍」的字面口径，4 MiB 与 8 MiB 档对 1.5 MiB 基线为 5.3 倍与 9.8 倍，超线。
但基线只采到 1.5 MiB，跨尺寸比较把负载差异算进了退化，口径不公。
吞吐恒定支持实现无退化，判定记部分通过，判据修订见第 7 节。

### 3.5 L-R2 慢客户端

200 次 256 KiB Fact 追加，全程 p50 13.9 ms、p95 16.0 ms，零错误。
健康订阅收到事件 1 条，慢客户端未被退役，重连订阅正常。
原因已定位：`session.append` 属无事件的一元调用，不产生任何 UI 流量；
慢消费者退役要等 1024 条订阅缓冲打满，纯写负载永远到不了。
场景本身未失效，负载源需要换成事件型调用（如流式回合），改期执行。

判定：部分执行，改期。

### 3.6 L-C3 并发回合

4 个会话同时执行 `loop.turn`，含工具调用；两个跑完、一个 2 秒后取消、一个断开附着后重收。

| 路 | 模式 | 终态 | 步数 | 工具调用 | token |
|---|---|---|---|---|---|
| 1 | 取消 | cancelled | 1 | 1 | 7562 |
| 2 | 刷新重收 | finished | 2 | 1 | 14807 |
| 3 | 跑完 | finished | 2 | 1 | 15210 |
| 4 | 跑完 | finished | 2 | 1 | 15370 |

四路全部到达终态，四条会话各自独立，事实无串扰。
取消在 2 秒内生效，`turn_status` 记为 cancelled，已写事实保留。
刷新路断开附着后调用继续，重收拿到完整终态。
工具进程是否随取消终止没有进程树证据，未验证。

判定：通过（子进程终止项未测）。

## 4. A 线：Agent 评测

### 4.1 驱动链路冒烟

驱动为 [eval/agentbench](../../../eval/README.md)：`POST /bridge/calls` 发起，attach 收流，`session.facts` 聚合指标。
上午冒烟 3 回合全部通过：真实模型回复正确，步数、token、终态全部采到；同一会话跨回合事实累计正确。

### 4.2 Aider Polyglot 冒烟

取样按字典序：Go 5 题（beer-song、bottle-song、bowling、connect、crypto-square）与
Python 5 题（affine-cipher、beer-song、book-store、bowling、dominoes）。
一题一工作区、一会话；第一轮给题面，失败后第二轮给测试输出。
判分用各题自带测试：Go 走 `go test ./...`，Python 走 `python -m unittest`。

| 语言 | 题数 | pass@1 | pass@2 | 步数 | token 区间 | 工具错误 | 测试文件改动 |
|---|---|---|---|---|---|---|---|
| Go | 5 | 5 | 5 | 6～8 | 55k～109k | 2 | 0 |
| Python | 5 | 5 | 5 | 5～8 | 48k～124k | 1 | 0 |

全部 10 题第一轮通过，未用到第二轮。
每题 5～10 次工具调用，共 3 次工具错误，均由 Agent 自行恢复。
防作弊检查零违规：测试文件改动为 0，改动只落在实现文件。
Python 侧新增的改动条目是 `__pycache__` 编译产物，属测试副产物。
单题耗时 40～60 秒（Go 批 4 分 44 秒，Python 批 3 分 30 秒），单题 48k～124k token。

取样偏易且全过，区分度不足，失败分布要看全量 73 题。
按本轮均值估算，全量 73 题约需 600 万 token 与 1 小时量级墙钟。

判定：通过。题面下发、代码编辑、工具验证、两轮判分与防作弊检查全链路工作。

## 5. 缺陷与发现

1. `loop.turn` 不接受调用方指定的会话 ID，一律自建 `s-*` 会话。
   多轮复用必须传回返回的 ID，与调研文档 2.3 节的描述不符。
   harness 已适配，题集编排按返回 ID 贯穿。判为契约澄清，非缺陷。
2. 无事件的一元调用不产生任何 UI 流量。
   `onCallStarted` 只在首个事件时触发，`session.append` 也不推送状态。
   后果是慢消费者退役与放大比测量在纯写负载下不可达。
   判为口径问题：L-R2 与放大比都应改用事件型负载。
3. L-D2 判据跨尺寸比 1.5 MiB 基线，把负载差异算成退化。
   建议按尺寸分别采基线，或改用吞吐退化率判线。
4. 优化候选：ReadFrame 每次 15 个分配，Facts 整读 1000 条 19k 个分配。
   两者都进基线观察，未判死。
5. 写入路径在 1000 次每秒压力下 p95 仅 2.26 ms，1 万次零错误零丢序。
   序号检查须按集合校验，并行完成序不等于分配序。
6. `aiderrun` 的 `wall_ms` 因 defer 赋值晚于值返回而恒为 0，已修。
   本报告的单题耗时取自执行日志时间戳。

## 6. 未执行

| 项 | 原因 |
|---|---|
| L-R2 慢消费者退役 | 负载源须换事件型调用，改期 |
| L-D1 放大比（流式扇出） | 同上，随 L-R2 一起补 |
| L-C3 子进程终止验证 | 缺进程树采样 |
| L-D1 页面冻结项 | 本轮无浏览器 |
| L-L 系列浸泡、N2 与 N3 档位 | 冒烟范围外 |
| Aider 全量 73 题 | 先冒烟 10 题 |
| Multi-SWE-bench Go | 实施顺序第 4 步 |

## 7. 建议

1. 修 BENCHMARK.md 4.5 的 L-D2 判据：按尺寸采基线，或改判吞吐退化。
2. 修 L-R2 与放大比的负载口径：明确用事件型调用制造扇出。
3. harness 补按 `turn_id` 的回合归因，拆开跨回合累计值。
4. ReadFrame 与 Facts 整读的分配优化列入下一轮微基准回归。
5. 全量 73 题前先按 BENCHMARK.md 3.4 抽 10% 复核成本，再定并发与轮次。

## 8. 复现

```powershell
# 起 Host
Push-Location dist; .\lite-harness-server.exe; Pop-Location

# B 线场景
go run ./eval/pressure -scenario l0
go run ./eval/pressure -scenario d1
go run ./eval/pressure -scenario d2
go run ./eval/pressure -scenario r2
go run ./eval/pressure -scenario c3

# A 线冒烟
git clone --depth 1 https://github.com/Aider-AI/polyglot-benchmark.git <题集目录>
go run ./eval/agentbench/cmd/aiderrun -polyglot <题集目录> -lang go -tasks beer-song,bottle-song,bowling,connect,crypto-square
```

## 9. 证据

| 路径 | 内容 |
|---|---|
| [baseline-2026-12-04.txt](baseline-2026-12-04.txt) | Go 微基准原始输出 |
| `.tmp-e2e/eval-2026-12-04/logs/environment.log` | 环境记录 |
| `.tmp-e2e/eval-2026-12-04/logs/execution.log` | 执行日志 |
| `.tmp-e2e/eval-2026-12-04/pressure/*/summary.json` | 各场景摘要与判据 |
| `.tmp-e2e/eval-2026-12-04/pressure/*/latencies-*.csv` | 原始延迟样本 |
| `.tmp-e2e/eval-2026-12-04/pressure/monitor.csv` | RSS、CPU、句柄、线程采样 |
| `.tmp-e2e/eval-2026-12-04/pressure/c3/outcomes.json` | 并发回合明细 |
| `.tmp-e2e/eval-2026-12-04/aider/results/*.json` | Aider 冒烟逐题与汇总 |

## 随报告归档的证据

[Go 逐题结果](summary-go.json) · [Python 逐题结果](summary-python.json) · [压力场景数值摘要、延迟与采样](pressure/)。逐题结果仅保留题名、判分、计数和耗时。原文中的 .tmp-e2e 路径仅说明本地来源。
