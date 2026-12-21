package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func (*plugin) handleInfo(context.Context, *pluginsdk.Request) (json.RawMessage, error) {
	params := json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"Symbol name, qualified name, package, relative file path, or a node ID from an earlier result."},"refresh":{"type":"boolean","description":"Rescan after changes. Does not rebuild a CodeGraph index."}},"required":["query"],"additionalProperties":false}`)
	type definition struct {
		Name        string          `json:"name"`
		Method      string          `json:"method"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	}
	return json.Marshal(map[string]any{"capability": capability, "tools": []definition{
		{"code_explore", "explore", "Find project definitions, signatures and direct dependencies. Open relevant line ranges with file_read before editing.", params},
		{"code_impact", "impact", "Find direct callers, dependents and references of a project node. Static results may omit dynamic calls.", params},
	}})
}

type toolResult struct {
	Content   string         `json:"content"`
	IsError   bool           `json:"is_error"`
	Truncated bool           `json:"truncated"`
	Meta      map[string]any `json:"meta,omitempty"`
}

func (p *plugin) handleQuery(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var in struct {
		location
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := pluginsdk.Decode(req, &in); err != nil {
		return nil, bad(err.Error())
	}
	var args struct {
		Query   string `json:"query"`
		Refresh bool   `json:"refresh"`
	}
	decoder := json.NewDecoder(bytes.NewReader(in.Arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return nil, bad(err.Error())
	}
	if strings.TrimSpace(args.Query) == "" || len(args.Query) > 512 {
		return nil, bad("query must be 1–512 bytes")
	}
	if in.Workspace == "" && in.SessionID == "" {
		return nil, bad("tool requires workspace or session_id")
	}
	root, err := p.workspace(ctx, req.ContextID, in.location)
	if err != nil {
		return nil, err
	}
	pr, err := p.load(ctx, root, args.Refresh)
	if err != nil {
		return json.Marshal(toolResult{Content: err.Error(), IsError: true})
	}
	return json.Marshal(pr.query(args.Query, req.Method == "impact"))
}

func (pr *project) query(q string, impact bool) toolResult {
	result := toolResult{Meta: map[string]any{"revision": pr.Revision, "created": pr.Created}}
	var out strings.Builder
	fmt.Fprintf(&out, "%s static snapshot. route? = inferred SDK route; graph may be incomplete.\n", pr.Backend)
	if len(pr.Warnings) > 0 {
		fmt.Fprintf(&out, "Warning: %s\n", clip(pr.Warnings[0], 200))
	}
	q = strings.TrimSpace(q)
	if sites := pr.graph.routes[q]; len(sites) > 0 && pr.graph.byID[q] == nil {
		fmt.Fprintf(&out, "route? %s (execution order unknown)\n", q)
		for i, site := range sites {
			if i >= 16 || out.Len() > 6000 {
				result.Truncated = true
				break
			}
			if n := pr.graph.byID[site.id]; n != nil {
				fmt.Fprintf(&out, "%s %s [%s]\n", site.kind, n.id, n.location())
			}
		}
		result.Content = clip(out.String(), 6000)
		result.Truncated = result.Truncated || result.Content != out.String()
		return result
	}
	hits := pr.graph.match(q)
	if len(hits) == 0 {
		out.WriteString("No match. Try a symbol or relative path, or search the current source with file_grep.")
	}
	if len(hits) > 6 {
		hits = hits[:6]
		result.Truncated = true
	}
	for _, n := range hits {
		fmt.Fprintf(&out, "\n%s %s [%s]\n", n.kind, n.id, n.location())
		if n.sym != nil {
			out.WriteString(clip(n.sym.Sig, 350) + "\n")
			if n.sym.Doc != "" {
				out.WriteString(clip(n.sym.Doc, 160) + "\n")
			}
		}
		list := func(label string, items []string, max int) {
			if len(items) == 0 {
				return
			}
			if len(items) > max {
				items = items[:max]
				result.Truncated = true
			}
			fmt.Fprintf(&out, "%s: %s\n", label, strings.Join(items, "; "))
		}
		if impact {
			list("Direct upstream", n.incoming, 16)
			if len(n.incoming) == 0 {
				out.WriteString("No direct upstream found in this snapshot.\n")
			}
		} else {
			list("Members", n.members, 10)
			list("Downstream", n.outgoing, 8)
			list("Upstream", n.incoming, 4)
		}
		if out.Len() > 12000 {
			result.Truncated = true
			break
		}
	}
	result.Content = clip(out.String(), 6000)
	if result.Content != out.String() {
		result.Truncated = true
	}
	return result
}
