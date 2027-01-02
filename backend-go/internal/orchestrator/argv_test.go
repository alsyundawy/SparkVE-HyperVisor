package orchestrator

import "testing"

func TestBuildInspectCommand(t *testing.T) {
	c, err := BuildInspectCommand("docker", "portainer-01")
	if err != nil || c.Binary != "docker" || len(c.Args) != 3 {
		t.Fatalf("unexpected docker cmd: %v %+v", err, c)
	}
	if _, err := BuildInspectCommand("docker", "bad;rm -rf /"); err == nil {
		t.Fatal("expected shell metacharacter rejection")
	}
	if _, err := BuildInspectCommand("unknown", "ok-1"); err == nil {
		t.Fatal("expected unsupported kind rejection")
	}
}
