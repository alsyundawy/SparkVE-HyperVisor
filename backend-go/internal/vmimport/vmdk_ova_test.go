package vmimport

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestValidateVMDKHeaderSparseAndDescriptor(t *testing.T) {
	sparse := make([]byte, 32)
	copy(sparse[0:4], []byte("KDMV"))
	binary.LittleEndian.PutUint32(sparse[4:8], 1)
	binary.LittleEndian.PutUint32(sparse[8:12], 0x30001)
	binary.LittleEndian.PutUint64(sparse[12:20], 41943040)

	info, err := ValidateVMDKHeader(bytes.NewReader(sparse))
	if err != nil {
		t.Fatalf("sparse header failed: %v", err)
	}
	if info.Format != "sparse" || info.CreateType != "streamOptimized" || info.CapacitySectors != 41943040 {
		t.Fatalf("unexpected sparse info: %+v", info)
	}

	desc := `# Disk DescriptorFile
version=1
createType="monolithicFlat"
RW 20971520 FLAT "web-01-flat.vmdk" 0
`
	dInfo, err := ValidateVMDKHeader(strings.NewReader(desc))
	if err != nil {
		t.Fatalf("descriptor failed: %v", err)
	}
	if dInfo.Format != "descriptor" || dInfo.CreateType != "monolithicFlat" || dInfo.CapacitySectors != 20971520 || !slices.Equal(dInfo.Extents, []string{"web-01-flat.vmdk"}) {
		t.Fatalf("unexpected descriptor info: %+v", dInfo)
	}

	if _, err := ValidateVMDKHeader(strings.NewReader("NOT_A_VMDK")); err == nil {
		t.Fatal("expected unknown magic to fail")
	}
	if _, err := ValidateVMDKHeader(strings.NewReader("# Disk DescriptorFile\x00\ncreateType=\"vmfs\"\n")); err == nil {
		t.Fatal("expected control character in descriptor to fail")
	}
	if _, err := ValidateVMDKHeader(strings.NewReader("# Disk DescriptorFile\ncreateType=\"vmfs\"\nRW 100 FLAT \"../escape.vmdk\" 0\n")); err == nil {
		t.Fatal("expected traversal extent to fail")
	}
}

func TestVMDKCommandBuilders(t *testing.T) {
	inspectArgs, err := InspectVMDKCommand("/var/lib/sparkve/import/app.vmdk")
	if err != nil {
		t.Fatal(err)
	}
	wantInspect := []string{"qemu-img", "info", "--output=json", "/var/lib/sparkve/import/app.vmdk"}
	if !slices.Equal(inspectArgs, wantInspect) {
		t.Fatalf("got %v, want %v", inspectArgs, wantInspect)
	}

	convArgs, err := ConvertVMDKToQCOW2Command("/var/lib/sparkve/import/app.vmdk", "/var/lib/sparkve/images/app.qcow2")
	if err != nil {
		t.Fatal(err)
	}
	wantConv := []string{"qemu-img", "convert", "-p", "-f", "vmdk", "-O", "qcow2", "/var/lib/sparkve/import/app.vmdk", "/var/lib/sparkve/images/app.qcow2"}
	if !slices.Equal(convArgs, wantConv) {
		t.Fatalf("got %v, want %v", convArgs, wantConv)
	}

	for _, bad := range []string{"relative.vmdk", "/tmp/../bad.vmdk", "/tmp/bad.raw", "/tmp/bad\n.vmdk", "/tmp/bad\x00.vmdk"} {
		if _, err := InspectVMDKCommand(bad); err == nil {
			t.Fatalf("expected %q to fail", bad)
		}
	}
}

