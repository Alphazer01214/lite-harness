package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const factOverrides = "context_overrides"

type historyVersion struct {
	HistoryID string `json:"history_id"`
	Revision  uint64 `json:"revision"`
}

func (i sessionInfo) version() historyVersion { return historyVersion{i.HistoryID, i.Revision} }

// The newest record contains sparse changes only. Never store the projected
// (possibly truncated, deduplicated or attachment-stripped) message list.
type contextOverrides struct {
	RetiredThrough int                    `json:"retired_through,omitempty"`
	Version        int                    `json:"version"`
	Items          map[string]messageEdit `json:"items"`
	Order          []string               `json:"order,omitempty"`
	DisabledTools  []string               `json:"disabled_tools,omitempty"`
}

type messageEdit struct {
	Text       *string              `json:"text,omitempty"`
	Role       string               `json:"role,omitempty"`
	Excluded   bool                 `json:"excluded,omitempty"`
	Deleted    bool                 `json:"deleted,omitempty"`
	HideResult bool                 `json:"hide_result,omitempty"`
	OmitFiles  []int                `json:"omit_files,omitempty"`
	Calls      []pluginsdk.ToolCall `json:"tool_calls,omitempty"`
}

func (e messageEdit) hidden() bool { return e.Deleted || e.Excluded }
func (e messageEdit) changed() bool {
	return e.Text != nil || e.Role != "" || len(e.Calls) > 0 || len(e.OmitFiles) > 0 || e.HideResult
}

func overridesFrom(facts []sessionFact) (contextOverrides, error) {
	var o contextOverrides
	if f := latestFact(facts, factOverrides); f != nil {
		if err := json.Unmarshal(f.Meta, &o); err != nil || o.Version != 1 || o.Items == nil {
			return o, fmt.Errorf("invalid context_overrides at #%d", f.Seq)
		}
		if f.InheritedThrough > 0 {
			o.retain(f.InheritedThrough)
		}
	} else {
		o = contextOverrides{Version: 1, Items: map[string]messageEdit{}}
	}
	return o, nil
}

func (o contextOverrides) fact() (factIn, error) {
	data, err := json.Marshal(o)
	if err != nil {
		return factIn{}, err
	}
	if len(data) > 4<<20 {
		return factIn{}, fmt.Errorf("上下文修改总量超过 4 MiB，请精简自定义内容")
	}
	return factIn{Inherit: true, Type: factOverrides, Role: "host", Meta: data}, nil
}

func sourceKey(f sessionFact) string {
	if f.CustomID != "" {
		return f.CustomID
	}
	switch f.Type {
	case factTypeMessage, factTypeContextCompaction:
		return "m:" + strconv.Itoa(f.Seq)
	default:
		return f.Type
	}
}

func sourceSeq(k string) int {
	if !strings.HasPrefix(k, "m:") {
		return 0
	}
	n, _ := strconv.Atoi(k[2:])
	return n
}

func (o contextOverrides) tools(in toolCatalog) toolCatalog {
	if len(o.DisabledTools) == 0 {
		return in
	}
	filtered := slices.DeleteFunc(slices.Clone(in.Tools), func(tool pluginsdk.Tool) bool {
		return slices.Contains(o.DisabledTools, tool.Name)
	})
	return newToolCatalog(in.Generation, filtered)
}

func (o contextOverrides) apply(f sessionFact) sessionFact {
	e, ok := o.Items[sourceKey(f)]
	if !ok {
		return f
	}
	if e.Text != nil {
		f.TextContent = *e.Text
	}
	if e.Role != "" {
		f.Role = e.Role
	}
	if len(e.Calls) > 0 {
		f.ToolCalls = e.Calls
	}
	if len(e.OmitFiles) > 0 {
		files := make([]pluginsdk.File, 0, len(f.Files))
		for i, file := range f.Files {
			if !slices.Contains(e.OmitFiles, i) {
				files = append(files, file)
			}
		}
		f.Files = files
	}
	if e.HideResult {
		f.TextContent = "[Tool result hidden by user.]"
		f.Files = nil
		f.Meta = nil
		f.Reasoning = ""
	}
	return f
}

// A block is one message or one assistant step and all adjacent tool
// results. Call IDs need only be unique within that step.
type messageBlock struct {
	key     string
	rows    []sessionFact
	covered bool
}

