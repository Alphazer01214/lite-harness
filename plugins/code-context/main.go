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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
	client     caller
	cfg        config
	scans      pluginsdk.Limiter[string]
	drafts     pluginsdk.Limiter[string]
	mu         sync.Mutex
	recent     []*project
	refreshing []string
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
	sdk.Register(capability, "analyze", p.handleAnalyze)
	sdk.Register(capability, "source", p.handleSource)
	sdk.Register(capability, "draft", p.handleDraft)
	sdk.Register(capability, "info", p.handleInfo)
	sdk.Register(capability, "explore", p.handleQuery)
	sdk.Register(capability, "impact", p.handleQuery)
	sdk.Register(capability, "advise", p.handleAdvise)
	if err := sdk.Serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type location struct {
	Workspace string `json:"workspace"`
	SessionID string `json:"session_id"`
	HistoryID string `json:"history_id,omitempty"`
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
		if loc.HistoryID != "" && loc.HistoryID != resp.HistoryID {
			return "", pluginsdk.ErrCode("code_snapshot_expired", "会话历史已更新")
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
	changes   map[string][]symbolChange
	dirty     atomic.Bool
}

func (p *plugin) usesCGR(root string) bool {
	if p.cfg.Backend == "cgr" || p.cfg.Backend == "go" {
		return p.cfg.Backend == "cgr"
	}
	m, err := os.Lstat(filepath.Join(root, ".cgr", "manifest"))
	return err == nil && m.Mode().IsRegular()
}

func cgrBinaryCandidates() []string {
	if runtime.GOOS == "windows" {
		return []string{"cgr.exe", "cgr"}
	}
	return []string{"cgr", "cgr.exe"}
}

func findCGRBinaryInDir(dir string) string {
	for _, name := range cgrBinaryCandidates() {
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return ""
}

// resolveCGRBinary finds cgr bundled next to the plugin executable (or its
// launch directory) before falling back to PATH, so distributions can ship
// cgr.exe inside the plugin directory without configuring cgr_path.
func resolveCGRBinary() (string, error) {
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		if found := findCGRBinaryInDir(filepath.Dir(exe)); found != "" {
			return found, nil
		}
	}
	if wd, err := os.Getwd(); err == nil {
		if found := findCGRBinaryInDir(wd); found != "" {
			return found, nil
		}
	}
	return exec.LookPath("cgr")
}

func (p *plugin) cgrBinary() (string, error) {
	if p.cfg.CGRPath != "" {
		return p.cfg.CGRPath, nil
	}
	return resolveCGRBinary()
}

func (p *plugin) goFallback(ctx context.Context, root, reason string) (*snapshot, string, error) {
	s, err := analyzeGo(ctx, root)
	if err == nil && reason != "" {
		s.Warnings = append([]string{reason}, s.Warnings...)
	}
	return s, "go", err
}

func (p *plugin) cgrFailure(ctx context.Context, root string, cause error) (*snapshot, string, error) {
	if p.cfg.Backend == "cgr" || ctx.Err() != nil {
		return nil, "cgr", cause
	}
	return p.goFallback(ctx, root, "CodeGraph 不可用，已改用 Go 分析。"+cause.Error())
}

func (p *plugin) analyze(ctx context.Context, root string) (*snapshot, string, error) {
	if p.usesCGR(root) {
		bin, err := p.cgrBinary()
		if err == nil {
			if s, cgrErr := analyzeCGR(ctx, root, bin); cgrErr == nil {
				return s, "cgr", nil
			} else {
				err = cgrErr
			}
		}
		return p.cgrFailure(ctx, root, err)
	}
	s, err := analyzeGo(ctx, root)
	if err == nil && len(s.Packages) == 0 {
		if _, statErr := os.Lstat(filepath.Join(root, ".cgr", "manifest")); statErr != nil {
			s.Warnings = append([]string{"未发现 Go 代码，且工作区根目录没有 .cgr 索引；点击「分析」可由随包 cgr 建立索引并分析非 Go 项目。"}, s.Warnings...)
		}
	}
	return s, "go", err
}

// analyzeManual backs the explicit user analyze action. It may initialize or
// update the workspace's local CodeGraph index; initial snapshot loads and tool
// queries keep using analyze and stay read-only.
func (p *plugin) analyzeManual(ctx context.Context, root string) (*snapshot, string, error) {
	if p.cfg.Backend == "go" {
		return p.goFallback(ctx, root, "")
	}
	if p.cfg.Backend == "auto" && !p.usesCGR(root) {
		s, err := analyzeGo(ctx, root)
		if err != nil || len(s.Packages) > 0 || ctx.Err() != nil {
			return s, "go", err
		}
		// A non-Go workspace without an index: let the bundled cgr create one.
		bin, cgrErr := p.cgrBinary()
		var cgrSnap *snapshot
		if cgrErr == nil {
			cgrErr = syncCGRIndex(ctx, root, bin)
		}
		if cgrErr == nil {
			cgrSnap, cgrErr = analyzeCGR(ctx, root, bin)
		}
		if cgrErr == nil {
			return cgrSnap, "cgr", nil
		}
		if ctx.Err() != nil {
			return nil, "go", ctx.Err()
		}
		s.Warnings = append([]string{"CodeGraph 不可用，已改用 Go 分析。" + cgrErr.Error()}, s.Warnings...)
		return s, "go", nil
	}
	bin, err := p.cgrBinary()
	if err != nil {
		return p.cgrFailure(ctx, root, err)
	}
	if syncErr := syncCGRIndex(ctx, root, bin); syncErr != nil {
		if ctx.Err() != nil {
			return nil, "cgr", ctx.Err()
		}
		// Keep an existing readable index instead of discarding the map, but
		// surface the failed sync in the snapshot warnings.
		if s, cgrErr := analyzeCGR(ctx, root, bin); cgrErr == nil {
			s.Warnings = append([]string{"CodeGraph 索引同步失败，当前显示现有索引：" + syncErr.Error()}, s.Warnings...)
			return s, "cgr", nil
		}
		if p.cfg.Backend == "cgr" {
			return nil, "cgr", syncErr
		}
		return p.goFallback(ctx, root, "CodeGraph 索引同步失败，已改用 Go 分析。"+syncErr.Error())
	}
	s, err := analyzeCGR(ctx, root, bin)
	if err == nil {
		return s, "cgr", nil
	}
	return p.cgrFailure(ctx, root, err)
}

func (p *plugin) cached(root string) *project {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pr := range p.recent {
		if samePath(root, pr.Workspace) && !pr.dirty.Load() {
			return pr
		}
	}
	return nil
}

const snapshotTTL = 15 * time.Second

// Advice never queues behind analysis on the model path. A workspace may
// have at most one outstanding refresh, sharing the normal scan limiter.
func (p *plugin) warmGo(root string) {
	p.mu.Lock()
	if len(p.refreshing) >= 2 || slices.ContainsFunc(p.refreshing, func(s string) bool { return samePath(s, root) }) {
		p.mu.Unlock()
		return
	}
	p.refreshing = append(p.refreshing, root)
	p.mu.Unlock()
	go func() {
		defer func() {
			p.mu.Lock()
			p.refreshing = slices.DeleteFunc(p.refreshing, func(s string) bool { return samePath(s, root) })
			p.mu.Unlock()
		}()
		_, _ = p.loadProject(context.Background(), root, false, true, false)
	}()
}

func (p *plugin) load(ctx context.Context, root string, refresh bool) (*project, error) {
	return p.loadProject(ctx, root, refresh, false, false)
}

func (p *plugin) loadAnalyze(ctx context.Context, root string) (*project, error) {
	return p.loadProject(ctx, root, true, false, true)
}

func (p *plugin) loadProject(ctx context.Context, root string, refresh, goOnly, prepare bool) (*project, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	// Bound concurrent parse memory, including unrelated sessions in this instance.
	release, err := p.scans.Acquire(ctx, "analysis", 1)
	if err != nil {
		return nil, err
	}
	defer release()
	if !refresh {
		if old := p.cached(root); old != nil && time.Since(old.Created) < snapshotTTL {
			return old, nil
		}
	}
	var s *snapshot
	backend := "go"
	if goOnly {
		if p.usesCGR(root) {
			return nil, nil
		}
		s, err = analyzeGo(ctx, root)
	} else if prepare {
		s, backend, err = p.analyzeManual(ctx, root)
	} else {
		s, backend, err = p.analyze(ctx, root)
	}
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
	// All writes are serialized by scans. Keep expensive comparisons outside
	// the cache lock so that an advice lookup needn't wait for them.
	p.mu.Lock()
	previous := slices.Clone(p.recent)
	p.mu.Unlock()
	for _, old := range previous {
		if samePath(root, old.Workspace) && old.Backend == "go" && backend == "go" {
			pr.changes = changedSymbols(old, pr)
		}
	}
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

func (p *plugin) handleAnalyze(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var in location
	if err := pluginsdk.Decode(req, &in); err != nil {
		return nil, bad(err.Error())
	}
	root, err := p.workspace(ctx, req.ContextID, in)
	if err != nil {
		return nil, err
	}
	pr, err := p.loadAnalyze(ctx, root)
	if err != nil {
		return nil, err
	}
	return json.Marshal(pr)
}
