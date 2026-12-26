状态：当前实现

# Tools

Tools 聚合 Tool Provider，并提供统一的工具目录和执行入口。

## 方法

| 方法 | 说明 |
|---|---|
| `tool.list` | 返回当前 Tool 定义和 catalog generation |
| `tool.call` | 按工具名路由到对应 Provider 方法 |

## Provider 发现

Tools 通过 `host.plugins` 查询能力声明，清单中的静态 `requires` 为 `host`。后续调用的具体工具能力由活动插件动态决定，不写死在清单里，也不强制启动任何 Provider。

Provider 在 `plugin.json` 的 `tool_providers` 中声明自己的 Capability。
每次刷新目录时，Tools 调用 `host.plugins` 读取活动插件的声明，
再调用对应 Capability 的 `info` 方法收集 Tool 定义。

Provider 启动或停止后，下一次目录刷新会自动反映，不需要改配置。
`host`、`tool`、`tools` 属于平台保留能力，不参与发现。

## 配置

`config.json` 字段：

| 键 | 说明 |
|---|---|
| `disabled_capabilities` | 被关闭的 Provider 列表 |
| `refresh_ttl_ms` | 目录缓存时长 |
| `info_timeout_ms` | 单个 Provider 的 info 超时 |
| `capabilities` | 旧版 allowlist，仅兼容保留；保存设置后清空 |

默认配置：

```json
{
  "disabled_capabilities": [],
  "refresh_ttl_ms": 2000,
  "info_timeout_ms": 1500
}
```

发现逻辑优先使用 `disabled_capabilities`。
旧版 `capabilities` 非空时按 allowlist 解释，设置保存后写入新格式。

## 设置

从「设置 → 插件 → tools」进入自定义设置面板。
面板和设置字段跟随[平台界面语言](../../ARCHITECTURE.md#插件界面国际化)，保留 Provider 名称和 Capability 标识。
面板通过 `tool.settings.get` 读取当前活动 Provider，动态渲染勾选项。
取消勾选会写入 `disabled_capabilities`；新出现的 Provider 默认启用。

`refresh_ttl_ms` 和 `info_timeout_ms` 也在面板中调整。
保存会写回 `config.json`，立即失效工具目录缓存。

## 调用结果

`tool.call` 返回 `content`、`is_error`、`truncated`、`meta` 和可选的 `files`。
`files` 只允许图片附件，单项不超过 8 MiB。
Tools 校验结果结构后返回 Agent。

## 非职责

不组装模型请求；不保存 Session Facts；不执行文件或命令本身。
