package winprofile

import "testing"

func TestValidateWindowsGuards(t *testing.T) {
	downgraded, err := Validate(CheckRequest{OSID: "win11-26h2", UEFI: true, SecureBoot: false, VTPM2: false})
	if err != nil || downgraded.Allowed || len(downgraded.Blockers) != 2 {
		t.Fatalf("expected SecureBoot+vTPM2 blockers: %v %+v", err, downgraded)
	}
	ok, err := Validate(CheckRequest{OSID: "win2025", UEFI: true, SecureBoot: true, VTPM2: true, VLAN: 20})
	if err != nil || !ok.Allowed || ok.Requirement.Profile != "C" {
		t.Fatalf("expected win2025 allowed: %v %+v", err, ok)
	}
	legacy, err := Validate(CheckRequest{OSID: "win7-legacy", VLAN: 0})
	if err != nil || !legacy.Allowed || len(legacy.Warnings) < 2 {
		t.Fatalf("expected legacy VLAN warnings: %v %+v", err, legacy)
	}
	if _, err := Validate(CheckRequest{OSID: "unknown"}); err == nil {
		t.Fatal("expected unknown osId error")
	}
}
