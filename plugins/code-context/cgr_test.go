package main

import (
	"context"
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
