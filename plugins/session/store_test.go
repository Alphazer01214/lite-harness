package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestRecoverySeparatesUnterminatedTail(t *testing.T) {
	for _, tail := range []string{`{"kind":`, `{"kind":"fact","seq":1,"type":"message","role":"user"}`} {
		path := filepath.Join(t.TempDir(), "session.jsonl")
		s, err := createStore(path, "s", Meta{SessionId: "s"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.f.WriteString(tail); err != nil {
			t.Fatal(err)
		}
		s.close()
		s, err = openStore(path, "s")
		if err != nil {
			t.Fatal(err)
		}
		seqs, _, err := s.appendBatch([]factIn{{Type: "message", Role: "user", TextContent: "after"}})
		if err != nil {
			t.Fatal(err)
		}
		s.close()
		s, err = openStore(path, "s")
		if err != nil {
			t.Fatal(err)
		}
		facts, next, err := s.readFacts()
		s.close()
		if err != nil || len(facts) != seqs[0] || next != seqs[0]+1 || facts[len(facts)-1].TextContent != "after" {
			t.Fatalf("tail %q: recovered %v, next %d, err %v", tail, facts, next, err)
		}
	}
}

func TestIndexedPageByteLimitAndReopen(t *testing.T) {
	if testing.Short() {
		t.Skip("large page boundary")
	}
	dir := t.TempDir()
	p := newPluginAtDir(dir)
	ctx := context.Background()
	big := strings.Repeat("x", pageBytes/2)
	meta, err := p.create(ctx, &createReq{Workspace: t.TempDir(), Facts: []factIn{
		{Type: TypeMessage, Role: "user", TextContent: "start"},
		{Type: TypeMessage, Role: "tool", TextContent: big},
		{Type: TypeMessage, Role: "tool", TextContent: big},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p.close()
	p = newPluginAtDir(dir)
	defer p.close()
	req := factsReq{SessionId: meta.SessionId, Limit: 200}
	page, err := p.facts(ctx, &req)
	if err != nil || len(page.Facts) != 1 || page.Facts[0].Seq != 3 || !page.HasMore || page.Total != 3 {
		t.Fatalf("newest page err=%v", err)
	}
	req.BeforeSeq = 3
	page, err = p.facts(ctx, &req)
	if err != nil || len(page.Facts) != 2 || page.HasMore {
		t.Fatalf("older page err=%v", err)
	}
	delta, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId, Limit: 200, AfterSeq: 1})
	if err != nil || len(delta.Messages) != 1 || delta.Messages[0].Seq != 2 || !delta.HasMore {
		t.Fatalf("delta err=%v", err)
	}
}

func TestCreateAppendRecover(t *testing.T) {
	dir := t.TempDir()
	workspaceDir := t.TempDir()
	canonical, err := canonicalWorkspacePath(workspaceDir)
	if err != nil {
		t.Fatalf("canonical workspace: %v", err)
	}
	p := newPluginAtDir(dir)
	defer p.close()
	ctx := context.Background()

	meta, err := p.create(ctx, &createReq{Title: "demo", Workspace: workspaceDir, Model: "model-a"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if meta.Origin != "agent" {
		t.Fatalf("origin = %q, want agent", meta.Origin)
	}
	if meta.CreatedAt <= 0 {
		t.Fatalf("created_at = %d, want > 0", meta.CreatedAt)
	}
	if meta.Workspace != canonical {
		t.Fatalf("workspace binding = %q, want %q", meta.Workspace, canonical)
	}
	if meta.Model != "model-a" {
		t.Fatalf("model = %q, want model-a", meta.Model)
	}

	appended, err := p.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts: []factIn{
			{Type: TypeSessionStart, Role: "host"},
			{Type: "message", Role: "user", TextContent: "hi"},
			{Type: "message", Role: "assistant", TextContent: "hello", Reasoning: "分析完成", Timestamp: 1700000000123},
		},
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if got := appended.Seqs; len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("seqs = %v, want [1 2 3]", got)
	}
	if appended.NextSeq != 4 {
		t.Fatalf("next_seq = %d, want 4", appended.NextSeq)
	}

	info, err := p.info(ctx, &infoReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("info: %v", err)
	}
	if info.FactCnt != 3 || info.MessageCnt != 2 || info.NextSeq != 4 {
		t.Fatalf("info = count %d messages %d next %d, want 3/2/4", info.FactCnt, info.MessageCnt, info.NextSeq)
	}
	if info.Title != "demo" || info.Workspace != canonical {
		t.Fatalf("info meta = %+v", info.Meta)
	}
	if info.Model != "model-a" {
		t.Fatalf("info model = %q, want model-a", info.Model)
	}
	list, err := p.listSessions(ctx, &listReq{Workspace: canonical})
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(list.Sessions) != 1 || list.Sessions[0].MessageCnt != 2 {
		t.Fatalf("list message count = %+v, want 2", list.Sessions)
	}

	page, err := p.facts(ctx, &factsReq{SessionId: meta.SessionId, AfterSeq: 2, Types: []string{"message"}})
	if err != nil {
		t.Fatalf("facts: %v", err)
	}
	if page.Total != 3 || page.NextSeq != 4 {
		t.Fatalf("page total/next = %d/%d, want 3/4", page.Total, page.NextSeq)
	}
	if len(page.Facts) != 1 || page.Facts[0].Seq != 3 || page.Facts[0].TextContent != "hello" {
		t.Fatalf("page facts = %+v", page.Facts)
	}
	if page.Facts[0].Reasoning != "分析完成" {
		t.Fatalf("reasoning = %q, want 分析完成", page.Facts[0].Reasoning)
	}
	if page.Facts[0].Timestamp != 1700000000123 {
		t.Fatalf("caller timestamp lost: %d", page.Facts[0].Timestamp)
	}
	messages, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages.Messages) != 2 || messages.Messages[1].Reasoning != "分析完成" {
		t.Fatalf("messages = %+v, want assistant reasoning", messages.Messages)
	}

	p.close()

	// 重启后恢复计数与 meta，且新追加从下一个序号继续。
	reopened := newPluginAtDir(dir)
	defer reopened.close()
	info, err = reopened.info(ctx, &infoReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("info after reopen: %v", err)
	}
	if info.FactCnt != 3 || info.MessageCnt != 2 || info.NextSeq != 4 {
		t.Fatalf("info after reopen = count %d messages %d next %d, want 3/2/4", info.FactCnt, info.MessageCnt, info.NextSeq)
	}
	if info.Title != "demo" {
		t.Fatalf("title after reopen = %q", info.Title)
	}
	if info.Model != "model-a" {
		t.Fatalf("model after reopen = %q, want model-a", info.Model)
	}
	appended, err = reopened.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts:     []factIn{{Type: "message", Role: "user", TextContent: "again"}},
	})
	if err != nil {
		t.Fatalf("append after reopen: %v", err)
	}
	if appended.Seqs[0] != 4 {
		t.Fatalf("seq after reopen = %d, want 4", appended.Seqs[0])
	}
	reopened.close()

	assertFirstLineKind(t, filepath.Join(dir, meta.SessionId+".jsonl"), RecordKindMeta)
}

func TestRecoverSkipsCorruptLineAndAppliesMetaRevision(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	p := newPluginAtDir(dir)
	defer p.close()

	meta, err := p.create(ctx, &createReq{Title: "before", Workspace: t.TempDir()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := p.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts:     []factIn{{Type: "message", Role: "user"}, {Type: "message", Role: "assistant"}},
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	p.close()

	path := filepath.Join(dir, meta.SessionId+".jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	revision, _ := json.Marshal(metaRecord{Kind: RecordKindMeta, Meta: Meta{
		SessionId: meta.SessionId,
		Title:     "after",
		Workspace: meta.Workspace,
		Origin:    meta.Origin,
		CreatedAt: meta.CreatedAt,
	}})
	if _, err := f.WriteString(string(revision) + "\nbroken-json\n"); err != nil {
		t.Fatalf("write corrupt line: %v", err)
	}
	_ = f.Close()

	reopened := newPluginAtDir(dir)
	defer reopened.close()
	info, err := reopened.info(ctx, &infoReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("info: %v", err)
	}
	if info.Title != "after" {
		t.Fatalf("title = %q, want after", info.Title)
	}
	if info.FactCnt != 2 || info.NextSeq != 3 {
		t.Fatalf("count/next = %d/%d, want 2/3", info.FactCnt, info.NextSeq)
	}

	appended, err := reopened.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts:     []factIn{{Type: "message", Role: "user", TextContent: "after corrupt"}},
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if appended.Seqs[0] != 3 {
		t.Fatalf("seq = %d, want 3", appended.Seqs[0])
	}

	page, err := reopened.facts(ctx, &factsReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("facts: %v", err)
	}
	if len(page.Facts) != 3 {
		t.Fatalf("facts = %d, want 3", len(page.Facts))
	}
	reopened.close()
}

func TestMissingSessionErrorGuidesCreate(t *testing.T) {
	p := newPluginAtDir(t.TempDir())
	defer p.close()

	_, err := p.info(context.Background(), &infoReq{SessionId: "s-missing"})
	if err == nil {
		t.Fatal("expected error for missing session")
	}
	if got := pluginsdk.Code(err); got != codeSessionNotFound {
		t.Fatalf("code = %q, want %q", got, codeSessionNotFound)
	}
	if !strings.Contains(err.Error(), "session.create") {
		t.Fatalf("error should guide caller to session.create, got %q", err.Error())
	}
}

func TestMessagesProjectsOnlyMessageFacts(t *testing.T) {
	p := newPluginAtDir(t.TempDir())
	defer p.close()
	ctx := context.Background()

	meta, err := p.create(ctx, &createReq{Title: "demo", Workspace: t.TempDir()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := p.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts: []factIn{
			{Type: TypeTurnStart, Role: "host", TextContent: "ignored"},
			{Type: TypeMessage, Role: "user", TextContent: "hi"},
			{Type: TypeStepStart, TextContent: "ignored"},
			{Type: TypeMessage, Role: "assistant", TextContent: "hello"},
			{Type: TypeMessage, TextContent: "no role"},
		},
	}); err != nil {
		t.Fatalf("append: %v", err)
	}

	out, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(out.Messages) != 2 {
		t.Fatalf("messages = %+v, want 2 entries", out.Messages)
	}
	if out.Messages[0].Seq != 2 || out.Messages[0].Role != "user" || out.Messages[0].Text != "hi" {
		t.Fatalf("first message = %+v", out.Messages[0])
	}
	if out.Messages[1].Seq != 4 || out.Messages[1].Role != "assistant" || out.Messages[1].Text != "hello" {
		t.Fatalf("second message = %+v", out.Messages[1])
	}
}

func TestMessagesPaginateNewestAndBeforeSeq(t *testing.T) {
	p := newPluginAtDir(t.TempDir())
	defer p.close()
	ctx := context.Background()

	meta, err := p.create(ctx, &createReq{Title: "paging", Workspace: t.TempDir()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var facts []factIn
	for _, text := range []string{"m1", "m2", "m3", "m4", "m5"} {
		facts = append(facts, factIn{Type: TypeMessage, Role: "user", TextContent: text})
	}
	if _, err := p.appendFacts(ctx, &appendReq{SessionId: meta.SessionId, Facts: facts}); err != nil {
		t.Fatalf("append: %v", err)
	}

	page, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId, Limit: 2})
	if err != nil {
		t.Fatalf("messages page: %v", err)
	}
	if page.Total != 5 || !page.HasMore || len(page.Messages) != 2 {
		t.Fatalf("unexpected newest page: total=%d more=%v n=%d", page.Total, page.HasMore, len(page.Messages))
	}
	if page.Messages[0].Text != "m4" || page.Messages[1].Text != "m5" {
		t.Fatalf("newest page = %+v", page.Messages)
	}

	older, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId, Limit: 2, BeforeSeq: page.Messages[0].Seq})
	if err != nil {
		t.Fatalf("messages before: %v", err)
	}
	if !older.HasMore || len(older.Messages) != 2 || older.Messages[0].Text != "m2" || older.Messages[1].Text != "m3" {
		t.Fatalf("older page = %+v more=%v", older.Messages, older.HasMore)
	}

	oldest, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId, Limit: 2, BeforeSeq: older.Messages[0].Seq})
	if err != nil {
		t.Fatalf("messages oldest: %v", err)
	}
	if oldest.HasMore || len(oldest.Messages) != 1 || oldest.Messages[0].Text != "m1" {
		t.Fatalf("oldest page = %+v more=%v", oldest.Messages, oldest.HasMore)
	}
}

