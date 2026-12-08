状态：当前实现

# WebUI 主题与交互大修技术日志

日期：2026-12-02
范围：Host Shell、插件中心、会话插件 UI、Git、Prompter、Subagent、Sandbox。
参考：deepseek-harness 的前端令牌与布局，本地端口 `3080`。

## 1. 背景与目标

本轮工作来自一次完整的真实使用评审。
评审通过浏览器逐项操作现有 WebUI。
评审收集了视觉效果与交互逻辑问题。
用户确认了修复范围与呈现方式。

目标共四项：

1. 采用 deepseek-harness 风格的中性视觉。
2. 提供浅色与深色模式，默认跟随系统。
3. 修复插件中心依赖图空白。
4. 收敛会话时间线，折叠工具调用并渲染多模态。

另确认四项补充范围：

- 细节 bug：附件按钮、单挂载页签条、文案统一。
- 插件面板主题统一：Git、记录、上下文、MCP、子代理、沙箱。
- 插件中心详情与设置的排版优化。
- Markdown 增强：表格、图片与代码复制。

## 2. 决策记录

| 决策点 | 结论 |
|---|---|
| 主题默认 | 跟随系统；顶栏可切换；选择持久化到 `localStorage` |
| 工具调用形态 | 折叠卡片；默认收起；失败自动展开 |
| 补充范围 | 四项全部纳入本轮 |
| 验证方式 | 在 `dist/` 构建成果上做真实浏览器操作 |

## 3. 问题清单与根因

### 3.1 主题割裂

现象：外壳深色，会话面板浅色，Git 面板深浅混搭。
根因：存在两套互不相通的令牌体系。

- `--la-*` 只服务 Shell 组件。
- `--sx-*` 硬编码在会话面板的 `:host` 上。
- 各插件又各自使用 `--surface` 等回退值。
- 全局没有任何主题切换入口。

### 3.2 插件图空白

现象：插件中心左侧图形区全黑，看不到节点。
定位：图模型正常，数据侧共 12 个节点、26 条边。
测量：所有节点的包围盒都是 0×0。
根因：SVG 内部片段用 `html` 模板渲染。
`html` 模板按 HTML 命名空间解析。
`g`、`path`、`text` 因此不是 SVG 元素，不显示。
`marker` 的属性也被小写为 `viewbox`、`refx` 等。

### 3.3 会话时间线噪音

- 工具结果以 `TOOL · …` 原样铺开，单条可达 67 KB。
- 截断后仍有 8 KB，占满整个视口。
- `[tool calls] N` 是占位文本，没有信息量。
- 用户消息的 `files` 完全不渲染。
- 已核对 JSONL：图片以 base64 存在，约 3.1 MB。
- 「重新开始」与「由此分支」是文字按钮。

### 3.4 附件按钮样式丢失

现象：输入框左侧的加号按钮呈深灰方块。
根因：`.input-row` 与 `.attach` 规则只写在 `TRACE_STYLES`。
`CHAT_STYLES` 没有这组规则，按钮退回浏览器默认样式。
这是样式放错作用域的疏漏。

### 3.5 单挂载页签条未隐藏

现象：左栏与中栏顶部各多一条「session」页签。
根因：`[hidden]` 被 `.slot-tabs { display: flex }` 覆盖。
作者样式优先于浏览器默认的 `[hidden]` 规则。

### 3.6 MCP / Skills 弹窗不可读

现象：白底弹窗上文字几乎不可见。
根因：弹窗表面使用 `--surface`，缺失时回退 `#fff`。
文字使用 `color: inherit`，继承深色外壳的浅色文字。

### 3.7 其余视觉问题

- 子代理弹窗在截图中呈悬浮卡片，缺少遮罩感。
- 供应商卡片的「编辑/复制/检查/删除」竖排断行。
- 多处中英文混用：Refresh、Facts、Context、SKILLS 等。
- 诊断徽标常驻 1 条，来源是 `agent/plugin.json`。
- 输入区重复显示工作区，模型行与页脚占用空间。
- Markdown 不支持表格、图片与代码复制。

### 3.8 诊断告警来源

