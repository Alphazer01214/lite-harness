package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func codeFixture(t *testing.T) (editor, toolCatalog, sessionInfo, streamPayloadSession) {
	t.Helper()
	assistant := func(seq int, name string) sessionFact {
		return sessionFact{Seq: seq, Type: "message", Role: "assistant", ToolCalls: []pluginsdk.ToolCall{{
			ID: "same", FunctionCall: pluginsdk.FunctionCall{Name: name, Arguments: json.RawMessage(`{"content":"SECRET edit"}`)},
		}}}
	}
	result := func(seq int, meta any) sessionFact {
		raw, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		return sessionFact{Seq: seq, Type: "message", Role: "tool", ToolCallID: "same", TextContent: "SECRET source", Meta: raw}
	}
	d := newEditorFixture(t,
		sessionFact{Seq: 1, Type: "message", Role: "user", TextContent: "Check llm.stream and callLLM. SECRET prose", Meta: json.RawMessage(`{"turn_id":"t"}`)},
		assistant(2, "file_read"),
		result(3, map[string]any{"path": "api.go", "line_start": 2, "line_end": 7, "range_sha256": hashText("old")}),
		assistant(4, "file_edit"),
		result(5, map[string]any{"path": "api.go", "sha256": hashText("new")}),
	)
	tools := newToolCatalog(1, []pluginsdk.Tool{{Name: "file_read"}, {Name: "file_edit"}, {Name: "code_explore"}, {Name: "code_impact"}})
	return d, tools, sessionInfo{SessionID: "s", HistoryID: "h", Workspace: "/project"}, streamPayloadSession{TurnID: "t", Budget: &streamBudget{Step: 3, MaxSteps: 8}}
}

func TestCodeTargets(t *testing.T) {
	if got := codeTargets("Look up Score(), api#Run, .#main, code-context.advise and plugins/agent/main.go."); !slices.Equal(got, []string{"Score", "api#Run", ".#main", "code-context.advise", "plugins/agent/main.go"}) {
		t.Fatal(got)
	}
	if got := codeTargets("Contact demo@example.org for the non-code request."); len(got) > 0 {
		t.Fatal(got)
	}
}

func TestAdviceEvidenceIsTurnAndStepScoped(t *testing.T) {
	d, tools, info, meta := codeFixture(t)
	get := func() codeRequest { return codeEvidence(info, meta, d.contextOverrides, d.facts, d.tools(tools)) }
	req := get()
	if len(req.Observations) != 2 || req.Observations[0].Operation != "read" || req.Observations[1].Operation != "edit" ||
		req.Observations[0].SHA256 != hashText("old") || req.Observations[1].SHA256 != hashText("new") ||
		req.RemainingSteps != 5 || !slices.Equal(req.Targets, []string{"llm.stream", "callLLM"}) {
		t.Fatal(req)
	}
	raw, _ := json.Marshal(req)
	if strings.Contains(string(raw), "SECRET") {
		t.Fatal("raw messages or tool arguments escaped")
	}
	d.Items["m:3"] = messageEdit{HideResult: true}
	d.Items["m:5"] = messageEdit{Excluded: true}
	if len(get().Observations) != 0 {
		t.Fatal("hidden or excluded evidence")
	}
	delete(d.Items, "m:3")
	delete(d.Items, "m:5")
	edit := "manual"
	d.Items["m:3"] = messageEdit{Text: &edit}
	d.Items["m:4"] = messageEdit{Text: &edit}
	if len(get().Observations) != 0 {
		t.Fatal("edited result or assistant")
	}
	clear(d.Items)
	d.facts[2].Meta = json.RawMessage(`{"path":"api.go","is_error":true,"range_sha256":"` + hashText("bad") + `","line_start":1,"line_end":2}`)
	d.facts[4].Meta = json.RawMessage(`{"path":"api.go","truncated":true,"sha256":"` + hashText("bad") + `"}`)
	if len(get().Observations) != 0 {
		t.Fatal("failed or truncated evidence")
	}
	d.facts = append(d.facts, sessionFact{Type: "message", Role: "user", TextContent: "just chat", Seq: 6})
	if n := get(); len(n.Targets)+len(n.Observations) != 0 {
		t.Fatal("prior turn leaked")
	}
	d.Items["m:6"] = messageEdit{Excluded: true}
	if get().UserSeq != 0 {
		t.Fatal("excluded turn extended earlier evidence")
	}
}

