// Package secrets provides AES-256-GCM envelope encryption and OpenBao/Vault secret resolution.
package secrets

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultOpenBaoMount is the default KV v2 secrets engine mount path.
	DefaultOpenBaoMount = "secret"
	// DefaultOpenBaoTimeout bounds outbound OpenBao/Vault HTTP requests.
	DefaultOpenBaoTimeout = 5 * time.Second
	// MaxOpenBaoResponseBytes caps decoded KV v2 HTTP response bodies at 1 MiB.
	MaxOpenBaoResponseBytes = 1 << 20
	// MaxSecretRefEnvLen bounds environment variable names parsed from env: refs.
	MaxSecretRefEnvLen = 128
	// MaxVaultPathLen bounds KV path length parsed from vault: refs and ReadKVv2 paths.
	MaxVaultPathLen = 512
)

var (
	// ErrInvalidSecretRef is returned when an env: or vault: secret reference is malformed.
	ErrInvalidSecretRef = errors.New("secrets: invalid secret reference")
	// ErrOpenBaoConfig is returned when OpenBao client configuration is invalid.
	ErrOpenBaoConfig = errors.New("secrets: invalid OpenBao configuration")
	// ErrOpenBaoSSRFBlocked is returned when an OpenBao target violates SSRF policy.
	ErrOpenBaoSSRFBlocked = errors.New("secrets: OpenBao target blocked by SSRF policy")
	// ErrOpenBaoRedirectBlocked is returned when an OpenBao server attempts an HTTP redirect.
	ErrOpenBaoRedirectBlocked = errors.New("secrets: OpenBao HTTP redirects are disabled")
	// ErrOpenBaoAuth is returned on HTTP 401/403 responses from OpenBao.
	ErrOpenBaoAuth = errors.New("secrets: OpenBao authentication or authorization failed")
	// ErrOpenBaoNotFound is returned on HTTP 404 responses from OpenBao.
	ErrOpenBaoNotFound = errors.New("secrets: OpenBao secret path not found")
	// ErrOpenBaoResponseTooLarge is returned when an OpenBao response exceeds 1 MiB.
	ErrOpenBaoResponseTooLarge = errors.New("secrets: OpenBao response exceeded 1 MiB limit")
	// ErrOpenBaoInvalidResponse is returned when an OpenBao KV v2 payload cannot be decoded.
	ErrOpenBaoInvalidResponse = errors.New("secrets: invalid OpenBao KV v2 response")

	cgnatPrefix          = mustParsePrefix("100.64.0.0/10")
	testNet1Prefix       = mustParsePrefix("192.0.2.0/24")
	testNet2Prefix       = mustParsePrefix("198.51.100.0/24")
	testNet3Prefix       = mustParsePrefix("203.0.113.0/24")
	benchmarkPrefix      = mustParsePrefix("198.18.0.0/15")
	nat64WellKnownPrefix = mustParsePrefix("64:ff9b::/96")
	nat64LocalPrefix     = mustParsePrefix("64:ff9b:1::/48")
	awsIPv6MetadataAddr  = mustParseAddr("fd00:ec2::254")
	alibabaMetadataAddr  = mustParseAddr("100.100.100.200")
)

// OpenBaoConfig configures the optional pure-stdlib OpenBao / Vault KV v2 client.
type OpenBaoConfig struct {
	Address      string        `json:"address"`
	Mount        string        `json:"mount,omitempty"`
	Namespace    string        `json:"namespace,omitempty"`
	Token        string        `json:"-"`
	AllowPrivate bool          `json:"allowPrivate,omitempty"`
	AllowedHosts []string      `json:"allowedHosts,omitempty"`
	Timeout      time.Duration `json:"-"`
	TLSConfig    *tls.Config   `json:"-"`

	// Unexported test-only flags enabling httptest.NewServer/NewTLSServer inside package secrets.
	allowInsecureHTTPForTest bool
	allowLoopbackForTest     bool
}

// OpenBaoClient reads KV v2 secrets from OpenBao/Vault with HTTPS, pinned-IP SSRF
// protection, redirect refusal, a 1 MiB response cap, and token-free error strings.
type OpenBaoClient struct {
	baseURL              *url.URL
	basePath             string
	mount                string
	namespace            string
	token                string
	allowPrivate         bool
	allowedHosts         []string
	allowLoopbackForTest bool
	client               *http.Client
}

