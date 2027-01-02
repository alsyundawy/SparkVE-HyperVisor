// Package api implements the SparkVE-HyperVisor HTTP REST control-plane API.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/models"
)

func isValidNetworkCIDR(cidr string) bool {
	if cidr == "manual" || cidr == "LACP 802.3ad" {
		return true
	}
	_, _, err := net.ParseCIDR(cidr)
	return err == nil
}

func isValidOptionalCIDR(cidr string) bool {
	trimmed := strings.TrimSpace(cidr)
	if trimmed == "" || trimmed == "any" {
		return true
	}
	_, _, err := net.ParseCIDR(trimmed)
	return err == nil
}

func validOrchNameSafe(name string) bool {
	return validOrchName.MatchString(name) && !strings.Contains(name, "..")
}

func sanitizeLine(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s))
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func isValidOptionalGateway(gw string) bool {
	trimmed := strings.TrimSpace(gw)
	if trimmed == "" || trimmed == "-" {
		return true
	}
	return net.ParseIP(trimmed) != nil
}

func allSafeSlaves(slaves []string) bool {
	for _, s := range slaves {
		t := strings.TrimSpace(s)
		if t == "" {
			continue
		}
		if !validNetSlave.MatchString(t) {
			return false
		}
	}
	return true
}

func filterSafeSlaves(slaves []string) []string {
	out := make([]string, 0, len(slaves))
	for _, s := range slaves {
		t := strings.TrimSpace(s)
		if validNetSlave.MatchString(t) {
			out = append(out, t)
		}
	}
	return out
}

func ipInRange(ip, start, end net.IP) bool {
	if ip == nil || start == nil || end == nil {
		return false
	}
	ip4, s4, e4 := ip.To4(), start.To4(), end.To4()
	if ip4 != nil && s4 != nil && e4 != nil {
		return bytes.Compare(ip4, s4) >= 0 && bytes.Compare(ip4, e4) <= 0
	}
	ip16, s16, e16 := ip.To16(), start.To16(), end.To16()
	if ip16 != nil && s16 != nil && e16 != nil {
		return bytes.Compare(ip16, s16) >= 0 && bytes.Compare(ip16, e16) <= 0
	}
	return false
}

func validIPPoolRange(cidr, gateway, startIP, endIP string) bool {
	_, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		return false
	}
	gw, start, end := net.ParseIP(gateway), net.ParseIP(startIP), net.ParseIP(endIP)
	if gw == nil || start == nil || end == nil {
		return false
	}
	if !ipNet.Contains(gw) || !ipNet.Contains(start) || !ipNet.Contains(end) {
		return false
	}
	return ipInRange(start, start, end)
}

func isValidSecretRefGo(ref string) bool {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return true
	}
	if hasControlChars(trimmed) {
		return false
	}
	for _, prefix := range []string{"env:", "vault:"} {
		if after, ok := strings.CutPrefix(trimmed, prefix); ok {
			return strings.TrimSpace(after) != ""
		}
	}
	return false
}

func validFirewallRuleGo(rule models.FirewallRule) bool {
	if len(strings.TrimSpace(rule.Name)) < 2 || len(rule.Name) > 64 || hasControlChars(rule.Name) || hasControlChars(rule.Comment) {
		return false
	}
	if strings.ContainsAny(rule.Name, ";{}'\"\\") || strings.ContainsAny(rule.Comment, ";{}'\"\\") {
		return false
	}
	if !validFWDirections[rule.Direction] || !validFWProtocols[rule.Protocol] || !validFWActions[rule.Action] {
		return false
	}
	if !isValidPortSpecGo(rule.Port) {
		return false
	}
	return isValidOptionalCIDR(rule.SourceCIDR) && isValidOptionalCIDR(rule.DestCIDR)
}

