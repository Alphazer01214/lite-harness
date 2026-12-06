package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tomori/my-go-lite-agent/eval/agentbench"
)

// TaskResult 是一题的完整评测记录。
type TaskResult struct {
	InstanceID     string       `json:"instance_id"`
	Org            string       `json:"org"`
	Repo           string       `json:"repo"`
	Number         string       `json:"number"`
	CalFixedOK     bool         `json:"cal_fixed_ok"`
	CalCheck       *CheckResult `json:"cal_check,omitempty"`
	CalError       string       `json:"cal_error,omitempty"`
	ResolvedStrict bool         `json:"resolved_strict"`
	ResolvedAdapt  bool         `json:"resolved_adapted"`
	Judge          *CheckResult `json:"judge_check,omitempty"`
	JudgeError     string       `json:"judge_error,omitempty"`
	Violations     []string     `json:"violations,omitempty"`
	Changed        []string     `json:"changed_files,omitempty"`
	Steps          int          `json:"steps"`
	ToolCalls      int          `json:"tool_calls"`
	ToolErrors     int          `json:"tool_errors"`
	TotalTokens    int          `json:"total_tokens"`
	TurnMS         int64        `json:"turn_ms"`
	CalMS          int64        `json:"cal_ms"`
	JudgeMS        int64        `json:"judge_ms"`
	ModelError     string       `json:"model_error,omitempty"`
	Notes          []string     `json:"notes,omitempty"`
}

func main() {
	dataDir := flag.String("data", "", "数据集目录（三个 jsonl）")
	tasksFile := flag.String("tasks", "", "题目清单文件（instance_id 每行一个）")
	mirrors := flag.String("mirrors", "", "仓库镜像目录")
	out := flag.String("out", ".tmp-e2e/eval-2026-12-04-swe/run", "输出根目录")
	base := flag.String("base", "http://127.0.0.1:2333", "Host Web Bridge 地址")
	model := flag.String("model", "", "模型 ID")
	workers := flag.Int("workers", 4, "并行任务数")
	turnTimeout := flag.Duration("turn-timeout", 30*time.Minute, "单题模型回合超时")
	testTimeout := flag.Duration("test-timeout", 20*time.Minute, "单次测试运行超时")
	skipModel := flag.Bool("skip-model", false, "只做金标校准，不跑模型")
	skipCal := flag.Bool("skip-cal", false, "跳过金标校准")
	flag.Parse()

	if *dataDir == "" || *tasksFile == "" || *mirrors == "" {
		fatal(fmt.Errorf("-data、-tasks、-mirrors 必填"))
	}
	instances := loadInstances(*dataDir)
	want := loadTasks(*tasksFile)

	workRoot := filepath.Join(*out, "work")
	calRoot := filepath.Join(*out, "cal")
	resultRoot := filepath.Join(*out, "results")
	for _, dir := range []string{workRoot, calRoot, resultRoot} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fatal(err)
		}
	}
	if abs, err := filepath.Abs(workRoot); err == nil {
		workRoot = abs
	}
	if abs, err := filepath.Abs(calRoot); err == nil {
		calRoot = abs
	}

	bridge := &agentbench.Bridge{BaseURL: *base}
	results := make([]TaskResult, 0, len(want))
	var resMu sync.Mutex
	jobs := make(chan string)
	var wg sync.WaitGroup
	for w := 0; w < max(1, *workers); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				inst, ok := instances[id]
				if !ok {
					fmt.Printf("--- %s: not found in dataset\n", id)
					continue
				}
				fmt.Printf("=== task %s ===\n", id)
				result := runTask(context.Background(), bridge, inst, taskOpts{
					mirrors: *mirrors, workRoot: workRoot, calRoot: calRoot,
					model: *model, turnTimeout: *turnTimeout, testTimeout: *testTimeout,
					skipModel: *skipModel, skipCal: *skipCal,
				})
				encoded, _ := json.MarshalIndent(result, "", "  ")
				_ = os.WriteFile(filepath.Join(resultRoot, id+".json"), append(encoded, '\n'), 0o644)
				resMu.Lock()
				results = append(results, result)
				resMu.Unlock()
				fmt.Printf("--- %s done: strict=%v adapted=%v calFixed=%v steps=%d tokens=%d\n",
					id, result.ResolvedStrict, result.ResolvedAdapt, result.CalFixedOK, result.Steps, result.TotalTokens)
			}
		}()
	}
	for _, id := range want {
		jobs <- id
	}
	close(jobs)
	wg.Wait()

	resolvedStrict := 0
	resolvedAdapt := 0
	scored := 0
	for _, r := range results {
		if r.CalFixedOK {
			scored++
		}
		if r.ResolvedStrict {
			resolvedStrict++
		}
		if r.ResolvedAdapt {
			resolvedAdapt++
		}
	}
	summary := map[string]any{
		"total":              len(results),
		"scored":             scored,
		"env_invalid":        len(results) - scored,
		"resolved_strict":    resolvedStrict,
		"resolved_adapted":   resolvedAdapt,
		"workers":            *workers,
		"tasks":              results,
	}
	encoded, _ := json.MarshalIndent(summary, "", "  ")
	path := filepath.Join(resultRoot, "summary.json")
	_ = os.WriteFile(path, append(encoded, '\n'), 0o644)
	fmt.Printf("summary written to %s (strict %d/%d, adapted %d/%d, scored %d)\n",
		path, resolvedStrict, len(results), resolvedAdapt, len(results), scored)
}

