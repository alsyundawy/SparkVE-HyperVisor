package api

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/hypervisor"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/totp"
)

func TestV0151SecurityAndCorrectness(t *testing.T) {
	t.Run("env-superadmin-mfa-rejected-with-400", func(t *testing.T) {
		store := NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
		tok := "svs_test_env_superadmin_token_123"
		store.tokens[hashTokenRaw(tok)] = tokenPrincipal{
			Actor: "admin@sparkve.local",
			Role:  models.RoleSuperAdmin,
			User: &models.AuthUser{
				ID:    envSuperAdminID,
				Name:  "Environment SuperAdmin",
				Email: "admin@sparkve.local",
				Role:  models.RoleSuperAdmin,
				Realm: "env-bootstrap",
			},
		}
		router := NewRouter(store)
		for _, tc := range []struct{ method, path, body string }{
			{http.MethodPost, "/api/auth/mfa/totp/enroll", `{}`},
			{http.MethodPost, "/api/auth/mfa/totp/confirm", `{"code":"123456"}`},
			{http.MethodPost, "/api/auth/mfa/totp/disable", `{"code":"123456"}`},
			{http.MethodGet, "/api/auth/mfa/status", ``},
		} {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Authorization", "Bearer "+tok)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("MFA_UNSUPPORTED_FOR_ENV_USER")) {
				t.Fatalf("expected 400 MFA_UNSUPPORTED_FOR_ENV_USER for %s %s, got %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("mfa-challenge-allows-retries-then-deletes-on-3-failures-or-success", func(t *testing.T) {
		store := NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
		store.users = append(store.users, models.StoredUser{
			UserAccount: models.UserAccount{
				ID:         "u-retry-1",
				Name:       "Retry User",
				Email:      "retry@example.com",
				Role:       models.RoleSuperAdmin,
				Realm:      "sparkve-local",
				Status:     "active",
				MFAEnabled: true,
			},
		})
		now := time.Now().UTC()
		enroll, err := store.totpStore.Begin("SparkVE", "u-retry-1")
		if err != nil {
			t.Fatal(err)
		}
		confirmTime := now.Add(-60 * time.Second)
		confirmCode, err := totp.GenerateCode(enroll.Secret, confirmTime)
		if err != nil {
			t.Fatal(err)
		}
		validCode, err := totp.GenerateCode(enroll.Secret, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.totpStore.Confirm("u-retry-1", confirmCode, confirmTime); err != nil {
			t.Fatal(err)
		}
		router := NewRouter(store)

		// Two wrong attempts leave challenge usable for a third valid attempt.
		chTok, err := store.authChallenges.issue("u-retry-1", now, 90*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			req := httptest.NewRequest(http.MethodPost, "/api/auth/login/mfa", bytes.NewBufferString(`{"challengeToken":"`+chTok+`","code":"000000"}`))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || !bytes.Contains(rec.Body.Bytes(), []byte("INVALID_TOTP_CODE")) {
				t.Fatalf("expected 401 INVALID_TOTP_CODE on retry, got %d: %s", rec.Code, rec.Body.String())
			}
		}
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login/mfa", bytes.NewBufferString(`{"challengeToken":"`+chTok+`","code":"`+validCode+`"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on 3rd attempt with valid code, got %d: %s", rec.Code, rec.Body.String())
		}
		// Replay after success must be rejected immediately.
		req = httptest.NewRequest(http.MethodPost, "/api/auth/login/mfa", bytes.NewBufferString(`{"challengeToken":"`+chTok+`","code":"`+validCode+`"}`))
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || !bytes.Contains(rec.Body.Bytes(), []byte("INVALID_MFA_CHALLENGE")) {
			t.Fatalf("expected 401 INVALID_MFA_CHALLENGE on replay, got %d: %s", rec.Code, rec.Body.String())
		}

		// Three wrong attempts delete the challenge so a 4th valid attempt fails.
		chTok2, err := store.authChallenges.issue("u-retry-1", now, 90*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		for range 3 {
			req = httptest.NewRequest(http.MethodPost, "/api/auth/login/mfa", bytes.NewBufferString(`{"challengeToken":"`+chTok2+`","code":"000000"}`))
			rec = httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || !bytes.Contains(rec.Body.Bytes(), []byte("INVALID_TOTP_CODE")) {
				t.Fatalf("expected 401 INVALID_TOTP_CODE, got %d: %s", rec.Code, rec.Body.String())
			}
		}
		req = httptest.NewRequest(http.MethodPost, "/api/auth/login/mfa", bytes.NewBufferString(`{"challengeToken":"`+chTok2+`","code":"`+validCode+`"}`))
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || !bytes.Contains(rec.Body.Bytes(), []byte("INVALID_MFA_CHALLENGE")) {
			t.Fatalf("expected 401 INVALID_MFA_CHALLENGE after 3 failures, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("rate-limiter-prune-preserves-locked-key", func(t *testing.T) {
		lim := NewLoginRateLimiter(3, time.Minute, 2)
		base := time.Now().UTC()
		lim.RecordFailure("locked-ip", base)
		lim.RecordFailure("locked-ip", base.Add(time.Second))
		lim.RecordFailure("locked-ip", base.Add(2*time.Second))

		lim.RecordFailure("low-ip-1", base.Add(3*time.Second))
		lim.RecordFailure("low-ip-2", base.Add(4*time.Second))
		// Trigger prune on next check (3 keys > maxKeys=2).
		allowed, _ := lim.Check("locked-ip", base.Add(5*time.Second))
		if allowed {
			t.Fatal("expected locked-ip to remain locked after prune evicted unlocked low-count entry")
		}
	})

	t.Run("api-token-last-touch-prunes-expired-entries", func(t *testing.T) {
		store := NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
		now := time.Now().UTC()
		store.apiTokenTouchMu.Lock()
		for range 520 {
			store.apiTokenLastTouch["old-"+time.Duration(len(store.apiTokenLastTouch)).String()] = now.Add(-10 * time.Minute)
		}
		store.apiTokenTouchMu.Unlock()

		store.touchAPIToken("fresh-token", now)
		store.apiTokenTouchMu.Lock()
		remaining := len(store.apiTokenLastTouch)
		store.apiTokenTouchMu.Unlock()
		if remaining >= 520 {
			t.Fatalf("expected expired apiTokenLastTouch entries to be pruned, got %d", remaining)
		}
	})

	t.Run("ssrf-trailing-dot-and-extended-cidrs", func(t *testing.T) {
		for _, host := range []string{"localhost.", "metadata.internal.", "printer.local.", "127.0.0.1.", "240.0.0.1."} {
			if !isDisallowedProbeHostGo(host) {
				t.Fatalf("expected host %q to be blocked", host)
			}
		}
		if !isDisallowedIPGo(nil) {
			t.Fatal("expected nil IP to be blocked")
		}
		for _, ipStr := range []string{"240.0.0.1", "255.255.255.255", "192.0.0.1", "192.88.99.1", "::8.8.8.8", "100::1", "2001::1", "2001:2::1", "2001:10::1", "2001:20::1", "3fff::1"} {
			if !isDisallowedIPGo(net.ParseIP(ipStr)) {
				t.Fatalf("expected IP %s to be blocked", ipStr)
			}
		}
	})

	t.Run("mfa-challenge-reserve-attempt-caps-at-3", func(t *testing.T) {
		cs := newAuthChallengeStore()
		now := time.Now().UTC()
		tok, err := cs.issue("usr-1", now, 90*time.Second)
		if err != nil {
			t.Fatalf("issue failed: %v", err)
		}
		for i := range maxMFAChallengeFailures {
			if _, hash, ok := cs.reserveAttempt(tok, now); !ok {
				t.Fatalf("attempt %d should be reserved", i+1)
			} else if i == maxMFAChallengeFailures-1 {
				cs.finalizeFailure(hash)
			}
		}
		if _, _, ok := cs.reserveAttempt(tok, now); ok {
			t.Fatal("expected 4th MFA challenge attempt to be rejected")
		}
	})

	t.Run("capability-metadata-matches-handlers", func(t *testing.T) {
		byPath := make(map[string]models.EndpointCapability, len(endpointCapabilities))
		for _, capEntry := range endpointCapabilities {
			byPath[capEntry.Path] = capEntry
		}
		if got := byPath["/api/auth/webauthn/validate"].Permission; got != "cluster:manage" {
			t.Fatalf("webauthn/validate permission = %q, want cluster:manage", got)
		}
		if got := byPath["/api/secrets/openbao/validate"].Permission; got != "cluster:manage" {
			t.Fatalf("openbao/validate permission = %q, want cluster:manage", got)
		}
		if note := byPath["/api/auth/saml/validate"].Note; !strings.Contains(note, "signatureVerified: false") {
			t.Fatalf("saml/validate note missing signatureVerified: false: %q", note)
		}
	})
}
