package lxc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateMountEntry(t *testing.T) {
	allowed := []struct {
		src  string
		dst  string
		mode string
	}{
		{"/var/lib/lxc/ct-01/shared", "mnt/shared", "ro"},
		{"/var/lib/lxc/ct-01/data", "/mnt/data", "rw,nosuid,nodev"},
		{"/srv/data/app", "mnt/data", "bind,ro"},
		{"/srv/data/app", "mnt/data", "bind,rw,create=dir"},
		{"/sys/fs/cgroup", "sys/fs/cgroup", "ro"},
		{"/proc", "proc", "ro"},
		{"/proc/cpuinfo", "proc/cpuinfo", "ro,bind"},
		{"sysfs", "sys", "ro"},
		{"proc", "proc", "ro"},
		{"tmpfs", "tmp", "rw,nosuid,nodev"},
	}
	for _, tc := range allowed {
		if err := ValidateMountEntry(tc.src, tc.dst, tc.mode); err != nil {
			t.Errorf("ValidateMountEntry(%q, %q, %q) unexpected error: %v", tc.src, tc.dst, tc.mode, err)
		}
	}

	rejected := []struct {
		name string
		src  string
		dst  string
		mode string
	}{
		{"rw /sys src", "/sys", "sys", "rw"},
		{"rw /sys subpath src", "/sys/fs/cgroup", "sys/fs/cgroup", "bind,rw"},
		{"rw /proc src", "/proc", "proc", "rw"},
		{"rw /proc subpath src", "/proc/sys", "proc/sys", "rw,bind"},
		{"default writable /sys", "/sys", "sys", "bind"},
		{"default writable /proc", "/proc", "proc", "defaults"},
		{"ro+rw conflict /proc", "/proc", "proc", "ro,rw"},
		{"virtual proc rw", "proc", "proc", "rw"},
		{"virtual sysfs rw", "sysfs", "sys", "rw"},
		{"rw dst /sys subpath", "/srv/data", "sys/kernel", "rw"},
		{"rw dst /proc subpath", "/srv/data", "/proc/sys/kernel", "rw"},
		{"default writable dst /proc", "/srv/data", "./proc", "bind"},
		{"host root escape", "/", "mnt/host", "ro"},
		{"host etc escape", "/etc/shadow", "mnt/shadow", "ro"},
		{"host root dir escape", "/root/.ssh", "mnt/ssh", "ro"},
		{"host run escape", "/run/docker.sock", "mnt/docker.sock", "rw"},
		{"host dev escape", "/dev/sda", "dev/sda", "rw"},
		{"host sparkve state escape", "/var/lib/sparkve/state.json", "mnt/state", "ro"},
		{"lxc sibling root", "/var/lib/lxc", "mnt/all", "ro"},
		{"traversal src", "/srv/data/../etc/passwd", "mnt/x", "ro"},
		{"traversal dst", "/srv/data", "mnt/../etc", "ro"},
		{"nul in src", "/srv/data\x00x", "mnt/x", "ro"},
		{"newline in dst", "/srv/data", "mnt/x\nlxc.hook.start=/bin/sh", "ro"},
		{"cr in mode", "/srv/data", "mnt/x", "ro\r\n"},
		{"space option injection", "/srv/data", "mnt/x", "ro bind,rw"},
		{"backslash dst", "/srv/data", `mnt\x`, "ro"},
		{"relative non-virtual src", "etc/passwd", "mnt/x", "ro"},
		{"mount over container root", "/srv/data", "/", "ro"},
		{"empty mode", "/srv/data", "mnt/x", ""},
		{"empty option token", "/srv/data", "mnt/x", "ro,"},
	}
	for _, tc := range rejected {
		if err := ValidateMountEntry(tc.src, tc.dst, tc.mode); err == nil {
			t.Errorf("case %q: expected rejection for (%q, %q, %q)", tc.name, tc.src, tc.dst, tc.mode)
		}
	}
}

func TestOpenContainerRootInAndConfinement(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	rootfsDir := filepath.Join(base, "ct-app-01", "rootfs")
	if err := os.MkdirAll(filepath.Join(rootfsDir, "etc"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootfsDir, "etc", "hostname"), []byte("ct-app-01\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(rootfsDir, "escape")); err != nil {
		t.Fatal(err)
	}

	// Container whose rootfs itself is a symlink escaping baseDir.
	if err := os.MkdirAll(filepath.Join(base, "ct-sym"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "ct-sym", "rootfs")); err != nil {
		t.Fatal(err)
	}

	root, err := OpenContainerRootIn(base, "ct-app-01")
	if err != nil {
		t.Fatalf("OpenContainerRootIn failed: %v", err)
	}
	t.Cleanup(func() { _ = root.Close() })

	data, err := ReadRootFSFile(root, "etc/hostname", 128)
	if err != nil || string(data) != "ct-app-01\n" {
		t.Fatalf("ReadRootFSFile unexpected result: data=%q err=%v", data, err)
	}
	if _, err := ReadRootFSFile(root, "etc/hostname", 4); err == nil {
		t.Fatal("expected size limit rejection")
	}
	if _, err := ReadRootFSFile(root, "escape", 128); err == nil {
		t.Fatal("expected symlink escape rejection inside rootfs")
	}
	if _, err := ReadRootFSFile(root, "../secret", 128); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := ReadRootFSFile(root, "/etc/hostname", 128); err == nil {
		t.Fatal("expected absolute path rejection")
	}
	if _, err := OpenContainerRootIn(base, "ct-sym"); err == nil {
		t.Fatal("expected rootfs symlink escape rejection")
	}
	if _, err := OpenContainerRootIn(base, "../outside"); err == nil {
		t.Fatal("expected invalid container name rejection")
	}
}