func buildTar(t *testing.T, entries []struct {
	hdr  *tar.Header
	body string
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		if e.hdr.Size == 0 && e.body != "" {
			e.hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(e.hdr); err != nil {
			t.Fatal(err)
		}
		if e.body != "" {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInspectOVAValidAndDefenses(t *testing.T) {
	ovf := `<?xml version="1.0" encoding="UTF-8"?>
<Envelope xmlns:ovf="http://schemas.dmtf.org/ovf/envelope/1" xmlns:rasd="http://schemas.dmtf.org/wbem/wscim/1/cim-schema/2/CIM_ResourceAllocationSettingData">
  <References>
    <File ovf:id="file1" ovf:href="edge-gw-disk1.vmdk"/>
  </References>
  <VirtualSystem ovf:id="edge-gw">
    <Name>edge-gw-01</Name>
    <OperatingSystemSection ovf:id="94">
      <Description>Debian GNU/Linux 13 (64-bit)</Description>
    </OperatingSystemSection>
    <VirtualHardwareSection>
      <Item>
        <rasd:ResourceType>3</rasd:ResourceType>
        <rasd:VirtualQuantity>4</rasd:VirtualQuantity>
      </Item>
      <Item>
        <rasd:ResourceType>4</rasd:ResourceType>
        <rasd:AllocationUnits>byte * 2^30</rasd:AllocationUnits>
        <rasd:VirtualQuantity>8</rasd:VirtualQuantity>
      </Item>
    </VirtualHardwareSection>
  </VirtualSystem>
</Envelope>`

	raw := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "edge-gw.ovf", Mode: 0o644, Typeflag: tar.TypeReg}, body: ovf},
		{hdr: &tar.Header{Name: "edge-gw-disk1.vmdk", Mode: 0o644, Typeflag: tar.TypeReg}, body: "KDMV"},
	})

	info, err := InspectOVA(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("InspectOVA failed: %v", err)
	}
	if info.VMName != "edge-gw-01" || info.GuestOS != "Debian GNU/Linux 13 (64-bit)" || info.VCPUs != 4 || info.MemoryMB != 8192 {
		t.Fatalf("unexpected OVA info: %+v", info)
	}
	if !slices.Equal(info.Disks, []string{"edge-gw-disk1.vmdk"}) || !slices.Equal(info.ArchiveDisks, []string{"edge-gw-disk1.vmdk"}) {
		t.Fatalf("unexpected OVA disks: %+v", info)
	}

	xxeOVF := `<!DOCTYPE foo [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><Envelope><VirtualSystem><Name>&xxe;</Name></VirtualSystem></Envelope>`
	xxeTar := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{{hdr: &tar.Header{Name: "evil.ovf", Mode: 0o644, Typeflag: tar.TypeReg}, body: xxeOVF}})
	if _, err := InspectOVA(bytes.NewReader(xxeTar)); err == nil {
		t.Fatal("expected XXE OVF to be rejected")
	}

	slipTar := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{{hdr: &tar.Header{Name: "../escape.ovf", Mode: 0o644, Typeflag: tar.TypeReg}, body: ovf}})
	if _, err := InspectOVA(bytes.NewReader(slipTar)); err == nil {
		t.Fatal("expected zip-slip tar entry to be rejected")
	}

	symTar := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{{hdr: &tar.Header{Name: "link.vmdk", Linkname: "real.vmdk", Typeflag: tar.TypeSymlink}}})
	if _, err := InspectOVA(bytes.NewReader(symTar)); err == nil {
		t.Fatal("expected symlink entry in OVA to be rejected")
	}
}