func isValidPortSpecGo(spec string) bool {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" || trimmed == "any" || trimmed == "*" {
		return true
	}
	if len(trimmed) > 64 || !validPortSpec.MatchString(trimmed) {
		return false
	}
	for _, token := range strings.Split(trimmed, ",") {
		if strings.Contains(token, "-") {
			parts := strings.SplitN(token, "-", 2)
			start, err1 := strconv.Atoi(parts[0])
			end, err2 := strconv.Atoi(parts[1])
			if err1 != nil || err2 != nil || start < 1 || end > 65535 || start >= end {
				return false
			}
		} else {
			port, err := strconv.Atoi(token)
			if err != nil || port < 1 || port > 65535 {
				return false
			}
		}
	}
	return true
}

func validateIntegrationURLGo(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", false
	}
	if u.User != nil {
		return "", false
	}
	return u.String(), true
}

func isDisallowedIPGo(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return true
		}
		if v4[0] == 0 {
			return true
		}
		// Block TEST-NET-1/2/3 (RFC 5737), IETF protocol assignments (192.0.0.0/24), 6to4 relay (192.88.99.0/24),
		// benchmarking (RFC 2544), and reserved 240.0.0.0/4 (incl. broadcast).
		if (v4[0] == 192 && v4[1] == 0 && v4[2] == 0) ||
			(v4[0] == 192 && v4[1] == 0 && v4[2] == 2) ||
			(v4[0] == 192 && v4[1] == 88 && v4[2] == 99) ||
			(v4[0] == 198 && v4[1] == 51 && v4[2] == 100) ||
			(v4[0] == 203 && v4[1] == 0 && v4[2] == 113) ||
			(v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)) ||
			v4[0] >= 240 {
			return true
		}
	}
	if v6 := ip.To16(); v6 != nil && ip.To4() == nil {
		// Block IPv4-compatible ::/96, discard 100::/64, Teredo (2001::/32), benchmarking (2001:2::/48),
		// ORCHID (2001:10::/28, 2001:20::/28), NAT64 (64:ff9b::/96, 64:ff9b:1::/48),
		// 6to4 (2002::/16), RFC 3849 docs (2001:db8::/32), and 3fff::/20 docs.
		isIPv4Compat := v6[0]|v6[1]|v6[2]|v6[3]|v6[4]|v6[5]|v6[6]|v6[7]|v6[8]|v6[9]|v6[10]|v6[11] == 0
		if isIPv4Compat ||
			(v6[0] == 0x01 && v6[1] == 0x00 && v6[2]|v6[3]|v6[4]|v6[5]|v6[6]|v6[7] == 0) ||
			(v6[0] == 0x20 && v6[1] == 0x01 && v6[2] == 0x00 && v6[3] == 0x00) ||
			(v6[0] == 0x20 && v6[1] == 0x01 && v6[2] == 0x00 && v6[3] == 0x02 && v6[4] == 0x00 && v6[5] == 0x00) ||
			(v6[0] == 0x20 && v6[1] == 0x01 && v6[2] == 0x00 && (v6[3]&0xf0) == 0x10) ||
			(v6[0] == 0x20 && v6[1] == 0x01 && v6[2] == 0x00 && (v6[3]&0xf0) == 0x20) ||
			(v6[0] == 0x00 && v6[1] == 0x64 && v6[2] == 0xff && v6[3] == 0x9b) ||
			(v6[0] == 0x20 && v6[1] == 0x02) ||
			(v6[0] == 0x20 && v6[1] == 0x01 && v6[2] == 0x0d && v6[3] == 0xb8) ||
			(v6[0] == 0x3f && v6[1] == 0xff && (v6[2]&0xf0) == 0x00) {
			return true
		}
	}
	return false
}

func normalizeProbeHost(hostname string) string {
	return strings.TrimRight(strings.ToLower(strings.Trim(strings.TrimSpace(hostname), "[]")), ".")
}

func isDisallowedProbeHostGo(hostname string) bool {
	h := normalizeProbeHost(hostname)
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return isDisallowedIPGo(ip)
	}
	return false
}

