package main

import (
	"context"
	"fmt"
	"testing"
)

func TestSessionChangesCoalesceAndInvalidate(t *testing.T) {
	p := newPluginAtDir(t.TempDir())
	defer p.close()
	p.changes = &changePublisher{}
	ctx := context.Background()
	m, err := p.create(ctx, &createReq{Workspace: t.TempDir(), Facts: []factIn{{Type: TypeMessage, Role: "user"}}})
	if err != nil {
		t.Fatal(err)
	}
	id := m.SessionId
	appendOne := func() {
		if _, err := p.appendFacts(ctx, &appendReq{SessionId: id, Facts: []factIn{{Type: "plan"}}}); err != nil {
			t.Fatal(err)
		}
	}
	appendOne()
	title := "changed"
	if _, err := p.update(ctx, &updateReq{SessionId: id, Title: &title}); err != nil {
		t.Fatal(err)
	}
	b := p.changes.drain(p)
	if len(b.Sessions) != 1 || b.Sessions[0].Title != title || b.Sessions[0].FactCnt != 2 || b.Sessions[0].MessageCnt != 1 {
		t.Fatalf("%+v", b)
	}
	first := b.Sessions[0]
	if _, err := p.truncateSession(ctx, &truncateReq{SessionId: id, AfterSeq: 1}); err != nil {
		t.Fatal(err)
	}
	appendOne()
	next := p.changes.drain(p).Sessions[0]
	page, err := p.facts(ctx, &factsReq{SessionId: id})
	if err != nil || first.HistoryID == next.HistoryID || next.HistoryID != page.HistoryID || next.Revision <= first.Revision || first.NextSeq != next.NextSeq {
		t.Fatalf("rollback %+v %+v %v", first, next, err)
	}
	if _, err := p.deleteSession(ctx, &deleteReq{SessionId: id}); err != nil {
		t.Fatal(err)
	}
	if d := p.changes.drain(p); len(d.Deleted) != 1 || d.Deleted[0] != id {
		t.Fatalf("delete %+v", d)
	}
	for i := range maxDirtySessions + 1 {
		p.changes.mark(fmt.Sprint(i))
	}
	if !p.changes.drain(p).Resync {
		t.Fatal("overflow needs resync")
	}
}

func TestIdleHandleReopensWithoutReusingDeletedStore(t *testing.T) {
	p := newPluginAtDir(t.TempDir())
	defer p.close()
	ctx := context.Background()
	m, err := p.create(ctx, &createReq{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	st := p.reg[m.SessionId]
	for i := 1; i <= 2; i++ {
		st.releaseFile()
		if _, _, err := st.appendBatch([]factIn{{Type: TypeMessage, Role: "user"}}); err != nil {
			t.Fatal(err)
		}
		st.releaseFile()
		page, err := st.page(ctx, factsReq{}, false)
		if err != nil || len(page.Facts) != i || page.NextSeq != i+1 {
			t.Fatalf("page %+v %v", page, err)
		}
	}
	st.close()
	if _, _, err := st.appendBatch([]factIn{{Type: TypeMessage}}); err == nil {
		t.Fatal("reopened closed session")
	}
}
