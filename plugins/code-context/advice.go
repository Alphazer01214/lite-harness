package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// Advice is a bounded, read-only projection of an existing Go index. Session
// evidence travels with each request and is never kept in the shared graph.
type adviceRequest struct {
	location
	TurnID         string        `json:"turn_id"`
	Step           int           `json:"step"`
	RemainingSteps int           `json:"remaining_steps"`
	Budget         int           `json:"budget_tokens"`
	UserSeq        int           `json:"user_seq"`
	Targets        []string      `json:"targets"`
	Observations   []observation `json:"observations"`
}

type observation struct {
	Seq       int    `json:"seq"`
	Operation string `json:"operation"`
	Path      string `json:"path"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	SHA256    string `json:"sha256"` // exact returned bytes for reads, whole file for writes
	Timestamp int64  `json:"timestamp,omitempty"`
}

type suggestion struct {
	Kind      string `json:"kind"`
	SourceSeq int    `json:"source_seq"`
	Path      string `json:"path"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Symbol    string `json:"symbol,omitempty"`
	Tokens    int    `json:"estimated_read_tokens,omitempty"`
	SHA256    string `json:"sha256"`
}

type adviceResponse struct {
	Ready    bool         `json:"ready"`
	Revision string       `json:"revision,omitempty"`
	Items    []suggestion `json:"items"`
}

func (p *plugin) handleAdvise(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var in adviceRequest
	if len(req.Payload) > 32<<10 || pluginsdk.Decode(req, &in) != nil || in.SessionID == "" ||
		in.Budget < 0 || in.UserSeq < 0 || len(in.Observations) > 16 || len(in.Targets) > 6 {
		return nil, bad("invalid code advice request")
	}
	for _, target := range in.Targets {
		if target == "" || len(target) > 256 {
			return nil, bad("invalid code target")
		}
	}
	last := 0
	for _, o := range in.Observations {
		if o.Seq <= last || !validGoPath(o.Path) ||
			(o.Operation != "read" && o.Operation != "write" && o.Operation != "edit") ||
			(o.Operation == "read" && (o.Start < 1 || o.End < o.Start || o.End > maxGoFileSize+1)) ||
			(o.SHA256 != "" && (len(o.SHA256) != 64 || strings.Trim(o.SHA256, "0123456789abcdef") != "")) {
			return nil, bad("invalid code observation")
		}
		last = o.Seq
	}
	root, err := p.workspace(ctx, req.ContextID, in.location)
	if err != nil {
		return nil, err
	}
	out := adviceResponse{Items: []suggestion{}}
	if in.Budget == 0 || (len(in.Observations) == 0 && len(in.Targets) == 0) || p.usesCGR(root) {
		return json.Marshal(out)
	}
	pr := p.cached(root)
	if pr == nil || pr.Backend != "go" || time.Since(pr.Created) >= snapshotTTL {
		p.warmGo(root)
		return json.Marshal(out)
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	a := advisor{pr: pr, root: r, ctx: ctx, files: map[string][]byte{}}
	a.observe(in.Observations)
	for _, q := range in.Targets {
		if a.dirty || ctx.Err() != nil || len(a.items) >= 8 {
			break
		}
		a.locate(q, in.UserSeq, in.Observations)
	}
	if a.dirty {
		pr.dirty.Store(true)
		p.warmGo(root)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !pr.dirty.Load() {
		out.Ready, out.Revision = true, pr.Revision
		out.Items = append(out.Items, a.items...)
	}
	return json.Marshal(out)
}

func validGoPath(path string) bool {
	return len(path) <= 512 && fs.ValidPath(path) && filepath.IsLocal(path) &&
		!strings.ContainsAny(path, "\\:\x00\r\n") && strings.HasSuffix(path, ".go") && !skipDir(path)
}

type advisor struct {
	pr    *project
	root  *os.Root
	ctx   context.Context
	files map[string][]byte
	dirty bool
	items []suggestion
}

// Verify only a few indexed files. Never follow an observation to an arbitrary
// path or expose source text in the response. A write can precede TTL expiry.
func (a *advisor) source(path string) []byte {
	if data, ok := a.files[path]; ok {
		return data
	}
	if a.dirty || a.ctx.Err() != nil || len(a.files) >= 6 || !validGoPath(path) || a.pr.sources[path] == "" {
		return nil
	}
	a.files[path] = nil
	fi, err := a.root.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxGoFileSize {
		a.dirty = true
		return nil
	}
	f, err := a.root.Open(path)
	if err != nil {
		a.dirty = true
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxGoFileSize+1))
	if err != nil || len(data) > maxGoFileSize || goSourceID(data) != a.pr.sources[path] {
		a.dirty = true
		return nil
	}
	a.files[path] = data
	return data
}

// Match file_read's inclusive physical lines, retaining CRLF and the final newline.
func readSpan(data []byte, start, end int) []byte {
	for line := 1; line < start; line++ {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			return nil
		}
		data = data[i+1:]
	}
	n := 0
	for line := start; line <= end; line++ {
		i := bytes.IndexByte(data[n:], '\n')
		if i < 0 {
			return data
		}
		n += i + 1
	}
	return data[:n]
}

func (a *advisor) add(item suggestion) {
	if len(a.items) >= 8 || a.ctx.Err() != nil {
		return
	}
	data := a.source(item.Path)
	if data == nil {
		return
	}
	item.SHA256 = a.pr.sources[item.Path]
	span := readSpan(data, item.Start, item.End)
	ascii, other := 0, 0
	for _, r := range string(span) {
		if r < utf8.RuneSelf {
			ascii++
		} else {
			other++
		}
	}
	item.Tokens = (ascii+3)/4 + other
	if !slices.Contains(a.items, item) {
		a.items = append(a.items, item)
	}
}

func (a *advisor) atNode(kind string, seq int, n *node, obs []observation) {
	if n == nil || n.sym == nil || len(a.items) >= 8 {
		return
	}
	for _, o := range obs {
		if o.Operation == "read" && o.Path == n.path && o.Start <= n.sym.Line && o.End >= n.sym.End {
			return
		}
	}
	a.add(suggestion{Kind: kind, SourceSeq: seq, Symbol: n.id, Path: n.path, Start: n.sym.Line, End: n.sym.End})
}

func (a *advisor) locate(q string, seq int, obs []observation) {
	g := a.pr.graph
	if sites := g.routes[q]; len(sites) > 0 {
		for _, s := range sites {
			a.atNode(s.kind, seq, g.byID[s.id], obs)
			if len(a.items) >= 8 || a.ctx.Err() != nil {
				break
			}
		}
		return
	}
	n := g.byID[q]
	if n != nil && n.kind == "file" {
		for _, o := range obs {
			if o.Path == q && o.Operation == "read" {
				return
			}
		}
		if data := a.source(q); len(data) > 0 {
			end := bytes.Count(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) + 1
			a.add(suggestion{Kind: "location", SourceSeq: seq, Path: q, Start: 1, End: end})
		}
		return
	}
	if n == nil {
		// Avoid automatically pointing the model at an ambiguous same-name declaration.
		for _, candidate := range g.nodes {
			if candidate.sym != nil && (candidate.name == q || candidate.sym.Name == q) {
				if n != nil {
					return
				}
				n = candidate
			}
		}
	}
	a.atNode("location", seq, n, obs)
}
