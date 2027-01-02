package hypervisor

import (
	"strings"
	"testing"

	"github.com/sparkve/sparkved/internal/models"
)

func TestBuildDomainXMLHardeningAndValidation(t *testing.T) {
	vm := models.VMInstance{
		Name:          "win-app-01",
		OSType:        "windows-server-2025",
		VCPUs:         4,
		MemoryGB:      8,
		DiskGB:        100,
		DiskFormat:    "qcow2",
		NetworkBridge: "vmbr0",
		MACAddress:    "52:54:00:12:34:56",
		UEFI:          true,
		TPM2Enabled:   true,
	}
	xmlOut, err := BuildDomainXML(vm, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{
		"<domain type='kvm'>",
		"<name>win-app-01</name>",
		"<entry name='manufacturer'>SparkVE-HyperVisor</entry>",
		"<bootmenu enable='yes' timeout='3000'/>",
		"<smbios mode='sysinfo'/>",
		"<hyperv mode='custom'>",
		"OVMF_CODE_4M.fd",
		"<driver name='qemu'/>",
		"discard='unmap'",
		"detect_zeroes='unmap'",
		"<tpm model='tpm-tis'>",
		"org.qemu.guest_agent.0",
	} {
		if !strings.Contains(xmlOut, want) {
			t.Fatalf("expected %q in domain XML: %s", want, xmlOut)
		}
	}

	splashXML, err := BuildDomainXMLWithBranding(vm, false, "", "/var/lib/sparkve/sparkve-bootsplash.bmp")
	if err != nil {
		t.Fatalf("BuildDomainXMLWithBranding failed: %v", err)
	}
	for _, want := range []string{
		"xmlns:qemu='http://libvirt.org/schemas/domain/qemu/1.0'",
		"<qemu:commandline>",
		"name=opt/bootsplash.bmp,file=/var/lib/sparkve/sparkve-bootsplash.bmp",
		"name=etc/boot-menu-message,string=SparkVE-HyperVisor",
	} {
		if !strings.Contains(splashXML, want) {
			t.Fatalf("expected %q in branded domain XML: %s", want, splashXML)
		}
	}
	if _, err := BuildDomainXMLWithBranding(vm, false, "", "/var/lib/sparkve/../bad.bmp"); err == nil {
		t.Fatal("expected traversal bootsplash path to fail")
	}

	if _, err := BuildDomainXML(models.VMInstance{Name: "../escape", VCPUs: 1, MemoryGB: 1, DiskGB: 10}, false); err == nil {
		t.Fatal("expected traversal domain name to fail")
	}
	if _, err := BuildDomainXML(models.VMInstance{Name: "bad-mac", VCPUs: 1, MemoryGB: 1, DiskGB: 10, MACAddress: "not-a-mac"}, false); err == nil {
		t.Fatal("expected invalid MAC address to fail")
	}

	rbdXML, err := BuildDomainXML(models.VMInstance{
		Name:        "db-rbd-01",
		VCPUs:       2,
		MemoryGB:    4,
		DiskGB:      40,
		DiskFormat:  "rbd",
		StoragePool: "sparkve-rbd",
	}, false)
	if err != nil {
		t.Fatalf("unexpected rbd xml error: %v", err)
	}
	if !strings.Contains(rbdXML, "<source protocol='rbd' name='sparkve-rbd/db-rbd-01'/>") || !strings.Contains(rbdXML, "discard='unmap'") || !strings.Contains(rbdXML, "detect_zeroes='unmap'") {
		t.Fatalf("expected rbd network disk stanza with discard/detect_zeroes, got: %s", rbdXML)
	}
	if _, err := BuildDomainXML(models.VMInstance{Name: "db-rbd-02", VCPUs: 1, MemoryGB: 1, DiskGB: 10, DiskFormat: "rbd", StoragePool: "../bad"}, false); err == nil {
		t.Fatal("expected traversal rbd pool to fail")
	}

	seedXML, err := BuildDomainXMLWithSeed(vm, false, "/sparkve-zfs/isos/win-app-01-seed.iso")
	if err != nil || !strings.Contains(seedXML, "<source file='/sparkve-zfs/isos/win-app-01-seed.iso'/>") {
		t.Fatalf("expected seed ISO cdrom stanza, err=%v xml=%s", err, seedXML)
	}
	if _, err := BuildDomainXMLWithSeed(vm, false, "/sparkve-zfs/isos/../etc/passwd.iso"); err == nil {
		t.Fatal("expected traversal seed ISO path to fail")
	}

	sample := "<domain type='kvm'><name>app</name><memory unit='KiB'>4194304</memory><currentMemory unit='KiB'>4194304</currentMemory><vcpu placement='static'>2</vcpu></domain>"
	updated, err := UpdateDomainXMLResources(sample, 4, 8)
	if err != nil {
		t.Fatalf("UpdateDomainXMLResources error: %v", err)
	}
	if !strings.Contains(updated, "<vcpu placement='static'>4</vcpu>") || !strings.Contains(updated, "<memory unit='MiB'>8192</memory>") || !strings.Contains(updated, "<currentMemory unit='MiB'>8192</currentMemory>") {
		t.Fatalf("unexpected updated XML: %s", updated)
	}
	if _, err := UpdateDomainXMLResources(sample, 0, 8); err == nil {
		t.Fatal("expected 0 vcpus to fail")
	}

	t.Setenv("SPARKVE_QEMU_IO_MODE", "threads")
	threadsXML, err := BuildDomainXML(vm, false)
	if err != nil || !strings.Contains(threadsXML, "io='threads'") {
		t.Fatalf("expected io='threads' fallback XML, err=%v xml=%s", err, threadsXML)
	}
	t.Setenv("SPARKVE_QEMU_IO_MODE", "")
	t.Setenv("SPARKVE_DISABLE_IO_URING", "1")
	if got := resolveDiskIOMode(); got != "threads" {
		t.Fatalf("expected threads fallback when SPARKVE_DISABLE_IO_URING=1, got %q", got)
	}
	t.Setenv("SPARKVE_DISABLE_IO_URING", "")
	t.Setenv("SPARKVE_QEMU_IO_MODE", "native")
	if got := resolveDiskIOMode(); got != "native" {
		t.Fatalf("expected native io mode override, got %q", got)
	}

	t.Setenv("SPARKVE_CPU_MODE", "")
	t.Setenv("SPARKVE_MODE", "standalone")
	if got := ResolveGuestCPUXML(); !strings.Contains(got, "host-passthrough") {
		t.Fatalf("expected host-passthrough in standalone mode, got %q", got)
	}
	t.Setenv("SPARKVE_MODE", "cluster")
	if got := ResolveGuestCPUXML(); !strings.Contains(got, "<model fallback='allow'>x86-64-v2-AES</model>") {
		t.Fatalf("expected x86-64-v2-AES default in cluster mode, got %q", got)
	}
	t.Setenv("SPARKVE_CPU_MODE", "x86-64-v3")
	if got := ResolveGuestCPUXML(); !strings.Contains(got, "<model fallback='allow'>x86-64-v3</model>") {
		t.Fatalf("expected x86-64-v3 override, got %q", got)
	}
	t.Setenv("SPARKVE_CPU_MODE", "host-passthrough")
	if got := ResolveGuestCPUXML(); !strings.Contains(got, "host-passthrough") {
		t.Fatalf("expected host-passthrough override, got %q", got)
	}
}
