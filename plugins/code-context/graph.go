package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type node struct {
	id, name, kind, path string
	sym                  *symbol
	members              []string
	incoming, outgoing   []string
}

type graph struct {
	byID  map[string]*node
	nodes []*node
}

func (g *graph) insert(n *node) {
	g.byID[n.id] = n
	g.nodes = append(g.nodes, n)
}

func buildGraph(s *snapshot) *graph {
	g := &graph{byID: map[string]*node{}}
	handlers := map[string][]string{}
	for _, p := range s.Packages {
		pn := &node{id: p.ID, name: p.Name, kind: "package", path: p.ID}
		g.insert(pn)
		for _, f := range p.Files {
			pn.members = append(pn.members, f.Name)
			fn := &node{id: f.ID, name: f.Name, kind: "file", path: f.ID}
			g.insert(fn)
			for i := range f.Symbols {
				v := &f.Symbols[i]
				name := v.Name
				if v.Recv != "" {
					name = v.Recv + "." + name
				}
				fn.members = append(fn.members, name)
				g.insert(&node{id: v.ID, name: name, kind: v.Kind, path: f.ID, sym: v, members: v.Fields})
				for _, route := range v.Routes {
					if route.Kind != "call" && route.Handler != "" {
						handlers[route.Key] = append(handlers[route.Key], route.Handler)
					}
				}
			}
		}
	}
	// Keep the direction from the caller to the callee at each level. An
	// unresolved reference must never turn into a fabricated graph node.
	edge := func(from, to, reason string) {
		a, b := g.byID[from], g.byID[to]
		if a == nil || b == nil || a == b {
			return
		}
		a.outgoing = append(a.outgoing, reason+" "+b.id)
		b.incoming = append(b.incoming, reason+" "+a.id)
	}
	owner := map[string]string{}
	for _, p := range s.Packages {
		for _, f := range p.Files {
			owner[f.ID] = p.ID
		}
	}
	for _, p := range s.Packages {
		for _, f := range p.Files {
			for _, id := range f.Imports {
				edge(p.ID, id, "import")
			}
			for _, v := range f.Symbols {
				connect := func(id, reason string) {
					if target := g.byID[id]; target != nil {
						edge(v.ID, id, reason)
						edge(f.ID, target.path, reason)
						edge(p.ID, owner[target.path], reason)
					}
				}
				if recv := g.byID[v.ReceiverID]; recv != nil {
					edge(recv.id, v.ID, "method")
					edge(recv.path, f.ID, "method")
				}
				for _, id := range v.Calls {
					connect(id, "call")
				}
				for _, id := range v.Refs {
					connect(id, "ref")
				}
				for _, r := range v.Routes {
					if r.Kind != "call" {
						continue
					}
					for _, id := range handlers[r.Key] {
						connect(id, "route? "+r.Key)
					}
				}
			}
		}
	}
	for _, n := range g.nodes {
		slices.Sort(n.incoming)
		n.incoming = slices.Compact(n.incoming)
		slices.Sort(n.outgoing)
		n.outgoing = slices.Compact(n.outgoing)
	}
	return g
}

func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	r := []rune(text)
	if len(r) <= limit {
		return text
	}
	return string(r[:limit]) + "…"
}

func (n *node) location() string {
	if n.sym == nil {
		return n.path
	}
	return fmt.Sprintf("%s:%d-%d", n.path, n.sym.Line, n.sym.End)
}

func (g *graph) match(q string) []*node {
	q = strings.ReplaceAll(strings.TrimSpace(q), `\`, "/")
	if n := g.byID[q]; n != nil {
		return []*node{n}
	}
	q = strings.ToLower(q)
	words := strings.Fields(q)
	type hit struct {
		n     *node
		score int
	}
	var matches []hit
	for _, n := range g.nodes {
		name := strings.ToLower(n.name)
		text := name + " " + strings.ToLower(n.id+" "+n.path)
		if n.sym != nil {
			for _, r := range n.sym.Routes {
				text += " " + strings.ToLower(r.Key)
			}
		}
		score := 0
		switch {
		case name == q || strings.ToLower(n.id) == q:
			score = 100
		case n.sym != nil && strings.ToLower(n.sym.Name) == q:
			score = 90
		case strings.Contains(name, q):
			score = 60
		default:
			score = 30
			for _, word := range words {
				if !strings.Contains(text, word) {
					score = 0
					break
				}
			}
		}
		if score > 0 {
			matches = append(matches, hit{n, score})
		}
	}
	slices.SortFunc(matches, func(a, b hit) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return cmp.Compare(a.n.id, b.n.id)
	})
	result := make([]*node, 0, len(matches))
	for _, h := range matches {
		result = append(result, h.n)
	}
	return result
}
