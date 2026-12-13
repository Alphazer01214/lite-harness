package main

import (
	"context"
	"encoding/json"
	"testing"
)

func TestUsageFollowsSessionHistory(t *testing.T) {
	dir, workspace := t.TempDir(), t.TempDir()
	p := newPluginAtDir(dir)
	defer func() { p.close() }()
	ctx := context.Background()
	meta, err := p.create(ctx, &createReq{Workspace: workspace, Facts: []factIn{
		{Type: TypeMessage, Role: "user"},
		{Type: "usage", Meta: json.RawMessage(`{"prompt_tokens":30,"completion_tokens":2}`)},
		{Type: "usage", Meta: json.RawMessage(`{"prompt_tokens":10,"cached_tokens":0}`)},
		{Type: TypeMessage, Role: "user"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := meta.SessionId
	_, err = p.appendFacts(ctx, &appendReq{SessionId: id, Facts: []factIn{
		{Type: "usage", Meta: json.RawMessage(`{"turn_id":"b","prompt_tokens":60,"completion_tokens":1,"cached_tokens":50}`)},
		{Type: "compaction_usage", Meta: json.RawMessage(`{"prompt_tokens":30,"cached_tokens":10,"total_tokens":36}`)},
		{Type: "usage", Meta: json.RawMessage(`{"prompt_tokens":-2}`)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	check := func(id string, total int64, rate float64) {
		t.Helper()
		info, err := p.info(ctx, &infoReq{SessionId: id})
		if err != nil {
			t.Fatal(err)
		}
		u := info.SessionUsage
		if u == nil || u.TotalTokens != total || u.CacheHitPercent == nil || *u.CacheHitPercent != rate || u.CachedTokens == nil {
			t.Fatalf("session usage %+v", u)
		}
		if total == 139 && (u.Requests != 4 || u.PromptTokens != 130 || u.CompletionTokens != 3 || *u.CachedTokens != 60 || u.CachePromptTokens != 100 || info.LatestUsage.TurnID != "b") {
			t.Fatalf("info %+v usage %+v", info, u)
		}
	}
	check(id, 139, 60)
	p.close()
	p = newPluginAtDir(dir)
	list, err := p.listSessions(ctx, &listReq{Workspace: meta.Workspace})
	if err != nil || len(list.Sessions) != 1 || list.Sessions[0].SessionUsage.TotalTokens != 139 {
		t.Fatalf("list %+v %v", list, err)
	}
	check(id, 139, 60)
	fork, err := p.forkSession(ctx, &forkReq{SessionId: id, AfterSeq: 4})
	if err != nil {
		t.Fatal(err)
	}
	check(fork.SessionId, 42, 0)
	check(id, 139, 60)
	if _, err = p.truncateSession(ctx, &truncateReq{SessionId: id, AfterSeq: 4}); err != nil {
		t.Fatal(err)
	}
	check(id, 42, 0)
	if _, err = p.truncateSession(ctx, &truncateReq{SessionId: id, AfterSeq: 1}); err != nil {
		t.Fatal(err)
	}
	info, err := p.info(ctx, &infoReq{SessionId: id})
	if err != nil || info.SessionUsage != nil || info.LatestUsage != nil {
		t.Fatalf("after truncate %+v %v", info, err)
	}
}

func TestUsageUnknownCacheIsNotZero(t *testing.T) {
	var idx usageIndex
	idx.add(Fact{Type: "usage", Meta: json.RawMessage(`{"prompt_tokens":10,"cached_tokens":11}`)})
	idx.add(Fact{Type: "usage", Meta: json.RawMessage(`{"total_tokens":15}`)})
	got := idx.summary()
	if got.TotalTokens != 25 || got.CachedTokens != nil || got.CacheHitPercent != nil {
		t.Fatalf("usage %+v", got)
	}
}
