// Package main implements the sparkved-helper privileged Unix-socket RPC daemon.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/sparkve/sparkved/internal/helperproto"
)

const (
	defaultDockerSocket  = "/run/docker.sock"
	defaultPodmanSocket  = "/run/podman/podman.sock"
	maxOrchResponseBytes = 512 * 1024
	orchCacheTTL         = 5 * time.Minute
)

var (
	dockerIDRe             = regexp.MustCompile(`^[a-f0-9]{12,64}$`)
	dockerContainerJSONRe  = regexp.MustCompile(`^/containers/([a-f0-9]{12,64})/json$`)
	dockerContainerStatsRe = regexp.MustCompile(`^/containers/([a-f0-9]{12,64})/stats$`)
	absHostPathRe          = regexp.MustCompile(`(?m)(^|[\s'":=,(])(/[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]*)+)`)
	sensitiveLabelExact    = map[string]bool{
		"key": true, "pwd": true, "sig": true, "dsn": true, "jwt": true, "auth": true,
	}
	sensitiveLabelSubstrings = []string{
		"secret", "password", "passwd", "token", "api_key", "apikey", "api-key",
		"private_key", "privatekey", "private-key", "access_key", "accesskey",
		"secret_key", "secretkey", "client_secret", "bearer", "credential",
		"cookie", "session", "ssh_key", "gpg_key", "signing_key", "encryption_key",
		"tls_key", "authorization", "webhook", "cert",
	}
)

type orchCache struct {
	mu        sync.RWMutex
	ttl       time.Duration
	now       func() time.Time
	group     singleflight.Group
	value     map[string]any
	expiresAt time.Time
	hasValue  bool
}

func newOrchCache(ttl time.Duration) *orchCache {
	if ttl <= 0 {
		ttl = orchCacheTTL
	}
	return &orchCache{ttl: ttl, now: time.Now}
}

func (c *orchCache) getOrLoad(ctx context.Context, key string, loader func(context.Context) (map[string]any, error)) (map[string]any, error) {
	c.mu.RLock()
	if c.hasValue && c.now().Before(c.expiresAt) {
		val := c.value
		c.mu.RUnlock()
		return val, nil
	}
	c.mu.RUnlock()

	ch := c.group.DoChan(key, func() (any, error) {
		c.mu.RLock()
		if c.hasValue && c.now().Before(c.expiresAt) {
			val := c.value
			c.mu.RUnlock()
			return val, nil
		}
		c.mu.RUnlock()

		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		val, err := loader(loadCtx)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.value = val
		c.hasValue = true
		c.expiresAt = c.now().Add(c.ttl)
		c.mu.Unlock()
		return val, nil
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		val, ok := res.Val.(map[string]any)
		if !ok {
			return nil, errors.New("unexpected orchestrator cache value")
		}
		return val, nil
	}
}

func resolveVagrantAllowlist() []string {
	raw := strings.TrimSpace(os.Getenv("SPARKVE_VAGRANT_HOME_ALLOWLIST"))
	if raw == "" {
		return []string{"/var/lib/vagrant", "/var/lib/sparkve/vagrant"}
	}
	out := make([]string, 0)
	for _, item := range strings.Split(raw, ":") {
		item = strings.TrimSpace(item)
		if item == "" || !filepath.IsAbs(item) {
			continue
		}
		clean := filepath.Clean(item)
		if clean == "/" || strings.ContainsRune(clean, 0) {
			continue
		}
		out = append(out, clean)
	}
	if len(out) == 0 {
		return []string{"/var/lib/vagrant", "/var/lib/sparkve/vagrant"}
	}
	return out
}

func validateDockerProbePath(rawPath, container string) (string, error) {
	c := strings.TrimSpace(container)
	if c != "" && !dockerIDRe.MatchString(c) {
		return "", errors.New("container id must match ^[a-f0-9]{12,64}$")
	}

	raw := strings.TrimSpace(rawPath)
	if raw == "" {
		if c != "" {
			return "/containers/" + c + "/json", nil
		}
		return "/info", nil
	}
	if len(raw) > 256 || !strings.HasPrefix(raw, "/") {
		return "", errors.New("orch.probe path must be a relative allowlisted API path starting with '/'")
	}
	if strings.ContainsAny(raw, " \t\r\n\x00\\%#") || strings.Contains(raw, "..") || strings.Contains(raw, "//") {
		return "", errors.New("orch.probe path contains forbidden characters")
	}

	pathOnly, query, hasQuery := strings.Cut(raw, "?")
	switch pathOnly {
	case "/info", "/swarm", "/nodes", "/system/df", "/images/json":
		if hasQuery {
			return "", fmt.Errorf("query parameters are not permitted on %s", pathOnly)
		}
		return pathOnly, nil
	case "/containers/json":
		if !hasQuery || query == "all=1" || query == "all=true" || query == "all=false" {
			return raw, nil
		}
		return "", errors.New("unsupported query parameter on /containers/json")
	}

	if m := dockerContainerJSONRe.FindStringSubmatch(pathOnly); m != nil {
		if hasQuery {
			return "", errors.New("query parameters are not permitted on container inspect path")
		}
		if c != "" && c != m[1] {
			return "", errors.New("container id mismatch with probe path")
		}
		return pathOnly, nil
	}

	if m := dockerContainerStatsRe.FindStringSubmatch(pathOnly); m != nil {
		if !hasQuery || query != "stream=false" {
			return "", errors.New("container stats probe requires exact query ?stream=false")
		}
		if c != "" && c != m[1] {
			return "", errors.New("container id mismatch with probe path")
		}
		return raw, nil
	}

	return "", fmt.Errorf("orch.probe path %q is not in read-only GET allowlist", pathOnly)
}

func isSensitiveLabelKey(k string) bool {
	low := strings.ToLower(strings.TrimSpace(k))
	for _, sub := range sensitiveLabelSubstrings {
		if strings.Contains(low, sub) {
			return true
		}
	}
	tokens := strings.FieldsFunc(low, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == ':' || r == '/'
	})
	for _, tok := range tokens {
		if sensitiveLabelExact[tok] {
			return true
		}
	}
	return false
}

