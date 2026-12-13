package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const (
	planItemPending    = "pending"
	planItemInProgress = "in_progress"
	planItemCompleted  = "completed"

	maxPlanItems    = 20
	maxPlanItemText = 200
	maxPlanNote     = 1000
	// planStaleSteps 是检查点提示计划过期的步数阈值。
	planStaleSteps = 8
)

type planItem struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Status string `json:"status"`
}

type planUpdateArgs struct {
	Items []planItem `json:"items"`
	Note  string     `json:"note,omitempty"`
}

type planSnapshot struct {
	Items  []planItem
	Note   string
	TurnID string
	Seq    int
}

type planView struct {
	Items  []planItem `json:"items"`
	Note   string     `json:"note,omitempty"`
	TurnID string     `json:"turn_id,omitempty"`
	Seq    int        `json:"seq"`
}

type planGetResp struct {
	SessionID string    `json:"session_id"`
	Plan      *planView `json:"plan"`
}

type planProviderRequest struct {
	Arguments json.RawMessage `json:"arguments,omitempty"`
	SessionID string          `json:"session_id,omitempty"`
	Workspace string          `json:"workspace,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
	Meta      json.RawMessage `json:"meta,omitempty"`
}

type planToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
	Method      string          `json:"method"`
}

type planInfoResponse struct {
	Capability string         `json:"capability"`
	Tools      []planToolInfo `json:"tools"`
}

var updatePlanParameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "items": {
      "type": "array",
      "minItems": 1,
      "maxItems": 20,
      "items": {
        "type": "object",
        "properties": {
          "id": {"type": "string", "description": "Stable item id. Omit to use the item position."},
          "text": {"type": "string", "minLength": 1, "maxLength": 200},
          "status": {
            "type": "string",
            "enum": ["pending", "in_progress", "completed"]
          }
        },
        "required": ["text", "status"],
        "additionalProperties": false
      }
    },
    "note": {"type": "string", "maxLength": 1000}
  },
  "required": ["items"],
  "additionalProperties": false
}`)

func (p *plugin) handlePlanInfo(_ context.Context, _ *pluginsdk.Request) (json.RawMessage, error) {
	return json.Marshal(planInfoResponse{
		Capability: "plan",
		Tools: []planToolInfo{{
			Name: "update_plan",
			Description: "Create or update the task checklist for the current session. " +
				"Use it at the start of a multi-step task and after each completed step. " +
				"Each item must cover an explicit user requirement or deliverable. " +
				"Before the final answer, every item must be completed or explained.",
			Parameters: updatePlanParameters,
			Method:     "update",
		}},
	})
}

func (p *plugin) handlePlanUpdate(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var input planProviderRequest
	if err := pluginsdk.Decode(req, &input); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
	}
	sessionID := strings.TrimSpace(input.SessionID)
	if sessionID == "" {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "session_id is required")
	}

	var args planUpdateArgs
	if len(input.Arguments) == 0 {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "arguments is required")
	}
	if err := json.Unmarshal(input.Arguments, &args); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
	}
	items, err := normalizePlanItems(args.Items)
	if err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
	}
	note := strings.TrimSpace(args.Note)
	if utf8.RuneCountInString(note) > maxPlanNote {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "note exceeds 1000 characters")
	}

	turnID := p.currentTurnID(sessionID)
	rendered := renderPlan(items, note)
	if turnID != "" {
		p.mu.Lock()
		prev := p.plans[sessionID]
		p.mu.Unlock()
		// 相同内容重试只返回现有计划，保留真实的最后变更步数。
		if prev.TurnID == turnID && prev.Note == note && slices.Equal(prev.Items, items) {
			return planToolResult(rendered, items, turnID)
		}
	}
	meta, err := json.Marshal(map[string]any{
		"items":   items,
		"note":    note,
		"turn_id": turnID,
	})
	if err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeHandlerError, err.Error())
	}
	seqs, err := p.appendFacts(ctx, sessionID, []sessionFact{{
		Type:        factTypePlan,
		Role:        "host",
		TextContent: rendered,
		Meta:        meta,
	}})
	if err != nil {
		return nil, err
	}
	seq := 0
	if len(seqs) > 0 {
		seq = seqs[0]
	}
	p.mu.Lock()
	p.plans[sessionID] = planSnapshot{Items: items, Note: note, TurnID: turnID, Seq: seq}
	p.mu.Unlock()
	return planToolResult(rendered, items, turnID)
}

func planToolResult(rendered string, items []planItem, turnID string) (json.RawMessage, error) {
	result := map[string]any{
		"content":   rendered,
		"is_error":  false,
		"truncated": false,
		"meta": map[string]any{
			"items":   items,
			"turn_id": turnID,
		},
	}
	return json.Marshal(result)
}

func (p *plugin) handlePlanGet(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var input planProviderRequest
	if err := pluginsdk.Decode(req, &input); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
	}
	sessionID := strings.TrimSpace(input.SessionID)
	if sessionID == "" {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "session_id is required")
	}

	p.mu.Lock()
	snapshot, ok := p.plans[sessionID]
	p.mu.Unlock()
	if !ok {
		loaded, err := p.loadPlanFromSession(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		if loaded != nil {
			snapshot = *loaded
			p.mu.Lock()
			// 读取历史期间可能已收到同一会话的新计划。
			if current, exists := p.plans[sessionID]; exists {
				snapshot = current
			} else {
				p.plans[sessionID] = snapshot
			}
			p.mu.Unlock()
			ok = true
		}
	}

	response := planGetResp{SessionID: sessionID}
	if ok {
		response.Plan = &planView{
			Items:  snapshot.Items,
			Note:   snapshot.Note,
			TurnID: snapshot.TurnID,
			Seq:    snapshot.Seq,
		}
	}
	return json.Marshal(response)
}

