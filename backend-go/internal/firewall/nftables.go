// Package firewall renders validated dual-table nftables configurations (X8)
// separating host/routed filtering (inet sparkve_firewall) from guest L2
// bridge filtering and anti-spoofing (bridge sparkve_firewall_guests), with
// per-VRF conntrack zone isolation.
package firewall

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// HostTableName is the scoped inet nftables table for host and routed traffic.
	HostTableName = "sparkve_firewall"
	// GuestTableName is the scoped bridge nftables table for guest tap anti-spoofing and L2 rules.
	GuestTableName = "sparkve_firewall_guests"
	// HostFilterPriority aligns inet sparkve_firewall with iptables-nft/ufw filter priority 0.
	HostFilterPriority = 0
	// GuestBridgePriority matches nftables NF_BR_PRI_FILTER_BRIDGED (-200).
	GuestBridgePriority = -200
	// CTZonePriority runs before conntrack (-200) so ct zone assignment takes effect.
	CTZonePriority = -300
	// DefaultNFTablesPath is the main nftables configuration path restored on dead-man rollback.
	DefaultNFTablesPath = "/etc/nftables.conf"
	// DefaultDeadManUnit names the transient systemd timer+service unit for nftables rollback cancellation.
	DefaultDeadManUnit = "sparkve-nftables-rollback"
	// DefaultDeadManTimeoutSec is the default rollback countdown when timeoutSec == 0.
	DefaultDeadManTimeoutSec = 30
	// MinDeadManTimeoutSec guards against instant lockout before verification completes.
	MinDeadManTimeoutSec = 5
	// MaxDeadManTimeoutSec prevents leaving stale rollback timers active indefinitely.
	MaxDeadManTimeoutSec = 300
)

var (
	validIface    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)
	validPortSpec = regexp.MustCompile(`^([0-9]{1,5}(-[0-9]{1,5})?(,[0-9]{1,5}(-[0-9]{1,5})?)*|any|\*)$`)
	validDir      = map[string]bool{"in": true, "out": true, "forward": true}
	validProto    = map[string]bool{"tcp": true, "udp": true, "icmp": true, "all": true}
	validAction   = map[string]bool{"accept": true, "drop": true, "reject": true}
	validPolicy   = map[string]bool{"accept": true, "drop": true}
)

// Rule defines one validated firewall rule for host/routed or guest chains.
type Rule struct {
	Name         string `json:"name"`
	Direction    string `json:"direction"` // in | out | forward
	Protocol     string `json:"protocol"`  // tcp | udp | icmp | all
	Port         string `json:"port,omitempty"`
	SourceCIDR   string `json:"sourceCidr,omitempty"`
	DestCIDR     string `json:"destCidr,omitempty"`
	InInterface  string `json:"inInterface,omitempty"`
	OutInterface string `json:"outInterface,omitempty"`
	Action       string `json:"action"` // accept | drop | reject
	Enabled      bool   `json:"enabled"`
	Comment      string `json:"comment,omitempty"`
}

// VRFZone assigns an isolated conntrack zone to an SDN VRF interface on this node.
type VRFZone struct {
	VRFName string `json:"vrfName"`
	ZoneID  uint16 `json:"zoneId"` // 1..65535
	Active  bool   `json:"active"` // emit ct zone rules only when active on this node
}

// GuestFilter defines L2 anti-spoofing and per-guest rules in bridge sparkve_firewall_guests.
type GuestFilter struct {
	VMID          int      `json:"vmid"`
	TapInterface  string   `json:"tapInterface"`
	MACAddress    string   `json:"macAddress,omitempty"`
	IPv4Addrs     []string `json:"ipv4Addrs,omitempty"`
	IPv6Addrs     []string `json:"ipv6Addrs,omitempty"`
	AllowDHCP     bool     `json:"allowDhcp,omitempty"`
	IngressPolicy string   `json:"ingressPolicy,omitempty"` // accept (default) | drop
	EgressPolicy  string   `json:"egressPolicy,omitempty"`  // accept (default) | drop
	Rules         []Rule   `json:"rules,omitempty"`
}

// Config is the complete dual-table nftables policy rendered by Render.
type Config struct {
	HostInputPolicy         string        `json:"hostInputPolicy,omitempty"`   // accept (default) | drop
	HostForwardPolicy       string        `json:"hostForwardPolicy,omitempty"` // accept (default) | drop
	HostOutputPolicy        string        `json:"hostOutputPolicy,omitempty"`  // accept (default) | drop
	EnableConntrackBaseline bool          `json:"enableConntrackBaseline,omitempty"`
	VRFZones                []VRFZone     `json:"vrfZones,omitempty"`
	HostRules               []Rule        `json:"hostRules,omitempty"`
	Guests                  []GuestFilter `json:"guests,omitempty"`
}

