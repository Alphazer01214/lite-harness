package main

import (
	"encoding/json"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const (
	ActionSend     = "send"
	ActionFollowUp = "follow_up"
	ActionSteer    = "steer"
	ActionBtw      = "btw"
)

const (
	codeSessionNotFound  = "session_not_found"
	codeTurnBusy         = "turn_busy"
	codeMaxStepsExceeded = "max_steps_exceeded"
	codeToolCallInvalid  = "tool_call_invalid"
	factTypeMessage      = "message"
	factTypeTurnStart    = "turn_start"
	factTypeTurnEnd      = "turn_end"
	factTypeUsage        = "usage"
	factTypePlan         = "plan"
)

// fromWebUI 由前端发出的请求，包括 session 等相关信息
// 这些状态均由 session 启动过程发送到前端
type fromWebUI struct {
	CompactResult bool   `json:"compact_result,omitempty"`
	FinalOnly     bool   `json:"final_only,omitempty"`
	Workspace     string `json:"workspace"`
	SessionId     string `json:"session_id"`
	UserInput     string `json:"user_input"`
	Model         string `json:"model,omitempty"`
	// RequestID 是前端为一次发送生成的幂等键，写入 user/assistant fact
	// 的 meta，供 UI 对账 pending echo 与流式草稿。
	RequestID string `json:"request_id,omitempty"`
	// Files 是随本次输入发送的图片附件；会话存储与 LLM 投递链路已支持，
	// agent 只做入口校验（仅图片、大小上限）。
	Files []pluginsdk.File `json:"files,omitempty"`
	// RollbackSeq 非零时先把该 user message 之后的事实就地回退，再记录本次输入。
	RollbackSeq int `json:"rollback_seq,omitempty"`

	Action string `json:"action"`
}

type sessionMeta struct {
	SessionId          string   `json:"session_id"`
	Title              string   `json:"title,omitempty"`
	Workspace          string   `json:"workspace"`
	ParentSessionId    string   `json:"parent_session_id,omitempty"`
	ChildrenSessionIds []string `json:"children_session_ids,omitempty"`
	Origin             string   `json:"origin"` // agent or subagent
	Model              string   `json:"model,omitempty"`
	Pinned             bool     `json:"pinned,omitempty"`
	CreatedAt          int64    `json:"created_at"`
}

type sessionInfoReq struct {
	SessionId string `json:"session_id"`
}

type sessionInfoResp struct {
	sessionMeta
	FactCnt int `json:"fact_count"`
	NextSeq int `json:"next_seq"`
}

type sessionCreateReq struct {
	Title           string `json:"title"`
	Workspace       string `json:"workspace"`
	ParentSessionID string `json:"parent_session_id"`
	Origin          string `json:"origin"`
	Model           string `json:"model,omitempty"`
	Depth           int    `json:"depth"`
}

type sessionFact struct {
	Type        string               `json:"type"`
	Role        string               `json:"role,omitempty"`
	TextContent string               `json:"text_content,omitempty"`
	Reasoning   string               `json:"reasoning,omitempty"`
	Files       []pluginsdk.File     `json:"files,omitempty"`
	ToolCalls   []pluginsdk.ToolCall `json:"tool_calls,omitempty"`
	ToolCallID  string               `json:"tool_call_id,omitempty"`
	Meta        json.RawMessage      `json:"meta,omitempty"`
}

type sessionAppendReq struct {
	SessionId string        `json:"session_id"`
	Facts     []sessionFact `json:"facts"`
}

type sessionAppendResp struct {
	Seqs []int `json:"seqs"`
}

type sessionUpdateReq struct {
	SessionId string  `json:"session_id"`
	Model     *string `json:"model,omitempty"`
}

type sessionTruncateReq struct {
	SessionId string `json:"session_id"`
	AfterSeq  int    `json:"after_seq"`
}

type llmStreamReq struct {
	Model    string                  `json:"model,omitempty"`
	Messages []pluginsdk.ChatMessage `json:"messages"`
	Tools    []pluginsdk.Tool        `json:"tools,omitempty"`
	Meta     llmStreamMeta           `json:"meta,omitempty"`
}

type llmStreamMeta struct {
	FinalOnly bool   `json:"final_only,omitempty"`
	SessionId string `json:"session_id,omitempty"`
	TurnId    string `json:"turn_id,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Model     string `json:"model,omitempty"`
	// Budget 是可选的预算提示，prompter 只在 checkpoint 非空时渲染检查点段落。
	Budget *llmBudgetMeta `json:"budget,omitempty"`
}

type llmBudgetMeta struct {
	Step       int    `json:"step,omitempty"`
	MaxSteps   int    `json:"max_steps,omitempty"`
	ElapsedMS  int64  `json:"elapsed_ms,omitempty"`
	Checkpoint string `json:"checkpoint,omitempty"`
}

type llmStreamResp struct {
	Model    string                  `json:"model"`
	Messages []pluginsdk.ChatMessage `json:"messages"`
	Usage    *llmUsage               `json:"usage,omitempty"`
}

type llmUsage struct {
	PromptTokens     int  `json:"prompt_tokens"`
	CompletionTokens int  `json:"completion_tokens"`
	TotalTokens      int  `json:"total_tokens"`
	CachedTokens     *int `json:"cached_tokens,omitempty"`
}

type usageMeta struct {
	TurnId           string `json:"turn_id,omitempty"`
	Step             int    `json:"step,omitempty"`
	Model            string `json:"model,omitempty"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	CachedTokens     *int   `json:"cached_tokens,omitempty"`
}

type turnResp struct {
	AssistantCount int                     `json:"assistant_count,omitempty"`
	SessionId      string                  `json:"session_id"`
	Model          string                  `json:"model,omitempty"`
	Messages       []pluginsdk.ChatMessage `json:"messages"`
	Seqs           []int                   `json:"seqs"`
}

type loopStartedEvent struct {
	SessionId string `json:"session_id"`
	TurnId    string `json:"turn_id"`
	RequestID string `json:"request_id,omitempty"`
}

// loopProgressEvent 是检查点上的轻量进度事件，供 Session UI 显示可见进度。
type loopProgressEvent struct {
	Step      int   `json:"step"`
	MaxSteps  int   `json:"max_steps"`
	ElapsedMS int64 `json:"elapsed_ms"`
	PlanDone  int   `json:"plan_done"`
	PlanTotal int   `json:"plan_total"`
}

type cancelReq struct {
	SessionId string `json:"session_id"`
}

type cancelResp struct {
	SessionId string `json:"session_id"`
	Cancelled bool   `json:"cancelled"`
}

type turnStartMeta struct {
	TurnId    string `json:"turn_id"`
	RequestID string `json:"request_id,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Model     string `json:"model,omitempty"`
}

// turnMessageMeta 写入 user/assistant message fact 的 meta，供前端按
// request_id/turn_id 对账 pending echo 与流式草稿。
type turnMessageMeta struct {
	TurnID    string `json:"turn_id"`
	RequestID string `json:"request_id,omitempty"`
	Step      int    `json:"step,omitempty"`
}

type turnEndMeta struct {
	TurnId     string `json:"turn_id"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	ErrorCode  string `json:"error_code,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

type chatReq struct {
}

type toolCallReq struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	SessionID string          `json:"session_id,omitempty"`
	Workspace string          `json:"workspace,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
}

type toolCallResp struct {
	Content   string           `json:"content"`
	IsError   bool             `json:"is_error"`
	Truncated bool             `json:"truncated"`
	Meta      json.RawMessage  `json:"meta,omitempty"`
	Files     []pluginsdk.File `json:"files,omitempty"`
}
