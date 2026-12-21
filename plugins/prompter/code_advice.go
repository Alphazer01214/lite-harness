package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const (
	codeTimeout     = 50 * time.Millisecond
	maxAdviceTokens = 160
)

type codeReply struct {
	Ready    bool       `json:"ready"`
	Revision string     `json:"revision"`
	Items    []codeItem `json:"items"`
}

type codeItem struct {
	Kind      string `json:"kind"`
	SourceSeq int    `json:"source_seq"`
	Path      string `json:"path"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Symbol    string `json:"symbol"`
	Tokens    int    `json:"estimated_read_tokens"`
	SHA256    string `json:"sha256"`
}

type adviceScope struct {
	session, history, turn string
	userSeq, edit, compact int
}

type adviceTurn struct {
	scope adviceScope
	keys  []string
}

type adviceSelection struct {
	adviceTurn
	text string
}

func (a adviceSelection) appendTo(messages []pluginsdk.ChatMessage) []pluginsdk.ChatMessage {
	if a.text == "" {
		return messages
	}
	return append(messages, pluginsdk.ChatMessage{Role: pluginsdk.RoleUser, Text: a.text})
}

// Keep fingerprints, never advisory text or source. Preview is read-only.
// The actual handoff is the only point at which a hint counts as sent.
func (p *plugin) sentAdvice(scope adviceScope) []string {
	p.contextMu.Lock()
	defer p.contextMu.Unlock()
	for _, entry := range p.adviceSent {
		if entry.scope == scope {
			return slices.Clone(entry.keys)
		}
	}
	return nil
}

func (p *plugin) markAdviceSent(a adviceSelection) {
	if len(a.keys) == 0 {
		return
	}
	p.contextMu.Lock()
	defer p.contextMu.Unlock()
	for i, entry := range p.adviceSent {
		if entry.scope != a.scope {
			continue
		}
		keys := append(entry.keys, a.keys...)
		p.adviceSent[i].keys = keys[max(0, len(keys)-64):]
		return
	}
	if len(p.adviceSent) >= maxCachedContexts {
		p.adviceSent = p.adviceSent[1:]
	}
	p.adviceSent = append(p.adviceSent, a.adviceTurn)
}

type sdkCaller interface {
	CallInContext(context.Context, string, string, string, json.RawMessage) (json.RawMessage, error)
}

// A failure of the optional provider must never become a failure of llm.stream.
// Parent cancellation is checked by the stream handler before Proceed.
func fetchAdvice(ctx context.Context, client sdkCaller, ec string, in codeRequest) codeReply {
	ctx, cancel := context.WithTimeout(ctx, codeTimeout)
	defer cancel()
	data, err := json.Marshal(in)
	if err != nil || ctx.Err() != nil {
		return codeReply{}
	}
	raw, err := client.CallInContext(ctx, ec, "code-context", "advise", data)
	var out codeReply
	if err != nil || ctx.Err() != nil || len(raw) > 32<<10 || json.Unmarshal(raw, &out) != nil ||
		!out.Ready || !validDigest(out.Revision) || len(out.Items) > 8 {
		return codeReply{}
	}
	return out
}

func (p *plugin) codeAdvice(ctx context.Context, ec string, info sessionInfo, o contextOverrides, facts []sessionFact, messages []pluginsdk.ChatMessage, tools toolCatalog, modelWindow int, meta streamPayloadSession) adviceSelection {
	if p.sdk == nil || ctx.Err() != nil || info.SessionID == "" || o.Items[codeAdviceKey].hidden() ||
		isFinalStep(meta.Budget) || !slices.Contains(tools.Names, "file_read") ||
		!slices.Contains(tools.Names, "code_explore") {
		return adviceSelection{}
	}
	cfg := p.currentConfig()
	window := compactWindow(cfg, modelWindow)
	if window <= 0 {
		return adviceSelection{}
	}
	in := codeEvidence(info, meta, o, facts, tools)
	if len(in.Targets) == 0 && len(in.Observations) == 0 {
		return adviceSelection{}
	}
	// Account for all existing hints and tools before admitting an optional one.
	space := compactThresholdTokens(cfg, window) - contextPressureTokens(facts, messages, tools)
	in.Budget = min(maxAdviceTokens, space)
	if in.Budget <= 0 {
		return adviceSelection{}
	}
	reply := fetchAdvice(ctx, p.sdk, ec, in)
	if len(reply.Items) == 0 {
		return adviceSelection{}
	}
	scope := adviceScope{in.SessionID, in.HistoryID, in.TurnID, in.UserSeq, editSeq(facts), latestCompactionSeq(facts)}
	return selectAdvice(scope, in, reply, p.sentAdvice(scope), slices.Contains(tools.Names, "code_impact"))
}

// The provider supplies data only. Use fixed instructions and check every
// reference against the exact evidence selected for this particular request.
func (item codeItem) line(in codeRequest) (string, bool) {
	if !codePath(item.Path) || item.Start < 1 || item.End < item.Start || item.End > 1<<20+1 ||
		item.Tokens < 0 || item.Tokens > 1<<20 || !validDigest(item.SHA256) ||
		len(item.Symbol) > 512 || strings.ContainsAny(item.Symbol, "<>\n\r\x00") {
		return "", false
	}
	at := fmt.Sprintf("%q:%d-%d", item.Path, item.Start, item.End)
	if item.Symbol != "" {
		_, name, ok := strings.Cut(item.Symbol, "#")
		if !ok || name == "" {
			return "", false
		}
		at += fmt.Sprintf(" %q", name)
	}
	if item.Tokens > 0 {
		at += fmt.Sprintf(" (~%d tokens)", item.Tokens)
	}
	switch item.Kind {
	case "location", "consume", "call", "register":
		if len(in.Targets) == 0 || item.SourceSeq != in.UserSeq || item.SourceSeq <= 0 {
			return "", false
		}
		return item.Kind + " " + at, true
	}
	for _, o := range in.Observations {
		if o.Seq != item.SourceSeq || o.Operation != "read" {
			continue
		}
		if item.Kind == "caller" {
			return fmt.Sprintf("Check direct caller of #%d: %s", o.Seq, at), true
		}
		if o.Path != item.Path || o.Start != item.Start || o.End != item.End {
			return "", false
		}
		switch item.Kind {
		case "stale_read":
			return fmt.Sprintf("Read #%d outdated: %s", o.Seq, at), true
		case "declaration_changed":
			return fmt.Sprintf("Read #%d outdated, declaration or route changed: %s", o.Seq, at), true
		case "repeat_read":
			return fmt.Sprintf("Reuse unchanged read #%d: %s", o.Seq, at), true
		}
	}
	return "", false
}

func selectAdvice(scope adviceScope, in codeRequest, reply codeReply, sent []string, impact bool) adviceSelection {
	out := adviceSelection{adviceTurn: adviceTurn{scope: scope}}
	const open = "<code_context>Static Go hints\n"
	const close = "</code_context>"
	var body string
	changes := make(map[int]bool)
	for _, item := range reply.Items {
		if item.Kind == "caller" && (!impact || !changes[item.SourceSeq]) {
			continue
		}
		line, ok := item.line(in)
		if !ok {
			return adviceSelection{}
		}
		key := hashText(fmt.Sprintf("%d:%s:%s", item.SourceSeq, item.SHA256, line))
		if slices.Contains(sent, key) || slices.Contains(out.keys, key) {
			continue
		}
		trial := open + body + line + "\n" + close
		if estimateMessageTokens(pluginsdk.ChatMessage{Text: trial}) > in.Budget {
			// An old read matters more than navigation. Preserve the source
			// reference even when the new location and cost won't fit.
			if item.Kind != "stale_read" && item.Kind != "declaration_changed" {
				continue
			}
			line = fmt.Sprintf("Read #%d outdated.", item.SourceSeq)
			trial = open + body + line + "\n" + close
			if estimateMessageTokens(pluginsdk.ChatMessage{Text: trial}) > in.Budget {
				break
			}
		}
		body += line + "\n"
		if item.Kind == "declaration_changed" {
			changes[item.SourceSeq] = true
		}
		out.text = trial
		out.keys = append(out.keys, key)
	}
	return out
}
