package winprofile

import (
	"strings"
	"testing"
)

func TestBuildDomainXMLWindows11AndDowngradeBlocked(t *testing.T) {
	xmlOut, err := BuildDomainXML(DomainSpec{
		Name:          "win11-prod-01",
		OSID:          "win11-26h2",
		VCPUs:         4,
		MemoryMB:      8192,
		DiskPath:      "/var/lib/libvirt/images/win11-prod-01.qcow2",
		VirtIOWinISO:  "/var/lib/libvirt/images/virtio-win-0.1.302.iso",
		NetworkBridge: "vmbr0",
		SecureBoot:    true,
		VTPM2:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"OVMF_CODE_4M.secboot.fd", `model="tpm-crb"`, `version="2.0"`, "org.qemu.guest_agent.0", "hypervclock", "virtio-win-0.1.302.iso", `<entry name="manufacturer">SparkVE-HyperVisor</entry>`, `<bootmenu enable="yes" timeout="3000"></bootmenu>`, `<smbios mode="sysinfo"></smbios>`} {
		if !strings.Contains(xmlOut, want) {
			t.Fatalf("missing %q in Windows domain XML:\n%s", want, xmlOut)
		}
	}
	if _, err := BuildDomainXML(DomainSpec{
		Name:          "win11-bad",
		OSID:          "win11-26h2",
		VCPUs:         4,
		MemoryMB:      8192,
		DiskPath:      "/var/lib/libvirt/images/win11.qcow2",
		NetworkBridge: "vmbr0",
		SecureBoot:    false,
		VTPM2:         false,
	}); err == nil {
		t.Fatal("expected Windows 11 downgrade without SB+vTPM to fail")
	}

	t.Setenv("SPARKVE_CPU_MODE", "")
	t.Setenv("SPARKVE_MODE", "cluster")
	clusterXML, err := BuildDomainXML(DomainSpec{
		Name:          "win11-cluster-01",
		OSID:          "win11-26h2",
		VCPUs:         4,
		MemoryMB:      8192,
		DiskPath:      "/var/lib/libvirt/images/win11-cluster-01.qcow2",
		NetworkBridge: "vmbr0",
		SecureBoot:    true,
		VTPM2:         true,
	})
	if err != nil {
		t.Fatalf("cluster BuildDomainXML failed: %v", err)
	}
	if !strings.Contains(clusterXML, `<cpu mode="custom" match="exact">`) || !strings.Contains(clusterXML, `<model fallback="allow">x86-64-v2-AES</model>`) {
		t.Fatalf("expected cluster default x86-64-v2-AES CPU XML, got:\n%s", clusterXML)
	}
	t.Setenv("SPARKVE_CPU_MODE", "x86-64-v3")
	if got := ResolveGuestCPUXML(); !strings.Contains(got, "x86-64-v3") {
		t.Fatalf("expected x86-64-v3 override, got %q", got)
	}
	t.Setenv("SPARKVE_CPU_MODE", "host-passthrough")
	if got := ResolveGuestCPUXML(); !strings.Contains(got, "host-passthrough") {
		t.Fatalf("expected host-passthrough override, got %q", got)
	}
}
