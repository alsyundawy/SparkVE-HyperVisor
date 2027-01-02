package orchestrator

import (
	"context"
	"testing"
)

func TestProbeRuntimeRejectsUnknown(t *testing.T) {
	if _, err := ProbeRuntime(context.Background(), "evil"); err == nil {
		t.Fatal("expected unknown orchestrator rejection")
	}
	res, err := ProbeRuntime(context.Background(), "docker")
	if err != nil || res.Binary != "docker" {
		t.Fatalf("unexpected docker probe: %+v %v", res, err)
	}
}
