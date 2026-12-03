package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tomori/my-go-lite-agent/pluginsdk"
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
	if fact := latestFact(facts, factTypePlan); fact != nil && strings.TrimSpace(fact.TextContent) != "" {
		messages = append(messages, pluginsdk.ChatMessage{
			Seq:  fact.Seq,
			Role: pluginsdk.RoleUser,
			Text: "<plan>\n" + fact.TextContent + "\n</plan>",
		})
	}
	for _, fact := range facts {
		if fact.Type != factTypeMessage || fact.Role == "" {
			continue
		}
		if coveredTo > 0 && fact.Seq <= coveredTo {
			continue
		}
		messages = append(messages, pluginsdk.ChatMessage{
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
	return messages
}

type toolCallSignature struct {
	name string
	args string
}

// failureGuardSummary 只依赖消息与工具结果事实，不感知具体工具实现。
// 当一个 turn 内出现连续失败、同一调用重复失败或单一工具反复失败时，
// 返回一段给模型的护栏摘要；否则返回空。
func failureGuardSummary(facts []sessionFact) string {
	lastUserSeq := 0
	calls := make(map[string]toolCallSignature)
	for _, fact := range facts {
		if fact.Type != factTypeMessage {
			continue
		}
		if fact.Role == pluginsdk.RoleUser && fact.Seq > lastUserSeq {
			lastUserSeq = fact.Seq
		}
		for _, call := range fact.ToolCalls {
			calls[call.ID] = toolCallSignature{
				name: call.FunctionCall.Name,
				args: string(call.FunctionCall.Arguments),
			}
		}
	}

	type outcome struct {
		name  string
		sig   string
		isErr bool
	}
	outcomes := make([]outcome, 0, 16)
	for _, fact := range facts {
		if fact.Type != factTypeMessage || fact.Role != pluginsdk.RoleTool ||
			fact.Seq <= lastUserSeq || fact.ToolCallID == "" {
			continue
		}
		isErr := false
		if len(fact.Meta) > 0 {
			var meta struct {
				IsError bool `json:"is_error"`
			}
			if err := json.Unmarshal(fact.Meta, &meta); err == nil {
				isErr = meta.IsError
			}
		}
		call := calls[fact.ToolCallID]
		outcomes = append(outcomes, outcome{
			name:  call.name,
			sig:   call.name + "\x00" + call.args,
			isErr: isErr,
		})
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
	for _, item := range outcomes {
		if !item.isErr {
			continue
		}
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
	// 守卫在本 turn 内保持粘滞：即使最近一次调用成功，累计失败也继续提示，
	// 避免模型在“失败-成功-失败”之间反复回到同一策略。
	if totalErrors >= 3 {
		parts = append(parts, fmt.Sprintf("%d tool calls failed in this turn so far", totalErrors))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ") + "."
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
	if fact := latestFact(facts, factTypePlan); fact != nil && fact.TextContent != "" {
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
			fmt.Fprintf(hash, "%s\x00%s\x00", call.FunctionCall.Name, string(call.FunctionCall.Arguments))
		}
		hash.Write([]byte{0x01})
	}
	return hex.EncodeToString(hash.Sum(nil))
}
