package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type contextOperation struct {
	Op     string               `json:"op"`
	Key    string               `json:"key"`
	Before string               `json:"before,omitempty"`
	Value  bool                 `json:"value,omitempty"`
	Text   *string              `json:"text,omitempty"`
	Role   string               `json:"role,omitempty"`
	Files  []int                `json:"omit_files,omitempty"`
	Calls  []pluginsdk.ToolCall `json:"tool_calls,omitempty"`
}

type editorRequest struct {
	SessionID  string             `json:"session_id"`
	Expected   *historyVersion    `json:"expected,omitempty"`
	Operations []contextOperation `json:"operations,omitempty"`
	Expanded   bool               `json:"expanded,omitempty"`
	Key        string             `json:"key,omitempty"`
	Model      string             `json:"model,omitempty"`
}

type editorRow struct {
	Key        string               `json:"key"`
	Group      string               `json:"group,omitempty"`
	Kind       string               `json:"kind"`
	Seq        int                  `json:"seq,omitempty"`
	Role       string               `json:"role"`
	Text       string               `json:"text"`
	Truncated  bool                 `json:"truncated,omitempty"`
	Covered    bool                 `json:"covered,omitempty"`
	Changed    bool                 `json:"changed,omitempty"`
	Excluded   bool                 `json:"excluded,omitempty"`
	Deleted    bool                 `json:"deleted,omitempty"`
	HideResult bool                 `json:"hide_result,omitempty"`
	OmitFiles  []int                `json:"omit_files,omitempty"`
	Files      []pluginsdk.File     `json:"files,omitempty"`
	Calls      []pluginsdk.ToolCall `json:"tool_calls,omitempty"`
	CallID     string               `json:"tool_call_id,omitempty"`
	Turn       int                  `json:"turn,omitempty"`
}

type editorView struct {
	Version       historyVersion   `json:"version"`
	Model         string           `json:"model"`
	Rows          []editorRow      `json:"rows"`
	Tools         []pluginsdk.Tool `json:"tools"`
	DisabledTools []string         `json:"disabled_tools,omitempty"`
	Count         int              `json:"count"`
	Tokens        int              `json:"estimated_tokens"`
	Window        int              `json:"window"`
	Covered       int              `json:"covered_to_seq,omitempty"`
	Invalidated   bool             `json:"invalidated,omitempty"`
	Customized    bool             `json:"customized"`
}

type editor struct {
	facts []sessionFact
	contextOverrides
	invalidated bool
}

func (d *editor) invalidate() {
	if compactionCoveredTo(d.facts) == 0 {
		return
	}
	d.invalidated = true
	d.RetiredThrough = max(d.RetiredThrough, latestCompactionSeq(d.facts))
	d.facts = slices.DeleteFunc(slices.Clone(d.facts), func(f sessionFact) bool { return f.Type == factTypeContextCompaction })
}

func (d *editor) visit(fn func(sessionFact, string, bool, int)) {
	for _, kind := range []string{factTypeSystemPrompt, factTypeRuntimeContext, factTypeContextCompaction} {
		if f := latestFact(d.facts, kind); f != nil && (kind != factTypeContextCompaction || compactionCoveredTo(d.facts) > 0) {
			fn(*f, "", false, 0)
		}
	}
	turns := map[int]int{}
	turn := 0
	for _, f := range d.facts {
		if f.Type != factTypeMessage {
			continue
		}
		if f.Role == pluginsdk.RoleUser {
			turn = f.Seq
		}
		turns[f.Seq] = turn
	}
	for _, b := range blocksFor(d.facts, d.contextOverrides) {
		for _, f := range b.rows {
			fn(f, b.key, b.covered, turns[f.Seq])
		}
	}
	if f := latestFact(d.facts, factTypePlan); f != nil {
		fn(*f, "", false, 0)
	}
	for _, kind := range []string{"checkpoint", "failure_guard", codeAdviceKey} {
		fn(sessionFact{Type: kind, Role: "user"}, "", false, 0)
	}
}

