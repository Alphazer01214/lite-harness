package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Alphazer01214/lite-harness/eval/agentbench"
)

func main() {
	scenario := flag.String("scenario", "", "l0 | d1 | d2 | r2 | c3")
	base := flag.String("base", "http://127.0.0.1:2333", "Host Web Bridge 地址")
	outRoot := flag.String("out", ".tmp-e2e/eval-2026-12-04/pressure", "输出根目录")
	flag.Parse()

	client := &Client{Base: *base}
	outDir := filepath.Join(*outRoot, *scenario)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fatal(err)
	}
	if abs, err := filepath.Abs(outDir); err == nil {
		outDir = abs // session.create 要求绝对工作区路径
	}
	ctx := context.Background()

	var summary *RunSummary
	switch *scenario {
	case "l0":
		summary = runL0(ctx, client, outDir)
	case "d1":
		summary = runD1(ctx, client, outDir)
	case "d2":
		summary = runD2(ctx, client, outDir)
	case "r2":
		summary = runR2(ctx, client, outDir)
	case "c3":
		summary = runC3(ctx, client, outDir)
	default:
		fatal(fmt.Errorf("unknown scenario %q", *scenario))
	}
	summary.FinishedAt = time.Now().Format(time.RFC3339)
	encoded, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		fatal(err)
	}
	path := filepath.Join(outDir, "summary.json")
	if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("summary written to %s (ops=%d errors=%d)\n", path, summary.Ops, summary.Errors)
}

func newSummary(scenario string) *RunSummary {
	return &RunSummary{
		Scenario:  scenario,
		StartedAt: time.Now().Format(time.RFC3339),
		Checks:    map[string]any{},
		Notes:     []string{},
	}
}

// isUpstream429 区分上游限流与本地错误；上游限额单列（BENCHMARK.md 4.6）。
func isUpstream429(err error) bool {
	return err != nil && strings.Contains(err.Error(), "429")
}

// runL0 基线：空载等待加三档单操作延迟。空载 60 秒，短于条目要求的 5 分钟。
func runL0(ctx context.Context, client *Client, outDir string) *RunSummary {
	s := newSummary("l0")
	s.Notes = append(s.Notes, "空载等待 60 秒（条目要求 5 分钟，冒烟缩短）")
	for i := 0; i < 6; i++ {
		time.Sleep(10 * time.Second)
		fmt.Printf("l0 idle %ds\n", (i+1)*10)
	}

	session, err := client.SessionCreate(ctx, "pressure-l0", outDir)
	if err != nil {
		s.Errors++
		s.Checks["create_error"] = err.Error()
		return s
	}

	type sample struct {
		name  string
		count int
		facts []map[string]any
	}
	build := func(name string, count, factSize, factsPerCall int) sample {
		facts := make([]map[string]any, factsPerCall)
		text := strings.Repeat("x", factSize)
		for i := range facts {
			facts[i] = map[string]any{"type": "message", "role": "user", "text_content": text}
		}
		return sample{name: name, count: count, facts: facts}
	}
	samples := []sample{
		build("d1-small", 20, 2<<10, 1),
		build("d2-500facts", 10, 256, 500),
		build("d3-1_5mb", 5, 1500<<10, 1),
	}

	stats := map[string]Stats{}
	seqOK := true
	expected := 1
	for _, sm := range samples {
		var durations []time.Duration
		for i := 0; i < sm.count; i++ {
			start := time.Now()
			res, err := client.AppendFacts(ctx, session, sm.facts)
			elapsed := time.Since(start)
			s.Ops++
			if err != nil {
				s.Errors++
				if isUpstream429(err) {
					s.Upstream429++
				}
				continue
			}
			durations = append(durations, elapsed)
			for _, seq := range res.Seqs {
				if seq != expected {
					seqOK = false
				}
				expected = seq + 1
			}
		}
		stats[sm.name] = Summarize(durations)
		_ = WriteLatencies(filepath.Join(outDir, "latencies-"+sm.name+".csv"), durations)
		fmt.Printf("l0 %s p95=%.1fms n=%d\n", sm.name, stats[sm.name].P95, stats[sm.name].Count)
	}
	s.Stats = stats
	s.Checks["seq_contiguous"] = seqOK
	return s
}

