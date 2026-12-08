// agentbench 驱动一个评测回合：经 Web Bridge 调 loop.turn，
// 收齐事件后用 session.facts 聚合指标，输出结果 JSON。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Alphazer01214/lite-harness/eval/agentbench"
)

func main() {
	base := flag.String("base", "http://127.0.0.1:2333", "Host Web Bridge 地址")
	workspace := flag.String("workspace", "", "题目工作区目录")
	session := flag.String("session", "", "会话 ID，一题一个")
	model := flag.String("model", "", "模型 ID，留空用默认模型")
	input := flag.String("input", "", "题面文本")
	inputFile := flag.String("input-file", "", "题面文件，与 -input 二选一")
	timeout := flag.Duration("timeout", 30*time.Minute, "单回合超时")
	out := flag.String("out", "", "结果 JSON 输出路径，默认 stdout")
	flag.Parse()

	userInput := *input
	if *inputFile != "" {
		data, err := os.ReadFile(*inputFile)
		if err != nil {
			fatal(err)
		}
		userInput = string(data)
	}
	if *workspace == "" || *session == "" || userInput == "" {
		fatal(fmt.Errorf("-workspace、-session 与题面缺一不可"))
	}

	callID := fmt.Sprintf("%s-%d", *session, time.Now().UnixNano())
	payload, err := json.Marshal(map[string]any{
		"workspace":  *workspace,
		"session_id": *session,
		"user_input": userInput,
		"model":      *model,
	})
	if err != nil {
		fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	bridge := &agentbench.Bridge{BaseURL: *base}
	watch := &agentbench.Watch{}
	start := time.Now()
	stream, err := bridge.Call(ctx, callID, "loop", "turn", payload, watch.OnEvent)
	if err != nil {
		fatal(err)
	}
	wall := time.Since(start).Milliseconds()

	result := agentbench.RunResult{
		CallID:      callID,
		SessionID:   stream.SessionID,
		Status:      stream.Status,
		WallTimeMS:  wall,
		EventCount:  stream.EventCount,
		EventMethod: stream.EventMethod,
		CollectedAt: time.Now().Format(time.RFC3339),
	}
	if stream.Response != nil {
		result.Response = stream.Response.Payload
		if stream.Response.ErrorCode != "" {
			result.Status = "failed"
		}
	}
	// 真实会话 ID 优先取 loop.started 事件，其次取响应，最后才用请求值。
	sessionID := watch.SessionID
	if sessionID == "" {
		var resp struct {
			SessionId string `json:"session_id"`
		}
		_ = json.Unmarshal(stream.Response.Payload, &resp)
		sessionID = resp.SessionId
	}
	if sessionID == "" {
		sessionID = *session
	}
	result.SessionID = sessionID
	result.Turn = bridge.CollectFacts(ctx, sessionID)

	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fatal(err)
	}
	encoded = append(encoded, '\n')
	if *out == "" {
		_, _ = os.Stdout.Write(encoded)
		return
	}
	if err := os.WriteFile(*out, encoded, 0o644); err != nil {
		fatal(err)
	}
	fmt.Fprintf(os.Stderr, "result written to %s\n", *out)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "agentbench:", err)
	os.Exit(1)
}
