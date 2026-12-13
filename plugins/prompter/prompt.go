package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type renderedSection struct {
	order int
	name  string
	text  string
}

const planPolicy = `## Task plan

- For multi-step tasks, call update_plan before the first tool call. Each item must be a requirement or deliverable from the user request.
- Update item status as work completes; keep pending items visible.
- After each status change, write one short user-visible progress line.
- Before the final answer, verify every item is completed or explain what remains.
- If update_plan is unavailable, keep the checklist in your visible reply.`

const acceptancePolicy = `## Stages and acceptance

- Turn every explicit requirement and requested artifact into an acceptance check before starting.
- Work in stages: inspect, implement, verify, then deliver. Do not treat a stage as done without evidence from this session.
- Before the final answer, walk the acceptance list; report anything unfinished or blocked instead of implying success.`

const toolDisciplinePolicy = `## Tool discipline

- Only call tools from the provided catalog. A method-not-found, unsupported, or missing-tool error means the capability is unavailable: switch approach instead of retrying it.
- Never repeat an identical failing call. Change the arguments, the tool, or the approach.
- file_read reads both text and images; an image read returns the image as an attachment. Never use a browser, HTML, or a self-built preview window to inspect an image file.
- Prefer structured tool arguments over shell quoting, and keep command timeouts bounded.`

const visualVerificationPolicy = `## Visual verification

- For visual deliverables, verify with a screenshot that you can actually see; inspect it before claiming success.
- To inspect an existing image file, call file_read with its path; the image is attached to the result. Do not open it in a browser, HTML, or a preview window.
- If images are unavailable to you (non-vision model or no image-returning tool), verify with deterministic text or state checks and say which visual checks were skipped.`

const environmentDiscoveryPolicy = `## Environment discovery

- Inspect the workspace before searching the machine, and reuse paths you already found.
- Use targeted checks (PATH, known install directories) with short timeouts; avoid recursive whole-disk scans such as where /r C:\.
- If a command fails because of quoting or shell syntax, change the invocation form instead of retrying the same string.`

const guiAutomationPolicy = `## GUI automation

- Use window handles returned by the tool call that created them; handles can change between calls.
- Prefer a window or region screenshot over the full desktop, and confirm the target window is foreground before clicking.
- Pass screenshot-relative coordinates with the tool's mapping flag instead of guessing absolute screen positions.
- GUI child processes are reaped when a tool call ends. Use detach=true when an app must keep running across calls; otherwise launch, drive, and capture in one call.
- To inspect a saved image, call file_read on its path. Do not launch a viewer window and screenshot it.
- After a window error, re-list windows instead of retrying a stale handle.`

// runtimeHints 是由调用方（agent）传入的运行时提示摘要，prompter 只负责措辞，
// 不感知具体工具或插件。
type runtimeHints struct {
	// ModelVision 为 nil 表示无法确定；false 时明确告诉模型图片不可见，
	// 避免它改用浏览器或 HTML 继续尝试“看图”。
	ModelVision *bool
}

// Agent 在步数上限处不会再执行工具，因此最后一步只整理已有证据。
func isFinalStep(budget *streamBudget) bool {
	return budget != nil && budget.MaxSteps > 0 && budget.Step >= budget.MaxSteps
}

func appendStepHints(messages []pluginsdk.ChatMessage, budget *streamBudget, facts []sessionFact) []pluginsdk.ChatMessage {
	recent := currentTurnFacts(facts)
	if isFinalStep(budget) {
		text := "Final response only. No further tools are available. Answer the user's request using the recorded results. Check each requested deliverable against actual evidence. Distinguish verified results from attempted, failed or unverified work. State any blocker and what remains. Do not claim that a planned or missing tool result succeeded."
		if evidence := evidenceHint(recent); evidence != "" {
			text += " " + evidence
		}
		return append(messages, pluginsdk.ChatMessage{Role: pluginsdk.RoleUser, Text: "<harness_checkpoint>" + text + "</harness_checkpoint>"})
	}
	checkpoint := ""
	if budget != nil {
		checkpoint = budget.Checkpoint
	}
	messages = appendHarnessHints(messages, checkpoint, failureGuardSummary(facts))
	var advice []string
	if repeatedObservations(recent) {
		advice = append(advice, "Recent calls repeated with unchanged text results. Reuse the evidence. If more is needed, narrow the query or try a different check. For intentional polling, wait for a meaningful change and bound the wait.")
	}
	if budget != nil && budget.Step > 0 && budget.Step == budget.MaxSteps-1 {
		advice = append(advice, "This is the last step with tools. Prioritize the outstanding deliverable or a decisive verification. The next step can only report results.", evidenceHint(recent))
	}
	if len(advice) > 0 {
		messages = append(messages, pluginsdk.ChatMessage{
			Role: pluginsdk.RoleUser, Text: "<harness_checkpoint>" + strings.TrimSpace(strings.Join(advice, " ")) + "</harness_checkpoint>",
		})
	}
	return messages
}