// runD1 高频小帧：按到达率压 session.append，记录延迟、序号连续与事件放大比。
func runD1(ctx context.Context, client *Client, outDir string) *RunSummary {
	s := newSummary("d1")
	s.Notes = append(s.Notes, "总量 1 万次按 50/200/1000 每秒三档分配 2000/3000/5000（冒烟取样）")

	session, err := client.SessionCreate(ctx, "pressure-d1", outDir)
	if err != nil {
		s.Errors++
		s.Checks["create_error"] = err.Error()
		return s
	}
	sub, err := client.Subscribe(ctx, false)
	if err != nil {
		s.Errors++
		s.Checks["subscribe_error"] = err.Error()
		return s
	}
	defer sub.Close()

	text := strings.Repeat("x", 2<<10)
	type tier struct {
		rate int
		n    int
	}
	tiers := []tier{{50, 2000}, {200, 3000}, {1000, 5000}}
	stats := map[string]Stats{}
	var (
		seqMu  sync.Mutex
		allSeq []int
	)

	for _, t := range tiers {
		var (
			mu        sync.Mutex
			durations []time.Duration
		)
		jobs := make(chan int)
		var wg sync.WaitGroup
		for w := 0; w < 8; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range jobs {
					start := time.Now()
					res, err := client.Append(ctx, session, "message", "user", text)
					elapsed := time.Since(start)
					mu.Lock()
					s.Ops++
					if err != nil {
						s.Errors++
						if isUpstream429(err) {
							s.Upstream429++
						}
					} else {
						durations = append(durations, elapsed)
						seqMu.Lock()
						allSeq = append(allSeq, res.Seqs...)
						seqMu.Unlock()
					}
					mu.Unlock()
				}
			}()
		}
		interval := time.Second / time.Duration(t.rate)
		ticker := time.NewTicker(interval)
		for i := 0; i < t.n; i++ {
			<-ticker.C
			jobs <- i
		}
		ticker.Stop()
		close(jobs)
		wg.Wait()

		name := fmt.Sprintf("rate-%d", t.rate)
		stats[name] = Summarize(durations)
		_ = WriteLatencies(filepath.Join(outDir, "latencies-"+name+".csv"), durations)
		fmt.Printf("d1 %s p95=%.1fms n=%d errors=%d\n", name, stats[name].P95, stats[name].Count, s.Errors)
		time.Sleep(2 * time.Second)
	}

	// 并行完成序不等于分配序，序号按集合校验：1..N 连续且无重复。
	sort.Ints(allSeq)
	seqOK := len(allSeq) == s.Ops-s.Errors
	for i, seq := range allSeq {
		if seq != i+1 {
			seqOK = false
			break
		}
	}
	s.Stats = stats
	s.Checks["seq_contiguous"] = seqOK
	s.Checks["seq_count"] = len(allSeq)
	s.Checks["sse_events"] = sub.Count()
	s.Checks["amplification"] = float64(sub.Count()) / float64(s.Ops)
	s.Notes = append(s.Notes, "一元写路径按设计不产生 UI 流量，放大比接近 0；流式回合的扇出另测")
	return s
}

