package main

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type snapshot struct {
	Name     string   `json:"name"`
	Packages []pkg    `json:"packages"`
	Warnings []string `json:"warnings,omitempty"`
	// Private source identities bind preview ranges to this analysis.
	sources map[string]string
}

type pkg struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	GoName string `json:"goName"`
	Lines  int    `json:"lines"`
	Files  []file `json:"files"`
}

type file struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Language    string   `json:"language,omitempty"`
	Lines       int      `json:"lines"`
	Symbols     []symbol `json:"symbols"`
	Imports     []string `json:"imports"`
	FileImports []string `json:"fileImports,omitempty"`
	External    []string `json:"external"`
}

type symbol struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Recv       string   `json:"recv"`
	ReceiverID string   `json:"receiverId,omitempty"`
	Line       int      `json:"line"`
	End        int      `json:"end"`
	Sig        string   `json:"sig"`
	Doc        string   `json:"doc,omitempty"`
	Fields     []string `json:"fields,omitempty"`
	Calls      []string `json:"calls"`
	Refs       []string `json:"refs,omitempty"`
	Routes     []route  `json:"routes,omitempty"`
}

type route struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Handler string `json:"handler,omitempty"`
}

const (
	maxGoFileSize = 1 << 20
	maxGoBytes    = 12 << 20
	maxGoFiles    = 4096
	maxGoEntries  = 100000
)

// skipDir takes a workspace-relative path. Cut entire trees before opening
// them, including restricted documentation even when Git tracks the files.
func skipDir(rel string) bool {
	rel = strings.ToLower(filepath.ToSlash(rel))
	if rel == "." || rel == "" {
		return false
	}
	for _, dir := range strings.Split(rel, "/") {
		if strings.HasPrefix(dir, ".") {
			return true
		}
		switch dir {
		case "vendor", "node_modules", "dist", "build", "target", "out", "coverage", "testdata", "__pycache__":
			return true
		}
	}
	full := "/" + rel + "/"
	return strings.Contains(full, "/docs/progress/") || strings.Contains(full, "/docs/archive/progress/")
}

type goPackage struct {
	dir        string
	importPath string
	files      []*ast.File
	checking   bool
	checked    *types.Package
}

type goIndex struct {
	ctx      context.Context
	result   *snapshot
	fset     *token.FileSet
	modules  map[string]string // workspace directory -> module path
	packages []*goPackage
	local    map[string]*goPackage // import path -> workspace package
	uses     map[*ast.Ident]types.Object
	values   map[ast.Expr]types.TypeAndValue
	ids      map[token.Pos]string // declaration position -> symbol ID
	decls    map[string]ast.Node
}

func analyzeGo(ctx context.Context, root string) (*snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	idx := &goIndex{
		ctx: ctx, result: &snapshot{Name: filepath.Base(filepath.Clean(root)), Packages: []pkg{}, sources: map[string]string{}},
		fset: token.NewFileSet(), modules: map[string]string{}, local: map[string]*goPackage{},
		uses: map[*ast.Ident]types.Object{}, values: map[ast.Expr]types.TypeAndValue{},
		ids: map[token.Pos]string{}, decls: map[string]ast.Node{},
	}
	if err := idx.parse(r.FS()); err != nil {
		return nil, err
	}
	for _, p := range idx.packages {
		p.importPath = idx.packagePath(p.dir)
		if _, ok := idx.local[p.importPath]; ok {
			// A workspace can contain several checkouts of the same module.
			idx.local[p.importPath] = nil
			idx.warn(p.dir + " 的模块路径不唯一，已跳过相关跨包解析")
		} else {
			idx.local[p.importPath] = p
		}
	}

	// Collect declarations first. References then resolve by their source
	// positions, which are shared across files and packages in this scan.
	for _, p := range idx.packages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		idx.declare(p)
	}
	for i, p := range idx.packages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		idx.check(p)
		if err := idx.connect(&idx.result.Packages[i]); err != nil {
			return nil, err
		}
	}
	return idx.result, ctx.Err()
}

func (g *goIndex) warn(msg string) {
	if len(g.result.Warnings) < 12 {
		g.result.Warnings = append(g.result.Warnings, msg)
	} else if len(g.result.Warnings) == 12 {
		g.result.Warnings = append(g.result.Warnings, "还有其他文件未能完整解析")
	}
}

