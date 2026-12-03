package main

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"testing"
)

func TestWSAcceptKey(t *testing.T) {
	got := wsAcceptKey("dGhlIHNhbXBsZSBub25jZQ==")
	want := "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="
	if got != want {
		t.Fatalf("accept key = %q, want %q", got, want)
	}
}

func TestWriteTextFrameMasksPayload(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	conn := &wsConn{conn: client, reader: bufio.NewReader(client)}
	payload := []byte("hello")
	done := make(chan error, 1)
	go func() { done <- conn.WriteText(payload) }()

	header := make([]byte, 2)
	if _, err := io.ReadFull(server, header); err != nil {
		t.Fatalf("read header: %v", err)
	}
	if header[0] != 0x81 {
		t.Fatalf("first byte = %#x, want 0x81", header[0])
	}
	if header[1]&0x80 == 0 {
		t.Fatal("client frames must be masked")
	}
	length := int(header[1] & 0x7F)
	mask := make([]byte, 4)
	if _, err := io.ReadFull(server, mask); err != nil {
		t.Fatalf("read mask: %v", err)
	}
	masked := make([]byte, length)
	if _, err := io.ReadFull(server, masked); err != nil {
		t.Fatalf("read payload: %v", err)
	}
	decoded := make([]byte, length)
	for index := range masked {
		decoded[index] = masked[index] ^ mask[index%4]
	}
	if !bytes.Equal(decoded, payload) {
		t.Fatalf("payload = %q, want %q", decoded, payload)
	}
	if err := <-done; err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestReadMessageHandlesFragmentationAndPing(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	conn := &wsConn{conn: client, reader: bufio.NewReader(client)}
	go func() {
		_, _ = server.Write(serverFrame(true, wsOpcodePing, []byte("p")))
		_, _ = readClientFrame(server)
		_, _ = server.Write(serverFrame(false, wsOpcodeText, []byte("he")))
		_, _ = server.Write(serverFrame(true, 0x0, []byte("llo")))
	}()

	opcode, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	if opcode != wsOpcodeText {
		t.Fatalf("opcode = %d, want text", opcode)
	}
	if string(payload) != "hello" {
		t.Fatalf("payload = %q, want hello", payload)
	}
}

func TestReadMessageHandlesExtendedLength(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	conn := &wsConn{conn: client, reader: bufio.NewReader(client)}
	payload := bytes.Repeat([]byte("x"), 300)
	go func() {
		_, _ = server.Write(serverFrame(true, wsOpcodeText, payload))
	}()

	opcode, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	if opcode != wsOpcodeText || !bytes.Equal(data, payload) {
		t.Fatalf("opcode=%d len=%d", opcode, len(data))
	}
}

func serverFrame(fin bool, opcode byte, payload []byte) []byte {
	first := opcode
	if fin {
		first |= 0x80
	}
	frame := []byte{first}
	switch {
	case len(payload) < 126:
		frame = append(frame, byte(len(payload)))
	case len(payload) <= 65535:
		frame = append(frame, 126, byte(len(payload)>>8), byte(len(payload)))
	default:
		frame = append(frame, 127, 0, 0, 0, 0,
			byte(len(payload)>>24), byte(len(payload)>>16), byte(len(payload)>>8), byte(len(payload)))
	}
	return append(frame, payload...)
}

func readClientFrame(conn net.Conn) ([]byte, error) {
	header := make([]byte, 2)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, err
	}
	length := int(header[1] & 0x7F)
	mask := make([]byte, 4)
	if _, err := io.ReadFull(conn, mask); err != nil {
		return nil, err
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, err
	}
	for index := range payload {
		payload[index] ^= mask[index%4]
	}
	return payload, nil
}
