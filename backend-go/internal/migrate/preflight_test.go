package migrate

import "testing"

func TestPreflightAndTLSURI(t *testing.T) {
	ok := EvaluatePreflight(PreflightRequest{
		VMName:           "web-1",
		SourceNode:       "node1",
		DestNode:         "node2",
		VCPUs:            4,
		MemoryGB:         8,
		DestFreeMemoryGB: 32,
		DestCPUCores:     16,
		RequiredCPUFlags: []string{"avx2", "aes"},
		DestCPUFlags:     []string{"sse4_2", "avx2", "aes"},
		SharedStorage:    false,
	})
	if !ok.Allowed || !ok.NeedsBlockCopy || ok.TransferMode != "live-tls-block-mirror" {
		t.Fatalf("unexpected preflight ok: %+v", ok)
	}
	blk := EvaluatePreflight(PreflightRequest{
		SourceNode:        "node1",
		DestNode:          "node2",
		MemoryGB:          64,
		DestFreeMemoryGB:  16,
		HasPassthroughDev: true,
		RequiredCPUFlags:  []string{"avx512f"},
	})
	if blk.Allowed || len(blk.Blockers) < 3 {
		t.Fatalf("expected blockers: %+v", blk)
	}
	uri, err := BuildTLSURI("node2.example.test", 0)
	if err != nil || uri != "qemu+tls://node2.example.test:16514/system" {
		t.Fatalf("unexpected tls uri: %v %q", err, uri)
	}
	if _, err := BuildTLSURI("node2/evil", 16514); err == nil {
		t.Fatal("expected unsafe host rejection")
	}
}
