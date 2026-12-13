package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestTitleFromInput(t *testing.T) {
	if got := titleFromInput("  你好\n世界  "); got != "你好 世界" {
		t.Fatalf("title = %q", got)
	}
	long := strings.Repeat("字", 35)
	got := titleFromInput(long)
	runes := []rune(got)
	if len(runes) != 31 || runes[len(runes)-1] != '…' {
		t.Fatalf("long title = %q (%d runes)", got, len(runes))
	}
	if got := titleFromInput("   \n\t "); got != "New Session" {
		t.Fatalf("empty title = %q", got)
	}
}

func TestCheckpointTracker(t *testing.T) {
	tracker := newCheckpointTracker()
	cases := []struct {
		name    string
		step    int
		max     int
		elapsed time.Duration
		want    string
	}{
		{name: "quiet start", step: 1, max: 100, elapsed: time.Minute, want: ""},
		{name: "every ten steps", step: 10, max: 100, elapsed: 2 * time.Minute, want: "step 10/100"},
		{name: "half budget", step: 50, max: 100, elapsed: 3 * time.Minute, want: "half of the step budget is used"},
		{name: "half budget once", step: 51, max: 100, elapsed: 3 * time.Minute, want: ""},
		{name: "ninety percent", step: 90, max: 100, elapsed: 4 * time.Minute, want: "90% of the step budget is used"},
		{name: "final approach", step: 97, max: 100, elapsed: 5 * time.Minute, want: "final approach: 3 step(s) left"},
		{name: "ten minutes", step: 98, max: 100, elapsed: 11 * time.Minute, want: "10+ minutes elapsed"},
		{name: "twenty minutes", step: 99, max: 100, elapsed: 21 * time.Minute, want: "20+ minutes elapsed"},
		{name: "thirty minutes", step: 100, max: 100, elapsed: 31 * time.Minute, want: "30+ minutes elapsed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tracker.next(tc.step, tc.max, tc.elapsed)
			if tc.want == "" {
				if got != "" {
					t.Fatalf("reason = %q, want empty", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("reason = %q, want contains %q", got, tc.want)
			}
		})
	}
}

func TestIsCancelled(t *testing.T) {
	if !isCancelled(context.Canceled) {
		t.Fatal("context.Canceled should count as cancelled")
	}
	if !isCancelled(pluginsdk.ErrCode(pluginsdk.CodeCallCancelled, "cancelled")) {
		t.Fatal("call_cancelled should count as cancelled")
	}
	if isCancelled(errors.New("boom")) {
		t.Fatal("plain error must not count as cancelled")
	}
	if isCancelled(nil) {
		t.Fatal("nil must not count as cancelled")
	}
}

func TestNormalizeToolCalls(t *testing.T) {
	messages := []pluginsdk.ChatMessage{{
		Role: pluginsdk.RoleAssistant,
		ToolCalls: []pluginsdk.ToolCall{{
			FunctionCall: pluginsdk.FunctionCall{
				Name:      "file_glob",
				Arguments: json.RawMessage(`"{\"pattern\":\"*.go\"}"`),
			},
		}},
	}}
	if err := normalizeToolCalls(messages, "turn-1", 2); err != nil {
		t.Fatal(err)
	}
	call := messages[0].ToolCalls[0]
	if call.ID != "turn-1-tool-2-1" || call.Type != "function" {
		t.Fatalf("normalized call = %+v", call)
	}
	var args map[string]string
	if err := json.Unmarshal(call.FunctionCall.Arguments, &args); err != nil || args["pattern"] != "*.go" {
		t.Fatalf("arguments = %s err = %v", call.FunctionCall.Arguments, err)
	}
}

func TestCollectToolCalls(t *testing.T) {
	calls := collectToolCalls([]pluginsdk.ChatMessage{
		{Role: pluginsdk.RoleAssistant, ToolCalls: []pluginsdk.ToolCall{{ID: "one"}}},
		{Role: pluginsdk.RoleAssistant, ToolCalls: []pluginsdk.ToolCall{{ID: "two"}}},
	})
	if len(calls) != 2 || calls[0].ID != "one" || calls[1].ID != "two" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestGeneratedCallIDsSpanAllMessagesInStep(t *testing.T) {
	messages := []pluginsdk.ChatMessage{
		{Role: pluginsdk.RoleAssistant, ToolCalls: []pluginsdk.ToolCall{testToolCall("", "read")}},
		{Role: pluginsdk.RoleAssistant, ToolCalls: []pluginsdk.ToolCall{testToolCall("", "list")}},
	}
	if err := normalizeToolCalls(messages, "t", 2); err != nil {
		t.Fatal(err)
	}
	calls := collectToolCalls(messages)
	if calls[0].ID != "t-tool-2-1" || calls[1].ID != "t-tool-2-2" {
		t.Fatalf("unexpected IDs: %+v", calls)
	}
}