// ParseSecretRef parses and validates an "env:<VAR>" or "vault:<path>" secret reference.
// Plaintext values, unknown schemes, path traversal, and URI delimiters are rejected.
func ParseSecretRef(ref string) (scheme, key string, err error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" || hasControlOrWhitespace(trimmed) {
		return "", "", ErrInvalidSecretRef
	}
	rawScheme, rawKey, found := strings.Cut(trimmed, ":")
	if !found {
		return "", "", ErrInvalidSecretRef
	}
	scheme = strings.ToLower(rawScheme)
	switch scheme {
	case "env":
		if !isValidEnvVarName(rawKey) {
			return "", "", fmt.Errorf("%w: invalid env variable name", ErrInvalidSecretRef)
		}
		return "env", rawKey, nil
	case "vault":
		if err := validateVaultPath(rawKey); err != nil {
			return "", "", fmt.Errorf("%w: %v", ErrInvalidSecretRef, err)
		}
		return "vault", rawKey, nil
	default:
		return "", "", fmt.Errorf("%w: scheme must be env or vault", ErrInvalidSecretRef)
	}
}

// ValidateOpenBaoConfig validates endpoint URL, TLS policy, mount path, namespace,
// and SSRF allowlist settings without requiring Token or performing network I/O.
func ValidateOpenBaoConfig(cfg OpenBaoConfig) error {
	_, _, _, _, err := parseAndValidateOpenBaoConfig(cfg)
	return err
}

// NewOpenBaoClient builds a hardened OpenBao/Vault KV v2 HTTP client.
func NewOpenBaoClient(cfg OpenBaoConfig) (*OpenBaoClient, error) {
	baseURL, basePath, mount, allowedHosts, err := parseAndValidateOpenBaoConfig(cfg)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(cfg.Token)
	if token == "" || hasControlChars(token) {
		return nil, fmt.Errorf("%w: token must be non-empty without control characters", ErrOpenBaoConfig)
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultOpenBaoTimeout
	}
	var tlsCfg *tls.Config
	if cfg.TLSConfig != nil {
		if cfg.TLSConfig.InsecureSkipVerify {
			return nil, fmt.Errorf("%w: InsecureSkipVerify is prohibited", ErrOpenBaoConfig)
		}
		tlsCfg = cfg.TLSConfig.Clone()
		if tlsCfg.MinVersion < tls.VersionTLS12 {
			tlsCfg.MinVersion = tls.VersionTLS12
		}
	} else {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}

	resolver := &net.Resolver{}
	dialer := &net.Dialer{Timeout: timeout}
	allowPrivate := cfg.AllowPrivate
	allowLoopback := cfg.allowLoopbackForTest

	transport := &http.Transport{
		DisableKeepAlives:     true,
		Proxy:                 nil,
		TLSClientConfig:       tlsCfg,
		ResponseHeaderTimeout: timeout,
		DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
			if network != "tcp" && network != "tcp4" && network != "tcp6" {
				return nil, fmt.Errorf("%w: unsupported network %q", ErrOpenBaoSSRFBlocked, network)
			}
			host, port, sErr := net.SplitHostPort(addr)
			if sErr != nil {
				return nil, fmt.Errorf("%w: invalid address", ErrOpenBaoSSRFBlocked)
			}
			normHost := normalizeHost(host)
			if isAlwaysBlockedMetadataHost(normHost) {
				return nil, fmt.Errorf("%w: metadata host denied", ErrOpenBaoSSRFBlocked)
			}
			allowlisted := isAllowedHostEntry(allowedHosts, normHost, port)

			if literal, pErr := netip.ParseAddr(normHost); pErr == nil {
				if !isAllowedOpenBaoIP(literal, allowPrivate, allowlisted, allowLoopback) {
					return nil, fmt.Errorf("%w: destination IP denied", ErrOpenBaoSSRFBlocked)
				}
				return dialer.DialContext(dCtx, network, net.JoinHostPort(literal.Unmap().String(), port))
			}

			if !allowlisted && !allowPrivate && isDisallowedOpenBaoHostname(normHost, allowLoopback) {
				return nil, fmt.Errorf("%w: destination host denied", ErrOpenBaoSSRFBlocked)
			}
			if isLocalhostName(normHost) && !allowLoopback {
				return nil, fmt.Errorf("%w: loopback host denied", ErrOpenBaoSSRFBlocked)
			}

			ips, rErr := resolver.LookupNetIP(dCtx, "ip", normHost)
			if rErr != nil || len(ips) == 0 {
				return nil, fmt.Errorf("%w: unable to resolve host", ErrOpenBaoSSRFBlocked)
			}
			for _, ip := range ips {
				if !isAllowedOpenBaoIP(ip, allowPrivate, allowlisted, allowLoopback) {
					return nil, fmt.Errorf("%w: resolved IP denied", ErrOpenBaoSSRFBlocked)
				}
			}

			var lastErr error
			for _, ip := range ips {
				unmapped := ip.Unmap()
				if network == "tcp4" && !unmapped.Is4() {
					continue
				}
				if network == "tcp6" && !unmapped.Is6() {
					continue
				}
				conn, dErr := dialer.DialContext(dCtx, network, net.JoinHostPort(unmapped.String(), port))
				if dErr == nil {
					return conn, nil
				}
				lastErr = dErr
			}
			if lastErr == nil {
				return nil, fmt.Errorf("%w: no address matched network %s", ErrOpenBaoSSRFBlocked, network)
			}
			return nil, lastErr
		},
	}

	httpClient := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrOpenBaoRedirectBlocked
		},
	}

	return &OpenBaoClient{
		baseURL:              baseURL,
		basePath:             basePath,
		mount:                mount,
		namespace:            strings.TrimSpace(cfg.Namespace),
		token:                token,
		allowPrivate:         allowPrivate,
		allowedHosts:         allowedHosts,
		allowLoopbackForTest: allowLoopback,
		client:               httpClient,
	}, nil
}

