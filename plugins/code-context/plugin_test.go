package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type fakeCaller struct {
	workspace  string
	calls      []string
	llmPayload []byte
	reply      string
}

func (f *fakeCaller) CallInContext(ctx context.Context, ec, capability, method string, payload json.RawMessage) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.calls = append(f.calls, capability+"."+method)
	switch capability + "." + method {
	case "session.info":
		return json.Marshal(map[string]any{"session_id": "s-1", "workspace": f.workspace})
	case "workspace.list":
		return json.Marshal(map[string]any{
			"selected":   f.workspace,
			"workspaces": []map[string]string{{"path": f.workspace}},
		})
	case "llm.stream":
		f.llmPayload = append([]byte(nil), payload...)
		return json.Marshal(map[string]any{
			"messages": []pluginsdk.ChatMessage{{Role: pluginsdk.RoleAssistant, Text: f.reply}},
		})
	default:
		return nil, errors.New("unexpected call " + capability + "." + method)
	}
}

func request(t *testing.T, method string, payload any) *pluginsdk.Request {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &pluginsdk.Request{ID: "test-1", Capability: capability, Method: method, Payload: data}
}

type snapshotResponse struct {
	Workspace string `json:"workspace"`
	Backend   string `json:"backend"`
	Revision  string `json:"revision"`
	Packages  []pkg  `json:"packages"`
}

