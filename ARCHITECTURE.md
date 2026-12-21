# ARCHITECTURE

Lite Harness 采用 Host 薄内核加进程外 Plugin 的结构。Host 只负责平台能力。Plugin 提供业务能力，并通过统一 Frame 与 Host 通信。

## 1. 总体结构

```mermaid
flowchart TB
    Browser[Browser] --> Bridge[Host Web Bridge]
    Desktop[MyGo WebView] --> Bridge
    Bridge --> Host[Host]
    Host --> SDK[pluginsdk]
    SDK --> PA[Plugin A]
    SDK --> PB[Plugin B]
    SDK --> PC[Plugin C]
    PA --> Host
    PB --> Host
    PC --> Host
```

Plugin A、Plugin B 和 Plugin C 只是结构示例。项目不指定插件种类，也不要求所有插件组成某个固定产品。

## 2. 平台模块

| 模块 | 职责 | 非职责 |
|---|---|---|
| `protocol` | Frame 编解码、版本和错误码 | 业务数据 |
| `pluginsdk` | 注册、Call、Event、插件 UI 驱动接口 | 页面布局 |
| `internal/host` | Plugin Instance、执行上下文、Frame 路由、pending 和外部 Call 入口 | 业务策略 |
| `internal/plugin` | Manifest 发现和 autostart 筛选 | 运行业务 |
| `internal/webui` | Shell、Mount Bootstrap、静态资源和 Browser Bridge | 插件业务状态 |
| `internal/app` | 组装 Host 和 WebUI，建立 HTTP 监听，协调插件、长连接和服务退出 | 窗口与系统信号 |
| `cmd/lite-harness-server` | 启动独立服务，接收退出信号 | 桌面窗口 |
| `cmd/lite-harness-desktop` | 在进程内启动服务，管理 MyGo 窗口、外链和下载，窗口退出时关闭服务 | 插件业务 |

`plugins/` 是扩展层。插件能力、数据模型和 UI 由各自目录定义。

## 3. Frame 路由

```mermaid
sequenceDiagram
    participant A as Plugin A
    participant H as Host
    participant B as Plugin B
    A->>H: req capability=example method=run
    H->>B: req from=A id=fwd-N
    B-->>H: evt id=fwd-N
    H-->>A: evt id=A-N
    B->>H: res id=fwd-N
    H->>A: res id=A-N from=B
```

路由键是 `(capability, method)`。`from` 由 Host 注入，只用于溯源。插件名不参与路由。

插件发出的业务请求和 WebUI 经 Bridge 发出的业务请求使用同一条消费链。Host 从活动实例的运行时注册中选取精确匹配该方法的 Consumer，按优先级从高到低依次处理。Consumer 可以短路返回，也可以调用 `Request.Proceed` 将原始或改写后的载荷交给下一跳。成功移交后只收到确认，最终响应和归属事件交给原始调用方。没有匹配的 Consumer 时直接到达 Provider。WebUI 不能直接调用 Host 控制方法。

执行上下文提供第二层调度。它把 Capability 绑定到 Plugin Instance。无上下文调用进入默认实例，有上下文调用进入绑定实例。Plugin Instance 不改变插件身份。

## 4. 扩展模型

Plugin 自己决定三件事：

- 提供哪些 Capability；
- 如何保存业务状态；
- 哪些 Component 负责前端展示。

Host 不读取插件业务状态。Host 只装载静态资源，并把 Call、State、Command 路由到正确目标。

```text
Plugin Manifest      静态声明
Plugin Runtime       业务执行
Plugin Component     业务展示
Plugin Storage       业务持久化
```

这四部分都属于插件。项目整体文档只定义它们与 Host 的接口。

### 清单声明与运行时注册

