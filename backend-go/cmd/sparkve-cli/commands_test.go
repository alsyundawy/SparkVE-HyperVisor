package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLISupportBundleWritesRedactedTarGz(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "diag.tar.gz")

	secretToken := "svs_test_secret_token_do_not_leak"
	pgPass := "UnitTestDbPass99"
	env := func(k string) string {
		switch k {
		case "SPARKVE_MODE":
			return "standalone"
		case "SPARKVE_TOKEN":
			return secretToken
		case "SPARKVE_DATABASE_URL":
			return "postgres://sparkve:" + pgPass + "@198.51.100.10:5432/sparkve"
		default:
			return ""
		}
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"support-bundle", "--out", outPath}, env, &out, &errBuf)
	if code != 0 {
		t.Fatalf("support-bundle failed: code=%d stderr=%q stdout=%q", code, errBuf.String(), out.String())
	}

	var res supportBundleResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("invalid manifest JSON: %v\nraw=%s", err, out.String())
	}
	if res.Out != outPath || len(res.Manifest.Entries) < 4 {
		t.Fatalf("unexpected support bundle result: %+v", res)
	}

	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("open bundle: %v", err)
	}
	defer func() { _ = f.Close() }()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer func() { _ = gzr.Close() }()

	tr := tar.NewReader(gzr)
	entries := make(map[string]string)
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			t.Fatalf("tar next: %v", nextErr)
		}
		body, readErr := io.ReadAll(tr)
		if readErr != nil {
			t.Fatalf("read tar entry %q: %v", hdr.Name, readErr)
		}
		entries[hdr.Name] = string(body)
	}

	envEntry, ok := entries["meta/env-flags.txt"]
	if !ok {
		t.Fatalf("missing meta/env-flags.txt in archive")
	}
	if strings.Contains(envEntry, secretToken) || strings.Contains(envEntry, pgPass) || strings.Contains(envEntry, "198.51.100.10") {
		t.Fatalf("secret leaked in meta/env-flags.txt: %q", envEntry)
	}
	if !strings.Contains(envEntry, "SPARKVE_MODE=standalone") || !strings.Contains(envEntry, "SPARKVE_TOKEN present=true") {
		t.Fatalf("expected allowlisted env metadata in meta/env-flags.txt: %q", envEntry)
	}
	if _, ok := entries["meta/cli.json"]; !ok {
		t.Fatalf("missing meta/cli.json in archive")
	}
}

func TestCLISupportBundleRejectsBadPaths(t *testing.T) {
	dir := t.TempDir()
	noopEnv := func(string) string { return "" }

	cases := [][]string{
		{"support-bundle"},
		{"support-bundle", "--out", dir},
		{"support-bundle", "--out", filepath.Join(dir, "missing-dir", "bundle.tar.gz")},
		{"support-bundle", "--out", filepath.Join(dir, "ok.tar.gz"), "extra-arg"},
	}
	for _, args := range cases {
		var out, errBuf bytes.Buffer
		if code := run(args, noopEnv, &out, &errBuf); code != 2 {
			t.Errorf("args=%v expected exit 2, got %d (stderr=%q)", args, code, errBuf.String())
		}
	}
}

