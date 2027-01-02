package lxc

import (
	"strings"
	"testing"
)

func TestRenderConfigAndConfinement(t *testing.T) {
	cfg, err := RenderConfig(Spec{
		Name:         "ct-app-01",
		RootFS:       "/var/lib/lxc/ct-app-01/rootfs",
		Bridge:       "vmbr0",
		MemoryMB:     1024,
		CPUShares:    200,
		Unprivileged: true,
	})
	if err != nil {
		t.Fatalf("RenderConfig failed: %v", err)
	}
	for _, want := range []string{
		"lxc.cgroup2.memory.max = 1024M",
		"lxc.cgroup2.cpu.weight = 200",
		"lxc.idmap = u 0 100000 65536",
	} {
		if !strings.Contains(cfg, want) {
			t.Fatalf("missing %q in:\n%s", want, cfg)
		}
	}

	if _, err := RenderConfig(Spec{Name: "ct-bad", RootFS: "/etc/passwd", Bridge: "vmbr0", MemoryMB: 256, CPUShares: 100}); err == nil {
		t.Fatal("expected rootfs escape rejection")
	}
	if _, err := RenderConfig(Spec{Name: "ct-inj", RootFS: "/var/lib/lxc/ct-inj/rootfs", Bridge: "vmbr0", MemoryMB: 256, CPUShares: 100, AppArmorProf: "ok\nlxc.hook.start=/bin/sh"}); err == nil {
		t.Fatal("expected CRLF injection rejection")
	}
}
