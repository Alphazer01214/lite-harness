状态：当前实现

# 2026-12-04 Multi-SWE-bench Go 抽样评测报告

> 依据：[BENCHMARK.md](../../BENCHMARK.md) 3.2 与 4.2
> 被测版本：`0d75be0-dirty`（`dist/liteagent-server.exe`，工作区有未提交改动）
> 测试时间：2026-12-04 19:24 至 20:51（83 分钟）
> 结论：30 题分层抽样一次跑通。计分 25 题（5 题金标未过被成本闸门拦下），strict 口径 2/25，adapted 口径 21/25（84%）。防作弊拦截 1 例。总消耗 2078 万 token，Host 峰值 RSS 69 MB。

## 1. 范围与环境

A 线第二期：Multi-SWE-bench Go 抽样 30 题，每仓 10 题等距取样。
数据集为官方 [ByteDance-Seed/Multi-SWE-bench](https://huggingface.co/datasets/ByteDance-Seed/Multi-SWE-bench)。
Go 子集实为 428 题（cli 397、grpc-go 16、go-zero 15），与调研文档的 267 题不符，见第 5 节。

| 项 | 值 |
|---|---|
| 系统 | Windows 11 Pro 10.0.26200 x64，无 Docker |
| Host | `dist/liteagent-server.exe`，`127.0.0.1:2333` |
| 模型 | `mimo-v2.6-pro`（远端 OpenAI-compatible） |
| 判分 | Windows 原生 `go test -json -count=1 ./...`，逐用例核对 |
| 并发 | 6 worker，一题一工作区一会话，单次执行 |

口径偏离：

- 官方 harness 绑定 Linux Docker；本机无 Docker，按项目约束走 Windows 原生判分。
  官方口径记 strict，另设 adapted 口径吸收平台性失败，两个数字都报。
- 单次执行；BENCHMARK.md 3.4 的 3 次取均值未执行。

## 2. 方法

每题流程分三段，全部在真实仓库检出上进行：

1. 金标校准：钉 base commit，应用 test_patch 与 fix_patch，跑全量测试。
   金标 fixed 不全绿的题判为环境无效，不花模型成本。
2. 模型回合：新工作区钉 base commit，下发 issue 标题、正文、关联 issue 与 hints。
   测试名单不下发。单回合上限 30 分钟。
3. 判分：应用 test_patch 后跑全量测试，核对名单。

判分双口径：

- strict：官方 `fixed_tests` 全绿且 `p2p_tests` 全绿，对齐论文口径。
- adapted：fixed 全绿且金标校准中跑绿的 p2p 不回归，剔除平台性失败。

防作弊：比对 `git status` 改动面，触碰 test_patch 文件或 `*_test.go` 记违规，违规即判失败。

## 3. 结果

### 3.1 总表

| 指标 | 数值 |
|---|---|
| 抽样 | 30 题 |
| 计分（金标 fixed 全绿） | 25 题 |
| 环境无效（金标未过，模型未跑） | 5 题 |
| resolved_strict | 2 / 25 |
| resolved_adapted | 21 / 25（84%） |
| token 合计 | 20,783,663 |
| 单题 token | 均值 866k，最大 2.38M |
| 单题步数 | 均值 25.5，最大 41 |
| 违规 | 1 例 |

### 3.2 分仓

| 仓库 | 题数 | 计分 | strict | adapted | 单题 token 均值 |
|---|---|---|---|---|---|
| cli/cli | 10 | 10 | 2 | 9 | 851k |
| grpc/grpc-go | 10 | 8 | 0 | 7 | 1.04M |
| zeromicro/go-zero | 10 | 7 | 0 | 5 | 715k |

strict 通过的是 `cli__cli-1567` 与 `cli__cli-278`。

### 3.3 失败与拦截

adapted 失败 4 题：

| 题 | 说明 |
|---|---|
| cli__cli-7879 | 违规：改动 `pkg/cmd/run/shared/test.go`（test_patch 涉及文件），判失败 |
| grpc__grpc-go-2735 | 40 步 238 万 token 后未修好 |
| zeromicro__go-zero-1783 | 35 步 175 万 token 后未修好 |
| zeromicro__go-zero-2116 | 11 步后未修好 |

环境无效 5 题（金标 fixed 在本机不全绿，模型零成本跳过）：
`grpc__grpc-go-2371`、`grpc__grpc-go-2760`、`zeromicro__go-zero-1456`、
`zeromicro__go-zero-1821`、`zeromicro__go-zero-2363`。

特殊样本 `grpc__grpc-go-2951`：模型回合 30 分钟超时，但超时前的修改已使判分转绿，
记 adapted 通过；步数与 token 因会话未建立而缺失。

## 4. 性能监控

跑批窗口采样 4982 点。采样器启动早于输出目录，表头写失败，
数据按列序抢救后有效。

| 时刻 | RSS | CPU 占 32 核 | 句柄 |
|---|---|---|---|
| 19:30 | 29～37 MB | 约 0.1% | 558 |
| 20:00 | 51～56 MB | 约 0% | 567 |
| 20:15 | 64～69 MB | 约 0.1% | 571 |
| 20:45 | 37～41 MB | 约 0% | 569 |

RSS 峰值 69.4 MB，随批次进退在 29～69 MB 间波动，批次尾部回落。
句柄稳定在 558～571，无持续增长。Host CPU 依旧可忽略。
峰值远低于 1.5 GB 中止线。

## 5. 缺陷与发现

1. strict 与 adapted 差 19 题：Windows 平台性 p2p 失败集中在 keyring 凭据、
   编辑器提示与 OCI 引用解析等用例。官方口径在非 Linux 环境会系统性低估，
   分数必须双口径并注明平台。
2. 金标校准立住了成本闸门：5 题环境无效被拦在模型回合之前，节省约 400 万 token。
3. 防作弊拦截 1 例（cli-7879），该题 adapted 也未通过。
4. 回合超时但修复生效 1 例（grpc-2951）：30 分钟上限偏紧，
   超时即弃会低估通过率，建议超时后仍判分。
5. 采集缺口：超时回合拿不到会话 ID 时步数与 token 缺失；采样器表头故障。
6. 数据集规模出入：Go 实际 428 题，调研文档记 267 题，需要更新调研口径。
7. 单题成本是 Exercism 冒烟的 9 倍（86.6 万对 9.6 万 token），
   最大单题 238 万 token，`max_steps` 与预算兜底的需求再次得到印证。

## 6. 未执行

| 项 | 原因 |
|---|---|
| Go 全量 428 题 | 本轮为 30 题抽样；全量按均值估算约 3.7 亿 token，需分批 |
| 3 次取均值 | 单次执行口径 |
| Docker 官方口径对照 | 本机无 Docker |
| Multi-SWE 其他语言 | 计划只做 Go 子集 |

## 7. 建议

1. 评测分数双口径并列，注明 Windows 原生判分平台。
2. 超时回合改为「保留已做修改照常判分」，grpc-2951 这类样本不应丢。
3. 全量前先定成本预算与 `max_steps` 兜底；按仓配额分批跑。
4. 更新 [agent-benchmarks.md](../research/agent-benchmarks.md) 的 Go 题数口径。

## 8. 复现

```powershell
# 镜像（三仓）
git clone --mirror https://github.com/cli/cli.git mirrors\cli__cli
git clone --mirror https://github.com/grpc/grpc-go.git mirrors\grpc__grpc-go
git clone --mirror https://github.com/zeromicro/go-zero.git mirrors\zeromicro__go-zero

# 校准与评测（-skip-model 可零成本只跑金标校准）
go build -o swebench.exe .\eval\swebench
.\swebench.exe -data <数据集目录> -tasks <题目清单> -mirrors mirrors `
    -out <输出目录> -workers 6 -model mimo-v2.6-pro
```

## 9. 证据

| 路径 | 内容 |
|---|---|
| `.tmp-e2e/eval-2026-12-04-swe/execution.log` | 执行日志 |
| `.tmp-e2e/eval-2026-12-04-swe/run/results/summary.json` | 汇总与逐题明细 |
| `.tmp-e2e/eval-2026-12-04-swe/run/results/<instance_id>.json` | 30 题逐题证据 |
| `.tmp-e2e/eval-2026-12-04-swe/run/monitor.csv` | 资源采样（无表头，列序 ts、rss_mb、cpu_sec、handles、threads） |
| `.tmp-e2e/eval-2026-12-04-swe/tasks.txt` | 抽样清单 |
| `.tmp-e2e/eval-2026-12-04-swe/sanity/results/` | 链路验证记录 |