func redactLabelsMap(m map[string]any) {
	for k := range m {
		if isSensitiveLabelKey(k) {
			delete(m, k)
		}
	}
}

func redactOrchJSON(v any) any {
	switch node := v.(type) {
	case []any:
		for i, item := range node {
			node[i] = redactOrchJSON(item)
		}
		return node
	case map[string]any:
		for k, val := range node {
			low := strings.ToLower(k)
			if low == "labels" {
				if lm, ok := val.(map[string]any); ok {
					redactLabelsMap(lm)
					continue
				}
			}
			if low == "config" || low == "containerconfig" || low == "containerspec" {
				if cm, ok := val.(map[string]any); ok {
					for ck := range cm {
						if strings.EqualFold(ck, "env") {
							delete(cm, ck)
						}
					}
				}
			}
			if low == "env" {
				if _, isSlice := val.([]any); isSlice {
					delete(node, k)
					continue
				}
				if _, isMap := val.(map[string]any); isMap {
					delete(node, k)
					continue
				}
			}
			node[k] = redactOrchJSON(val)
		}
		return node
	default:
		return v
	}
}

func probeUnixHTTPGet(ctx context.Context, sockPath, apiPath string) (any, error) {
	if _, err := os.Stat(sockPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("NOT_CONFIGURED: socket %s not present", sockPath)
		}
		return nil, err
	}

	transport := &http.Transport{
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: 5 * time.Second,
		DialContext: func(dCtx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(dCtx, "unix", sockPath)
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   6 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Strictly HTTP GET only against validated allowlist path over local Unix socket.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+apiPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ORCH_UNAVAILABLE: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOrchResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxOrchResponseBytes {
		return nil, errors.New("orchestrator response exceeded maximum allowed size")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("orchestrator socket returned HTTP %d", resp.StatusCode)
	}

	var decoded any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, errors.New("orchestrator socket returned invalid JSON")
	}
	return redactOrchJSON(decoded), nil
}

func validateVagrantHome(home string, allowlist []string) (string, error) {
	home = strings.TrimSpace(home)
	if home == "" {
		return "", errors.New("NOT_CONFIGURED: VAGRANT_HOME is not set")
	}
	if !filepath.IsAbs(home) || strings.ContainsRune(home, 0) {
		return "", errors.New("FORBIDDEN: VAGRANT_HOME must be an absolute path")
	}
	clean := filepath.Clean(home)
	resolved := clean
	if eval, err := filepath.EvalSymlinks(clean); err == nil {
		resolved = eval
	}
	for _, allowed := range allowlist {
		allowedClean := filepath.Clean(allowed)
		if eval, err := filepath.EvalSymlinks(allowedClean); err == nil {
			allowedClean = eval
		}
		if resolved == allowedClean || strings.HasPrefix(resolved, allowedClean+string(os.PathSeparator)) {
			return resolved, nil
		}
	}
	return "", errors.New("FORBIDDEN: VAGRANT_HOME is outside allowlist")
}

func stripAbsoluteHostPaths(s string) string {
	return absHostPathRe.ReplaceAllStringFunc(s, func(match string) string {
		if strings.HasPrefix(match, "://") {
			return match
		}
		if len(match) > 0 && match[0] != '/' {
			prefix := match[:1]
			rest := match[1:]
			if prefix == ":" && strings.HasPrefix(rest, "//") {
				return match
			}
			return prefix + "<redacted-path>"
		}
		return "<redacted-path>"
	})
}