func TestCTArchiveValidationAndInspection(t *testing.T) {
	cases := map[string]string{
		"vzdump-lxc-101-2026_01_01.tar.zst": "zstd",
		"vzdump-lxc-101-2026_01_01.tar.gz":  "gzip",
		"vzdump-lxc-101-2026_01_01.tar.xz":  "xz",
		"vzdump-lxc-101-2026_01_01.tar":     "tar",
	}
	for name, want := range cases {
		got, err := ValidateCTFilename(name)
		if err != nil || got != want {
			t.Fatalf("ValidateCTFilename(%q) = (%q, %v), want (%q, nil)", name, got, err, want)
		}
	}
	for _, bad := range []string{"../vzdump-lxc-101.tar.zst", "debian.tar.zst", "vzdump-lxc-101.zip", "vzdump-lxc-101.tar\n"} {
		if _, err := ValidateCTFilename(bad); err == nil {
			t.Fatalf("expected %q to fail", bad)
		}
	}

	if got := DetectCompression([]byte{0x28, 0xb5, 0x2f, 0xfd, 0x00}); got != "zstd" {
		t.Fatalf("expected zstd, got %q", got)
	}
	if got := DetectCompression([]byte{0x1f, 0x8b, 0x08}); got != "gzip" {
		t.Fatalf("expected gzip, got %q", got)
	}
	if got := DetectCompression([]byte{0xfd, 0x37, 0x7a, 0x58, 0x5a, 0x00}); got != "xz" {
		t.Fatalf("expected xz, got %q", got)
	}
	tarHdr := make([]byte, 265)
	copy(tarHdr[257:262], []byte("ustar"))
	if got := DetectCompression(tarHdr); got != "tar" {
		t.Fatalf("expected tar, got %q", got)
	}

	ctRaw := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "./etc/vzdump/pct.conf", Mode: 0o644, Typeflag: tar.TypeReg}, body: "arch: amd64\n"},
		{hdr: &tar.Header{Name: "./etc/os-release", Mode: 0o644, Typeflag: tar.TypeReg}, body: "ID=debian\n"},
		{hdr: &tar.Header{Name: "./etc/localtime", Linkname: "../usr/share/zoneinfo/UTC", Typeflag: tar.TypeSymlink}},
		{hdr: &tar.Header{Name: "./bin/", Mode: 0o755, Typeflag: tar.TypeDir}},
	})
	ctInfo, err := InspectCTTarStream(bytes.NewReader(ctRaw))
	if err != nil {
		t.Fatalf("InspectCTTarStream failed: %v", err)
	}
	if !ctInfo.HasPCTConf || !ctInfo.HasOSRelease || !ctInfo.HasRootFS || ctInfo.Entries != 4 {
		t.Fatalf("unexpected CT info: %+v", ctInfo)
	}

	escapeSym := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "etc/evil", Linkname: "../../etc/shadow", Typeflag: tar.TypeSymlink}},
	})
	if _, err := InspectCTTarStream(bytes.NewReader(escapeSym)); err == nil {
		t.Fatal("expected escaping relative symlink to fail")
	}

	absSym := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "etc/evil", Linkname: "/etc/shadow", Typeflag: tar.TypeSymlink}},
	})
	if _, err := InspectCTTarStream(bytes.NewReader(absSym)); err == nil {
		t.Fatal("expected absolute symlink to fail")
	}

	cmd, err := BuildExtractCTCommand("/var/lib/sparkve/dump/vzdump-lxc-101.tar.zst", "/sparkve-zfs/ct/101/rootfs")
	if err != nil {
		t.Fatal(err)
	}
	wantCmd := []string{"tar", "--no-same-owner", "--numeric-owner", "-xf", "/var/lib/sparkve/dump/vzdump-lxc-101.tar.zst", "-C", "/sparkve-zfs/ct/101/rootfs"}
	if !slices.Equal(cmd, wantCmd) {
		t.Fatalf("got %v, want %v", cmd, wantCmd)
	}
}

func gzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInspectCTStreamDecompression(t *testing.T) {
	ctx := context.Background()
	ctRaw := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "./etc/vzdump/pct.conf", Mode: 0o644, Typeflag: tar.TypeReg}, body: "arch: amd64\n"},
		{hdr: &tar.Header{Name: "./etc/os-release", Mode: 0o644, Typeflag: tar.TypeReg}, body: "ID=debian\n"},
		{hdr: &tar.Header{Name: "./bin/", Mode: 0o755, Typeflag: tar.TypeDir}},
	})

	gzInfo, err := InspectCTStream(ctx, bytes.NewReader(gzipBytes(t, ctRaw)), "gzip")
	if err != nil {
		t.Fatalf("InspectCTStream gzip failed: %v", err)
	}
	if !gzInfo.HasPCTConf || !gzInfo.HasOSRelease || !gzInfo.HasRootFS || gzInfo.Entries != 3 {
		t.Fatalf("unexpected gzip CT info: %+v", gzInfo)
	}

	tarInfo, err := InspectCTStream(ctx, bytes.NewReader(ctRaw), "tar")
	if err != nil || tarInfo.Entries != 3 {
		t.Fatalf("InspectCTStream tar = (%+v, %v), want 3 entries", tarInfo, err)
	}

	if _, err := InspectCTStream(ctx, bytes.NewReader([]byte{0x1f, 0x8b, 0x08, 0x00, 0xff}), "gzip"); err == nil {
		t.Fatal("expected corrupt gzip stream to fail")
	}

	escapeSym := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "etc/evil", Linkname: "../../etc/shadow", Typeflag: tar.TypeSymlink}},
	})
	if _, err := InspectCTStream(ctx, bytes.NewReader(gzipBytes(t, escapeSym)), "gzip"); err == nil {
		t.Fatal("expected escaping symlink inside gzip stream to fail")
	}

	escapeHard := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "a/b/c", Linkname: "../secret", Typeflag: tar.TypeLink}},
	})
	if _, err := InspectCTStream(ctx, bytes.NewReader(gzipBytes(t, escapeHard)), "gzip"); err == nil {
		t.Fatal("expected archive-root-escaping hardlink inside gzip stream to fail")
	}

	if _, err := InspectCTStream(ctx, bytes.NewReader(ctRaw), "unknown"); err == nil {
		t.Fatal("expected unknown compression to fail")
	}

	for _, ext := range []string{"zstd", "xz"} {
		if _, lookErr := exec.LookPath(ext); lookErr != nil {
			if _, err := InspectCTStream(ctx, bytes.NewReader(ctRaw), ext); !errors.Is(err, ErrDecompressorUnavailable) {
				t.Fatalf("expected ErrDecompressorUnavailable for missing %s, got %v", ext, err)
			}
		}
	}
}

