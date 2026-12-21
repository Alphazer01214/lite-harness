package main

import (
	"go/ast"
	"go/constant"
	"go/printer"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strconv"
	"strings"
)

func (g *goIndex) declare(p *goPackage) {
	out := pkg{ID: p.dir, Name: path.Base(p.dir), GoName: p.files[0].Name.Name}
	if p.dir == "." {
		out.Name = out.GoName
	}
	for _, tree := range p.files {
		src := g.fset.File(tree.Pos())
		f := file{ID: src.Name(), Name: path.Base(src.Name()), Language: "go", Lines: src.LineCount(), Imports: []string{}, External: []string{}, Symbols: []symbol{}}
		for _, i := range tree.Imports {
			name, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				continue
			}
			if local := g.local[name]; local != nil {
				f.Imports = addUnique(f.Imports, local.dir)
			} else {
				f.External = addUnique(f.External, name)
			}
		}
		for _, node := range tree.Decls {
			switch d := node.(type) {
			case *ast.FuncDecl:
				if d.Name.Name == "_" {
					continue
				}
				header := *d
				header.Doc, header.Body = nil, nil
				s := symbol{Name: d.Name.Name, Kind: "func", Sig: formatGo(&header)}
				if d.Recv != nil && len(d.Recv.List) > 0 {
					s.Kind = "method"
					if id, ok := baseGoExpr(d.Recv.List[0].Type).(*ast.Ident); ok {
						s.Recv = id.Name
					}
				}
				g.add(&f, d, d.Name, d.Doc, s)
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					t, ok := spec.(*ast.TypeSpec)
					if !ok || t.Name.Name == "_" {
						continue
					}
					g.addType(&f, t, d.Doc)
				}
			}
		}
		out.Files = append(out.Files, f)
		out.Lines += f.Lines
	}
	g.result.Packages = append(g.result.Packages, out)
}

func (g *goIndex) addType(f *file, t *ast.TypeSpec, doc *ast.CommentGroup) {
	if t.Doc != nil {
		doc = t.Doc
	}
	s := symbol{Name: t.Name.Name, Kind: "type"}
	var members *ast.FieldList
	switch x := t.Type.(type) {
	case *ast.StructType:
		s.Kind, members = "struct", x.Fields
	case *ast.InterfaceType:
		s.Kind, members = "interface", x.Methods
	}
	header := *t
	header.Doc, header.Comment = nil, nil
	if members != nil {
		header.Type = ast.NewIdent(s.Kind)
		for _, m := range members.List {
			var names []string
			for _, n := range m.Names {
				names = append(names, n.Name)
			}
			text := formatGo(m.Type)
			if s.Kind == "interface" && len(names) > 0 {
				text = names[0] + strings.TrimPrefix(text, "func")
				g.add(f, m, m.Names[0], m.Doc, symbol{Name: names[0], Recv: s.Name, Kind: "method", Sig: text})
			} else if len(names) > 0 {
				text = strings.Join(names, ", ") + " " + text
			}
			s.Fields = append(s.Fields, text)
		}
	}
	s.Sig = "type " + formatGo(&header)
	g.add(f, t, t.Name, doc, s)
}

