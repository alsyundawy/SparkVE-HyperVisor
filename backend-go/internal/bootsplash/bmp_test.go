package bootsplash

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGenerateBMPHeaderAndDimensions(t *testing.T) {
	data := GenerateBMP()
	const wantSize = 54 + 640*480*3
	if len(data) != wantSize {
		t.Fatalf("BMP size = %d, want %d", len(data), wantSize)
	}
	if data[0] != 'B' || data[1] != 'M' {
		t.Fatalf("expected BM magic, got %q", string(data[:2]))
	}
	if got := binary.LittleEndian.Uint32(data[2:6]); got != wantSize {
		t.Fatalf("header file size = %d, want %d", got, wantSize)
	}
	if got := binary.LittleEndian.Uint32(data[10:14]); got != 54 {
		t.Fatalf("pixel offset = %d, want 54", got)
	}
	if got := binary.LittleEndian.Uint32(data[18:22]); got != 640 {
		t.Fatalf("width = %d, want 640", got)
	}
	if got := binary.LittleEndian.Uint32(data[22:26]); got != 480 {
		t.Fatalf("height = %d, want 480", got)
	}
	if got := binary.LittleEndian.Uint16(data[28:30]); got != 24 {
		t.Fatalf("bpp = %d, want 24", got)
	}
	if !strings.Contains(ASCIIBanner, "SparkVE-HyperVisor") {
		t.Fatal("expected SparkVE-HyperVisor in ASCIIBanner")
	}
	if !strings.Contains(MenuMessage, "SparkVE-HyperVisor") {
		t.Fatal("expected SparkVE-HyperVisor in MenuMessage")
	}
}

func TestEnsureSplashFileAndFWCfgArgs(t *testing.T) {
	dir := t.TempDir()
	path, err := EnsureSplashFile(dir)
	if err != nil {
		t.Fatalf("EnsureSplashFile failed: %v", err)
	}
	if filepath.Base(path) != SplashFilename {
		t.Fatalf("unexpected filename: %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read generated BMP: %v", err)
	}
	if len(raw) != 54+640*480*3 {
		t.Fatalf("written BMP size mismatch: %d", len(raw))
	}

	args, err := FWCfgArgs(path, 5000)
	if err != nil {
		t.Fatalf("FWCfgArgs failed: %v", err)
	}
	want := []string{
		"-fw_cfg", "name=opt/bootsplash.bmp,file=" + path,
		"-fw_cfg", "name=etc/boot-menu-wait,string=5000",
		"-fw_cfg", "name=etc/boot-menu-message,string=SparkVE-HyperVisor",
	}
	if !slices.Equal(args, want) {
		t.Fatalf("got %v, want %v", args, want)
	}

	for _, bad := range []string{"", "relative.bmp", "/tmp/../a.bmp", "/tmp/a,b.bmp", "/tmp/a.png", "/tmp/a\n.bmp"} {
		if _, err := FWCfgArgs(bad, 3000); err == nil {
			t.Fatalf("expected FWCfgArgs(%q) to fail", bad)
		}
	}
	if _, err := EnsureSplashFile(dir + "/../escape"); err == nil {
		t.Fatal("expected traversal dir to fail")
	}
}