func TestMessagesAfterSeqAndMeta(t *testing.T) {
	p := newPluginAtDir(t.TempDir())
	defer p.close()
	ctx := context.Background()

	meta, err := p.create(ctx, &createReq{Title: "after", Workspace: t.TempDir()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	requestMeta := json.RawMessage(`{"request_id":"req-1","turn_id":"t-1"}`)
	var facts []factIn
	for _, text := range []string{"m1", "m2", "m3", "m4", "m5"} {
		facts = append(facts, factIn{
			Type:        TypeMessage,
			Role:        "user",
			TextContent: text,
			Meta:        requestMeta,
		})
	}
	if _, err := p.appendFacts(ctx, &appendReq{SessionId: meta.SessionId, Facts: facts}); err != nil {
		t.Fatalf("append: %v", err)
	}

	page, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId, AfterSeq: 2, Limit: 2})
	if err != nil {
		t.Fatalf("messages after: %v", err)
	}
	if page.Total != 5 || !page.HasMore || len(page.Messages) != 2 {
		t.Fatalf("unexpected after page: total=%d more=%v n=%d", page.Total, page.HasMore, len(page.Messages))
	}
	if page.Messages[0].Text != "m3" || page.Messages[1].Text != "m4" {
		t.Fatalf("after page = %+v", page.Messages)
	}
	if !strings.Contains(string(page.Messages[0].Meta), `"request_id":"req-1"`) {
		t.Fatalf("message meta not exposed: %s", page.Messages[0].Meta)
	}

	tail, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId, AfterSeq: 4, Limit: 2})
	if err != nil {
		t.Fatalf("messages tail: %v", err)
	}
	if tail.HasMore || len(tail.Messages) != 1 || tail.Messages[0].Text != "m5" {
		t.Fatalf("tail page = %+v more=%v", tail.Messages, tail.HasMore)
	}
}