func (g *goIndex) parse(root fs.FS) error {
	groups := map[string]*goPackage{}
	var entries, nfiles, total int
	return fs.WalkDir(root, ".", func(rel string, d fs.DirEntry, err error) error {
		if g.ctx.Err() != nil {
			return g.ctx.Err()
		}
		if err != nil {
			if rel == "." {
				return err
			}
			g.warn("无法访问 " + rel)
			return nil
		}
		entries++
		if entries > maxGoEntries {
			g.warn("工作区扫描已达条目上限，仅展示已解析的部分")
			return fs.SkipAll
		}
		if d.IsDir() {
			if skipDir(rel) {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !d.Type().IsRegular() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
			(name != "go.mod" && !strings.HasSuffix(name, ".go")) || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			g.warn("无法访问 " + rel)
			return nil
		}
		if info.Size() > maxGoFileSize {
			g.warn("文件超过 1 MiB，已跳过 " + rel)
			return nil
		}
		f, err := root.Open(rel)
		if err != nil {
			g.warn("无法打开 " + rel)
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(f, maxGoFileSize+1))
		f.Close()
		if err != nil {
			g.warn("无法读取 " + rel)
			return nil
		}
		if len(data) > maxGoFileSize {
			g.warn("文件超过 1 MiB，已跳过 " + rel)
			return nil
		}
		nfiles++
		total += len(data)
		if nfiles > maxGoFiles || total > maxGoBytes {
			g.warn("Go 文件扫描已达数量或大小上限，仅展示已解析的部分")
			return fs.SkipAll
		}
		dir := path.Dir(rel)
		if name == "go.mod" {
			g.modules[dir] = goModulePath(data)
			return nil
		}
		// Match platform and build constraints against the very same bytes
		// that get parsed. Never let go/build open another file on its own.
		b := build.Default
		b.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
		if match, err := b.MatchFile("", name); err == nil && !match {
			return nil
		}
		tree, err := parser.ParseFile(g.fset, rel, data, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			g.warn("语法不完整，仅解析可用声明 " + rel)
		}
		if tree == nil || tree.Name == nil || tree.Name.Name == "" || ast.IsGenerated(tree) {
			return nil
		}
		p := groups[dir]
		if p == nil {
			p = &goPackage{dir: dir}
			groups[dir] = p
			g.packages = append(g.packages, p)
		}
		if len(p.files) > 0 && p.files[0].Name.Name != tree.Name.Name {
			g.warn("同一目录有多个包，已跳过 " + rel)
			return nil
		}
		p.files = append(p.files, tree)
		g.result.sources[rel] = goSourceID(data)
		return nil
	})
}

// Only the module directive is needed. Do not run go list, download modules
// or follow replace directives outside of the workspace.
func goModulePath(data []byte) string {
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		parts := strings.Fields(string(line))
		if len(parts) >= 2 && parts[0] == "module" {
			if name, err := strconv.Unquote(parts[1]); err == nil {
				return name
			}
			return parts[1]
		}
	}
	return ""
}

func (g *goIndex) packagePath(dir string) string {
	for base := dir; ; base = path.Dir(base) {
		if mod := g.modules[base]; mod != "" {
			if base == dir {
				return mod
			}
			return path.Join(mod, strings.TrimPrefix(dir, base+"/"))
		}
		if base == "." {
			return dir
		}
	}
}

// Import implements types.Importer. Partial programs are useful during editing:
// unresolved external packages do not prevent local method resolution.
func (g *goIndex) Import(name string) (*types.Package, error) {
	if err := g.ctx.Err(); err != nil {
		return nil, err
	}
	if p := g.local[name]; p != nil && !p.checking {
		return g.check(p), nil
	}
	return nil, fmt.Errorf("package %q unavailable", name)
}

func (g *goIndex) check(p *goPackage) *types.Package {
	if p.checked == nil {
		p.checking = true
		cfg := types.Config{Importer: g, Error: func(error) {}}
		info := types.Info{Uses: g.uses, Types: g.values}
		p.checked, _ = cfg.Check(p.importPath, g.fset, p.files, &info)
		p.checking = false
	}
	return p.checked
}

func addUnique(values []string, v string) []string {
	if v != "" && !slices.Contains(values, v) {
		return append(values, v)
	}
	return values
}
