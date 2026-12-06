package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"sort"
	"time"
)

// Stats 是一组延迟样本的分位统计（毫秒）。
type Stats struct {
	Count int     `json:"count"`
	P50   float64 `json:"p50_ms"`
	P95   float64 `json:"p95_ms"`
	P99   float64 `json:"p99_ms"`
	Max   float64 `json:"max_ms"`
	Avg   float64 `json:"avg_ms"`
}

// Summarize 计算分位数；样本为空返回零值。
func Summarize(durations []time.Duration) Stats {
	if len(durations) == 0 {
		return Stats{}
	}
	ms := make([]float64, len(durations))
	sum := 0.0
	for i, d := range durations {
		ms[i] = float64(d) / 1e6
		sum += ms[i]
	}
	sort.Float64s(ms)
	pick := func(p float64) float64 {
		idx := int(float64(len(ms)-1) * p)
		return ms[idx]
	}
	return Stats{
		Count: len(ms),
		P50:   pick(0.50),
		P95:   pick(0.95),
		P99:   pick(0.99),
		Max:   ms[len(ms)-1],
		Avg:   sum / float64(len(ms)),
	}
}

// WriteLatencies 把原始延迟样本落盘，便于复核分位数。
func WriteLatencies(path string, durations []time.Duration) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	_ = writer.Write([]string{"index", "ms"})
	for i, d := range durations {
		_ = writer.Write([]string{fmt.Sprint(i), fmt.Sprintf("%.3f", float64(d)/1e6)})
	}
	return nil
}

// RunSummary 是一个场景的运行摘要（summary.json）。
type RunSummary struct {
	Scenario    string         `json:"scenario"`
	StartedAt   string         `json:"started_at"`
	FinishedAt  string         `json:"finished_at"`
	Environment map[string]any `json:"environment,omitempty"`
	Ops         int            `json:"ops"`
	Errors      int            `json:"errors"`
	Upstream429 int            `json:"upstream_429"`
	Stats       any            `json:"stats,omitempty"`
	Checks      map[string]any `json:"checks,omitempty"`
	Notes       []string       `json:"notes,omitempty"`
}
