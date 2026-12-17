# Code Context 交互原型

正式插件见 [Code Context 插件说明](../../plugins/code-context/README.md)。本目录保留独立原型和静态快照数据，用于对照交互设计；插件使用实时分析的工作区快照，不依赖这里的 `data.js`。

用浏览器直接打开 [index.html](index.html)。页面在本机运行，使用随附的 Go 源码结构快照。无需启动 Lite Harness 或连接模型。打开左上角的 Lite Harness 菜单可以查看数据范围、导出结构 JSON。

## 体验一次跨插件选点

1. 按 Ctrl K 查找 `callLLM`，打开关系图。点击当前方法旁的 ＋，再选中下游的 `prompter` 和 `llm-openai` 两个 `handleStream`。
2. 点击下方「修改范围」，将其中一个节点设为「仅供参考」，给其余节点写单独要求。热力图也支持拖拽框选、Shift 单击和多选模式。
3. 点击节点详情中的铅笔写注释，或用「Agent 起草」体验审批。在「注释库」可以批量为所选目标生成草稿。草稿是本地规则生成的示例，只有保存的个人注释和批准的草稿可随所选节点进入提示词。
4. 输入整体需求，按 Ctrl Enter 生成可编辑的提示词，复制或保存为 Markdown。原型不会发起执行请求，范围仅表达用户意图。

注释、待审批草稿、选择与需求保存在当前浏览器的本地存储中。切换浏览器、访问地址或从网页切换到本地文件时不共享。提示词预览里的临时改写只用于本次复制或保存。

## 数据范围

[snapshot.go](snapshot.go) 使用 Go 的语法树与类型信息，按当前构建目标提取 `cmd`、`internal`、`plugins`、`pluginsdk` 和 `protocol` 的生产包，跳过生成文件。要刷新 [data.js](data.js)，在仓库根目录运行 `go run design/code-context/snapshot.go` 后重新载入页面。重建只更新演示数据。

快照按包、文件、符号组织，保留接收者、签名、字段、源码范围、导入、调用、引用和 SDK 字面量路由。[model.js](model.js) 建立用于交互的索引。热力图以行数分配面积，保留小节点的点击空间，颜色按当前视图内指标排名。关系图一次显示一层上下游。SDK 路由由字面量匹配推断，实际插件加载、动态分派与运行顺序需要结合运行数据核对。

原型独立于插件运行链。暂缓的上下文管理和 Agent Loop 设计见[后续设计](../../docs/research/agent-coding-context.md)。
