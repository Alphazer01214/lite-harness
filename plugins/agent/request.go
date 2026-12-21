package main

import (
	"context"
	"encoding/json"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// 只取最新一页，避免每步搬运整份会话。Consumer 可以在此基础上重新投影历史。
func (p *plugin) baseMessages(ctx context.Context, sessionID string, user pluginsdk.ChatMessage) ([]pluginsdk.ChatMessage, error) {
	payload, err := json.Marshal(struct {
		SessionID string `json:"session_id"`
		Limit     int    `json:"limit"`
	}{sessionID, 128})
	if err != nil {
		return nil, err
	}
	raw, err := p.sdk.Call(ctx, "session", "messages", payload)
	if err != nil {
		return nil, err
	}
	var page struct {
		Messages []pluginsdk.ChatMessage `json:"messages"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	return basicHistory(page.Messages, user), nil
}

// 分页切点可能落在工具批次中间；取消也可能留下没有结果的调用。
// 只保留相邻且已配对的调用和结果，不把历史思考或展示用占位附件交给下游。
func basicHistory(history []pluginsdk.ChatMessage, user pluginsdk.ChatMessage) []pluginsdk.ChatMessage {
	out := make([]pluginsdk.ChatMessage, 0, len(history)+1)
	hasUser := false
	for i := 0; i < len(history); i++ {
		m := history[i]
		if m.Role == pluginsdk.RoleTool {
			continue
		}
		if m.Role == pluginsdk.RoleUser {
			hasUser = true
		}
		if len(m.ToolCalls) == 0 {
			out = append(out, m)
			continue
		}
		byID := make(map[string]pluginsdk.ChatMessage)
		for i+1 < len(history) && history[i+1].Role == pluginsdk.RoleTool {
			i++
			byID[history[i].ToolCallID] = history[i]
		}
		calls := m.ToolCalls
		m.ToolCalls = nil
		var results []pluginsdk.ChatMessage
		for _, call := range calls {
			if result, ok := byID[call.ID]; ok {
				m.ToolCalls = append(m.ToolCalls, call)
				results = append(results, result)
				delete(byID, call.ID)
			}
		}
		if len(results) > 0 || m.Text != "" || len(m.Files) > 0 {
			out = append(out, m)
			out = append(out, results...)
		}
	}
	for i := range out {
		out[i].Reasoning = ""
		files := out[i].Files
		out[i].Files = nil
		for _, file := range files {
			if !file.Omitted {
				out[i].Files = append(out[i].Files, file)
			}
		}
	}
	if !hasUser {
		// 最新一页全是本轮中间步骤时仍带上用户问题。
		out = append([]pluginsdk.ChatMessage{user}, out...)
	}
	return out
}

func (p *plugin) baseTools(ctx context.Context) ([]pluginsdk.Tool, error) {
	raw, err := p.sdk.Call(ctx, "tool", "list", json.RawMessage(`{}`))
	if pluginsdk.Code(err) == pluginsdk.CodeMethodNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var catalog struct {
		Tools []pluginsdk.Tool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, err
	}
	return catalog.Tools, nil
}
