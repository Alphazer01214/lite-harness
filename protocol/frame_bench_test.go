package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

// benchFrame 造一条接近真实形状的请求帧；payload 是合法 JSON 字符串。
func benchFrame(payloadSize int) *Frame {
	body := `{"text":"` + strings.Repeat("x", payloadSize) + `"}`
	return &Frame{
		Version:    FrameVersion,
		ID:         "bench-1",
		Type:       FrameRequest,
		From:       "plugin-a",
		ContextID:  "ctx-1",
		Capability: "loop",
		Method:     "turn",
		Payload:    json.RawMessage(body),
	}
}

var benchSizes = []int{1 << 10, 16 << 10, 1 << 20}

func BenchmarkWriteFrame(b *testing.B) {
	for _, size := range benchSizes {
		frame := benchFrame(size)
		b.Run(fmt.Sprintf("payload=%dKB", size>>10), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(size))
			for i := 0; i < b.N; i++ {
				if err := WriteFrame(io.Discard, frame); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkReadFrame(b *testing.B) {
	for _, size := range benchSizes {
		var buf bytes.Buffer
		if err := WriteFrame(&buf, benchFrame(size)); err != nil {
			b.Fatal(err)
		}
		data := buf.Bytes()
		b.Run(fmt.Sprintf("payload=%dKB", size>>10), func(b *testing.B) {
			reader := bytes.NewReader(data)
			b.ReportAllocs()
			b.SetBytes(int64(size))
			for i := 0; i < b.N; i++ {
				reader.Reset(data)
				if _, err := ReadFrame(reader); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