func formatGo(n ast.Node) string {
	var b strings.Builder
	if printer.Fprint(&b, token.NewFileSet(), n) != nil {
		return ""
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func (g *goIndex) add(f *file, n ast.Node, name *ast.Ident, doc *ast.CommentGroup, s symbol) {
	// Use physical positions: a //line directive must never redirect a
	// selection, an annotation or a subsequent read to another file.
	s.Line = g.fset.PositionFor(n.Pos(), false).Line
	s.End = max(s.Line, g.fset.PositionFor(n.End(), false).Line)
	s.ID = path.Dir(f.ID) + "#"
	if s.Recv != "" {
		s.ID += s.Recv + "."
	}
	s.ID += s.Name
	if s.Name == "init" && s.Recv == "" {
		s.ID += ":" + f.Name
	}
	if _, duplicate := g.decls[s.ID]; duplicate {
		s.ID += ":" + f.Name + ":" + strconv.Itoa(g.fset.PositionFor(name.Pos(), false).Offset)
	}
	runes := []rune(strings.Join(strings.Fields(doc.Text()), " "))
	if len(runes) > 180 {
		runes = append(runes[:179], '…')
	}
	s.Doc = string(runes)
	s.Calls = []string{}
	g.ids[name.Pos()] = s.ID
	g.decls[s.ID] = n
	f.Symbols = append(f.Symbols, s)
}

func baseGoExpr(e ast.Expr) ast.Expr {
	for {
		e = ast.Unparen(e)
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		default:
			return e
		}
	}
}

func (g *goIndex) target(expr ast.Expr) string {
	var obj types.Object
	switch x := baseGoExpr(expr).(type) {
	case *ast.Ident:
		obj = g.uses[x]
	case *ast.SelectorExpr:
		obj = g.uses[x.Sel]
	}
	// Calls through function variables and type conversions have the same
	// syntax as function calls, but have no direct static function edge.
	if _, ok := obj.(*types.Func); ok {
		return g.ids[obj.Pos()]
	}
	return ""
}

func (g *goIndex) connect(out *pkg) error {
	// Several plugins put the SDK behind a local interface. Only consider
	// these adapters in a package that actually imports the workspace SDK.
	var adapterPkg string
	// Methods may precede their type or live in a different file. Only link
	// an unambiguous declaration, including methods defined on interfaces.
	receivers := map[string]string{}
	for _, f := range out.Files {
		for _, s := range f.Symbols {
			switch s.Kind {
			case "type", "struct", "interface":
				if _, found := receivers[s.Name]; found {
					receivers[s.Name] = ""
				} else {
					receivers[s.Name] = s.ID
				}
			}
		}
		for _, dir := range f.Imports {
			if path.Base(dir) == "pluginsdk" {
				adapterPkg = out.ID
			}
		}
	}
	for i := range out.Files {
		f := &out.Files[i]
		for j := range f.Symbols {
			if err := g.ctx.Err(); err != nil {
				return err
			}
			s := &f.Symbols[j]
			if s.Kind == "method" {
				s.ReceiverID = receivers[s.Recv]
			}
			for item := range ast.Preorder(g.decls[s.ID]) {
				switch x := item.(type) {
				case *ast.CallExpr:
					id := g.target(x.Fun)
					s.Calls = addUnique(s.Calls, id)
					if r := g.sdkRoute(adapterPkg, id, x.Args); r.Key != "" && !slices.Contains(s.Routes, r) {
						s.Routes = append(s.Routes, r)
					}
				case *ast.Ident:
					if obj := g.uses[x]; obj != nil {
						id := g.ids[obj.Pos()]
						if id != "" && id != s.ID && !slices.Contains(s.Calls, id) {
							s.Refs = addUnique(s.Refs, id)
						}
					}
				}
			}
		}
	}
	return nil
}

// Only compile-time strings identify a route without a running registry.
func (g *goIndex) sdkRoute(adapterPkg, id string, args []ast.Expr) route {
	var r route
	dir, method, _ := strings.Cut(id, "#")
	recv, method, ok := strings.Cut(method, ".")
	if !ok {
		return r
	}
	i := 0
	switch method {
	case "Register":
		r.Kind = "register"
	case "Consume":
		r.Kind = "consume"
	case "Call", "CallWithCallback":
		i, r.Kind = 1, "call"
	case "CallInContext", "CallWithCallbackInContext":
		i, r.Kind = 2, "call"
	default:
		return r
	}
	if path.Base(dir) != "pluginsdk" || recv != "Plugin" {
		_, iface := g.decls[id].(*ast.Field)
		if !iface || dir != adapterPkg || (recv != "caller" && recv != "sdkCaller") ||
			(method != "Call" && method != "CallInContext") || len(args) != i+3 {
			return route{}
		}
	}
	if len(args) < i+2 {
		return route{}
	}
	key := func(e ast.Expr) string {
		if v := g.values[e].Value; v != nil && v.Kind() == constant.String {
			return constant.StringVal(v)
		}
		if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
			v, _ := strconv.Unquote(b.Value)
			return v
		}
		return ""
	}
	if cap, method := key(args[i]), key(args[i+1]); cap != "" && method != "" {
		r.Key = cap + "." + method
		if i == 0 && len(args) > 2 {
			r.Handler = g.target(args[2])
		}
	}
	return r
}
