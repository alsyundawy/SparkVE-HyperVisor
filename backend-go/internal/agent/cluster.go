// Package agent collects live Linux host, cluster, storage, and peer telemetry.
package agent

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sparkve/sparkved/internal/cluster"
	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
)

// CorosyncQuorum describes real observed Corosync votequorum state.
type CorosyncQuorum struct {
	Available     bool   `json:"available"`
	Quorate       bool   `json:"quorate"`
	Nodes         int    `json:"nodes"`
	ExpectedVotes int    `json:"expectedVotes"`
	TotalVotes    int    `json:"totalVotes"`
	Quorum        int    `json:"quorum"`
	ClusterName   string `json:"clusterName,omitempty"`
	RingID        string `json:"ringId,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

// EtcdHealth describes real observed health across configured etcd endpoints.
type EtcdHealth struct {
	Configured bool     `json:"configured"`
	Total      int      `json:"total"`
	Healthy    int      `json:"healthy"`
	Endpoints  []string `json:"endpoints,omitempty"`
	Unhealthy  []string `json:"unhealthy,omitempty"`
	TLSMode    string   `json:"tlsMode,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

// CephLiveStatus describes real observed status from `ceph status -f json`.
type CephLiveStatus struct {
	Available  bool   `json:"available"`
	Health     string `json:"health"`
	FSID       string `json:"fsid,omitempty"`
	Mons       int    `json:"mons"`
	OSDsTotal  int    `json:"osdsTotal"`
	OSDsUp     int    `json:"osdsUp"`
	OSDsIn     int    `json:"osdsIn"`
	TotalBytes int64  `json:"totalBytes"`
	UsedBytes  int64  `json:"usedBytes"`
	AvailBytes int64  `json:"availBytes"`
	PGs        int    `json:"pgs"`
	CheckedAt  string `json:"checkedAt"`
	Reason     string `json:"reason,omitempty"`
}

var (
	corosyncMu        sync.Mutex
	corosyncVal       CorosyncQuorum
	corosyncAt        time.Time
	etcdMu            sync.Mutex
	etcdVal           EtcdHealth
	etcdCacheKey      string
	etcdAt            time.Time
	cephMu            sync.Mutex
	cephVal           CephLiveStatus
	cephAt            time.Time
	tlsConfigCacheMu  sync.Mutex
	tlsConfigCache    = make(map[string]*tls.Config)
	plaintextWarnOnce sync.Once
)

// ProbeCorosyncQuorum queries real Corosync votequorum status with a 15s TTL cache.
func ProbeCorosyncQuorum() CorosyncQuorum {
	corosyncMu.Lock()
	defer corosyncMu.Unlock()
	if time.Since(corosyncAt) < 15*time.Second && !corosyncAt.IsZero() {
		return corosyncVal
	}
	corosyncAt = time.Now()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// Constant executable and flags only; ignore non-zero exit when non-quorate (output still valid).
	raw, _ := exec.CommandContext(ctx, "/usr/sbin/corosync-quorumtool", "-s").Output()
	if len(strings.TrimSpace(string(raw))) == 0 {
		raw, _ = exec.CommandContext(ctx, "corosync-quorumtool", "-s").Output()
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		corosyncVal = CorosyncQuorum{Available: false, Reason: "corosync daemon unreachable"}
		return corosyncVal
	}
	corosyncVal = ParseCorosyncQuorumOutput(string(raw))
	return corosyncVal
}

// ParseCorosyncQuorumOutput parses `corosync-quorumtool -s` text safely.
func ParseCorosyncQuorumOutput(raw string) CorosyncQuorum {
	res := CorosyncQuorum{Available: true}
	for _, line := range strings.Split(raw, "\n") {
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(line[:idx]))
		v := strings.TrimSpace(line[idx+1:])
		switch k {
		case "quorate":
			res.Quorate = strings.EqualFold(v, "yes")
		case "nodes":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				res.Nodes = n
			}
		case "expected votes":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				res.ExpectedVotes = n
			}
		case "total votes":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				res.TotalVotes = n
			}
		case "quorum":
			fields := strings.Fields(v)
			if len(fields) > 0 {
				if n, err := strconv.Atoi(fields[0]); err == nil && n >= 0 {
					res.Quorum = n
				}
			}
		case "ring id":
			res.RingID = v
		}
	}
	return res
}

func isAllowedClusterIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate()
}

type clusterAllowEntry struct {
	prefix  netip.Prefix
	hasPort bool
	port    int
}

// parseClusterAllowlist parses a comma-separated list of IP literals, IP:port pairs, or CIDRs.
// Any malformed non-empty entry fails closed with an error.
func parseClusterAllowlist(raw string) ([]clusterAllowEntry, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	entries := make([]clusterAllowEntry, 0)
	for _, part := range strings.Split(trimmed, ",") {
		cand := strings.TrimSpace(part)
		if cand == "" {
			continue
		}
		if strings.Contains(cand, "/") {
			prefix, err := netip.ParsePrefix(cand)
			if err != nil {
				return nil, fmt.Errorf("invalid allowlist CIDR %q: %w", cand, err)
			}
			prefix = prefix.Masked()
			if prefix.Bits() == 0 {
				return nil, fmt.Errorf("wildcard allowlist CIDR %q rejected", cand)
			}
			entries = append(entries, clusterAllowEntry{prefix: prefix})
			continue
		}
		if h, pStr, err := net.SplitHostPort(cand); err == nil {
			addr, aErr := netip.ParseAddr(h)
			if aErr != nil {
				return nil, fmt.Errorf("invalid allowlist host IP %q: %w", cand, aErr)
			}
			portNum, pErr := strconv.Atoi(pStr)
			if pErr != nil || portNum < 1 || portNum > 65535 {
				return nil, fmt.Errorf("invalid allowlist port %q", cand)
			}
			addr = addr.Unmap()
			entries = append(entries, clusterAllowEntry{prefix: netip.PrefixFrom(addr, addr.BitLen()), hasPort: true, port: portNum})
			continue
		}
		addr, err := netip.ParseAddr(cand)
		if err != nil {
			return nil, fmt.Errorf("invalid allowlist IP %q: %w", cand, err)
		}
		addr = addr.Unmap()
		entries = append(entries, clusterAllowEntry{prefix: netip.PrefixFrom(addr, addr.BitLen())})
	}
	if len(entries) == 0 {
		return nil, errors.New("cluster allowlist contains no valid entries")
	}
	return entries, nil
}

