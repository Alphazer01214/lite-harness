//go:build ignore

// Regenerate from the repository root with go run design/code-context/snapshot.go.
// Only the demo's data.js is written. No plugins or model requests are run.
package main

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"io"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

type route struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Handler string `json:"handler,omitempty"`
}

type symbol struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	Recv   string   `json:"recv"`
	Line   int      `json:"line"`
	End    int      `json:"end"`
	Sig    string   `json:"sig"`
	Doc    string   `json:"doc,omitempty"`
	Fields []string `json:"fields,omitempty"`
	Calls  []string `json:"calls"`
	Refs   []string `json:"refs,omitempty"`
	Routes []route  `json:"routes,omitempty"`
}

type file struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Lines    int      `json:"lines"`
	Symbols  []symbol `json:"symbols"`
	Imports  []string `json:"imports"`
	External []string `json:"external"`
}

type pkg struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	GoName string `json:"goName"`
	Lines  int    `json:"lines"`
	Files  []file `json:"files"`
}

type buildPackage struct {
	Dir, ImportPath, Name, Export string
	GoFiles                       []string
	DepOnly                       bool
}

var paths = map[string]string{}
var fset = token.NewFileSet()

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	// Let Go select the active OS files and resolve dependency archives. Scope
	// discovery to production packages and never enumerate other directories.
	cmd := exec.Command("go", "list", "-mod=readonly", "-buildvcs=false", "-deps", "-export",
		"-json=ImportPath,Export,Dir,GoFiles,Name,DepOnly", "./cmd/...", "./internal/...", "./plugins/...", "./pluginsdk", "./protocol")
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	check(err)
	archives := map[string]string{}
	var packages []buildPackage
	dec := json.NewDecoder(bytes.NewReader(data))
	root, err := os.Getwd()
	check(err)
	for dec.More() {
		var p buildPackage
		check(dec.Decode(&p))
		archives[p.ImportPath] = p.Export
		if p.DepOnly {
			continue
		}
		id, err := filepath.Rel(root, p.Dir)
		check(err)
		if !filepath.IsLocal(id) {
			log.Fatal("package outside repository")
		}
		paths[p.ImportPath] = filepath.ToSlash(id)
		packages = append(packages, p)
	}
	cfg := types.Config{Importer: importer.ForCompiler(fset, "gc", func(name string) (io.ReadCloser, error) {
		return os.Open(archives[name])
	})}
	var result []pkg
	for _, p := range packages {
		var parsed []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
			check(err)
			parsed = append(parsed, f)
		}
		info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
		_, err := cfg.Check(p.ImportPath, fset, parsed, info)
		check(err)
		id := paths[p.ImportPath]
		out := pkg{ID: id, Name: path.Base(id), GoName: p.Name}
		for i, a := range parsed {
			if ast.IsGenerated(a) {
				continue
			}
			f := extract(id, p.GoFiles[i], a, info)
			out.Files = append(out.Files, f)
			out.Lines += f.Lines
		}
		if len(out.Files) > 0 {
			result = append(result, out)
		}
	}
	slices.SortFunc(result, func(a, b pkg) int { return strings.Compare(a.ID, b.ID) })
	js, err := json.Marshal(map[string]any{"name": "Lite Harness", "goos": runtime.GOOS, "goarch": runtime.GOARCH, "packages": result})
	check(err)
	check(os.WriteFile("design/code-context/data.js", []byte("window.CODE_DATA="+string(js)+";\n"), 0644))
}

func extract(pkgID, name string, a *ast.File, info *types.Info) file {
	f := file{ID: path.Join(pkgID, name), Name: name, Lines: fset.File(a.Pos()).LineCount(), Symbols: []symbol{}, Imports: []string{}, External: []string{}}
	for _, i := range a.Imports {
		p, err := strconv.Unquote(i.Path.Value)
		check(err)
		if id := paths[p]; id != "" {
			f.Imports = append(f.Imports, id)
		} else {
			f.External = append(f.External, p)
		}
	}
	for _, node := range a.Decls {
		switch d := node.(type) {
		case *ast.FuncDecl:
			if d.Name.Name == "_" {
				continue
			}
			s := describe(d, d.Name, d.Doc, info)
			s.Kind = "func"
			if d.Recv != nil {
				s.Kind = "method"
			}
			decl := *d
			decl.Doc, decl.Body = nil, nil
			s.Sig = pretty(&decl)
			f.Symbols = append(f.Symbols, s)
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				t := spec.(*ast.TypeSpec)
				if t.Name.Name == "_" {
					continue
				}
				doc := t.Doc
				if doc == nil {
					doc = d.Doc
				}
				s := describe(t, t.Name, doc, info)
				var members *ast.FieldList
				switch x := t.Type.(type) {
				case *ast.StructType:
					s.Kind, members = "struct", x.Fields
				case *ast.InterfaceType:
					s.Kind, members = "interface", x.Methods
				default:
					s.Kind = "type"
				}
				header := *t
				header.Doc, header.Comment = nil, nil
				var methods []symbol
				if members != nil {
					header.Type = ast.NewIdent(s.Kind)
					for _, m := range members.List {
						var names []string
						for _, n := range m.Names {
							names = append(names, n.Name)
						}
						text := pretty(m.Type)
						if s.Kind == "interface" && len(names) > 0 {
							text = names[0] + strings.TrimPrefix(text, "func")
							method := describe(m, m.Names[0], m.Doc, info)
							method.Kind, method.Sig = "method", text
							methods = append(methods, method)
						} else if len(names) > 0 {
							text = strings.Join(names, ", ") + " " + text
						}
						s.Fields = append(s.Fields, text)
					}
				}
				s.Sig = "type " + pretty(&header)
				f.Symbols = append(f.Symbols, s)
				f.Symbols = append(f.Symbols, methods...)
			}
		}
	}
	return f
}

