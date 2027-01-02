package firewall

import (
	"slices"
	"strings"
	"testing"
)

func TestRenderDualTableWithVRFZonesAndGuestAntiSpoof(t *testing.T) {
	out, err := Render(Config{
		HostInputPolicy:         "accept",
		HostForwardPolicy:       "drop",
		EnableConntrackBaseline: true,
		VRFZones: []VRFZone{
			{VRFName: "vrf-blue", ZoneID: 100, Active: true},
			{VRFName: "vrf-idle", ZoneID: 200, Active: false},
		},
		HostRules: []Rule{
			{
				Name:        "Allow HTTPS",
				Direction:   "in",
				Protocol:    "tcp",
				Port:        "80,443",
				SourceCIDR:  "10.10.0.0/16",
				InInterface: "vrf-blue",
				Action:      "accept",
				Enabled:     true,
				Comment:     "ingress proxy",
			},
			{
				Name:       "Allow ICMPv6",
				Direction:  "in",
				Protocol:   "icmp",
				SourceCIDR: "2001:db8::/32",
				Action:     "accept",
				Enabled:    true,
			},
			{
				Name:      "Disabled Drop",
				Direction: "in",
				Protocol:  "all",
				Action:    "drop",
				Enabled:   false,
			},
		},
		Guests: []GuestFilter{
			{
				VMID:          101,
				TapInterface:  "tap101i0",
				MACAddress:    "52:54:00:AA:BB:CC",
				IPv4Addrs:     []string{"10.10.0.11", "10.10.0.12"},
				IPv6Addrs:     []string{"2001:db8::11"},
				AllowDHCP:     true,
				IngressPolicy: "drop",
				EgressPolicy:  "accept",
				Rules: []Rule{
					{
						Name:      "Guest Web In",
						Direction: "in",
						Protocol:  "tcp",
						Port:      "443",
						Action:    "accept",
						Enabled:   true,
					},
					{
						Name:      "Block SMTP Out",
						Direction: "out",
						Protocol:  "tcp",
						Port:      "25",
						Action:    "drop",
						Enabled:   true,
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if strings.Contains(out, "flush ruleset") {
		t.Fatalf("must never emit global flush ruleset:\n%s", out)
	}
	for _, want := range []string{
		"table inet sparkve_firewall {}",
		"flush table inet sparkve_firewall",
		"table bridge sparkve_firewall_guests {}",
		"flush table bridge sparkve_firewall_guests",
		"type filter hook prerouting priority -300; policy accept;",
		`iifname "vrf-blue" ct zone set 100`,
		`oifname "vrf-blue" ct zone set 100`,
		"type filter hook input priority 0; policy accept;",
		"type filter hook forward priority 0; policy drop;",
		`iifname "vrf-blue" ip saddr 10.10.0.0/16 tcp dport { 80, 443 } accept comment "Allow HTTPS: ingress proxy"`,
		`ip6 saddr 2001:db8::/32 meta l4proto ipv6-icmp accept comment "Allow ICMPv6"`,
		"chain guest-101-out {",
		"ether saddr != 52:54:00:aa:bb:cc counter drop",
		"ip saddr 0.0.0.0 ip daddr 255.255.255.255 udp sport 68 udp dport 67 accept",
		"arp saddr ip != { 10.10.0.11, 10.10.0.12 } counter drop",
		"ip saddr != { 10.10.0.11, 10.10.0.12 } counter drop",
		"ip6 saddr :: icmpv6 type nd-neighbor-solicit accept",
		"ip6 saddr != 2001:db8::11 counter drop",
		`tcp dport 25 drop comment "Block SMTP Out"`,
		"chain guest-101-in {",
		`tcp dport 443 accept comment "Guest Web In"`,
		`iifname "tap101i0" jump guest-101-out`,
		`oifname "tap101i0" jump guest-101-in`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in rendered nftables output:\n%s", want, out)
		}
	}
	for _, forbid := range []string{"vrf-idle", "Disabled Drop"} {
		if strings.Contains(out, forbid) {
			t.Errorf("unexpected %q in rendered nftables output:\n%s", forbid, out)
		}
	}
}

func TestRenderRejectsInjectionsAndInvalidInputs(t *testing.T) {
	badConfigs := []struct {
		name string
		cfg  Config
	}{
		{
			name: "newline in rule name",
			cfg:  Config{HostRules: []Rule{{Name: "ok\ndrop", Direction: "in", Protocol: "all", Action: "accept", Enabled: true}}},
		},
		{
			name: "semicolon in comment",
			cfg:  Config{HostRules: []Rule{{Name: "ok", Direction: "in", Protocol: "all", Action: "accept", Comment: "x; flush ruleset", Enabled: true}}},
		},
		{
			name: "quote in comment",
			cfg:  Config{HostRules: []Rule{{Name: "ok", Direction: "in", Protocol: "all", Action: "accept", Comment: `bad "quote"`, Enabled: true}}},
		},
		{
			name: "backslash in comment",
			cfg:  Config{HostRules: []Rule{{Name: "ok", Direction: "in", Protocol: "all", Action: "accept", Comment: `a\b`, Enabled: true}}},
		},
		{
			name: "mixed address families",
			cfg:  Config{HostRules: []Rule{{Name: "mix", Direction: "in", Protocol: "tcp", Port: "443", SourceCIDR: "10.0.0.0/8", DestCIDR: "2001:db8::/32", Action: "accept", Enabled: true}}},
		},
		{
			name: "port on icmp",
			cfg:  Config{HostRules: []Rule{{Name: "icmp-port", Direction: "in", Protocol: "icmp", Port: "80", Action: "accept", Enabled: true}}},
		},
		{
			name: "reversed port range",
			cfg:  Config{HostRules: []Rule{{Name: "bad-range", Direction: "in", Protocol: "tcp", Port: "9000-80", Action: "drop", Enabled: true}}},
		},
		{
			name: "duplicate active ct zone id",
			cfg: Config{VRFZones: []VRFZone{
				{VRFName: "vrf-a", ZoneID: 10, Active: true},
				{VRFName: "vrf-b", ZoneID: 10, Active: true},
			}},
		},
		{
			name: "zero ct zone id",
			cfg:  Config{VRFZones: []VRFZone{{VRFName: "vrf-a", ZoneID: 0, Active: true}}},
		},
		{
			name: "multicast mac",
			cfg:  Config{Guests: []GuestFilter{{VMID: 100, TapInterface: "tap100i0", MACAddress: "01:00:5e:00:00:01"}}},
		},
		{
			name: "invalid tap interface",
			cfg:  Config{Guests: []GuestFilter{{VMID: 100, TapInterface: "tap;id"}}},
		},
		{
			name: "duplicate guest tap",
			cfg: Config{Guests: []GuestFilter{
				{VMID: 100, TapInterface: "tap100i0"},
				{VMID: 101, TapInterface: "tap100i0"},
			}},
		},
		{
			name: "forward direction inside guest chain",
			cfg: Config{Guests: []GuestFilter{{
				VMID:         100,
				TapInterface: "tap100i0",
				Rules:        []Rule{{Name: "bad", Direction: "forward", Protocol: "all", Action: "drop", Enabled: true}},
			}}},
		},
	}
	for _, tc := range badConfigs {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Render(tc.cfg); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestBuildCheckAndApplyArgs(t *testing.T) {
	checkArgs, err := BuildCheckArgs("/etc/nftables.d/sparkve.nft")
	if err != nil {
		t.Fatalf("BuildCheckArgs failed: %v", err)
	}
	if !slices.Equal(checkArgs, []string{"nft", "-c", "-f", "/etc/nftables.d/sparkve.nft"}) {
		t.Fatalf("unexpected check argv: %v", checkArgs)
	}
	applyArgs, err := BuildApplyArgs("/etc/nftables.d/sparkve.nft")
	if err != nil {
		t.Fatalf("BuildApplyArgs failed: %v", err)
	}
	if !slices.Equal(applyArgs, []string{"nft", "-f", "/etc/nftables.d/sparkve.nft"}) {
		t.Fatalf("unexpected apply argv: %v", applyArgs)
	}
	for _, bad := range []string{"", "relative.nft", "/etc/../etc/nftables.conf", "/etc/a;b.nft", "/etc/a\nb.nft", "/"} {
		if _, err := BuildCheckArgs(bad); err == nil {
			t.Errorf("expected error for bad path %q", bad)
		}
	}
}

func TestBuildDeadManRollbackArgs(t *testing.T) {
	args, err := BuildDeadManRollbackArgs("/var/lib/sparkve/nftables.conf.bak", 0)
	if err != nil {
		t.Fatalf("BuildDeadManRollbackArgs failed: %v", err)
	}
	want := []string{
		"systemd-run",
		"--unit=sparkve-nftables-rollback",
		"--on-active=30s",
		"--collect",
		"--property=ExecStartPost=/usr/sbin/nft -f /etc/nftables.conf",
		"--",
		"/usr/bin/cp",
		"--preserve=mode,ownership,timestamps",
		"--",
		"/var/lib/sparkve/nftables.conf.bak",
		"/etc/nftables.conf",
	}
	if !slices.Equal(args, want) {
		t.Fatalf("unexpected rollback argv:\ngot:  %v\nwant: %v", args, want)
	}
	cancelArgs := BuildDeadManRollbackCancelArgs()
	if !slices.Equal(cancelArgs, []string{"systemctl", "stop", "sparkve-nftables-rollback.timer"}) {
		t.Fatalf("unexpected cancel argv: %v", cancelArgs)
	}
	for _, tc := range []struct {
		path    string
		timeout int
	}{
		{"", 30},
		{"relative.bak", 30},
		{"/var/../etc/bak", 30},
		{"/var/lib/sparkve/bak;id", 30},
		{"/var/lib/sparkve/bak", 4},
		{"/var/lib/sparkve/bak", 301},
	} {
		if _, err := BuildDeadManRollbackArgs(tc.path, tc.timeout); err == nil {
			t.Errorf("expected error for path=%q timeout=%d", tc.path, tc.timeout)
		}
	}
}
