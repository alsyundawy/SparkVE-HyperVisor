package console

import (
	"bytes"
	"testing"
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