func TestSnapshotWorkspaceResolution(t *testing.T) {
	root := goFixture(t, map[string]string{
		"go.mod":  "module demo\n",
		"main.go": "package main\n// Run 是示例入口。\nfunc Run() {}\n",
	})
	other := t.TempDir()
	fake := &fakeCaller{workspace: root}
	p := &plugin{client: fake}

	raw, err := p.handleSnapshot(t.Context(), request(t, "snapshot", map[string]any{
		"session_id": "s-1", "refresh": true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	var snap snapshotResponse
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Backend != "go" || snap.Revision == "" || len(snap.Packages) != 1 || snap.Packages[0].ID != "." {
		t.Fatalf("snapshot = %+v", snap)
	}
	if len(fake.calls) != 1 || fake.calls[0] != "session.info" {
		t.Fatalf("calls = %v", fake.calls)
	}

	// A workspace selected without a session goes through workspace.list.
	if _, err := p.handleSnapshot(t.Context(), request(t, "snapshot", map[string]any{
		"workspace": root, "refresh": true,
	})); err != nil {
		t.Fatal(err)
	}
	// The session workspace and an explicitly supplied workspace must agree.
	_, err = p.handleSnapshot(t.Context(), request(t, "snapshot", map[string]any{
		"session_id": "s-1", "workspace": other,
	}))
	if pluginsdk.Code(err) != "code_workspace_invalid" {
		t.Fatalf("mismatched workspace error = %v", err)
	}
	// An unregistered directory is rejected.
	unregistered := filepath.Join(other, "missing")
	_, err = p.handleSnapshot(t.Context(), request(t, "snapshot", map[string]any{
		"workspace": unregistered,
	}))
	if pluginsdk.Code(err) != "code_workspace_invalid" {
		t.Fatalf("unregistered workspace error = %v", err)
	}
}

func TestAnalyzeGoWorkspace(t *testing.T) {
	root := goFixture(t, map[string]string{
		"go.mod":  "module demo\n",
		"main.go": "package main\nfunc Run() {}\n",
	})
	p := &plugin{client: &fakeCaller{workspace: root}, cfg: config{Backend: "auto"}}
	raw, err := p.handleAnalyze(t.Context(), request(t, "analyze", map[string]any{"workspace": root}))
	if err != nil {
		t.Fatal(err)
	}
	var snap snapshotResponse
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Backend != "go" || snap.Revision == "" || len(snap.Packages) != 1 || snap.Packages[0].ID != "." {
		t.Fatalf("snapshot = %+v", snap)
	}
	if _, err := os.Stat(filepath.Join(root, ".cgr")); !os.IsNotExist(err) {
		t.Fatalf("analyze created a CodeGraph index for a Go workspace: %v", err)
	}
}

func TestDraftEvidenceAndRevision(t *testing.T) {
	root := goFixture(t, map[string]string{
		"go.mod":  "module demo\n",
		"main.go": "package main\nconst secretBody = 42\n// Run 是示例入口。\nfunc Run() {}\n",
	})
	fake := &fakeCaller{workspace: root, reply: `["负责示例入口。"]`}
	p := &plugin{client: fake}
	raw, err := p.handleSnapshot(t.Context(), request(t, "snapshot", map[string]any{"session_id": "s-1", "refresh": true}))
	if err != nil {
		t.Fatal(err)
	}
	var snap snapshotResponse
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}

	raw, err = p.handleDraft(t.Context(), request(t, "draft", map[string]any{
		"session_id": "s-1", "model": "test-model", "revision": snap.Revision, "ids": []string{".#Run"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Drafts map[string]string `json:"drafts"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Drafts[".#Run"] != "负责示例入口。" {
		t.Fatalf("drafts = %+v", out)
	}
	payload := string(fake.llmPayload)
	for _, want := range []string{`"final_only":true`, `"model":"test-model"`, "func Run()", "示例入口"} {
		if !strings.Contains(payload, want) {
			t.Fatalf("llm payload missing %q: %s", want, payload)
		}
	}
	if strings.Contains(payload, "secretBody") {
		t.Fatalf("llm payload leaked source body: %s", payload)
	}

	_, err = p.handleDraft(t.Context(), request(t, "draft", map[string]any{
		"session_id": "s-1", "revision": "stale", "ids": []string{".#Run"},
	}))
	if pluginsdk.Code(err) != "code_snapshot_expired" {
		t.Fatalf("stale revision error = %v", err)
	}

	fake.reply = `["a","b"]`
	_, err = p.handleDraft(t.Context(), request(t, "draft", map[string]any{
		"session_id": "s-1", "revision": snap.Revision, "ids": []string{".#Run"},
	}))
	if pluginsdk.Code(err) != "code_draft_invalid" {
		t.Fatalf("malformed reply error = %v", err)
	}
}

func TestQueryToolContract(t *testing.T) {
	root := goFixture(t, map[string]string{
		"go.mod":  "module demo\n",
		"main.go": "package main\nfunc Run() { helper() }\nfunc helper() {}\n",
	})
	fake := &fakeCaller{workspace: root}
	p := &plugin{client: fake}
	if _, err := p.handleSnapshot(t.Context(), request(t, "snapshot", map[string]any{"workspace": root, "refresh": true})); err != nil {
		t.Fatal(err)
	}

	req := request(t, "explore", map[string]any{
		"workspace": root,
		"arguments": map[string]any{"query": "Run"},
	})
	raw, err := p.handleQuery(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	var result toolResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.IsError || result.Truncated || !strings.Contains(result.Content, ".#Run") || !strings.Contains(result.Content, "call .#helper") {
		t.Fatalf("explore result = %+v", result)
	}

	req = request(t, "impact", map[string]any{
		"workspace": root,
		"arguments": map[string]any{"query": ".#helper"},
	})
	raw, err = p.handleQuery(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.IsError || !strings.Contains(result.Content, "call .#Run") {
		t.Fatalf("impact result = %+v", result)
	}

	_, err = p.handleQuery(t.Context(), request(t, "explore", map[string]any{
		"arguments": map[string]any{"query": "Run"},
	}))
	if pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
		t.Fatalf("missing location error = %v", err)
	}
	_, err = p.handleQuery(t.Context(), request(t, "explore", map[string]any{
		"workspace": root,
		"arguments": map[string]any{"query": "Run", "extra": true},
	}))
	if pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
		t.Fatalf("unknown argument error = %v", err)
	}
}

func TestSourceHandler(t *testing.T) {
	root := goFixture(t, map[string]string{
		"go.mod":    "module demo\n",
		"main.go":   "package main\n\nfunc Run() {\n\tprintln(1)\n}\n",
		"README.md": "secret notes\n",
	})
	fake := &fakeCaller{workspace: root}
	p := &plugin{client: fake}
	raw, err := p.handleSnapshot(t.Context(), request(t, "snapshot", map[string]any{"session_id": "s-1", "refresh": true}))
	if err != nil {
		t.Fatal(err)
	}
	var snap snapshotResponse
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}

	raw, err = p.handleSource(t.Context(), request(t, "source", map[string]any{
		"workspace": root, "revision": snap.Revision, "path": "main.go", "line": 3, "end": 5, "max_lines": 2,
	}))
	if err != nil {
		t.Fatal(err)
	}
	var src sourceResponse
	if err := json.Unmarshal(raw, &src); err != nil {
		t.Fatal(err)
	}
	if src.Start != 3 || src.End != 4 || !src.Truncated || src.Total != 5 || src.Content != "func Run() {\n\tprintln(1)" {
		t.Fatalf("source = %+v", src)
	}

	if _, err := p.handleSource(t.Context(), request(t, "source", map[string]any{
		"workspace": root, "revision": "stale", "path": "main.go",
	})); pluginsdk.Code(err) != "code_snapshot_expired" {
		t.Fatalf("stale revision error = %v", err)
	}
	for _, path := range []string{"../escape.go", "README.md", ".", "/abs.go"} {
		_, err := p.handleSource(t.Context(), request(t, "source", map[string]any{
			"workspace": root, "revision": snap.Revision, "path": path,
		}))
		if pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
			t.Fatalf("path %q error = %v", path, err)
		}
	}
}

func TestSourceRevisionAndBlankLines(t *testing.T) {
	const code = "package demo\r\n\r\n\r\nfunc Value() int {return 1}\r\n"
	root := goFixture(t, map[string]string{"a.go": code, "b.go": "package demo\n"})
	p := &plugin{client: &fakeCaller{workspace: root}}
	refresh := func() string {
		t.Helper()
		canonical, err := p.workspace(t.Context(), "", location{})
		if err != nil {
			t.Fatal(err)
		}
		pr, err := p.load(t.Context(), canonical, true)
		if err != nil {
			t.Fatal(err)
		}
		return pr.Revision
	}
	rev := refresh()
	if next := refresh(); next != rev {
		t.Fatal("unchanged workspace changed revision")
	}
	read := func(name string) (json.RawMessage, error) {
		return p.handleSource(t.Context(), request(t, "source", sourceRequest{Path: name, Revision: rev, Line: 2}))
	}
	raw, err := read("a.go")
	if err != nil {
		t.Fatal(err)
	}
	var src sourceResponse
	if err := json.Unmarshal(raw, &src); err != nil || src.Content != "\n\nfunc Value() int {return 1}" || src.End != 4 {
		t.Fatalf("source line numbers drifted: %s (%v)", raw, err)
	}
	// Same size, same timestamp, same declarations. Only the body changes.
	filename := filepath.Join(root, "a.go")
	st, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(strings.Replace(code, "1", "2", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filename, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := read("a.go"); pluginsdk.Code(err) != "code_snapshot_expired" {
		t.Fatalf("accepted changed source: %v", err)
	}
	if _, err := read("b.go"); err != nil {
		t.Fatalf("unrelated file is still valid: %v", err)
	}
	if rev == refresh() {
		t.Fatal("body-only edit left the revision unchanged")
	}
}

func TestConfigValidation(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)

	write(`{"backend":"invalid"}`)
	if _, err := readConfig(); err == nil {
		t.Fatal("accepted invalid backend")
	}
	write(`{"backend":"cgr","cgr_path":"relative/cgr"}`)
	if _, err := readConfig(); err == nil {
		t.Fatal("accepted relative cgr_path")
	}
	path := filepath.Join(dir, "cgr")
	valid, err := json.Marshal(config{Backend: "cgr", CGRPath: path})
	if err != nil {
		t.Fatal(err)
	}
	write(string(valid))
	cfg, err := readConfig()
	if err != nil || cfg.Backend != "cgr" || cfg.CGRPath != path {
		t.Fatalf("config = %+v, err = %v", cfg, err)
	}
}