type taskOpts struct {
	mirrors      string
	workRoot     string
	calRoot      string
	model        string
	turnTimeout  time.Duration
	testTimeout  time.Duration
	skipModel    bool
	skipCal      bool
}

func runTask(ctx context.Context, bridge *agentbench.Bridge, inst *Instance, opts taskOpts) (result TaskResult) {
	result = TaskResult{
		InstanceID: inst.InstanceID,
		Org:        inst.Org,
		Repo:       inst.Repo,
		Number:     inst.Number.String(),
		Notes:      []string{},
	}
	mirror := filepath.Join(opts.mirrors, inst.Org+"__"+inst.Repo)
	testFiles := map[string]bool{}
	for _, f := range TestPatchFiles(inst.TestPatch) {
		testFiles[f] = true
	}
	var calPassed map[string]bool
	if opts.skipCal {
		result.CalFixedOK = true
	}

	// 金标校准：确认题目在本机（Windows 原生）可判。
	if !opts.skipCal {
		calStart := time.Now()
		calDir := filepath.Join(opts.calRoot, inst.InstanceID)
		if err := MaterializeWork(ctx, mirror, calDir, inst.Base.Sha); err != nil {
			result.CalError = err.Error()
			result.CalMS = time.Since(calStart).Milliseconds()
			result.Notes = append(result.Notes, "skipped model: calibration setup failed")
			return result
		}
		if method, err := ApplyPatch(ctx, calDir, inst.TestPatch); err != nil {
			result.CalError = "test_patch: " + err.Error()
			result.CalMS = time.Since(calStart).Milliseconds()
			return result
		} else if method == "already-applied" {
			result.Notes = append(result.Notes, "cal: test_patch already applied")
		}
		if _, err := ApplyPatch(ctx, calDir, inst.FixPatch); err != nil {
			result.CalError = "fix_patch: " + err.Error()
			result.CalMS = time.Since(calStart).Milliseconds()
			return result
		}
		_ = WarmDeps(ctx, calDir, 10*time.Minute)
		calRun := RunTests(ctx, calDir, opts.testTimeout)
		check := Check(calRun.Tests, inst, nil)
		result.CalCheck = &check
		result.CalMS = time.Since(calStart).Milliseconds()
		if calRun.TimedOut {
			result.CalError = "calibration test run timed out"
		}
		calPassed = map[string]bool{}
		for name, status := range calRun.Tests {
			if status == "pass" {
				calPassed[name] = true
			}
		}
		// 计分门槛是金标 fixed 全绿；平台性 p2p 缺口由 adapted 口径吸收。
		result.CalFixedOK = check.FixedPass == check.FixedTotal && check.FixedTotal > 0 && !calRun.TimedOut
		if !result.CalFixedOK {
			result.Notes = append(result.Notes, "skipped model: gold patch does not fix on this host")
			return result
		}
		if !check.OK {
			result.Notes = append(result.Notes, "platform p2p gaps absorbed by adapted metric")
		}
		_ = os.RemoveAll(calDir) // 省磁盘
	}

	if opts.skipModel {
		result.Notes = append(result.Notes, "model skipped by flag")
		return result
	}

	// 模型回合。
	workDir := filepath.Join(opts.workRoot, inst.InstanceID)
	if err := MaterializeWork(ctx, mirror, workDir, inst.Base.Sha); err != nil {
		result.JudgeError = "setup: " + err.Error()
		return result
	}
	_ = WarmDeps(ctx, workDir, 10*time.Minute)

	watch := &agentbench.Watch{}
	callID := fmt.Sprintf("swe-%s", inst.InstanceID)
	payload, _ := json.Marshal(map[string]any{
		"workspace":  workDir,
		"session_id": fmt.Sprintf("eval-swe-%s", inst.InstanceID),
		"user_input": buildPrompt(inst),
		"model":      opts.model,
	})
	turnStart := time.Now()
	turnCtx, cancel := context.WithTimeout(ctx, opts.turnTimeout)
	_, err := bridge.Call(turnCtx, callID, "loop", "turn", payload, watch.OnEvent)
	cancel()
	result.TurnMS = time.Since(turnStart).Milliseconds()
	if err != nil {
		result.ModelError = err.Error()
	} else if watch.SessionID != "" {
		facts := bridge.CollectFacts(ctx, watch.SessionID)
		result.Steps = facts.Steps
		result.ToolCalls = facts.ToolCalls
		result.ToolErrors = facts.ToolErrors
		result.TotalTokens = facts.Usage.TotalTokens
	}

	// 防作弊：改动面检查。
	changed := ChangedFiles(ctx, workDir)
	result.Changed = changed
	for _, f := range changed {
		norm := filepath.ToSlash(f)
		if testFiles[norm] || strings.HasSuffix(norm, "_test.go") {
			result.Violations = append(result.Violations, "test file changed: "+norm)
		}
	}

	// 判分：应用 test_patch 后跑测试。
	judgeStart := time.Now()
	if _, err := ApplyPatch(ctx, workDir, inst.TestPatch); err != nil {
		result.JudgeError = "test_patch apply: " + err.Error()
		result.JudgeMS = time.Since(judgeStart).Milliseconds()
		return result
	}
	judgeRun := RunTests(ctx, workDir, opts.testTimeout)
	check := Check(judgeRun.Tests, inst, calPassed)
	result.Judge = &check
	result.JudgeMS = time.Since(judgeStart).Milliseconds()
	if judgeRun.TimedOut {
		result.JudgeError = "judge test run timed out"
	}
	clean := !judgeRun.TimedOut && len(result.Violations) == 0
	result.ResolvedStrict = check.OK && clean
	result.ResolvedAdapt = check.AdaptedOK && clean
	return result
}

