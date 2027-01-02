package upgrade

import "testing"

func TestParseAptSimulatedOutput(t *testing.T) {
	sample := `Reading package lists...
Inst qemu-system-x86 [1:11.1.4+ds-1~bpo13+1] (1:11.1.4+ds-1~bpo13+2 Debian Backports:trixie-backports [amd64])
Inst libssl3t64 [3.5.0-1] (3.5.1-1 Debian-Security:13/stable-security [amd64])
Conf qemu-system-x86 (1:11.1.4+ds-1~bpo13+2 Debian Backports:trixie-backports [amd64])
`
	pkgs := ParseAptSimulatedOutput([]byte(sample))
	if len(pkgs) != 2 {
		t.Fatalf("expected 2 upgradable packages, got %d: %+v", len(pkgs), pkgs)
	}
	if pkgs[0].Name != "qemu-system-x86" || pkgs[0].CurrentVer != "1:11.1.4+ds-1~bpo13+1" || pkgs[0].TargetVer != "1:11.1.4+ds-1~bpo13+2" {
		t.Fatalf("unexpected first package: %+v", pkgs[0])
	}
}
