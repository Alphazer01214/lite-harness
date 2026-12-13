package main

import (
	"encoding/json"
	"math"
)

type tokenUsage struct {
	TurnID           string `json:"turn_id,omitempty"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	CachedTokens     *int64 `json:"cached_tokens,omitempty"`
}

type sessionUsage struct {
	Requests          int      `json:"requests"`
	PromptTokens      int64    `json:"prompt_tokens"`
	CompletionTokens  int64    `json:"completion_tokens"`
	TotalTokens       int64    `json:"total_tokens"`
	CachedTokens      *int64   `json:"cached_tokens,omitempty"`
	CachePromptTokens int64    `json:"cache_prompt_tokens,omitempty"`
	CacheHitPercent   *float64 `json:"cache_hit_percent,omitempty"`
}

// Rebuilt from retained facts. Compaction costs count toward the session,
// but only a normal model request measures the conversation window.
type usageIndex struct {
	total  sessionUsage
	cached int64
	latest *tokenUsage
}

func (idx *usageIndex) add(f Fact) {
	if f.Type != "usage" && f.Type != "compaction_usage" {
		return
	}
	var u tokenUsage
	if json.Unmarshal(f.Meta, &u) != nil || u.PromptTokens < 0 || u.CompletionTokens < 0 || u.TotalTokens < 0 {
		return
	}
	if u.TotalTokens == 0 {
		u.TotalTokens = u.PromptTokens + u.CompletionTokens
	}
	if u.TotalTokens <= 0 {
		return
	}
	t := &idx.total
	t.Requests++
	t.PromptTokens += u.PromptTokens
	t.CompletionTokens += u.CompletionTokens
	t.TotalTokens += u.TotalTokens
	if cached := u.CachedTokens; cached != nil {
		if *cached >= 0 && *cached <= u.PromptTokens {
			idx.cached += *cached
			t.CachePromptTokens += u.PromptTokens
		} else {
			u.CachedTokens = nil
		}
	}
	if f.Type == "usage" {
		idx.latest = &u
	}
}

func (idx usageIndex) summary() *sessionUsage {
	t := idx.total
	if t.Requests == 0 {
		return nil
	}
	if t.CachePromptTokens > 0 {
		t.CachedTokens = &idx.cached
		pct := math.Round(float64(idx.cached)*1000/float64(t.CachePromptTokens)) / 10
		t.CacheHitPercent = &pct
	}
	return &t
}
