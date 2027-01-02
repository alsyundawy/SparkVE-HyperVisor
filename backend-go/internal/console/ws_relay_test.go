package console

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebSocketAcceptAndFrameRoundTrip(t *testing.T) {
	// Official RFC 6455 section 1.3 test vector.
	got, err := ComputeAcceptKey("dGhlIHNhbXBsZSBub25jZQ==")
	if err != nil || got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("unexpected accept key: %q err=%v", got, err)
	}
	var out bytes.Buffer
	if err := WriteServerFrame(&out, 0x2, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadMaskedClientFrame(&out); err == nil {
		t.Fatal("expected unmasked client frame rejection")
	}
	// Construct valid masked client frame for "hi".
	mask := []byte{0x11, 0x22, 0x33, 0x44}
	masked := []byte{0x82, 0x82, mask[0], mask[1], mask[2], mask[3], 'h' ^ mask[0], 'i' ^ mask[1]}
	op, payload, err := ReadMaskedClientFrame(bytes.NewReader(masked))
	if err != nil || op != 0x2 || string(payload) != "hi" {
		t.Fatalf("unexpected masked decode: op=%d payload=%q err=%v", op, string(payload), err)
	}
	// Reject fragmented (FIN=0) and reserved-bit frames.
	frag := []byte{0x02, 0x82, mask[0], mask[1], mask[2], mask[3], 'h' ^ mask[0], 'i' ^ mask[1]}
	if _, _, err := ReadMaskedClientFrame(bytes.NewReader(frag)); err == nil {
		t.Fatal("expected fragmented frame rejection")
	}
	rsv := []byte{0xC2, 0x82, mask[0], mask[1], mask[2], mask[3], 'h' ^ mask[0], 'i' ^ mask[1]}
	if _, _, err := ReadMaskedClientFrame(bytes.NewReader(rsv)); err == nil {
		t.Fatal("expected RSV-bit frame rejection")
	}
}

func TestDialAndRelayNegotiatesBinarySubprotocol(t *testing.T) {
	cases := []struct {
		name string
		hdrs []string
		want string
	}{
		{name: "empty", hdrs: nil, want: ""},
		{name: "binary-only", hdrs: []string{"binary"}, want: "binary"},
		{name: "mixed-case-list", hdrs: []string{"chat, BINARY"}, want: "binary"},
		{name: "multi-header", hdrs: []string{"base64", "binary"}, want: "binary"},
		{name: "other-only", hdrs: []string{"chat, superchat"}, want: ""},
	}
	for _, tc := range cases {
		if got := negotiateSubprotocol(tc.hdrs); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock backend: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		buf := make([]byte, 64)
		n, readErr := conn.Read(buf)
		if readErr == nil && n > 0 {
			_, _ = conn.Write(buf[:n])
		}
	}()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = DialAndRelay(r.Context(), w, r, ln.Addr().String())
	}))
	defer srv.Close()

	conn, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial ws server: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	wsNonce := base64.StdEncoding.EncodeToString([]byte("the sample nonce"))
	req := "GET /ws HTTP/1.1\r\n" +
		"Host: " + srv.Listener.Addr().String() + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + wsNonce + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Protocol: chat, binary\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatalf("write upgrade req: %v", err)
	}
	br := bufio.NewReader(conn)
	var respHeaders strings.Builder
	for {
		line, readErr := br.ReadString('\n')
		if readErr != nil {
			t.Fatalf("read handshake line: %v", readErr)
		}
		respHeaders.WriteString(line)
		if line == "\r\n" {
			break
		}
	}
	hdrText := respHeaders.String()
	if !strings.Contains(hdrText, "101 Switching Protocols") {
		t.Fatalf("expected 101 response, got %q", hdrText)
	}
	if !strings.Contains(hdrText, "Sec-WebSocket-Protocol: binary\r\n") {
		t.Fatalf("expected negotiated Sec-WebSocket-Protocol: binary header, got %q", hdrText)
	}
}