func (s *helperServer) handleOrchProbe(ctx context.Context, req helperproto.Request) helperproto.Response {
	if len(bytes.TrimSpace(req.Params)) == 0 {
		return errResponse(req.ID, "INVALID_ARGUMENT", "orch.probe requires params")
	}
	var p helperproto.OrchProbeParams
	if err := helperproto.DecodeStrict(bytes.NewReader(req.Params), &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid orch.probe params: %v", err))
	}

	kind := strings.ToLower(strings.TrimSpace(p.Kind))
	switch kind {
	case "docker", "podman":
		apiPath, err := validateDockerProbePath(p.Path, p.Container)
		if err != nil {
			return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
		}
		sock := s.dockerSock
		if kind == "podman" {
			sock = s.podmanSock
		}
		data, err := probeUnixHTTPGet(ctx, sock, apiPath)
		if err != nil {
			code := "ORCH_ERROR"
			msg := err.Error()
			switch {
			case strings.HasPrefix(msg, "NOT_CONFIGURED: "):
				code = "NOT_CONFIGURED"
				msg = strings.TrimPrefix(msg, "NOT_CONFIGURED: ")
			case strings.HasPrefix(msg, "ORCH_UNAVAILABLE: "):
				code = "ORCH_UNAVAILABLE"
				msg = strings.TrimPrefix(msg, "ORCH_UNAVAILABLE: ")
			}
			return errResponse(req.ID, code, msg)
		}
		return okResponse(req.ID, map[string]any{
			"kind": kind,
			"path": apiPath,
			"data": data,
		})

	case "vagrant":
		if strings.TrimSpace(p.Path) != "" || strings.TrimSpace(p.Container) != "" {
			return errResponse(req.ID, "INVALID_ARGUMENT", "vagrant probe does not accept path or container arguments")
		}
		vagrantHome, err := validateVagrantHome(os.Getenv("VAGRANT_HOME"), s.vagrantAllow)
		if err != nil {
			code := "FORBIDDEN"
			msg := err.Error()
			if strings.HasPrefix(msg, "NOT_CONFIGURED: ") {
				code = "NOT_CONFIGURED"
				msg = strings.TrimPrefix(msg, "NOT_CONFIGURED: ")
			} else {
				msg = strings.TrimPrefix(msg, "FORBIDDEN: ")
			}
			return errResponse(req.ID, code, msg)
		}
		result, err := s.vagrantCache.getOrLoad(ctx, "vagrant:"+vagrantHome, func(loadCtx context.Context) (map[string]any, error) {
			bin, bErr := resolveFixedBinary("/usr/bin/vagrant", "/usr/local/bin/vagrant")
			if bErr != nil {
				return nil, errors.New("NOT_CONFIGURED: vagrant binary is not installed on this host")
			}
			env := []string{
				"PATH=/usr/local/bin:/usr/bin:/bin",
				"LC_ALL=C",
				"VAGRANT_HOME=" + vagrantHome,
				"VAGRANT_CHECKPOINT_DISABLE=1",
				"VAGRANT_DISABLE_STRICT_DEPENDENCY_ENFORCEMENT=1",
			}
			stdout, stderr, runErr := runFixedCommand(loadCtx, 8*time.Second, env, bin, "global-status")
			if runErr != nil {
				return nil, fmt.Errorf("ORCH_UNAVAILABLE: %s", stripAbsoluteHostPaths(firstNonEmpty(string(stderr), "vagrant global-status failed")))
			}
			return map[string]any{
				"kind":   "vagrant",
				"output": stripAbsoluteHostPaths(strings.TrimSpace(string(stdout))),
			}, nil
		})
		if err != nil {
			code := "ORCH_ERROR"
			msg := err.Error()
			switch {
			case strings.HasPrefix(msg, "NOT_CONFIGURED: "):
				code = "NOT_CONFIGURED"
				msg = strings.TrimPrefix(msg, "NOT_CONFIGURED: ")
			case strings.HasPrefix(msg, "ORCH_UNAVAILABLE: "):
				code = "ORCH_UNAVAILABLE"
				msg = strings.TrimPrefix(msg, "ORCH_UNAVAILABLE: ")
			}
			return errResponse(req.ID, code, msg)
		}
		return okResponse(req.ID, result)

	case "kubernetes":
		if strings.TrimSpace(p.Path) != "" || strings.TrimSpace(p.Container) != "" {
			return errResponse(req.ID, "INVALID_ARGUMENT", "kubernetes probe does not accept path or container arguments")
		}
		return errResponse(req.ID, "NOT_CONFIGURED", "kubernetes probe is not yet configured in sparkved-helper")

	default:
		return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("unsupported orchestrator kind %q", p.Kind))
	}
}
