package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	wsOpcodeText   = 0x1
	wsOpcodeBinary = 0x2
	wsOpcodeClose  = 0x8
	wsOpcodePing   = 0x9
	wsOpcodePong   = 0xA

	wsHandshakeGUID   = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxWSMessageBytes = 64 << 20
)

type wsConn struct {
	conn    net.Conn
	reader  *bufio.Reader
	writeMu sync.Mutex
}

func wsDial(ctx context.Context, rawURL string) (*wsConn, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "ws" {
		return nil, fmt.Errorf("unsupported WebSocket scheme %q", parsed.Scheme)
	}
	host := parsed.Host
	if parsed.Port() == "" {
		host = net.JoinHostPort(parsed.Hostname(), "80")
	}

	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(10 * time.Second)
	}
	_ = conn.SetDeadline(deadline)

	reader := bufio.NewReaderSize(conn, 32*1024)
	if err := wsHandshake(conn, reader, parsed); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return &wsConn{conn: conn, reader: reader}, nil
}

func wsHandshake(conn net.Conn, reader *bufio.Reader, target *url.URL) error {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	key := base64.StdEncoding.EncodeToString(nonce)
	path := target.RequestURI()
	if path == "" {
		path = "/"
	}
	request := strings.Join([]string{
		"GET " + path + " HTTP/1.1",
		"Host: " + target.Host,
		"Upgrade: websocket",
		"Connection: Upgrade",
		"Sec-WebSocket-Key: " + key,
		"Sec-WebSocket-Version: 13",
		"",
		"",
	}, "\r\n")
	if _, err := conn.Write([]byte(request)); err != nil {
		return err
	}

	textReader := textproto.NewReader(reader)
	statusLine, err := textReader.ReadLine()
	if err != nil {
		return fmt.Errorf("read WebSocket handshake: %w", err)
	}
	fields := strings.SplitN(statusLine, " ", 3)
	if len(fields) < 2 || fields[1] != "101" {
		return fmt.Errorf("WebSocket handshake rejected: %s", statusLine)
	}
	headers, err := textReader.ReadMIMEHeader()
	if err != nil {
		return fmt.Errorf("read WebSocket headers: %w", err)
	}
	if !strings.EqualFold(headers.Get("Upgrade"), "websocket") {
		return errors.New("WebSocket handshake is missing Upgrade: websocket")
	}
	if expected := wsAcceptKey(key); !strings.EqualFold(headers.Get("Sec-WebSocket-Accept"), expected) {
		return errors.New("WebSocket handshake returned a bad Sec-WebSocket-Accept")
	}
	return nil
}

func wsAcceptKey(key string) string {
	sum := sha1.Sum([]byte(key + wsHandshakeGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func (c *wsConn) WriteText(payload []byte) error {
	return c.writeFrame(wsOpcodeText, payload)
}

func (c *wsConn) writeFrame(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	header := make([]byte, 0, 14)
	header = append(header, 0x80|opcode)
	length := len(payload)
	switch {
	case length < 126:
		header = append(header, byte(length)|0x80)
	case length <= 65535:
		header = append(header, 126|0x80, byte(length>>8), byte(length))
	default:
		header = append(header, 127|0x80)
		var encoded [8]byte
		binary.BigEndian.PutUint64(encoded[:], uint64(length))
		header = append(header, encoded[:]...)
	}

	mask := [4]byte{}
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	header = append(header, mask[:]...)

	frame := make([]byte, len(header)+length)
	copy(frame, header)
	for index, value := range payload {
		frame[len(header)+index] = value ^ mask[index%4]
	}
	_, err := c.conn.Write(frame)
	return err
}

// ReadMessage returns one complete text or binary message. Control frames are
// handled internally and do not surface to the caller.
func (c *wsConn) ReadMessage() (byte, []byte, error) {
	var messageOpcode byte
	var payload []byte
	fragmented := false

	for {
		fin, opcode, data, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch opcode {
		case wsOpcodePing:
			_ = c.writeFrame(wsOpcodePong, data)
			continue
		case wsOpcodePong:
			continue
		case wsOpcodeClose:
			_ = c.writeFrame(wsOpcodeClose, nil)
			return 0, nil, io.EOF
		case 0x0:
			if !fragmented {
				return 0, nil, errors.New("unexpected WebSocket continuation frame")
			}
			payload = append(payload, data...)
			if len(payload) > maxWSMessageBytes {
				return 0, nil, errors.New("WebSocket message is too large")
			}
			if fin {
				return messageOpcode, payload, nil
			}
		case wsOpcodeText, wsOpcodeBinary:
			if fragmented {
				return 0, nil, errors.New("new WebSocket data frame before continuation finished")
			}
			messageOpcode = opcode
			payload = append(payload, data...)
			if len(payload) > maxWSMessageBytes {
				return 0, nil, errors.New("WebSocket message is too large")
			}
			if fin {
				return messageOpcode, payload, nil
			}
			fragmented = true
		default:
			return 0, nil, fmt.Errorf("unsupported WebSocket opcode %d", opcode)
		}
	}
}

func (c *wsConn) readFrame() (bool, byte, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(c.reader, head[:]); err != nil {
		return false, 0, nil, err
	}
	fin := head[0]&0x80 != 0
	if head[0]&0x70 != 0 {
		return false, 0, nil, errors.New("WebSocket frame uses reserved bits")
	}
	opcode := head[0] & 0x0F
	masked := head[1]&0x80 != 0

	length := int64(head[1] & 0x7F)
	switch length {
	case 126:
		var extended [2]byte
		if _, err := io.ReadFull(c.reader, extended[:]); err != nil {
			return false, 0, nil, err
		}
		length = int64(binary.BigEndian.Uint16(extended[:]))
	case 127:
		var extended [8]byte
		if _, err := io.ReadFull(c.reader, extended[:]); err != nil {
			return false, 0, nil, err
		}
		value := binary.BigEndian.Uint64(extended[:])
		if value > maxWSMessageBytes {
			return false, 0, nil, errors.New("WebSocket frame is too large")
		}
		length = int64(value)
	}
	if length < 0 || length > maxWSMessageBytes {
		return false, 0, nil, errors.New("WebSocket frame is too large")
	}

	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.reader, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.reader, payload); err != nil {
		return false, 0, nil, err
	}
	if masked {
		for index := range payload {
			payload[index] ^= mask[index%4]
		}
	}
	return fin, opcode, payload, nil
}

func (c *wsConn) Close() error {
	_ = c.writeFrame(wsOpcodeClose, nil)
	return c.conn.Close()
}
