package host

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Alphazer01214/lite-harness/internal/plugin"
)

// BenchmarkNextHop 测选路：消费链长度对单次路由解析的影响。
func BenchmarkNextHop(b *testing.B) {
	for _, consumers := range []int{2, 8, 32} {
		b.Run(fmt.Sprintf("consumers=%d", consumers), func(b *testing.B) {
			manifests := []plugin.Manifest{providerManifest("owner", "x")}
			names := make([]string, 0, consumers)
			for i := 0; i < consumers; i++ {
				name := fmt.Sprintf("c%d", i)
				names = append(names, name)
				manifests = append(manifests, consumerManifest(name, i+1))
			}
			th := newTestHost(b, manifests, names...)
			th.setRoute("x", "y", "owner")
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := th.nextHop("x", "y", "", FramePriorityMax); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkCallRoundTrip 测 pending 闭环：一次 Host 发起的同步调用走完
// 请求写出、路由、响应改写与投递的全链路。
func BenchmarkCallRoundTrip(b *testing.B) {
	th := newTestHost(b, []plugin.Manifest{providerManifest("p", "x")})
	th.setRoute("x", "y", "p")

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case frame := <-th.instances["p"].frames:
				if frame.Type != FrameRequest {
					continue
				}
				th.send("p", &Frame{
					Version:    FrameVersion,
					ID:         frame.ID,
					Type:       FrameResponse,
					Capability: frame.Capability,
					Method:     frame.Method,
				})
			}
		}
	}()

	payload := json.RawMessage(`{}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := th.CallWithEvents(context.Background(), "bench", "x", "y", payload, func(*Frame) {})
		if err != nil {
			b.Fatal(err)
		}
		if res.ErrorCode != "" {
			b.Fatal(res.ErrorMsg)
		}
	}
}