func TestCLIClusterPromotePlansAndGuards(t *testing.T) {
	noopEnv := func(string) string { return "" }

	var out, errBuf bytes.Buffer
	code := run([]string{
		"cluster", "promote",
		"--mode=2node-arbiter",
		"--cluster-name", "lab-ha",
		"--node-name", "sve-node-01",
		"--node-ip", "198.51.100.11",
		"--arbiter-ip", "198.51.100.13",
		"--interface", "ens224",
	}, noopEnv, &out, &errBuf)
	if code != 0 {
		t.Fatalf("2node-arbiter plan failed: code=%d stderr=%q", code, errBuf.String())
	}

	var plan clusterPromotePlan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("decode 2node-arbiter plan: %v\nraw=%s", err, out.String())
	}
	if !plan.DryRun || plan.Mode != promoteMode2NodeArbiter || plan.ArbiterIP != "198.51.100.13" {
		t.Fatalf("unexpected 2node-arbiter plan header: %+v", plan)
	}
	joined := out.String()
	for _, must := range []string{"arbiter-qnetd", "arbiter-etcd-witness", "two_node: 0", "ffsplit", "5403", "libvirt-guests-disable", "patroni-init"} {
		if !strings.Contains(joined, must) {
			t.Errorf("2node-arbiter plan missing %q", must)
		}
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"--raw", "cluster", "promote", "--mode=3node"}, noopEnv, &out, &errBuf)
	if code != 0 {
		t.Fatalf("3node plan failed: code=%d stderr=%q", code, errBuf.String())
	}
	if strings.Contains(strings.TrimSpace(out.String()), "\n") {
		t.Fatalf("expected compact single-line JSON with --raw, got %q", out.String())
	}
	if strings.Contains(out.String(), "arbiter-qnetd") || !strings.Contains(out.String(), "21.2") {
		t.Fatalf("unexpected 3node plan body: %q", out.String())
	}

	badCases := [][]string{
		{"cluster"},
		{"cluster", "destroy"},
		{"cluster", "promote"},
		{"cluster", "promote", "--mode=invalid"},
		{"cluster", "promote", "--mode=3node", "--arbiter-ip", "198.51.100.13"},
		{"cluster", "promote", "--mode=3node", "--dry-run=false"},
		{"cluster", "promote", "--mode=3node", "--interface", "bad;iface"},
		{"cluster", "promote", "--mode=3node", "--node-ip", "not-an-ip"},
	}
	for _, args := range badCases {
		out.Reset()
		errBuf.Reset()
		if got := run(args, noopEnv, &out, &errBuf); got != 2 {
			t.Errorf("args=%v expected exit 2, got %d (stderr=%q)", args, got, errBuf.String())
		}
	}
}

