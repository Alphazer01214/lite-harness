package main

import (
	"slices"
	"strings"
)

// Retain just the changed declaration ranges and a few affected caller IDs.
// A renamed or removed declaration may have no incoming edges in the new graph.
type symbolChange struct {
	start, end int
	id         string
	callers    []string
}

func changedSymbols(old, current *project) map[string][]symbolChange {
	if old.Revision == current.Revision {
		return old.changes
	}
	out := map[string][]symbolChange{}
	for file, changes := range old.changes {
		if current.sources[file] != "" && old.sources[file] == current.sources[file] {
			out[file] = changes
		}
	}
	for _, n := range old.graph.nodes {
		if n.sym == nil || current.sources[n.path] == "" || old.sources[n.path] == current.sources[n.path] {
			continue
		}
		next := current.graph.byID[n.id]
		if next != nil && next.sym != nil && n.sym.Sig == next.sym.Sig && slices.Equal(n.sym.Routes, next.sym.Routes) {
			continue
		}
		c := symbolChange{start: n.sym.Line, end: n.sym.End, id: n.id}
		for _, decl := range []*node{n, next} {
			if decl == nil {
				continue
			}
			for _, edge := range decl.incoming {
				if len(c.callers) >= 3 {
					break
				}
				id, ok := strings.CutPrefix(edge, "call ")
				if !ok && strings.HasPrefix(edge, "route? ") {
					_, id, ok = strings.Cut(strings.TrimPrefix(edge, "route? "), " ")
				}
				if ok && !slices.Contains(c.callers, id) {
					c.callers = append(c.callers, id)
				}
			}
		}
		out[n.path] = append(out[n.path], c)
	}
	return out
}

func (a *advisor) observe(obs []observation) {
	// The newest covering read supersedes earlier evidence, even if another
	// model step reused the same tool call ID.
	writes := map[string]observation{}
	for _, o := range obs {
		if o.Operation != "read" {
			writes[o.Path] = o
		}
	}
	var stale, repeat []suggestion
	var callers []suggestion
	for i := len(obs) - 1; i >= 0; i-- {
		o := obs[i]
		if o.Operation != "read" {
			if writes[o.Path].Seq != o.Seq {
				continue
			}
			if a.pr.sources[o.Path] == "" {
				// A newly created source has no node. Do not open it from the
				// request. A fresh scanner will apply the normal exclusions.
				if o.Timestamp > a.pr.Created.UnixMilli() && !strings.HasSuffix(o.Path, "_test.go") {
					a.dirty = true
				}
			} else {
				a.source(o.Path)
			}
			continue
		}
		if o.SHA256 == "" {
			continue
		}
		covered := slices.ContainsFunc(obs[i+1:], func(r observation) bool {
			return r.Operation == "read" && r.Path == o.Path && r.Start <= o.Start && r.End >= o.End
		})
		if covered {
			continue
		}
		data := a.source(o.Path)
		if data == nil {
			continue
		}
		item := suggestion{SourceSeq: o.Seq, Path: o.Path, Start: o.Start, End: o.End}
		write := writes[o.Path]
		if goSourceID(readSpan(data, o.Start, o.End)) == o.SHA256 {
			if slices.ContainsFunc(obs[:i], func(r observation) bool {
				return r.Operation == "read" && r.Seq > write.Seq && r.Path == o.Path &&
					r.Start == o.Start && r.End == o.End && r.SHA256 == o.SHA256
			}) {
				item.Kind = "repeat_read"
				repeat = append(repeat, item)
			}
			continue
		}
		item.Kind = "stale_read"
		if write.Seq > o.Seq && write.SHA256 == a.pr.sources[o.Path] {
			for _, change := range a.pr.changes[o.Path] {
				if change.start > o.End || change.end < o.Start {
					continue
				}
				item.Kind, item.Symbol = "declaration_changed", change.id
				for _, id := range change.callers {
					callers = append(callers, suggestion{SourceSeq: o.Seq, Symbol: id})
				}
				break
			}
		}
		stale = append(stale, item)
	}
	for _, s := range stale {
		a.add(s)
	}
	for _, s := range callers {
		a.atNode("caller", s.SourceSeq, a.pr.graph.byID[s.Symbol], nil)
	}
	for _, s := range repeat {
		a.add(s)
	}
}