// runD2 大帧：三档大 Fact 追加，4 路并发，每档独立会话。
func runD2(ctx context.Context, client *Client, outDir string) *RunSummary {
	s := newSummary("d2")

	type item struct {
		name  string
		size  int
		count int
	}
	items := []item{
		{"1mib-x100", 1 << 20, 100},
		{"4mib-x20", 4 << 20, 20},
		{"8mib-x5", 8 << 20, 5},
	}
	stats := map[string]Stats{}
	for _, it := range items {
		session, err := client.SessionCreate(ctx, "pressure-d2-"+it.name, outDir)
		if err != nil {
			s.Errors++
			s.Checks["create_error_"+it.name] = err.Error()
			continue
		}
		text := strings.Repeat("x", it.size)
		var (
			mu        sync.Mutex
			durations []time.Duration
		)
		jobs := make(chan int)
		var wg sync.WaitGroup
		for w := 0; w < 4; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range jobs {
					start := time.Now()
					_, err := client.Append(ctx, session, "message", "user", text)
					elapsed := time.Since(start)
					mu.Lock()
					s.Ops++
					if err != nil {
						s.Errors++
						if isUpstream429(err) {
							s.Upstream429++
						}
					} else {
						durations = append(durations, elapsed)
					}
					mu.Unlock()
				}
			}()
		}
		for i := 0; i < it.count; i++ {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		stats[it.name] = Summarize(durations)
		_ = WriteLatencies(filepath.Join(outDir, "latencies-"+it.name+".csv"), durations)
		fmt.Printf("d2 %s p95=%.1fms n=%d errors=%d\n", it.name, stats[it.name].P95, stats[it.name].Count, s.Errors)
	}
	s.Stats = stats
	s.Checks["max_body"] = "8 MiB 单批，未超 16 MiB 帧上限"
	return s
}