// ReadKVv2 reads a KV v2 secret map from "<mount>/data/<secretPath>" without
// following redirects and without ever leaking the configured token in errors.
func (c *OpenBaoClient) ReadKVv2(ctx context.Context, secretPath string) (map[string]any, error) {
	if c == nil || c.client == nil || c.baseURL == nil {
		return nil, ErrOpenBaoConfig
	}
	if err := validateVaultPath(secretPath); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidSecretRef, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	reqPath := "/v1/" + c.mount + "/data/" + secretPath
	if c.basePath != "" {
		reqPath = "/" + c.basePath + reqPath
	}
	reqURL := &url.URL{
		Scheme: c.baseURL.Scheme,
		Host:   c.baseURL.Host,
		Path:   reqPath,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("openbao: build request failed: %s", scrubSecret(err.Error(), c.token))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Vault-Token", c.token)
	if c.namespace != "" {
		req.Header.Set("X-Vault-Namespace", c.namespace)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrOpenBaoRedirectBlocked) {
			return nil, ErrOpenBaoRedirectBlocked
		}
		if errors.Is(err, ErrOpenBaoSSRFBlocked) {
			return nil, fmt.Errorf("%w: request denied", ErrOpenBaoSSRFBlocked)
		}
		return nil, fmt.Errorf("openbao: request failed: %s", scrubSecret(err.Error(), c.token))
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxOpenBaoResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("openbao: read response failed: %s", scrubSecret(err.Error(), c.token))
	}
	if len(body) > MaxOpenBaoResponseBytes {
		return nil, ErrOpenBaoResponseTooLarge
	}

	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("%w: HTTP %d", ErrOpenBaoAuth, resp.StatusCode)
	case http.StatusNotFound:
		return nil, fmt.Errorf("%w: HTTP %d", ErrOpenBaoNotFound, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openbao: unexpected HTTP status %d", resp.StatusCode)
	}

	var envelope struct {
		Data struct {
			Data map[string]any `json:"data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.Data.Data == nil {
		return nil, ErrOpenBaoInvalidResponse
	}
	return envelope.Data.Data, nil
}

func parseAndValidateOpenBaoConfig(cfg OpenBaoConfig) (*url.URL, string, string, []string, error) {
	rawAddr := strings.TrimSpace(cfg.Address)
	if rawAddr == "" || hasControlOrWhitespace(rawAddr) || strings.Contains(rawAddr, `\`) {
		return nil, "", "", nil, fmt.Errorf("%w: address must be a valid HTTPS URL", ErrOpenBaoConfig)
	}
	u, err := url.Parse(rawAddr)
	if err != nil {
		return nil, "", "", nil, fmt.Errorf("%w: malformed address URL", ErrOpenBaoConfig)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && (!cfg.allowInsecureHTTPForTest || scheme != "http") {
		return nil, "", "", nil, fmt.Errorf("%w: HTTPS is required", ErrOpenBaoConfig)
	}
	if u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery ||
		strings.HasSuffix(rawAddr, "?") || strings.HasSuffix(rawAddr, "#") {
		return nil, "", "", nil, fmt.Errorf("%w: address must not include userinfo, query, or fragment", ErrOpenBaoConfig)
	}
	if u.Host == "" || strings.HasSuffix(u.Host, ":") {
		return nil, "", "", nil, fmt.Errorf("%w: address must include a valid host", ErrOpenBaoConfig)
	}
	port := u.Port()
	if port != "" {
		p, pErr := strconv.Atoi(port)
		if pErr != nil || p < 1 || p > 65535 {
			return nil, "", "", nil, fmt.Errorf("%w: port out of range", ErrOpenBaoConfig)
		}
	} else if scheme == "https" {
		port = "443"
	} else {
		port = "80"
	}

	if cfg.TLSConfig != nil && cfg.TLSConfig.InsecureSkipVerify {
		return nil, "", "", nil, fmt.Errorf("%w: InsecureSkipVerify is prohibited", ErrOpenBaoConfig)
	}

	mount := strings.TrimSpace(cfg.Mount)
	if mount == "" {
		mount = DefaultOpenBaoMount
	}
	if err := validateVaultPath(mount); err != nil {
		return nil, "", "", nil, fmt.Errorf("%w: invalid mount path", ErrOpenBaoConfig)
	}
	ns := strings.TrimSpace(cfg.Namespace)
	if len(ns) > 128 || hasControlChars(ns) {
		return nil, "", "", nil, fmt.Errorf("%w: invalid namespace", ErrOpenBaoConfig)
	}
	basePath := strings.Trim(u.Path, "/")
	if basePath != "" {
		if err := validateVaultPath(basePath); err != nil {
			return nil, "", "", nil, fmt.Errorf("%w: invalid base path", ErrOpenBaoConfig)
		}
	}

	allowedHosts, err := normalizeAllowedHosts(cfg.AllowedHosts)
	if err != nil {
		return nil, "", "", nil, err
	}

	normHost := normalizeHost(u.Hostname())
	if normHost == "" {
		return nil, "", "", nil, fmt.Errorf("%w: missing hostname", ErrOpenBaoConfig)
	}
	if isAlwaysBlockedMetadataHost(normHost) {
		return nil, "", "", nil, fmt.Errorf("%w: metadata host denied", ErrOpenBaoSSRFBlocked)
	}
	allowlisted := isAllowedHostEntry(allowedHosts, normHost, port)
	if literal, pErr := netip.ParseAddr(normHost); pErr == nil {
		if !isAllowedOpenBaoIP(literal, cfg.AllowPrivate, allowlisted, cfg.allowLoopbackForTest) {
			return nil, "", "", nil, fmt.Errorf("%w: destination IP denied", ErrOpenBaoSSRFBlocked)
		}
	} else {
		if isLocalhostName(normHost) && !cfg.allowLoopbackForTest {
			return nil, "", "", nil, fmt.Errorf("%w: loopback host denied", ErrOpenBaoSSRFBlocked)
		}
		if !allowlisted && !cfg.AllowPrivate && isDisallowedOpenBaoHostname(normHost, cfg.allowLoopbackForTest) {
			return nil, "", "", nil, fmt.Errorf("%w: destination host denied", ErrOpenBaoSSRFBlocked)
		}
	}

	cleanURL := &url.URL{
		Scheme: scheme,
		Host:   u.Host,
	}
	return cleanURL, basePath, mount, allowedHosts, nil
}

func normalizeAllowedHosts(entries []string) ([]string, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		cand := strings.TrimSpace(entry)
		if cand == "" {
			continue
		}
		if strings.Contains(cand, "*") || strings.ContainsAny(cand, "/\\?#@") || hasControlOrWhitespace(cand) {
			return nil, fmt.Errorf("%w: allowedHosts entry must be an exact host or host:port", ErrOpenBaoConfig)
		}
		if h, p, err := net.SplitHostPort(cand); err == nil {
			pNum, pErr := strconv.Atoi(p)
			nh := normalizeHost(h)
			if pErr != nil || pNum < 1 || pNum > 65535 || nh == "" {
				return nil, fmt.Errorf("%w: invalid allowedHosts entry", ErrOpenBaoConfig)
			}
			out = append(out, net.JoinHostPort(nh, p))
			continue
		}
		nh := normalizeHost(cand)
		if nh == "" {
			return nil, fmt.Errorf("%w: invalid allowedHosts entry", ErrOpenBaoConfig)
		}
		out = append(out, nh)
	}
	return out, nil
}

func isAllowedHostEntry(allowedHosts []string, host, port string) bool {
	if len(allowedHosts) == 0 || host == "" {
		return false
	}
	for _, entry := range allowedHosts {
		if h, p, err := net.SplitHostPort(entry); err == nil {
			if normalizeHost(h) == host && port != "" && p == port {
				return true
			}
			continue
		}
		if entry == host {
			return true
		}
	}
	return false
}

func isAllowedOpenBaoIP(addr netip.Addr, allowPrivate, allowlisted, allowLoopbackForTest bool) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsMulticast() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return false
	}
	if addr.Is4() {
		b := addr.As4()
		if b[0] == 0 {
			return false
		}
	}
	if addr == awsIPv6MetadataAddr || addr == alibabaMetadataAddr ||
		nat64WellKnownPrefix.Contains(addr) || nat64LocalPrefix.Contains(addr) {
		return false
	}
	if addr.IsLoopback() {
		return allowLoopbackForTest
	}
	if !allowPrivate && !allowlisted {
		if addr.IsPrivate() ||
			cgnatPrefix.Contains(addr) ||
			testNet1Prefix.Contains(addr) ||
			testNet2Prefix.Contains(addr) ||
			testNet3Prefix.Contains(addr) ||
			benchmarkPrefix.Contains(addr) {
			return false
		}
	}
	return true
}

func isAlwaysBlockedMetadataHost(host string) bool {
	switch host {
	case "metadata.google.internal", "metadata.goog", "metadata.azure.com":
		return true
	default:
		return false
	}
}

func isLocalhostName(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

func isDisallowedOpenBaoHostname(host string, allowLoopbackForTest bool) bool {
	if host == "" {
		return true
	}
	if isLocalhostName(host) {
		return !allowLoopbackForTest
	}
	return strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal")
}

func normalizeHost(host string) string {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	return strings.TrimSuffix(h, ".")
}

func isValidEnvVarName(name string) bool {
	if name == "" || len(name) > MaxSecretRefEnvLen {
		return false
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
		isDigit := ch >= '0' && ch <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func validateVaultPath(secretPath string) error {
	if secretPath == "" || len(secretPath) > MaxVaultPathLen {
		return errors.New("path must be 1..512 bytes")
	}
	if strings.HasPrefix(secretPath, "/") || strings.HasSuffix(secretPath, "/") {
		return errors.New("path must not start or end with '/'")
	}
	if strings.ContainsAny(secretPath, `\?#%`) || hasControlOrWhitespace(secretPath) {
		return errors.New("path contains disallowed characters")
	}
	segments := strings.Split(secretPath, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return errors.New("path must not contain empty or traversal segments")
		}
		for i := 0; i < len(seg); i++ {
			ch := seg[i]
			if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') ||
				ch == '-' || ch == '_' || ch == '.' {
				continue
			}
			return errors.New("path segment contains unsupported character")
		}
	}
	return nil
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func hasControlOrWhitespace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func scrubSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "[REDACTED]")
}

func mustParsePrefix(raw string) netip.Prefix {
	p, err := netip.ParsePrefix(raw)
	if err != nil {
		panic(err)
	}
	return p
}

func mustParseAddr(raw string) netip.Addr {
	a, err := netip.ParseAddr(raw)
	if err != nil {
		panic(err)
	}
	return a
}
