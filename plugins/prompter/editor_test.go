package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func newEditorFixture(t *testing.T, facts ...sessionFact) editor {
	t.Helper()
	o, err := overridesFrom(facts)
	if err != nil {
		t.Fatal(err)
	}
	return editor{facts: facts, contextOverrides: o}
}

func TestEditRestoresOriginalAndFollowsLogicalBaseline(t *testing.T) {
	original := strings.Repeat("完整原文", 8192)
	d := newEditorFixture(t,
		sessionFact{Type: factTypeSystemPrompt, Role: "system", Seq: 1, TextContent: "before"},
		sessionFact{Type: factTypeRuntimeContext, Role: "user", Seq: 2, TextContent: "runtime"},
		sessionFact{Type: factTypeMessage, Role: "user", Seq: 3, TextContent: original, Files: []pluginsdk.File{{Name: "hidden", Data: []byte("data")}, {Name: "shown"}}},
		sessionFact{Type: factTypeMessage, Role: "assistant", Seq: 4, TextContent: "answer"},
	)
	system, replacement, inserted := "custom", "replacement", "inserted"
	if err := d.operate([]contextOperation{
		{Op: "edit", Key: factTypeSystemPrompt, Text: &system},
		{Op: "exclude", Key: factTypeRuntimeContext, Value: true},
		{Op: "edit", Key: "m:3", Role: "assistant", Text: &replacement, Files: []int{0}},
		{Op: "insert", Key: "c:first", Role: "user", Text: &inserted, Before: "m:3"},
		{Op: "delete", Key: "m:4", Value: true},
	}); err != nil {
		t.Fatal(err)
	}
	record, err := d.fact()
	if err != nil || !record.Inherit || strings.Contains(string(record.Meta), original) {
		t.Fatalf("unexpected edit record: %v", err)
	}
	d.facts[0].Seq = 15
	d.facts[0].TextContent = "changed baseline"
	d.facts = append(d.facts, sessionFact{Seq: 16, Type: record.Type, Meta: record.Meta})
	next := newEditorFixture(t, d.facts...)
	_, m := next.messages(next.facts, 4)
	if len(m) != 3 || m[0].Text != system || m[1].Text != inserted || m[2].Role != "assistant" || m[2].Text != replacement || len(m[2].Files) != 1 || m[2].Files[0].Name != "shown" {
		t.Fatalf("bad projection: %+v", m)
	}
	if err := next.operate([]contextOperation{{Op: "restore", Key: "m:3"}, {Op: "restore", Key: "m:4"}, {Op: "move", Key: "c:first"}}); err != nil {
		t.Fatal(err)
	}
	_, m = next.messages(next.facts, 4)
	if len(m) != 4 || m[1].Text != original || m[1].Role != "user" || len(m[1].Files) != 2 || m[2].Text != "answer" || m[3].Text != inserted {
		t.Fatal("lost original or ordering")
	}
}

func TestEditedParallelCallsAndGuardsShareOnlyVisibleEvidence(t *testing.T) {
	call := func(id, argument string) pluginsdk.ToolCall {
		return pluginsdk.ToolCall{ID: id, Type: "function", FunctionCall: pluginsdk.FunctionCall{Name: "read", Arguments: json.RawMessage(argument)}}
	}
	a, b := call("a", `{"path":"secret"}`), call("b", `{"path":"ok"}`)
	failure := json.RawMessage(`{"is_error":true}`)
	d := newEditorFixture(t, sessionFact{Type: factTypeMessage, Seq: 1, Role: "user", TextContent: "go"})
	for i := 2; i < 11; i += 3 {
		d.facts = append(d.facts,
			sessionFact{Type: factTypeMessage, Seq: i, Role: "assistant", ToolCalls: []pluginsdk.ToolCall{a, b}},
			sessionFact{Type: factTypeMessage, Seq: i + 1, Role: "tool", ToolCallID: "a", TextContent: "secret", Meta: failure},
			sessionFact{Type: factTypeMessage, Seq: i + 2, Role: "tool", ToolCallID: "b", TextContent: "visible", Meta: failure})
	}
	if err := d.operate([]contextOperation{
		{Op: "exclude", Key: "m:3", Value: true},
		{Op: "exclude", Key: "m:6", Value: true},
		{Op: "edit", Key: "m:8", Calls: []pluginsdk.ToolCall{call("a", `{"path":"changed"}`), b}},
		{Op: "hide", Key: "m:9", Value: true},
	}); err != nil {
		t.Fatal(err)
	}
	_, messages := d.messages(d.facts, 4)
	if len(messages) != 8 || len(messages[1].ToolCalls) != 1 || messages[2].ToolCallID != "b" || !strings.Contains(messages[6].Text, "hidden") {
		t.Fatalf("bad pairing: %+v", messages)
	}
	withHints := d.hints(messages, nil, d.facts)
	wire, _ := json.Marshal(withHints)
	if len(withHints) <= len(messages) || strings.Contains(string(wire), "secret") || strings.Contains(string(wire), "unknown") {
		t.Fatal(string(wire))
	}
	if string(d.facts[1].ToolCalls[0].FunctionCall.Arguments) != `{"path":"secret"}` {
		t.Fatal("mutated the shared history")
	}
	d.Items["failure_guard"] = messageEdit{Excluded: true}
	if got := d.hints(messages, nil, d.facts); len(got) != len(messages) {
		t.Fatal("disabled guard emitted")
	}
	if err := d.operate([]contextOperation{{Op: "move", Key: "m:3"}}); err == nil {
		t.Fatal("moved standalone result")
	}
	if err := d.operate([]contextOperation{{Op: "edit", Key: "m:2", Calls: []pluginsdk.ToolCall{b, a}}}); err == nil {
		t.Fatal("accepted swapped IDs")
	}
}