// rawSSE 裸 TCP 发起 SSE 订阅，用于可控的慢客户端实验。
func rawSSE(base string) (net.Conn, error) {
	addr := strings.TrimPrefix(strings.TrimPrefix(base, "http://"), "https://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	request := "GET /bridge/events HTTP/1.1\r\nHost: " + addr + "\r\nAccept: text/event-stream\r\n\r\n"
	if _, err := conn.Write([]byte(request)); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// runR2 慢客户端：暂停一个连接，压 256 KiB 帧 200 次，验证只关慢连接。
func runR2(ctx context.Context, client *Client, outDir string) *RunSummary {
	s := newSummary("r2")

	session, err := client.SessionCreate(ctx, "pressure-r2", outDir)
	if err != nil {
		s.Errors++
		s.Checks["create_error"] = err.Error()
		return s
	}
	healthy, err := client.Subscribe(ctx, false)
	if err != nil {
		s.Errors++
		s.Checks["subscribe_error"] = err.Error()
		return s
	}
	defer healthy.Close()
	slowConn, err := rawSSE(client.Base)
	if err != nil {
		s.Errors++
		s.Checks["slow_dial_error"] = err.Error()
		return s
	}
	defer slowConn.Close()
	time.Sleep(500 * time.Millisecond)

	text := strings.Repeat("x", 256<<10)
	var durations []time.Duration
	for i := 0; i < 200; i++ {
		start := time.Now()
		_, err := client.Append(ctx, session, "message", "user", text)
		durations = append(durations, time.Since(start))
		s.Ops++
		if err != nil {
			s.Errors++
			if isUpstream429(err) {
				s.Upstream429++
			}
		}
	}
	time.Sleep(3 * time.Second)

	// 探测慢连接：读一下就知道服务端是否已断开。
	_ = slowConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 1)
	_, readErr := slowConn.Read(buf)
	slowClosed := readErr != nil
	s.Checks["slow_retired"] = slowClosed
	s.Checks["slow_read_error"] = fmt.Sprint(readErr)
	s.Checks["healthy_events"] = healthy.Count()
	s.Stats = Summarize(durations)
	_ = WriteLatencies(filepath.Join(outDir, "latencies-append.csv"), durations)

	// 恢复重连：新订阅应能继续收流。
	resub, err := client.Subscribe(ctx, false)
	if err == nil {
		time.Sleep(1 * time.Second)
		_, _ = client.Append(ctx, session, "message", "user", "reconnect probe")
		time.Sleep(1 * time.Second)
		s.Checks["reconnect_events"] = resub.Count()
		resub.Close()
	} else {
		s.Checks["reconnect_error"] = err.Error()
	}
	return s
}

// runC3 并发回合：4 会话同时 loop.turn，两个跑完、一个中途取消、一个断开重收。
func runC3(ctx context.Context, client *Client, outDir string) *RunSummary {
	s := newSummary("c3")

	bridge := &agentbench.Bridge{BaseURL: client.Base}
	type outcome struct {
		Session   string              `json:"session"`
		Mode      string              `json:"mode"`
		Status    string              `json:"status"`
		Err       string              `json:"error,omitempty"`
		TurnFacts agentbench.TurnFacts `json:"turn_facts"`
	}
	var (
		mu       sync.Mutex
		outcomes []outcome
	)
	prompt := "这是并发回合压测。请用工具读取本目录的 hello.txt，然后原样复述其内容。"
	runOne := func(idx int, mode string) {
		ws := filepath.Join(outDir, fmt.Sprintf("ws-%d", idx))
		_ = os.MkdirAll(ws, 0o755)
		_ = os.WriteFile(filepath.Join(ws, "hello.txt"), []byte(fmt.Sprintf("hello from c3-%d", idx)), 0o644)

		watch := &agentbench.Watch{}
		payload, _ := jsonMarshal(map[string]any{
			"workspace":  ws,
			"session_id": fmt.Sprintf("pressure-c3-%d-%d", idx, time.Now().UnixNano()),
			"user_input": prompt,
		})
		callID := fmt.Sprintf("pressure-c3-%d-%d-call", idx, time.Now().UnixNano())
		out := outcome{Mode: mode}

		switch mode {
		case "cancel":
			callCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			done := make(chan struct{})
			go func() {
				defer close(done)
				stream, err := bridge.Call(callCtx, callID, "loop", "turn", payload, watch.OnEvent)
				if err != nil {
					out.Err = err.Error()
					out.Status = "cancelled"
					return
				}
				out.Status = stream.Status
			}()
			time.Sleep(2 * time.Second)
			_, _ = client.Unary(ctx, callID+"-cancel", "loop", "cancel",
				jsonRaw(map[string]any{"session_id": watch.SessionID}))
			<-done
		case "refresh":
			callCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			if err := bridge.StartCall(callCtx, callID, "loop", "turn", payload); err != nil {
				out.Err = err.Error()
			} else {
				time.Sleep(1500 * time.Millisecond)
				cancel() // 模拟刷新：断开附着，调用由 Host 持有
				time.Sleep(500 * time.Millisecond)
				stream, err := bridge.Attach(context.Background(), callID, 0, watch.OnEvent)
				if err != nil {
					out.Err = err.Error()
				} else {
					out.Status = stream.Status
				}
			}
		default:
			stream, err := bridge.Call(ctx, callID, "loop", "turn", payload, watch.OnEvent)
			if err != nil {
				out.Err = err.Error()
				out.Status = "failed"
			} else {
				out.Status = stream.Status
			}
		}
		// loop.turn 自建会话：真实 ID 取 loop.started 事件，其次取请求值。
		realSession := watch.SessionID
		if realSession == "" {
			var req struct {
				SessionId string `json:"session_id"`
			}
			_ = json.Unmarshal(payload, &req)
			realSession = req.SessionId
		}
		out.Session = realSession
		out.TurnFacts = bridge.CollectFacts(ctx, realSession)
		mu.Lock()
		outcomes = append(outcomes, out)
		s.Ops++
		mu.Unlock()
	}

	modes := []string{"run", "run", "cancel", "refresh"}
	var wg sync.WaitGroup
	for i, mode := range modes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runOne(i, mode)
		}()
	}
	wg.Wait()

	terminal := 0
	isolated := true
	for _, out := range outcomes {
		if out.Status == "finished" || out.Status == "cancelled" || out.Status == "failed" {
			terminal++
		}
		if out.TurnFacts.CollectErr != "" || out.Err != "" {
			s.Errors++
		}
		if out.TurnFacts.FactCount == 0 {
			isolated = false
		}
	}
	s.Checks["terminal_calls"] = fmt.Sprintf("%d/%d", terminal, len(modes))
	s.Checks["all_sessions_have_facts"] = isolated
	raw, _ := json.MarshalIndent(outcomes, "", "  ")
	_ = os.WriteFile(filepath.Join(outDir, "outcomes.json"), raw, 0o644)
	return s
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func jsonRaw(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "pressure:", err)
	os.Exit(1)
}
