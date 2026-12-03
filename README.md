<div align="center">

<img src="site/assets/logo.svg" width="88" alt="LiteAgent" />

# LiteAgent

**本地优先的 Agent 工作台。**

在浏览器里对话、调用工具、派子代理、看 Git diff。工作区留在本机，能力来自插件。

[开发](#开发) · [核心特性](#核心特性) · [界面](#界面) · [文档](#文档)

</div>

![LiteAgent 工作台](site/assets/screenshots/app-session.png)

LiteAgent 是一个用 Go 写的本地 Agent 平台。Host 只负责启动插件、路由消息和提供 UI 壳；对话、模型、文件、命令、Python、Git、子代理都在进程外插件里。

## 核心特性

- **对话 + 工具调用**：读写文件、执行命令、运行 Python，都在当前工作区里。
- **记录可回放**：每个会话一个事实日志，重启后 UI 从记录重建，可筛选、可导出。
- **上下文压缩**：长会话自动压缩，切点不打断工具调用。
- **子代理**：把自足任务派给独立子会话，父会话不被过程污染。
- **Git 面板**：分支、状态、逐行 diff，只做本地操作。
- **MCP / Skills**：外部工具和内置工具进入同一套目录与裁决。

## 界面

| 插件中心 | 上下文 |
|---|---|
| ![插件中心](site/assets/screenshots/app-plugins.png) | ![上下文](site/assets/screenshots/app-context.png) |

## 开发

需要 Go 1.25.6+。使用 Git 面板时另需本机安装 Git。

```bash
git clone https://github.com/Alphazer01214/my-go-lite-agent.git
cd my-go-lite-agent
bash scripts/build.sh
./dist/liteagent-server
```

Windows：

```powershell
git clone https://github.com/Alphazer01214/my-go-lite-agent.git
cd my-go-lite-agent
powershell -File scripts\build.ps1
.\dist\liteagent-server.exe
```

打开 <http://127.0.0.1:2333>。

## 技术栈

- **Host**：Go 1.25，薄内核，负责插件生命周期、Frame 路由和 WebUI 壳。
- **Plugins**：独立进程，stdio 上的长度前缀 JSON Frame。
- **WebUI**：浏览器里的原生 Custom Elements，无前端框架。
- **Models**：任意 OpenAI 兼容端点，包括本地模型。

## 文档

- [ARCHITECTURE.md](ARCHITECTURE.md)：平台结构
- [CONTEXT.md](CONTEXT.md)：平台术语
- [CONSTRAINT.md](CONSTRAINT.md)：协作规则
- `plugins/<name>/README.md`：插件契约



---

如果 LiteAgent 对你有用，欢迎点一个 Star。
