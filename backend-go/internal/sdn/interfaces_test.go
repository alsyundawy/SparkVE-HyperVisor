package sdn

import (
	"strings"
	"testing"
)

func TestValidateSubnetIDAndDetectIPFamily(t *testing.T) {
	if err := ValidateSubnetID("zone1", "zone1-10.20.0.0/24"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := ValidateSubnetID("prod-a", "prod-a-2001:db8::/64"); err != nil {
		t.Fatalf("unexpected error for ipv6 subnet: %v", err)
	}
	for _, tc := range []struct{ zone, id string }{
		{"zone1", "10.20.0.0/24"},
		{"zone1", "zone2-10.20.0.0/24"},
		{"zone1", "zone1-notcidr"},
		{"zone1", "zone1-10.20.0.0/99"},
		{"zone1", "zone1-"},
		{"zone/1", "zone/1-10.20.0.0/24"},
		{"zone1", "zone1-::ffff:10.0.0.0/120"},
	} {
		if err := ValidateSubnetID(tc.zone, tc.id); err == nil {
			t.Errorf("expected rejection for zone=%q id=%q", tc.zone, tc.id)
		}
	}

	if fam, err := DetectIPFamily("10.20.0.1/24"); err != nil || fam != "inet" {
		t.Fatalf("expected inet, got %q err=%v", fam, err)
	}
	if fam, err := DetectIPFamily("2001:db8::1/64"); err != nil || fam != "inet6" {
		t.Fatalf("expected inet6, got %q err=%v", fam, err)
	}
	if _, err := DetectIPFamily("::ffff:192.0.2.1/128"); err == nil {
		t.Fatal("expected IPv4-mapped IPv6 prefix rejection")
	}
}

func TestQuoteHookValueRejectsBackslashAndMetachars(t *testing.T) {
	quoted, err := QuoteHookValue("/usr/sbin/ip link set dev vnet10 up")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if quoted != `"/usr/sbin/ip link set dev vnet10 up"` || strings.Contains(quoted, `\`) {
		t.Fatalf("unexpected quoted hook: %q", quoted)
	}
	for _, bad := range []string{
		"",
		"  leading",
		`a\b`,
		"line1\nline2",
		"echo $(id)",
		"cmd;id",
		`has "quote"`,
		"has 'single'",
		"%iface%",
		"a/../b",
		"a`id`",
		"a|b",
	} {
		if _, err := QuoteHookValue(bad); err == nil {
			t.Errorf("expected rejection for hook value %q", bad)
		}
	}
}

func TestRenderInterfacesSDN(t *testing.T) {
	out, err := RenderInterfacesSDN([]InterfaceSpec{
		{
			Zone:     "z1",
			SubnetID: "z1-10.20.0.0/24",
			Iface:    "vnet10",
			CIDR:     "10.20.0.0/24",
			MTU:      1450,
			VRF:      "vrf-blue",
			Hooks: []Hook{
				{Stage: "post-up", Value: "/usr/sbin/ip link set dev vnet10 up"},
			},
		},
		{
			Zone:     "z1",
			SubnetID: "z1-2001:db8::/64",
			Iface:    "vnet60",
			CIDR:     "2001:db8::/64",
			MTU:      1450,
		},
	})
	if err != nil {
		t.Fatalf("RenderInterfacesSDN failed: %v", err)
	}
	for _, want := range []string{
		"iface vnet10 inet static",
		"address 10.20.0.0/24",
		"vrf vrf-blue",
		`post-up "/usr/sbin/ip link set dev vnet10 up"`,
		"iface vnet60 inet6 static",
		"address 2001:db8::/64",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
	if strings.Contains(out, `\`) {
		t.Fatalf("output must not contain backslashes:\n%s", out)
	}

	// Gateway family mismatch must fail.
	if _, err := RenderInterfacesSDN([]InterfaceSpec{{
		Zone:     "z1",
		SubnetID: "z1-10.20.0.0/24",
		Iface:    "vnet10",
		CIDR:     "10.20.0.0/24",
		Gateway:  "2001:db8::1",
	}}); err == nil {
		t.Fatal("expected gateway family mismatch error")
	}

	// IPv6 MTU below 1280 must fail.
	if _, err := RenderInterfacesSDN([]InterfaceSpec{{
		Zone:     "z1",
		SubnetID: "z1-2001:db8::/64",
		Iface:    "vnet60",
		CIDR:     "2001:db8::/64",
		MTU:      1200,
	}}); err == nil {
		t.Fatal("expected IPv6 MTU error")
	}

	// Mismatched subnetId CIDR vs spec CIDR must fail.
	if _, err := RenderInterfacesSDN([]InterfaceSpec{{
		Zone:     "z1",
		SubnetID: "z1-10.20.1.0/24",
		Iface:    "vnet10",
		CIDR:     "10.20.0.0/24",
	}}); err == nil {
		t.Fatal("expected subnetId/cidr mismatch error")
	}
}
