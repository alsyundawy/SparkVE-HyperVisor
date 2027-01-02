package smart

import "testing"

func TestParseSmartctlAndSANValidation(t *testing.T) {
	sample := []byte(`{"device":{"name":"/dev/nvme0n1"},"model_name":"NVME-PRO","smart_status":{"passed":true},"temperature":{"current":38},"power_on_time":{"hours":1200},"nvme_smart_health_information_log":{"percentage_used":4,"media_errors":0}}`)
	h, err := ParseSmartctlJSON(sample)
	if err != nil || !h.Healthy || h.TemperatureC == nil || *h.TemperatureC != 38 || h.PercentageUsed == nil || *h.PercentageUsed != 4 {
		t.Fatalf("unexpected health parse: %v %+v", err, h)
	}
	if err := ValidateSANTarget(SANTarget{Protocol: "nfs", Endpoint: "192.0.2.50:/exports/vms", Multipath: true}); err != nil {
		t.Fatalf("nfs rejected: %v", err)
	}
	if err := ValidateSANTarget(SANTarget{Protocol: "iscsi", Endpoint: "iqn.2027-01.test.example:target0"}); err != nil {
		t.Fatalf("iscsi rejected: %v", err)
	}
	if err := ValidateSANTarget(SANTarget{Protocol: "nvme-of", Endpoint: "nvme+tcp://192.0.2.51:4420/nqn.2027-01.test"}); err != nil {
		t.Fatalf("nvme-of rejected: %v", err)
	}
	if err := ValidateSANTarget(SANTarget{Protocol: "nfs", Endpoint: "192.0.2.50:/exports/../etc"}); err == nil {
		t.Fatal("expected nfs traversal rejection")
	}
}
