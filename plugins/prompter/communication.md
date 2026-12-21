# prompter 通信契约

本文定义 Prompter 的消费链、检查接口、Skills/MCP Provider、UI 和设置。

## 1. 方法与能力

| 能力.方法 | 说明 |
|---|---|
| `session.create` | 消费，补初始 system/runtime facts |
| `llm.stream` | 消费，装配 messages/tools 后 Proceed |
| `prompter.context.get` | 返回最近一次或派生的 LLM 可见上下文 |
| `prompter.context.preview/message/apply/reset` | [上下文编辑接口](#22-上下文编辑接口) |
| `prompter.compact` | 手动压缩指定会话 |
| `prompter.resources.list` | 返回 Skills / MCP 状态 |
| `prompter.resources.refresh` | 重新扫描 Skills、重连 MCP |
| `prompter.settings.get/save` | 读写设置 |
| `prompter.mcp.config.get/save` | 读写 MCP server JSON 配置 |
| `skill.info` | 返回 `skill_read` 工具定义 |
| `skill.read` | 读取指定 skill 的 SKILL.md |
| `mcp.info` | 返回 `mcp_call` 工具定义 |
| `mcp.call` | 调用 stdio MCP server 工具 |

## 2. `prompter.context.get`

请求：

```json
{"session_id": "s-1"}
```

`session_id` 可省略，省略时返回最近一次装配的会话。
Context 面板始终传入当前活动会话的 `session_id`。
活动会话由 Session UI 的 `liteharness:session-changed` 信号提供。

响应：

```json
{
  "session_id": "s-1",
  "turn_id": "t-1",
  "model": "deepseek-chat",
  "source": "live",
  "assembled_at": "RFC3339",
  "session_usage": {
    "requests": 3,
    "prompt_tokens": 30000,
    "completion_tokens": 2000,
    "total_tokens": 32000,
    "cached_tokens": 14000,
    "cache_prompt_tokens": 20000,
    "cache_hit_percent": 70
  },
  "usage": {
    "cached_tokens": 10000,
    "prompt_tokens": 12345,
    "completion_tokens": 678,
    "total_tokens": 13023,
    "context_window": 128000,
    "percent": 9.6,
    "message_count": 42,
    "tool_count": 7,
    "tool_catalog_generation": 12
  },
  "messages": [
    {"seq": 1, "role": "system", "text": "...", "truncated": false}
  ],
  "tools": [
    {"name": "file_read", "description": "...", "parameters": {}}
  ],
  "snapshot": {
    "surface_seqs": [1, 2],
    "system_prompt_hash": "...",
    "runtime_context_hash": "...",
    "messages_hash": "...",
    "tool_catalog_generation": 12,
    "tool_names": ["file_read"]
  }
}
```

`source` 取 `live` / `derived` / `none`。

`session_usage` 沿用 [Session 的会话用量](../session/README.md#会话用量)。
`usage` 展示最近一次常规调用的用量。
`usage.cached_tokens` 仅在上报有效命中数据时返回。
没有 `usage` Fact 时三个字段省略，`percent` 也为 0。
`live` 视图只采用 `turn_id` 与缓存装配一致的用量。
`context.get` 仅展示真实用量，编辑区从 `context.preview` 单独读取估算值。

## 2.1 `prompter.compact`

请求：

```json
{"session_id": "s-1"}
```

`session_id` 必填。手动压缩跳过阈值检查，但仍按配置的保留预算切段。
响应：

```json
{
  "session_id": "s-1",
  "compacted": true,
  "method": "model",
  "covered_from_seq": 3,
  "covered_to_seq": 8,
  "tokens_before": 121000,
  "tokens_after": 24000,
  "over_budget": false
}
```

没有可压缩区间或窗口未知时返回 `{"compacted": false, "reason": "..."}`。关闭自动压缩后仍可手动压缩。
`method` 取 `model` 或 `deterministic`。
压缩后追加 `context_compaction` Fact 并通知 Context 面板刷新预览，保留原来的上次装配视图。

## 2.2 上下文编辑接口

四个方法都要求 `session_id`。约定和使用范围见[上下文编辑](README.md#上下文编辑)。

- `prompter.context.preview` 可带 `model`、`expanded` 和 `operations`。返回 `version`、`rows`、`tools`、`disabled_tools`、`count`、`estimated_tokens`、`window` 等。预览不写入记录，也不触发模型调用。
- `prompter.context.message` 用同一组参数加 `key` 查询单条完整正文，附件仅返回描述符。
- `prompter.context.apply` 按顺序执行 `operations`。使用预览返回的 `version` 作为 `expected`，由 Session 在写入锁内检查。冲突返回 `session_conflict`，不写入任何修改。
- `prompter.context.reset` 使用同样的版本检查，清空自定义项并使旧摘要失效。两种写入均返回 `saved`、`invalidated`。

以下请求示例排除一条历史消息，修改系统提示并在另一条消息前插入背景。

```json
{
  "session_id": "s-1",
  "expected": {"history_id": "history-1", "revision": 10},
  "operations": [
    {"op": "exclude", "key": "m:4", "value": true},
    {"op": "edit", "key": "system_prompt", "text": "请使用中文。"},
    {"op": "insert", "key": "c:example", "role": "user", "text": "项目背景", "before": "m:8"}
  ]
}
```

优先使用返回的 `row.key`。普通消息及摘要按 `m:<seq>` 定位，新增消息使用唯一的 `c:<id>`。固定来源使用 `system_prompt`、`runtime_context`、`plan`、`checkpoint`、`failure_guard` 和可选的 `code_advice`。后者支持 `exclude`、`delete`、`restore`，预览文字仅反映当前候选，不允许编辑。详见[代码建议](README.md#代码建议)。

| op | 字段与含义 |
|---|---|
| `edit` | 按需提供 `text`、`role`、从 0 开始的附件排除索引 `omit_files` 或 `tool_calls` |
| `insert` / `move` | `before` 指向消息组首项，省略时追加至历史尾部。插入需提供角色和正文 |
| `exclude` / `delete` / `hide` | `value` 控制排除、删除、隐藏工具结果，传 false 可恢复 |
| `restore` | 清除指定原始消息或固定来源的自定义项 |
| `tool` | `key` 为工具名，`value=true` 表示从目录排除 |

每批最多 10000 项操作，保存的自定义状态按 JSON 编码限 4 MiB。调用参数必须为 JSON 对象，修改不触发工具执行。

## 3. Skills

### 3.1 `skill.info`

返回：

```json
{
  "capability": "skill",
  "tools": [
    {
      "name": "skill_read",
      "description": "Load the full SKILL.md ...",
      "parameters": {
        "type": "object",
        "properties": {"name": {"type": "string"}},
        "required": ["name"]
      },
      "method": "read"
    }
  ]
}
```

两个 skills 目录都为空时不返回工具。

### 3.2 `skill.read`

Tools 转发的 Provider 输入：

```json
{
  "arguments": {"name": "repo-search"},
  "workspace": "E:/project",
  "session_id": "s-1",
  "call_id": "call-1"
}
```

结果：

```json
{
  "content": "---\nname: repo-search\n...",
  "is_error": false,
  "truncated": false,
  "meta": {
    "name": "repo-search",
    "source": "workspace",
    "path": "E:/project/.liteharness/skills/repo-search/SKILL.md"
  }
}
```

错误码：`skill_not_found`、`skill_unavailable`、`skill_read_failed`。

## 4. MCP

### 4.1 `prompter.mcp.config.get/save`

`get` 返回：

```json
{
  "mcpServers": {
    "filesystem": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "."],
      "env": {"KEY": "value"}
    }
  }
}
```

`save` 请求使用同一结构，响应 `{"saved": true}`。
结构与 Claude 配置一致；`name` 取自 `mcpServers` 键，server 内不再接受 `name`/`transport`。
只实现 stdio；`http`/`sse` 可以保存，但运行时报 unsupported transport。
`mcp_enabled` 默认开启，通过 `prompter.settings.save` 控制；配置保存后异步重连。

### 4.2 `mcp.info`

返回通用：

```json
{
  "capability": "mcp",
  "tools": [
    {
      "name": "mcp_call",
      "description": "Call a tool exposed by an MCP server...",
      "parameters": {
        "type": "object",
        "properties": {
          "server": {"type": "string"},
          "tool": {"type": "string"},
          "arguments": {"type": "object"}
        },
        "required": ["server", "tool"]
      },
      "method": "call"
    }
  ]
}
```

没有启用 server 时不返回工具。

### 4.3 `mcp.call`

Provider 输入：

```json
{
  "arguments": {
    "server": "filesystem",
    "tool": "read_file",
    "arguments": {"path": "README.md"}
  },
  "session_id": "s-1",
  "call_id": "call-1"
}
```

结果使用统一 Tool Result 包络：

```json
{
  "content": "file contents...",
  "is_error": false,
  "truncated": false,
  "meta": {"server": "filesystem", "tool": "read_file", "duration_ms": 12}
}
```

错误码：`mcp_config_invalid`、`mcp_server_unavailable`、`mcp_call_failed`。

## 5. `prompter.resources.list`

请求：

```json
{"workspace": "E:/project"}
```

响应：

```json
{
  "updated_at": "RFC3339",
  "workspace": "E:/project",
  "skills_global_dir": "/skills",
  "skills_workspace_dir": ".liteharness/skills",
  "skills": [
    {
      "name": "repo-search",
      "description": "Search the repository",
      "source": "workspace",
      "path": "E:/project/.liteharness/skills/repo-search/SKILL.md",
      "enabled": true
    }
  ],
  "skill_errors": [],
  "mcp": {
    "enabled": true,
    "timeout_ms": 30000,
    "servers": [
      {
        "name": "filesystem",
        "transport": "stdio",
        "status": "connected",
        "enabled": true,
        "tools": [{"name": "read_file", "description": "..."}],
        "last_error": ""
      }
    ]
  }
}
```

MCP `status` 取 `disabled` / `unconfigured` / `connecting` / `connected` / `error`。

## 6. Settings

`prompter.settings.get`：

```json
{
  "values": {
    "skills_global_dir": "/skills",
    "skills_workspace_dir": ".liteharness/skills",
    "mcp_enabled": true,
    "mcp_timeout_ms": 30000
  }
}
```

`save` 请求使用同一 `values` 包络；保存原子写入 `config.json`，只合并这些字段。

## 7. UI

| 组件 | mount_id | slot |
|---|---|---|
| `prompter-context` | `context` | `right` |
| `prompter-resources` | `resources` | `bottom`（收起为按钮，点击打开模态浮层） |

状态推送：

```text
WebUI.SetState("context", {
  session_id, turn_id, model,
  usage: {prompt_tokens, completion_tokens, total_tokens, message_count, tool_count, ...},
  updated_at
})
```

组件命令：

| command | 行为 |
|---|---|
| `refresh` | 重新拉取数据 |

底部面板的 Refresh 会先调用 `prompter.resources.refresh`，再重新读取状态。
MCP 配置编辑通过 `prompter.mcp.config.get/save`。

## 8. 调用关系

```mermaid
sequenceDiagram
    participant Agent
    participant Host
    participant Prompter
    participant Tools
    participant Session
    participant LLM
    participant MCP as MCP Server
    Agent->>Session: session.messages
    Agent->>Tools: tool.list（非末步）
    Agent->>Host: llm.stream(messages, tools, meta)
    alt Prompter 已消费该方法
        Host->>Prompter: llm.stream
        Prompter->>Session: session.facts
        Prompter->>Tools: tool.list（非末步）
        Prompter->>Host: Proceed(改写后的载荷)
    end
    Host->>LLM: llm.stream
    LLM-->>Host: evt / res
    Host-->>Agent: evt / res
    Agent->>Tools: tool.call(skill_read/mcp_call)
    Tools->>Prompter: skill.read / mcp.call
    Prompter->>MCP: JSON-RPC tools/call
    MCP-->>Prompter: result
    Prompter-->>Tools: tool result
    Tools-->>Agent: tool result
```

预算超过阈值时，Prompter 会在装配本轮请求前对同一 provider 发一次 `purpose=compaction` 的辅助 `llm.stream` 调用，再把摘要写入 `context_compaction` Fact 并重新投影。`purpose=compaction` 的请求直接放行到 provider，不再进入装配。

## 9. 实现状态

已实现：skills 目录扫描、`skill_read`、MCP stdio client、`mcp_call`、MCP JSON 配置、资源面板、上下文查看和设置。
已实现：预算触发的自动压缩、`prompter.compact` 手动压缩、模型摘要与确定性兜底。
未实现：MCP HTTP、per-tool 工具定义、MCP 自动重连、压缩后的多级检查点。
