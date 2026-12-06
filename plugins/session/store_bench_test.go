package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func benchFactIn(text string) factIn {
	return factIn{Type: TypeMessage, Role: "user", TextContent: text}
}

func benchStore(b *testing.B, facts int) *store {
	b.Helper()
	path := filepath.Join(b.TempDir(), "bench.jsonl")
	st, err := createStore(path, "bench", Meta{
		SessionId: "bench",
		Workspace: "/bench",
		Origin:    "agent",
	})
	if err != nil {
		b.Fatal(err)
	}
	if facts > 0 {
		text := strings.Repeat("x", 256)
		ins := make([]factIn, facts)
		for i := range ins {
			ins[i] = benchFactIn(text)
		}
		if _, _, err := st.appendBatch(ins); err != nil {
			b.Fatal(err)
		}
	}
	b.Cleanup(func() { st.close() })
	return st
}

// BenchmarkAppendBatch 测 Facts 写入：批量大小对 JSONL 追加吞吐的影响。
func BenchmarkAppendBatch(b *testing.B) {
	for _, batch := range []int{1, 50} {
		b.Run(fmt.Sprintf("batch=%d", batch), func(b *testing.B) {
			st := benchStore(b, 0)
			text := strings.Repeat("x", 256)
			ins := make([]factIn, batch)
			for i := range ins {
				ins[i] = benchFactIn(text)
			}
			b.ReportAllocs()
			b.SetBytes(int64(batch))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := st.appendBatch(ins); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkReadFacts 测 Facts 读取：千条规模的整读开销。
func BenchmarkReadFacts(b *testing.B) {
	st := benchStore(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := st.readFacts(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkOpenStoreRecover 测恢复：重开千条日志并重建计数。
func BenchmarkOpenStoreRecover(b *testing.B) {
	path := filepath.Join(b.TempDir(), "bench.jsonl")
	st, err := createStore(path, "bench", Meta{
		SessionId: "bench",
		Workspace: "/bench",
		Origin:    "agent",
	})
	if err != nil {
		b.Fatal(err)
	}
	text := strings.Repeat("x", 256)
	ins := make([]factIn, 1000)
	for i := range ins {
		ins[i] = benchFactIn(text)
	}
	if _, _, err := st.appendBatch(ins); err != nil {
		b.Fatal(err)
	}
	st.close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reopened, err := openStore(path, "bench")
		if err != nil {
			b.Fatal(err)
		}
		reopened.close()
	}
}