func validRole(role string) bool {
	return role == "system" || role == "user" || role == "assistant" || role == "developer"
}

func (d *editor) operate(ops []contextOperation) error {
	if len(ops) == 0 {
		return nil
	}
	if len(ops) > 10000 {
		return fmt.Errorf("一次最多修改 10000 项")
	}
	sources := map[string]sessionFact{}
	covered := map[string]bool{}
	order := []string{}
	d.visit(func(f sessionFact, group string, old bool, _ int) {
		k := sourceKey(f)
		sources[k] = f
		covered[k] = old
		if group == k {
			order = append(order, k)
		}
	})
	for _, op := range ops {
		k := op.Key
		f, ok := sources[k]
		e := d.Items[k]
		if op.Op == "tool" {
			if strings.TrimSpace(k) == "" {
				return fmt.Errorf("缺少工具名")
			}
			d.DisabledTools = slices.DeleteFunc(d.DisabledTools, func(name string) bool { return name == k })
			if op.Value {
				d.DisabledTools = append(d.DisabledTools, k)
			}
			continue
		}
		if op.Op == "insert" {
			if ok || !strings.HasPrefix(k, "c:") || len(k) < 3 || len(k) > 100 || op.Text == nil || strings.TrimSpace(*op.Text) == "" || !validRole(op.Role) {
				return fmt.Errorf("自定义消息无效")
			}
			f = sessionFact{Type: factTypeMessage, CustomID: k, Role: op.Role}
			sources[k] = f
			e.Role, e.Text = op.Role, op.Text
		} else if !ok {
			return fmt.Errorf("消息 %s 已改变，请重新加载", k)
		}
		if covered[k] {
			d.invalidate()
		} else if f.Type == factTypeRuntimeContext || f.Type == factTypeSystemPrompt {
			// A user-supplied or hidden checkpoint is already independent of
			// the generated prefix. Do not resurrect its source on a system edit.
			if summary := latestFact(d.facts, factTypeContextCompaction); summary != nil {
				edit := d.Items[sourceKey(*summary)]
				if !edit.hidden() && edit.Text == nil {
					d.invalidate()
				}
			}
		}
		switch op.Op {
		case "insert", "move":
			if op.Op == "move" {
				pos := slices.Index(order, k)
				if pos < 0 || op.Before == k {
					return fmt.Errorf("请按完整消息组移动")
				}
				order = slices.Delete(order, pos, pos+1)
			}
			pos := len(order)
			if op.Before != "" {
				pos = slices.Index(order, op.Before)
				if pos < 0 {
					return fmt.Errorf("插入位置已改变")
				}
				if covered[op.Before] {
					d.invalidate()
				}
			}
			order = slices.Insert(order, pos, k)
			d.Order = order
		case "exclude":
			e.Excluded = op.Value
		case "delete":
			e.Deleted = op.Value
		case "restore":
			if f.CustomID != "" {
				return fmt.Errorf("自定义消息没有原文")
			}
			delete(d.Items, k)
			continue
		case "hide":
			if f.Role != "tool" {
				return fmt.Errorf("仅可隐藏工具结果")
			}
			e.HideResult = op.Value
		case "edit":
			if k == codeAdviceKey {
				return fmt.Errorf("代码建议由当前代码状态生成，只能排除或恢复")
			}
			if op.Role != "" && op.Role != f.Role {
				if f.Type != factTypeMessage || f.Role == "tool" || len(f.ToolCalls) > 0 || !validRole(op.Role) {
					return fmt.Errorf("不允许拆分工具调用或修改固定角色")
				}
				e.Role = op.Role
			} else if op.Role != "" {
				e.Role = ""
			}
			if f.CustomID != "" && op.Role != "" {
				e.Role = op.Role
			}
			if op.Text != nil {
				if strings.TrimSpace(*op.Text) == "" && len(f.ToolCalls) == 0 && len(f.Files) == 0 {
					return fmt.Errorf("正文为空，请使用排除或删除")
				}
				e.Text = op.Text
			}
			if op.Calls != nil {
				if len(op.Calls) != len(f.ToolCalls) {
					return fmt.Errorf("请通过排除结果移除对应调用")
				}
				for i, c := range op.Calls {
					var args map[string]json.RawMessage
					if c.ID != f.ToolCalls[i].ID || c.Type != f.ToolCalls[i].Type || strings.TrimSpace(c.FunctionCall.Name) == "" || json.Unmarshal(c.FunctionCall.Arguments, &args) != nil || args == nil {
						return fmt.Errorf("保留调用 ID 和类型，参数必须为 JSON 对象")
					}
				}
				e.Calls = op.Calls
			}
			if op.Files != nil {
				for _, i := range op.Files {
					if i < 0 || i >= len(f.Files) {
						return fmt.Errorf("附件已改变")
					}
				}
				e.OmitFiles = op.Files
			}
		default:
			return fmt.Errorf("未知操作 %s", op.Op)
		}
		if !e.changed() && !e.hidden() {
			delete(d.Items, k)
		} else {
			d.Items[k] = e
		}
	}
	return nil
}

