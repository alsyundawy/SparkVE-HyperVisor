package sdn

import (
	"strings"
	"testing"
)

func TestSDNGeneratorsAndGuards(t *testing.T) {
	cmds, err := RenderOVSVXLAN(VXLANSpec{
		BridgeName: "br-sdn0",
		VXLANDev:   "vxlan100",
		VNI:        100,
		LocalIP:    "192.0.2.10",
		RemoteIP:   "192.0.2.11",
	})
	if err != nil || len(cmds) != 2 {
		t.Fatalf("RenderOVSVXLAN failed: %v %v", err, cmds)
	}
	if _, err := RenderOVSVXLAN(VXLANSpec{BridgeName: "br0", VXLANDev: "vx0", VNI: 99_999_999, LocalIP: "192.0.2.1", RemoteIP: "192.0.2.2"}); err == nil {
		t.Fatal("expected VNI bounds error")
	}
	evpn, err := RenderFRREVPN(EVPNBGPSpec{ASN: 65001, RouterID: "192.0.2.10", Neighbors: []string{"192.0.2.11"}})
	if err != nil || !strings.Contains(evpn, "advertise-all-vni") {
		t.Fatalf("RenderFRREVPN failed: %v", err)
	}
	if err := ValidateWireGuard(WireGuardSpec{Interface: "wg0", AddressCIDR: "198.51.100.1/24", ListenPort: 51820, PrivateSecretRef: "raw-key"}); err == nil {
		t.Fatal("expected raw private key rejection")
	}
	dhcp, err := RenderDnsmasqDualStack(DHCPDualStackSpec{
		Interface: "vmbr0",
		Domain:    "example.test",
		IPv4Start: "192.0.2.50",
		IPv4End:   "192.0.2.100",
		IPv6Start: "2001:db8::10",
		IPv6End:   "2001:db8::ff",
	})
	if err != nil || !strings.Contains(dhcp, "2001:db8::10,2001:db8::ff") {
		t.Fatalf("RenderDnsmasqDualStack failed: %v %s", err, dhcp)
	}
}
