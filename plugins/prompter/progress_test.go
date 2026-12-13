package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestRepeatHintsUseCompleteStepsOnly(t *testing.T) {
	step := func(id, args, text string) []sessionFact {
		return []sessionFact{
			{Type: factTypeMessage, Role: "assistant", ToolCalls: []pluginsdk.ToolCall{{
				ID: id, FunctionCall: pluginsdk.FunctionCall{Name: "inspect", Arguments: json.RawMessage(args)},
			}}},
			{Type: factTypeUsage},
			{Type: factTypeMessage, Role: "tool", ToolCallID: id, TextContent: text},
		}
	}
	a := step("a", `{"n":1,"p":"x"}`, "unchanged")
	b := step("b", `{"n":2,"p":"x"}`, "other")
	c := step("c", `{"p":"x", "n":1}`, "unchanged")
	changed := step("c", `{"n":1,"p":"x"}`, "new")
	image := step("img", `{"n":1,"p":"x"}`, "unchanged")
	image[2].Files = []pluginsdk.File{{Mime: "image/png"}}
	failed := step("f", `{"n":1,"p":"x"}`, "unchanged")
	failed[2].Meta = json.RawMessage(`{"is_error":true}`)
	incomplete := step("c", `{"n":1,"p":"x"}`, "unchanged")
	incomplete[2].ToolCallID = "other"
	parallel := []sessionFact{
		{Type: factTypeMessage, Role: "assistant", ToolCalls: append(a[0].ToolCalls, b[0].ToolCalls...)},
		a[2], b[2],
	}
	user := []sessionFact{{Type: factTypeMessage, Role: "user"}}
	for _, tc := range []struct {
		name  string
		want  bool
		steps [][]sessionFact
	}{
		{"equivalent arguments", true, [][]sessionFact{a, a, c}},
		{"two step cycle", true, [][]sessionFact{a, b, c, b}},
		{"repeated parallel batch", true, [][]sessionFact{parallel, parallel, parallel}},
		{"single recheck", false, [][]sessionFact{a, c}},
		{"parallel counts once", false, [][]sessionFact{parallel, parallel}},
		{"changed result", false, [][]sessionFact{a, a, changed}},
		{"new argument", false, [][]sessionFact{a, a, b}},
		{"partial cycle", false, [][]sessionFact{b, a, a, a[:1]}},
		{"new turn", false, [][]sessionFact{a, a, user, a}},
		{"visual results", false, [][]sessionFact{image, image, image}},
		{"failed", false, [][]sessionFact{a, a, failed}},
		{"unpaired", false, [][]sessionFact{a, a, incomplete}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var facts []sessionFact
			for _, group := range tc.steps {
				facts = append(facts, group...)
			}
			messages := appendStepHints(nil, nil, facts)
			got := len(messages) == 1 && strings.Contains(messages[0].Text, "Recent calls repeated")
			if got != tc.want {
				t.Fatalf("hints: %+v", messages)
			}
		})
	}
}

func TestFinalStepsUseCurrentPlanAndLatestEvidence(t *testing.T) {
	facts := []sessionFact{
		{Type: factTypePlan, Meta: json.RawMessage(`{"items":[{"status":"pending"}]}`)},
		{Type: factTypeMessage, Role: "user"},
		{Type: factTypePlan, Meta: json.RawMessage(`{"items":[{"status":"completed"},{"status":"pending"},{"status":"in_progress"}]}`)},
		{Type: factTypeMessage, Role: "assistant"},
		{Type: factTypeMessage, Role: "tool", TextContent: "raw failure", Meta: json.RawMessage(`{"is_error":true}`)},
		{Type: factTypeMessage, Role: "tool", Meta: json.RawMessage(`{"truncated":true}`)},
	}
	for _, step := range []int{9, 10} {
		hints := appendStepHints(nil, &streamBudget{Step: step, MaxSteps: 10}, facts)
		if len(hints) != 1 {
			t.Fatalf("hints: %+v", hints)
		}
		text := hints[0].Text
		if !strings.Contains(text, "unfinished: 2, 3") || !strings.Contains(text, "1 failed, 1 truncated") ||
			strings.Contains(text, "raw failure") || strings.Contains(text, "last step with tools") != (step == 9) {
			t.Fatalf("step %d: %s", step, text)
		}
	}
	if hint := evidenceHint(currentTurnFacts(append(facts, sessionFact{Type: factTypeMessage, Role: "user"}))); hint != "" {
		t.Fatalf("old evidence crossed turn: %s", hint)
	}
}
