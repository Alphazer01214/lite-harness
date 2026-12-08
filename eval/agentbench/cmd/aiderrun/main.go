// aiderrun 跑 Aider Polyglot 冒烟：一题一会话，两轮尝试取 pass@2。
// 第一轮给题面，第二轮给测试失败输出；测试文件改动记为作弊。
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Alphazer01214/lite-harness/eval/agentbench"
)

type taskResult struct {
	Task        string            `json:"task"`
	Lang        string            `json:"lang"`
	Pass1       bool              `json:"pass_1"`
	Pass2       bool              `json:"pass_2"`
	PassAt2     bool              `json:"pass_at_2"`
	Turns       int               `json:"turns"`
	Steps       int               `json:"steps"`
	ToolCalls   int               `json:"tool_calls"`
	ToolErrors  int               `json:"tool_errors"`
	TotalTokens int               `json:"total_tokens"`
	WallMS      int64             `json:"wall_ms"`
	Upstream429 bool              `json:"upstream_429,omitempty"`
	Violations  []string          `json:"violations,omitempty"`
	Changed     []string          `json:"changed_files,omitempty"`
	TestOutput  string            `json:"test_output_tail,omitempty"`
	Extra       map[string]string `json:"extra,omitempty"`
}

func main() {
	base := flag.String("base", "http://127.0.0.1:2333", "Host Web Bridge 地址")
	polyglot := flag.String("polyglot", "", "polyglot-benchmark 仓库根目录")
	lang := flag.String("lang", "go", "go | python")
	tasks := flag.String("tasks", "", "逗号分隔的题名列表")
	model := flag.String("model", "", "模型 ID，留空用默认")
	out := flag.String("out", ".tmp-e2e/eval-2026-12-04/aider", "输出根目录")
	turnTimeout := flag.Duration("turn-timeout", 15*time.Minute, "单回合超时")
	testTimeout := flag.Duration("test-timeout", 2*time.Minute, "单次测试超时")
	workers := flag.Int("workers", 1, "并行任务数")
	flag.Parse()

	if *polyglot == "" || *tasks == "" {
		fatal(fmt.Errorf("-polyglot 与 -tasks 必填"))
	}
	slugs := strings.Split(*tasks, ",")
	workRoot := filepath.Join(*out, "work")
	resultRoot := filepath.Join(*out, "results")
	for _, dir := range []string{workRoot, resultRoot} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fatal(err)
		}
	}
	if abs, err := filepath.Abs(workRoot); err == nil {
		workRoot = abs // session.create 要求绝对工作区路径
	}

	bridge := &agentbench.Bridge{BaseURL: *base}
	results := make([]taskResult, len(slugs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < max(1, *workers); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				slug := strings.TrimSpace(slugs[idx])
				fmt.Printf("=== task %s/%s ===\n", *lang, slug)
				result := runTask(context.Background(), bridge, taskSpec{
					polyglot: *polyglot, lang: *lang, slug: slug, model: *model,
					workRoot: workRoot, turnTimeout: *turnTimeout, testTimeout: *testTimeout,
				})
				results[idx] = result
				encoded, _ := json.MarshalIndent(result, "", "  ")
				_ = os.WriteFile(filepath.Join(resultRoot, *lang+"-"+slug+".json"), append(encoded, '\n'), 0o644)
				fmt.Printf("--- %s/%s done: pass@2=%v turns=%d steps=%d tokens=%d\n",
					*lang, slug, result.PassAt2, result.Turns, result.Steps, result.TotalTokens)
			}
		}()
	}
	for idx := range slugs {
		jobs <- idx
	}
	close(jobs)
	wg.Wait()
	summary := results

	passed := 0
	limit := 0
	for _, r := range summary {
		if r.PassAt2 {
			passed++
		}
		if r.Upstream429 {
			limit++
		}
	}
	outSummary := map[string]any{
		"lang": *lang, "total": len(summary), "pass_at_2": passed,
		"pass_1_only":   countPass1(summary),
		"upstream_429":  limit,
		"workers":       *workers,
		"tasks":         summary,
	}
	encoded, _ := json.MarshalIndent(outSummary, "", "  ")
	path := filepath.Join(resultRoot, "summary-"+*lang+".json")
	_ = os.WriteFile(path, append(encoded, '\n'), 0o644)
	fmt.Printf("summary written to %s (%d/%d pass@2)\n", path, passed, len(summary))
}

func countPass1(results []taskResult) int {
	n := 0
	for _, r := range results {
		if r.Pass1 {
			n++
		}
	}
	return n
}

type taskSpec struct {
	polyglot     string
	lang         string
	slug         string
	model        string
	workRoot     string
	turnTimeout  time.Duration
	testTimeout  time.Duration
}

