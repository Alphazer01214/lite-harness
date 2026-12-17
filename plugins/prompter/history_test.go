package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestContextHistoryAcrossCompaction(t *testing.T) {
	pages := 0
	facts, err := loadContextFacts("session", func(r factsReq) (factsResp, error) {
		pages++
		if r.Limit <= 0 {
			t.Fatal("unbounded request")
		}
		switch r.BeforeSeq {
		case 0:
			return factsResp{HasMore: true, Facts: []sessionFact{
				{Seq: 9, Type: factTypeContextCompaction, TextContent: "summary", Meta: json.RawMessage(`{"covered_to_seq":6}`)},
				{Seq: 10, Type: factTypeMessage, Role: "user", TextContent: "new"},
			}}, nil
		case 9:
			return factsResp{HasMore: true, Facts: []sessionFact{
				{Seq: 6, Type: factTypeMessage, Role: "user", TextContent: "covered"},
				{Seq: 7, Type: factTypeMessage, Role: "user", TextContent: "tail"},
				{Seq: 8, Type: factTypePlan, TextContent: "latest plan"},
			}}, nil
		case 6:
			if slices.Contains(r.Types, factTypeMessage) || slices.Contains(r.Types, factTypePlan) {
				t.Fatalf("redundant query: %+v", r)
			}
			return factsResp{Facts: []sessionFact{{Seq: 1, Type: factTypeSystemPrompt, TextContent: "system"}}}, nil
		default:
			t.Fatalf("unexpected cursor %d", r.BeforeSeq)
			return factsResp{}, nil
		}
	})
	if err != nil || pages != 3 || len(facts) != 5 || facts[0].Seq != 1 || facts[1].Seq != 7 || facts[4].Seq != 10 {
		t.Fatalf("facts %+v, err %v", facts, err)
	}
}

func TestInterruptedToolHistory(t *testing.T) {
	facts := []sessionFact{
		{Seq: 1, Type: factTypeMessage, Role: "assistant", ToolCalls: []pluginsdk.ToolCall{{ID: "a"}, {ID: "b"}}},
		{Seq: 2, Type: factTypeMessage, Role: "tool", ToolCallID: "b", TextContent: "recorded"},
		{Seq: 3, Type: factTypeMessage, Role: "user", TextContent: "continue"},
	}
	got := projectMessages(facts)
	if len(got) != 4 || got[1].ToolCallID != "a" || !strings.Contains(got[1].Text, "unknown") || got[2].Text != "recorded" || got[3].Text != "continue" {
		t.Fatalf("%+v", got)
	}
}

func TestTransportBudgetPreservesOriginalAndRecentResults(t *testing.T) {
	if testing.Short() {
		t.Skip("large message boundary")
	}
	body := strings.Repeat("测", 1400000)
	msgs := make([]pluginsdk.ChatMessage, 4)
	for i := range msgs {
		msgs[i] = pluginsdk.ChatMessage{Role: "tool", Text: body}
	}
	fitToolOutputs(msgs)
	data, err := json.Marshal(msgs)
	if err != nil || len(data) > 13<<20 || !utf8.ValidString(msgs[0].Text) || !strings.Contains(msgs[0].Text, "shortened") || msgs[3].Text != body {
		t.Fatalf("size %d err %v", len(data), err)
	}
}

