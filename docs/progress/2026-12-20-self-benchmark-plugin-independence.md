# 2026-12-20 自研评测校准与插件边界调整

## 本轮范围

本轮从自研长程编程与压力测试设计开始，经默认模型的首批校准，调整 LLM 超时和 Agent 检查点，再恢复插件独立性、统一消费链及简化插件中心。相关实现均在当时的共享工作区上完成。工作区进入本轮前已有 Code Context、Prompter、File Tools 等未提交改动以及旧评测代码删除，本文只归纳本轮明确完成的变更。

## 1. 自研 Benchmark 与真实校准

- 建立六题四轮的连续开发任务（24 阶段、48 功能验收项）以及 S00–S09 十个压力测试场景，制定输入冻结、独立判题、预算、重复运行和报告规程。
- 新增离线题面提取、夹具生成及测试。最初 C05 为乱序账本，百万行生成数据经独立重算验证。
- 使用默认模型 mimo-v2.6-flash 在独立临时 Host 和工作树中执行 C01、C05。两题共完成五轮、两轮超时、C01 第四轮未执行，最终均失败。两次超时均发生在 900.04 秒的首次模型调用，直到超时前仍收到思考事件。
- 校准发现 C01 候选实现移除工作区后仍能通过旧定位读取正文，C05 候选存在中间金额溢出误判。第三轮账本程序百万行对账正确，构建峰值工作集 930.83 MiB，超过第四轮目标。候选补丁未应用至开发工作树。
- S00–S04 部分场景已实测。900 轮竞争写入、37,500 次定速计时写入、10/50/200 订阅客户端回放、1,600 次工具调用及 10 次真实回合取消等均有独立记录。混合读取时 16 路、每页 80 条的 info p95 达到单路 23.4 倍。定速写入的数据完整，但确认时延超暂定预算。
- 首批已知模型用量为 10,177,629 tokens（含输入缓存命中），超时请求未上报用量。校准同机并行，不能直接作为独占性能基线。S05–S09 与其余四题未执行。

依据：[评测规程](../../BENCHMARK.md)、[校准报告](../testing/2026-12-20-calibration/report.md)、[数值摘要](../testing/2026-12-20-calibration/summary.json)。

## 2. 模型等待与重复执行检查点

- LLM 默认单请求总时限从 15 分钟增至 25 分钟，当前本地显式配置同步更新，流空闲时限保留 120 秒。仍支持 Settings、配置文件及每请求覆盖值。
- Agent 新增 `checkpoint_repeat_steps`（默认 8）和 `checkpoint_repeat_errors`（默认 3），均可配置为 0 关闭。重复步骤按有序工具调用和结果判断，忽略调用 ID、JSON 键顺序和耗时。错误规则按连续同工具同错误计数。每回合独立计数，达到阈值仅提醒一次，变化后重新计数。
- 提醒沿现有 `meta.budget.checkpoint` 传递，由 Prompter 在下一模型步渲染。保留现有 Plan。按要求暂未增加恢复机制，也未修改上下文压缩策略。
- 将 C05 更换为本地知识库应用，覆盖 CRUD、检索与双向引用、并发版本编辑、备份导入。新建独立 HTTP 验收脚本，逐轮回归已有功能。临时正确接口样例 8/8，错误样例能够检出；新版题未提交真实模型重跑。

依据：[LLM 设置](../../plugins/llm-openai/README.md)、[Agent 检查点](../../plugins/agent/README.md#重复操作检查点)、[C05 题卡](../../benchmark/C05.md)、[接口脚本](../../benchmark/check_c05.py)。

## 3. 插件独立性与统一消费链

- 复现了 Agent/Tools 强制启动 Prompter，以及关闭后 llm.stream 缺少 messages 的故障。
- 确定 Agent 负责最小可用请求，通过 session.messages 和 tool.list 准备消息与工具，直接调用 llm.stream。Prompter 通过 Consume 可选改写，再 Proceed 到 Provider。工具目录缺失时支持文本对话，最后一步不提供工具。
- 核对 13 个原生插件的实际 SDK 注册与清单。补齐 Prompter 的 provides/consumes 和 Sandbox 的 consumes，Tools 通过 host.plugins 动态发现工具能力。Host 在快照与 Bootstrap 中保留三类能力声明，路由仍以运行时 capability+method 注册为准。
- WebUI 与插件使用同一个 nextHop 消费链。外部 host-N 与插件 fwd-N 在 Proceed 前后保持各自原 ID，控制确认返回 Consumer，业务事件和结果返回原调用方，取消沿当前目标传播。
- Prompter 改写时保留显式请求超时、推理强度及元数据。关闭 Prompter 也会关闭它的消息排除、压缩及提示功能，Agent 继续读取 Session 基础历史。
- 最终按要求彻底移除 depends_on，包括清单字段、启动闭包、依赖存活检查和缺失依赖占位。只按各插件自身 autostart 筛选启动。插件名不承担业务寻址。

依据：[平台架构](../../ARCHITECTURE.md)、[术语](../../CONTEXT.md)、[Agent 契约](../../plugins/agent/README.md)、[Prompter 通信契约](../../plugins/prompter/communication.md)、[Sandbox 契约](../../plugins/sandbox/README.md)。

## 4. 插件中心

删除原有向图和相关缩放、关系展示代码。宽屏采用可搜索的插件列表和详情分栏，窄屏采用列表、详情切换。保留启停、自启动、实例、设置及 UI Mount，分别展示提供、调用、消费能力和可折叠的运行时注册方法。项目和官网截图、说明同步更新。

依据：[插件中心组件](../../internal/webui/web/app/shell/plugin-center.js)、[详情组件](../../internal/webui/web/app/shell/plugin-detail.js)、[当前截图](../../site/assets/screenshots/app-plugins.png)。

## 5. 验证与待测

- 重新构建 dist，最终全仓 Go 测试、go vet 与启用真实浏览器的 62 项 Node 测试均通过。
- 使用独立 Host 和本地 OpenAI 兼容协议样例验证正常启用、关闭自启动、手动停止、完全移除 Prompter，以及有/无 Tools 的对话。替换五个插件名称而保持 Capability 后，两轮会话与文件调用仍成功。
- 13 插件注册核对、WebUI 直接 session.create 的基线注入、Sandbox 对 WebUI file.write 拒绝及停用后恢复、两次 Proceed 与取消传播均已验证。Host 消费链和清单测试连续 25 次通过，调整 Windows 测试管道清理顺序后 Agent 测试连续 40 次通过。
- 在 Chrome 验证新版插件中心宽屏、390 像素窄屏、搜索、切换及注册折叠。测试使用隔离运行目录，未发送付费模型请求。
- 仍待真实模型按新配置重新校准、新 C05 正式评测、剩余压力场景、Frame 传输与读写尾延迟定位，以及确认过的 CRLF/LF 编辑失败修复。现有数据流转图用于协议说明，示例 Frame 为合成数据，不是采样日志。

数据流转图同步见 [全链路数据流转与帧协议](../data-flow.html)。
