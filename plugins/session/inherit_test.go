package main

import (
	"context"
	"github.com/Alphazer01214/lite-harness/pluginsdk"
	"testing"
)

func TestVersionedAppendAndStateAtBoundary(t *testing.T) {
	ctx := context.Background()
	p := newPluginAtDir(t.TempDir())
	defer p.close()
	meta, err := p.create(ctx, &createReq{Workspace: t.TempDir(), Facts: []factIn{
		{Type: TypeMessage, Role: "user", TextContent: "first"},
		{Type: "state", Role: "host", Inherit: true, TextContent: "old"},
		{Type: TypeMessage, Role: "assistant", TextContent: "discarded"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := meta.SessionId
	info, err := p.info(ctx, &infoReq{SessionId: id})
	if err != nil {
		t.Fatal(err)
	}
	v := historyVersion{HistoryID: info.HistoryID, Revision: info.Revision}
	req := &appendReq{SessionId: id, Expected: &v, Facts: []factIn{{Type: "state", Role: "host", Inherit: true, TextContent: "latest"}}}
	if _, err = p.appendFacts(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err = p.appendFacts(ctx, req); pluginsdk.Code(err) != "session_conflict" {
		t.Fatalf("stale write accepted: %v", err)
	}
	child, err := p.forkSession(ctx, &forkReq{SessionId: id, AfterSeq: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.truncateSession(ctx, &truncateReq{SessionId: id, AfterSeq: 1}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{id, child.SessionId} {
		out, err := p.facts(ctx, &factsReq{SessionId: key})
		if err != nil || len(out.Facts) != 2 || out.Facts[1].InheritedThrough != 1 || out.Facts[1].TextContent != "latest" || out.NextSeq != 3 {
			t.Fatalf("boundary state: %+v %v", out, err)
		}
	}
	info, err = p.info(ctx, &infoReq{SessionId: id})
	if err != nil {
		t.Fatal(err)
	}
	v.Revision = info.Revision
	if _, err = p.appendFacts(ctx, req); pluginsdk.Code(err) != "session_conflict" {
		t.Fatalf("reused seq accepted: %v", err)
	}
}