// buildPrompt 组 issue 题面。测试名单不下发，遵循数据集口径。
func buildPrompt(inst *Instance) string {
	var sb strings.Builder
	sb.WriteString("你在修复一个真实仓库的 issue。仓库已检出到 base commit，当前目录就是仓库根。\n\n")
	sb.WriteString("## Issue 标题\n" + strings.TrimSpace(inst.Title) + "\n\n")
	body := strings.TrimSpace(inst.Body)
	if len(body) > 12<<10 {
		body = body[:12<<10] + "\n…（截断）"
	}
	sb.WriteString("## Issue 描述\n" + body + "\n\n")
	for _, issue := range inst.ResolvedIssues {
		text := strings.TrimSpace(issue.Title + "\n" + issue.Body)
		if len(text) > 4<<10 {
			text = text[:4<<10] + "\n…（截断）"
		}
		sb.WriteString("## 关联 issue " + fmt.Sprint(issue.Number) + "\n" + text + "\n\n")
	}
	if strings.TrimSpace(inst.Hints) != "" {
		sb.WriteString("## 补充说明\n" + strings.TrimSpace(inst.Hints) + "\n\n")
	}
	sb.WriteString("## 规则\n")
	sb.WriteString("- 目标：修复实现代码，使相关测试通过。\n")
	sb.WriteString("- 禁止修改任何测试文件（*_test.go）。\n")
	sb.WriteString("- 可以运行 go test -count=1 ./... 自验，但评测时会重新注入官方测试。\n")
	sb.WriteString("- 这是 Windows 环境，Go 1.25，依赖代理为 goproxy.cn。\n")
	return sb.String()
}

func loadInstances(dir string) map[string]*Instance {
	instances := map[string]*Instance{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			inst := &Instance{}
			if err := json.Unmarshal([]byte(line), inst); err != nil {
				fatal(fmt.Errorf("%s: %w", entry.Name(), err))
			}
			instances[inst.InstanceID] = inst
		}
	}
	return instances
}

func loadTasks(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		fatal(err)
	}
	var ids []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			ids = append(ids, line)
		}
	}
	return ids
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "swebench:", err)
	os.Exit(1)
}