`agent/plugin.json` 的 settings schema 带 `min` 与 `max`。
清单解析器只允许 `settings.schema[]` 的固定字段。
`min` 与 `max` 均不在允许列表，因此产生告警。
允许列表在 `internal/plugin/manifest.go`。
顶层 schema 不消费 `min` 与 `max`。
所以选择删除字段，而不是扩展解析器。

### 3.9 重启竞态诊断

服务重启时若页面仍开着，会出现 `method_not_found`。
已见两条：`workspace.list` 与 `prompter.context.get`。
原因是页面调用早于 session 插件完成注册。
这是既有启动竞态，本轮未改平台时序。

## 4. 设计与实现

### 4.1 主题令牌

[tokens.js](../../../internal/webui/web/ui/tokens.js) 已重写。
浅色为默认，深色由 `html[data-theme="dark"]` 切换。
令牌分为三层：

1. `--la-*`：平台语义色。
2. 兼容别名：`--text`、`--surface`、`--accent` 等。
3. 会话别名：`--sx-*` 全部指向 `--la-*`。

关键令牌对照：

| 令牌 | 浅色 | 深色 |
|---|---|---|
| `--la-bg` | `#ffffff` | `#151517` |
| `--la-sidebar` | `#f9fafb` | `#1b1b1c` |
| `--la-panel` | `#ffffff` | `#232324` |
| `--la-layer` | `#f5f7fa` | `#2c2c2e` |
| `--la-border` | `rgba(0,0,0,.10)` | `rgba(255,255,255,.10)` |
| `--la-text` | `#0f1115` | `#f9fafb` |
| `--la-muted` | `#61666b` | `#adb2b8` |
| `--la-accent` | `#4176e6` | `#5686fe` |
| `--la-success` | `#16a34a` | `#4ed17e` |
| `--la-danger` | `#dc2626` | `#f25a5a` |
| `--la-warning` | `#c2721a` | `#f7ad31` |
| `--la-user-bubble` | `#edf3fe` | `#2c2c2e` |
| `--la-code-bg` | `#f9fafb` | `#1b1b1c` |

滚动条与选区也改为令牌色。
滚动条宽度统一为 10 px，滑块半透明。

### 4.2 主题控制

新增 [theme.js](../../../internal/webui/web/app/shell/theme.js)。
职责四条：

- 读取 `localStorage` 中的显式选择。
- 无显式选择时跟随 `prefers-color-scheme`。
- 切换后写入存储并广播 `liteharness:theme-changed`。
- 监听系统变化，仅在无显式选择时生效。

[index.html](../../../internal/webui/web/index.html) 注入内联脚本。
脚本在样式加载前写入 `data-theme`，避免浅色闪屏。

[topbar.js](../../../internal/webui/web/app/shell/topbar.js) 增加切换按钮。
图标为太阳与月亮，按钮带 `aria-label` 与提示。
[app.js](../../../internal/webui/web/app/shell/app.js) 连接事件并向下传主题。

### 4.3 Shell 布局

顶栏改为 46 px，左侧品牌标记加连接状态点。
右侧动作收敛为三个图标按钮：插件、诊断、主题。
诊断计数为 0 时按钮禁用，有告警时用红色徽标。

[slot.js](../../../internal/webui/web/app/shell/slot.js) 修复页签条。
新增 `.slot-tabs[hidden]` 规则，单挂载栏位不再显示页签。
页签样式改为浅底卡片，激活项使用白色表面。
底部栏改为横向停靠条，只放子代理与 MCP / Skills。

[plugin-center.js](../../../internal/webui/web/app/shell/plugin-center.js) 重排弹窗。
圆角 18 px，遮罩加模糊，头部 56 px。
栅格改为 `1.35fr / 340px`，详情窗加左分隔线。

[plugin-detail.js](../../../internal/webui/web/app/shell/plugin-detail.js) 重排详情。
分节标题改为小号弱化文本。
芯片改为圆角胶囊，使用等宽字体。
注册方法与 UI 挂载标签改为中文优先。

