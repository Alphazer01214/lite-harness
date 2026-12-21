package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// 每个回合独立计数。只保留上一次的摘要，不将结果正文或参数写入提示。
type toolCheckpoints struct {
	steps, failures repeatStreak
	step            hash.Hash
	pending         string
}

type repeatStreak struct {
	limit, count int
	last         [sha256.Size]byte
}

func (s *repeatStreak) hit(key [sha256.Size]byte) bool {
	if s.last != key {
		s.count = 0
		s.last = key
	}
	s.count++
	return s.count == s.limit
}

func newToolCheckpoints(cfg config) *toolCheckpoints {
	c := &toolCheckpoints{}
	c.steps.limit = cfg.RepeatSteps
	c.failures.limit = cfg.RepeatErrors
	if cfg.RepeatSteps > 0 {
		c.step = sha256.New()
	}
	return c
}

// 只处理已完整保存的批次。并行工具沿用模型声明顺序，调用 ID 和用时不参与比较。
func (c *toolCheckpoints) observe(calls []pluginsdk.ToolCall, facts []sessionFact) {
	if c.step == nil && c.failures.limit == 0 {
		return
	}
	for i, f := range facts {
		fn := calls[i].FunctionCall
		var status struct {
			Failed    bool   `json:"is_error"`
			Truncated bool   `json:"truncated"`
			ErrorCode string `json:"error_code"`
			Code      string `json:"code"`
		}
		_ = json.Unmarshal(f.Meta, &status)
		if !status.Failed {
			c.failures.count = 0
			if c.step == nil {
				continue
			}
		}
		// 使用定长摘要，避免把大段工具正文和图片重新编码成 JSON。
		result := sha256.New()
		enc := json.NewEncoder(result)
		_ = enc.Encode(fn.Name)
		_ = enc.Encode(status)
		body := sha256.Sum256([]byte(f.TextContent))
		_, _ = result.Write(body[:])
		for _, file := range f.Files {
			data := sha256.Sum256(file.Data)
			file.Data = nil
			_ = enc.Encode(file)
			_, _ = result.Write(data[:])
		}
		key := [sha256.Size]byte(result.Sum(nil))
		if status.Failed && c.failures.limit > 0 && c.failures.hit(key) {
			c.pending = fmt.Sprintf("same tool error returned %d times in a row", c.failures.limit)
		}
		if c.step != nil {
			// 参数已由 normalizeToolCalls 校验。按 JSON 键排序比较，保留大整数精度。
			var args any
			dec := json.NewDecoder(bytes.NewReader(fn.Arguments))
			dec.UseNumber()
			_ = dec.Decode(&args)
			_ = json.NewEncoder(c.step).Encode(args)
			_, _ = c.step.Write(key[:])
		}
	}
}

func (c *toolCheckpoints) finishStep() {
	if c.step == nil {
		return
	}
	if c.steps.hit([sha256.Size]byte(c.step.Sum(nil))) {
		c.pending = joinHints(c.pending, fmt.Sprintf("identical tool calls and results for %d consecutive steps", c.steps.limit))
	}
	c.step.Reset()
}

func (c *toolCheckpoints) next() string {
	hint := c.pending
	c.pending = ""
	return hint
}
