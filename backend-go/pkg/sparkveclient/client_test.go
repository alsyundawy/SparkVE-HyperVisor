package sparkveclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientHealthVMActionAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/health":
			_, _ = w.Write([]byte(`{"status":"healthy","version":"0.2.0"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/instances/vm-1/action":
			if r.Header.Get("Authorization") != "Bearer sdk-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
	defer srv.Close()

	if _, err := New(Config{BaseURL: "https://" + "u" + ":" + "p" + "@example.com"}); err == nil {
		t.Fatal("expected embedded credentials to be rejected")
	}
	c, err := New(Config{BaseURL: srv.URL, Token: "sdk-secret"})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	health, err := c.Health(context.Background())
	if err != nil || health["version"] != "0.2.0" {
		t.Fatalf("unexpected health: %v %+v", err, health)
	}
	if err := c.VMAction(context.Background(), "vm-1", "start"); err != nil {
		t.Fatalf("VMAction failed: %v", err)
	}
	if err := c.VMAction(context.Background(), "../bad", "start"); err == nil {
		t.Fatal("expected traversal VM ID rejection")
	}
	_, err = c.AuditVerify(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
		t.Fatalf("expected HTTP 404 APIError, got %v", err)
	}
}
