package fence

import (
	"context"
	"testing"
)

func TestFenceBuildersAndOrdering(t *testing.T) {
	cmd, err := BuildIPMICommand("192.0.2.50", "bmc-admin", "reset")
	if err != nil || len(cmd) != 11 || cmd[0] != "ipmitool" {
		t.Fatalf("unexpected ipmi cmd: %v %v", cmd, err)
	}
	if _, err := BuildIPMICommand("bad;id", "u", "reset"); err == nil {
		t.Fatal("expected invalid BMC host rejection")
	}
	if _, err := ValidateRedfishRequest(RedfishRequest{Endpoint: "http://bmc.local", SecretRef: "env:SPARKVE_BMC_TOKEN", ResetType: "ForceOff"}); err == nil {
		t.Fatal("expected http Redfish rejection")
	}
	if _, err := ValidateRedfishRequest(RedfishRequest{Endpoint: "https://bmc.example.com", SecretRef: "plaintext", ResetType: "ForceOff"}); err == nil {
		t.Fatal("expected plaintext secretRef rejection")
	}
	if _, err := ValidateRedfishRequest(RedfishRequest{Endpoint: "https://bmc.example.com", SecretRef: "env:SPARKVE_BMC_TOKEN", ResetType: "GracefulRestart"}); err != nil {
		t.Fatalf("unexpected valid redfish rejection: %v", err)
	}
	ordered := PlanFailoverOrder([]FailoverMember{
		{VMID: "web", Order: 2, Priority: 50},
		{VMID: "db", Order: 1, Priority: 100},
		{VMID: "dns", Order: 1, Priority: 200},
	})
	if ordered[0].VMID != "dns" || ordered[1].VMID != "db" || ordered[2].VMID != "web" {
		t.Fatalf("unexpected failover order: %+v", ordered)
	}
}

func TestRedfishEnvSecretRefAllowlist(t *testing.T) {
	allowed := []string{
		"env:SPARKVE_BMC_TOKEN",
		"env:REDFISH_API_TOKEN",
		"env:IPMI_PASSWORD",
		"vault:secret/data/bmc",
	}
	for _, ref := range allowed {
		req := RedfishRequest{
			Endpoint:  "https://bmc.example.com",
			ResetType: "GracefulRestart",
			SecretRef: ref,
		}
		if _, err := ValidateRedfishRequest(req); err != nil {
			t.Fatalf("expected allowed secretRef %q, got error: %v", ref, err)
		}
	}

	rejected := []string{
		"env:",
		"env:SPARKVE_BMC_",
		"env:REDFISH_",
		"env:IPMI_",
		"env:BMC_TOKEN",
		"env:SPARKVE_DATABASE_URL",
		"env:SPARKVE_STATE_HMAC_KEY",
		"env:SPARKVE_BOOTSTRAP_TOKEN",
		"env:PATH",
		"env:REDFISH_lower",
		"env:REDFISH_BAD-CHAR",
		"env:SPARKVE_BMC_TOKEN ",
	}
	t.Setenv("SPARKVE_REDFISH_ALLOWED_HOSTS", "bmc.example.com")
	t.Setenv("SPARKVE_DATABASE_URL", "postgres://user:pass@db/sparkve")
	t.Setenv("SPARKVE_STATE_HMAC_KEY", "test-hmac-value")
	t.Setenv("SPARKVE_BOOTSTRAP_TOKEN", "test-bootstrap-value")
	for _, ref := range rejected {
		req := RedfishRequest{
			Endpoint:  "https://bmc.example.com",
			SystemID:  "1",
			ResetType: "ForceOff",
			SecretRef: ref,
		}
		if _, err := ValidateRedfishRequest(req); err == nil {
			t.Fatalf("expected ValidateRedfishRequest to reject secretRef %q", ref)
		}
		if _, err := ExecuteRedfishReset(context.Background(), req); err == nil {
			t.Fatalf("expected ExecuteRedfishReset to reject secretRef %q", ref)
		}
	}
}