func blocksFor(facts []sessionFact, o contextOverrides) []messageBlock {
	covered := compactionCoveredTo(facts)
	var summary compactionMeta
	if f := latestFact(facts, factTypeContextCompaction); f != nil {
		_ = json.Unmarshal(f.Meta, &summary)
	}
	blocks := make([]messageBlock, 0, len(facts))
	for _, f := range facts {
		if f.Type != factTypeMessage {
			continue
		}
		if f.Role == pluginsdk.RoleTool {
			if len(blocks) > 0 {
				b := &blocks[len(blocks)-1]
				if len(b.rows[0].ToolCalls) > 0 {
					b.rows = append(b.rows, f)
				}
			}
			continue
		}
		blocks = append(blocks, messageBlock{sourceKey(f), []sessionFact{f}, f.Seq <= covered})
	}
	if len(o.Order) == 0 {
		return blocks
	}
	byKey := map[string]messageBlock{}
	for _, b := range blocks {
		byKey[b.key] = b
	}
	out := make([]messageBlock, 0, len(blocks))
	for _, key := range o.Order {
		if strings.HasPrefix(key, "c:") {
			if e, ok := o.Items[key]; ok && e.Text != nil {
				f := sessionFact{Type: factTypeMessage, CustomID: key, Role: e.Role, TextContent: *e.Text}
				out = append(out, messageBlock{key, []sessionFact{f}, slices.Contains(summary.CustomIDs, key)})
			}
		} else if b, ok := byKey[key]; ok {
			out = append(out, b)
			delete(byKey, key)
		}
	}
	for _, b := range blocks {
		if _, ok := byKey[b.key]; ok {
			out = append(out, b)
		}
	}
	return out
}

func (o contextOverrides) projectBlock(b messageBlock) []sessionFact {
	if b.covered || o.Items[b.key].hidden() {
		return nil
	}
	f := o.apply(b.rows[0])
	if len(f.ToolCalls) == 0 {
		return []sessionFact{f}
	}
	results := map[string]sessionFact{}
	for _, r := range b.rows[1:] {
		results[r.ToolCallID] = r
	}
	calls := make([]pluginsdk.ToolCall, 0, len(f.ToolCalls))
	rows := []sessionFact{f}
	for _, call := range f.ToolCalls {
		r, ok := results[call.ID]
		if ok && o.Items[sourceKey(r)].hidden() {
			continue
		}
		calls = append(calls, call)
		if ok {
			rows = append(rows, o.apply(r))
		}
	}
	if len(calls) == 0 && strings.TrimSpace(f.TextContent) == "" && len(f.Files) == 0 {
		return nil
	}
	rows[0].ToolCalls = calls
	return rows
}

// Separate turn evidence from the user's arbitrary presentation order.
// Excluding a user message must never extend a guard into an older turn.
func (o contextOverrides) visible(facts []sessionFact) ([]sessionFact, []sessionFact) {
	if len(o.Items) == 0 && len(o.Order) == 0 {
		return facts, currentTurnFacts(facts)
	}
	current := 0
	for _, f := range facts {
		if f.Type == factTypeMessage && f.Role == pluginsdk.RoleUser {
			current = f.Seq
		}
	}
	out := make([]sessionFact, 0, len(facts))
	var recent []sessionFact
	for _, f := range facts {
		if f.Type == factTypeMessage || o.Items[sourceKey(f)].hidden() {
			continue
		}
		f = o.apply(f)
		out = append(out, f)
		if f.Type == factTypePlan && f.Seq > current {
			recent = append(recent, f)
		}
	}
	for _, b := range blocksFor(facts, o) {
		rows := o.projectBlock(b)
		out = append(out, rows...)
		if b.rows[0].Seq > current {
			recent = append(recent, rows...)
		}
	}
	slices.SortFunc(recent, func(a, b sessionFact) int { return a.Seq - b.Seq })
	return out, recent
}

func (o contextOverrides) messages(facts []sessionFact, limit int) ([]sessionFact, []pluginsdk.ChatMessage) {
	visible, _ := o.visible(facts)
	return visible, trimToolImages(projectMessages(visible), limit)
}

func (o contextOverrides) hints(messages []pluginsdk.ChatMessage, budget *streamBudget, facts []sessionFact) []pluginsdk.ChatMessage {
	_, recent := o.visible(currentTurnFacts(facts))
	for _, m := range appendStepHints(nil, budget, recent) {
		key := "checkpoint"
		if strings.HasPrefix(m.Text, "<harness_failure_guard>") {
			key = "failure_guard"
		}
		e := o.Items[key]
		if e.hidden() {
			continue
		}
		if e.Text != nil {
			m.Text = *e.Text
			if len(messages) > 0 && messages[len(messages)-1].Seq == 0 && messages[len(messages)-1].Text == m.Text {
				continue
			}
		}
		messages = append(messages, m)
	}
	return messages
}

func effectiveBaseline(facts []sessionFact) []factIn {
	out := make([]factIn, 2)
	for i, t := range []string{factTypeSystemPrompt, factTypeRuntimeContext} {
		if f := latestFact(facts, t); f != nil {
			out[i] = factIn{Type: t, Role: f.Role, TextContent: f.TextContent}
		}
	}
	return out
}
