状态：当前实现

# LLM OpenAI

LLM OpenAI 调用 OpenAI-compatible Chat Completions 接口。

## 方法

| 方法 | 说明 |
|---|---|
| `llm.stream` | 流式生成一条助手消息 |
| `llm.models.list` | 返回可用模型目录 |
| `llm.models.fetch` | 调端点 `/models` 拉取远端模型列表 |
| `llm.probe` | 端点连通检查（可达性 + 鉴权） |
| `llm.settings.get` | 读取模型设置 |
| `llm.settings.save` | 保存模型设置 |

`llm.stream` 接收 `model`、`messages`、`tools` 和 `thinking_effort`。调用方应提供非空 `messages`。Provider 只处理收到的请求，不按会话 ID 读取插件状态。
`model` 省略时使用 `default_model`。
`thinking_effort` 非空时覆盖模型默认值；同时兼容请求字段 `reasoning_effort`。
OpenAI 请求在顶层携带 `model`，不写入 `messages`。

`llm.probe` 接收 `provider_id`，或显式 `base_url` + `api_key`（编辑未保存时使用）。
只探测 `{base_url}/models` 的可达性与鉴权，不发真实模型请求、不校验余额。
返回 `{ ok, latency_ms, status, kind, message }`，`kind` 分类：
`ok`（200 且可解析）、`auth`（401/403）、`http`（其余状态）、`network`、`parse`。

`llm.models.fetch` 接收 `base_url` + `api_key`，返回 `{ ok, kind, message, models }`。
`models[].id` 非空，`owned_by` 原样透传；空白 id 的条目被丢弃。
模型条目还返回供应商给出的 `context_window`、`max_tokens`、`thinking_effort`、
`thinking_efforts`、`vision` 与 `supported_parameters`。

## 流式事件

`llm.stream` 默认发出 `llm.chunk` 事件。
`meta.final_only` 为真时只返回完整结果。
上游仍按流读取，保留超时和取消处理。
`max_concurrent_requests` 默认每个端点 16 个请求。
同一实例内按去掉末尾斜杠的 Base URL 分组。
排队时可取消，获得额度后开始计算请求超时。
流以 `[DONE]` 或正常的 `finish_reason` 结束。
正常原因包括 `stop`、`tool_calls` 和 `function_call`。
缺少结束标志或数据损坏时，丢弃未完成的工具调用并返回错误。
事件的 `channel` 只有 `thinking` 和 `content`。

| Channel | 说明 |
|---|---|
| `thinking` | 模型 reasoning 增量 |
| `content` | 助手正文增量 |

`thinking` 读取 `delta.reasoning_content`。
兼容接口也可返回 `delta.reasoning`。
最终助手消息的 `reasoning` 保存完整思考内容。
reasoning 只用于展示和留存，不写入后续请求正文。

## Usage

请求固定携带 `stream_options.include_usage=true`。
供应商上报用量时，`llm.stream` 统一返回以下字段。

| 字段 | 说明 |
|---|---|
| `prompt_tokens` | 输入 token |
| `completion_tokens` | 输出 token |
| `total_tokens` | 总 token，缺失时取输入与输出之和 |
| `cached_tokens` | 已命中的输入 token，未上报时省略 |

缓存命中优先读取 `prompt_tokens_details.cached_tokens`。
也兼容 `prompt_cache_hit_tokens` 和顶层 `cached_tokens`。
显式的零保留，负数或超过输入量的值忽略。

供应商未返回 `usage` 时，响应省略该字段。
不支持 `stream_options` 的端点会返回 `llm_upstream_error`。

## Tool Calls

Tool 定义转换为 OpenAI `tools` 字段。
流式 `delta.tool_calls` 会跨 chunk 累积。

最终助手消息保存结构化 `tool_calls`。
`function.arguments` 在内部保存为 JSON 对象。
历史助手消息重新请求时转换回 OpenAI 字符串参数格式。

`role=tool` 消息使用 `tool_call_id` 对应原调用。

## 配置模型

config.json 是 provider-centric 结构：供应商持有 `base_url` 与 `api_key`，
模型通过 `provider_id` 引用供应商。

```json
{
  "providers": [
    { "id": "api.deepseek.com", "label": "DeepSeek", "base_url": "https://api.deepseek.com/v1", "api_key": "sk-..." }
  ],
  "models": [
    {
      "id": "deepseek-reasoner",
      "provider_id": "api.deepseek.com",
      "label": "DeepSeek Reasoner",
      "context_window": 65536,
      "thinking_effort": "high",
      "thinking_efforts": ["low", "medium", "high"]
    }
  ],
  "default_model": "deepseek-reasoner",
  "request_timeout_ms": 1500000,
  "stream_idle_timeout_ms": 120000,
  "max_response_bytes": 4194304
}
```

校验规则：provider id 唯一且 `base_url` 非空；model id 唯一且 `provider_id` 必须存在；
`default_model` 必须存在；三个保护参数非负。

旧版扁平格式（顶层 `models[]` 内联 `base_url`/`api_key`）在加载时自动迁移：
同 `base_url` + `api_key` 的模型归并为一个 provider，id 取 URL host（冲突时追加序号）。
迁移只发生在内存，下次保存才落盘为新格式。

