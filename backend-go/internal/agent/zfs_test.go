package agent

import "testing"

func TestParseZPoolListOutput(t *testing.T) {
	raw := "sparkve-zfs\t106837311488\t790528\t106836520960\tONLINE\nbad\tline\n"
	pools := ParseZPoolListOutput(raw)
	if len(pools) != 1 {
		t.Fatalf("expected 1 pool, got %d", len(pools))
	}
	if pools[0].Name != "sparkve-zfs" || pools[0].Health != "ONLINE" || pools[0].SizeBytes != 106837311488 {
		t.Fatalf("unexpected pool parsed: %+v", pools[0])
	}
}
