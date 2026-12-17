# eval

本目录是 Lite Harness 的评测代码（A 线 Agent 评测与 B 线压测客户端）。
规程、判据与档位见根目录 [BENCHMARK.md](../BENCHMARK.md)。

边界：

- 平台包不得引用 `eval/`；`eval/` 可以引用平台包。
- 评测代码不进发布包。
- 原始产物放 `.tmp-e2e/`。按 [评测规程](../BENCHMARK.md) 将报告和脱敏证据归入 [测试批次](../docs/testing/)。

## 布局

```text
eval/
├── agentbench/        A 线驱动与采集
│   ├── bridge.go          Web Bridge 调用客户端（POST /bridge/calls + attach）
│   ├── metrics.go         Facts 采集与指标聚合
│   └── cmd/               agentbench 驱动单回合，aiderrun 批量评测
└── pressure/          B 线压测客户端与资源采样
```

## 运行

先启动 `dist/lite-harness-server.exe`，再驱动一回合：

```powershell
go run ./eval/agentbench/cmd/agentbench `
    -base http://127.0.0.1:2333 `
    -workspace <题目工作区> `
    -session eval-<题目编号> `
    -model <模型 ID> `
    -input-file <题面文件>
```

输出为采集结果 JSON，含终态、步数、token 与工具错误。
`CollectFacts` 从最新页按 `before_seq` 向前读取。
步数、token 和工具错误按会话累计，终态取最近一次 `turn_end`。
