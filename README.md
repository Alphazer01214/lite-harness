<div align="center">

<img src="design/logo-l-core-tile.svg" width="88" alt="Lite Harness" />

# Lite Harness

**轻量化、可扩展的 Harness 框架。**

在浏览器里对话、调用工具、派子代理、看 Git diff。工作区留在本机，能力来自 13 个原生插件。
您还可以使用由 [MyGo](https://github.com/egoist/mygo) 框架支持的桌面端应用，避免浏览器导致的高资源占用。

[开发](#开发) · [核心特性](#核心特性) · [插件 SDK](#插件-sdk) · [界面](#界面) · [文档](#文档)

</div>

![Lite Harness 界面](site/assets/screenshots/app-session.png)

Lite Harness 是一个用 Go 写的 Harness 框架。Host 只负责启动插件、路由消息和提供 UI 壳；对话、模型、文件、命令、Python、Git、子代理、代码地图都在进程外原生插件里。

## 核心特性

- **对话 + 工具调用**：读写文件、执行命令、运行 Python，都在当前工作区里。
- **记录可回放**：每个会话一个事实日志，重启后 UI 从记录重建，可筛选、可导出。
- **上下文压缩**：长会话自动压缩，切点不打断工具调用。
- **子代理**：把自足任务派给独立子会话，父会话不被过程污染。
- **Git 面板**：分支、状态、逐行 diff，只做本地操作。
- **代码地图**：按包、文件、符号展示热力图和依赖关系，在图上圈选修改范围并生成提示词；通过 `code_explore` / `code_impact` 向模型提供结构查询。
- **MCP / Skills**：外部工具和内置工具进入同一套目录与裁决。
- **插件 SDK**：用 Go 和 pluginsdk 写独立进程插件，通过 capability.method 接入，不需要改 Host。

## 插件 SDK

Lite Harness 的扩展单位是进程外 Plugin。Host 只负责发现、启动、路由 Frame 和提供 WebUI 壳；插件自己决定提供哪些 Capability、怎么保存业务状态、用哪个 Component 展示。

Lite Harness 为开发者提供了更多的扩展可能。Go 插件用 `pluginsdk` 写，核心只有三步：

```go
package main

import (
    "context"
    "encoding/json"

    "github.com/Alphazer01214/lite-harness/pluginsdk"
)

func main() {
    p := pluginsdk.NewPlugin("hello")
    p.Register("hello", "greet", func(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
        return json.RawMessage(`{"hello":"world"}`), nil
    })
    if err := p.Serve(); err != nil {
        panic(err)
    }
}
```

`Register` 是 Provider：没有人占用 `hello.greet` 时，路由归这个插件。`Consume` 是 Consumer：在 Provider 之前运行，调用 `req.Proceed(ctx, payload)` 把请求交给下一跳；适合鉴权、审计、改写等横切逻辑。SDK 还提供 `Call` / `CallInContext`、`Emit` / `EmitInContext` 和 `WebUI().SetState/SendCommand`，插件可以调用其他 Capability、发事件、更新自己的 UI。

插件目录：

```text
plugins/hello/
├─ plugin.json      # 身份、provides/requires/consumes、UI、settings
├─ main.go          # pluginsdk 入口
└─ ui/              # 可选：自定义 Custom Element
```

`plugin.json` 最小示例：

```json
{
  "name": "hello",
  "version": "0.1.0",
  "protocol": 1,
  "entry": "hello",
  "autostart": true,
  "provides": ["hello"],
  "description": "Minimal pluginsdk example"
}
```

把 `hello` 加入 `scripts/shipped-plugins.conf`，然后只构建这个插件：

```powershell
powershell -File scripts\build.ps1 -Only hello
```

`scripts/build.ps1` 会编译 `plugins/hello`，把二进制、`plugin.json`、`ui/` 和 `README.md` 安装到 `dist/plugins/hello/`。参考实现见 [`plugins/file-tools/`](plugins/file-tools/)：`file.info` 暴露工具目录，`file.read/write/glob/grep/edit` 是具体方法。

三条设计原则：

- 路由键是 `(capability, method)`，插件名只用于身份、日志和插件管理，不参与寻址；`from` 由 Host 注入，插件之间不直接互调。
- Host 不读插件业务状态。Manifest、Runtime、Component、Storage 都属于插件；Host 只装载和连接。
- `pluginsdk` 是 Go 的第一等实现，不是唯一入口。线协议是 4 字节大端长度 + UTF-8 JSON Frame，其他语言可以按 `protocol/` 实现插件。

Manifest、插件实例、执行上下文、Frame 路由和插件 UI 都已具备。协议细节见 [`ARCHITECTURE.md`](ARCHITECTURE.md)，术语见 [`CONTEXT.md`](CONTEXT.md)。

## 界面

| 插件中心 | 上下文 |
|---|---|
| ![插件中心](site/assets/screenshots/app-plugins.png) | ![上下文](site/assets/screenshots/app-context.png) |

## 开发

需要 Go 1.25.6+。使用 Git 面板时另需本机安装 Git。

```bash
git clone https://github.com/Alphazer01214/lite-harness.git
cd lite-harness
bash scripts/build.sh
./dist/lite-harness-server
```

Windows：

```powershell
git clone https://github.com/Alphazer01214/lite-harness.git
cd lite-harness
powershell -File scripts\build.ps1
.\dist\lite-harness-server.exe
```

打开 <http://127.0.0.1:2333>。

### Windows 桌面版

在仓库根目录执行以下命令，构建桌面版、独立 Server 和插件。桌面版使用独立的 Go 模块，首次构建需要 Go 1.27.3+ 或允许 Go 自动下载工具链。运行需要 WebView2 Runtime。

```powershell
powershell -File scripts\build.ps1 -Desktop
```

双击 `dist\lite-harness.exe` 即可启动 Host、WebUI 和 [MyGo](https://github.com/egoist/mygo) 窗口。保留同目录的 `plugins\` 文件夹。再次启动会激活已有窗口，关闭窗口会结束本次启动的服务和插件。需要独立运行服务时，使用 `dist\lite-harness-server.exe`。两种入口共享同目录的插件数据，建议一次只运行一种。

桌面版默认由系统分配本机回环端口。主题、侧栏宽度等浏览器偏好按端口保存。如需固定端口，可在启动前设置 `$env:LITEHARNESS_HTTP_ADDR = "127.0.0.1:8080"`。固定端口被占用时会提示启动失败。

## 技术栈

- **Host**：Go 1.25，薄内核，负责插件生命周期、Frame 路由和 WebUI 壳。
- **Plugins**：pluginsdk + 独立进程，stdio 上的长度前缀 JSON Frame。
- **WebUI**：基于 Custom Elements 和 Lit 构建。
- **Models**：任意 OpenAI 兼容端点，包括本地模型。

## 文档

[平台架构](ARCHITECTURE.md) · [术语](CONTEXT.md) · [长程编程评测与压力测试](BENCHMARK.md)

---

如果 Lite Harness 对你有用，欢迎点一个 Star。
