// Package main tests Gin middleware integration for sparkved.
package main

import (
	"bufio"
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sparkve/sparkved/internal/api"
	"github.com/sparkve/sparkved/internal/hypervisor"
)

func TestBuildRootHandlerReturns404ForUnknownPaths(t *testing.T) {
	static := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><html><body>ok</body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('ok')")},
	}
	handler := buildRootHandler(http.NewServeMux(), static, nil)

	cases := []struct {
		path      string
		want      int
		wantCache string
	}{
		{"/", http.StatusOK, "no-store"},
		{"/index.html", http.StatusMovedPermanently, "no-store"},
		{"/assets/app.js", http.StatusOK, "public, max-age=31536000, immutable"},
		{"/default.aspx", http.StatusNotFound, ""},
		{"/(X(A))/Windows/WinSxS/default.aspx", http.StatusNotFound, ""},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("GET %q: got status %d, want %d", tc.path, rec.Code, tc.want)
		}
		if tc.wantCache != "" && rec.Header().Get("Cache-Control") != tc.wantCache {
			t.Fatalf("GET %q: got Cache-Control %q, want %q", tc.path, rec.Header().Get("Cache-Control"), tc.wantCache)
		}
	}
}

func TestAccessLoggerWebSocketHijackStatus(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/terminal/ws", func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "hijack unsupported", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
	})
	mux.HandleFunc("GET /api/missing", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	})

	engine := buildGinEngine("", mux)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	// 1. Real hijacked WebSocket upgrade should log status=101 (never status=404).
	wsReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/terminal/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	wsReq.Header.Set("Connection", "Upgrade")
	wsReq.Header.Set("Upgrade", "websocket")
	wsResp, err := srv.Client().Do(wsReq)
	if err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(wsResp.Body).ReadString('\n')
	_ = wsResp.Body.Close()
	if wsResp.StatusCode != http.StatusSwitchingProtocols && !strings.Contains(line, "101") {
		t.Fatalf("expected 101 Switching Protocols, got status=%d line=%q", wsResp.StatusCode, line)
	}

	// 2. Genuine 404 route must still log status=404.
	missResp, err := srv.Client().Get(srv.URL + "/api/missing")
	if err != nil {
		t.Fatal(err)
	}
	_ = missResp.Body.Close()
	if missResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", missResp.StatusCode)
	}

	out := logBuf.String()
	if !strings.Contains(out, `path="/api/terminal/ws" status=101`) {
		t.Fatalf("expected ws hijack log status=101, got:\n%s", out)
	}
	if !strings.Contains(out, `path="/api/missing" status=404`) {
		t.Fatalf("expected missing route log status=404, got:\n%s", out)
	}
}

func TestResponseControllerUnwrapsForSSEWriteDeadline(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		time.Sleep(250 * time.Millisecond)
		_, _ = io.WriteString(w, ": keepalive\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	})

	root := buildRootHandler(mux, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("ok")}}, nil)
	engine := buildGinEngine("", root)
	srv := httptest.NewUnstartedServer(engine)
	srv.Config.WriteTimeout = 100 * time.Millisecond
	srv.Start()
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL + "/api/events")
	if err != nil {
		t.Fatalf("SSE GET failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("SSE body read failed (WriteTimeout likely not cleared): %v", err)
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), ": keepalive") {
		t.Fatalf("unexpected SSE response: status=%d body=%q", resp.StatusCode, string(body))
	}
}

func TestRegisterEnvTokensClusterPeerLeastPrivilege(t *testing.T) {
	const peerTok = "cluster-peer-secret-token-123456"
	t.Setenv("SPARKVE_BOOTSTRAP_TOKEN", "")
	t.Setenv("SPARKVE_CLUSTER_TOKEN", peerTok)

	store := api.NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
	registerEnvTokens(store)
	router := api.NewRouter(store)

	// Read-only telemetry succeeds with RoleAuditor.
	req := httptest.NewRequest(http.MethodGet, "/api/telemetry?local=1", nil)
	req.Header.Set("Authorization", "Bearer "+peerTok)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/telemetry?local=1 with SPARKVE_CLUSTER_TOKEN: got %d, want 200", rec.Code)
	}

	// Mutating endpoints must fail closed with 403 Forbidden.
	mreq := httptest.NewRequest(http.MethodPost, "/api/cluster/locks/force-unlock", strings.NewReader(`{"lockKey":"k"}`))
	mreq.Header.Set("Authorization", "Bearer "+peerTok)
	mreq.Header.Set("Content-Type", "application/json")
	mrec := httptest.NewRecorder()
	router.ServeHTTP(mrec, mreq)
	if mrec.Code != http.StatusForbidden {
		t.Fatalf("POST mutating endpoint with SPARKVE_CLUSTER_TOKEN: got %d, want 403", mrec.Code)
	}
}

func TestAuthBootstrapStatus(t *testing.T) {
	t.Setenv("SPARKVE_ADMIN_PASSWORD", "")
	store := api.NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
	users, envPw := store.AuthBootstrapStatus()
	if users != 0 || envPw {
		t.Fatalf("empty store without env pw: got users=%d envPw=%v, want 0, false", users, envPw)
	}

	t.Setenv("SPARKVE_ADMIN_PASSWORD", "very-strong-bootstrap-pw")
	users, envPw = store.AuthBootstrapStatus()
	if users != 0 || !envPw {
		t.Fatalf("empty store with env pw: got users=%d envPw=%v, want 0, true", users, envPw)
	}
}
