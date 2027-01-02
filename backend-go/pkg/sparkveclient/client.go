// Package sparkveclient provides the official stdlib-only Go SDK for the SparkVE-HyperVisor API.
package sparkveclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const maxResponseBytes = 16 << 20

// Config defines connection and authentication options for Client.
type Config struct {
	BaseURL string
	Token   string
	CAFile  string
	Timeout time.Duration
}

// Client calls sparkved REST endpoints over strict HTTPS/HTTP with TLS 1.2+ verification.
type Client struct {
	baseURL *url.URL
	token   string
	http    *http.Client
}

// APIError captures non-2xx HTTP responses returned by sparkved.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("sparkve api HTTP %d: %s", e.StatusCode, strings.TrimSpace(e.Body))
}

// New constructs a validated SparkVE API client. Embedded URL credentials are rejected.
func New(cfg Config) (*Client, error) {
	rawURL := strings.TrimSpace(cfg.BaseURL)
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("base URL must use http or https with a valid host")
	}
	if u.User != nil {
		return nil, errors.New("embedded URL credentials are forbidden; supply Config.Token")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(cfg.CAFile) != "" {
		pemData, readErr := os.ReadFile(cfg.CAFile) // #nosec G304 -- operator-supplied CA bundle path.
		if readErr != nil {
			return nil, fmt.Errorf("read CA bundle: %w", readErr)
		}
		pool, sysErr := x509.SystemCertPool()
		if sysErr != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, errors.New("no valid PEM certificates in CA bundle")
		}
		tlsCfg.RootCAs = pool
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Client{
		baseURL: u,
		token:   strings.TrimSpace(cfg.Token),
		http: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				TLSClientConfig:     tlsCfg,
				TLSHandshakeTimeout: 5 * time.Second,
				IdleConnTimeout:     30 * time.Second,
			},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// DoJSON sends an authenticated JSON request and decodes a 2xx response into out (if non-nil).
func (c *Client) DoJSON(ctx context.Context, method, path string, reqBody, out any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL.String()+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxResponseBytes {
		return errors.New("response exceeded 16 MiB limit")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{StatusCode: resp.StatusCode, Body: string(data)}
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// Health calls public GET /api/health.
func (c *Client) Health(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.DoJSON(ctx, http.MethodGet, "/api/health", nil, &out)
	return out, err
}

// Overview calls GET /api/cluster/overview.
func (c *Client) Overview(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.DoJSON(ctx, http.MethodGet, "/api/cluster/overview", nil, &out)
	return out, err
}

// DRSRecommendations calls GET /api/cluster/drs/recommendations.
func (c *Client) DRSRecommendations(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.DoJSON(ctx, http.MethodGet, "/api/cluster/drs/recommendations", nil, &out)
	return out, err
}

// AuditVerify calls GET /api/audit/verify.
func (c *Client) AuditVerify(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.DoJSON(ctx, http.MethodGet, "/api/audit/verify", nil, &out)
	return out, err
}

// VMAction executes a power lifecycle action (start, stop, force-stop, reboot, suspend, resume).
func (c *Client) VMAction(ctx context.Context, vmID, action string) error {
	cleanID := strings.TrimSpace(vmID)
	if cleanID == "" || strings.Contains(cleanID, "/") || strings.Contains(cleanID, "..") {
		return errors.New("invalid VM identifier")
	}
	return c.DoJSON(ctx, http.MethodPost, "/api/instances/"+url.PathEscape(cleanID)+"/action", map[string]string{"action": action}, nil)
}
