package main

import (
	"encoding/json"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const (
	TypeSessionStart = "session_start"
	TypeTurnStart    = "turn_start"
	TypeTurnEnd      = "turn_end"
	TypeStepStart    = "step_start"
	TypeStepEnd      = "step_end"
	TypeMessage      = "message"
)

// 磁盘记录的 kind。首行固定为 meta，其余为 fact 或 meta 修订行。
const (
	RecordKindMeta = "meta"
	RecordKindFact = "fact"
)

type Fact struct {
	Inherit          bool                 `json:"inherit_on_branch,omitempty"`
	InheritedThrough int                  `json:"inherited_through,omitempty"`
	Seq              int                  `json:"seq"`
	Type             string               `json:"type"`
	Role             string               `json:"role,omitempty"`
	TextContent      string               `json:"text_content,omitempty"`
	Reasoning        string               `json:"reasoning,omitempty"`
	Files            []pluginsdk.File     `json:"files,omitempty"`
	ToolCalls        []pluginsdk.ToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string               `json:"tool_call_id,omitempty"`
	// Meta 自定义的描述字段
	Meta      json.RawMessage `json:"meta,omitempty"`
	Timestamp int64           `json:"timestamp"`
}

type Meta struct {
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

// Workspace 是会话的分类依据；path 为规范化绝对路径，既是唯一标识也是唯一入参，创建后不可修改。
type Workspace struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	CreatedAt int64  `json:"created_ts"`
	UpdatedAt int64  `json:"updated_ts"`
}

// metaRecord 是 JSONL 中的元数据行；嵌入 Meta 使字段与 factRecord 平级。
type metaRecord struct {
	Kind string `json:"kind"`
	Meta
}

// factRecord 是 JSONL 中的事实行。
type factRecord struct {
	Kind string `json:"kind"`
	Fact
}

type infoReq struct {
	SessionId string `json:"session_id"`
}

type infoResp struct {
	sessionSummary
	//Facts   []Fact `json:"facts"`
	LatestUsage *tokenUsage `json:"latest_usage,omitempty"`
}

// messageItem 在聊天消息上附带原始 fact meta，前端用它按 request_id /
// turn_id 对账 pending echo 和流式草稿。
type messageItem struct {
	pluginsdk.ChatMessage
	Meta json.RawMessage `json:"meta,omitempty"`
}

type messageResp struct {
	Messages []messageItem `json:"messages"`
	// Total counts every message fact, so a windowed page still lets the UI
	// know how much history exists.
	Total   int  `json:"total"`
	HasMore bool `json:"has_more"`
}

// messagesReq pages the chat projection. before_seq loads the page before the
// oldest loaded message; after_seq loads the page after the newest loaded
// message; limit=0 keeps the old "everything" behavior.
type messagesReq struct {
	SessionId string `json:"session_id"`
	AfterSeq  int    `json:"after_seq,omitempty"`
	BeforeSeq int    `json:"before_seq,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type createReq struct {
	Title           string `json:"title"`
	Workspace       string `json:"workspace"`
	ParentSessionID string `json:"parent_session_id"`
	Origin          string `json:"origin"`
	Model           string `json:"model,omitempty"`
	Depth           int    `json:"depth"`
	// Facts 是可选的初始事实，由调用方提供；session 只按序记录，不解释含义。
	Facts []factIn `json:"facts,omitempty"`
}

type historyVersion struct {
	HistoryID string `json:"history_id"`
	Revision  uint64 `json:"revision"`
}

type appendReq struct {
	Expected  *historyVersion `json:"expected,omitempty"`
	SessionId string          `json:"session_id"`
	Facts     []factIn        `json:"facts"`
}

type factIn struct {
	Inherit          bool                 `json:"inherit_on_branch,omitempty"`
	InheritedThrough int                  `json:"inherited_through,omitempty"`
	Type             string               `json:"type"`
	Role             string               `json:"role,omitempty"`
	TextContent      string               `json:"text_content,omitempty"`
	Reasoning        string               `json:"reasoning,omitempty"`
	Files            []pluginsdk.File     `json:"files,omitempty"`
	ToolCalls        []pluginsdk.ToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string               `json:"tool_call_id,omitempty"`
	Meta             json.RawMessage      `json:"meta,omitempty"`
	// Timestamp 可选；为 0 时使用追加时的当前时间。
	Timestamp int64 `json:"timestamp,omitempty"`
}

type appendResp struct {
	SessionId string `json:"session_id"`
	Seqs      []int  `json:"seqs"`
	NextSeq   int    `json:"next_seq"`
}

type updateReq struct {
	SessionId string  `json:"session_id"`
	Title     *string `json:"title,omitempty"`
	Pinned    *bool   `json:"pinned,omitempty"`
	// Model 修改会话使用的模型；下一次 turn 生效，与会话 meta 同步。
	Model *string `json:"model,omitempty"`
}

type updateResp struct {
	Meta
}

type truncateReq struct {
	SessionId string `json:"session_id"`
	// AfterSeq 是回退边界的 user message seq；保留 ≤ AfterSeq 的全部 facts。
	AfterSeq int `json:"after_seq"`
}

type truncateResp struct {
	SessionId string `json:"session_id"`
	Truncated bool   `json:"truncated"`
	Boundary  int    `json:"boundary"`
	NextSeq   int    `json:"next_seq"`
}

type forkReq struct {
	SessionId string `json:"session_id"`
	// AfterSeq 是分支点的 user message seq；复制 ≤ AfterSeq 的 facts 到子会话。
	// 为 0 时取最后一条 user message；没有 user message 时报错。
	AfterSeq int    `json:"after_seq,omitempty"`
	Title    string `json:"title,omitempty"`
}

type forkResp struct {
	Meta
	CopiedFacts int `json:"copied_facts"`
}

type deleteReq struct {
	SessionId string `json:"session_id"`
}

type deleteResp struct {
	SessionId string `json:"session_id"`
	Deleted   bool   `json:"deleted"`
}

type factsReq struct {
	SessionId string `json:"session_id"`
	AfterSeq  int    `json:"after_seq,omitempty"`
	// BeforeSeq pages backwards (facts with seq < before_seq). With neither
	// cursor, limit returns the newest N facts.
	BeforeSeq int      `json:"before_seq,omitempty"`
	Limit     int      `json:"limit,omitempty"`
	Types     []string `json:"types,omitempty"`
}

type factsResp struct {
	HistoryID string `json:"history_id"`
	Facts     []Fact `json:"facts"`
	NextSeq   int    `json:"next_seq"`
	Total     int    `json:"total"`
	HasMore   bool   `json:"has_more"`
}

// workspaceReq 是 workspace capability 的统一输入；各 method 只读取自己用到的字段。
type workspaceReq struct {
	Path string `json:"path,omitempty"`
	Name string `json:"name,omitempty"`
}

type workspaceListResp struct {
	Workspaces []Workspace `json:"workspaces"`
	Selected   string      `json:"selected"`
}

type workspaceCreateResp struct {
	Workspace Workspace `json:"workspace"`
	Created   bool      `json:"created"`
	Selected  string    `json:"selected"`
}

type workspaceUpdateResp struct {
	Workspace Workspace `json:"workspace"`
}

type workspaceSelectResp struct {
	Workspace Workspace `json:"workspace"`
	Selected  string    `json:"selected"`
}

type workspaceDeleteResp struct {
	Path     string `json:"path"`
	Deleted  bool   `json:"deleted"`
	Selected string `json:"selected"`
}

type workspaceCurrentResp struct {
	Workspace *Workspace `json:"workspace,omitempty"`
}

type listReq struct {
	Workspace        string `json:"workspace,omitempty"`
	IncludeSubagents bool   `json:"include_subagents,omitempty"`
}

type listResp struct {
	Workspace string           `json:"workspace"`
	Sessions  []sessionSummary `json:"sessions"`
}

type sessionSummary struct {
	HistoryID    string        `json:"history_id"`
	Revision     uint64        `json:"revision"`
	SessionUsage *sessionUsage `json:"session_usage,omitempty"`
	Meta
	FactCnt    int   `json:"fact_count"`
	MessageCnt int   `json:"message_count"`
	NextSeq    int   `json:"next_seq"`
	LastTs     int64 `json:"last_ts"`
}
