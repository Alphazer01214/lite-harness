# Lite Harness 工作入口

按任务选择材料，只加载解决当前问题所需的上下文。

- 修改前查阅 [项目约束](CONSTRAINT.md)，先确认工作区已有改动。
- 涉及 Host、协议、SDK 或 WebUI 边界时，阅读 [平台架构](ARCHITECTURE.md) 的相关章节。
- 命名或概念有歧义时，查 [术语](CONTEXT.md)。
- 修改插件时，先看对应的 `plugins/<name>/README.md`。
- 评测和压测按 [评测规程](BENCHMARK.md) 执行。

## 历史与证据

默认不读取、遍历、索引或搜索 `docs/progress/`，包括其 README。
使用 Git、文件遍历或其他不识别 .rgignore 的工具时，显式排除该目录。
仅在用户要求查阅历史或必须追溯特定决策时，定向读取相关记录。
核对当前行为时，以现行契约和代码为依据，有差异时说明。

按需查阅 `docs/testing/` 的相关报告或 `docs/research/` 的专题。
先读报告，仅在核对指标时加载对应证据。日常任务无需撰写过程记录。
