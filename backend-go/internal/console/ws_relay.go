// Package console — stdlib-only RFC 6455 WebSocket upgrade & confined VNC/PTY relay engine (HYP-04).
package console

import (
	"bufio"
	"context"
	"crypto/sha1" // #nosec G505 -- RFC 6455 section 1.3 requires SHA-1 for Sec-WebSocket-Accept handshake.
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID         = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxWSFrameSize = 64 * 1024
)

// ErrPostHijack wraps errors returned after hj.Hijack() has transferred ownership
// of the underlying TCP connection, signaling callers not to write HTTP responses.
var ErrPostHijack = errors.New("websocket relay failed after connection hijack")

// ComputeAcceptKey computes the RFC 6455 Sec-WebSocket-Accept header value.
func ComputeAcceptKey(clientKey string) (string, error) {
	key := strings.TrimSpace(clientKey)
	if len(key) < 16 || strings.ContainsAny(key, "\r\n ") {
		return "", errors.New("invalid Sec-WebSocket-Key")
	}
	h := sha1.New() // #nosec G401 -- RFC 6455 section 1.3 mandates SHA-1 for Sec-WebSocket-Accept handshake (not cryptographic storage).
	_, _ = io.WriteString(h, key+wsGUID)
	return base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
}

// ReadMaskedClientFrame decodes one RFC 6455 masked client frame (enforces mandatory masking & size bound).
func ReadMaskedClientFrame(r io.Reader) (opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	if hdr[0]&0x70 != 0 {
		return 0, nil, errors.New("RFC 6455 violation: reserved bits must be zero")
	}
	opcode = hdr[0] & 0x0f
	if hdr[0]&0x80 == 0 {
		return 0, nil, errors.New("fragmented WebSocket frames are not supported by relay")
	}
	masked := hdr[1]&0x80 != 0
	if !masked {
		return 0, nil, errors.New("RFC 6455 violation: client frame must be masked")
	}
	length := uint64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		return 0, nil, errors.New("frame exceeds 64 KiB relay cap")
	}
	if length > maxWSFrameSize {
		return 0, nil, errors.New("frame exceeds 64 KiB relay cap")
	}
	var maskKey [4]byte
	if _, err := io.ReadFull(r, maskKey[:]); err != nil {
		return 0, nil, err
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, nil, err
	}
	for i := range buf {
		buf[i] ^= maskKey[i%4]
	}
	return opcode, buf, nil
}

// WriteServerFrame encodes one unmasked RFC 6455 server frame (<= 64 KiB) in a single write.
func WriteServerFrame(w io.Writer, opcode byte, payload []byte) error {
	if len(payload) > maxWSFrameSize {
		return errors.New("payload exceeds 64 KiB relay cap")
	}
	hdrLen := 2
	if len(payload) >= 126 {
		hdrLen = 4
	}
	frame := make([]byte, hdrLen+len(payload))
	frame[0] = 0x80 | (opcode & 0x0f)
	if len(payload) < 126 {
		frame[1] = byte(len(payload) & 0x7f) // #nosec G115 -- guarded by len(payload) < 126.
	} else {
		frame[1] = 126
		frame[2] = byte((len(payload) >> 8) & 0xff) // #nosec G115 -- guarded by len(payload) <= maxWSFrameSize (64 KiB).
		frame[3] = byte(len(payload) & 0xff)        // #nosec G115 -- guarded by len(payload) <= maxWSFrameSize (64 KiB).
	}
	copy(frame[hdrLen:], payload)
	_, err := w.Write(frame)
	return err
}

func negotiateSubprotocol(headerValues []string) string {
	for _, raw := range headerValues {
		for _, part := range strings.Split(raw, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "binary") {
				return "binary"
			}
		}
	}
	return ""
}

// DialAndRelay upgrades an HTTP request to WebSocket and relays binary frames to a strictly validated backend target.
func DialAndRelay(ctx context.Context, w http.ResponseWriter, r *http.Request, target string) error {
	if err := ValidateBackendTarget(target); err != nil {
		return err
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return errors.New("expected Upgrade: websocket header")
	}
	accept, err := ComputeAcceptKey(r.Header.Get("Sec-WebSocket-Key"))
	if err != nil {
		return err
	}
	subprotocol := negotiateSubprotocol(r.Header.Values("Sec-WebSocket-Protocol"))
	network, addr := "tcp", target
	if strings.HasPrefix(target, "unix://") {
		network = "unix"
		addr = strings.TrimPrefix(target, "unix://")
	}
	dialer := net.Dialer{Timeout: 3 * time.Second}
	backend, err := dialer.DialContext(ctx, network, addr)
	if err != nil {
		return err
	}
	defer func() { _ = backend.Close() }()

	hj, ok := w.(http.Hijacker)
	if !ok {
		return errors.New("http hijacking unsupported")
	}
	clientConn, clientRW, err := hj.Hijack()
	if err != nil {
		return err
	}
	defer func() { _ = clientConn.Close() }()
	_ = clientConn.SetDeadline(time.Time{})

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n"
	if subprotocol != "" {
		resp += "Sec-WebSocket-Protocol: " + subprotocol + "\r\n"
	}
	resp += "\r\n"
	if _, err := clientRW.WriteString(resp); err != nil {
		return fmt.Errorf("%w: %w", ErrPostHijack, err)
	}
	if err := clientRW.Flush(); err != nil {
		return fmt.Errorf("%w: %w", ErrPostHijack, err)
	}

	var writeMu sync.Mutex
	sendFrame := func(opcode byte, payload []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = clientConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		defer func() { _ = clientConn.SetWriteDeadline(time.Time{}) }()
		return WriteServerFrame(clientConn, opcode, payload)
	}

	done := make(chan struct{}, 2)
	// Client -> Backend
	go func() {
		defer func() { done <- struct{}{} }()
		reader := bufio.NewReader(clientRW.Reader)
		for {
			op, data, readErr := ReadMaskedClientFrame(reader)
			if readErr != nil || op == 0x8 {
				return
			}
			switch op {
			case 0x9:
				if wErr := sendFrame(0xA, data); wErr != nil {
					return
				}
			case 0xA:
				// Ignore client Pong frames; never forward WS control payloads to raw backend sockets.
				continue
			case 0x1, 0x2:
				if len(data) > 0 {
					if _, wErr := backend.Write(data); wErr != nil {
						return
					}
				}
			default:
				// Reject unknown/control opcodes cleanly.
				return
			}
		}
	}()
	// Backend -> Client
	go func() {
		defer func() { done <- struct{}{} }()
		buf := make([]byte, 16*1024)
		for {
			n, readErr := backend.Read(buf)
			if n > 0 {
				if wErr := sendFrame(0x2, buf[:n]); wErr != nil {
					return
				}
			}
			if readErr != nil {
				_ = sendFrame(0x8, nil)
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
	case <-done:
	}
	return nil
}