func isHostPinnedAllowed(ip net.IP, port int, allowlist []clusterAllowEntry) bool {
	if !isAllowedClusterIP(ip) {
		return false
	}
	if len(allowlist) == 0 {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	for _, entry := range allowlist {
		if entry.prefix.Contains(addr) && (!entry.hasPort || entry.port == port) {
			return true
		}
	}
	return false
}

type clusterTLSEnv struct {
	caFile        string
	certFile      string
	keyFile       string
	crlFile       string
	tlsConfigured bool
	fingerprint   string
}

func readClusterTLSEnv(scope string) clusterTLSEnv {
	ca := strings.TrimSpace(os.Getenv("SPARKVE_ETCD_CA_FILE"))
	cert := strings.TrimSpace(os.Getenv("SPARKVE_ETCD_CERT_FILE"))
	key := strings.TrimSpace(os.Getenv("SPARKVE_ETCD_KEY_FILE"))
	crl := strings.TrimSpace(os.Getenv("SPARKVE_ETCD_CRL_FILE"))
	if scope == "peer" {
		if peerCRL := strings.TrimSpace(os.Getenv("SPARKVE_PEER_CRL_FILE")); peerCRL != "" {
			crl = peerCRL
		}
	}
	configured := ca != "" || cert != "" || key != "" || crl != ""
	var fp strings.Builder
	for _, p := range []string{ca, cert, key, crl} {
		fp.WriteString(p)
		fp.WriteByte('|')
		if p != "" {
			cleaned := filepath.Clean(p)
			if filepath.IsAbs(cleaned) {
				if root, rErr := os.OpenRoot(filepath.Dir(cleaned)); rErr == nil {
					if info, err := root.Stat(filepath.Base(cleaned)); err == nil {
						fmt.Fprintf(&fp, "%d:%d", info.Size(), info.ModTime().UnixNano())
					} else {
						fp.WriteString("missing")
					}
					_ = root.Close()
				} else {
					fp.WriteString("missing")
				}
			} else {
				fp.WriteString("invalid")
			}
		}
		fp.WriteByte(';')
	}
	return clusterTLSEnv{
		caFile:        ca,
		certFile:      cert,
		keyFile:       key,
		crlFile:       crl,
		tlsConfigured: configured,
		fingerprint:   fp.String(),
	}
}

func loadClusterTLSConfig(scope string) (*tls.Config, clusterTLSEnv, string, error) {
	env := readClusterTLSEnv(scope)
	if !env.tlsConfigured {
		return nil, env, "plaintext-fallback", nil
	}
	tlsConfigCacheMu.Lock()
	if cached, ok := tlsConfigCache[env.fingerprint]; ok {
		tlsConfigCacheMu.Unlock()
		return cached, env, "mtls-tls1.3", nil
	}
	tlsConfigCacheMu.Unlock()

	spec, err := cluster.DefaultTLSConfigSpec(env.caFile, env.certFile, env.keyFile, env.crlFile, "")
	if err != nil {
		return nil, env, "unavailable", err
	}
	cfg, err := spec.BuildTLSConfig()
	if err != nil {
		return nil, env, "unavailable", err
	}
	tlsConfigCacheMu.Lock()
	// Bound cache growth across frequent cert/CRL rotations.
	if len(tlsConfigCache) > 16 {
		clear(tlsConfigCache)
	}
	tlsConfigCache[env.fingerprint] = cfg
	tlsConfigCacheMu.Unlock()
	return cfg, env, "mtls-tls1.3", nil
}

func warnPlaintextFallbackOnce() {
	plaintextWarnOnce.Do(func() {
		log.Printf("WARNING: agent: using plaintext http:// cluster endpoint because no SPARKVE_ETCD_* TLS env is configured; enable TLS 1.3 mTLS for production")
	})
}

func resolveAllowlistRaw(scope string) string {
	if scope == "etcd" {
		if raw := strings.TrimSpace(os.Getenv("SPARKVE_ETCD_ALLOWED_HOSTS")); raw != "" {
			return raw
		}
	}
	return strings.TrimSpace(os.Getenv("SPARKVE_CLUSTER_ALLOWED_HOSTS"))
}

type clusterTarget struct {
	raw    string
	scheme string
	ip     net.IP
	ipStr  string
	port   int
	addr   string
	host   string
}

// parseClusterTarget accepts strictly loopback or RFC1918/ULA IP literals with explicit numeric ports,
// enforcing optional pinned-host allowlists and preventing plaintext downgrade when TLS env is set.
func parseClusterTarget(ep string, allowlist []clusterAllowEntry, tlsConfigured bool) (clusterTarget, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(ep), "/")
	u, err := url.Parse(trimmed)
	if err != nil {
		return clusterTarget{}, errors.New("invalid endpoint URL")
	}
	if u.User != nil {
		return clusterTarget{}, errors.New("embedded credentials are not allowed in cluster endpoint")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return clusterTarget{}, errors.New("query and fragment are not allowed in cluster endpoint")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http":
		if tlsConfigured {
			return clusterTarget{}, errors.New("plaintext http:// rejected while TLS env is configured")
		}
	case "https":
		if !tlsConfigured {
			return clusterTarget{}, errors.New("https:// requires SPARKVE_ETCD_CA_FILE/CERT_FILE/KEY_FILE mTLS configuration")
		}
	default:
		return clusterTarget{}, fmt.Errorf("unsupported cluster endpoint scheme %q", u.Scheme)
	}
	portStr := u.Port()
	if portStr == "" {
		return clusterTarget{}, errors.New("explicit numeric port required")
	}
	portNum, pErr := strconv.Atoi(portStr)
	if pErr != nil || portNum < 1 || portNum > 65535 {
		return clusterTarget{}, errors.New("invalid numeric port")
	}
	ip := net.ParseIP(u.Hostname())
	if !isHostPinnedAllowed(ip, portNum, allowlist) {
		return clusterTarget{}, errors.New("cluster endpoint IP is not permitted (must be private/loopback and match allowlist)")
	}
	// Reconstruct strictly from parsed IP + integer port (zero DNS, zero host taint).
	var safeIP string
	if v4 := ip.To4(); v4 != nil {
		safeIP = net.IPv4(v4[0], v4[1], v4[2], v4[3]).String()
	} else {
		safeIP = ip.String()
	}
	addr := net.JoinHostPort(safeIP, strconv.Itoa(portNum))
	return clusterTarget{
		raw:    trimmed,
		scheme: scheme,
		ip:     ip,
		ipStr:  safeIP,
		port:   portNum,
		addr:   addr,
		host:   addr,
	}, nil
}