func (d *editor) row(f sessionFact, group string, covered bool, turn int) editorRow {
	k := sourceKey(f)
	e := d.Items[k]
	role, text, calls := f.Role, f.TextContent, f.ToolCalls
	if e.Role != "" {
		role = e.Role
	}
	if e.Text != nil {
		text = *e.Text
	}
	if len(e.Calls) > 0 {
		calls = e.Calls
	}
	if f.Type == factTypeContextCompaction || f.Type == factTypePlan {
		role = "user"
	}
	return editorRow{
		Key: k, Group: group, Kind: f.Type, Seq: f.Seq, Role: role, Turn: turn,
		Text: text, Calls: calls, CallID: f.ToolCallID,
		Files: contextFilePreviews(f.Files), OmitFiles: e.OmitFiles,
		Covered: covered, Changed: e.changed(), Excluded: e.Excluded, Deleted: e.Deleted, HideResult: e.HideResult,
	}
}

// Ordinary edits to the active tail can reuse the incremental projection.
// Ordering must retain archived anchors, even if the user has collapsed them.
func (in editorRequest) needsArchive(facts []sessionFact) bool {
	covered := compactionCoveredTo(facts)
	if covered == 0 {
		return false
	}
	if in.Expanded {
		return true
	}
	for _, op := range in.Operations {
		if op.Op == "tool" {
			continue
		}
		if op.Op == "move" || op.Op == "insert" || op.Key == factTypeSystemPrompt || op.Key == factTypeRuntimeContext || strings.HasPrefix(op.Key, "c:") {
			return true
		}
		if n := sourceSeq(op.Key); n > 0 && n <= covered {
			return true
		}
	}
	return false
}

