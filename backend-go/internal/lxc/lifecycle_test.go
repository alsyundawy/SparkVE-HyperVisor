package lxc

import (
	"strings"
	"testing"
)

func TestLXCLifecycleBuilders(t *testing.T) {
	clone, err := BuildCloneCommand("web-base", "web-01", true)
	if err != nil || clone.Binary != "lxc-copy" || clone.Args[len(clone.Args)-1] != "-s" {
		t.Fatalf("unexpected clone command: %v %+v", err, clone)
	}
	if _, err := BuildCloneCommand("web-01", "web-01", false); err == nil {
		t.Fatal("expected identical name rejection")
	}
	cmd, err := BuildLifecycleCommand("start", "web-01")
	if err != nil || cmd.Binary != "lxc-start" {
		t.Fatalf("unexpected start command: %v %+v", err, cmd)
	}
	if _, err := BuildLifecycleCommand("exec", "web-01"); err == nil {
		t.Fatal("expected unsupported action rejection")
	}
	lim, err := FormatCgroupLimits(1024, 2)
	if err != nil || !strings.Contains(lim, "1024M") || !strings.Contains(lim, "200000 100000") {
		t.Fatalf("unexpected cgroup limits: %v %q", err, lim)
	}
}