func TestCTArchiveRejectsSymlinkChainsAndSpecialDevices(t *testing.T) {
	specialEntries := []*tar.Header{
		{Name: "dev/null", Mode: 0o666, Typeflag: tar.TypeChar},
		{Name: "dev/sda", Mode: 0o660, Typeflag: tar.TypeBlock},
		{Name: "run/pipe", Mode: 0o600, Typeflag: tar.TypeFifo},
	}
	for _, hdr := range specialEntries {
		raw := buildTar(t, []struct {
			hdr  *tar.Header
			body string
		}{{hdr: hdr}})
		if _, err := InspectCTTarStream(bytes.NewReader(raw)); err == nil {
			t.Fatalf("expected special entry %q (type %d) to be rejected", hdr.Name, hdr.Typeflag)
		}
	}

	chainViaParent := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "a/b", Linkname: "..", Typeflag: tar.TypeSymlink}},
		{hdr: &tar.Header{Name: "a/b/escape", Linkname: "../etc/passwd", Typeflag: tar.TypeSymlink}},
	})
	if _, err := InspectCTTarStream(bytes.NewReader(chainViaParent)); err == nil {
		t.Fatal("expected symlink whose path traverses prior symlink to be rejected")
	}

	chainViaTarget := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "sym1", Linkname: "realdir", Typeflag: tar.TypeSymlink}},
		{hdr: &tar.Header{Name: "sym2", Linkname: "sym1/secret", Typeflag: tar.TypeSymlink}},
	})
	if _, err := InspectCTTarStream(bytes.NewReader(chainViaTarget)); err == nil {
		t.Fatal("expected symlink targeting prior symlink to be rejected")
	}

	hardlinkViaSym := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "sym1", Linkname: "realdir", Typeflag: tar.TypeSymlink}},
		{hdr: &tar.Header{Name: "hard1", Linkname: "sym1/file", Typeflag: tar.TypeLink}},
	})
	if _, err := InspectCTTarStream(bytes.NewReader(hardlinkViaSym)); err == nil {
		t.Fatal("expected hardlink traversing prior symlink to be rejected")
	}

	reverseOrderChain := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "x/y/sym2", Linkname: "../sym1/../../etc/passwd", Typeflag: tar.TypeSymlink}},
		{hdr: &tar.Header{Name: "x/sym1", Linkname: "..", Typeflag: tar.TypeSymlink}},
	})
	if _, err := InspectCTTarStream(bytes.NewReader(reverseOrderChain)); err == nil {
		t.Fatal("expected reverse-order symlink chain escaping root to be rejected")
	}

	overwriteSym := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "sym1", Linkname: "realdir", Typeflag: tar.TypeSymlink}},
		{hdr: &tar.Header{Name: "sym1", Mode: 0o644, Typeflag: tar.TypeReg}, body: "payload"},
	})
	if _, err := InspectCTTarStream(bytes.NewReader(overwriteSym)); err == nil {
		t.Fatal("expected overwriting a symlink entry to be rejected")
	}
}
