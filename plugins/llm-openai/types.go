package main

import (
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type streamReq struct {
	Meta struct {
		FinalOnly bool `json:"final_only,omitempty"`
	} `json:"meta,omitempty"`
	Model    string                  `json:"model,omitempty"`
	Messages []pluginsdk.ChatMessage `json:"messages,omitempty"`
	Tools    []pluginsdk.Tool        `json:"tools,omitempty"`
	// ThinkingEffort 可按请求覆盖模型默认值；下发为 OpenAI-compatible
	// Chat Completions 的 reasoning_effort 字段。
	ThinkingEffort  string `json:"thinking_effort,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// Per-request 超时覆盖（毫秒）。prompter 的 compact 辅助调用用它携带独立于
	// 主请求的预算；>0 时生效，否则回落到 config.json 的全局值。
	RequestTimeoutMS    int `json:"request_timeout_ms,omitempty"`
	StreamIdleTimeoutMS int `json:"stream_idle_timeout_ms,omitempty"`
}

type streamResp struct {
	Model    string                  `json:"model"`
	Messages []pluginsdk.ChatMessage `json:"messages"`
	Usage    *usage                  `json:"usage,omitempty"`
}

type chunkEvent struct {
	Channel string `json:"channel"`
	Delta   string `json:"delta"`
}

type chatRequest struct {
	Model           string         `json:"model"`
	Stream          bool           `json:"stream"`
	StreamOptions   *streamOptions `json:"stream_options,omitempty"`
	MaxTokens       int            `json:"max_tokens,omitempty"`
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
	Messages        []wireMessage  `json:"messages"`
	Tools           []wireTool     `json:"tools,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// wireMessage 的 Content 是 string 或 []contentPart：带图片附件时按
// OpenAI 多模态格式展开为 text + image_url parts。
type wireMessage struct {
	Role       string         `json:"role"`
	Content    any            `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type contentPart struct {
	Type     string    `json:"type"` // text | image_url
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"`
}

type wireTool struct {
	Type     string         `json:"type"`
	Function pluginsdk.Tool `json:"function"`
}

type wireToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function wireFunctionCall `json:"function"`
}

type wireFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type usage struct {
	PromptTokens     int  `json:"prompt_tokens"`
	CompletionTokens int  `json:"completion_tokens"`
	TotalTokens      int  `json:"total_tokens"`
	CachedTokens     *int `json:"cached_tokens,omitempty"`
}

func (u usage) empty() bool {
	return u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0
}

type chatChunk struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Delta        struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []struct {
				Index    *int   `json:"index"`
				ID       string `json:"id,omitempty"`
				Type     string `json:"type,omitempty"`
				Function struct {
					Name      string `json:"name,omitempty"`
					Arguments string `json:"arguments,omitempty"`
				} `json:"function,omitempty"`
			} `json:"tool_calls,omitempty"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`

	Usage struct {
		usage
		PromptTokensDetails struct {
			CachedTokens *int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		PromptCacheHitTokens *int `json:"prompt_cache_hit_tokens"`
	} `json:"usage,omitempty"`
}

type toolCallAccumulator struct {
	index     int
	id        string
	kind      string
	name      string
	arguments strings.Builder
}
