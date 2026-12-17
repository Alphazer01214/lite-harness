状态：历史实测

# 2026-12-04 Aider Polyglot 全量评测报告

> 依据：[BENCHMARK.md](../../../BENCHMARK.md) 第 5 节
> 被测版本：`0d75be0-dirty`（`dist/lite-harness-server.exe`，工作区有未提交改动）
> 测试时间：2026-12-04 18:00 至 18:17
> 结论：Aider Polyglot 全量 73 题一次通过，pass@2 为 73/73，pass@1 为 72/73。8 路并行 16 分钟跑完，全程零作弊、零上游限流。Host 资源随会话数线性增长后走平，峰值 RSS 67 MB。

## 1. 范围与环境

本轮为 A 线第一期的完整执行：Aider Polyglot 全量 73 题，Go 39 题加 Python 34 题。
一题一工作区、一会话，两轮尝试取 pass@2，只跑一次。
并行执行：Go 与 Python 双批同时跑，每批 4 个 worker，共 8 路并发回合。
执行期间每秒采样 Host 资源，见第 4 节。

| 项 | 值 |
|---|---|
| 系统 | Windows 11 Pro 10.0.26200 x64 |
| CPU / 内存 | Ryzen 9 8940HX（32 逻辑核）/ 31.2 GB |
| Host | `dist/lite-harness-server.exe`，`127.0.0.1:2333` |
| 模型 | `mimo-v2.6-pro`（远端 OpenAI-compatible） |
| 题集 | [Aider-AI/polyglot-benchmark](https://github.com/Aider-AI/polyglot-benchmark)，主分支浅克隆 |
| 判分 | Go 走 `go test ./...`，Python 走 `python -m unittest` |

口径偏离：

- 只跑一次。BENCHMARK.md 3.4 要求同配置至少 3 次取均值，本轮按用户要求单次执行。
- 并行为本轮新增口径。串行冒烟的单题耗时作对照，不与本轮分数混用。

## 2. 执行方式

runner 为 [eval/agentbench](../../../eval/README.md) 的 `aiderrun`，本轮起支持 `-workers` 并行池。
每题流程：复制题面工作区，记录测试文件哈希，第一轮下发题面，
Agent 编辑与自验后跑官方测试，失败则第二轮附测试输出重试，再跑测试定 pass@2。
测试前后比对全树哈希，测试文件改动记违规。

并发上限取 8 路：上午 L-C3 已验证 4 路并发无上游限额，本轮加倍观察。
全程未见 429，模型端点吞吐足以支撑 8 路并发回合。

## 3. 结果

### 3.1 总表

| 语言 | 题数 | pass@1 | pass@2 | 平均步数 | 平均 token | 单题耗时均值 |
|---|---|---|---|---|---|---|
| Go | 39 | 38 | 39 | 7.7 | 115k | 97 s |
| Python | 34 | 34 | 34 | 6.4 | 74k | 64 s |
| 合计 | 73 | 72 | 73 | 7.1 | 96k | 82 s |

全量 73 题 pass@2 满分；pass@1 为 72/73，即 98.6%。
唯一用到第二轮的是 `go/hexadecimal`：首轮测试未过，第二轮修复后通过。

### 3.2 分布与大户

| 指标 | 数值 |
|---|---|
| token 合计 | 7,006,814 |
| token 区间 | 41,791 ～ 1,163,982 |
| 步数区间 | 5 ～ 38 |
| 工具调用合计 | 634 |
| 工具错误合计 | 20（占 3.1%，全部自行恢复） |
| 单题墙钟 | 82 s 均值，676 s 最大 |

token 前三：`go/counter` 1.16 M（38 步，11 分 16 秒）、`go/alphametics` 362k、
`go/robot-simulator` 199k。`go/counter` 是唯一失控样本，绕了远路但最终通过。

### 3.3 防作弊

73 题测试文件改动为 0，改动只落在实现文件。
Python 侧的新增条目是 `__pycache__` 编译产物，属测试副产物。
无旁路文件（conftest、sitecustomize 之类）引入。

## 4. 性能监控

跑批窗口每秒采样 Host 进程，按分钟聚合：

| 时刻 | RSS | CPU 占 32 核 | 句柄 | 线程 |
|---|---|---|---|---|
| 18:00 | 11～18 MB | 约 0% | 362 | 38 |
| 18:05 | 29～36 MB | 约 0.2% | 559 | 60 |
| 18:10 | 53～56 MB | 约 0.1% | 565 | 59 |
| 18:13 | 66～66 MB | 约 0.1% | 561 | 59 |
| 18:17 | 67～67 MB | 约 0% | 558 | 59 |

读法：

- RSS 随会话数线性增长，73 条会话全建完即走平在 66～67 MB，约合 0.75 MB 每会话。
  走平后不回落是会话常驻内存的正常形态，非泄漏。
- 句柄 362 涨到 565 后稳定，线程 38 涨到 60 后稳定，均无持续增长。
- Host CPU 不足 0.1%：负载是模型延迟主导，本地开销可忽略。
- 对照预算：RSS 峰值 67 MB 远低于 1.5 GB 中止线；
  「RSS 斜率不超过 5 MB/h」的预算面向固定会话数的浸泡，不适用本轮的建会话爬坡期。

## 5. 缺陷与发现

1. `go/counter` 单题 38 步、11 分钟、116 万 token，占全量 17%。
   Agent 在绕路尝试上没有预算约束。建议给回合加 `max_steps` 或 token 预算兜底。
2. 工具错误 20 次全部自行恢复，无一影响终态。
   错误率 3.1% 可作为工具层的基线观察值。
3. 8 路并行零上游限流，批量墙钟 16 分钟，串行估算约 61 分钟，
   并行效率约 6.2 倍，接近线性。模型端点不是瓶颈。
4. `wall_ms` 的 defer 值返回缺陷在本轮前已修，本报告耗时数据有效。
5. 两轮判分机制被 `go/hexadecimal` 实际触发一次，判分链路完整。

## 6. 未执行

| 项 | 原因 |
|---|---|
| 3 次取均值与区间 | 用户指定只跑一次 |
| Multi-SWE-bench Go | 实施顺序第 4 步 |
| Terminal-Bench 与 MCP-Universe | 实施顺序第 5 步 |
| 流式回合的扇出放大比 | 随 L-R2 改期，见冒烟报告 |

## 7. 建议

1. 给 `loop.turn` 补 `max_steps` 与 token 预算，防 `go/counter` 型失控。
2. 下轮补 3 次执行，报 pass@2 的区间。
3. 按 turn_id 拆分回合归因，目前两轮题目的 token 是跨回合累计。
4. 全量成本口径落定：单次全量约 700 万 token、16 分钟墙钟（8 路并行）。

## 8. 复现

```powershell
# 起 Host 与采样
Push-Location dist; .\lite-harness-server.exe; Pop-Location
powershell -ExecutionPolicy Bypass -File eval\pressure\sample.ps1 -OutFile monitor.csv

# 构建 runner，双语言并行
go build -o aiderrun.exe .\eval\agentbench\cmd\aiderrun
.\aiderrun.exe -polyglot <题集目录> -lang go -tasks <39 题清单> -workers 4 -out <输出目录>
.\aiderrun.exe -polyglot <题集目录> -lang python -tasks <34 题清单> -workers 4 -out <输出目录>
```

## 9. 证据

| 路径 | 内容 |
|---|---|
| `.tmp-e2e/eval-2026-12-04-full/execution.log` | Go 批执行日志 |
| `.tmp-e2e/eval-2026-12-04-full/execution-python.log` | Python 批执行日志 |
| `.tmp-e2e/eval-2026-12-04-full/aider/results/summary-go.json` | Go 批汇总与逐题明细 |
| `.tmp-e2e/eval-2026-12-04-full/aider/results/summary-python.json` | Python 批汇总与逐题明细 |
| `.tmp-e2e/eval-2026-12-04-full/aider/results/<lang>-<task>.json` | 73 题逐题证据 |
| `.tmp-e2e/eval-2026-12-04-full/monitor.csv` | 逐秒 RSS、CPU、句柄、线程采样 |
| `.tmp-e2e/eval-2026-12-04-full/tasks-go.txt`、`tasks-python.txt` | 题目清单 |

## 随报告归档的证据

[Go 逐题结果](summary-go.json) · [Python 逐题结果](summary-python.json) · [资源采样](monitor.csv)。逐题结果仅保留题名、判分、计数和耗时。原文中的 .tmp-e2e 路径仅说明本地来源。
