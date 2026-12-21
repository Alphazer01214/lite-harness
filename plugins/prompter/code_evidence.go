package main

import (
	"encoding/json"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const codeAdviceKey = "code_advice"

// These are the consumer's wire fields, not imports from an optional plugin.
// Never pass user messages, tool bodies, commands or an edit's old/new text.
type codeRequest struct {
	SessionID      string            `json:"session_id"`
	Workspace      string            `json:"workspace"`
	HistoryID      string            `json:"history_id"`
	TurnID         string            `json:"turn_id"`
	Step           int               `json:"step,omitempty"`
	RemainingSteps int               `json:"remaining_steps,omitempty"`
	Budget         int               `json:"budget_tokens"`
	UserSeq        int               `json:"user_seq"`
	Targets        []string          `json:"targets,omitempty"`
	Observations   []codeObservation `json:"observations,omitempty"`
}

type codeObservation struct {
	Seq       int    `json:"seq"`
	Operation string `json:"operation"`
	Path      string `json:"path"`
	Start     int    `json:"start,omitempty"`
	End       int    `json:"end,omitempty"`
	SHA256    string `json:"sha256"`
	Timestamp int64  `json:"timestamp,omitempty"`
}

func validDigest(v string) bool {
	return len(v) == 64 && strings.Trim(v, "0123456789abcdef") == ""
}

func codePath(path string) bool {
	if len(path) > 512 || !fs.ValidPath(path) || !filepath.IsLocal(path) ||
		strings.ContainsAny(path, "\\:\x00\r\n<>") || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

var codeWords = regexp.MustCompile(`(?:\.#|[a-zA-Z_])[a-zA-Z0-9_./#-]*`)
var mixedCase = regexp.MustCompile(`[a-z][A-Z]`)

// Send only explicit identifiers, Go paths and route keys. An arbitrary word
// in a natural-language request shouldn't trigger workspace indexing.
func codeTargets(text string) []string {
	var targets []string
	for _, pos := range codeWords.FindAllStringIndex(text[:min(len(text), 8192)], 256) {
		s := strings.TrimRight(text[pos[0]:pos[1]], ".")
		if len(s) > 256 || len(s) < 2 || pos[0] > 0 && text[pos[0]-1] == '@' {
			continue
		}
		quoted := pos[0] > 0 && text[pos[0]-1] == '\x60' && pos[1] < len(text) && text[pos[1]] == '\x60'
		if strings.HasSuffix(s, ".go") {
			if !codePath(s) {
				continue
			}
		} else if dir, name, id := strings.Cut(s, "#"); id {
			if !fs.ValidPath(dir) || name == "" || strings.ContainsAny(name, "#/-") {
				continue
			}
		} else if strings.Contains(s, "/") || strings.Contains(s, "-") && !strings.Contains(s, ".") {
			continue
		} else if !quoted && !mixedCase.MatchString(s) && !strings.Contains(s, ".") && (pos[1] >= len(text) || text[pos[1]] != '(') {
			continue
		}
		if !slices.Contains(targets, s) {
			targets = append(targets, s)
		}
		if len(targets) == 6 {
			break
		}
	}
	return targets
}

func fileObservation(f sessionFact, tool string) (codeObservation, bool) {
	var m struct {
		Path      string `json:"path"`
		Start     int    `json:"line_start"`
		End       int    `json:"line_end"`
		Range     string `json:"range_sha256"`
		Digest    string `json:"sha256"`
		IsError   bool   `json:"is_error"`
		Truncated bool   `json:"truncated"`
	}
	if json.Unmarshal(f.Meta, &m) != nil || m.IsError || m.Truncated || len(f.Files) != 0 {
		return codeObservation{}, false
	}
	path := filepath.ToSlash(filepath.Clean(strings.TrimSpace(m.Path)))
	o := codeObservation{Seq: f.Seq, Operation: strings.TrimPrefix(tool, "file_"), Path: path, SHA256: m.Digest, Timestamp: f.Timestamp}
	if tool == "file_read" {
		if m.Start < 1 || m.End < m.Start || m.End > 1<<20+1 {
			return codeObservation{}, false
		}
		o.Start, o.End, o.SHA256 = m.Start, m.End, m.Range
	}
	return o, codePath(o.Path) && validDigest(o.SHA256)
}

func codeEvidence(info sessionInfo, meta streamPayloadSession, o contextOverrides, facts []sessionFact, tools toolCatalog) codeRequest {
	// Establish the turn boundary from immutable history, before overrides.
	// Project the current turn in sequence order, never across a hidden user turn.
	var user sessionFact
	for i := len(facts) - 1; i >= 0; i-- {
		if facts[i].Type == factTypeMessage && facts[i].Role == pluginsdk.RoleUser {
			user = facts[i]
			break
		}
	}
	edit := o.Items[sourceKey(user)]
	if user.Seq <= compactionCoveredTo(facts) || edit.hidden() || edit.changed() {
		return codeRequest{}
	}
	var origin struct {
		TurnID string `json:"turn_id"`
	}
	_ = json.Unmarshal(user.Meta, &origin)
	if origin.TurnID != "" && meta.TurnID != "" && origin.TurnID != meta.TurnID {
		return codeRequest{}
	}
	in := codeRequest{SessionID: info.SessionID, Workspace: info.Workspace, HistoryID: info.HistoryID, TurnID: meta.TurnID, UserSeq: user.Seq}
	if in.TurnID == "" {
		in.TurnID = origin.TurnID
	}
	if b := meta.Budget; b != nil {
		in.Step = b.Step
		in.RemainingSteps = max(0, b.MaxSteps-b.Step)
	}
	in.Targets = codeTargets(user.TextContent)
	_, recent := o.visible(currentTurnFacts(facts))
	calls := map[string]string{}
	for _, f := range recent {
		if f.Type != factTypeMessage || f.Seq <= user.Seq {
			continue
		}
		if f.Role == pluginsdk.RoleAssistant {
			clear(calls)
			if o.Items[sourceKey(f)].changed() {
				continue
			}
			for _, call := range f.ToolCalls {
				name := call.FunctionCall.Name
				switch name {
				case "file_read", "file_write", "file_edit":
					if call.ID != "" && slices.Contains(tools.Names, name) {
						calls[call.ID] = name
					}
				}
			}
			continue
		}
		if f.Role != pluginsdk.RoleTool {
			continue
		}
		name := calls[f.ToolCallID]
		delete(calls, f.ToolCallID)
		if name == "" || o.Items[sourceKey(f)].changed() {
			continue
		}
		if obs, ok := fileObservation(f, name); ok {
			in.Observations = append(in.Observations, obs)
		}
	}
	if len(in.Observations) > 16 {
		in.Observations = in.Observations[len(in.Observations)-16:]
	}
	return in
}