// appendHarnessHints adds per-request hints as transient user messages. They are
// not persisted as facts, so checkpoints and failure guards do not rewrite the
// runtime context or pollute the session history.
func appendHarnessHints(messages []pluginsdk.ChatMessage, checkpoint, failureGuard string) []pluginsdk.ChatMessage {
	if text := renderCheckpoint(checkpoint); text != "" {
		messages = append(messages, pluginsdk.ChatMessage{
			Role: pluginsdk.RoleUser,
			Text: "<harness_checkpoint>\n" + text + "\n</harness_checkpoint>",
		})
	}
	if text := renderFailureGuard(failureGuard); text != "" {
		messages = append(messages, pluginsdk.ChatMessage{
			Role: pluginsdk.RoleUser,
			Text: "<harness_failure_guard>\n" + text + "\n</harness_failure_guard>",
		})
	}
	return messages
}

func renderVision(vision *bool) string {
	if vision == nil {
		return ""
	}
	if *vision {
		return "## Vision\n\n- Tool images are attached to your context and visible to you; inspect them directly.\n- The session UI displays tool images to the user. Do not open local image files in a browser or through HTML."
	}
	return "## Vision\n\n- You cannot see images in this session: tool images are removed before they reach you.\n- The session UI still displays those images to the user. Do not try to view them through a browser, HTML, or another screenshot tool.\n- Verify with text or state checks, or ask the user to check the image."
}

func renderCheckpoint(reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ""
	}
	return "## Checkpoint\n\n" + reason + ". Before the next action: update the plan, tell the user in one line what is done and what remains, and choose the highest-value next step. If recent attempts failed, change approach. Near the budget limit, stop exploring and deliver or report the blocker."
}

func renderFailureGuard(summary string) string {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return ""
	}
	return "## Failure guard\n\n" + summary + "\n\nIf several different calls are failing for the same goal, treat them as one failing approach. Do not repeat an identical failing call. Diagnose the error, change the tool or arguments, or tell the user what blocks you and what you need."
}

func (c config) renderStatic(vars map[string]string) (string, error) {
	sections := make([]renderedSection, 0, len(c.PromptSections))
	for _, section := range c.PromptSections {
		if section.Track != trackStatic || section.Text == "" {
			continue
		}
		text, err := interpolate(section.Text, vars, false)
		if err != nil {
			return "", err
		}
		if text = strings.TrimSpace(text); text != "" {
			sections = append(sections, renderedSection{order: section.Order, name: section.Name, text: text})
		}
	}
	sortSections(sections)
	if len(sections) == 0 {
		return "", fmt.Errorf("prompt_render_failed: static track is empty")
	}
	return joinSections(sections), nil
}

func (c config) renderRuntime(vars map[string]string, hints runtimeHints) (string, error) {
	sections := []renderedSection{{
		order: 0,
		name:  "environment",
		text:  renderEnvironment(vars),
	}}
	for _, section := range c.PromptSections {
		if section.Track != trackDynamic || section.Text == "" {
			continue
		}
		text, err := interpolate(section.Text, vars, true)
		if err != nil {
			return "", err
		}
		if text = strings.TrimSpace(text); text != "" {
			sections = append(sections, renderedSection{order: section.Order, name: section.Name, text: text})
		}
	}
	if text := renderSkills(c.Skills, c.SkillsReadable); text != "" {
		sections = append(sections, renderedSection{order: 200, name: "skills", text: text})
	}
	if text := renderMCPServers(c.MCPServers); text != "" {
		sections = append(sections, renderedSection{order: 250, name: "mcp", text: text})
	}
	sections = append(sections,
		renderedSection{order: 275, name: "plan", text: planPolicy},
		renderedSection{order: 276, name: "acceptance", text: acceptancePolicy},
		renderedSection{order: 277, name: "tool_discipline", text: toolDisciplinePolicy},
		renderedSection{order: 278, name: "visual_verification", text: visualVerificationPolicy},
		renderedSection{order: 279, name: "environment_discovery", text: environmentDiscoveryPolicy},
		renderedSection{order: 280, name: "gui_automation", text: guiAutomationPolicy},
	)
	if text := renderVision(hints.ModelVision); text != "" {
		sections = append(sections, renderedSection{order: 281, name: "vision", text: text})
	}
	sortSections(sections)
	body := joinSections(sections)
	if body == "" {
		return "", fmt.Errorf("prompt_render_failed: runtime context is empty")
	}
	return "<runtime_context>\n" +
		"Current runtime context. This snapshot supersedes earlier runtime-context snapshots.\n\n" +
		body + "\n</runtime_context>", nil
}

