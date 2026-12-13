package agentbench

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// TokenUsage 一回合的模型调用与 token。
type TokenUsage struct {
	ModelCalls       int `json:"model_calls"`
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// TurnFacts 是 session.facts 的聚合结果。
type TurnFacts struct {
	// Steps 按模型调用计：一条 usage 事实算一步。
	Steps      int        `json:"steps"`
	ToolCalls  int        `json:"tool_calls"`
	ToolErrors int        `json:"tool_errors"`
	TurnStatus string     `json:"turn_status,omitempty"`
	TurnError  string     `json:"turn_error,omitempty"`
	DurationMS int64      `json:"duration_ms"`
	Usage      TokenUsage `json:"usage"`
	FactCount  int        `json:"fact_count"`
	CollectErr string     `json:"collect_error,omitempty"`
}

type factRow struct {
	Seq  int             `json:"seq"`
	Type string          `json:"type"`
	Role string          `json:"role,omitempty"`
	Meta json.RawMessage `json:"meta,omitempty"`
}

type usageMetaRow struct {
	Step             int    `json:"step"`
	Model            string `json:"model"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
}

type turnEndMetaRow struct {
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	ErrorCode  string `json:"error_code,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

type toolResultMetaRow struct {
	IsError bool `json:"is_error"`
}

// CollectFacts 经 session.facts 分页拉取事实并聚合。
// 采集失败不判死回合：错误写入 CollectErr，指标按已拉到的计算。
func (b *Bridge) CollectFacts(ctx context.Context, sessionID string) TurnFacts {
	return collectPages(func(before int) (factPage, error) {
		var page factPage
		payload, err := json.Marshal(map[string]any{
			"session_id": sessionID,
			"before_seq": before,
			"limit":      500,
		})
		if err != nil {
			return page, err
		}
		callID := fmt.Sprintf("eval-facts-%d", time.Now().UnixNano())
		stream, err := b.Call(ctx, callID, "session", "facts", payload, nil)
		if err != nil {
			return page, err
		}
		if stream.Response == nil || stream.Response.ErrorCode != "" {
			msg := "session.facts returned no response"
			if stream.Response != nil {
				msg = stream.Response.ErrorMsg
			}
			return page, fmt.Errorf("%s", msg)
		}
		err = json.Unmarshal(stream.Response.Payload, &page)
		return page, err
	})
}

type factPage struct {
	Facts   []factRow `json:"facts"`
	HasMore bool      `json:"has_more"`
}

func collectPages(load func(int) (factPage, error)) TurnFacts {
	var summary TurnFacts
	before, latestEnd := 0, 0
	for {
		page, err := load(before)
		if err != nil {
			summary.CollectErr = err.Error()
			return summary
		}
		if len(page.Facts) > 0 && (page.Facts[0].Seq <= 0 || (before > 0 && page.Facts[len(page.Facts)-1].Seq >= before)) {
			summary.CollectErr = "facts pagination did not advance"
			return summary
		}
		for _, row := range page.Facts {
			summary.FactCount++
			switch row.Type {
			case "usage":
				var usage usageMetaRow
				_ = json.Unmarshal(row.Meta, &usage)
				summary.Steps++
				summary.Usage.ModelCalls++
				summary.Usage.PromptTokens += usage.PromptTokens
				summary.Usage.CompletionTokens += usage.CompletionTokens
				summary.Usage.TotalTokens += usage.TotalTokens
			case "message":
				if row.Role == "tool" {
					summary.ToolCalls++
					var tool toolResultMetaRow
					_ = json.Unmarshal(row.Meta, &tool)
					if tool.IsError {
						summary.ToolErrors++
					}
				}
			case "turn_end":
				if row.Seq <= latestEnd {
					continue
				}
				latestEnd = row.Seq
				var end turnEndMetaRow
				_ = json.Unmarshal(row.Meta, &end)
				summary.TurnStatus = end.Status
				summary.TurnError = end.Error
				summary.DurationMS = end.DurationMS
			}
		}
		if !page.HasMore {
			return summary
		}
		if len(page.Facts) == 0 {
			summary.CollectErr = "empty facts page with has_more"
			return summary
		}
		before = page.Facts[0].Seq
	}
}

// Watch 从事件流提取运行信息。loop.started 携带真实会话 ID：
// loop.turn 不接受调用方指定的会话 ID，自建会话时以事件为准。
type Watch struct {
	SessionID string
}

// OnEvent 实现 Bridge.Call 的事件回调。
func (w *Watch) OnEvent(ev StreamEvent) {
	if ev.Frame == nil || ev.Frame.Method != "started" {
		return
	}
	var started struct {
		SessionId string `json:"session_id"`
	}
	if err := json.Unmarshal(ev.Frame.Payload, &started); err == nil && started.SessionId != "" {
		w.SessionID = started.SessionId
	}
}

// RunResult 是一个评测回合的完整采集结果。
type RunResult struct {
	CallID      string          `json:"call_id"`
	SessionID   string          `json:"session_id"`
	Status      string          `json:"status"`
	WallTimeMS  int64           `json:"wall_time_ms"`
	EventCount  int             `json:"event_count"`
	EventMethod map[string]int  `json:"event_method,omitempty"`
	Turn        TurnFacts       `json:"turn"`
	Response    json.RawMessage `json:"response,omitempty"`
	CollectedAt string          `json:"collected_at"`
}