[settings-form.js](../../../internal/webui/web/app/shell/settings-form.js) 统一控件。
输入框改用面板色，焦点环使用 `--la-ring`。
复选框使用 `accent-color` 跟随主题。

[diagnostics.js](../../../internal/webui/web/app/shell/diagnostics.js) 改为浮层卡片。
圆角 14 px，阴影使用令牌，代码徽标使用警示底色。

### 4.4 插件图修复

[plugin-graph.js](../../../internal/webui/web/app/shell/plugin-graph.js) 改用 `svg` 模板。
所有嵌套片段都通过 `svg` 标签创建。
包括 `marker`、边路径、边标签与节点分组。
属性大小写随之恢复：`viewBox`、`refX`、`markerWidth`。
边标签只在选中节点时显示，避免重复的「硬依赖」。
节点圆角从 8 px 调到 10 px，底色改为 `--la-sidebar`。

### 4.5 会话时间线

[chat.js](../../../plugins/session/ui/chat.js) 重构工具调用与多模态。

配对算法：

1. 收集 assistant 消息中的 `tool_calls[].id`。
2. 收集 `role=tool` 消息，按 `tool_call_id` 建索引。
3. 时间线中把配对结果挂到 assistant 消息上。
4. 已配对的工具消息不再单独成行。
5. 未配对的工具消息渲染为独立卡片。

工具卡片字段：

- 图标按工具名匹配：终端、代码、文件、技能、搜索、分叉。
- 摘要优先取 `command`，其次取 `query`、`path` 等。
- 状态来源于 `exit_code` 与错误前缀。
- 耗时为结果时间戳减调用消息时间戳。
- 参数以格式化 JSON 展示。
- 结果默认只挂前 8 KB，展开后补全。

缓存签名覆盖文本、思考、工具与附件。
签名包含结果长度与附件长度，避免旧模板复用。
用户消息渲染 `files` 中的图片。
图片以 `data:` URI 展示，最大 300×220。
点击图片打开原生 `dialog` lightbox。
lightbox 最大 90 vw，点击或 Esc 关闭。

「重新开始」与「由此分支」改为图标按钮。
悬停或聚焦时显示，带 `aria-label` 与标题。

输入区同步精简：

- 顶部模型行移除，模型选择并入操作行。
- 附件按钮改为幽灵按钮。
- 附件芯片增加缩略图。
- 页脚只保留发送提示。

### 4.6 Markdown 增强

[markdown.js](../../../plugins/session/ui/markdown.js) 扩展三类能力。

- GFM 表格：识别分隔行，支持左中右对齐。
- 图片：支持块级 `![]()` 与行内图片。
- 代码块：头部显示语言与复制按钮。

复制按钮带降级路径。
优先使用 `navigator.clipboard`。
失败时退回隐藏 `textarea` 与 `execCommand`。
列表与段落的既有解析逻辑保持不变。

### 4.7 会话样式

[styles.js](../../../plugins/session/ui/styles.js) 全量改写。
颜色全部改为平台令牌。
工具卡片、图片、lightbox、表格与代码头加入新样式。
`.msg-actions` 从 trace 样式迁回聊天样式。
动作按钮改为 26 px 图标按钮。

[icons.js](../../../plugins/session/ui/icons.js) 扩充图标。
新增 rewind、fork、tool、terminal、file、code、book、image 等。
`icon()` 支持传入描边宽度。

[trace.js](../../../plugins/session/ui/trace.js) 更新文案。
页签标题改为「记录」，头部标题同步。
刷新按钮提示改为「刷新记录」。

### 4.8 插件面板统一

- [git-tool/main.js](../../../plugins/git-tool/ui/main.js)：状态色、diff 色与分支徽标改用令牌。
- [prompter/context.js](../../../plugins/prompter/ui/context.js)：标题改为「上下文」，角色色改令牌。
- [prompter/resources.js](../../../plugins/prompter/ui/resources.js)：弹窗改令牌，文案中文化。
- [prompter/styles.js](../../../plugins/prompter/ui/styles.js)：错误与成功色改令牌。
- [subagent/main.js](../../../plugins/subagent/ui/main.js)：弹窗居中，遮罩、按钮与状态色统一。
- [sandbox/main.js](../../../plugins/sandbox/ui/main.js)：确认面板改为警示令牌，保留警示语义。
- [llm-openai/styles.js](../../../plugins/llm-openai/ui/styles.js)：供应商头部允许换行，操作按钮不换行。