| 字段 | 说明 |
|---|---|
| `models[].max_tokens` | 可选；0 表示不下发 `max_tokens`，兼容不支持该字段的端点 |
| `models[].thinking_effort` | 可选；非空时下发为 `reasoning_effort` |
| `models[].thinking_efforts` | 可选；供应商给出的 Thinking effort 可选值 |
| `request_timeout_ms` | 单次请求总时限，默认 1500000（25 分钟），持续收到思考或正文不会延长总时限 |
| `stream_idle_timeout_ms` | 连续无 chunk 的中断时限，默认 120000（2 分钟） |
| `max_response_bytes` | 单次响应最多读取的字节数，默认 4194304（4 MiB） |

在插件中心打开 llm-openai 的「高级设置」可分别修改这两个毫秒值。保存后对新请求生效。也可编辑运行目录的 `config.json` 后重启插件。缺省或 0 使用默认值，已有配置中的正数继续生效。

`llm.stream` 请求可携带 `thinking_effort` 覆盖模型默认值。
请求也可携带 `request_timeout_ms` / `stream_idle_timeout_ms` 按请求覆盖两个超时。
`>0` 时生效；prompter 的压缩辅助调用用它携带独立预算。

## 供应商管理面板

供应商面板、预设、编辑器和连通检查跟随[平台界面语言](../../ARCHITECTURE.md#插件界面国际化)。模型 ID 和已保存的显示名保持原文。空配置下，首次保存需至少添加或拉取一个模型，列表中的第一个模型自动成为默认模型。已有默认模型时，新增供应商不会覆盖默认选择。

在「设置 → 插件」选中 llm-openai 时渲染自定义面板 `llm-providers`（由 [插件清单](plugin.json) 的 `settings.component` 声明），替代通用 schema 表单。

- 供应商卡片：显示名、Base URL、使用中徽标、旗下模型行；模型行可「设为默认」。
- 模型参数：上下文窗口、最大输出、Thinking effort 与图像输入均可调整。
- 添加供应商：两步流程——先选内置预设（OpenAI、DeepSeek、Kimi、智谱 GLM、通义
  DashScope、OpenRouter、SiliconFlow、Ollama、LM Studio）再填表单；支持自定义端点。
  第二步分区填写连接与模型，提供字段校验、Key 显隐和模型行编辑。
- 拉取模型：`llm.models.fetch` 按已填端点与 Key 拉取远端模型与参数。
  勾选后新增模型，或把参数应用到同 ID 的现有模型。
- 连通检查：`llm.probe` 显示可达性、鉴权失败（401/403）与延迟。
- 管理增强：复制（id 加后缀）、删除确认（默认模型所在供应商与最后一个供应商不可删）、
  编辑对话框未保存守卫、供应商/模型拖拽排序、高级设置（三个保护参数）。
- 导入/导出：导出 JSON 默认脱敏（可勾选包含明文 Key）；导入覆盖现有配置，先预览确认。

通用 schema 表单（`settings.schema`）保留作为回退渲染依据；面板与表单使用同一份
`settings.get` / `settings.save` 数据。

### API Key 明文

API Key 不使用 `secret` 类型：`settings.get` 返回明文，面板默认掩码展示，可手动切换为
明文。Key 仅保存在本机 `config.json`（原子写，0600 权限），导出文件默认脱敏。
这是本地单用户工具的取舍，平台 secret 掩码契约不受影响。

## 模型参数与能力

每个模型保存请求参数与图像输入能力：

| 字段 | 说明 |
|---|---|
| `context_window` | 上下文窗口；供上下文预算使用 |
| `max_tokens` | 最大输出；0 表示不下发 |
| `thinking_effort` | 默认 Thinking effort；下发为 `reasoning_effort` |
| `thinking_efforts` | 供应商提供的可选 Thinking effort |
| `vision` | 图像输入 |

`llm.models.list` 返回这些参数与能力，不返回 API Key 和 provider 字段。

消息带图片附件（`ChatMessage.Files`）时，请求按 OpenAI 多模态格式展开为
`text` + `image_url` content parts：`File.Data` 以 base64 data URL 内联，已有
http(s) `File.URL` 直接透传。非 vision 模型带图时请求被拒绝，返回
`llm_vision_unsupported`，不投递到上游。

`role=tool` 的图片是工具副产物。非 vision 模型调用时，这些附件被移除并在
`text` 末尾追加省略说明，回合继续执行。用户附件仍按上述规则报错。

## 错误码

| 错误码 | 场景 |
|---|---|
| `llm_upstream_error` | 上游连接失败、非 2xx 或流解析失败；传输细节只写 Host 日志 |
| `llm_timeout` | 请求总超时或流空闲超时 |
| `llm_output_limit_exceeded` | 响应超过 `max_response_bytes` 或模型达到输出 Token 上限 |
| `llm_vision_unsupported` | 非 vision 模型携带图片附件 |
| `llm_config_invalid` | 配置校验失败（模型/供应商引用、参数非负） |

错误信息由调用方通过 `turn_end.meta.error_code` 保留，UI 负责显示友好文案。