func TestCLILockForceUnlockDryRunAuditAndGuards(t *testing.T) {
	secretToken := "svs_lock_test_secret_never_emit"
	env := func(k string) string {
		switch k {
		case "USER":
			return "ops-admin"
		case "SPARKVE_TOKEN":
			return secretToken
		default:
			return ""
		}
	}

	// Default dry-run mode (positional VMID with no extra flags).
	var out, errBuf bytes.Buffer
	if code := run([]string{"lock", "force-unlock", "vm-101"}, env, &out, &errBuf); code != 0 {
		t.Fatalf("dry-run force-unlock failed: code=%d stderr=%q", code, errBuf.String())
	}
	var dryPayload lockAuditPayload
	if err := json.Unmarshal(out.Bytes(), &dryPayload); err != nil {
		t.Fatalf("decode dry-run payload: %v\nraw=%s", err, out.String())
	}
	if !dryPayload.DryRun || dryPayload.Executed || !dryPayload.ConfirmationRequired {
		t.Fatalf("unexpected dry-run flags: %+v", dryPayload)
	}
	if dryPayload.VMID != "vm-101" || dryPayload.ResourceKey != "vm:vm-101" || dryPayload.Operator != "ops-admin" {
		t.Fatalf("unexpected dry-run fields: %+v", dryPayload)
	}
	if strings.Contains(out.String(), secretToken) {
		t.Fatalf("secret token leaked into audit payload")
	}

	// --dry-run=false with --reason (flags BEFORE positional VMID) + --raw.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--raw", "lock", "force-unlock", "--dry-run=false", "--reason", "stuck backup task #42", "vm_win11.01"}, env, &out, &errBuf); code != 0 {
		t.Fatalf("audit confirm payload (flags before vmid) failed: code=%d stderr=%q", code, errBuf.String())
	}
	if strings.Contains(strings.TrimSpace(out.String()), "\n") {
		t.Fatalf("expected compact single-line JSON with --raw, got %q", out.String())
	}
	var confirmPayload lockAuditPayload
	if err := json.Unmarshal(out.Bytes(), &confirmPayload); err != nil {
		t.Fatalf("decode confirm payload: %v\nraw=%s", err, out.String())
	}
	if confirmPayload.DryRun || confirmPayload.Executed || !confirmPayload.ConfirmationRequired {
		t.Fatalf("expected confirmation-audit-required without blind execution: %+v", confirmPayload)
	}
	if confirmPayload.Mode != lockModeAuditConfirm || confirmPayload.Reason != "stuck backup task #42" || confirmPayload.ResourceKey != "vm:vm_win11.01" {
		t.Fatalf("unexpected confirm payload fields: %+v", confirmPayload)
	}
	if !strings.Contains(strings.Join(confirmPayload.SQLPreview, "\n"), "resource_locks") {
		t.Fatalf("expected resource_locks SQL preview, got %+v", confirmPayload.SQLPreview)
	}

	// --dry-run=false with --reason (flags AFTER positional VMID).
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"lock", "force-unlock", "vm-202", "--dry-run=false", "--reason", "node fenced"}, env, &out, &errBuf); code != 0 {
		t.Fatalf("audit confirm payload (flags after vmid) failed: code=%d stderr=%q", code, errBuf.String())
	}
	var afterPayload lockAuditPayload
	if err := json.Unmarshal(out.Bytes(), &afterPayload); err != nil {
		t.Fatalf("decode flags-after payload: %v", err)
	}
	if afterPayload.VMID != "vm-202" || afterPayload.Reason != "node fenced" || afterPayload.Executed {
		t.Fatalf("unexpected flags-after payload: %+v", afterPayload)
	}

	badCases := [][]string{
		{"lock"},
		{"lock", "delete", "vm-101"},
		{"lock", "force-unlock"},
		{"lock", "force-unlock", "vm-101", "--dry-run=false"},
		{"lock", "force-unlock", "vm-101", "--dry-run=false", "--reason", "   "},
		{"lock", "force-unlock", "../etc/passwd"},
		{"lock", "force-unlock", "vm/101"},
		{"lock", "force-unlock", "vm;drop"},
		{"lock", "force-unlock", ".."},
		{"lock", "force-unlock", "."},
		{"lock", "force-unlock", "vm..101"},
		{"lock", "force-unlock", strings.Repeat("a", 65)},
		{"lock", "force-unlock", "vm-101", "extra"},
		{"lock", "force-unlock", "vm-101", "--reason", "bad\nreason"},
		{"lock", "force-unlock", "--dry-run=false", "--reason", "ok"},
	}
	for _, args := range badCases {
		out.Reset()
		errBuf.Reset()
		if got := run(args, env, &out, &errBuf); got != 2 {
			t.Errorf("args=%v expected exit 2, got %d (stderr=%q)", args, got, errBuf.String())
		}
	}
}

func TestCLILockForceUnlockRemoteExecution(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		if gotBody["vmid"] == "missing-vm" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"LOCK_NOT_FOUND","detail":"missing"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"unlocked":true,"executed":true,"resourceKey":"vm:vm-303"}`))
	}))
	defer srv.Close()

	env := func(k string) string {
		switch k {
		case "SPARKVE_URL":
			return srv.URL
		case "SPARKVE_TOKEN":
			return "svs_test_remote_token_12345"
		default:
			return ""
		}
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"lock", "force-unlock", "vm-303", "--dry-run=false", "--reason", "fenced node"}, env, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected 0 from remote force-unlock, got %d stderr=%q stdout=%q", code, errBuf.String(), out.String())
	}
	if gotPath != "/api/cluster/locks/force-unlock" || gotAuth != "Bearer svs_test_remote_token_12345" || gotBody["confirm"] != true {
		t.Fatalf("unexpected remote request: path=%q auth=%q body=%+v", gotPath, gotAuth, gotBody)
	}
	if !strings.Contains(out.String(), `"executed": true`) || !strings.Contains(out.String(), `"unlocked": true`) {
		t.Fatalf("unexpected remote output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"lock", "force-unlock", "missing-vm", "--dry-run=false", "--reason", "stale"}, env, &out, &errBuf)
	if code != 1 || !strings.Contains(errBuf.String(), "HTTP 404") {
		t.Fatalf("expected exit 1 HTTP 404 for missing lock, got code=%d stderr=%q", code, errBuf.String())
	}
}
