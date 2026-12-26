状态：当前实现

# Code Context

Code Context 把工作区代码整理成包、文件、符号三层结构，在中心槽「代码地图」页签提供热力图、关系图、源码预览和注释管理，并允许在图上选择修改目标后生成提示词。同时通过 `code_explore` 和 `code_impact` 向 Agent 提供静态代码结构查询。

插件是可选项（`autostart: false`），在插件中心启动后生效。地图本身不写源文件。预览提示词后，可以选择发送到当前对话。普通快照和工具查询只读取工作区；只有用户点击界面「分析」或调用 `code-context.analyze` 时，插件才会让 cgr 在工作区建立或同步 `.cgr/` 索引。

所有方法都注册在 `code-context` 能力下，没有 Consumer。启动时不连带启动其他插件。工作区和会话由 Session 核对，只有用户主动起草注释时才调用模型。Go 工作区可向 [Prompter](../prompter/README.md#代码建议) 提供按需的阅读成本和变更建议。

## 从地图生成一条修改请求

1. 在会话侧栏选好工作区，进入「设置 → 插件」启动 `code-context`，切到中央的「代码地图」。Go 工作区可直接使用；非 Go 工作区点击顶部「分析」会自动调用随包 cgr 建立或同步索引，也可在配置中指定 `cgr_path`。
2. 双击包和文件下钻，或按 `Ctrl K` 搜索方法。单击定位后，点击地图下方「详情」放大阅读。需要边看图边看源码时，切到右栏「代码详情」。
3. 在目标上点铅笔写单项要求，在关联节点上点加号，再到「修改范围」把关联节点改为「仅供参考」。
4. 在详情里手写注释或申请起草。检查草稿并批准，输入整体需求，点击「生成提示词」核对范围与注释，最后选择发送到当前对话、复制或保存为 Markdown。

## 方法

| 方法 | 说明 |
|---|---|
| `code-context.snapshot` | 读取工作区并返回可序列化快照和修订号 |
| `code-context.analyze` | 用户显式触发分析，必要时自动调用 cgr 建立或同步索引后返回快照 |
| `code-context.source` | 按快照修订号和行范围读取源码片段 |
| `code-context.draft` | 根据节点结构信息生成注释草稿，供用户审批 |
| `code-context.info` | 向 `tools` 返回 `code_explore` 和 `code_impact` 定义 |
| `code-context.explore` | `code_explore` 的实现，查找定义、签名和直接依赖 |
| `code-context.impact` | `code_impact` 的实现，查找直接上游依赖 |
| `code-context.advise` | 供 Prompter 按预算请求结构化建议，不进入模型工具目录 |

### snapshot

请求：

```json
{"workspace": "E:/project", "session_id": "s-1", "refresh": false}
```

- `session_id` 非空时通过 `session.info` 读取会话工作区，并与传入的 `workspace` 核对。
- 没有 `session_id` 时通过 `workspace.list` 解析；省略 `workspace` 时取当前选中的工作区。
- 只接受已登记的工作区目录，解析符号链接后分析。
- `refresh=true` 跳过缓存重新分析，但仍只读取现有索引，不创建或同步 CodeGraph 索引；需要自动准备索引时调用 `analyze`。未刷新时同一工作区 15 秒内复用已有快照，同一实例最多保留两个工作区的快照。

响应在顶层携带快照字段与元数据：

```json
{
  "name": "my-go-lite-agent",
  "workspace": "E:/Projects/my-go-lite-agent",
  "backend": "go",
  "revision": "fd430ad2…",
  "created": "2026-12-16T23:20:01+08:00",
  "packages": [],
  "warnings": []
}
```

`backend` 为 `go` 或 `cgr`。`revision` 是分析后端、结构数据与各文件版本信息共同计算的 SHA-256。客户端应原样回传。文件版本信息只在插件进程内保存，无法单凭导出的结构 JSON 重算修订号。

### analyze

请求与 `snapshot` 相同，不需要 `refresh`：

```json
{"workspace": "E:/project", "session_id": "s-1"}
```

- 供界面顶部「分析」按钮调用，始终跳过缓存重新分析，并允许准备本地 CodeGraph 索引。
- `backend=cgr`，或 `backend=auto` 且工作区已有有效 `.cgr/manifest`：已有有效本地索引时运行 `cgr sync <workspace>`，否则运行 `cgr init <workspace>`，再导出 SQLite 快照。同步失败但现有索引仍可读时返回快照并在 `warnings` 首条说明；无法读取时 `auto` 回退 Go，`cgr` 返回错误。
- `backend=auto` 且没有 `.cgr/manifest`：先运行 Go 分析；存在 Go 包时保持 Go 后端，没有 Go 包时运行 `cgr init <workspace>` 并用 CodeGraph 分析，失败则回退 Go 并在警告中说明原因。
- `backend=go`：只重新运行 Go 分析，不创建或更新 `.cgr/`。
- 响应结构与 `snapshot` 相同，成功分析后的 `revision` 可用于 `source`、`draft` 和后续查询。

### source

请求：

```json
{
  "workspace": "E:/project",
  "session_id": "s-1",
  "revision": "<snapshot.revision>",
  "path": "plugins/agent/functions.go",
  "line": 355,
  "end": 392,
  "max_lines": 400
}
```

- `revision` 必须与当前缓存快照一致，否则返回 `code_snapshot_expired`。
- `path` 必须是当前快照中的文件路径；其他路径、越界路径和未进入快照的文件会被拒绝。
- `line`、`end` 为可选的 1 起始行范围；省略时从第 1 行读到文件末尾。`max_lines` 默认 400，最大 800。
- Go 文件按分析时的内容摘要核对。CodeGraph SQLite 导出没有内容摘要，按快照时的文件大小和修改时间核对，无法识别同时保持这两项不变的改写。发现变化时返回 `code_snapshot_expired`。
- 单文件最多预览前 2 MiB，`total` 只统计可预览部分。每次返回最多 256 KiB，超限会标记 `truncated`。优先保留完整行，首行本身超限时仅返回该行的前缀。连续空行保留原行号。

响应：

```json
{
  "path": "plugins/agent/functions.go",
  "start": 355,
  "end": 392,
  "total": 620,
  "content": "func (p *plugin) callLLM(…) {…}",
  "truncated": false
}
```

文件缺失或打开失败返回 `code_source_unavailable`。

### draft

请求：

```json
{
  "workspace": "E:/project",
  "session_id": "s-1",
  "model": "deepseek-v4.1-flash",
  "revision": "<snapshot.revision>",
  "ids": ["plugins/agent#plugin.callLLM", "plugins/agent#plugin"]
}
```

一次可提交 1 至 8 个节点。修订号不匹配或快照已被淘汰时返回 `code_snapshot_expired`。未知或重复的节点 ID 返回 `bad_arguments`。界面在确认起草时读取当前模型，`model` 为空时由 `llm.stream` 使用默认模型。起草使用缓存的结构，文件改动后应先刷新。

插件只向模型发送所选节点的结构信息：名称、类型、位置，以及截断后的签名、源码注释、成员名和上下游节点名。不发送源码正文、会话历史或客户端编写的提示词。模型必须返回等长的 JSON 字符串数组，可带 JSON 代码块围栏。

响应：

```json
{"drafts": {"plugins/agent#plugin.callLLM": "负责发起 LLM 流式调用…"}}
```

草稿不落盘，由 UI 保存为待审批状态。模型调用超时 2 分钟，同实例最多并发 2 个起草请求。

### 工具

`code_explore` 和 `code_impact` 由 `tools` 插件动态发现，只有 code-context 启动后才进入工具目录。两个工具共用参数：

```json
{"query": "callLLM", "refresh": false}
```

`tools` 在载荷外层附带 `session_id` 或 `workspace`。`query` 必填，长度不超过 512 字节；`arguments` 不接受未知字段。

`code_explore` 返回节点定义、签名、成员和直接上下游，`code_impact` 侧重直接上游。精确命中节点 ID 时优先返回该节点。精确命中 SDK 路由键时，直接列出消费端、提供端与调用点的位置，最多 16 条，排列顺序不表示运行顺序。其余查询按名称、路径和关键词等匹配，最多返回 6 个命中。

结果包含 `content`、`is_error`、`truncated`。成功时 `meta.revision` 和 `meta.created` 分别记录修订号与快照时间，正文不包含扫描时间，便于重复查询复用。分析失败时返回 `is_error=true` 的文本结果。

### advise

Prompter 通过普通插件请求调用。该方法不执行工具，不调用模型，不写会话。请求示例

```json
{
  "session_id": "s-1",
  "turn_id": "t-1",
  "step": 3,
  "remaining_steps": 12,
  "budget_tokens": 160,
  "user_seq": 4,
  "targets": ["llm.stream"],
  "observations": []
}
```

- 要求 `session_id`，通过当前执行上下文的 `session.info` 解析工作区。可选 `workspace` 和 `history_id` 必须与会话一致。请求最大 32 KiB。
- `targets` 最多 6 个精确标识符、相对路径或路由键，每项最多 256 字节。普通名称有歧义时跳过。
- `observations` 最多 16 条，按 `seq` 递增。每项包含 `operation`、工作区相对 `path`、`sha256` 和可选的毫秒时间戳 `timestamp`。`read` 带 1 起始的 `start`、`end`，摘要取自 [File Tools](../file-tools/README.md#调用结果) 的 `range_sha256`。`edit`、`write` 使用写入后的整文件摘要。
- 只使用 Go 索引。首次请求或缓存到期时返回 `{"ready":false,"items":[]}` 并在后台合并刷新。每实例最多两个工作区待刷新，复用已有的单次扫描并发限制。建议请求不会启动外部 CodeGraph 或 SQLite。
- 每次最多核对 6 个已索引文件的实际内容。发现版本漂移就使旧快照失效，后台重建期间跳过建议。比较读段时保留原始换行。更晚的完整覆盖读取会替代旧读段。
- 就绪响应含 `ready=true`、`revision` 和最多 8 个 `items`。每项包含 `kind`、`source_seq`、`path`、`start`、`end`、当前文件 `sha256`，以及可选的 `symbol` 和 `estimated_read_tokens`。估算值表示读取该范围的文本成本。响应不含源码、注释、会话正文或执行指令。

| kind | 依据 |
|---|---|
| `stale_read` | 已读行范围的内容摘要与当前版本不符 |
| `declaration_changed`、`caller` | 写入后读段已过期，前后两版图显示声明或路由发生变化，附最多三个可定位的直接调用方 |
| `repeat_read` | 最近写入后，同一范围的读取内容重复且仍有效 |
| `location` | 精确匹配的 Go 文件或唯一符号 |
| `consume`、`register`、`call` | 静态路由对应的消费端、提供端和调用点 |

## 快照结构

快照按包、文件、符号组织：

```json
{
  "name": "project",
  "packages": [
    {
      "id": "plugins/agent",
      "name": "agent",
      "goName": "main",
      "lines": 1840,
      "files": [
        {
          "id": "plugins/agent/functions.go",
          "name": "functions.go",
          "language": "go",
          "lines": 620,
          "imports": ["pluginsdk", "plugins/tools"],
          "external": ["github.com/example/dep"],
          "symbols": [
            {
              "id": "plugins/agent#plugin.callLLM",
              "name": "callLLM",
              "kind": "method",
              "recv": "plugin",
              "receiverId": "plugins/agent#plugin",
              "line": 355,
              "end": 392,
              "sig": "func (p *plugin) callLLM(…)",
              "doc": "…",
              "fields": [],
              "calls": ["pluginsdk#Plugin.CallWithCallback"],
              "refs": ["plugins/agent#llmStreamReq"],
              "routes": [{"kind": "call", "key": "llm.stream"}]
            }
          ]
        }
      ]
    }
  ],
  "warnings": []
}
```

- 包 `id` 和文件 `id` 是工作区相对路径，根目录分别为 `.` 和文件名；`imports` 指向仓库内包目录，`external` 保留外部导入路径。CodeGraph 中能解析到仓库内具体文件的导入另记入 `fileImports`（目标文件 ID），关系图据此连出文件到文件的导入边；同目录包含只出现在 `fileImports`，不会产生指向自身目录的包导入。
- 符号 `kind` 取 `struct`、`interface`、`type`、`method` 或 `func`。符号 `id` 通常为 `包目录#接收者.名称` 或 `包目录#名称`；多个 `init` 追加文件名，重名声明追加文件名与位置。
- `line`、`end` 为 1 起始的物理行号，`//line` 指令不会改写位置。
- `fields` 保存结构体字段或接口成员文本，`calls` 是静态调用目标，`refs` 是其他标识符引用。两个后端都可用 `receiverId` 指向所属类型节点。Go 支持跨文件方法、泛型接收者和接口方法，类型归属有歧义时省略该字段。
- `routes` 来自 SDK 调用。`register`、`consume` 保存已注册处理函数，`call` 保存调用键。支持字符串字面量和可静态求值的字符串常量。

界面和工具把 `call` 与同键的 `register`/`consume` 连成推断的跨插件关系，显示为「路由」。动态分派、变量传入的键和运行期顺序可能缺失，图上没有连线不代表没有依赖。

## 分析后端

### Go AST

`backend=go` 或 `auto` 且工作区没有 `.cgr/manifest` 时使用 Go 分析器：

- 使用 `go/parser` 与 `go/types` 做部分类型检查，支持没有 `go.mod`、多模块和存在语法错误的工作区；外部依赖无法解析时不阻断仓库内符号和方法解析。
- 跳过 `_test.go`、生成文件、以 `.` 或 `_` 开头的文件、隐藏目录，以及 `vendor`、`node_modules`、`dist`、`build`、`target`、`out`、`coverage`、`testdata`、`__pycache__`、`docs/progress`、`docs/archive/progress`。
- 遵循构建约束；单文件上限 1 MiB，源码总量上限 12 MiB，最多 4096 个文件、100000 个遍历条目。达到上限或遇到解析问题时写入 `warnings`，最多保留 12 条。
- 不解析外部模块的类型信息；跨包调用只解析工作区模块内可定位的符号。

### CodeGraph

`backend=cgr`，或 `backend=auto` 且工作区根目录存在普通文件 `.cgr/manifest` 时使用 CodeGraph，用于非 Go 仓库：

- 只接受工作区根目录自己的 `.cgr/`，不会使用父目录的索引；校验 manifest 中的分段名、文件数和节点数上限。
- 调用 `cgr --path <workspace> --no-sync export --sqlite <临时文件>`，再通过 `sqlite3 -init <空设备> -batch -readonly -json` 查询导出快照。要求 `PATH` 中有支持 `-json` 的 `sqlite3`。
- 校验导出元数据的 `schema_version=1` 和 `project_root` 与当前工作区一致。
- 按导出标志排除生成文件和测试文件。跳过缺失、大小变化或修改时间晚于索引清单的文件，并提示点击「分析」或运行 `cgr sync`。`snapshot`、工具查询和后台刷新只读取现有索引，不调用 `cgr init` 或 `cgr sync`；只有显式 `analyze` 动作会自动建立或同步索引。
- 文件、符号、导入和关联数量分别限制在 4096、20000、100000、100000；节点记录上限 40000 条。
- 类型映射：`class`、`struct` 归为结构体，`interface`、`trait`、`protocol` 归为接口，`enum`、`type_alias`、`union` 归为类型，`method` 为方法，`function`、`component`、`route` 为函数；字段、属性和枚举成员进入 `fields`。`calls` 关联进入 `calls`，其他关联进入 `refs`。
- 类外定义的方法（如 C++ `.cpp` 中的 `Type::method`、其他语言的 `Type.method`）在导出数据中挂到文件节点而不是类节点，插件按 `qualified_name` 查找唯一所属类型，补全 `recv` 和 `receiverId`；同名类型有多个候选时省略归属，不猜测。
- 导入按目标区分：`target_file` 指向仓库内文件时记入 `fileImports`，目标位于其他目录时同时把目录记入 `imports`；无法解析的导入（例如 `<vector>`）记入 `external`。
- 已知限制：CodeGraph 0.3.1 的 C++ 提取不产生类成员变量节点，因此 C++ 类没有 `fields`；导出数据本身缺少的枚举成员或符号也不会出现。需要完整字段信息时，应先在索引侧确认该语言是否支持字段提取。
- `auto` 模式下工作区没有 Go 文件且根目录没有 `.cgr/manifest` 时，`snapshot` 返回空快照并在 `warnings` 中提示点击「分析」由随包 cgr 建立索引。

`auto` 模式下 CodeGraph 失败会回退到 Go 分析，并把原因放在警告首条；`cgr` 模式直接返回错误。快照 JSON 超过 12 MiB 时返回 `code_snapshot_large`。

### 配置

`config.json`（由 `config.example.json` 生成）：

```json
{
  "backend": "auto",
  "cgr_path": ""
}
```

- `backend` 取 `auto`、`go` 或 `cgr`。
- `cgr_path` 是 cgr 可执行文件的绝对路径。留空时按以下顺序查找：插件可执行文件所在目录（解析符号链接，随包 cgr 放在这里即可）、当前工作目录、`PATH` 中的 `cgr`。
- 配置在插件启动时读取，修改后需要在插件中心重启插件。CodeGraph 索引通常由界面「分析」或 `code-context.analyze` 自动建立和同步，也可手动运行 `cgr init <workspace>`、`cgr sync <workspace>`。Windows 发行包的随包二进制位于 `dist/plugins/code-context/cgr.exe`，例如 `dist\plugins\code-context\cgr.exe init E:\Projects\tomori-lang-cpp`。

## UI

| 组件 | mount_id | slot |
|---|---|---|
| `code-context-board` | `map` | `center` |
| `code-context-inspector` | `detail` | `right` |

插件同时占用中心槽和右栏：

- 中心槽注册「代码地图」页签（排序 50），直接展示热力图/关系图和需求编辑器，不再内置右侧详情栏。
- 右栏注册「代码详情」页签（排序 17），展示当前选中节点的详情、注释、关联和源码，并响应中心地图的节点选择。两个组件由同一插件入口加载，共享选择、注释和范围状态。

界面使用平台 `--la-*` 主题令牌，跟随浅色/深色主题切换；弹窗和提示挂在页面级浮层上，中心地图页签隐藏时右栏仍可打开注释等对话框。

中心地图包含：

- **分析**：顶部「分析」按钮重新分析工作区。Go 工作区刷新 Go 结构；非 Go 工作区自动调用随包 cgr 建立或同步 `.cgr/` 索引。分析期间显示「正在分析工作区…」，完成后保留当前节点位置并更新快照。首次打开页签、切换工作区和回合结束后的自动加载仍只调用 `snapshot` 读取现有索引。
- **热力图**：图块面积按代码行数分配，并为小节点保留最小面积。颜色按当前页指标排名（由浅到深），可切换符号数、代码行数和关联数；每页最多 96 个图块。空间充足时图块会显示节点注释（已确认注释优先，其次源码注释）。双击进入下一层（包 → 文件 → 符号或方法）。
- **图块操作**：右上角 `＋/✓` 加入或移出修改范围，铅笔按钮打开「描述如何修改」并为该节点填写单项要求（保存后加入「允许修改」范围）。单击节点更新右栏「代码详情」。
- **热力图悬停** 鼠标移入节点时立即展开浮窗。包或文件包含的符号不超过 200 个时展示完整列表，超过 200 个时只提示数量。悬停结构体、函数或方法会立即请求带行号的源码片段，最多展示 16 行。鼠标可以移入浮窗滚动阅读、选择文字，移出节点和浮窗或按 `Esc` 收起。顶部「悬停查看」开关的偏好保存在浏览器本地。
- **关系图**：通过目录树展开包、文件和符号，点选节点可同步查看右侧详情。支持按关联类型筛选、仅显示相关节点、沿路径返回和编辑当前节点的修改要求。画布一次显示当前节点的一层上下游，关系类型包括调用、引用、拥有方法、导入和推断路由。上下游卡片较多时分页显示，点选卡片继续追踪，可加入或移出范围。
- **搜索与筛选** 支持 `Ctrl K` 搜索包、路径、符号和静态路由键。也可直接粘贴工具返回的节点 ID、使用反斜杠的仓库相对路径或地图复制的位置。可按节点类型和包筛选，每页显示 80 项，查询或筛选变化时回到第一页顶部。回车定位当前页首条，结果旁的加号可直接加入范围。
- **选择范围**：图块上的 `＋/✓`、`Shift` 单击、拖拽框选或多选模式（`M`）都可切换选择。框选采用切换语义：已选节点再次被框选会移出范围。范围项可设为「允许修改」或「仅供参考」，并填写单项要求。`F` 放大地图，`Esc` 退出放大。
- **提示词**：输入整体需求后按 `Ctrl Enter` 或点击「生成提示词」，预览可继续编辑。提示词包含整体需求、允许修改范围、仅供参考范围、单项要求、已确认注释和范围约束说明。点击「发送到当前对话」时，地图通过 `liteharness:session-send` 请求 [Session](../session/README.md#从其他面板发送) 发送预览中的文本。若未能发送，预览保持打开，仍可复制或保存 `.md`。快照说明中可导出分析 JSON。
- **刷新与失效目标** 在同一会话重新分析时，按节点 ID 尽量恢复位置、视图、详情页签与配色指标。当前快照找不到的目标会在「逐项要求」处显示失效数量，预览时提示并排除。单项要求保留到该 ID 再次出现，也可手动移除。清空范围会一起清除失效项。

右栏「代码详情」包含：

- 节点名称、类型、路径、签名或分组统计、加入范围和修改要求按钮。
- 注释编辑与 Agent 起草审批、关联节点跳转、字段/方法/符号/文件/导入分区列表。
- 符号和文件默认打开「源码」页签。文件从头展示，符号限于声明行范围，每段最多 400 行，可用左右按钮切换。隐藏的详情栏不主动请求源码，悬停预览单独按需读取。
- 地图下方的「详情」可用较宽的弹窗查看同一节点，保留当前页签，按 `Esc` 关闭后恢复到右栏。无需切换右栏当前正在使用的其他页签。
- 在中心地图或关系图中选择节点时同步刷新；点击列表项可驱动中心地图定位、展开或切换关系图。

注释功能：节点可手动填写注释，或点击「Agent 起草」请求当前模型生成草稿。可在「注释库」批量起草（每次最多 8 个）并审批、编辑、驳回或移除。模型草稿在批准前不会进入提示词。节点优先展示个人注释，其次展示源码注释。

注释、待审批草稿、选择范围、单项要求和整体需求保存在当前浏览器 `localStorage`，按工作区或工作区 + 会话隔离，不上传到 Host，也不写入 Session Fact。已确认注释和草稿可跨会话复用，选择范围和需求按会话保存；悬停查看开关保存在同一浏览器的全局偏好中。切换浏览器或清除站点数据后不会保留。

组件消费并广播 Session UI 的共享事件：

- 挂载和 `resync` 时广播 `liteharness:session-request`，通过 `liteharness:session-changed` 跟随当前工作区和会话；切换工作区或会话时卸载地图并清空快照。
- 收到 `liteharness:turn-settled` 后标记快照可能过期并提示「重新分析」；切回页签时只读取现有索引，点击「重新分析」才调用 `analyze` 更新索引。
- 只在页签可见时自动加载快照，隐藏时不请求。

## 错误

| 码 | 含义 |
|---|---|
| `code_workspace_invalid` | 工作区未登记，或会话与传入工作区不一致 |
| `code_snapshot_large` | 快照 JSON 超过 12 MiB |
| `code_snapshot_expired` | 快照不存在、修订号不匹配，或读取源码时检测到文件已变更 |
| `code_source_unavailable` | 源码文件缺失或读取失败 |
| `code_draft_invalid` | 模型返回的注释格式、数量或长度无效 |
| `bad_arguments` | 参数无效、缺失查询词或节点不合法 |
| `call_deadline_exceeded` / `call_cancelled` | 分析、起草或上游调用超时或被取消 |

CodeGraph `init`/`sync`、导出、manifest 或 SQLite 查询失败返回带说明的 `handler_error`；`analyze` 和 `snapshot` 在 `auto` 模式下会回退到 Go 分析并在快照警告中说明。

## 边界

- 不写源文件，不修改 Git 状态；源码预览只读取当前快照中列出的文件。显式点击「分析」时，插件会通过 cgr 在工作区创建或更新 `.cgr/` 索引（默认在 `.cgr/.gitignore` 中忽略该目录）。
- 不在后台自动建立或同步 CodeGraph 索引；只有用户显式点击「分析」或调用 `code-context.analyze` 时才运行 `cgr init` 或 `cgr sync`。
- 静态关系只覆盖可解析的调用、引用和常量 SDK 路由，不分析动态分派、反射或运行时拼出的 capability/method。
- 圈选仅表达意图，不授予 Agent 修改权限。生成预览不会自动发送请求。
- 注释和草稿保存在浏览器本地；插件不提供跨设备同步。
- 排除规则取决于分析后端，CodeGraph 依赖索引的分类标志。单独运行外部索引程序前，应先配置好项目所需的排除规则。

## 验证

```bash
go test ./plugins/code-context
node --test plugins/code-context/map.test.mjs
```

Node 测试默认检查关系和搜索。环境中有 Chrome、可被 Node 加载的 Playwright 及最新的 `dist/plugins/code-context/ui` 时，设置环境变量 `CODE_CONTEXT_TEST_BROWSER=1` 再运行 Node 测试，可额外验证跨 Shadow DOM 的搜索、选点、注释审批，以及悬停展开的数量边界、鼠标移入和滚动。组件测试在浏览器中提供固定快照与模型响应，无需启动 Host。

使用真实 CodeGraph CLI 的集成测试需要显式指定二进制，并确保 `PATH` 中有支持 `-json` 的 `sqlite3`：

```bash
CODE_CONTEXT_TEST_CGR="$PWD/dist/plugins/code-context/cgr.exe" go test ./plugins/code-context -run 'TestCGRExport|TestCGRCPPOutOfLineMembers|TestCGRAnalyzeIndexesOnDemand|TestCGRAnalyzeBackendCreatesIndex'
```

测试会在临时目录创建索引，不会初始化当前工作区。`TestCGRAnalyzeIndexesOnDemand` 验证手动分析自动 `cgr init`、变更后 `cgr sync` 以及普通 `snapshot` 保持只读；`TestCGRCPPOutOfLineMembers` 验证 C++ 类外方法的接收者归属、文件级导入和关系图边。
