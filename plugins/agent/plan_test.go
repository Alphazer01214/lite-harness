package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestNormalizePlanItems(t *testing.T) {
	items, err := normalizePlanItems([]planItem{
		{Text: "  first  ", Status: "done"},
		{ID: "a", Text: "second", Status: "doing"},
		{ID: "a", Text: "third", Status: ""},
	})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %d", len(items))
	}
	if items[0].Text != "first" || items[0].Status != planItemCompleted || items[0].ID != "1" {
		t.Fatalf("item 0 = %+v", items[0])
	}
	if items[1].Status != planItemInProgress || items[2].Status != planItemPending {
		t.Fatalf("statuses = %+v", items)
	}
	if items[2].ID == items[1].ID {
		t.Fatalf("duplicate ids were kept: %+v", items)
	}
}

func TestPlanCheckpointHint(t *testing.T) {
	if got := planCheckpointHint(3, 2, 4, 0); got != "" {
		t.Fatalf("completed plan hint = %q", got)
	}
	got := planCheckpointHint(4, 2, 4, 2)
	if !strings.Contains(got, "2 of 4 items unfinished") || strings.Contains(got, "has not changed") {
		t.Fatalf("fresh hint = %q", got)
	}
	got = planCheckpointHint(10, 2, 4, 2)
	if !strings.Contains(got, "has not changed for 8 steps") {
		t.Fatalf("stale hint = %q", got)
	}
}

func TestPlanUnicodeAndReservedIDs(t *testing.T) {
	text := strings.Repeat("验", maxPlanItemText)
	items, err := normalizePlanItems([]planItem{
		{Text: text}, {ID: "1", Text: "保留显式编号"}, {ID: "1", Text: "重复编号"}, {ID: "3", Text: "检查"},
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, item := range items {
		if item.ID == "" || seen[item.ID] {
			t.Fatalf("non-unique IDs: %+v", items)
		}
		seen[item.ID] = true
	}
	if items[1].ID != "1" || items[3].ID != "3" {
		t.Fatalf("explicit IDs changed: %+v", items)
	}
	if _, err := normalizePlanItems([]planItem{{Text: text + "多"}}); err == nil {
		t.Fatal("overlong text accepted")
	}
}

func TestUnchangedPlanPreservesLastUpdateWithinTurn(t *testing.T) {
	p, host := newToolLoopPlugin(t, 5)
	p.plans = map[string]planSnapshot{}
	p.turns["s"] = &activeTurn{id: "t1"}
	update := func(note string) (string, error) {
		args, _ := json.Marshal(planUpdateArgs{Items: []planItem{{Text: "检查"}}, Note: note})
		body, _ := json.Marshal(planProviderRequest{SessionID: "s", Arguments: args})
		raw, err := p.handlePlanUpdate(context.Background(), &pluginsdk.Request{Payload: body})
		return string(raw), err
	}
	note := strings.Repeat("验", maxPlanNote)
	first, err := update(note)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := update(note); err != nil || again != first || host.count("session.append") != 1 {
		t.Fatalf("identical plan changed: %v", err)
	}
	if _, err := update(note + "多"); err == nil {
		t.Fatal("overlong note accepted")
	}
	if _, err := update("changed"); err != nil {
		t.Fatal(err)
	}
	p.turns["s"] = &activeTurn{id: "t2"}
	if _, err := update("changed"); err != nil || host.count("session.append") != 3 {
		t.Fatalf("changed plan or new turn skipped: %v", err)
	}
}

func TestPlanTurnProgressFiltersOtherTurns(t *testing.T) {
	p := &plugin{plans: map[string]planSnapshot{
		"s": {
			TurnID: "t1",
			Seq:    3,
			Items: []planItem{
				{Status: planItemCompleted},
				{Status: planItemPending},
				{Status: planItemInProgress},
			},
		},
	}}
	exists, seq, total, unfinished := p.planTurnProgress("s", "t1")
	if !exists || seq != 3 || total != 3 || unfinished != 2 {
		t.Fatalf("progress = %v %d %d %d", exists, seq, total, unfinished)
	}
	if exists, _, _, _ := p.planTurnProgress("s", "t2"); exists {
		t.Fatal("plan from another turn must not gate the current turn")
	}
}

func TestNormalizePlanItemsRejectsInvalidInput(t *testing.T) {
	cases := [][]planItem{
		{},
		{{Text: "", Status: "pending"}},
		{{Text: "x", Status: "unknown"}},
	}
	for _, items := range cases {
		if _, err := normalizePlanItems(items); err == nil {
			t.Fatalf("items %+v should be rejected", items)
		}
	}
}

func TestRenderPlan(t *testing.T) {
	content := renderPlan([]planItem{
		{ID: "1", Text: "完成代码", Status: planItemCompleted},
		{ID: "2", Text: "运行截图", Status: planItemInProgress},
		{ID: "3", Text: "代码截图", Status: planItemPending},
	}, "备注")
	for _, want := range []string{"1/3 已完成", "[x] 完成代码", "[>] 运行截图", "[ ] 代码截图", "备注：备注"} {
		if !strings.Contains(content, want) {
			t.Fatalf("render missing %q:\n%s", want, content)
		}
	}
}