func pretty(n ast.Node) string {
	var s strings.Builder
	check(printer.Fprint(&s, token.NewFileSet(), n))
	return strings.Join(strings.Fields(s.String()), " ")
}

func receiver(obj *types.Func) *types.TypeName {
	if r := obj.Signature().Recv(); r != nil {
		t := r.Type()
		if ptr, ok := t.(*types.Pointer); ok {
			t = ptr.Elem()
		}
		if named, ok := t.(*types.Named); ok {
			return named.Obj()
		}
	}
	return nil
}

func objectID(obj types.Object) string {
	if obj == nil || obj.Pkg() == nil || paths[obj.Pkg().Path()] == "" {
		return ""
	}
	name := obj.Name()
	switch x := obj.(type) {
	case *types.Func:
		if r := receiver(x); r != nil {
			if r.Parent() != obj.Pkg().Scope() {
				return ""
			}
			name = r.Name() + "." + name
		}
	case *types.TypeName:
		if obj.Parent() != obj.Pkg().Scope() {
			return ""
		}
	default:
		return ""
	}
	return paths[obj.Pkg().Path()] + "#" + name
}

func target(expr ast.Expr, info *types.Info) string {
	var obj types.Object
	switch x := ast.Unparen(expr).(type) {
	case *ast.Ident:
		obj = info.Uses[x]
	case *ast.SelectorExpr:
		obj = info.Uses[x.Sel]
	}
	// Type conversions have the same AST shape as function calls.
	if _, ok := obj.(*types.Func); ok {
		return objectID(obj)
	}
	return ""
}

func describe(n ast.Node, name *ast.Ident, doc *ast.CommentGroup, info *types.Info) symbol {
	obj := info.Defs[name]
	s := symbol{ID: objectID(obj), Name: name.Name, Line: fset.Position(n.Pos()).Line, End: fset.Position(n.End()).Line, Calls: []string{}}
	if fn, ok := obj.(*types.Func); ok {
		if r := receiver(fn); r != nil {
			s.Recv = r.Name()
		}
	}
	runes := []rune(strings.Join(strings.Fields(doc.Text()), " "))
	if len(runes) > 180 {
		runes = append(runes[:179], '…')
	}
	s.Doc = string(runes)
	for item := range ast.Preorder(n) {
		switch x := item.(type) {
		case *ast.CallExpr:
			id := target(x.Fun, info)
			if id != "" && !slices.Contains(s.Calls, id) {
				s.Calls = append(s.Calls, id)
			}
			if r := sdkRoute(id, x.Args, info); r.Key != "" && !slices.Contains(s.Routes, r) {
				s.Routes = append(s.Routes, r)
			}
		case *ast.Ident:
			id := objectID(info.Uses[x])
			if id != "" && id != s.ID && !slices.Contains(s.Calls, id) && !slices.Contains(s.Refs, id) {
				s.Refs = append(s.Refs, id)
			}
		}
	}
	return s
}

// Only literal SDK routes can be inferred without a running plugin registry.
func sdkRoute(id string, args []ast.Expr, info *types.Info) route {
	var r route
	i := 0
	switch id {
	case "pluginsdk#Plugin.Register":
		r.Kind = "register"
	case "pluginsdk#Plugin.Consume":
		r.Kind = "consume"
	case "pluginsdk#Plugin.Call", "pluginsdk#Plugin.CallWithCallback", "plugins/sandbox#sdkCaller.Call", "plugins/python#caller.Call":
		i, r.Kind = 1, "call"
	case "pluginsdk#Plugin.CallInContext", "pluginsdk#Plugin.CallWithCallbackInContext", "plugins/python#caller.CallInContext":
		i, r.Kind = 2, "call"
	default:
		return r
	}
	if len(args) < i+2 {
		return route{}
	}
	literal := func(e ast.Expr) string {
		if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
			v, _ := strconv.Unquote(b.Value)
			return v
		}
		return ""
	}
	if cap, method := literal(args[i]), literal(args[i+1]); cap != "" && method != "" {
		r.Key = cap + "." + method
		if i == 0 && len(args) > 2 {
			r.Handler = target(args[2], info)
		}
	}
	return r
}