func TestFactsNewestPageAndBeforeSeq(t *testing.T) {
	p := newPluginAtDir(t.TempDir())
	defer p.close()
	ctx := context.Background()

	meta, err := p.create(ctx, &createReq{Title: "facts", Workspace: t.TempDir()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := p.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts: []factIn{
			{Type: TypeMessage, Role: "user", TextContent: "f1"},
			{Type: TypeMessage, Role: "assistant", TextContent: "f2"},
			{Type: TypeTurnEnd},
			{Type: TypeMessage, Role: "user", TextContent: "f3"},
		},
	}); err != nil {
		t.Fatalf("append: %v", err)
	}

	newest, err := p.facts(ctx, &factsReq{SessionId: meta.SessionId, Limit: 2})
	if err != nil {
		t.Fatalf("facts newest: %v", err)
	}
	if newest.Total != 4 || !newest.HasMore || len(newest.Facts) != 2 {
		t.Fatalf("unexpected newest facts: total=%d more=%v n=%d", newest.Total, newest.HasMore, len(newest.Facts))
	}
	if newest.Facts[0].Seq >= newest.Facts[1].Seq {
		t.Fatalf("facts must stay ascending: %+v", newest.Facts)
	}
	older, err := p.facts(ctx, &factsReq{SessionId: meta.SessionId, Limit: 2, BeforeSeq: newest.Facts[0].Seq})
	if err != nil {
		t.Fatalf("facts before: %v", err)
	}
	if older.HasMore || len(older.Facts) != 2 || older.Facts[1].Seq >= newest.Facts[0].Seq {
		t.Fatalf("older facts = %+v more=%v", older.Facts, older.HasMore)
	}
}

