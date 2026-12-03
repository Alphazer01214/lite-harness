package main

import (
	"strings"
	"testing"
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