func TestAdviceBudgetAndDedup(t *testing.T) {
	d, tools, info, meta := codeFixture(t)
	req := codeEvidence(info, meta, d.contextOverrides, d.facts, tools)
	req.Budget = 160
	scope := adviceScope{session: "s", history: "h", turn: "t", userSeq: 1}
	out := codeReply{Ready: true, Revision: hashText("rev"), Items: []codeItem{
		{Kind: "declaration_changed", Path: "api.go", Symbol: ".#Run", Start: 2, End: 7, Tokens: 64, SourceSeq: 3, SHA256: hashText("new")},
		{Kind: "caller", Path: "app.go", Symbol: ".#Caller", Start: 3, End: 6, Tokens: 18, SourceSeq: 3, SHA256: hashText("app")},
	}}
	p := new(plugin)
	selectNow := func(impact bool) adviceSelection { return selectAdvice(scope, req, out, p.sentAdvice(scope), impact) }
	check := func(s string, n int) {
		t.Helper()
		r := selectNow(true)
		if len(r.keys) != n || !strings.Contains(r.text, s) || estimateMessagesTokens(r.appendTo(nil)) > req.Budget {
			t.Fatalf("%d %q: %+v", n, s, r)
		}
	}
	check("Caller", 2)
	one := selectNow(false)
	if strings.Contains(one.text, "Caller") || len(one.keys) != 1 {
		t.Fatal("impact disabled")
	}
	req.Budget = estimateMessagesTokens(one.appendTo(nil))
	check("outdated", 1)
	req.Budget = 23
	check("Read #3 outdated.", 1)
	req.Budget = 0
	check("", 0)
	req.Budget = 160
	p.markAdviceSent(selectNow(true))
	check("", 0)
	scope.session = "other"
	check("Caller", 2)
	scope.session = "s"
	scope.history = "rewound"
	check("Caller", 2)
	scope.history = "h"
	scope.turn = "new"
	check("Caller", 2)
	scope.turn = "t"
	out.Items[0].SHA256 = hashText("changed twice")
	check("outdated", 1)
	out.Items[0].Path = "../private.go"
	check("", 0)
	out.Items[0].Path = "api.go"
	out.Items[0].SourceSeq = 100
	check("", 0)
}

type fakeAdvice func(context.Context, string, string, string, json.RawMessage) (json.RawMessage, error)

func (f fakeAdvice) CallInContext(ctx context.Context, ec, cap, method string, payload json.RawMessage) (json.RawMessage, error) {
	return f(ctx, ec, cap, method, payload)
}

func TestAdviceFailureDoesNotCancelParent(t *testing.T) {
	for _, failure := range []string{"missing", "down", "timeout", "bad_json", "unready", "oversize"} {
		t.Run(failure, func(t *testing.T) {
			parent := t.Context()
			calls := 0
			client := fakeAdvice(func(ctx context.Context, ec, cap, method string, raw json.RawMessage) (json.RawMessage, error) {
				calls++
				if ec != "private-context" || cap != "code-context" || method != "advise" {
					t.Fatal(ec, cap, method)
				}
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) > codeTimeout {
					t.Fatal("missing short advice deadline")
				}
				switch failure {
				case "timeout":
					<-ctx.Done()
					return nil, ctx.Err()
				case "missing":
					return nil, pluginsdk.ErrCode(pluginsdk.CodeMethodNotFound, "unsupported")
				case "down":
					return nil, errors.New("plugin down")
				case "bad_json":
					return json.RawMessage("{"), nil
				case "unready":
					return json.RawMessage(`{"ready":false,"items":[{}]}`), nil
				default:
					return json.RawMessage(strings.Repeat(" ", 33<<10)), nil
				}
			})
			r := fetchAdvice(parent, client, "private-context", codeRequest{SessionID: "s"})
			if calls != 1 || parent.Err() != nil || r.Ready || len(r.Items) != 0 {
				t.Fatalf("unexpected failure propagation: %+v", r)
			}
			ctx, cancel := context.WithCancel(parent)
			cancel()
			fetchAdvice(ctx, client, "private-context", codeRequest{})
			if calls != 1 || ctx.Err() != context.Canceled {
				t.Fatal("ignored cancellation")
			}
		})
	}
}

func TestAdviceIneligibleInputsNeverCallProvider(t *testing.T) {
	for _, scenario := range []string{"unknown-window", "over-budget", "final", "disabled", "tools", "non-code", "covered"} {
		t.Run(scenario, func(t *testing.T) {
			d, tools, info, meta := codeFixture(t)
			window := 10000
			switch scenario {
			case "unknown-window":
				window = 0
			case "over-budget":
				d.facts = append(d.facts, sessionFact{Seq: 6, Type: factTypeUsage, Meta: json.RawMessage(`{"prompt_tokens":8000}`)})
			case "final":
				meta.Budget.Step = meta.Budget.MaxSteps
			case "disabled":
				if err := d.operate([]contextOperation{{Op: "exclude", Key: codeAdviceKey, Value: true}}); err != nil {
					t.Fatal(err)
				}
			case "tools":
				d.DisabledTools = []string{"code_explore"}
			case "non-code":
				d.facts = []sessionFact{{Seq: 10, Type: "message", Role: "user", TextContent: "Tell me a story."}}
			case "covered":
				d.facts = append(d.facts, sessionFact{Seq: 6, Type: factTypeContextCompaction, Meta: json.RawMessage(`{"covered_to_seq":5}`)})
			}
			_, messages := d.messages(d.facts, 4)
			p := &plugin{sdk: pluginsdk.NewPlugin("test")}
			got := p.codeAdvice(t.Context(), "", info, d.contextOverrides, d.facts, messages, d.tools(tools), window, meta)
			if got.text != "" || len(got.appendTo(messages)) != len(messages) {
				t.Fatal("unexpected hint")
			}
		})
	}
}
