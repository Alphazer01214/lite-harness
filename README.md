<div align="center">

<img src="design/logo-l-core-tile.svg" width="82" alt="" />

# Lite Harness

[MIT + No Claude (MITNC-1.0)](LICENSE)

**Lite Harness is a lightweight, extensible harness framework built in Go.**

Chat, call tools, delegate to subagents and review Git diffs. Every capability in Lite Harness comes from a plugin.

**English** · [简体中文](README.zh-CN.md)

[Download](https://github.com/Alphazer01214/lite-harness/releases/latest) · [Features](#what-lite-harness-can-do) · [First chat](#first-chat) · [Build from source](#build-from-source) · [Plugin SDK](#plugin-sdk) · [Website](https://liteharness.traesite.cn/)

</div>

![Lite Harness workspace with conversation, tool calls and Git diff](site/assets/screenshots/workspace-en.png)

## What Lite Harness can do

The Host starts plugin processes, routes requests and loads their interfaces. Choose the plugins you need for each workflow.

- **Local workspace** — Keep your workspace and settings on your machine and connect to the model endpoint you choose.
- **Model configuration** — Manage OpenAI-compatible providers, fetch their model lists and test connections.
- **Workspace and desktop tools** — Read, write and search files, run commands and Python, and automate the browser. Windows also supports desktop control.
- **Git status and diffs** — Inspect changed files and line-by-line diffs, and manage local branches. Git operations stay on your machine.
- **Rules and approvals** — Use the optional Sandbox plugin to allow, confirm, modify or deny selected tool calls and log each decision.
- **Session history** — Inspect messages, tool calls, Facts and reported token usage. Filter, copy and export session records.
- **Planning for long tasks** — Track steps and progress. Long conversations compact automatically while keeping the original history.
- **Subagents and plugin SDK** — Delegate tasks to separate sessions. Build out-of-process plugins in Go with `pluginsdk` and register `capability.method` handlers.

## First chat

1. **Start Lite Harness.** Extract the [release archive](https://github.com/Alphazer01214/lite-harness/releases/latest) and keep the `plugins/` directory beside the executable. On Windows, open `lite-harness.exe` for the desktop app. For the browser UI, run `./lite-harness-server` (`lite-harness-server.exe` on Windows) and visit [localhost](http://127.0.0.1:2333/).
2. **Choose your model.** Open **Settings → Plugins → llm-openai**. In 0.0.4, open **插件 → llm-openai**. Edit a provider or add an OpenAI-compatible endpoint. Enter the base URL and a key if required. Select **Fetch models → Apply selected** or enter a model ID, save, then check the default model.
3. **Choose a workspace.** Click the folder icon in the left sidebar and add a directory on the machine running the server. Start a new chat with a read-only task, for example, *“Find the HTTP entry point and trace one request. Show the files you read.”*
4. **Inspect the turn.** Expand the tool summary to review arguments and results. Open **Context** for model input and token usage, **Events** for session history, or **Git** for local changes.

To switch the current build to English, open **设置 → 界面设置 → 界面语言 → English**. The interface language is independent of the model’s reply language.

> [!IMPORTANT]
> The workspace and session logs live on the server machine. Model requests can include code and tool results sent to your configured endpoint. Provider keys are stored in plain text in `plugins/llm-openai/config.json`. Use a trusted workspace and review enabled tools before running tasks.

## Use cases

- [Speed up development with Code Context](https://liteharness.traesite.cn/examples.html#case-code-context) — Trace callers, choose edit targets and separate reference files from the code you want to change.
- [Transcribe a piano recording](https://liteharness.traesite.cn/examples.html#case-piano) — Combine external models, Python and command-line tools to build a reusable workflow for transcription, notation and validation.

## Build from source

The server requires Go 1.25.6 or later. Install Git to use the Git panel. The [Windows desktop app](cmd/lite-harness-desktop/) uses [MyGo](https://github.com/egoist/mygo), WebView2 Runtime and a separate Go 1.27.3 module. Allow Go to download the toolchain or install it first.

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

The Windows build produces both entry points. Start `dist/lite-harness-server.exe` for browser access. Run one entry point at a time when sharing plugin data. The desktop app uses a dynamic loopback port by default. Set `LITEHARNESS_HTTP_ADDR` to a fixed address such as `127.0.0.1:8080` if needed.

The 0.0.4 release includes Windows x64, Linux x64/ARM64 and macOS Intel/Apple silicon packages. The macOS archive omits `computer-tool`.

## Plugin SDK

The [distribution manifest](scripts/shipped-plugins.conf) lists 13 plugins. Each runs in its own process. The Host manages lifecycles, routes calls by **capability and method**, and mounts Web Components. A plugin owns its state, its UI and its translations.

![Plugin settings showing the capabilities and UI mounts of prompter](site/assets/screenshots/plugins-en.png)

To add a provider, create `plugins/greeting/main.go` in a checkout.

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

Save its manifest as `plugins/greeting/plugin.json`.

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

Add `greeting` to the `core:` line in [scripts/shipped-plugins.conf](scripts/shipped-plugins.conf). Run `bash scripts/build.sh --only greeting` or `powershell -File scripts/build.ps1 -Only greeting`. Restart the Host and check **Settings → Plugins → greeting** for the registered `greeting.hello` method. Include a plugin README describing its contract.

A provider registers a handler with `Register`. A consumer can intercept a request with `Consume` and forward it with `Request.Proceed`. Other languages can implement the same [stdio protocol](protocol/) using a four-byte big-endian length followed by a UTF-8 JSON frame.

## Learn more

[Architecture overview](https://liteharness.traesite.cn/architecture.html) · [Go SDK](pluginsdk/) · [File tools example](plugins/file-tools/) · [All plugins](plugins/)

Detailed references in Chinese cover the [platform architecture](ARCHITECTURE.md), [UI localization](ARCHITECTURE.md#插件界面国际化), [terminology](CONTEXT.md) and [benchmark methodology](BENCHMARK.md).

If Lite Harness helps you build a workflow, a star on [GitHub](https://github.com/Alphazer01214/lite-harness) helps other developers find it.