func renderEnvironment(vars map[string]string) string {
	lines := []string{"## Environment"}
	if workspace := strings.TrimSpace(vars["workspace"]); workspace != "" {
		lines = append(lines, "Workspace: "+workspace)
	}
	if model := strings.TrimSpace(vars["model"]); model != "" {
		lines = append(lines, "Model: "+model)
	}
	platform := strings.TrimSpace(vars["platform"])
	if platform == "" {
		platform = runtime.GOOS
	}
	lines = append(lines, "Platform: "+platform)
	date := strings.TrimSpace(vars["date"])
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	lines = append(lines, "Date: "+date)
	return strings.Join(lines, "\n")
}

func renderSkills(skills []skillEntry, readable bool) string {
	if len(skills) == 0 {
		return ""
	}
	lines := []string{"## Skills"}
	for _, skill := range skills {
		line := "- " + skill.Name
		if skill.Description != "" {
			line += ": " + skill.Description
		}
		lines = append(lines, line)
	}
	if readable {
		lines = append(lines, "", "Use skill_read with a skill name from this list to load its full instructions.")
	}
	return strings.Join(lines, "\n")
}

// maxMCPToolNamesInPrompt 限制每个 server 在 prompt 中列出的工具名数量。
// 工具定义本身仍会进入模型 tools 列表，这里只防止运行时提示被超长清单撑大。
const maxMCPToolNamesInPrompt = 12

func renderMCPServers(servers map[string]mcpEntry) string {
	if len(servers) == 0 {
		return ""
	}
	lines := []string{
		"## MCP Servers",
		"MCP servers are optional, domain-specific tools. Use mcp_call only when the task clearly matches a server's domain; do not call it to explore.",
	}
	for _, name := range sortedMCPNames(servers) {
		server := servers[name]
		line := "- " + server.Name
		if server.Description != "" {
			line += ": " + server.Description
		}
		if len(server.Tools) > 0 {
			names := server.Tools
			suffix := ""
			if len(names) > maxMCPToolNamesInPrompt {
				suffix = fmt.Sprintf(", +%d more", len(names)-maxMCPToolNamesInPrompt)
				names = names[:maxMCPToolNamesInPrompt]
			}
			line += " (tools: " + strings.Join(names, ", ") + suffix + ")"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func interpolate(text string, vars map[string]string, allowDynamic bool) (string, error) {
	var firstErr error
	out := promptVariablePattern.ReplaceAllStringFunc(text, func(match string) string {
		if firstErr != nil {
			return match
		}
		name := match[2 : len(match)-2]
		if !allowDynamic {
			firstErr = fmt.Errorf("prompt_variable_not_allowed: %s", name)
			return match
		}
		value, ok := vars[name]
		if !ok {
			firstErr = fmt.Errorf("prompt_variable_unknown: %s", name)
			return match
		}
		return value
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

func sortSections(sections []renderedSection) {
	sort.SliceStable(sections, func(i, j int) bool {
		if sections[i].order != sections[j].order {
			return sections[i].order < sections[j].order
		}
		return sections[i].name < sections[j].name
	})
}

func joinSections(sections []renderedSection) string {
	texts := make([]string, 0, len(sections))
	for _, section := range sections {
		if text := strings.TrimSpace(section.text); text != "" {
			texts = append(texts, text)
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n\n"))
}

func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func promptVars(workspace, model string) map[string]string {
	return map[string]string{
		"workspace": workspace,
		"model":     model,
		"platform":  runtime.GOOS,
		"date":      time.Now().Format("2006-01-02"),
	}
}