func TestMessagesOmitOversizedInlineFiles(t *testing.T) {
	p := newPluginAtDir(t.TempDir())
	defer p.close()
	ctx := context.Background()

	meta, err := p.create(ctx, &createReq{Title: "files", Workspace: t.TempDir()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	big := make([]byte, maxInlineFileBytes+1)
	if _, err := p.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts: []factIn{{
			Type:        TypeMessage,
			Role:        "tool",
			Files:       []pluginsdk.File{{Name: "big.png", Mime: "image/png", Data: big}},
			TextContent: "image",
		}},
	}); err != nil {
		t.Fatalf("append: %v", err)
	}

	out, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(out.Messages) != 1 || len(out.Messages[0].Files) != 1 {
		t.Fatalf("messages = %+v", out.Messages)
	}
	file := out.Messages[0].Files[0]
	if file.Name != "big.png" || !file.Omitted || len(file.Data) != 0 {
		t.Fatalf("oversized file not trimmed: %+v", file)
	}
}

func TestUpdateMetaAndDeleteSession(t *testing.T) {
	dir := t.TempDir()
	workspace := t.TempDir()
	ctx := context.Background()
	p := newPluginAtDir(dir)
	defer p.close()

	first, err := p.create(ctx, &createReq{Title: "before", Workspace: workspace, Model: "model-b"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := p.create(ctx, &createReq{Title: "second", Workspace: workspace}); err != nil {
		t.Fatalf("create second: %v", err)
	}

	title := "renamed"
	pinned := true
	updated, err := p.update(ctx, &updateReq{SessionId: first.SessionId, Title: &title, Pinned: &pinned})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != title || !updated.Pinned {
		t.Fatalf("updated meta = %+v", updated.Meta)
	}
	if updated.Model != "model-b" {
		t.Fatalf("model after update = %q, want model-b", updated.Model)
	}

	list, err := p.listSessions(ctx, &listReq{Workspace: first.Workspace})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list.Sessions) != 2 || list.Sessions[0].SessionId != first.SessionId || !list.Sessions[0].Pinned {
		t.Fatalf("pinned session should sort first: %+v", list.Sessions)
	}

	p.close()
	reopened := newPluginAtDir(dir)
	defer reopened.close()
	info, err := reopened.info(ctx, &infoReq{SessionId: first.SessionId})
	if err != nil {
		t.Fatalf("info after reopen: %v", err)
	}
	if info.Title != title || !info.Pinned {
		t.Fatalf("meta revision lost: %+v", info.Meta)
	}

	deleted, err := reopened.deleteSession(ctx, &deleteReq{SessionId: first.SessionId})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !deleted.Deleted || deleted.SessionId != first.SessionId {
		t.Fatalf("delete response = %+v", deleted)
	}
	if _, err := reopened.info(ctx, &infoReq{SessionId: first.SessionId}); pluginsdk.Code(err) != codeSessionNotFound {
		t.Fatalf("info after delete code = %q, want %q", pluginsdk.Code(err), codeSessionNotFound)
	}
	if _, err := os.Stat(filepath.Join(dir, first.SessionId+".jsonl")); !os.IsNotExist(err) {
		t.Fatalf("session file still exists: %v", err)
	}
}

func TestCreateWritesInitialFacts(t *testing.T) {
	dir := t.TempDir()
	workspaceDir := t.TempDir()
	p := newPluginAtDir(dir)
	defer p.close()
	ctx := context.Background()

	meta, err := p.create(ctx, &createReq{
		Title:     "bootstrap",
		Workspace: workspaceDir,
		Model:     "model-a",
		Facts: []factIn{
			{Type: "system_prompt", Role: "system", TextContent: "system text"},
			{Type: "runtime_context", Role: "user", TextContent: "runtime text"},
		},
	})
	if err != nil {
		t.Fatalf("create with facts: %v", err)
	}

	page, err := p.facts(ctx, &factsReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("facts: %v", err)
	}
	if len(page.Facts) != 2 {
		t.Fatalf("fact count = %d, want 2", len(page.Facts))
	}
	if page.Facts[0].Seq != 1 || page.Facts[0].Type != "system_prompt" || page.Facts[0].TextContent != "system text" {
		t.Fatalf("first fact = %+v", page.Facts[0])
	}
	if page.Facts[1].Seq != 2 || page.Facts[1].Type != "runtime_context" || page.Facts[1].TextContent != "runtime text" {
		t.Fatalf("second fact = %+v", page.Facts[1])
	}

	info, err := p.info(ctx, &infoReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("info: %v", err)
	}
	if info.FactCnt != 2 || info.NextSeq != 3 {
		t.Fatalf("info count/next = %d/%d, want 2/3", info.FactCnt, info.NextSeq)
	}

	if _, err := p.create(ctx, &createReq{
		Workspace: workspaceDir,
		Facts:     []factIn{{Type: ""}},
	}); pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
		t.Fatalf("invalid initial facts code = %q, want %q", pluginsdk.Code(err), pluginsdk.CodeBadArguments)
	}
}

