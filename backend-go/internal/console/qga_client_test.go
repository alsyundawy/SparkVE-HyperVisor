package console

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func createTestUnixSocket(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
}

func TestFindQGASocketRejectsTraversal(t *testing.T) {
	if _, err := FindQGASocket("/var/lib/libvirt/qemu/channel/target", "../etc"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := FindQGASocket("/tmp/evil", "vm-1"); err == nil {
		t.Fatal("expected outside libvirt runtime dir rejection")
	}
	cmd, err := BuildQGACommand("guest-ping")
	if err != nil || cmd.Mutating {
		t.Fatalf("unexpected guest-ping command: %+v %v", cmd, err)
	}
	if _, err := BuildQGACommand("guest-exec"); err == nil {
		t.Fatal("expected guest-exec to stay forbidden")
	}
}

func TestQGASocketMatch(t *testing.T) {
	root := t.TempDir()

	exactPath := filepath.Join(root, "vm1.org.qemu.guest_agent.0")
	createTestUnixSocket(t, exactPath)

	agentPath := filepath.Join(root, "vm2.agent")
	createTestUnixSocket(t, agentPath)

	domainSubPath := filepath.Join(root, "domain-7-vm3", "org.qemu.guest_agent.0")
	createTestUnixSocket(t, domainSubPath)

	directSubPath := filepath.Join(root, "vm4", "org.qemu.guest_agent.0")
	createTestUnixSocket(t, directSubPath)

	if err := os.WriteFile(filepath.Join(root, "vm5.org.qemu.guest_agent.0"), []byte("not-a-socket"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exactPath, filepath.Join(root, "vm6.org.qemu.guest_agent.0")); err != nil {
		t.Fatal(err)
	}

	bothExact := filepath.Join(root, "vm7.org.qemu.guest_agent.0")
	createTestUnixSocket(t, bothExact)
	createTestUnixSocket(t, filepath.Join(root, "domain-9-vm7", "org.qemu.guest_agent.0"))

	cases := []struct {
		id   string
		want string
	}{
		{id: "vm1", want: exactPath},
		{id: "vm2", want: agentPath},
		{id: "vm3", want: domainSubPath},
		{id: "vm4", want: directSubPath},
		{id: "vm7", want: bothExact},
	}
	for _, tc := range cases {
		got, err := findQGASocketInDir(root, tc.id)
		if err != nil || got != tc.want {
			t.Fatalf("findQGASocketInDir(%s) = (%q, %v), want (%q, nil)", tc.id, got, err, tc.want)
		}
	}

	for _, missing := range []string{"vm5", "vm6", "absent"} {
		if _, err := findQGASocketInDir(root, missing); !errors.Is(err, ErrQGAUnavailable) {
			t.Fatalf("findQGASocketInDir(%s) err = %v, want ErrQGAUnavailable", missing, err)
		}
	}
}