### 4.9 诊断与文案

[agent/plugin.json](../../../plugins/agent/plugin.json) 删除两处字段。
移除 `settings.schema[2]` 的 `min` 与 `max`。
「Max steps」标签改为「最大步数」。
清单解析器未改动，避免扩大平台契约。

语言统一清单：

- Refresh → 刷新。
- Facts → 记录。
- Context → 上下文。
- SKILLS 区块提示、MCP 配置按钮与说明全部中文。
- 供应商、技能、子代理、沙箱相关提示保持中文。
- Git、MCP、Skills、Base URL、API Key 作为术语保留。

## 5. 文件改动清单

### 5.1 Host Shell

| 文件 | 改动 |
|---|---|
| [ui/tokens.js](../../../internal/webui/web/ui/tokens.js) | 重写为浅/深双主题令牌与兼容别名 |
| [shell/theme.js](../../../internal/webui/web/app/shell/theme.js) | 新增主题控制器 |
| [index.html](../../../internal/webui/web/index.html) | 增加防闪屏脚本与 `color-scheme` |
| [shell/topbar.js](../../../internal/webui/web/app/shell/topbar.js) | 新视觉、图标按钮、主题切换 |
| [shell/app.js](../../../internal/webui/web/app/shell/app.js) | 主题事件接线，底部栏底色调整 |
| [shell/slot.js](../../../internal/webui/web/app/shell/slot.js) | 单挂载页签隐藏，底部横向停靠 |
| [shell/plugin-graph.js](../../../internal/webui/web/app/shell/plugin-graph.js) | SVG 命名空间修复与重绘 |
| [shell/plugin-center.js](../../../internal/webui/web/app/shell/plugin-center.js) | 弹窗栅格与主题重排 |
| [shell/plugin-detail.js](../../../internal/webui/web/app/shell/plugin-detail.js) | 详情分节、芯片与按钮排版 |
| [shell/settings-form.js](../../../internal/webui/web/app/shell/settings-form.js) | 控件主题与焦点环 |
| [shell/diagnostics.js](../../../internal/webui/web/app/shell/diagnostics.js) | 诊断浮层主题 |

### 5.2 插件 UI

| 文件 | 改动 |
|---|---|
| [session/ui/chat.js](../../../plugins/session/ui/chat.js) | 工具卡片、图片渲染、图标动作、输入区 |
| [session/ui/styles.js](../../../plugins/session/ui/styles.js) | 令牌化与新增组件样式 |
| [session/ui/markdown.js](../../../plugins/session/ui/markdown.js) | 表格、图片、代码复制 |
| [session/ui/icons.js](../../../plugins/session/ui/icons.js) | 新增图标与描边参数 |
| [session/ui/trace.js](../../../plugins/session/ui/trace.js) | 标题与提示中文化 |
| [git-tool/ui/main.js](../../../plugins/git-tool/ui/main.js) | 状态与 diff 主题色 |
| [prompter/ui/context.js](../../../plugins/prompter/ui/context.js) | 标题、角色色 |
| [prompter/ui/resources.js](../../../plugins/prompter/ui/resources.js) | 弹窗主题与中文化 |
| [prompter/ui/styles.js](../../../plugins/prompter/ui/styles.js) | 状态色令牌化 |
| [subagent/ui/main.js](../../../plugins/subagent/ui/main.js) | 弹窗主题与布局 |
| [sandbox/ui/main.js](../../../plugins/sandbox/ui/main.js) | 警示面板主题化 |
| [llm-openai/ui/styles.js](../../../plugins/llm-openai/ui/styles.js) | 供应商卡片排版 |

### 5.3 清单

| 文件 | 改动 |
|---|---|
| [agent/plugin.json](../../../plugins/agent/plugin.json) | 删除 `min` 与 `max`，标签中文化 |

