package agentbench

import (
	"encoding/json"
	"testing"
)

func TestCollectNewestPages(t *testing.T) {
	for _, n := range []int{0, 499, 500, 501, 1001} {
		rows := make([]factRow, n)
		for i := range rows {
			rows[i] = factRow{Seq: i + 1, Type: "usage", Meta: json.RawMessage(`{"total_tokens":3}`)}
		}
		if n > 0 {
			rows[0] = factRow{Seq: 1, Type: "turn_end", Meta: json.RawMessage(`{"status":"error"}`)}
			rows[n-1] = factRow{Seq: n, Type: "turn_end", Meta: json.RawMessage(`{"status":"ok"}`)}
		}
		summary := collectPages(func(before int) (factPage, error) {
			end := n
			if before > 0 {
				end = before - 1
			}
			start := max(end-500, 0)
			return factPage{Facts: rows[start:end], HasMore: start > 0}, nil
		})
		if summary.CollectErr != "" || summary.FactCount != n || summary.Usage.TotalTokens != max(n-2, 0)*3 || n > 0 && summary.TurnStatus != "ok" {
			t.Fatalf("n=%d: %+v", n, summary)
		}
	}
}

func TestRejectStalledPage(t *testing.T) {
	s := collectPages(func(int) (factPage, error) { return factPage{Facts: []factRow{{Seq: 1}}, HasMore: true}, nil })
	if s.CollectErr == "" || s.FactCount != 1 {
		t.Fatalf("%+v", s)
	}
}
