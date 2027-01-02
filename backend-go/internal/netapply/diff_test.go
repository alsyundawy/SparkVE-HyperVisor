package netapply

import "testing"

func TestComputeLineDiff(t *testing.T) {
	diff, err := ComputeLineDiff("auto vmbr0\niface vmbr0 inet manual\n", "auto vmbr0\niface vmbr0 inet static\n")
	if err != nil || !diff.Changed || len(diff.Added) != 1 || len(diff.Removed) != 1 {
		t.Fatalf("unexpected diff: %+v %v", diff, err)
	}
	same, err := ComputeLineDiff("auto lo\n", "auto lo\n")
	if err != nil || same.Changed {
		t.Fatalf("expected unchanged diff: %+v %v", same, err)
	}
	if _, err := ComputeLineDiff("", "bad\x00cfg"); err == nil {
		t.Fatal("expected null-byte rejection")
	}
}