// ValidateRule enforces strict schema and anti-injection checks on a firewall rule.
func ValidateRule(r Rule) error {
	if err := validateText("rule name", r.Name, 64, false); err != nil {
		return err
	}
	if err := validateText("rule comment", r.Comment, 160, true); err != nil {
		return err
	}
	if !validDir[r.Direction] {
		return fmt.Errorf("invalid firewall direction %q", r.Direction)
	}
	if !validProto[r.Protocol] {
		return fmt.Errorf("invalid firewall protocol %q", r.Protocol)
	}
	if !validAction[r.Action] {
		return fmt.Errorf("invalid firewall action %q", r.Action)
	}
	if err := validateOptionalIface("inInterface", r.InInterface); err != nil {
		return err
	}
	if err := validateOptionalIface("outInterface", r.OutInterface); err != nil {
		return err
	}
	if _, err := validatePortSpec(r.Protocol, r.Port); err != nil {
		return err
	}
	srcFam, err := validateOptionalPrefix("sourceCidr", r.SourceCIDR)
	if err != nil {
		return err
	}
	dstFam, err := validateOptionalPrefix("destCidr", r.DestCIDR)
	if err != nil {
		return err
	}
	if srcFam != "" && dstFam != "" && srcFam != dstFam {
		return errors.New("sourceCidr and destCidr must use the same IP address family")
	}
	return nil
}

// ValidateVRFZone validates an SDN VRF conntrack zone definition.
func ValidateVRFZone(z VRFZone) error {
	if err := validateIface("vrfName", z.VRFName); err != nil {
		return err
	}
	if z.ZoneID == 0 {
		return fmt.Errorf("vrf %q zoneId must be between 1 and 65535", z.VRFName)
	}
	return nil
}

// ValidateGuestFilter validates a guest tap L2 anti-spoofing and filter specification.
func ValidateGuestFilter(g GuestFilter) error {
	if g.VMID < 1 || g.VMID > 999_999_999 {
		return fmt.Errorf("guest vmid %d out of range", g.VMID)
	}
	if err := validateIface("tapInterface", g.TapInterface); err != nil {
		return err
	}
	if _, err := normalizePolicy(g.IngressPolicy); err != nil {
		return fmt.Errorf("guest %d ingressPolicy: %w", g.VMID, err)
	}
	if _, err := normalizePolicy(g.EgressPolicy); err != nil {
		return fmt.Errorf("guest %d egressPolicy: %w", g.VMID, err)
	}
	if mac := strings.TrimSpace(g.MACAddress); mac != "" {
		if _, err := validateUnicastMAC(mac); err != nil {
			return fmt.Errorf("guest %d macAddress: %w", g.VMID, err)
		}
	}
	for _, raw := range g.IPv4Addrs {
		addr, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsMulticast() {
			return fmt.Errorf("guest %d invalid ipv4 address %q", g.VMID, raw)
		}
	}
	for _, raw := range g.IPv6Addrs {
		addr, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil || !addr.Is6() || addr.Is4In6() || addr.IsUnspecified() || addr.IsMulticast() {
			return fmt.Errorf("guest %d invalid ipv6 address %q", g.VMID, raw)
		}
	}
	for _, rule := range g.Rules {
		if err := ValidateRule(rule); err != nil {
			return fmt.Errorf("guest %d rule %q: %w", g.VMID, rule.Name, err)
		}
		if rule.Direction == "forward" {
			return fmt.Errorf("guest %d rule %q must use direction 'in' or 'out'", g.VMID, rule.Name)
		}
	}
	return nil
}

