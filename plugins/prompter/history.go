package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func historyRequest(sessionID string) factsReq {
	return factsReq{SessionID: sessionID, Limit: 200, Types: []string{
		factTypeMessage, factTypeSystemPrompt, factTypeRuntimeContext, factTypePlan, factTypeContextCompaction, factTypeUsage, factOverrides,
	}}
}

// 按最新页向前查找。每种非消息记录只需最新一条，摘要之前的消息不再传输。
func loadContextFacts(sessionID string, read func(factsReq) (factsResp, error)) ([]sessionFact, error) {
	return readContextFacts(sessionID, read, false)
}

func readContextFacts(sessionID string, read func(factsReq) (factsResp, error), expanded bool) ([]sessionFact, error) {
	req := historyRequest(sessionID)
	found := map[string]bool{}
	covered, remaining := 0, 8<<20
	var facts []sessionFact
	retired := 0
	for {
		page, err := read(req)
		if err != nil {
			return nil, err
		}
		if len(page.Facts) == 0 {
			if page.HasMore {
				return nil, fmt.Errorf("empty history page with has_more")
			}
			break
		}
		for i := len(page.Facts) - 1; i >= 0; i-- {
			f := page.Facts[i]
			if f.Seq <= 0 || (req.BeforeSeq > 0 && f.Seq >= req.BeforeSeq) {
				return nil, fmt.Errorf("session history cursor did not advance")
			}
			req.BeforeSeq = f.Seq
			if found[f.Type] {
				continue
			}
			if f.Type == factTypeMessage {
				if f.Seq <= covered {
					continue
				}
				// 分页不能放大原有的整次装配附件预算。
				for j := range f.Files {
					file := &f.Files[j]
					if len(file.Data) > remaining {
						file.Data = nil
						file.Omitted = true
					} else {
						remaining -= len(file.Data)
					}
				}
			} else {
				found[f.Type] = true
				if f.Type == factOverrides {
					o, err := overridesFrom([]sessionFact{f})
					if err != nil {
						return nil, err
					}
					retired = o.RetiredThrough
				}
				if f.Type == factTypeContextCompaction && f.Seq <= retired {
					continue
				}
				if !expanded && f.Type == factTypeContextCompaction {
					covered = compactionCoveredTo([]sessionFact{f})
				}
			}
			facts = append(facts, f)
		}
		if !page.HasMore {
			break
		}
		if req.BeforeSeq <= covered+1 {
			found[factTypeMessage] = true
		}
		req.Types = slices.DeleteFunc(req.Types, func(kind string) bool { return found[kind] })
		if len(req.Types) == 0 {
			break
		}
	}
	slices.Reverse(facts)
	return facts, nil
}

// 中断可能发生在工具执行之后、结果持久化之前。仅在模型投影中标记未知结果。
func completeToolHistory(messages []pluginsdk.ChatMessage) []pluginsdk.ChatMessage {
	out := make([]pluginsdk.ChatMessage, 0, len(messages))
	for i := 0; i < len(messages); i++ {
		m := messages[i]
		if m.Role == pluginsdk.RoleTool {
			continue
		}
		out = append(out, m)
		if m.Role != pluginsdk.RoleAssistant || len(m.ToolCalls) == 0 {
			continue
		}
		results := map[string]pluginsdk.ChatMessage{}
		for i+1 < len(messages) && messages[i+1].Role == pluginsdk.RoleTool {
			i++
			results[messages[i].ToolCallID] = messages[i]
		}
		for _, call := range m.ToolCalls {
			result, ok := results[call.ID]
			if !ok {
				result = pluginsdk.ChatMessage{Role: pluginsdk.RoleTool, ToolCallID: call.ID,
					Text: "[No recorded tool result. Execution status is unknown. Check the current state before retrying any operation with side effects.]"}
			}
			out = append(out, result)
		}
	}
	return out
}

// Only point backwards within a turn. A compaction cut cannot separate
// references from their source, and new results never rewrite past messages.
func deduplicateToolOutputs(messages []pluginsdk.ChatMessage) {
	seen := make(map[string]int)
	ordinal := 0
	for i := range messages {
		m := &messages[i]
		if m.Role == pluginsdk.RoleUser {
			clear(seen)
			ordinal = 0
		}
		if m.Role != pluginsdk.RoleTool {
			continue
		}
		ordinal++
		if len(m.Text) < 1024 || len(m.Files) != 0 || m.Reasoning != "" {
			continue
		}
		if first, ok := seen[m.Text]; ok {
			m.Text = fmt.Sprintf("[Identical output to tool result #%d in this turn.]", first)
		} else {
			seen[m.Text] = ordinal
		}
	}
}

// 在普通请求和压缩请求中都给工具目录与 Frame 封装预留空间。
// 只缩减旧工具输出，保留首尾和明确的截断标记，原文仍在 Session。
func fitToolOutputs(messages []pluginsdk.ChatMessage) {
	const target = 13 << 20
	raw := 0
	for _, m := range messages {
		raw += len(m.Text) + len(m.Reasoning)
		for _, file := range m.Files {
			raw += len(file.Data) + len(file.URL)
		}
	}
	if raw < target/6 {
		return
	}
	encoded, err := json.Marshal(messages)
	if err != nil || len(encoded) <= target {
		return
	}
	excess := len(encoded) - target
	for i := range messages {
		m := &messages[i]
		if m.Role != pluginsdk.RoleTool || len(m.Text) <= 4096 {
			continue
		}
		head, tail := 2048, len(m.Text)-1024
		for head > 0 && !utf8.RuneStart(m.Text[head]) {
			head--
		}
		for tail < len(m.Text) && !utf8.RuneStart(m.Text[tail]) {
			tail++
		}
		before, _ := json.Marshal(m.Text)
		m.Text = strings.Join([]string{m.Text[:head], m.Text[tail:]}, "\n[Tool output shortened for transport. Full text retained in session.]\n")
		after, _ := json.Marshal(m.Text)
		excess -= len(before) - len(after)
		if excess <= 0 {
			return
		}
	}
}
