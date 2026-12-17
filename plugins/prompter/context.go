package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func (p *plugin) baselineFacts(workspace, model string, hints runtimeHints) ([]factIn, error) {
	vars := promptVars(workspace, model)
	cfg := p.currentConfig()
	skills, _ := p.skillCatalog(workspace, false)
	cfg.Skills = skillEntries(skills)
	cfg.SkillsReadable = p.skillsReadable()
	cfg.MCPServers = p.runtimeMCPServers(cfg)
	staticText, err := cfg.renderStatic(vars)
	if err != nil {
		return nil, err
	}
	runtimeText, err := cfg.renderRuntime(vars, hints)
	if err != nil {
		return nil, err
	}
	return []factIn{
		newContextFact(factTypeSystemPrompt, pluginsdk.RoleSystem, staticText),
		newContextFact(factTypeRuntimeContext, pluginsdk.RoleUser, runtimeText),
	}, nil
}

// modelVision reports whether the active model accepts image input. ok is
// false when the llm capability cannot answer; callers then omit the section
// instead of guessing.
func (p *plugin) modelVision(ctx context.Context, model string) (bool, bool) {
	if p.sdk == nil {
		return false, false
	}
	model = strings.TrimSpace(model)
	raw, err := p.sdk.Call(ctx, "llm", "models.list", json.RawMessage(`{}`))
	if err != nil {
		return false, false
	}
	var out struct {
		DefaultModel string `json:"default_model"`
		Models       []struct {
			ID           string `json:"id"`
			Capabilities struct {
				Vision bool `json:"vision"`
			} `json:"capabilities"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return false, false
	}
	if model == "" {
		model = out.DefaultModel
	}
	for _, item := range out.Models {
		if item.ID == model {
			return item.Capabilities.Vision, true
		}
	}
	return false, false
}

func newContextFact(factType, role, text string) factIn {
	meta, _ := json.Marshal(factMeta{Source: "prompter", Hash: hashText(text)})
	return factIn{
		Type:        factType,
		Role:        role,
		TextContent: text,
		Meta:        meta,
	}
}

func latestFact(facts []sessionFact, factType string) *sessionFact {
	for i := len(facts) - 1; i >= 0; i-- {
		if facts[i].Type == factType {
			return &facts[i]
		}
	}
	return nil
}

func projectMessages(facts []sessionFact) []pluginsdk.ChatMessage {
	messages := make([]pluginsdk.ChatMessage, 0, len(facts)+2)
	if fact := latestFact(facts, factTypeSystemPrompt); fact != nil && fact.TextContent != "" {
		messages = append(messages, pluginsdk.ChatMessage{
			Seq:  fact.Seq,
			Role: pluginsdk.RoleSystem,
			Text: fact.TextContent,
		})
	}
	if fact := latestFact(facts, factTypeRuntimeContext); fact != nil && fact.TextContent != "" {
		messages = append(messages, pluginsdk.ChatMessage{
			Seq:  fact.Seq,
			Role: pluginsdk.RoleUser,
			Text: fact.TextContent,
		})
	}
	coveredTo := compactionCoveredTo(facts)
	if coveredTo > 0 {
		if fact := latestFact(facts, factTypeContextCompaction); fact != nil && fact.TextContent != "" {
			messages = append(messages, pluginsdk.ChatMessage{
				Seq:  fact.Seq,
				Role: pluginsdk.RoleUser,
				Text: fact.TextContent,
			})
		}
	}
	for _, fact := range facts {
		if fact.Type != factTypeMessage || fact.Role == "" {
			continue
		}
		if coveredTo > 0 && fact.Seq <= coveredTo {
			continue
		}
		if fact.Role == pluginsdk.RoleTool {
			flags := toolFlags(fact.Meta)
			if flags.Truncated {
				fact.TextContent = "[Output truncated]\n" + fact.TextContent
			}
			if flags.IsError {
				fact.TextContent = "[Tool reported failure]\n" + fact.TextContent
			}
		}
		messages = append(messages, pluginsdk.ChatMessage{
			ID:         fact.CustomID,
			Seq:        fact.Seq,
			Role:       fact.Role,
			Text:       fact.TextContent,
			Reasoning:  fact.Reasoning,
			Files:      fact.Files,
			ToolCalls:  fact.ToolCalls,
			ToolCallID: fact.ToolCallID,
			Timestamp:  fact.Timestamp,
		})
	}
	// Keep the changing plan outside the reusable conversation prefix.
	if fact := latestFact(facts, factTypePlan); fact != nil && strings.TrimSpace(fact.TextContent) != "" {
		messages = append(messages, pluginsdk.ChatMessage{
			Seq:  fact.Seq,
			Role: pluginsdk.RoleUser,
			Text: "<plan>\n" + fact.TextContent + "\n</plan>",
		})
	}
	messages = completeToolHistory(messages)
	deduplicateToolOutputs(messages)
	fitToolOutputs(messages)
	return messages
}

type toolCallSignature struct {
	name string
	args string
}

type resultFlags struct {
	IsError   bool `json:"is_error"`
	Truncated bool `json:"truncated"`
}

func toolFlags(raw json.RawMessage) resultFlags {
	var flags resultFlags
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &flags)
	}
	return flags
}

// JSON 对象的键顺序和空白不影响调用语义。保留大整数和数组顺序。
func canonicalArguments(args string) string {
	decoder := json.NewDecoder(strings.NewReader(args))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil || value == nil {
		return args
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return args
	}
	return string(canonical)
}

// toolOutcome 是一次工具结果事实的简化视图，供失败守卫统计与展示。
type toolOutcome struct {
	name  string
	args  string
	sig   string
	isErr bool
	text  string
}

// failureGuardResetAfterSuccesses 是累计失败计数的清零阈值：连续这么多次
// 工具调用成功后，认为已经切换了失败策略，守卫不再翻旧账。
const failureGuardResetAfterSuccesses = 2

// failureGuardDetailLimit 是守卫里附带的具体失败调用条数上限；只列最近几次，
// 避免把整段历史工具输出塞进模型上下文。
const failureGuardDetailLimit = 3

// failureGuardSummary 只依赖消息与工具结果事实，不感知具体工具实现。
// 当一个 turn 内出现连续失败、同一调用重复失败或单一工具反复失败时，
// 返回一段给模型的护栏摘要；否则返回空。
func failureGuardSummary(facts []sessionFact) string {
	// 只检查当前用户消息后的结果。不同模型步可能复用同一个调用 ID。
	facts = currentTurnFacts(facts)
	calls := make(map[string]toolCallSignature)
	outcomes := make([]toolOutcome, 0, 16)
	for _, fact := range facts {
		if fact.Type != factTypeMessage {
			continue
		}
		if fact.Role == pluginsdk.RoleAssistant {
			clear(calls)
			for _, call := range fact.ToolCalls {
				calls[call.ID] = toolCallSignature{name: call.FunctionCall.Name, args: string(call.FunctionCall.Arguments)}
			}
			continue
		}
		if fact.Role != pluginsdk.RoleTool || fact.ToolCallID == "" {
			continue
		}
		call := calls[fact.ToolCallID]
		delete(calls, fact.ToolCallID)
		item := toolOutcome{isErr: toolFlags(fact.Meta).IsError}
		if item.isErr {
			item.name = call.name
			item.args = call.args
			item.sig = call.name + "\x00" + canonicalArguments(call.args)
			item.text = fact.TextContent
		}
		outcomes = append(outcomes, item)
	}
	if len(outcomes) == 0 {
		return ""
	}

	trailing := 0
	for i := len(outcomes) - 1; i >= 0 && outcomes[i].isErr; i-- {
		trailing++
	}
	sigErrors := make(map[string]int)
	toolErrors := make(map[string]int)
	totalErrors := 0
	successStreak := 0
	// episodeStart 标记当前这段连续失败从哪条结果开始；连续成功后清零，
	// 守卫只描述最近一段失败，不翻整个 turn 的旧账。
	episodeStart := 0
	for index, item := range outcomes {
		if !item.isErr {
			successStreak++
			// 连续成功说明已经走出失败策略：清空累计计数，避免长 turn 里
			// 历史失败一直触发守卫。单次成功不清零，保留 F3 的粘滞语义。
			if successStreak == failureGuardResetAfterSuccesses {
				clear(sigErrors)
				clear(toolErrors)
				totalErrors = 0
				episodeStart = index + 1
			}
			continue
		}
		successStreak = 0
		totalErrors++
		if item.name == "" {
			continue
		}
		sigErrors[item.sig]++
		toolErrors[item.name]++
	}
	maxSigCount := 0
	for _, count := range sigErrors {
		if count > maxSigCount {
			maxSigCount = count
		}
	}
	maxToolName := ""
	maxToolCount := 0
	for name, count := range toolErrors {
		if count > maxToolCount || (count == maxToolCount && name < maxToolName) {
			maxToolName = name
			maxToolCount = count
		}
	}
	parts := make([]string, 0, 4)
	if trailing >= 3 {
		parts = append(parts, fmt.Sprintf("%d consecutive tool calls failed", trailing))
	}
	if maxSigCount >= 2 {
		parts = append(parts, fmt.Sprintf("the same call failed %d times", maxSigCount))
	}
	if maxToolCount >= 3 {
		parts = append(parts, fmt.Sprintf("tool %q failed %d times", maxToolName, maxToolCount))
	}
	// 守卫在 turn 内保持粘滞，但连续成功会清零：失败-成功-失败交替时
	// 继续提示；已经连续成功多次后不再累计历史失败，避免守卫一直变吵。
	if totalErrors >= 3 {
		parts = append(parts, fmt.Sprintf("%d tool calls failed since the last successful run", totalErrors))
	}
	if len(parts) == 0 {
		return ""
	}
	summary := strings.Join(parts, "; ") + "."
	if details := failureGuardDetails(outcomes[episodeStart:]); len(details) > 0 {
		summary += "\nRecent failures:\n" + strings.Join(details, "\n")
	}
	return summary
}

// failureGuardDetails 列出最近几次失败调用的参数与输出摘要，让模型不用回翻
// 工具结果就能看到具体命令和错误。按调用签名去重，只保留最近一条。
func failureGuardDetails(outcomes []toolOutcome) []string {
	seen := make(map[string]bool)
	details := make([]string, 0, failureGuardDetailLimit)
	for i := len(outcomes) - 1; i >= 0 && len(details) < failureGuardDetailLimit; i-- {
		item := outcomes[i]
		if !item.isErr {
			continue
		}
		sig := item.sig
		if sig == "" {
			sig = item.name
		}
		if seen[sig] {
			continue
		}
		seen[sig] = true
		name := item.name
		if name == "" {
			name = "tool"
		}
		line := "- " + name
		if args := compactGuardText(item.args, 160); args != "" {
			line += "(" + args + ")"
		}
		if text := compactGuardText(item.text, 220); text != "" {
			line += ": " + text
		}
		details = append(details, line)
	}
	for i, j := 0, len(details)-1; i < j; i, j = i+1, j-1 {
		details[i], details[j] = details[j], details[i]
	}
	return details
}

// compactGuardText 把任意工具参数/输出压成单行摘要并截断，避免守卫本身
// 变成新的上下文噪声。
func compactGuardText(text string, limit int) string {
	compact := strings.Join(strings.Fields(text), " ")
	if compact == "" {
		return ""
	}
	runes := []rune(compact)
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return compact
}

// trimToolImages keeps only the newest limit images attached to tool results.
// Older screenshots are dropped from the model-visible projection (the session
// keeps the originals) so long visual runs do not exhaust the context window.
func trimToolImages(messages []pluginsdk.ChatMessage, limit int) []pluginsdk.ChatMessage {
	remaining := limit
	out := append([]pluginsdk.ChatMessage(nil), messages...)
	for i := len(out) - 1; i >= 0; i-- {
		message := out[i]
		if message.Role != pluginsdk.RoleTool || len(message.Files) == 0 {
			continue
		}
		kept := make([]pluginsdk.File, 0, len(message.Files))
		dropped := 0
		for _, file := range message.Files {
			if isImageFile(file) {
				if remaining <= 0 {
					dropped++
					continue
				}
				remaining--
			}
			kept = append(kept, file)
		}
		if dropped == 0 {
			continue
		}
		message.Files = kept
		note := fmt.Sprintf("[%d older image(s) omitted to keep the context small]", dropped)
		if strings.TrimSpace(message.Text) == "" {
			message.Text = note
		} else {
			message.Text += "\n" + note
		}
		out[i] = message
	}
	return out
}

func isImageFile(file pluginsdk.File) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(file.Mime)), "image/")
}

func contextPrefixCount(facts []sessionFact) int {
	count := 0
	if fact := latestFact(facts, factTypeSystemPrompt); fact != nil && fact.TextContent != "" {
		count++
	}
	if fact := latestFact(facts, factTypeRuntimeContext); fact != nil && fact.TextContent != "" {
		count++
	}
	return count
}

func compactionCoveredTo(facts []sessionFact) int {
	fact := latestFact(facts, factTypeContextCompaction)
	if fact == nil || fact.TextContent == "" || len(fact.Meta) == 0 {
		return 0
	}
	var meta compactionMeta
	if err := json.Unmarshal(fact.Meta, &meta); err != nil {
		return 0
	}
	return meta.CoveredToSeq
}

func changedBaselineFacts(facts []sessionFact, baseline []factIn) []factIn {
	changed := make([]factIn, 0, len(baseline))
	for _, want := range baseline {
		current := latestFact(facts, want.Type)
		if current == nil || current.TextContent != want.TextContent {
			changed = append(changed, want)
		}
	}
	return changed
}

func surfaceSeqs(messages []pluginsdk.ChatMessage) []int {
	seqs := make([]int, 0, len(messages))
	for _, message := range messages {
		if message.Seq > 0 {
			seqs = append(seqs, message.Seq)
		}
	}
	return seqs
}

func messageHash(messages []pluginsdk.ChatMessage) string {
	hash := sha256.New()
	for _, message := range messages {
		fmt.Fprintf(hash, "%s\x00%s\x00%s\x00", message.Role, message.Text, message.ToolCallID)
		for _, call := range message.ToolCalls {
			fmt.Fprintf(hash, "%s\x00%s\x00%s\x00", call.ID, call.FunctionCall.Name, string(call.FunctionCall.Arguments))
		}
		for _, file := range message.Files {
			fmt.Fprintf(hash, "%s\x00%s\x00%d\x00", file.Mime, file.URL, len(file.Data))
			hash.Write(file.Data)
		}
		hash.Write([]byte{0x01})
	}
	return hex.EncodeToString(hash.Sum(nil))
}
