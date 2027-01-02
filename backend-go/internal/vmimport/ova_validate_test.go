package vmimport

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func testMinimalOVF() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<Envelope xmlns:ovf="http://schemas.dmtf.org/ovf/envelope/1" xmlns:rasd="http://schemas.dmtf.org/wbem/wscim/1/cim-schema/2/CIM_ResourceAllocationSettingData">
  <References>
    <File ovf:id="file1" ovf:href="app-disk1.vmdk"/>
  </References>
  <VirtualSystem ovf:id="app">
    <Name>app-01</Name>
    <VirtualHardwareSection>
      <Item>
        <rasd:ResourceType>3</rasd:ResourceType>
        <rasd:VirtualQuantity>2</rasd:VirtualQuantity>
      </Item>
      <Item>
        <rasd:ResourceType>4</rasd:ResourceType>
        <rasd:AllocationUnits>byte * 2^20</rasd:AllocationUnits>
        <rasd:VirtualQuantity>4096</rasd:VirtualQuantity>
      </Item>
    </VirtualHardwareSection>
  </VirtualSystem>
</Envelope>`
}

func testStreamOptimizedVMDKBytes() []byte {
	hdr := make([]byte, 32)
	copy(hdr[0:4], []byte("KDMV"))
	binary.LittleEndian.PutUint32(hdr[4:8], 1)
	binary.LittleEndian.PutUint32(hdr[8:12], 0x30001)
	binary.LittleEndian.PutUint64(hdr[12:20], 2097152)
	return hdr
}

func TestValidateVMDKProductionUse(t *testing.T) {
	streamInfo := VMDKInfo{Format: "sparse", CreateType: "streamOptimized", Version: 1, CapacitySectors: 2097152}
	policy, err := ValidateVMDKProductionUse(streamInfo)
	if !errors.Is(err, ErrStreamOptimizedDirectMount) {
		t.Fatalf("expected ErrStreamOptimizedDirectMount, got %v", err)
	}
	if !policy.TransportOnly || policy.DirectMountAllowed || !strings.Contains(policy.Warning, "qcow2") {
		t.Fatalf("unexpected streamOptimized policy: %+v", policy)
	}
	if _, err := CheckVMDKMountAllowed(streamInfo, true); !errors.Is(err, ErrStreamOptimizedDirectMount) {
		t.Fatalf("expected streamOptimized blocked even when allowDirect=true, got %v", err)
	}

	sePolicy, err := ValidateVMDKProductionUse(VMDKInfo{Format: "sparse", CreateType: "seSparse"})
	if err != nil || !sePolicy.TransportOnly || sePolicy.DirectMountAllowed {
		t.Fatalf("unexpected seSparse policy: (%+v, %v)", sePolicy, err)
	}
	if _, err := CheckVMDKMountAllowed(VMDKInfo{Format: "sparse", CreateType: "seSparse"}, false); err == nil {
		t.Fatal("expected seSparse disallowed when allowDirect=false")
	}

	flatPolicy, err := ValidateVMDKProductionUse(VMDKInfo{Format: "descriptor", CreateType: "monolithicFlat"})
	if err != nil || flatPolicy.TransportOnly || !flatPolicy.DirectMountAllowed {
		t.Fatalf("unexpected monolithicFlat policy: (%+v, %v)", flatPolicy, err)
	}

	if _, err := ValidateVMDKProductionUse(VMDKInfo{}); err == nil {
		t.Fatal("expected empty createType to fail")
	}
}

func TestValidateOVAArchiveOrderingAndSecurity(t *testing.T) {
	ovf := testMinimalOVF()
	vmdk := string(testStreamOptimizedVMDKBytes())

	valid := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "./app.ovf", Mode: 0o644, Typeflag: tar.TypeReg}, body: ovf},
		{hdr: &tar.Header{Name: "app.mf", Mode: 0o644, Typeflag: tar.TypeReg}, body: "SHA256(app.ovf)= deadbeef\n"},
		{hdr: &tar.Header{Name: "app-disk1.vmdk", Mode: 0o644, Typeflag: tar.TypeReg}, body: vmdk},
	})
	res, err := ValidateOVAArchive(bytes.NewReader(valid))
	if err != nil {
		t.Fatalf("ValidateOVAArchive failed: %v", err)
	}
	if !res.OrderingValid || res.Info.VMName != "app-01" || res.Info.VCPUs != 2 || res.Info.MemoryMB != 4096 {
		t.Fatalf("unexpected OVA validation result: %+v", res)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "streamOptimized") {
		t.Fatalf("expected streamOptimized transport warning, got %v", res.Warnings)
	}

	// Member ordering: disk before OVF must fail.
	wrongOrder := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "app-disk1.vmdk", Mode: 0o644, Typeflag: tar.TypeReg}, body: vmdk},
		{hdr: &tar.Header{Name: "app.ovf", Mode: 0o644, Typeflag: tar.TypeReg}, body: ovf},
	})
	if _, err := ValidateOVAArchive(bytes.NewReader(wrongOrder)); err == nil {
		t.Fatal("expected ordering violation when .vmdk precedes .ovf")
	}

	// Member ordering: manifest before OVF must fail.
	mfFirst := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "app.mf", Mode: 0o644, Typeflag: tar.TypeReg}, body: "ok"},
		{hdr: &tar.Header{Name: "app.ovf", Mode: 0o644, Typeflag: tar.TypeReg}, body: ovf},
	})
	if _, err := ValidateOVAArchive(bytes.NewReader(mfFirst)); err == nil {
		t.Fatal("expected ordering violation when .mf precedes .ovf")
	}

	// Missing referenced VMDK disk must fail.
	missingDisk := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "app.ovf", Mode: 0o644, Typeflag: tar.TypeReg}, body: ovf},
	})
	if _, err := ValidateOVAArchive(bytes.NewReader(missingDisk)); err == nil {
		t.Fatal("expected missing referenced disk to fail")
	}

	// Duplicate member (case-insensitive) must fail.
	dup := buildTar(t, []struct {
		hdr  *tar.Header
		body string
	}{
		{hdr: &tar.Header{Name: "app.ovf", Mode: 0o644, Typeflag: tar.TypeReg}, body: ovf},
		{hdr: &tar.Header{Name: "app-disk1.vmdk", Mode: 0o644, Typeflag: tar.TypeReg}, body: vmdk},
		{hdr: &tar.Header{Name: "APP-DISK1.VMDK", Mode: 0o644, Typeflag: tar.TypeReg}, body: vmdk},
	})
	if _, err := ValidateOVAArchive(bytes.NewReader(dup)); err == nil {
		t.Fatal("expected duplicate OVA member to fail")
	}

	// Zip-slip and special entry types (symlink, hardlink, char/block device, FIFO).
	badEntries := []*tar.Header{
		{Name: "../escape.ovf", Mode: 0o644, Typeflag: tar.TypeReg},
		{Name: "/abs.ovf", Mode: 0o644, Typeflag: tar.TypeReg},
		{Name: "sym.vmdk", Linkname: "app-disk1.vmdk", Typeflag: tar.TypeSymlink},
		{Name: "hard.vmdk", Linkname: "app-disk1.vmdk", Typeflag: tar.TypeLink},
		{Name: "null", Mode: 0o600, Typeflag: tar.TypeChar},
		{Name: "sda", Mode: 0o600, Typeflag: tar.TypeBlock},
		{Name: "pipe", Mode: 0o600, Typeflag: tar.TypeFifo},
	}
	for _, hdr := range badEntries {
		body := ""
		if hdr.Typeflag == tar.TypeReg {
			body = ovf
		}
		raw := buildTar(t, []struct {
			hdr  *tar.Header
			body string
		}{{hdr: hdr, body: body}})
		if _, err := ValidateOVAArchive(bytes.NewReader(raw)); err == nil {
			t.Fatalf("expected unsafe entry %+v to be rejected", hdr)
		}
	}
}

func TestValidateOVFXMLAntiXXE(t *testing.T) {
	if err := ValidateOVFXML([]byte(testMinimalOVF())); err != nil {
		t.Fatalf("valid OVF rejected: %v", err)
	}
	bad := [][]byte{
		{},
		[]byte(`<!DOCTYPE foo><Envelope/>`),
		[]byte(`<!doctype foo><Envelope/>`),
		[]byte(`<!ENTITY xxe "evil"><Envelope/>`),
		[]byte(`<!entity xxe SYSTEM "file:///etc/passwd"><Envelope/>`),
		[]byte(`<!NOTATION n SYSTEM "file:///x"><Envelope/>`),
		[]byte(`<?xml-stylesheet type="text/xsl" href="http://evil/x.xsl"?><Envelope/>`),
		{0xFF, 0xFE, '<', 0x00, 'E', 0x00},
		[]byte("<Envelope>\x00</Envelope>"),
	}
	for i, sample := range bad {
		if err := ValidateOVFXML(sample); err == nil {
			t.Fatalf("expected malicious/invalid OVF sample %d to be rejected", i)
		}
	}
}

func TestValidateCTUnprivilegedUIDMap(t *testing.T) {
	good := "# host subordinate IDs\nroot:100000:65536\nantigravity:165536:65536\n"
	if err := ValidateCTDefaultSubIDMaps(strings.NewReader(good), strings.NewReader(good)); err != nil {
		t.Fatalf("expected valid root:100000:65536 maps to pass, got %v", err)
	}

	// Regression check for B15 (only non-root subordinate range present).
	onlyUser := "antigravity:165536:65536\n"
	if err := ValidateCTDefaultSubIDMaps(strings.NewReader(onlyUser), strings.NewReader(good)); err == nil {
		t.Fatal("expected missing root subuid entry to fail")
	}
	if err := ValidateCTDefaultSubIDMaps(strings.NewReader(good), strings.NewReader(onlyUser)); err == nil {
		t.Fatal("expected missing root subgid entry to fail")
	}

	badMaps := []string{
		"root:0:65536\n",
		"root:50000:65536\n",
		"root:100000:1024\n",
		"root:100000:0\n",
		"root:4294967000:1000\n",
		"malformed-line\n",
	}
	for _, m := range badMaps {
		if err := ValidateCTDefaultSubIDMaps(strings.NewReader(m), strings.NewReader(good)); err == nil {
			t.Fatalf("expected bad subuid map %q to fail", m)
		}
	}
}
