package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestFinalStepRequestsEvidenceWithoutToolInstructions(t *testing.T) {
	for _, budget := range []*streamBudget{nil, {}, {Step: 1, MaxSteps: 2}} {
		if isFinalStep(budget) {
			t.Fatalf("tool use disabled early: %+v", budget)
		}
	}
	for _, limit := range []int{1, 128} {
		budget := &streamBudget{Step: limit, MaxSteps: limit, Checkpoint: "call update_plan now"}
		messages := appendStepHints(nil, budget, nil)
		if !isFinalStep(budget) || len(messages) != 1 || strings.Contains(messages[0].Text, "update_plan") || !strings.Contains(messages[0].Text, "actual evidence") {
			t.Fatalf("final hints: %+v", messages)
		}
	}
}

func TestFailureGuardMatchesNewKeysAndReusedIDs(t *testing.T) {
	attempt := func(step int, name, args string) []sessionFact {
		return []sessionFact{
			{Seq: 2 * step, Type: factTypeMessage, Role: "assistant", ToolCalls: []pluginsdk.ToolCall{{
				ID: "same", FunctionCall: pluginsdk.FunctionCall{Name: name, Arguments: json.RawMessage(args)},
			}}},
			{Seq: 2*step + 1, Type: factTypeMessage, Role: "tool", ToolCallID: "same", TextContent: "missing", Meta: json.RawMessage(`{"is_error":true,"truncated":true}`)},
		}
	}
	first := attempt(1, "read", `{"a":1,"b":{"x":2,"y":3}}`)
	second := attempt(2, "read", `{"b": {"y":3,"x":2}, "a":1}`)
	if s := failureGuardSummary(append(first, second...)); !strings.Contains(s, "same call failed 2 times") || strings.Count(s, "- read(") != 1 {
		t.Fatalf("summary %s", s)
	}
	if s := failureGuardSummary(append(first, attempt(2, "list", `{"a":1,"b":{"x":2,"y":3}}`)...)); s != "" {
		t.Fatalf("different tool: %s", s)
	}
	if canonicalArguments(`{"id":9007199254740992}`) == canonicalArguments(`{"id":9007199254740993}`) {
		t.Fatal("lost integer precision")
	}
	reset := append(first, sessionFact{Seq: 3, Type: factTypeMessage, Role: "user"})
	if s := failureGuardSummary(append(reset, second...)); s != "" {
		t.Fatalf("leaked across turns: %s", s)
	}
	projected := projectMessages(first)
	if len(projected) != 2 || !strings.Contains(projected[1].Text, "failure") || !strings.Contains(projected[1].Text, "truncated") || first[1].TextContent != "missing" {
		t.Fatalf("projection %+v", projected)
	}
}