// Render emits a deterministic, scoped dual-table nftables script without global flush ruleset.
func Render(cfg Config) (string, error) {
	inPol, err := normalizePolicy(cfg.HostInputPolicy)
	if err != nil {
		return "", fmt.Errorf("hostInputPolicy: %w", err)
	}
	fwdPol, err := normalizePolicy(cfg.HostForwardPolicy)
	if err != nil {
		return "", fmt.Errorf("hostForwardPolicy: %w", err)
	}
	outPol, err := normalizePolicy(cfg.HostOutputPolicy)
	if err != nil {
		return "", fmt.Errorf("hostOutputPolicy: %w", err)
	}

	activeZones := make([]VRFZone, 0, len(cfg.VRFZones))
	seenVRF := make(map[string]bool, len(cfg.VRFZones))
	seenZoneID := make(map[uint16]bool, len(cfg.VRFZones))
	for _, z := range cfg.VRFZones {
		if err := ValidateVRFZone(z); err != nil {
			return "", err
		}
		if !z.Active {
			continue
		}
		if seenVRF[z.VRFName] {
			return "", fmt.Errorf("duplicate active vrfName %q", z.VRFName)
		}
		if seenZoneID[z.ZoneID] {
			return "", fmt.Errorf("duplicate active conntrack zoneId %d", z.ZoneID)
		}
		seenVRF[z.VRFName] = true
		seenZoneID[z.ZoneID] = true
		activeZones = append(activeZones, z)
	}

	for _, r := range cfg.HostRules {
		if err := ValidateRule(r); err != nil {
			return "", err
		}
	}

	seenVMID := make(map[int]bool, len(cfg.Guests))
	seenTap := make(map[string]bool, len(cfg.Guests))
	for _, g := range cfg.Guests {
		if err := ValidateGuestFilter(g); err != nil {
			return "", err
		}
		if seenVMID[g.VMID] {
			return "", fmt.Errorf("duplicate guest vmid %d", g.VMID)
		}
		if seenTap[g.TapInterface] {
			return "", fmt.Errorf("duplicate guest tapInterface %q", g.TapInterface)
		}
		seenVMID[g.VMID] = true
		seenTap[g.TapInterface] = true
	}

	var b strings.Builder
	b.WriteString("#!/usr/sbin/nft -f\n")
	b.WriteString("# /etc/nftables.d/sparkve.nft — generated by sparkved (dual-table inet + bridge)\n")
	b.WriteString("# Scoped flush preserves host ufw (ip/ip6 filter), Docker, Podman, and libvirt tables.\n")
	b.WriteString("# Precedence: inet sparkve_firewall uses priority 0 (aligned with iptables-nft/ufw);\n")
	b.WriteString("# an accept here does NOT override a drop in ufw's ip/ip6 filter tables.\n")
	fmt.Fprintf(&b, "table inet %s {}\n", HostTableName)
	fmt.Fprintf(&b, "flush table inet %s\n", HostTableName)
	fmt.Fprintf(&b, "table bridge %s {}\n", GuestTableName)
	fmt.Fprintf(&b, "flush table bridge %s\n\n", GuestTableName)

	// Host & routed table (inet sparkve_firewall)
	fmt.Fprintf(&b, "table inet %s {\n", HostTableName)
	if len(activeZones) > 0 {
		fmt.Fprintf(&b, "\tchain vrf_ct_zones_in {\n\t\ttype filter hook prerouting priority %d; policy accept;\n", CTZonePriority)
		for _, z := range activeZones {
			fmt.Fprintf(&b, "\t\tiifname \"%s\" ct zone set %d comment \"vrf ct zone %s\"\n", z.VRFName, z.ZoneID, z.VRFName)
		}
		b.WriteString("\t}\n")
		fmt.Fprintf(&b, "\tchain vrf_ct_zones_out {\n\t\ttype filter hook output priority %d; policy accept;\n", CTZonePriority)
		for _, z := range activeZones {
			fmt.Fprintf(&b, "\t\toifname \"%s\" ct zone set %d comment \"vrf ct zone %s\"\n", z.VRFName, z.ZoneID, z.VRFName)
		}
		b.WriteString("\t}\n")
	}

	hostChains := []struct {
		dir    string
		name   string
		policy string
	}{
		{dir: "in", name: "input", policy: inPol},
		{dir: "forward", name: "forward", policy: fwdPol},
		{dir: "out", name: "output", policy: outPol},
	}
	for _, ch := range hostChains {
		fmt.Fprintf(&b, "\tchain %s {\n\t\ttype filter hook %s priority %d; policy %s;\n", ch.name, ch.name, HostFilterPriority, ch.policy)
		if cfg.EnableConntrackBaseline && (ch.dir == "in" || ch.dir == "forward") {
			b.WriteString("\t\tct state invalid counter drop comment \"drop invalid conntrack\"\n")
			b.WriteString("\t\tct state established,related accept comment \"allow established traffic\"\n")
		}
		if cfg.EnableConntrackBaseline && ch.dir == "in" {
			b.WriteString("\t\tiifname \"lo\" accept comment \"allow loopback\"\n")
		}
		if cfg.EnableConntrackBaseline && (ch.dir == "in" || ch.dir == "forward") {
			b.WriteString("\t\tip protocol icmp icmp type destination-unreachable icmp code frag-needed accept comment \"allow IPv4 PMTUD\"\n")
			b.WriteString("\t\tip6 nexthdr ipv6-icmp icmpv6 type packet-too-big accept comment \"allow IPv6 PMTUD\"\n")
		}
		for _, r := range cfg.HostRules {
			if !r.Enabled || r.Direction != ch.dir {
				continue
			}
			line, err := formatRule(r)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, "\t\t%s\n", line)
		}
		b.WriteString("\t}\n")
	}
	b.WriteString("}\n\n")

	// Guest L2 bridge table (bridge sparkve_firewall_guests)
	fmt.Fprintf(&b, "table bridge %s {\n", GuestTableName)
	for _, g := range cfg.Guests {
		if err := writeGuestChains(&b, g); err != nil {
			return "", err
		}
	}
	fmt.Fprintf(&b, "\tchain input {\n\t\ttype filter hook input priority %d; policy accept;\n", GuestBridgePriority)
	for _, g := range cfg.Guests {
		fmt.Fprintf(&b, "\t\tiifname \"%s\" jump guest-%d-out\n", g.TapInterface, g.VMID)
	}
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\tchain forward {\n\t\ttype filter hook forward priority %d; policy accept;\n", GuestBridgePriority)
	for _, g := range cfg.Guests {
		fmt.Fprintf(&b, "\t\tiifname \"%s\" jump guest-%d-out\n", g.TapInterface, g.VMID)
		fmt.Fprintf(&b, "\t\toifname \"%s\" jump guest-%d-in\n", g.TapInterface, g.VMID)
	}
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\tchain output {\n\t\ttype filter hook output priority %d; policy accept;\n", GuestBridgePriority)
	for _, g := range cfg.Guests {
		fmt.Fprintf(&b, "\t\toifname \"%s\" jump guest-%d-in\n", g.TapInterface, g.VMID)
	}
	b.WriteString("\t}\n")
	b.WriteString("}\n")
	return b.String(), nil
}

// BuildCheckArgs returns shell-free nftables syntax check argv (`nft -c -f <configPath>`).
func BuildCheckArgs(configPath string) ([]string, error) {
	clean, err := validateConfigPath(configPath)
	if err != nil {
		return nil, err
	}
	return []string{"nft", "-c", "-f", clean}, nil
}

// BuildApplyArgs returns shell-free nftables atomic load argv (`nft -f <configPath>`).
func BuildApplyArgs(configPath string) ([]string, error) {
	clean, err := validateConfigPath(configPath)
	if err != nil {
		return nil, err
	}
	return []string{"nft", "-f", clean}, nil
}

// BuildDeadManRollbackArgs returns shell-free `systemd-run --on-active=<N>s ...` argv
// that restores backupPath to /etc/nftables.conf and reloads it via `nft -f`
// if the operator does not cancel the transient timer before timeoutSec elapses.
func BuildDeadManRollbackArgs(backupPath string, timeoutSec int) ([]string, error) {
	cleanBackup, err := validateConfigPath(backupPath)
	if err != nil {
		return nil, err
	}
	if timeoutSec == 0 {
		timeoutSec = DefaultDeadManTimeoutSec
	}
	if timeoutSec < MinDeadManTimeoutSec || timeoutSec > MaxDeadManTimeoutSec {
		return nil, fmt.Errorf("dead-man rollback timeout %ds out of range [%d..%d]", timeoutSec, MinDeadManTimeoutSec, MaxDeadManTimeoutSec)
	}
	return []string{
		"systemd-run",
		"--unit=" + DefaultDeadManUnit,
		fmt.Sprintf("--on-active=%ds", timeoutSec),
		"--collect",
		"--property=ExecStartPost=/usr/sbin/nft -f " + DefaultNFTablesPath,
		"--",
		"/usr/bin/cp",
		"--preserve=mode,ownership,timestamps",
		"--",
		cleanBackup,
		DefaultNFTablesPath,
	}, nil
}

// BuildDeadManRollbackCancelArgs returns shell-free argv to disarm the nftables rollback timer after commit.
func BuildDeadManRollbackCancelArgs() []string {
	return []string{"systemctl", "stop", DefaultDeadManUnit + ".timer"}
}

func writeGuestChains(b *strings.Builder, g GuestFilter) error {
	inPol, _ := normalizePolicy(g.IngressPolicy)
	outPol, _ := normalizePolicy(g.EgressPolicy)
	v4s := canonicalAddrs(g.IPv4Addrs)
	v6s := canonicalAddrs(g.IPv6Addrs)

	fmt.Fprintf(b, "\tchain guest-%d-out {\n", g.VMID)
	if mac := strings.TrimSpace(g.MACAddress); mac != "" {
		normMAC, _ := validateUnicastMAC(mac)
		fmt.Fprintf(b, "\t\tether saddr != %s counter drop comment \"anti-spoof mac vmid %d\"\n", normMAC, g.VMID)
	}
	if len(v4s) > 0 {
		if g.AllowDHCP {
			fmt.Fprintf(b, "\t\tip saddr 0.0.0.0 ip daddr 255.255.255.255 udp sport 68 udp dport 67 accept comment \"allow dhcpv4 vmid %d\"\n", g.VMID)
		}
		expr := formatAddrExpr(v4s)
		fmt.Fprintf(b, "\t\tarp saddr ip != %s counter drop comment \"anti-spoof arp vmid %d\"\n", expr, g.VMID)
		fmt.Fprintf(b, "\t\tip saddr != %s counter drop comment \"anti-spoof ipv4 vmid %d\"\n", expr, g.VMID)
	}
	if len(v6s) > 0 {
		fmt.Fprintf(b, "\t\tip6 saddr :: icmpv6 type nd-neighbor-solicit accept comment \"allow ipv6 dad vmid %d\"\n", g.VMID)
		expr := formatAddrExpr(v6s)
		fmt.Fprintf(b, "\t\tip6 saddr != %s counter drop comment \"anti-spoof ipv6 vmid %d\"\n", expr, g.VMID)
	}
	for _, r := range g.Rules {
		if !r.Enabled || r.Direction != "out" {
			continue
		}
		line, err := formatRule(r)
		if err != nil {
			return err
		}
		fmt.Fprintf(b, "\t\t%s\n", line)
	}
	fmt.Fprintf(b, "\t\t%s\n\t}\n", outPol)

	fmt.Fprintf(b, "\tchain guest-%d-in {\n", g.VMID)
	for _, r := range g.Rules {
		if !r.Enabled || r.Direction != "in" {
			continue
		}
		line, err := formatRule(r)
		if err != nil {
			return err
		}
		fmt.Fprintf(b, "\t\t%s\n", line)
	}
	fmt.Fprintf(b, "\t\t%s\n\t}\n", inPol)
	return nil
}

func formatRule(r Rule) (string, error) {
	var parts []string
	if inIf := strings.TrimSpace(r.InInterface); inIf != "" {
		parts = append(parts, fmt.Sprintf("iifname \"%s\"", inIf))
	}
	if outIf := strings.TrimSpace(r.OutInterface); outIf != "" {
		parts = append(parts, fmt.Sprintf("oifname \"%s\"", outIf))
	}
	srcFam, err := validateOptionalPrefix("sourceCidr", r.SourceCIDR)
	if err != nil {
		return "", err
	}
	if srcFam != "" {
		pfx, _ := netip.ParsePrefix(strings.TrimSpace(r.SourceCIDR))
		parts = append(parts, fmt.Sprintf("%s saddr %s", srcFam, pfx.String()))
	}
	dstFam, err := validateOptionalPrefix("destCidr", r.DestCIDR)
	if err != nil {
		return "", err
	}
	if dstFam != "" {
		pfx, _ := netip.ParsePrefix(strings.TrimSpace(r.DestCIDR))
		parts = append(parts, fmt.Sprintf("%s daddr %s", dstFam, pfx.String()))
	}
	portExpr, err := validatePortSpec(r.Protocol, r.Port)
	if err != nil {
		return "", err
	}
	switch r.Protocol {
	case "tcp", "udp":
		if portExpr != "" {
			parts = append(parts, fmt.Sprintf("%s dport %s", r.Protocol, portExpr))
		} else {
			parts = append(parts, "meta l4proto "+r.Protocol)
		}
	case "icmp":
		if srcFam == "ip6" || dstFam == "ip6" {
			parts = append(parts, "meta l4proto ipv6-icmp")
		} else {
			parts = append(parts, "meta l4proto icmp")
		}
	}
	parts = append(parts, r.Action)
	comment := strings.TrimSpace(r.Name)
	if detail := strings.TrimSpace(r.Comment); detail != "" {
		comment = comment + ": " + detail
	}
	parts = append(parts, fmt.Sprintf("comment \"%s\"", comment))
	return strings.Join(parts, " "), nil
}

func validateText(field, val string, maxLen int, allowEmpty bool) error {
	if val == "" {
		if allowEmpty {
			return nil
		}
		return fmt.Errorf("%s is required", field)
	}
	if !utf8.ValidString(val) {
		return fmt.Errorf("%s must be valid UTF-8", field)
	}
	if len(val) > maxLen {
		return fmt.Errorf("%s exceeds %d bytes", field, maxLen)
	}
	if !allowEmpty && strings.TrimSpace(val) == "" {
		return fmt.Errorf("%s cannot be blank", field)
	}
	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%s contains forbidden control character", field)
		}
		if strings.ContainsRune(`;{}'"\`+"`$|&<>", r) {
			return fmt.Errorf("%s contains forbidden character %q", field, r)
		}
	}
	return nil
}

