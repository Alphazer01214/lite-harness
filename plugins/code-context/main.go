package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const capability = "code-context"

type config struct {
	Backend string `json:"backend"`
	CGRPath string `json:"cgr_path"`
}

func readConfig() (config, error) {
	c := config{Backend: "auto"}
	b, err := os.ReadFile("config.json")
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	switch c.Backend {
	case "auto", "go", "cgr":
	default:
		return c, errors.New("code-context: backend must be auto, go or cgr")
	}
	if c.CGRPath != "" && !filepath.IsAbs(c.CGRPath) {
		return c, errors.New("code-context: cgr_path must be absolute")
	}
	return c, nil
}

type caller interface {
	CallInContext(context.Context, string, string, string, json.RawMessage) (json.RawMessage, error)
}

type plugin struct {
	client caller
	cfg    config
	scans  pluginsdk.Limiter[string]
	drafts pluginsdk.Limiter[string]
	mu     sync.Mutex
	recent []*project
}

func main() {
	cfg, err := readConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sdk := pluginsdk.NewPlugin(capability)
	p := &plugin{client: sdk, cfg: cfg}
	sdk.Register(capability, "snapshot", p.handleSnapshot)
	sdk.Register(capability, "source", p.handleSource)
	sdk.Register(capability, "draft", p.handleDraft)
	sdk.Register(capability, "info", p.handleInfo)
	sdk.Register(capability, "explore", p.handleQuery)
	sdk.Register(capability, "impact", p.handleQuery)
	if err := sdk.Serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type location struct {
	Workspace string `json:"workspace"`
	SessionID string `json:"session_id"`
}

func bad(message string) error { return pluginsdk.ErrCode(pluginsdk.CodeBadArguments, message) }
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// Resolve the active execution context through Session. Never take a directory
// or executable from a model's tool arguments.
func (p *plugin) workspace(ctx context.Context, ec string, loc location) (string, error) {
	var root string
	if loc.SessionID != "" {
		in, _ := json.Marshal(map[string]string{"session_id": loc.SessionID})
		raw, err := p.client.CallInContext(ctx, ec, "session", "info", in)
		if err != nil {
			return "", err
		}
		var resp location
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", err
		}
		root = resp.Workspace
	} else {
		raw, err := p.client.CallInContext(ctx, ec, "workspace", "list", json.RawMessage("{}"))
		if err != nil {
			return "", err
		}
		var resp struct {
			Workspaces []struct {
				Path string `json:"path"`
			} `json:"workspaces"`
			Selected string `json:"selected"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", err
		}
		want := loc.Workspace
		if want == "" {
			want = resp.Selected
		}
		for _, w := range resp.Workspaces {
			if samePath(w.Path, want) {
				root = w.Path
				break
			}
		}
	}
	if !filepath.IsAbs(root) || (loc.Workspace != "" && !samePath(root, loc.Workspace)) {
		return "", pluginsdk.ErrCode("code_workspace_invalid", "请选择已登记的工作区，且会话与工作区必须一致")
	}
	path, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", bad("工作区不是目录")
	}
	return path, nil
}

type project struct {
	*snapshot
	Workspace string    `json:"workspace"`
	Backend   string    `json:"backend"`
	Revision  string    `json:"revision"`
	Created   time.Time `json:"created"`
	graph     *graph
}

func (p *plugin) analyze(ctx context.Context, root string) (*snapshot, string, error) {
	indexed := false
	if m, err := os.Lstat(filepath.Join(root, ".cgr", "manifest")); err == nil && m.Mode().IsRegular() {
		indexed = true
	}
	var reason string
	if p.cfg.Backend == "cgr" || (indexed && p.cfg.Backend != "go") {
		bin := p.cfg.CGRPath
		var err error
		if bin == "" {
			bin, err = exec.LookPath("cgr")
		}
		if err == nil {
			var s *snapshot
			s, err = analyzeCGR(ctx, root, bin)
			if err == nil {
				return s, "cgr", nil
			}
		}
		if p.cfg.Backend == "cgr" || ctx.Err() != nil {
			return nil, "cgr", err
		}
		reason = "CodeGraph 不可用，已改用 Go 分析。" + err.Error()
	}
	s, err := analyzeGo(ctx, root)
	if err == nil && reason != "" {
		s.Warnings = append([]string{reason}, s.Warnings...)
	}
	return s, "go", err
}

func (p *plugin) cached(root string) *project {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pr := range p.recent {
		if samePath(root, pr.Workspace) {
			return pr
		}
	}
	return nil
}

func (p *plugin) load(ctx context.Context, root string, refresh bool) (*project, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	// Bound concurrent parse memory, including unrelated sessions in this instance.
	release, err := p.scans.Acquire(ctx, "analysis", 1)
	if err != nil {
		return nil, err
	}
	defer release()
	if !refresh {
		if old := p.cached(root); old != nil && time.Since(old.Created) < 15*time.Second {
			return old, nil
		}
	}
	s, backend, err := p.analyze(ctx, root)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if s.Packages == nil {
		s.Packages = []pkg{}
	}
	s.Name = filepath.Base(root)
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	if len(data) > 12<<20 {
		return nil, pluginsdk.ErrCode("code_snapshot_large", "结构数据超过 12 MiB，请选用更小的工作区")
	}
	// A body-only change can leave every exported AST field identical.
	h := sha256.New()
	h.Write([]byte(backend))
	h.Write(data)
	if err := json.NewEncoder(h).Encode(s.sources); err != nil {
		return nil, err
	}
	pr := &project{snapshot: s, Workspace: root, Backend: backend, Revision: fmt.Sprintf("%x", h.Sum(nil)), Created: time.Now(), graph: buildGraph(s)}
	p.mu.Lock()
	next := []*project{pr}
	for _, old := range p.recent {
		if !samePath(root, old.Workspace) {
			next = append(next, old)
			break
		}
	}
	p.recent = next
	p.mu.Unlock()
	return pr, nil
}

func (p *plugin) handleSnapshot(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var in struct {
		location
		Refresh bool `json:"refresh"`
	}
	if err := pluginsdk.Decode(req, &in); err != nil {
		return nil, bad(err.Error())
	}
	root, err := p.workspace(ctx, req.ContextID, in.location)
	if err != nil {
		return nil, err
	}
	pr, err := p.load(ctx, root, in.Refresh)
	if err != nil {
		return nil, err
	}
	return json.Marshal(pr)
}