func TestStablePlanPrefixAndRepeatedOutput(t *testing.T) {
	body := strings.Repeat("evidence", 1024)
	facts := []sessionFact{
		{Seq: 1, Type: factTypeMessage, Role: "user", TextContent: "start"},
		{Seq: 2, Type: factTypeMessage, Role: "assistant", ToolCalls: []pluginsdk.ToolCall{{ID: "one"}, {ID: "two"}}},
		{Seq: 3, Type: factTypeMessage, Role: "tool", ToolCallID: "one", TextContent: body},
		{Seq: 4, Type: factTypeMessage, Role: "tool", ToolCallID: "two", TextContent: body},
		{Seq: 5, Type: factTypePlan, TextContent: "working"},
	}
	before := projectMessages(facts)
	after := projectMessages(append(facts, sessionFact{Seq: 6, Type: factTypePlan, TextContent: "done"}))
	if len(after) != 5 || after[2].Text != body || after[3].ToolCallID != "two" || !strings.Contains(after[3].Text, "#1") || facts[3].TextContent != body || !strings.Contains(after[4].Text, "done") {
		t.Fatal("expected original, reference, then new plan")
	}
	for i := range after[:4] {
		if before[i].Text != after[i].Text || before[i].Seq != after[i].Seq {
			t.Fatalf("plan invalidated message %d", i)
		}
	}
	t.Logf("repeated tool output: %d -> %d estimated tokens", 2*estimateTextTokens(body), estimateTextTokens(after[2].Text)+estimateTextTokens(after[3].Text))
	messages := []pluginsdk.ChatMessage{
		{Role: "tool", Text: body},
		{Role: "tool", Text: body, Files: []pluginsdk.File{{Name: "out"}}},
		{Role: "tool", Text: body + "x"},
		{Role: "user", Text: "restart"},
		{Role: "tool", Text: body},
	}
	deduplicateToolOutputs(messages)
	if messages[1].Text != body || messages[2].Text != body+"x" || messages[4].Text != body {
		t.Fatal("incorrect tool output reference")
	}
}

func TestIncrementalHistoryAndRollback(t *testing.T) {
	var c historyCache
	load := func(after int, page factsResp) []sessionFact {
		t.Helper()
		got, err := c.load("s", func(req factsReq) (factsResp, error) {
			if req.AfterSeq != after {
				t.Fatalf("after = %d, want %d", req.AfterSeq, after)
			}
			return page, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := load(0, factsResp{HistoryID: "a", NextSeq: 4, Facts: []sessionFact{
		{Seq: 1, Type: factTypeMessage, TextContent: "first"}, {Seq: 2, Type: factTypePlan},
	}})
	second := load(3, factsResp{HistoryID: "a", NextSeq: 7, Facts: []sessionFact{
		{Seq: 4, Type: factTypePlan}, {Seq: 5, Type: factTypePlan}, {Seq: 6, Type: factTypeMessage},
	}})
	if len(first) != 2 || first[1].Seq != 2 || len(second) != 3 || second[1].Seq != 5 {
		t.Fatalf("bad merge %+v", second)
	}
	var cursors []int
	got, err := c.load("s", func(req factsReq) (factsResp, error) {
		cursors = append(cursors, req.AfterSeq)
		return factsResp{HistoryID: "b", NextSeq: 7, Facts: []sessionFact{{Seq: 6, Type: factTypeMessage, TextContent: "replaced"}}}, nil
	})
	if err != nil || !slices.Equal(cursors, []int{6, 0}) || len(got) != 1 || got[0].TextContent != "replaced" {
		t.Fatalf("rollback %+v %v %v", got, cursors, err)
	}
	if _, ok := extendHistory(c.entries["s"], factsResp{NextSeq: 8, Facts: []sessionFact{{Seq: 7, Type: factTypeContextCompaction}}}); ok {
		t.Fatal("must rebuild on compaction")
	}
}

func TestHistoryCacheBudgetAndAttachments(t *testing.T) {
	var c historyCache
	entry := historyEntry{id: "a", next: 2, facts: []sessionFact{{Seq: 1, TextContent: strings.Repeat("s", 1<<20)}}}
	for i := range 100 {
		c.save(string(rune(i+1)), entry)
	}
	if c.bytes > historyBudget || len(c.entries) >= historySessions {
		t.Fatal("unbounded history")
	}
	c.save("binary", historyEntry{id: "test", next: 2, facts: []sessionFact{{Files: []pluginsdk.File{{Data: []byte("x")}}}}})
	if _, ok := c.entries["binary"]; ok {
		t.Fatal("attachment retained")
	}
}
