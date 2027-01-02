// Package main implements the sparkve-cli command-line client for sparkved.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/sparkve/sparkved/pkg/sparkveclient"
)

const (
	defaultBaseURL = "http://127.0.0.1:8080"
	cliVersion     = "0.15.0"
)

type cliConfig struct {
	baseURL string
	caFile  string
	rawJSON bool
	timeout time.Duration
}

func formatOutput(out io.Writer, raw []byte, compact bool) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if compact {
		_, err := fmt.Fprintf(out, "%s\n", trimmed)
		return err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, trimmed, "", "  "); err != nil {
		_, writeErr := fmt.Fprintf(out, "%s\n", trimmed)
		return writeErr
	}
	pretty.WriteByte('\n')
	_, err := out.Write(pretty.Bytes())
	return err
}

func writeUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage: sparkve-cli [flags] <command> [args]

Flags:
  --url URL          sparkved base URL (env: SPARKVE_URL, default: http://127.0.0.1:8080)
  --ca-file PATH     Optional PEM CA bundle for TLS verification (env: SPARKVE_CA_FILE)
  --raw              Emit compact single-line JSON output
  --timeout DUR      HTTP request timeout (default: 15s)

Authentication:
  Set SPARKVE_TOKEN in environment (tokens are never passed via CLI flags).

Commands:
  version            Print sparkve-cli version
  health             GET /api/health
  overview           GET /api/cluster/overview
  nodes              List cluster nodes from /api/cluster/overview
  vms                GET /api/instances
  vm <op> <id>       op: start | stop | force-stop | reboot | suspend | resume | delete
  storages           GET /api/storages
  networks           GET /api/networks
  firewall           GET /api/firewall/rules
  snapshots          GET /api/snapshots/policies
  backups            GET /api/backups
  capabilities       GET /api/meta/capabilities
  audit-verify       GET /api/audit/verify
  db-status          GET /api/system/db-status
  reconcile          GET /api/cluster/reconcile
  smart              GET /api/host/smart
  outbox             GET /api/system/outbox
  siem-export        GET /api/audit/siem-export
  db-entities        GET /api/system/db-entities
  pending-updates    GET /api/system/updates/pending
  mfa-status         GET /api/auth/mfa/status
  vfio-xml <bdf>     POST /api/host/vfio-xml
  lxc-list           GET /api/lxc/containers
  storage-discovery  GET /api/storage/discovery
  network-runtime    GET /api/network/runtime
  orch-runtime <k>   GET /api/orchestrators/<k>/runtime
  support-bundle     Build redacted local diagnostic .tar.gz (--out PATH)
  cluster promote    Emit dry-run Standalone->Cluster plan (--mode=2node-arbiter|3node)
  lock force-unlock  Emit audited lock force-unlock payload (<vmid>, --dry-run default)`)
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sparkve-cli", flag.ContinueOnError)
	fs.SetOutput(stderr)

	cfg := cliConfig{}
	fs.StringVar(&cfg.baseURL, "url", getenv("SPARKVE_URL"), "sparkved base URL")
	fs.StringVar(&cfg.caFile, "ca-file", getenv("SPARKVE_CA_FILE"), "PEM CA bundle path")
	fs.BoolVar(&cfg.rawJSON, "raw", false, "compact JSON output")
	fs.DurationVar(&cfg.timeout, "timeout", 15*time.Second, "HTTP request timeout")
	fs.Usage = func() { writeUsage(stderr) }

	if err := fs.Parse(args); err != nil {
		return 2
	}
	cmdArgs := fs.Args()
	if len(cmdArgs) == 0 {
		writeUsage(stderr)
		return 2
	}
	cmd := cmdArgs[0]
	if cmd == "version" {
		_, _ = fmt.Fprintf(stdout, "sparkve-cli v%s\n", cliVersion)
		return 0
	}
	if cmd == "support-bundle" {
		return runSupportBundle(cmdArgs[1:], getenv, cfg.rawJSON, stdout, stderr)
	}
	if cmd == "cluster" {
		return runClusterCommand(cmdArgs[1:], cfg.rawJSON, stdout, stderr)
	}
	if cmd == "lock" {
		lockEnv := func(k string) string {
			if k == "SPARKVE_URL" && strings.TrimSpace(cfg.baseURL) != "" {
				return cfg.baseURL
			}
			if k == "SPARKVE_CA_FILE" && strings.TrimSpace(cfg.caFile) != "" {
				return cfg.caFile
			}
			return getenv(k)
		}
		return runLockCommand(cmdArgs[1:], lockEnv, cfg.rawJSON, stdout, stderr)
	}

	baseURL := strings.TrimSpace(cfg.baseURL)
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	if cfg.timeout <= 0 {
		cfg.timeout = 15 * time.Second
	}
	client, err := sparkveclient.New(sparkveclient.Config{
		BaseURL: baseURL,
		Token:   getenv("SPARKVE_TOKEN"),
		CAFile:  cfg.caFile,
		Timeout: cfg.timeout,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	method := http.MethodGet
	apiPath := ""
	var body any
	projectNodes := false

	switch cmd {
	case "health":
		apiPath = "/api/health"
	case "overview":
		apiPath = "/api/cluster/overview"
	case "nodes":
		apiPath = "/api/cluster/overview"
		projectNodes = true
	case "vms":
		apiPath = "/api/instances"
	case "storages":
		apiPath = "/api/storages"
	case "networks":
		apiPath = "/api/networks"
	case "firewall":
		apiPath = "/api/firewall/rules"
	case "snapshots":
		apiPath = "/api/snapshots/policies"
	case "backups":
		apiPath = "/api/backups"
	case "capabilities":
		apiPath = "/api/meta/capabilities"
	case "audit-verify":
		apiPath = "/api/audit/verify"
	case "db-status":
		apiPath = "/api/system/db-status"
	case "reconcile":
		apiPath = "/api/cluster/reconcile"
	case "smart":
		apiPath = "/api/host/smart"
	case "outbox":
		apiPath = "/api/system/outbox"
	case "siem-export":
		apiPath = "/api/audit/siem-export"
	case "db-entities":
		apiPath = "/api/system/db-entities"
	case "pending-updates":
		apiPath = "/api/system/updates/pending"
	case "mfa-status":
		apiPath = "/api/auth/mfa/status"
	case "lxc-list":
		apiPath = "/api/lxc/containers"
	case "storage-discovery":
		apiPath = "/api/storage/discovery"
	case "network-runtime":
		apiPath = "/api/network/runtime"
	case "orch-runtime":
		if len(cmdArgs) != 2 {
			_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli orch-runtime <docker|podman|vagrant|kubernetes>")
			return 2
		}
		apiPath = "/api/orchestrators/" + url.PathEscape(strings.TrimSpace(cmdArgs[1])) + "/runtime"
	case "vfio-xml":
		if len(cmdArgs) != 2 {
			_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli vfio-xml <0000:xx:yy.z>")
			return 2
		}
		method = http.MethodPost
		apiPath = "/api/host/vfio-xml"
		body = map[string]any{"bdf": strings.TrimSpace(cmdArgs[1]), "hideRom": true}
	case "vm":
		if len(cmdArgs) != 3 {
			_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli vm <start|stop|force-stop|reboot|suspend|resume|delete> <id>")
			return 2
		}
		op, vmID := cmdArgs[1], strings.TrimSpace(cmdArgs[2])
		if vmID == "" || strings.Contains(vmID, "/") || strings.Contains(vmID, "..") {
			_, _ = fmt.Fprintln(stderr, "error: invalid VM identifier")
			return 2
		}
		escaped := url.PathEscape(vmID)
		switch op {
		case "start", "stop", "force-stop", "reboot", "suspend", "resume":
			method = http.MethodPost
			apiPath = "/api/instances/" + escaped + "/action"
			body = map[string]string{"action": op}
		case "delete":
			method = http.MethodDelete
			apiPath = "/api/instances/" + escaped
		default:
			_, _ = fmt.Fprintf(stderr, "error: unsupported vm operation %q\n", op)
			return 2
		}
	default:
		_, _ = fmt.Fprintf(stderr, "error: unknown command %q\n", cmd)
		writeUsage(stderr)
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	defer cancel()
	var respRaw json.RawMessage
	err = client.DoJSON(ctx, method, apiPath, body, &respRaw)
	var apiErr *sparkveclient.APIError
	if errors.As(err, &apiErr) {
		if fmtErr := formatOutput(stdout, []byte(apiErr.Body), cfg.rawJSON); fmtErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: failed to format output: %v\n", fmtErr)
			return 1
		}
		_, _ = fmt.Fprintf(stderr, "error: server returned HTTP %d\n", apiErr.StatusCode)
		return 1
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: request failed: %v\n", err)
		return 1
	}

	respBody := []byte(respRaw)
	if projectNodes {
		var env struct {
			Nodes json.RawMessage `json:"nodes"`
		}
		if json.Unmarshal(respBody, &env) == nil && len(env.Nodes) > 0 {
			respBody = env.Nodes
		}
	}

	if err := formatOutput(stdout, respBody, cfg.rawJSON); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to format output: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}