func validateIface(field, name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed != name || !validIface.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("invalid %s %q", field, name)
	}
	return nil
}

func validateOptionalIface(field, name string) error {
	if name == "" {
		return nil
	}
	return validateIface(field, name)
}

func validateOptionalPrefix(field, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "any" {
		return "", nil
	}
	pfx, err := netip.ParsePrefix(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid %s %q", field, raw)
	}
	if pfx.Addr().Is4In6() {
		return "", fmt.Errorf("%s must not use IPv4-mapped IPv6 prefix %q", field, raw)
	}
	if pfx.Addr().Is4() {
		return "ip", nil
	}
	return "ip6", nil
}

func validatePortSpec(proto, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "any" || trimmed == "*" {
		return "", nil
	}
	if proto != "tcp" && proto != "udp" {
		return "", fmt.Errorf("ports are not permitted for protocol %q", proto)
	}
	if len(trimmed) > 64 || !validPortSpec.MatchString(trimmed) {
		return "", fmt.Errorf("invalid port specification %q", raw)
	}
	tokens := strings.Split(trimmed, ",")
	for _, tok := range tokens {
		if strings.Contains(tok, "-") {
			parts := strings.SplitN(tok, "-", 2)
			start, err1 := strconv.Atoi(parts[0])
			end, err2 := strconv.Atoi(parts[1])
			if err1 != nil || err2 != nil || start < 1 || end > 65535 || start >= end {
				return "", fmt.Errorf("invalid port range %q", tok)
			}
		} else {
			port, err := strconv.Atoi(tok)
			if err != nil || port < 1 || port > 65535 {
				return "", fmt.Errorf("invalid port %q", tok)
			}
		}
	}
	if len(tokens) > 1 {
		return "{ " + strings.Join(tokens, ", ") + " }", nil
	}
	return tokens[0], nil
}

