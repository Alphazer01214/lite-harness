package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestRepeatedStepTracksWholeOrderedStep(t *testing.T) {
	c := newToolCheckpoints(config{RepeatSteps: 2})
	step := func(id, args, content string, reverse, split bool) bool {
		t.Helper()
		a, b := testToolCall(id+"a", "file_read"), testToolCall(id+"b", "file_glob")
		a.FunctionCall.Arguments = json.RawMessage(args)
		x, y := testToolFact(a.ID), testToolFact(b.ID)
		x.TextContent, y.TextContent = content, "listing"
		x.Meta = json.RawMessage(`{"duration_ms":` + id + `}`)
		if reverse {
			a, b, x, y = b, a, y, x
		}
		if split {
			c.observe([]pluginsdk.ToolCall{a}, []sessionFact{x})
			c.observe([]pluginsdk.ToolCall{b}, []sessionFact{y})
		} else {
			c.observe([]pluginsdk.ToolCall{a, b}, []sessionFact{x, y})
		}
		c.finishStep()
		hint := c.next()
		if c.next() != "" || strings.Contains(hint, "private") {
			t.Fatal("reminder must be single-use and omit tool data")
		}
		return strings.Contains(hint, "2 consecutive steps")
	}
	const args = `{"x":9007199254740992,"y":{"a":2,"b":1}}`
	const reordered = `{ "y":{"b":1,"a":2}, "x":9007199254740992 }`
	const changed = `{"x":9007199254740993,"y":{"a":2,"b":1}}`
	if step("1", args, "private", false, false) || !step("2", reordered, "private", false, true) ||
		step("3", args, "private", false, false) || step("4", changed, "private", false, true) ||
		step("5", changed, "new", false, true) || step("6", changed, "new", true, true) ||
		!step("7", changed, "new", true, false) {
		t.Fatal("unexpected step sequence")
	}
}

func TestRepeatedErrorCountsCallsAndResets(t *testing.T) {
	c := newToolCheckpoints(config{RepeatErrors: 3})
	call := func(name, message string, failed bool) {
		f := sessionFact{TextContent: message}
		if failed {
			f.Meta = json.RawMessage(`{"is_error":true,"error_code":"blocked"}`)
		}
		c.observe([]pluginsdk.ToolCall{testToolCall("id", name)}, []sessionFact{f})
	}
	call("read", "private", true)
	call("read", "private", true)
	call("read", "private", false)
	call("read", "private", true)
	call("read", "other", true)
	call("write", "other", true)
	c.finishStep()
	if c.next() != "" {
		t.Fatal("success, changed error or tool must reset the streak")
	}
	call("write", "other", true)
	call("write", "other", true)
	c.finishStep()
	if got := c.next(); !strings.Contains(got, "3 times") || strings.Contains(got, "other") {
		t.Fatalf("unexpected hint %q", got)
	}
	call("write", "other", true)
	c.finishStep()
	if c.next() != "" {
		t.Fatal("same streak should only trigger once")
	}
}

func TestToolCheckpointRulesCanCoincideOrBeDisabled(t *testing.T) {
	for _, n := range []int{0, 2} {
		c := newToolCheckpoints(config{RepeatSteps: n, RepeatErrors: n})
		for i := 1; i <= 3; i++ {
			c.observe([]pluginsdk.ToolCall{testToolCall("x", "file_edit")}, []sessionFact{toolErrorFact("x", pluginsdk.ErrCode("missing", "private"))})
			c.finishStep()
			hint := c.next()
			if n > 0 && i == n {
				if !strings.Contains(hint, "2 times") || !strings.Contains(hint, "2 consecutive") || strings.Contains(hint, "private") {
					t.Fatalf("unexpected hint %q", hint)
				}
			} else if hint != "" {
				t.Fatalf("unexpected hint %q", hint)
			}
		}
	}
}

func TestToolCheckpointAppearsOnlyOnNextModelRequest(t *testing.T) {
	p, h := newToolLoopPlugin(t, 50)
	p.cfg.RepeatSteps = 2
	h.mu.Lock()
	h.reply = func(step int) json.RawMessage {
		if step <= 3 {
			return json.RawMessage(`{"model":"model-a","messages":[{"role":"assistant","tool_calls":[{"id":"x","function_call":{"name":"file_glob","arguments":{}}}]}]}`)
		}
		return json.RawMessage(`{"model":"model-a","messages":[{"role":"assistant","text":"done"}]}`)
	}
	h.mu.Unlock()
	_, err := p.turn(t.Context(), &pluginsdk.Request{ID: "tools"}, &fromWebUI{UserInput: "go", Model: "model-a"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if strings.Contains(string(h.llmRequest(i)), "2 consecutive steps") != (i == 2) {
			t.Fatalf("unexpected checkpoint on request %d", i+1)
		}
	}
	if h.hasAppend("2 consecutive steps") || h.count("llm.stream") != 4 {
		t.Fatal("reminder affected history or execution")
	}
}
