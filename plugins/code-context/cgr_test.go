package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestCGRManifestScope(t *testing.T) {
	dir := t.TempDir()
	index := filepath.Join(dir, ".cgr")
	child := filepath.Join(dir, "nested")
	for _, d := range []string{index, child} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	check := func(workspace string) error {
		r, err := os.OpenRoot(workspace)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		_, err = localCGRManifest(r)
		return err
	}
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(index, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("base-1.seg", "")
	write("manifest", "{\"base\":\"base-1.seg\",\"n_files\":12}")
	if err := check(dir); err != nil {
		t.Fatal(err)
	}
	if err := check(child); err == nil {
		t.Fatal("used ancestor index")
	}
	if cgrSameRoot(dir, child) {
		t.Fatal("accepted a different export root")
	}
	for _, bad := range []string{
		"not-json",
		"{\"base\":\"../foreign.seg\"}",
		"{\"base\":\"base-1.seg\",\"delta\":\"missing.seg\"}",
		"{\"base\":\"base-1.seg\",\"n_files\":4097}",
	} {
		write("manifest", bad)
		if check(dir) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := analyzeCGR(ctx, dir, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Optional integration with the real CLI. Use a disposable repository so this
// test never initializes or synchronizes an index in the caller's workspace.
func TestCGRExport(t *testing.T) {
	binary := os.Getenv("CODE_CONTEXT_TEST_CGR")
	if binary == "" {
		t.Skip("set CODE_CONTEXT_TEST_CGR to the cgr executable path")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	root := filepath.Join(t.TempDir(), "跨语言 fixture")
	for name, source := range map[string]string{
		"auth/login.ts":       "export class Auth {\n  name: string;\n  login(x: string): boolean { return !!x }\n}\n",
		"server/main.ts":      "import {Auth} from \"../auth/login\"\nexport function main() {return new Auth().login(\"demo\")}\n",
		"foo.py":              "class Foo:\n  def bar(self):\n    return 42\n",
		"tests/test_login.py": "def test_login():\n    pass\n",
	} {
		filename := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.CommandContext(ctx, binary, "init", root).CombinedOutput(); err != nil {
		t.Fatalf("cgr init: %v: %s", err, out)
	}
	t.Setenv("CGR_AUTO_SYNC", "1")
	read := func() *snapshot {
		s, err := analyzeCGR(ctx, root, binary)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := read()
	if len(s.Packages) != 3 || len(s.Warnings) > 0 {
		t.Fatalf("%+v", s)
	}
	byName := map[string]symbol{}
	for _, p := range s.Packages {
		for _, f := range p.Files {
			if f.ID == "server/main.ts" && !slices.Contains(f.Imports, "auth") {
				t.Errorf("missing package import: %+v", f)
			}
			for _, sym := range f.Symbols {
				byName[sym.Name] = sym
			}
		}
	}
	if byName["Foo"].Kind != "struct" || byName["bar"].Recv != "Foo" || byName["login"].ReceiverID != byName["Auth"].ID || len(byName["Auth"].Fields) == 0 {
		t.Fatalf("class members: %+v", byName)
	}
	if !slices.Contains(byName["main"].Calls, byName["login"].ID) {
		t.Fatalf("cross-file call: %+v", byName)
	}
	p := &plugin{client: &fakeCaller{workspace: root}, cfg: config{Backend: "cgr", CGRPath: binary}}
	canonical, err := p.workspace(ctx, "", location{})
	if err != nil {
		t.Fatal(err)
	}
	pr, err := p.load(ctx, canonical, true)
	if err != nil {
		t.Fatal(err)
	}
	req := request(t, "source", sourceRequest{Revision: pr.Revision, Path: "auth/login.ts"})
	if raw, err := p.handleSource(ctx, req); err != nil || !strings.Contains(string(raw), "class Auth") {
		t.Fatalf("preview: %s (%v)", raw, err)
	}
	if err := os.WriteFile(filepath.Join(root, "auth", "login.ts"), []byte("export class Changed {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.handleSource(ctx, req); pluginsdk.Code(err) != "code_snapshot_expired" {
		t.Fatalf("accepted changed CGR source: %v", err)
	}
	s = read()
	if len(s.Packages) != 2 || len(s.Warnings) == 0 || !strings.Contains(s.Warnings[0], "cgr sync") {
		t.Fatalf("used stale data or performed automatic sync: %+v", s)
	}
}

func TestCGRAnalyzeIndexesOnDemand(t *testing.T) {
	binary := os.Getenv("CODE_CONTEXT_TEST_CGR")
	if binary == "" {
		t.Skip("set CODE_CONTEXT_TEST_CGR to the cgr executable path")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	root := filepath.Join(t.TempDir(), "cpp workspace")
	for name, source := range map[string]string{
		"include/widget.h": "#pragma once\nclass Widget {\npublic:\n  void draw();\n};\n",
		"src/widget.cpp":   "#include \"../include/widget.h\"\nvoid Widget::draw() {}\n",
		"src/main.cpp":     "#include \"../include/widget.h\"\nint main() { Widget w; w.draw(); return 0; }\n",
	} {
		filename := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := &plugin{client: &fakeCaller{workspace: root}, cfg: config{Backend: "auto", CGRPath: binary}}
	type result struct {
		Backend  string
		Revision string
		Packages []pkg
		Warnings []string
	}
	call := func(method string, payload map[string]any) result {
		t.Helper()
		req := request(t, method, payload)
		var raw json.RawMessage
		var err error
		if method == "analyze" {
			raw, err = p.handleAnalyze(ctx, req)
		} else {
			raw, err = p.handleSnapshot(ctx, req)
		}
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		var out result
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	hasSymbol := func(s result, file, name string) (symbol, bool) {
		for _, pkg := range s.Packages {
			for _, f := range pkg.Files {
				if f.ID != file {
					continue
				}
				for _, sym := range f.Symbols {
					if sym.Name == name {
						return sym, true
					}
				}
			}
		}
		return symbol{}, false
	}

	initial := call("snapshot", map[string]any{"workspace": root})
	if initial.Backend != "go" || len(initial.Packages) != 0 || len(initial.Warnings) == 0 || !strings.Contains(initial.Warnings[0], "分析") {
		t.Fatalf("initial snapshot = %+v", initial)
	}
	if _, err := os.Stat(filepath.Join(root, ".cgr", "manifest")); !os.IsNotExist(err) {
		t.Fatalf("snapshot created an index: %v", err)
	}

	analyzed := call("analyze", map[string]any{"workspace": root})
	if analyzed.Backend != "cgr" || len(analyzed.Warnings) != 0 || len(analyzed.Packages) != 2 {
		t.Fatalf("analyze = %+v", analyzed)
	}
	draw, ok := hasSymbol(analyzed, "src/widget.cpp", "draw")
	widget, _ := hasSymbol(analyzed, "include/widget.h", "Widget")
	if !ok || draw.Recv != "Widget" || draw.ReceiverID != widget.ID {
		t.Fatalf("out-of-line method = %+v widget=%+v", draw, widget)
	}

	changed := filepath.Join(root, "src", "widget.cpp")
	if err := os.WriteFile(changed, []byte("#include \"../include/widget.h\"\nvoid Widget::draw() {}\nint extra() { return 7; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stale := call("snapshot", map[string]any{"workspace": root, "refresh": true})
	if len(stale.Warnings) == 0 || !strings.Contains(stale.Warnings[0], "cgr sync") {
		t.Fatalf("stale snapshot = %+v", stale)
	}
	if _, ok := hasSymbol(stale, "src/widget.cpp", "extra"); ok {
		t.Fatal("read-only snapshot used a changed file before sync")
	}

	synced := call("analyze", map[string]any{"workspace": root})
	if synced.Backend != "cgr" || len(synced.Warnings) != 0 {
		t.Fatalf("analyze after change = %+v", synced)
	}
	if _, ok := hasSymbol(synced, "src/widget.cpp", "extra"); !ok {
		t.Fatalf("analyze did not sync the changed file: %+v", synced)
	}
	if synced.Revision == analyzed.Revision {
		t.Fatal("analyze reused the stale revision after sync")
	}
}

func TestCGRAnalyzeBackendCreatesIndex(t *testing.T) {
	binary := os.Getenv("CODE_CONTEXT_TEST_CGR")
	if binary == "" {
		t.Skip("set CODE_CONTEXT_TEST_CGR to the cgr executable path")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	root := filepath.Join(t.TempDir(), "forced cgr")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.cpp"), []byte("int main() { return 0; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := &plugin{client: &fakeCaller{workspace: root}, cfg: config{Backend: "cgr", CGRPath: binary}}
	raw, err := p.handleAnalyze(ctx, request(t, "analyze", map[string]any{"workspace": root}))
	if err != nil {
		t.Fatal(err)
	}
	var out snapshotResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Backend != "cgr" || len(out.Packages) != 1 || len(out.Packages[0].Files) != 1 {
		t.Fatalf("analyze = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(root, ".cgr", "manifest")); err != nil {
		t.Fatalf("missing manifest: %v", err)
	}
}

func TestSplitOwnerQualified(t *testing.T) {
	cases := []struct {
		qualified string
		path      string
		name      string
	}{
		{"Interpreter::init_builtins", "Interpreter", "Interpreter"},
		{"ns::Box<T>::get", "ns::Box", "Box"},
		{"Expression::~Expression", "Expression", "Expression"},
		{"Auth.login", "Auth", "Auth"},
		{"Foo#bar", "Foo", "Foo"},
		{"main", "", ""},
	}
	for _, tc := range cases {
		path, name := splitOwnerQualified(tc.qualified)
		if path != tc.path || name != tc.name {
			t.Errorf("splitOwnerQualified(%q) = (%q,%q), want (%q,%q)", tc.qualified, path, name, tc.path, tc.name)
		}
	}
}

func TestFindCGRBinaryInDir(t *testing.T) {
	dir := t.TempDir()
	if got := findCGRBinaryInDir(dir); got != "" {
		t.Fatalf("found unexpected binary %q", got)
	}
	for _, name := range cgrBinaryCandidates() {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("stub"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got := findCGRBinaryInDir(dir)
	if got == "" || filepath.Dir(got) != dir {
		t.Fatalf("findCGRBinaryInDir = %q", got)
	}
}

func TestCGRCPPOutOfLineMembers(t *testing.T) {
	binary := os.Getenv("CODE_CONTEXT_TEST_CGR")
	if binary == "" {
		t.Skip("set CODE_CONTEXT_TEST_CGR to the cgr executable path")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	root := filepath.Join(t.TempDir(), "cpp fixture")
	for name, source := range map[string]string{
		"include/widget.h": "class Widget {\npublic:\n  void draw();\n};\n",
		"src/widget.cpp":   "#include \"../include/widget.h\"\nvoid Widget::draw() {}\n",
		"src/main.cpp":     "#include \"../include/widget.h\"\nint main() { Widget w; w.draw(); return 0; }\n",
	} {
		filename := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.CommandContext(ctx, binary, "init", root).CombinedOutput(); err != nil {
		t.Fatalf("cgr init: %v: %s", err, out)
	}
	s, err := analyzeCGR(ctx, root, binary)
	if err != nil {
		t.Fatal(err)
	}
	var head, impl *file
	var draw *symbol
	for _, p := range s.Packages {
		for i := range p.Files {
			f := &p.Files[i]
			switch f.ID {
			case "include/widget.h":
				head = f
			case "src/widget.cpp":
				impl = f
				for j := range f.Symbols {
					if f.Symbols[j].Name == "draw" {
						draw = &f.Symbols[j]
					}
				}
			}
		}
	}
	if head == nil || impl == nil || draw == nil {
		t.Fatalf("missing C++ files/symbol: head=%v impl=%v draw=%v", head != nil, impl != nil, draw != nil)
	}
	if draw.Recv != "Widget" || len(head.Symbols) == 0 || draw.ReceiverID != head.Symbols[0].ID {
		t.Fatalf("out-of-line method not attached to class: %+v head=%+v", draw, head.Symbols)
	}
	if !slices.Contains(impl.FileImports, "include/widget.h") {
		t.Fatalf("missing file-level include: %+v", impl)
	}
	if !slices.Contains(impl.Imports, "include") {
		t.Fatalf("missing package-level include: %+v", impl)
	}
	g := buildGraph(s)
	if node := g.byID[impl.ID]; node == nil || !slices.Contains(node.outgoing, "import include/widget.h") {
		t.Fatalf("graph missing file import edge: %+v", node)
	}
}
