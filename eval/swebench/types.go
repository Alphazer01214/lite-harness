// Package main 是 Multi-SWE-bench Go 的评测 runner（BENCHMARK.md 3.2 与 4.2）。
// 流程：金标校准 → 模型回合 → 判分，判分口径对齐官方 harness：
// 应用 test_patch 后跑 go test -count=1 ./...，fixed_tests 全绿且 p2p_tests 不红为通过。
package main

import (
	"encoding/json"
	"strings"
)

// Instance 是 Multi-SWE-bench 数据集一行（JSONL）。
type Instance struct {
	Org  string `json:"org"`
	Repo string `json:"repo"`
	// Number 是源 PR 编号。
	Number json.Number `json:"number"`
	State  string      `json:"state"`
	Title  string      `json:"title"`
	Body   string      `json:"body"`
	Base   struct {
		Label string `json:"label"`
		Ref   string `json:"ref"`
		Sha   string `json:"sha"`
	} `json:"base"`
	ResolvedIssues []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
	} `json:"resolved_issues"`
	FixPatch  string `json:"fix_patch"`
	TestPatch string `json:"test_patch"`
	// 四类测试名单：值为空对象，取键名。
	FixedTests map[string]json.RawMessage `json:"fixed_tests"`
	P2PTests   map[string]json.RawMessage `json:"p2p_tests"`
	F2PTests   map[string]json.RawMessage `json:"f2p_tests"`
	S2PTests   map[string]json.RawMessage `json:"s2p_tests"`
	N2PTests   map[string]json.RawMessage `json:"n2p_tests"`
	InstanceID string                    `json:"instance_id"`
	Hints      string                    `json:"hints"`
}

// TestMap 是一次测试运行的逐用例结果：name -> pass / fail / skip。
type TestMap map[string]string

// CheckResult 是 fixed 与 p2p 的核对结果。
// strict 口径对齐官方名单；adapted 口径以本机金标跑绿的 p2p 为锚，剔除平台性失败。
type CheckResult struct {
	FixedTotal    int      `json:"fixed_total"`
	FixedPass     int      `json:"fixed_pass"`
	P2PTotal      int      `json:"p2p_total"`
	P2PPass       int      `json:"p2p_pass"`
	AdaptedTotal  int      `json:"adapted_total"`
	AdaptedPass   int      `json:"adapted_pass"`
	Missing       []string `json:"missing,omitempty"`
	Failed        []string `json:"failed,omitempty"`
	OK            bool     `json:"ok"`
	AdaptedOK     bool     `json:"adapted_ok"`
}

// Check 核对一份测试结果。calPassed 为金标校准中跑绿的用例集合；
// 为 nil 时 adapted 退化为 strict。
func Check(results TestMap, inst *Instance, calPassed map[string]bool) CheckResult {
	out := CheckResult{}
	for name := range inst.FixedTests {
		out.FixedTotal++
		switch results[name] {
		case "pass":
			out.FixedPass++
		default:
			out.Missing = append(out.Missing, name)
			if results[name] == "fail" || results[name] == "skip" {
				out.Failed = append(out.Failed, name)
			}
		}
	}
	for name := range inst.P2PTests {
		out.P2PTotal++
		switch results[name] {
		case "pass":
			out.P2PPass++
		default:
			out.Missing = append(out.Missing, name)
			if results[name] == "fail" || results[name] == "skip" {
				out.Failed = append(out.Failed, name)
			}
		}
		if calPassed == nil || calPassed[name] {
			out.AdaptedTotal++
			if results[name] == "pass" {
				out.AdaptedPass++
			}
		}
	}
	out.OK = out.FixedPass == out.FixedTotal && out.P2PPass == out.P2PTotal && out.FixedTotal > 0
	out.AdaptedOK = out.FixedPass == out.FixedTotal && out.AdaptedPass == out.AdaptedTotal && out.FixedTotal > 0
	return out
}

// TestPatchFiles 解析 test_patch 触碰的文件路径。
func TestPatchFiles(patch string) []string {
	var files []string
	for _, line := range strings.Split(patch, "\n") {
		if strings.HasPrefix(line, "diff --git a/") {
			rest := strings.TrimPrefix(line, "diff --git a/")
			parts := strings.SplitN(rest, " b/", 2)
			if len(parts) == 2 {
				files = append(files, parts[1])
			}
		}
	}
	return files
}