func (p *plugin) editorHandler(method string) pluginsdk.HandleFunc {
	return func(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
		var in editorRequest
		if err := pluginsdk.Decode(req, &in); err != nil || in.SessionID == "" {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "session_id is required")
		}
		info, err := p.sessionInfo(ctx, in.SessionID)
		if err != nil {
			return nil, err
		}
		write := method == "apply" || method == "reset"
		if (write && in.Expected == nil) || (in.Expected != nil && *in.Expected != info.version()) {
			return nil, pluginsdk.ErrCode("session_conflict", "会话已更新，请在最新版本中复核修改")
		}
		facts, err := p.sessionFacts(ctx, in.SessionID)
		if err != nil {
			return nil, err
		}
		if in.needsArchive(facts) {
			read := p.readPage(ctx)
			facts, err = readContextFacts(in.SessionID, func(q factsReq) (factsResp, error) {
				page, err := read(q)
				if err == nil && page.HistoryID != info.HistoryID {
					return factsResp{}, errHistoryChanged
				}
				return page, err
			}, true)
			if err != nil {
				return nil, err
			}
		}
		o, err := overridesFrom(facts)
		if err != nil {
			return nil, err
		}
		model := info.Model
		if in.Model != "" {
			model = in.Model
		}
		baseline, modelWindow, err := p.renderBaseline(ctx, info.Workspace, model)
		if err != nil {
			return nil, err
		}
		// Preview uses today's baseline without writing it to Session.
		facts = previewBaseline(facts, baseline)
		d := editor{facts: facts, contextOverrides: o}
		if method == "reset" {
			d.contextOverrides = contextOverrides{RetiredThrough: o.RetiredThrough, Version: 1, Items: map[string]messageEdit{}}
			d.invalidate()
		} else if err := d.operate(in.Operations); err != nil {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
		}
		if write {
			fact, err := d.fact()
			if err != nil {
				return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
			}
			changes := []factIn{fact}
			if d.invalidated {
				changes = append(changes, clearSummary())
			}
			if _, err := p.appendAt(ctx, in.SessionID, changes, in.Expected); err != nil {
				return nil, err
			}
			p.publishContextState(contextView{SessionID: in.SessionID})
			return json.Marshal(map[string]bool{"saved": true, "invalidated": d.invalidated})
		}
		var result *editorRow
		remaining := maxContextTotalBytes
		view := editorView{
			Version: info.version(), Model: model, Invalidated: d.invalidated,
			Covered: compactionCoveredTo(d.facts), DisabledTools: d.DisabledTools,
			Customized: len(d.Items)+len(d.Order)+len(d.DisabledTools) > 0,
		}
		d.visit(func(f sessionFact, group string, old bool, turn int) {
			if method == "message" {
				if sourceKey(f) == in.Key {
					r := d.row(f, group, old, turn)
					result = &r
				}
				return
			}
			if old && !in.Expanded {
				return
			}
			r := d.row(f, group, old, turn)
			r.Text, r.Truncated = truncateContextText(r.Text, maxContextMessageBytes, remaining)
			remaining -= len(r.Text)
			view.Rows = append(view.Rows, r)
		})
		if method == "message" {
			if result == nil {
				return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "找不到消息")
			}
			return json.Marshal(result)
		}
		tools, err := p.modelTools(ctx)
		if err != nil {
			return nil, err
		}
		view.Tools = tools.Tools
		filtered := d.tools(tools)
		_, messages := d.messages(d.facts, p.currentConfig().maxContextImages())
		advice := p.codeAdvice(ctx, req.ContextID, info, d.contextOverrides, d.facts, messages, filtered, modelWindow, streamPayloadSession{})
		messages = advice.appendTo(messages)
		for i := range view.Rows {
			if view.Rows[i].Key == codeAdviceKey {
				if !slices.Contains(tools.Names, "code_explore") && !d.Items[codeAdviceKey].hidden() {
					view.Rows = slices.Delete(view.Rows, i, i+1)
				} else {
					view.Rows[i].Text = advice.text
				}
				break
			}
		}
		view.Count = len(messages)
		view.Tokens = estimateMessagesTokens(messages) + estimateToolsTokens(filtered.Tools)
		view.Window = compactWindow(p.currentConfig(), modelWindow)
		return json.Marshal(view)
	}
}

func clearSummary() factIn {
	return factIn{Type: factTypeContextCompaction, Role: "host", Meta: json.RawMessage(`{"covered_to_seq":0,"source":"prompter"}`)}
}

func previewBaseline(facts []sessionFact, baseline []factIn) []sessionFact {
	facts = slices.Clone(facts)
	for _, b := range baseline {
		if f := latestFact(facts, b.Type); f != nil {
			f.TextContent = b.TextContent
		} else {
			facts = append(facts, sessionFact{Type: b.Type, Role: b.Role, TextContent: b.TextContent})
		}
	}
	return facts
}