func (p *plugin) loadPlanFromSession(ctx context.Context, sessionID string) (*planSnapshot, error) {
	payload, err := json.Marshal(map[string]any{
		"session_id": sessionID,
		"types":      []string{factTypePlan},
		"limit":      1,
	})
	if err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeHandlerError, err.Error())
	}
	raw, err := p.sdk.Call(ctx, "session", "facts", payload)
	if err != nil {
		return nil, err
	}
	var response struct {
		Facts []struct {
			Seq  int             `json:"seq"`
			Type string          `json:"type"`
			Meta json.RawMessage `json:"meta"`
		} `json:"facts"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeHandlerError, err.Error())
	}
	var latest *planSnapshot
	for _, fact := range response.Facts {
		if fact.Type != factTypePlan {
			continue
		}
		var meta struct {
			Items  []planItem `json:"items"`
			Note   string     `json:"note"`
			TurnID string     `json:"turn_id"`
		}
		if err := json.Unmarshal(fact.Meta, &meta); err != nil || len(meta.Items) == 0 {
			continue
		}
		latest = &planSnapshot{Items: meta.Items, Note: meta.Note, TurnID: meta.TurnID, Seq: fact.Seq}
	}
	return latest, nil
}

func (p *plugin) clearPlan(sessionID string) {
	p.mu.Lock()
	delete(p.plans, sessionID)
	p.mu.Unlock()
}

func planCheckpointHint(step, planStep, total, unfinished int) string {
	if unfinished <= 0 {
		return ""
	}
	if stale := step - planStep; stale >= planStaleSteps {
		return fmt.Sprintf(
			"the plan has not changed for %d steps and still has %d of %d items unfinished; call update_plan now with the real statuses",
			stale, unfinished, total)
	}
	return fmt.Sprintf(
		"the plan still has %d of %d items unfinished; call update_plan now with the real statuses",
		unfinished, total)
}

// planTurnProgress reports unfinished items for the current turn only. Plans
// from previous turns remain in model context but do not gate a new turn.
func (p *plugin) planTurnProgress(sessionID, turnID string) (exists bool, seq, total, unfinished int) {
	p.mu.Lock()
	snapshot, ok := p.plans[sessionID]
	p.mu.Unlock()
	if !ok || snapshot.TurnID != turnID {
		return false, 0, 0, 0
	}
	for _, item := range snapshot.Items {
		if item.Status != planItemCompleted {
			unfinished++
		}
	}
	return true, snapshot.Seq, len(snapshot.Items), unfinished
}

func normalizePlanItems(items []planItem) ([]planItem, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("items must be non-empty")
	}
	if len(items) > maxPlanItems {
		return nil, fmt.Errorf("items must not exceed %d entries", maxPlanItems)
	}
	out := make([]planItem, 0, len(items))
	// 预留所有显式 ID，避免位置编号占用后续条目的 ID。
	owner := make(map[string]int, len(items))
	for i, item := range items {
		id := strings.TrimSpace(item.ID)
		if _, exists := owner[id]; id != "" && !exists {
			owner[id] = i
		}
	}
	for index, item := range items {
		text := strings.TrimSpace(item.Text)
		if text == "" {
			return nil, fmt.Errorf("items[%d].text is required", index)
		}
		if utf8.RuneCountInString(text) > maxPlanItemText {
			return nil, fmt.Errorf("items[%d].text exceeds %d characters", index, maxPlanItemText)
		}
		status, ok := normalizePlanStatus(item.Status)
		if !ok {
			return nil, fmt.Errorf("items[%d].status must be pending, in_progress or completed", index)
		}
		id := strings.TrimSpace(item.ID)
		if id == "" || owner[id] != index {
			for n := index + 1; ; n++ {
				id = strconv.Itoa(n)
				if _, taken := owner[id]; !taken {
					owner[id] = index
					break
				}
			}
		}
		out = append(out, planItem{ID: id, Text: text, Status: status})
	}
	return out, nil
}

func normalizePlanStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "pending", "todo":
		return planItemPending, true
	case "in_progress", "doing", "active":
		return planItemInProgress, true
	case "completed", "complete", "done":
		return planItemCompleted, true
	default:
		return "", false
	}
}

func renderPlan(items []planItem, note string) string {
	completed := 0
	for _, item := range items {
		if item.Status == planItemCompleted {
			completed++
		}
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "任务计划（%d/%d 已完成）", completed, len(items))
	for index, item := range items {
		mark := "[ ]"
		switch item.Status {
		case planItemCompleted:
			mark = "[x]"
		case planItemInProgress:
			mark = "[>]"
		}
		fmt.Fprintf(&builder, "\n%d. %s %s", index+1, mark, item.Text)
	}
	if note != "" {
		builder.WriteString("\n备注：")
		builder.WriteString(note)
	}
	return builder.String()
}

func (p *plugin) currentTurnID(sessionID string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if turn := p.turns[sessionID]; turn != nil {
		return turn.id
	}
	return ""
}