构建与产物：

- 使用 [scripts/build.sh](../../../scripts/build.sh) 与 [scripts/build.ps1](../../../scripts/build.ps1)。
- 重新生成 `dist/lite-harness-server` 与 `dist/lite-harness-server.exe`。
- 插件 UI 资产随构建复制到 `dist/plugins`。

## 6. 验证记录

### 6.1 环境

- 平台：Windows 10.0.26200。
- 浏览器：Edge，通过 Browser Connector 操控。
- 服务：`dist` 构建产物，`http://127.0.0.1:2333`。
- 数据：本地真实会话，未发送新消息。

### 6.2 步骤与结果

| 场景 | 操作 | 结果 |
|---|---|---|
| 主题浅色 | 首次加载 | 跟随系统，浅色生效，无闪屏 |
| 主题深色 | 点击月亮按钮 | 全局切换，刷新后保持 |
| 插件图 | 打开插件中心 | 12 节点、26 边可见 |
| 选中插件 | 点击 agent 节点 | 详情与设置加载，边高亮 |
| 工具卡片 | 打开含工具调用的会话 | 卡片折叠，名称与摘要正确 |
| 展开卡片 | 点击 file_glob | 参数与结果完整，耗时与状态正确 |
| 图片消息 | 打开「描述这张图」 | 缩略图显示，点击打开大图 |
| 图标动作 | 悬停用户消息 | 显示回退与分支图标 |
| MCP / Skills | 打开弹窗 | 文字可读，中文标签正确 |
| 子代理 | 打开弹窗 | 居中模态，遮罩正常 |
| 记录面板 | 深色下查看 | 文本与 JSON 可读 |
| Markdown | 模块级用例 | 表格 1 个、行 2 条、代码头 1 个、行内图 1 个 |
| 诊断 | 干净启动 | 无诊断条目 |
| 附件按钮 | 浅色与深色 | 幽灵按钮，无默认控件样式 |

### 6.3 根因证据

- 插件图节点包围盒：全部为 `0×0`。
- 会话图片数据长度：`3,123,628` 字符。
- 附件按钮计算样式：默认按钮样式，背景为系统灰。

## 7. 已知限制与遗留

1. 重启竞态仍可能产生诊断。
   页面在服务重启期间保持打开时，可能先调用后注册。
   已见 `workspace.list` 与 `prompter.context.get`。
   该问题属于既有启动时序，不在本轮改动范围。

2. 浏览器连接器截图曾两次卡住。
   页面包含 3.1 MB 的行内图片时触发。
   对 Edge 进程采样，CPU 无持续占用。
   页面未死循环，判定为连接器限制。

3. 增量构建存在漏检迹象。
   一次仅改 WebUI 资产的构建被判定为未变化。
   本轮通过删除 `dist/.build-cache` 中的 stamp 强制重建。
   观察：`go list` 输出 Windows 路径，与脚本的 MSYS 路径不匹配。
   是否修复构建脚本，待单独确认。

4. 测试浏览器保留了显式主题选择。
   手动切换会写入 `liteharness.theme`。
   清除站点数据后恢复「跟随系统」。

5. 流式中的工具卡片未做在线复测。
   本轮未发送新消息，避免消耗与数据变更。
   卡片逻辑基于已落库的步骤数据验证。

## 8. 运行与复现

Windows（推荐）：

```powershell
powershell -File scripts\build.ps1
.\dist\lite-harness-server.exe
```

Git Bash：

```bash
bash scripts/build.sh
./dist/lite-harness-server
```

浏览器打开 `http://127.0.0.1:2333`。
主题切换在顶栏右侧。
显式选择保存在 `localStorage` 的 `liteharness.theme`。

## 9. 参考

- deepseek-harness 设计令牌：`packages/client/ui-theme/src/styles`。
- 浅色与深色别名：`design-platform.css` 中的 `--dsw-alias-*`。
- 字体与圆角：`base.css` 中的 `--dsw-radius-*`。
- 本次复刻只取色阶、边框与圆角思路。
- 未复制其组件与业务代码。