func assertFirstLineKind(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("log is empty")
	}
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &head); err != nil {
		t.Fatalf("decode first line: %v", err)
	}
	if head.Kind != want {
		t.Fatalf("first line kind = %q, want %q", head.Kind, want)
	}
}

func TestUpdateModelRevisesMeta(t *testing.T) {
	dir := t.TempDir()
	workspace := t.TempDir()
	ctx := context.Background()
	p := newPluginAtDir(dir)
	defer p.close()

	meta, err := p.create(ctx, &createReq{Title: "demo", Workspace: workspace, Model: "model-a"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	next := "model-b"
	updated, err := p.update(ctx, &updateReq{SessionId: meta.SessionId, Model: &next})
	if err != nil {
		t.Fatalf("update model: %v", err)
	}
	if updated.Model != "model-b" {
		t.Fatalf("updated model = %q, want model-b", updated.Model)
	}
	if _, err := p.update(ctx, &updateReq{SessionId: meta.SessionId, Model: strPtr("  ")}); pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
		t.Fatalf("empty model code = %q, want bad_arguments", pluginsdk.Code(err))
	}

	p.close()
	reopened := newPluginAtDir(dir)
	defer reopened.close()
	info, err := reopened.info(ctx, &infoReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("info after reopen: %v", err)
	}
	if info.Model != "model-b" {
		t.Fatalf("model after reopen = %q, want model-b", info.Model)
	}
}

func TestTruncateSessionRollsBackFacts(t *testing.T) {
	ctx := context.Background()
	p := newPluginAtDir(t.TempDir())
	defer p.close()

	meta, err := p.create(ctx, &createReq{Title: "demo", Workspace: t.TempDir(), Model: "model-a"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	page, err := p.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts: []factIn{
			{Type: TypeMessage, Role: "user", TextContent: "第一条"},
			{Type: TypeMessage, Role: "assistant", TextContent: "回复一"},
			{Type: TypeMessage, Role: "user", TextContent: "第二条"},
			{Type: TypeMessage, Role: "assistant", TextContent: "回复二"},
		},
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	boundary := page.Seqs[2]

	result, err := p.truncateSession(ctx, &truncateReq{SessionId: meta.SessionId, AfterSeq: boundary})
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if !result.Truncated || result.Boundary != boundary || result.NextSeq != boundary+1 {
		t.Fatalf("truncate result = %+v", result)
	}
	info, err := p.info(ctx, &infoReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("info: %v", err)
	}
	if info.FactCnt != 3 || info.MessageCnt != 3 || info.NextSeq != boundary+1 {
		t.Fatalf("info after truncate = %d/%d/%d, want 3/3/%d", info.FactCnt, info.MessageCnt, info.NextSeq, boundary+1)
	}
	messages, err := p.messages(ctx, &messagesReq{SessionId: meta.SessionId})
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages.Messages) != 3 || messages.Messages[2].Text != "第二条" {
		t.Fatalf("messages after truncate = %+v", messages.Messages)
	}

	// 非法边界：0 / 未知 / 非 user 消息。
	if _, err := p.truncateSession(ctx, &truncateReq{SessionId: meta.SessionId, AfterSeq: 0}); pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
		t.Fatalf("boundary 0 code = %q", pluginsdk.Code(err))
	}
	if _, err := p.truncateSession(ctx, &truncateReq{SessionId: meta.SessionId, AfterSeq: 999}); pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
		t.Fatalf("unknown boundary code = %q", pluginsdk.Code(err))
	}
	if _, err := p.truncateSession(ctx, &truncateReq{SessionId: meta.SessionId, AfterSeq: page.Seqs[3]}); pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
		t.Fatalf("assistant boundary code = %q, want bad_arguments", pluginsdk.Code(err))
	}

	// 回退后继续追加，seq 接在边界之后。
	appended, err := p.appendFacts(ctx, &appendReq{
		SessionId: meta.SessionId,
		Facts:     []factIn{{Type: TypeMessage, Role: "user", TextContent: "重来"}},
	})
	if err != nil {
		t.Fatalf("append after truncate: %v", err)
	}
	if appended.Seqs[0] != boundary+1 {
		t.Fatalf("seq after truncate = %d, want %d", appended.Seqs[0], boundary+1)
	}
}