func isAlwaysDisallowedProbeIP(ip net.IP) bool {
	return ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

// isProbeHostAllowlisted checks the opt-in operator env SPARKVE_INTEGRATION_ALLOWED_HOSTS
// (comma-separated "host" or "host:port" entries, mirroring SPARKVE_REDFISH_ALLOWED_HOSTS).
func isProbeHostAllowlisted(hostname, port string) bool {
	raw := strings.TrimSpace(os.Getenv("SPARKVE_INTEGRATION_ALLOWED_HOSTS"))
	if raw == "" {
		return false
	}
	hNorm := normalizeProbeHost(hostname)
	pNorm := strings.TrimSpace(port)
	if hNorm == "" {
		return false
	}
	for _, entry := range strings.Split(raw, ",") {
		cand := strings.TrimSpace(entry)
		if cand == "" || strings.Contains(cand, "*") {
			continue
		}
		candHost, candPort, hasPort := cand, "", false
		if splitH, splitP, err := net.SplitHostPort(cand); err == nil {
			candHost = splitH
			candPort = strings.TrimSpace(splitP)
			hasPort = true
		}
		candHost = normalizeProbeHost(candHost)
		if candHost == "" || candHost != hNorm {
			continue
		}
		if hasPort {
			if pNorm != "" && candPort == pNorm {
				return true
			}
			continue
		}
		return true
	}
	return false
}

// ResolveAndValidateProbeHost performs a single DNS lookup for host and rejects any blocked,
// private, loopback, link-local, unspecified, or multicast address unless explicitly permitted
// by SPARKVE_INTEGRATION_ALLOWED_HOSTS (unspecified, link-local, and multicast remain blocked).
func ResolveAndValidateProbeHost(ctx context.Context, host, port string) ([]net.IP, error) {
	h := normalizeProbeHost(host)
	if h == "" {
		return nil, fmt.Errorf("disallowed private/loopback host ''")
	}
	allowlisted := isProbeHostAllowlisted(h, port)
	if !allowlisted && isDisallowedProbeHostGo(h) {
		return nil, fmt.Errorf("disallowed private/loopback host '%s'", h)
	}
	if ip := net.ParseIP(h); ip != nil {
		if isAlwaysDisallowedProbeIP(ip) {
			return nil, fmt.Errorf("disallowed target address '%s'", ip.String())
		}
		if !allowlisted && isDisallowedIPGo(ip) {
			return nil, fmt.Errorf("disallowed private/loopback host '%s'", h)
		}
		return []net.IP{ip}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, h)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("unable to resolve host '%s'", h)
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if isAlwaysDisallowedProbeIP(a.IP) {
			return nil, fmt.Errorf("host '%s' resolved to disallowed address '%s'", h, a.IP.String())
		}
		if !allowlisted && isDisallowedIPGo(a.IP) {
			return nil, fmt.Errorf("host '%s' resolved to disallowed address '%s'", h, a.IP.String())
		}
		ips = append(ips, a.IP)
	}
	return ips, nil
}

// NewPinnedProbeDialContext returns an http.Transport DialContext function that resolves DNS once,
// validates all returned IPs via ResolveAndValidateProbeHost, and dials the validated IP directly
// to prevent DNS-rebinding SSRF.
func NewPinnedProbeDialContext(baseDialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := baseDialer
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			return nil, fmt.Errorf("disallowed probe network %q", network)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid probe address %q: %w", addr, err)
		}
		ips, err := ResolveAndValidateProbeHost(ctx, host, port)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range ips {
			isV4 := ip.To4() != nil
			if network == "tcp4" && !isV4 {
				continue
			}
			if network == "tcp6" && isV4 {
				continue
			}
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			return nil, fmt.Errorf("no %s address resolved for host '%s'", network, host)
		}
		return nil, lastErr
	}
}

// NewPinnedProbeHTTPClient returns an HTTP client whose Transport pins DNS resolution via
// NewPinnedProbeDialContext and refuses redirects so SSRF probes cannot pivot to internal hosts.
func NewPinnedProbeHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:         NewPinnedProbeDialContext(dialer),
			TLSHandshakeTimeout: timeout,
			DisableKeepAlives:   true,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func checkProbeHostBlockedGo(hostname, port string) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := ResolveAndValidateProbeHost(ctx, hostname, port); err != nil {
		return true, err.Error()
	}
	return false, ""
}

func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON data")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
