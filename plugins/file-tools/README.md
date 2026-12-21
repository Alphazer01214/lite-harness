状态：当前实现

# File Tools

File Tools 提供工作区文件 Tool Provider。

## Capability

File Tools 提供 `file` Capability。

| 方法 | Tool 名 |
|---|---|
| `file.info` | 返回全部 Tool 定义 |
| `file.read` | `file_read` |
| `file.write` | `file_write` |
| `file.glob` | `file_glob` |
| `file.grep` | `file_grep` |
| `file.edit` | `file_edit` |

Agent 通常通过 `tool.call` 执行这些工具。
Tools 根据 `file.info` 把工具名路由到对应 `file` 方法。

## 工作区边界

路径必须位于调用方传入的 workspace 内。
Provider 不接受越界的绝对路径或 `..` 路径。

## 图片读取

`file_read` 支持文本和图片：

- 通过文件头识别 `image/png`、`image/jpeg`、`image/gif`、`image/webp`。
- 图片以 `files` 图片附件返回，模型可直接查看，不需要浏览器或预览窗口。
- 单张上限 5 MiB；超限返回 `image_too_large`，提示先缩图。
- `start_line`、`end_line` 和 `max_bytes` 只对文本生效。
- 文本仍要求 UTF-8；二进制但非图片返回 `file_binary`。

## 调用结果

结果包含 `content`、`is_error`、`truncated`、`meta` 和可选的图片 `files`。
Agent 将结果写入 `role=tool` 的 Session message Fact。

文本 `file_read` 的 `meta.range_sha256` 是实际返回的行范围原始字节的 SHA-256 十六进制摘要，保留 CRLF 和末尾换行。截断时只覆盖已返回部分。它与 `file_edit`、`file_write` 成功时返回的整文件 `meta.sha256` 作用范围不同，不能用作整文件写入前置条件。图片读取不提供读段摘要。
