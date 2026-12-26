<div align="center">

<img src="design/logo-l-core-tile.svg" width="82" alt="" />

# Lite Harness

[MIT + No Claude (MITNC-1.0)](LICENSE)

**Lite Harness 是一个轻量、可扩展的 Harness 框架。**

对话、调用工具、派子代理、看 Git diff。Lite Harness 的全部能力都来自插件。

[English](README.md) · **简体中文**

[下载](https://github.com/Alphazer01214/lite-harness/releases/latest) · [框架能力](#lite-harness-的能力) · [首次对话](#首次对话) · [从源码构建](#从源码构建) · [插件 SDK](#插件-sdk) · [中文官网](https://liteharness.traesite.cn/zh-CN/)

</div>

![Lite Harness 工作区中的对话、工具调用和 Git 差异](site/assets/screenshots/workspace-zh.png)

## Lite Harness 的能力

Host 负责发现和启动插件、路由请求、装载界面。选择不同的插件组合，就能让同一套框架适应不同的工作流。

- **本机工作区** — 工作区与配置留在本机，接入你选择的模型端点。
- **模型自由配置** — 支持 OpenAI 兼容端点，可管理供应商、拉取模型并检查连通性。
- **工作区与桌面工具** — 读写和搜索文件、运行命令与 Python，支持浏览器自动化，Windows 还可操作桌面。
- **Git 状态与 Diff** — 查看文件变更和逐行 diff，管理本地分支，Git 操作限定在本机。
- **操作规则与确认** — 可选 Sandbox 为选定的工具操作设置规则：放行、确认、修改或拒绝，并记录裁决。
- **会话过程可追溯** — 查看消息、工具调用、Facts 和真实 token 用量，支持筛选、复制与导出。
- **长任务有计划** — 跟踪任务步骤与进度，长会话自动压缩上下文，原始记录仍保留。
- **子代理与插件 SDK** — 独立子会话分担任务，用 Go + `pluginsdk` 写进程外插件，注册 `capability.method` 接入。

## 首次对话

1. **启动应用。** 完整解压[发行包](https://github.com/Alphazer01214/lite-harness/releases/latest)，保留与可执行文件同级的 `plugins/` 目录。Windows 用户可双击 `lite-harness.exe` 打开桌面版。使用浏览器时，运行 `./lite-harness-server` 或 Windows 上的 `lite-harness-server.exe`，打开[本地工作区](http://127.0.0.1:2333/)。
2. **配置模型。** 在「设置 → 插件 → llm-openai」中编辑已有供应商，或添加兼容 OpenAI 的端点。0.0.4 的入口是「插件 → llm-openai」。填写 Base URL 和端点要求的 API Key，点击「从端点拉取 → 应用所选」或手动添加模型 ID，保存后确认默认模型。
3. **添加工作区。** 点击左侧栏的文件夹图标，选择服务所在机器上的目录。新建会话，试着发送“找到 HTTP 服务入口，追踪一次请求，列出你阅读的文件。先不要修改代码。”
4. **检查结果。** 展开工具调用摘要查看参数与结果。右栏的「上下文」展示模型输入和用量，「记录」展示会话事件，「Git」展示本地改动。

当前开发版可在「设置 → 界面设置 → 界面语言」切换简体中文、English 或跟随系统，同时调整主题和恢复默认侧栏宽度。界面语言与模型回复语言相互独立。

> [!IMPORTANT]
> 工作区和会话记录保存在运行服务的机器上。发送到模型端点的请求可能包含代码和工具结果。供应商密钥以明文保存在 `plugins/llm-openai/config.json`。请选择可信的工作区，并在运行任务前确认已启用的工具。

## 使用案例

- [使用 Code Context 提高开发效率](https://liteharness.traesite.cn/zh-CN/examples.html#case-code-context) — 追踪调用关系，区分需要修改的代码与参考代码，生成可编辑的提示词。
- [钢琴曲自动转录](https://liteharness.traesite.cn/zh-CN/examples.html#case-piano) — 结合外部模型、Python 和命令行工具，将音频预处理、转录、排谱与校验组织成可复用的工作流。

## 从源码构建

独立服务需要 Go 1.25.6 或更高版本。使用 Git 面板时需安装 Git。[Windows 桌面版](cmd/lite-harness-desktop/) 使用 [MyGo](https://github.com/egoist/mygo)、WebView2 Runtime 和独立的 Go 1.27.3 模块。可预先安装工具链或允许 Go 自动下载。

### macOS / Linux

```bash
git clone https://github.com/Alphazer01214/lite-harness.git
cd lite-harness
bash scripts/build.sh
./dist/lite-harness-server
```

### Windows PowerShell

```powershell
git clone https://github.com/Alphazer01214/lite-harness.git
cd lite-harness
powershell -File scripts\build.ps1
.\dist\lite-harness.exe
```

Windows 默认同时构建桌面版和独立服务。浏览器用户可启动 `dist/lite-harness-server.exe`。两种入口共用同一份插件数据时，请一次只运行一个。桌面版使用动态回环端口，语言和主题保存在系统用户配置目录。可设置 `LITEHARNESS_HTTP_ADDR` 为 `127.0.0.1:8080` 等固定地址，便于保留按端口保存的布局偏好。再次启动会激活已有窗口，关闭窗口会结束本次服务和插件。

0.0.4 提供 Windows x64、Linux x64/ARM64 和 macOS Intel/Apple 芯片发行包。macOS 发行包未包含 `computer-tool`。

## 插件 SDK

[发行清单](scripts/shipped-plugins.conf) 列出 13 个插件。每个插件运行在独立进程中。Host 管理生命周期，按**能力与方法**路由调用，并挂载 Web Component。插件负责自身的状态、界面和翻译。

![插件中心展示 prompter 的能力声明、挂载信息与设置项](site/assets/screenshots/plugins-zh.png)

在项目中创建 `plugins/greeting/main.go`，注册一个 Provider。

```go
package main

import (
    "context"
    "encoding/json"

    "github.com/Alphazer01214/lite-harness/pluginsdk"
)

func main() {
    p := pluginsdk.NewPlugin("greeting")
    p.Register("greeting", "hello", func(_ context.Context, _ *pluginsdk.Request) (json.RawMessage, error) {
        return json.RawMessage(`{"message":"Hello from Lite Harness"}`), nil
    })
    if err := p.Serve(); err != nil {
        panic(err)
    }
}
```

将配套清单保存到 `plugins/greeting/plugin.json`。

```json
{
  "name": "greeting",
  "version": "0.1.0",
  "protocol": 1,
  "entry": "greeting",
  "provides": ["greeting"],
  "autostart": true
}
```

在 [scripts/shipped-plugins.conf](scripts/shipped-plugins.conf) 的 `core:` 行追加 `greeting`，执行 `bash scripts/build.sh --only greeting` 或 `powershell -File scripts/build.ps1 -Only greeting`。重启 Host，在「设置 → 插件 → greeting」检查注册方法 `greeting.hello`。在插件目录补充 README 说明调用契约。

Provider 用 `Register` 注册末端处理器。Consumer 可通过 `Consume` 拦截请求，再用 `Request.Proceed` 转交下一跳。其他语言也可实现相同的[标准输入输出协议](protocol/)，每条消息由 4 字节大端长度和 UTF-8 JSON Frame 组成。

## 更多资料

[架构概览](https://liteharness.traesite.cn/zh-CN/architecture.html) · [Go SDK](pluginsdk/) · [文件工具示例](plugins/file-tools/) · [全部插件](plugins/)

[平台架构](ARCHITECTURE.md) · [插件界面国际化](ARCHITECTURE.md#插件界面国际化) · [术语](CONTEXT.md) · [长程编程评测与压力测试](BENCHMARK.md)

如果 Lite Harness 对你有帮助，欢迎在 [GitHub](https://github.com/Alphazer01214/lite-harness) 点一个 Star，让更多开发者发现它。
