package agent

import "testing"

func TestParseRBDListJSONAndValidation(t *testing.T) {
	raw := []byte(`[{"image":"vm-100-disk-0","size":21474836480,"format":2,"protected":"false","lock_type":""}]`)
	list, err := ParseRBDListJSON("sparkve-rbd", raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(list) != 1 || list[0].Name != "vm-100-disk-0" || list[0].SizeBytes != 21474836480 || list[0].SizeGB != 20 || list[0].InUse {
		t.Fatalf("unexpected rbd entry: %+v", list)
	}
	if err := validateRBDTarget("../evil", "img"); err == nil {
		t.Fatal("expected traversal pool to fail")
	}
	if err := validateRBDTarget("sparkve-rbd", "bad;cmd"); err == nil {
		t.Fatal("expected shell metachar image to fail")
	}
}
