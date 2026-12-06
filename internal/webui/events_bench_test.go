package webui

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func benchPayload() json.RawMessage {
	return json.RawMessage(`{"text":"` + strings.Repeat("x", 1<<10) + `"}`)
}

// startDrainers 给每个订阅者起一个消费协程，模拟页面正常收流。
// 消费协程先就绪再开测，避免启动竞态把订阅缓冲打满。
func startDrainers(b *testing.B, hub *sseHub, subs int) {
	b.Helper()
	stop := make(chan struct{})
	b.Cleanup(func() {
		close(stop)
		hub.closeAll()
	})
	var ready sync.WaitGroup
	ready.Add(subs)
	for i := 0; i < subs; i++ {
		sub := hub.add()
		go func() {
			ready.Done()
			for {
				select {
				case <-stop:
					return
				case <-sub.ch:
				}
			}
		}()
	}
	ready.Wait()
	time.Sleep(10 * time.Millisecond)
}

// paceConsumers 让出 CPU 给消费协程。合成循环的广播节奏远快于真实页面，
// 不让出就会把订阅缓冲打满，测到的是丢弃路径而不是投递路径。
func paceConsumers(i int) {
	if i&31 == 0 {
		runtime.Gosched()
	}
}

// BenchmarkSSEBroadcast 测 UI 事件扇出：订阅者数量对单次广播耗时的影响。
func BenchmarkSSEBroadcast(b *testing.B) {
	for _, subs := range []int{2, 16, 64} {
		b.Run(fmt.Sprintf("subs=%d", subs), func(b *testing.B) {
			hub := newSSEHub()
			startDrainers(b, hub, subs)
			event := &sseEvent{ID: 1, Name: "call.phase", Data: benchPayload()}
			missed := 0
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				paceConsumers(i)
				if !hub.broadcast(event) {
					missed++
				}
			}
			b.StopTimer()
			if b.N-missed == 0 {
				b.Fatal("no delivery")
			}
			b.ReportMetric(float64(missed)/float64(b.N), "missed/op")
		})
	}
}

// BenchmarkEnqueueUI 测发布整条路径：信封编码加两路总线分发。
func BenchmarkEnqueueUI(b *testing.B) {
	hub := newSSEHub()
	startDrainers(b, hub, 16)
	server := &Server{events: hub}
	envelope := &uiEnvelope{Type: "call", Payload: benchPayload()}
	missed := 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		paceConsumers(i)
		envelope.Seq = 0
		if !server.enqueueUI(envelope) {
			missed++
		}
	}
	b.StopTimer()
	if b.N-missed == 0 {
		b.Fatal("no delivery")
	}
	b.ReportMetric(float64(missed)/float64(b.N), "missed/op")
}
