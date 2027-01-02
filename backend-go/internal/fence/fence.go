// Package fence implements IPMI argv builders, Redfish v1 HTTPS power control, watchdog probes,
// and HA failover ordering (HA-01 / HA-03). Zero hardcoded BMC credentials.
package fence

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	validHost                 = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,126}$`)
	validSysID                = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)
	validRedfishEnvName       = regexp.MustCompile(`^[A-Z0-9_]+$`)
	allowedRedfishEnvPrefixes = []string{"SPARKVE_BMC_", "REDFISH_", "IPMI_"}
)

// validateRedfishEnvRef restricts env: secretRef lookups to dedicated BMC/Redfish/IPMI variables.
func validateRedfishEnvRef(secretRef string) (string, error) {
	name := strings.TrimPrefix(secretRef, "env:")
	if !validRedfishEnvName.MatchString(name) {
		return "", errors.New("env secretRef name must match ^[A-Z0-9_]+$")
	}
	for _, prefix := range allowedRedfishEnvPrefixes {
		if strings.HasPrefix(name, prefix) && len(name) > len(prefix) {
			return name, nil
		}
	}
	return "", errors.New("env secretRef must use SPARKVE_BMC_, REDFISH_, or IPMI_ prefix")
}

// RedfishRequest specifies a Redfish ComputerSystem.Reset action over HTTPS.
type RedfishRequest struct {
	Endpoint  string `json:"endpoint"`
	SystemID  string `json:"systemId"`
	ResetType string `json:"resetType"` // GracefulRestart | ForceRestart | ForceOff | On
	SecretRef string `json:"secretRef"` // env:VAR_NAME or vault:path only
}

// FailoverMember represents an HA-protected VM for priority-ordered recovery planning.
type FailoverMember struct {
	VMID     string `json:"vmId"`
	Priority int    `json:"priority"`
	Order    int    `json:"order"`
}

// BuildIPMICommand constructs a shell-free ipmitool chassis power command using IPMI_PASSWORD env.
func BuildIPMICommand(bmcHost, username, op string) ([]string, error) {
	host := strings.TrimSpace(bmcHost)
	if !validHost.MatchString(host) || strings.Contains(host, "..") {
		return nil, errors.New("invalid BMC hostname or IP")
	}
	user := strings.TrimSpace(username)
	if user == "" || strings.ContainsAny(user, "\r\n\x00 ") {
		return nil, errors.New("invalid BMC username")
	}
	switch op {
	case "status", "off", "on", "reset", "cycle":
	default:
		return nil, errors.New("unsupported IPMI power operation")
	}
	return []string{"ipmitool", "-I", "lanplus", "-H", host, "-U", user, "-E", "chassis", "power", op}, nil
}

// ValidateRedfishRequest enforces HTTPS, no embedded credentials, and env:/vault: secretRef only.
func ValidateRedfishRequest(req RedfishRequest) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(req.Endpoint))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("redfish endpoint must use https:// without embedded credentials")
	}
	if strings.HasPrefix(req.SecretRef, "env:") {
		if _, err := validateRedfishEnvRef(req.SecretRef); err != nil {
			return nil, err
		}
	} else if !strings.HasPrefix(req.SecretRef, "vault:") {
		return nil, errors.New("secretRef must use env: or vault: scheme")
	}
	switch req.ResetType {
	case "GracefulRestart", "ForceRestart", "ForceOff", "On":
	default:
		return nil, errors.New("invalid Redfish ResetType")
	}
	return u, nil
}

// ExecuteRedfishReset sends an authenticated Redfish v1 ComputerSystem.Reset POST over TLS 1.2+.
func ExecuteRedfishReset(ctx context.Context, req RedfishRequest) (int, error) {
	u, err := ValidateRedfishRequest(req)
	if err != nil {
		return 0, err
	}
	sysID := strings.TrimSpace(req.SystemID)
	if sysID == "" {
		sysID = "1"
	}
	if !validSysID.MatchString(sysID) {
		return 0, errors.New("invalid Redfish systemId")
	}
	// Match both host[:port] and systemId against operator allowlists so zero request-tainted fields enter the URL.
	allowedRaw := strings.TrimSpace(os.Getenv("SPARKVE_REDFISH_ALLOWED_HOSTS"))
	if allowedRaw == "" {
		return 0, errors.New("SPARKVE_REDFISH_ALLOWED_HOSTS not configured; Redfish reset disabled")
	}
	matchedHost := ""
	matchedPort := "443"
	for _, entry := range strings.Split(allowedRaw, ",") {
		cand := strings.TrimSpace(entry)
		if cand == "" {
			continue
		}
		h, p := cand, "443"
		if splitH, splitP, splitErr := net.SplitHostPort(cand); splitErr == nil {
			h, p = splitH, splitP
		}
		if strings.EqualFold(h, u.Hostname()) {
			matchedHost = h
			matchedPort = p
			break
		}
	}
	if matchedHost == "" {
		return 0, errors.New("redfish target host is not in SPARKVE_REDFISH_ALLOWED_HOSTS")
	}
	allowedSysRaw := strings.TrimSpace(os.Getenv("SPARKVE_REDFISH_SYSTEM_IDS"))
	if allowedSysRaw == "" {
		allowedSysRaw = "1,System.Embedded.1"
	}
	matchedSysID := ""
	for _, entry := range strings.Split(allowedSysRaw, ",") {
		cand := strings.TrimSpace(entry)
		if cand != "" && cand == sysID {
			matchedSysID = cand
			break
		}
	}
	if matchedSysID == "" {
		return 0, errors.New("redfish systemId is not in SPARKVE_REDFISH_SYSTEM_IDS")
	}
	if !strings.HasPrefix(req.SecretRef, "env:") {
		return 0, errors.New("vault secretRef resolution requires external Vault agent")
	}
	envName, err := validateRedfishEnvRef(req.SecretRef)
	if err != nil {
		return 0, err
	}
	token := strings.TrimSpace(os.Getenv(envName))
	if token == "" {
		return 0, errors.New("referenced environment secret is empty")
	}
	safeReset := ""
	switch req.ResetType {
	case "GracefulRestart":
		safeReset = "GracefulRestart"
	case "ForceRestart":
		safeReset = "ForceRestart"
	case "ForceOff":
		safeReset = "ForceOff"
	case "On":
		safeReset = "On"
	default:
		return 0, errors.New("invalid Redfish ResetType")
	}
	body, err := json.Marshal(map[string]string{"ResetType": safeReset})
	if err != nil {
		return 0, err
	}
	safeURL := &url.URL{
		Scheme: "https",
		Host:   net.JoinHostPort(matchedHost, matchedPort),
		Path:   "/redfish/v1/Systems/" + matchedSysID + "/Actions/ComputerSystem.Reset",
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, safeURL.String(), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(httpReq) // #nosec G704 -- HTTPS-only validated Redfish BMC endpoint, no redirects.
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode, nil
}

// ProbeWatchdogDevice checks whether a Linux hardware/software watchdog device is exposed.
func ProbeWatchdogDevice() (bool, string) {
	for _, dev := range []string{"/dev/watchdog0", "/dev/watchdog"} {
		if _, err := os.Stat(dev); err == nil {
			return true, dev
		}
	}
	return false, ""
}

// PlanFailoverOrder sorts HA workloads by start order ascending, then priority descending.
func PlanFailoverOrder(members []FailoverMember) []FailoverMember {
	out := append([]FailoverMember(nil), members...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		return out[i].VMID < out[j].VMID
	})
	return out
}
