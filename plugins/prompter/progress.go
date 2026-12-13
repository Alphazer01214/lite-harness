package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func currentTurnFacts(facts []sessionFact) []sessionFact {
	for i := len(facts) - 1; i >= 0; i-- {
		if facts[i].Type == factTypeMessage && facts[i].Role == pluginsdk.RoleUser {
			return facts[i+1:]
		}
	}
	return facts
}

// 只比较最近四个完整工具步骤。并行的一组调用算一步，调用 ID 只用于配对。
type observation struct {
	name, args, text string
	truncated        bool
}

func repeatedObservations(facts []sessionFact) bool {
	var steps [4][]observation
	var results []*sessionFact
	n := 0
	for i := len(facts) - 1; i >= 0; i-- {
		f := &facts[i]
		if f.Type != factTypeMessage {
			continue
		}
		if f.Role == pluginsdk.RoleTool {
			if len(f.Files) > 0 || f.ToolCallID == "" {
				return false
			}
			results = append(results, f)
			continue
		}
		if f.Role != pluginsdk.RoleAssistant || len(results) == 0 || len(results) != len(f.ToolCalls) {
			return false
		}
		for j, call := range f.ToolCalls {
			result := results[len(results)-1-j]
			flags := toolFlags(result.Meta)
			if flags.IsError || result.ToolCallID != call.ID {
				return false
			}
			steps[n] = append(steps[n], observation{
				name: call.FunctionCall.Name, args: string(call.FunctionCall.Arguments),
				text: result.TextContent, truncated: flags.Truncated,
			})
		}
		results = results[:0]
		n++
		if n == 3 {
			if !sameObservations(steps[0], steps[2]) {
				return false
			}
			if sameObservations(steps[0], steps[1]) {
				return true
			}
		}
		if n == 4 {
			return sameObservations(steps[1], steps[3])
		}
	}
	return false
}

func sameObservations(a, b []observation) bool {
	return slices.EqualFunc(a, b, func(x, y observation) bool {
		return x.name == y.name && x.truncated == y.truncated && x.text == y.text &&
			(x.args == y.args || canonicalArguments(x.args) == canonicalArguments(y.args))
	})
}

// 只给出计划序号和结果计数，避免把工具输出或计划正文再次放入提示。
func evidenceHint(facts []sessionFact) string {
	var parts []string
	if plan := latestFact(facts, factTypePlan); plan != nil {
		var meta struct {
			Items []struct {
				Status string `json:"status"`
			} `json:"items"`
		}
		if json.Unmarshal(plan.Meta, &meta) == nil {
			var open []string
			for i, item := range meta.Items {
				if item.Status == "pending" || item.Status == "in_progress" {
					open = append(open, strconv.Itoa(i+1))
				}
			}
			if len(open) > 0 {
				parts = append(parts, "Plan items still marked unfinished: "+strings.Join(open, ", ")+". Reconcile each with the evidence and explain any remaining gaps.")
			}
		}
	}
	failed, truncated := 0, 0
	for i := len(facts) - 1; i >= 0; i-- {
		f := &facts[i]
		if f.Type != factTypeMessage {
			continue
		}
		if f.Role != pluginsdk.RoleTool {
			break
		}
		flags := toolFlags(f.Meta)
		if flags.IsError {
			failed++
		}
		if flags.Truncated {
			truncated++
		}
	}
	if failed+truncated > 0 {
		parts = append(parts, fmt.Sprintf("Latest tool step: %d failed, %d truncated. Limit claims to what the available results establish.", failed, truncated))
	}
	return strings.Join(parts, " ")
}
