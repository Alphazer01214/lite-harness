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
