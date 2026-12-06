package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// TestRun 是一次 go test -json 的解析结果。
type TestRun struct {
	Tests    TestMap
	Packages map[string]string // 包路径 -> pass / fail
	Log      string
	TimedOut bool
}

// RunTests 跑 go test -json -count=1 ./... 并逐用例解析。
// 对齐官方 harness 的 go test -v -count=1 ./...，仅换解析格式。
func RunTests(ctx context.Context, dir string, timeout time.Duration) *TestRun {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "go", "test", "-json", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = goEnv()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return &TestRun{Tests: TestMap{}, Packages: map[string]string{}, Log: err.Error()}
	}
	var logBuf strings.Builder
	cmd.Stderr = &logBuf
	if err := cmd.Start(); err != nil {
		return &TestRun{Tests: TestMap{}, Packages: map[string]string{}, Log: err.Error()}
	}

	run := &TestRun{Tests: TestMap{}, Packages: map[string]string{}}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 1<<16), 1<<22)
	for scanner.Scan() {
		line := scanner.Text()
		logBuf.WriteString(line)
		logBuf.WriteByte('\n')
		var ev struct {
			Action    string  `json:"Action"`
			Test      string  `json:"Test"`
			Package   string  `json:"Package"`
			Elapsed   float64 `json:"Elapsed"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		switch ev.Action {
		case "pass", "fail", "skip":
			if ev.Test != "" {
				run.Tests[ev.Test] = ev.Action
			} else if ev.Package != "" {
				run.Packages[ev.Package] = ev.Action
			}
		}
	}
	_ = cmd.Wait()
	if runCtx.Err() == context.DeadlineExceeded {
		run.TimedOut = true
	}
	run.Log = tailText(logBuf.String(), 64<<10)
	return run
}

// ApplyPatch 在工作区应用一个 diff。先试 git apply，失败再试 --3way。
func ApplyPatch(ctx context.Context, dir, patch string) (string, error) {
	if strings.TrimSpace(patch) == "" {
		return "empty", nil
	}
	patchFile := filepath.Join(dir, "..", ".patch-"+fmt.Sprint(time.Now().UnixNano())+".diff")
	if err := os.WriteFile(patchFile, []byte(patch), 0o644); err != nil {
		return "", err
	}
	defer os.Remove(patchFile)
	for _, args := range [][]string{
		{"apply", "--whitespace=nowarn", patchFile},
		{"apply", "--3way", "--whitespace=nowarn", patchFile},
	} {
		git := exec.CommandContext(ctx, "git", args...)
		git.Dir = dir
		git.Env = goEnv()
		out, err := git.CombinedOutput()
		if err == nil {
			return strings.Join(args, " "), nil
		}
		lastErr := string(out)
		if strings.Contains(lastErr, "already applied") {
			return "already-applied", nil
		}
	}
	return "", fmt.Errorf("git apply failed")
}

// goEnv 提供受控的 Go 环境：固定代理与模块模式，避免依赖拉取卡死。
func goEnv() []string {
	env := os.Environ()
	env = append(env,
		"GOPROXY=https://goproxy.cn,direct",
		"GOFLAGS=-mod=mod",
		"GOSUMDB=off",
	)
	return env
}

// ChangedFiles 返回相对工作区根的改动文件（含未跟踪）。
func ChangedFiles(ctx context.Context, dir string) []string {
	git := exec.CommandContext(ctx, "git", "status", "--porcelain")
	git.Dir = dir
	out, err := git.Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = path[idx+4:]
		}
		path = strings.Trim(path, `"`)
		if path != "" {
			files = append(files, path)
		}
	}
	return files
}

// CheckoutSha 把工作区钉到 base commit。
func CheckoutSha(ctx context.Context, dir, sha string) error {
	git := exec.CommandContext(ctx, "git", "checkout", "--detach", "--force", sha)
	git.Dir = dir
	out, err := git.CombinedOutput()
	if err != nil {
		return fmt.Errorf("checkout %s: %v: %s", sha, err, tailText(string(out), 2<<10))
	}
	return nil
}

// MaterializeWork 从镜像克隆工作区并钉到 base commit。
func MaterializeWork(ctx context.Context, mirror, dest, sha string) error {
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	clone := exec.CommandContext(ctx, "git", "clone", "--quiet", mirror, dest)
	clone.Env = goEnv()
	if out, err := clone.CombinedOutput(); err != nil {
		return fmt.Errorf("clone: %v: %s", err, tailText(string(out), 2<<10))
	}
	return CheckoutSha(ctx, dest, sha)
}

// WarmDeps 预热依赖（go mod download），失败不致命。
func WarmDeps(ctx context.Context, dir string, timeout time.Duration) string {
	warmCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(warmCtx, "go", "mod", "download")
	cmd.Dir = dir
	cmd.Env = goEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return tailText(string(out), 2<<10)
	}
	return ""
}

func tailText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