func validateUnicastMAC(raw string) (string, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(raw))
	if err != nil || len(hw) != 6 {
		return "", fmt.Errorf("invalid 48-bit MAC address %q", raw)
	}
	allZero := true
	for _, b := range hw {
		if b != 0 {
			allZero = false
			break
		}
	}
	if allZero || (hw[0]&1) != 0 {
		return "", fmt.Errorf("MAC address %q must be non-zero unicast", raw)
	}
	return hw.String(), nil
}

func normalizePolicy(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "accept", nil
	}
	if !validPolicy[trimmed] {
		return "", fmt.Errorf("invalid policy %q (must be accept or drop)", raw)
	}
	return trimmed, nil
}

func canonicalAddrs(raws []string) []string {
	out := make([]string, 0, len(raws))
	seen := make(map[string]bool, len(raws))
	for _, raw := range raws {
		addr, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil {
			continue
		}
		s := addr.String()
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func formatAddrExpr(addrs []string) string {
	if len(addrs) == 1 {
		return addrs[0]
	}
	return "{ " + strings.Join(addrs, ", ") + " }"
}

func validateConfigPath(configPath string) (string, error) {
	if configPath == "" || strings.ContainsAny(configPath, "\r\n\x00;") {
		return "", errors.New("invalid nftables config path")
	}
	if !filepath.IsAbs(configPath) {
		return "", errors.New("nftables config path must be absolute")
	}
	if strings.Contains(configPath, "..") {
		return "", errors.New("nftables config path must not contain traversal")
	}
	clean := filepath.Clean(configPath)
	if clean == "/" {
		return "", errors.New("nftables config path must reference a file")
	}
	return clean, nil
}