| 清单字段 | 元素 | 对应行为 |
|---|---|---|
| `provides` | Capability 名 | `sdk.Register(capability, method, handler)` 注册末端 Provider |
| `requires` | Capability 名 | `sdk.Call` 及其带上下文、事件回调的变体调用下游 |
| `consumes` | Capability 名 | `sdk.Consume(capability, method, handler)` 注册前置处理，放行时调用 `Proceed` |

这三个字段分别是去重的字符串列表。相同能力可以出现在多个列表里。方法名只出现在运行时注册和调用中，清单不会为整个能力注册拦截器。Host 在插件快照中公开声明，实际选路以实例的 `host.register` 上报为准。调用或消费某个能力不会自动启动其实现。可选 Consumer 停用后，调用方发出的基础请求仍须满足 Provider 的输入契约。

Manifest 的 `tool_providers` 声明插件通过 `capability.info` 暴露的工具 Capability。
Tools 依据活动插件的该声明发现 Provider，不维护 Provider 白名单。

## 5. WebUI 组成

```text
Host WebUI
├── Host Shell
├── Slot Registry
├── Component Loader
├── Settings Renderer
└── Browser Bridge

Plugin Web Component
├── setData(state)
├── runCommand(command, payload)
├── connectedCallback()
└── disconnectedCallback()
```

Component 由插件拥有。Host 只负责装载和连接。Component 的业务状态契约写在插件文档中。

桌面版与独立 Server 复用 `internal/app` 的启动和关闭流程。桌面版仅监听本机回环地址，WebView 直接加载本进程实际监听的 URL。关闭最后一个窗口后，桌面进程等待 Host 和 WebUI 关闭再退出。独立 Server 的生命周期由其自身的退出信号控制。

WebView 与浏览器共用同一套 HTTP 和 WebSocket 接口。窗口使用 MyGo 的 `Untrusted` 模式，插件页面无法直接调用 MyGo 原生方法。用户点击新窗口打开的 HTTP(S) 链接时，由系统浏览器处理。文件下载由用户选择保存位置。

窗口宽度不超过 900 像素时，Host Shell 默认显示主视图。
顶部按钮可切换左右侧栏和主视图。切换时保留已挂载的组件。
插件中心支持按名称或能力搜索，宽屏并排显示列表和详情，窄屏在两者间切换。

插件中心的「自启动」开关对已发现的插件可用，包括未运行的插件。
插件快照的 `autostart` 对应清单中的同名字段，缺省为 `false`。
`POST /bridge/plugins/{plugin}/autostart` 接受 `{"autostart": true}` 或 `{"autostart": false}`。
Host 直接写入运行目录的 `plugin.json`，返回更新后的 Bootstrap，当前实例保持原状。
下次启动服务时，Host 只启动勾选了自启动的插件。
重新构建对应插件时，构建脚本会用源码清单覆盖运行目录的清单。

Web Bridge 在每个页面复用一条 WebSocket。
`ui` 通道接收 State、Command 和调用生命周期。
`call:<id>` 通道通过 `after` 恢复增量。
订阅时设置 `result_only` 可只接收终态。
改变订阅不会取消执行中的 Call。
普通请求和任务启动仍走 HTTP。
已完成的回放最多保留 10 分钟。
超过 1024 条记录或估算 64 MiB 时先淘汰旧记录。
执行中的 Call 不参与该淘汰。

## 6. 消息边界

Host 只理解平台字段：

```text
id
type
from
context_id
capability
method
payload
error_code
error_msg
```

`payload` 对 Host 不透明。插件方法 payload、Fact、View State 和业务错误由插件文档定义。

## 7. 目录映射

| 契约 | 位置 |
|---|---|
| Frame | `protocol/` |
| 插件 SDK | `pluginsdk/` |
| Host 路由 | `internal/host/` |
| WebUI | `internal/webui/` |
| Manifest | `internal/plugin/` |
| 平台规范 | 根目录 Markdown 文档 |
| 历史记录、测试与调研 | `docs/progress/`、`docs/testing/`、`docs/research/` |
| 插件契约 | `plugins/<name>/` |