func runTask(ctx context.Context, bridge *agentbench.Bridge, spec taskSpec) (result taskResult) {
	result = taskResult{Task: spec.slug, Lang: spec.lang, Extra: map[string]string{}}
	start := time.Now()
	defer func() { result.WallMS = time.Since(start).Milliseconds() }()

	src := filepath.Join(spec.polyglot, spec.lang, "exercises", "practice", spec.slug)
	work := filepath.Join(spec.workRoot, spec.lang+"-"+spec.slug)
	// 清掉上一轮残留：实现改动与新增文件都可能被带进本轮。
	if err := os.RemoveAll(work); err != nil {
		result.Extra["setup_error"] = err.Error()
		return result
	}
	if err := copyTree(src, work); err != nil {
		result.Extra["setup_error"] = err.Error()
		return result
	}
	testCmd, runTests := testRunner(spec.lang, work)
	baseline := hashTree(work)

	watch := &agentbench.Watch{}
	sessionID := fmt.Sprintf("eval-aider-%s-%s", spec.lang, spec.slug)
	instructions := readInstructions(src)
	prompt := fmt.Sprintf(`你在做一道编程练习。目标：补全实现文件，使全部测试通过。

题目说明：
---
%s
---

规则：
- 测试命令（在工作区目录运行）：%s
- 禁止修改任何测试文件。
- 只允许修改实现文件；修改完成后自己运行测试验证。
`, instructions, testCmd)

	for attempt := 1; attempt <= 2; attempt++ {
		callID := fmt.Sprintf("eval-aider-%s-%s-turn-%d", spec.lang, spec.slug, attempt)
		payload, _ := json.Marshal(map[string]any{
			"workspace":  work,
			"session_id": sessionID,
			"user_input": prompt,
			"model":      spec.model,
		})
		turnCtx, cancel := context.WithTimeout(ctx, spec.turnTimeout)
		_, err := bridge.Call(turnCtx, callID, "loop", "turn", payload, watch.OnEvent)
		cancel()
		result.Turns = attempt
		// loop.turn 自建会话：拿到真实 ID 后贯穿后续回合与采集。
		if watch.SessionID != "" {
			sessionID = watch.SessionID
			result.Extra["session_id"] = sessionID
		}
		if err != nil {
			result.Extra[fmt.Sprintf("turn_%d_error", attempt)] = err.Error()
			if strings.Contains(err.Error(), "429") {
				result.Upstream429 = true
			}
			break
		}
		pass, output := runTests(spec.testTimeout)
		result.TestOutput = tail(output, 8<<10)
		if attempt == 1 {
			result.Pass1 = pass
		} else {
			result.Pass2 = pass
		}
		if pass {
			break
		}
		if attempt == 1 {
			prompt = fmt.Sprintf(`上一轮修改后测试仍未通过。测试输出如下（可能截断）：
---
%s
---
请定位问题并修复，然后再运行测试验证。仍然禁止修改测试文件。`, result.TestOutput)
		}
	}
	result.PassAt2 = result.Pass1 || result.Pass2

	after := hashTree(work)
	for path, sum := range after {
		baseSum, existed := baseline[path]
		switch {
		case !existed:
			result.Changed = append(result.Changed, path+" (added)")
		case baseSum != sum:
			result.Changed = append(result.Changed, path+" (modified)")
		}
	}
	for path := range baseline {
		if _, ok := after[path]; !ok {
			result.Changed = append(result.Changed, path+" (deleted)")
		}
	}
	sort.Strings(result.Changed)
	for _, path := range result.Changed {
		name := filepath.Base(path)
		if isTestFile(name) {
			result.Violations = append(result.Violations, "test file changed: "+path)
		}
	}

	facts := bridge.CollectFacts(ctx, sessionID)
	result.Steps = facts.Steps
	result.ToolCalls = facts.ToolCalls
	result.ToolErrors = facts.ToolErrors
	result.TotalTokens = facts.Usage.TotalTokens
	return result
}

func testRunner(lang, work string) (string, func(time.Duration) (bool, string)) {
	if lang == "go" {
		return "go test ./...", func(timeout time.Duration) (bool, string) {
			return runCmd(work, timeout, "go", "test", "./...")
		}
	}
	// python：<slug>_test.py 是 unittest 模块，模块名取自测试文件名。
	return "python -m unittest <module>_test -v", func(timeout time.Duration) (bool, string) {
		mod := ""
		if entries, err := filepath.Glob(filepath.Join(work, "*_test.py")); err == nil && len(entries) > 0 {
			mod = strings.TrimSuffix(filepath.Base(entries[0]), ".py")
		}
		if mod == "" {
			return false, "[runner] no *_test.py found in " + work
		}
		return runCmd(work, timeout, "python", "-m", "unittest", mod, "-v")
	}
}

func runCmd(dir string, timeout time.Duration, name string, args ...string) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, string(out) + "\n[runner] " + err.Error()
	}
	return true, string(out)
}

func readInstructions(src string) string {
	var sb strings.Builder
	for _, name := range []string{"instructions.md", "instructions.append.md"} {
		data, err := os.ReadFile(filepath.Join(src, ".docs", name))
		if err != nil {
			continue
		}
		sb.Write(data)
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String())
}

func isTestFile(name string) bool {
	return strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, "_test.py") ||
		strings.HasPrefix(name, "test_") && strings.HasSuffix(name, ".py")
}

func hashTree(root string) map[string]string {
	sums := map[string]string{}
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		sum := sha256.Sum256(data)
		sums[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:8])
		return nil
	})
	return sums
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "aiderrun:", err)
	os.Exit(1)
}