// clusterGetJSON performs a bounded HTTP/1.1 GET directly to a validated private/loopback IP:port
// (no DNS, no redirects), enforcing TLS 1.3 mTLS + CRL checks when scheme is https.
func clusterGetJSON(ctx context.Context, target clusterTarget, tlsCfg *tls.Config, fixedPath, bearer string, maxBytes int64) (int, []byte, error) {
	if !strings.HasPrefix(fixedPath, "/") || strings.ContainsAny(fixedPath, "\r\n") {
		return 0, nil, errors.New("invalid cluster request path")
	}
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	var conn net.Conn
	var err error
	switch target.scheme {
	case "https":
		if tlsCfg == nil {
			return 0, nil, errors.New("TLS 1.3 mTLS config missing for https cluster target")
		}
		cfg := tlsCfg.Clone()
		cfg.MinVersion = tls.VersionTLS13
		cfg.ServerName = target.ipStr
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: cfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", target.addr)
	case "http":
		if tlsCfg != nil {
			return 0, nil, errors.New("plaintext http:// blocked while TLS config is active")
		}
		warnPlaintextFallbackOnce()
		conn, err = dialer.DialContext(ctx, "tcp", target.addr)
	default:
		return 0, nil, fmt.Errorf("unsupported cluster scheme %q", target.scheme)
	}
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = conn.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	var reqBuf strings.Builder
	fmt.Fprintf(&reqBuf, "GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n", fixedPath, target.host)
	if bearer != "" && !strings.ContainsAny(bearer, "\r\n") {
		fmt.Fprintf(&reqBuf, "Authorization: Bearer %s\r\n", bearer)
	}
	reqBuf.WriteString("\r\n")
	if _, err := io.WriteString(conn, reqBuf.String()); err != nil {
		return 0, nil, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	return resp.StatusCode, body, err
}

// ProbeEtcdHealth queries configured SPARKVE_ETCD_ENDPOINTS /health with a 15s TTL cache.
// Supports TLS 1.3 mTLS + CRL revocation checks via SPARKVE_ETCD_{CA,CERT,KEY,CRL}_FILE.
// Only loopback/RFC1918 IP literals (and optional allowlist entries) with explicit numeric ports are dialed.
func ProbeEtcdHealth() EtcdHealth {
	rawCfg := strings.TrimSpace(os.Getenv("SPARKVE_ETCD_ENDPOINTS"))
	if rawCfg == "" {
		return EtcdHealth{Configured: false}
	}
	tlsCfg, tlsEnv, tlsMode, tlsErr := loadClusterTLSConfig("etcd")
	allowRaw := resolveAllowlistRaw("etcd")
	cacheKey := rawCfg + "\x00" + allowRaw + "\x00" + tlsEnv.fingerprint

	etcdMu.Lock()
	defer etcdMu.Unlock()
	if etcdCacheKey == cacheKey && time.Since(etcdAt) < 15*time.Second && !etcdAt.IsZero() {
		return etcdVal
	}
	etcdCacheKey = cacheKey
	etcdAt = time.Now()

	res := EtcdHealth{
		Configured: true,
		Endpoints:  make([]string, 0),
		Unhealthy:  make([]string, 0),
		TLSMode:    tlsMode,
	}
	allowlist, allowErr := parseClusterAllowlist(allowRaw)
	var reasons []string
	if tlsErr != nil {
		reasons = append(reasons, "TLS config error: "+tlsErr.Error())
	}
	if allowErr != nil {
		reasons = append(reasons, "allowlist error: "+allowErr.Error())
	}

	for _, part := range strings.Split(rawCfg, ",") {
		ep := strings.TrimRight(strings.TrimSpace(part), "/")
		if ep == "" {
			continue
		}
		res.Total++
		res.Endpoints = append(res.Endpoints, ep)
		if tlsErr != nil || allowErr != nil {
			res.Unhealthy = append(res.Unhealthy, ep)
			continue
		}
		target, err := parseClusterTarget(ep, allowlist, tlsEnv.tlsConfigured)
		if err != nil {
			res.Unhealthy = append(res.Unhealthy, ep)
			reasons = append(reasons, ep+": "+err.Error())
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		statusCode, body, err := clusterGetJSON(ctx, target, tlsCfg, "/health", "", 4096)
		cancel()
		var parsed struct {
			Health string `json:"health"`
		}
		if err == nil && statusCode == http.StatusOK && json.Unmarshal(body, &parsed) == nil && strings.EqualFold(parsed.Health, "true") {
			res.Healthy++
		} else {
			res.Unhealthy = append(res.Unhealthy, ep)
			if err != nil {
				reasons = append(reasons, ep+": "+err.Error())
			}
		}
	}
	if len(reasons) > 0 {
		res.Reason = strings.Join(reasons, "; ")
	}
	etcdVal = res
	return res
}

// ProbeCephStatusFresh bypasses the 15s TTL cache and queries `ceph status -f json` immediately.
func ProbeCephStatusFresh() CephLiveStatus {
	cephMu.Lock()
	cephAt = time.Time{}
	cephMu.Unlock()
	return ProbeCephStatus()
}

// ProbeCephStatus queries Ceph cluster status via sparkved-helper when the helper socket
// is present (preserving AppArmor /etc/ceph separation), otherwise via constant-argv
// `ceph status -f json`, with a 15s TTL cache.
func ProbeCephStatus() CephLiveStatus {
	cephMu.Lock()
	defer cephMu.Unlock()
	if time.Since(cephAt) < 15*time.Second && !cephAt.IsZero() {
		return cephVal
	}
	cephAt = time.Now()
	now := time.Now().UTC().Format(time.RFC3339)
	if helperSocketExists() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var raw json.RawMessage
		if err := helperclient.New("", 0).Call(ctx, helperproto.MethodCephStats, struct{}{}, &raw); err != nil {
			cephVal = CephLiveStatus{Available: false, CheckedAt: now, Reason: "ceph helper RPC failed: " + err.Error()}
			return cephVal
		}
		cephVal = ParseCephStatusJSON(raw, now)
		return cephVal
	}
	if _, err := exec.LookPath("ceph"); err != nil {
		cephVal = CephLiveStatus{Available: false, CheckedAt: now, Reason: "ceph CLI not installed"}
		return cephVal
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "ceph", "status", "-f", "json").Output()
	if err != nil {
		cephVal = CephLiveStatus{Available: false, CheckedAt: now, Reason: "ceph cluster unreachable or keyring missing"}
		return cephVal
	}
	cephVal = ParseCephStatusJSON(raw, now)
	return cephVal
}

// ParseCephStatusJSON decodes `ceph status -f json` output cleanly.
func ParseCephStatusJSON(raw []byte, checkedAt string) CephLiveStatus {
	var parsed struct {
		FSID   string `json:"fsid"`
		Health struct {
			Status string `json:"status"`
		} `json:"health"`
		MonMap struct {
			NumMons int `json:"num_mons"`
		} `json:"monmap"`
		OSDMap struct {
			NumOSDs   int `json:"num_osds"`
			NumUpOSDs int `json:"num_up_osds"`
			NumInOSDs int `json:"num_in_osds"`
		} `json:"osdmap"`
		PGMap struct {
			NumPGs     int   `json:"num_pgs"`
			BytesTotal int64 `json:"bytes_total"`
			BytesUsed  int64 `json:"bytes_used"`
			BytesAvail int64 `json:"bytes_avail"`
		} `json:"pgmap"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return CephLiveStatus{Available: false, CheckedAt: checkedAt, Reason: "invalid ceph json status"}
	}
	return CephLiveStatus{
		Available:  true,
		Health:     parsed.Health.Status,
		FSID:       parsed.FSID,
		Mons:       parsed.MonMap.NumMons,
		OSDsTotal:  parsed.OSDMap.NumOSDs,
		OSDsUp:     parsed.OSDMap.NumUpOSDs,
		OSDsIn:     parsed.OSDMap.NumInOSDs,
		TotalBytes: parsed.PGMap.BytesTotal,
		UsedBytes:  parsed.PGMap.BytesUsed,
		AvailBytes: parsed.PGMap.BytesAvail,
		PGs:        parsed.PGMap.NumPGs,
		CheckedAt:  checkedAt,
	}
}
