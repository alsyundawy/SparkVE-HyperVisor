package console

import (
	"strings"
	"testing"
	"time"
)

func TestTicketSingleUseAndExpiry(t *testing.T) {
	ts, err := NewTicketStore(8)
	if err != nil {
		t.Fatalf("NewTicketStore: %v", err)
	}
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	tkt, err := ts.Issue("vm-01", "admin@local", KindVNC, 30*time.Second, now)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if _, err := ts.Consume(tkt.Token, "vm-02", now.Add(5*time.Second)); err == nil {
		t.Fatal("expected mismatch vm id rejection")
	}
	got, err := ts.Consume(tkt.Token, "vm-01", now.Add(5*time.Second))
	if err != nil || got.Actor != "admin@local" {
		t.Fatalf("Consume valid: %v %+v", err, got)
	}
	if _, err := ts.Consume(tkt.Token, "vm-01", now.Add(6*time.Second)); err == nil {
		t.Fatal("expected replay rejection")
	}
	tkt2, _ := ts.Issue("vm-01", "admin@local", KindSerial, 10*time.Second, now)
	if _, err := ts.Consume(tkt2.Token, "vm-01", now.Add(11*time.Second)); err == nil {
		t.Fatal("expected expired ticket rejection")
	}
}

func TestValidateBackendTargetAndQGA(t *testing.T) {
	if err := ValidateBackendTarget("127.0.0.1:5901"); err != nil {
		t.Fatalf("loopback vnc rejected: %v", err)
	}
	if err := ValidateBackendTarget("unix:///var/lib/libvirt/qemu/domain-1/serial.sock"); err != nil {
		t.Fatalf("libvirt unix socket rejected: %v", err)
	}
	if err := ValidateBackendTarget("10.0.0.5:5901"); err == nil {
		t.Fatal("expected non-loopback rejection")
	}
	if err := ValidateBackendTarget("unix:///tmp/evil.sock"); err == nil {
		t.Fatal("expected outside unix dir rejection")
	}
	if _, err := BuildQGACommand("guest-exec"); err == nil {
		t.Fatal("guest-exec must be forbidden")
	}
	cmd, err := BuildQGACommand("guest-get-osinfo")
	if err != nil || cmd.Mutating || !strings.Contains(string(cmd.Payload), "guest-get-osinfo") {
		t.Fatalf("unexpected qga command: %v %+v", err, cmd)
	}
}