func TestForkSessionCreatesChildWithPrefix(t *testing.T) {
	ctx := context.Background()
	p := newPluginAtDir(t.TempDir())
	defer p.close()

	workspace := t.TempDir()
	parent, err := p.create(ctx, &createReq{Title: "原会话", Workspace: workspace, Model: "model-a"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	page, err := p.appendFacts(ctx, &appendReq{
		SessionId: parent.SessionId,
		Facts: []factIn{
			{Type: TypeMessage, Role: "user", TextContent: "第一条"},
			{Type: TypeMessage, Role: "assistant", TextContent: "回复一"},
			{Type: TypeMessage, Role: "user", TextContent: "第二条"},
			{Type: TypeMessage, Role: "assistant", TextContent: "回复二"},
		},
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}

	child, err := p.forkSession(ctx, &forkReq{SessionId: parent.SessionId, AfterSeq: page.Seqs[2]})
	if err != nil {
		t.Fatalf("fork: %v", err)
	}
	if child.ParentSessionId != parent.SessionId {
		t.Fatalf("child parent = %q, want %q", child.ParentSessionId, parent.SessionId)
	}
	if child.Model != "model-a" || child.Workspace != parent.Workspace {
		t.Fatalf("child meta = %+v", child.Meta)
	}
	if child.CopiedFacts != 3 {
		t.Fatalf("copied facts = %d, want 3", child.CopiedFacts)
	}
	childMessages, err := p.messages(ctx, &messagesReq{SessionId: child.SessionId})
	if err != nil {
		t.Fatalf("child messages: %v", err)
	}
	if len(childMessages.Messages) != 3 || childMessages.Messages[2].Text != "第二条" {
		t.Fatalf("child messages = %+v", childMessages.Messages)
	}

	info, err := p.info(ctx, &infoReq{SessionId: parent.SessionId})
	if err != nil {
		t.Fatalf("parent info: %v", err)
	}
	if len(info.ChildrenSessionIds) != 1 || info.ChildrenSessionIds[0] != child.SessionId {
		t.Fatalf("parent children = %v, want [%s]", info.ChildrenSessionIds, child.SessionId)
	}

	// 不带边界：默认取最后一条 user message（seq=3），复制到该消息为止。
	lastUserFork, err := p.forkSession(ctx, &forkReq{SessionId: parent.SessionId})
	if err != nil {
		t.Fatalf("fork with default boundary: %v", err)
	}
	if lastUserFork.CopiedFacts != 3 {
		t.Fatalf("default fork copied = %d, want 3", lastUserFork.CopiedFacts)
	}
	if _, err := p.forkSession(ctx, &forkReq{SessionId: parent.SessionId, AfterSeq: page.Seqs[3]}); pluginsdk.Code(err) != pluginsdk.CodeBadArguments {
		t.Fatalf("assistant boundary fork code = %q, want bad_arguments", pluginsdk.Code(err))
	}
}

func strPtr(v string) *string { return &v }
