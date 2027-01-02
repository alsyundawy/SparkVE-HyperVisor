package cloudinit

import (
	"strings"
	"testing"
)

func TestRenderNoCloud(t *testing.T) {
	b, err := Render(Spec{
		InstanceID:    "vm-101",
		Hostname:      "app-01",
		Username:      "sparkve",
		SSHPublicKeys: []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleKeyDataForUnitTestingOnly1234567890 ops@example"},
		InstallQGA:    true,
		IPv4CIDR:      "192.0.2.10/24",
		IPv4Gateway:   "192.0.2.1",
		Nameservers:   []string{"192.0.2.53"},
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(b.UserData, "qemu-guest-agent") || !strings.Contains(b.NetworkConfig, "192.0.2.10/24") {
		t.Fatalf("missing expected content: %+v", b)
	}
	if _, err := Render(Spec{InstanceID: "vm-1\nroot", Hostname: "ok"}); err == nil {
		t.Fatal("expected CRLF rejection")
	}
}
