package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLIVersionAndUsage(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"version"}, func(string) string { return "" }, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "sparkve-cli v"+cliVersion) {
		t.Fatalf("unexpected version result: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{}, func(string) string { return "" }, &out, &errBuf)
	if code != 2 || !strings.Contains(errBuf.String(), "Usage:") {
		t.Fatalf("expected usage exit 2, got code=%d err=%q", code, errBuf.String())
	}
}

func TestCLIRejectsBadURLAndTraversalID(t *testing.T) {
	var out, errBuf bytes.Buffer
	env := func(k string) string {
		if k == "SPARKVE_URL" {
			return "ftp://example.com"
		}
		return ""
	}
	if code := run([]string{"health"}, env, &out, &errBuf); code != 2 {
		t.Fatalf("expected bad scheme rejection (2), got %d", code)
	}

	out.Reset()
	errBuf.Reset()
	envCreds := func(k string) string {
		if k == "SPARKVE_URL" {
			return "https://" + "testuser" + ":" + "testval" + "@example.com"
		}
		return ""
	}
	if code := run([]string{"health"}, envCreds, &out, &errBuf); code != 2 {
		t.Fatalf("expected embedded credentials rejection (2), got %d", code)
	}

	out.Reset()
	errBuf.Reset()
	envOK := func(k string) string {
		if k == "SPARKVE_URL" {
			return "https://127.0.0.1:8443"
		}
		return ""
	}
	if code := run([]string{"vm", "start", "../etc/passwd"}, envOK, &out, &errBuf); code != 2 {
		t.Fatalf("expected traversal rejection (2), got %d", code)
	}
}

func TestCLIBearerAuthNodesAndVMActions(t *testing.T) {
	var gotAuth, gotMethod, gotPath, gotAction string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotMethod = r.Method
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/cluster/overview":
			_, _ = w.Write([]byte(`{"nodes":[{"hostname":"sve-node-01","status":"online"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/instances/vm-101/action":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotAction = body["action"]
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/instances/vm-101":
			_, _ = w.Write([]byte(`{"deletedId":"vm-101"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
		}
	}))
	defer srv.Close()

	env := func(k string) string {
		switch k {
		case "SPARKVE_URL":
			return srv.URL
		case "SPARKVE_TOKEN":
			return "test-bearer-token-12345"
		default:
			return ""
		}
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"--raw", "nodes"}, env, &out, &errBuf); code != 0 {
		t.Fatalf("nodes failed: code=%d err=%q", code, errBuf.String())
	}
	if gotAuth != "Bearer test-bearer-token-12345" {
		t.Fatalf("missing bearer token header, got %q", gotAuth)
	}
	if !strings.Contains(out.String(), "sve-node-01") || strings.Contains(out.String(), `"nodes"`) {
		t.Fatalf("expected projected nodes array, got %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"vm", "reboot", "vm-101"}, env, &out, &errBuf); code != 0 {
		t.Fatalf("vm reboot failed: code=%d err=%q", code, errBuf.String())
	}
	if gotMethod != http.MethodPost || gotPath != "/api/instances/vm-101/action" || gotAction != "reboot" {
		t.Fatalf("unexpected vm action call: %s %s action=%q", gotMethod, gotPath, gotAction)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"vm", "delete", "vm-101"}, env, &out, &errBuf); code != 0 {
		t.Fatalf("vm delete failed: code=%d err=%q", code, errBuf.String())
	}
	if gotMethod != http.MethodDelete || gotPath != "/api/instances/vm-101" {
		t.Fatalf("unexpected vm delete call: %s %s", gotMethod, gotPath)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"audit-verify"}, env, &out, &errBuf); code != 1 {
		t.Fatalf("expected exit 1 on HTTP 401, got %d", code)
	}
}