func TestCoveredEditsAndReusedSequences(t *testing.T) {
	d := newEditorFixture(t,
		sessionFact{Type: factTypeMessage, Seq: 1, Role: "user", TextContent: "private"},
		sessionFact{Type: factTypeContextCompaction, Seq: 3, TextContent: "summary private", Meta: json.RawMessage(`{"covered_to_seq":1,"custom_ids":["c:first"]}`)},
		sessionFact{Type: factTypeMessage, Seq: 4, Role: "user", TextContent: "tail"})
	text := "custom"
	d.Items["c:first"] = messageEdit{Role: "user", Text: &text}
	d.Order = []string{"c:first", "m:1", "m:4"}
	_, messages := d.messages(d.facts, 4)
	if len(messages) != 2 || messages[0].Text != "summary private" {
		t.Fatal(messages)
	}
	if err := d.operate([]contextOperation{{Op: "exclude", Key: "m:1", Value: true}, {Op: "delete", Key: "m:4", Value: true}}); err != nil || !d.invalidated {
		t.Fatal(err)
	}
	record, err := d.fact()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := loadContextFacts("s", func(factsReq) (factsResp, error) {
		return factsResp{Facts: []sessionFact{
			{Seq: 1, Type: factTypeMessage, Role: "user", TextContent: "private"},
			{Seq: 3, Type: factTypeContextCompaction, TextContent: "summary private", Meta: json.RawMessage(`{"covered_to_seq":1}`)},
			{Seq: 4, Type: factTypeMessage, Role: "user", TextContent: "branch"},
			{Seq: 5, Type: factOverrides, Meta: record.Meta, InheritedThrough: 3},
			{Seq: 6, Type: factTypeMessage, Role: "user", TextContent: "new"},
		}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	copy := newEditorFixture(t, rows...)
	_, messages = copy.messages(rows, 4)
	if len(messages) != 3 || messages[0].Text != "custom" || messages[1].Text != "branch" || messages[2].Text != "new" || slices.Contains(copy.Order, "m:4") {
		t.Fatal(messages)
	}
}

func TestEditInvalidatesPressureAndProtectsReorderedTail(t *testing.T) {
	facts := []sessionFact{{Seq: 1, Type: factTypeUsage, Meta: json.RawMessage(`{"prompt_tokens":99999}`)}, {Seq: 2, Type: factOverrides}}
	if contextPressureTokens(facts, nil, toolCatalog{}) >= 99999 {
		t.Fatal("used stale token count")
	}
	msgs := []pluginsdk.ChatMessage{{Seq: 1, Role: "user"}, {Seq: 5, Role: "assistant"}, {Seq: 3, Role: "user"}, {ID: "c:a", Role: "user"}}
	if _, ok := planCompaction(msgs, 0, 0, 0); ok {
		t.Fatal("would cover retained history")
	}
}

func TestEditorArchiveFetch(t *testing.T) {
	facts := []sessionFact{{Type: factTypeContextCompaction, Seq: 80, TextContent: "summary", Meta: json.RawMessage(`{"covered_to_seq":60}`)}}
	tests := []struct {
		op       contextOperation
		expected bool
	}{
		{contextOperation{Op: "exclude", Key: "m:79"}, false},
		{contextOperation{Op: "exclude", Key: "m:60"}, true},
		{contextOperation{Op: "tool", Key: "file_read"}, false},
		{contextOperation{Op: "move", Key: "m:79"}, true},
		{contextOperation{Op: "edit", Key: "system_prompt"}, true},
	}
	for _, test := range tests {
		in := editorRequest{Operations: []contextOperation{test.op}}
		if in.needsArchive(facts) != test.expected {
			t.Fatalf("wrong projection for %v", test.op)
		}
	}
}
