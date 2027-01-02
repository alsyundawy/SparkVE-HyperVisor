package api

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/hypervisor"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/totp"
	"github.com/sparkve/sparkved/internal/tsdb"
)

func TestV0150AuditSecurityAndCorrectness(t *testing.T) {
	t.Run("mfa-enabled-without-totp-secret-fails-closed", func(t *testing.T) {
		t.Setenv("SPARKVE_CAPTCHA_REQUIRED", "0")
		store := NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
		salt, hash, err := HashPasswordPBKDF2("StrongAuditPass!1")
		if err != nil {
			t.Fatal(err)
		}
		store.users = append(store.users, models.StoredUser{
			UserAccount: models.UserAccount{
				ID:         "u-mfa-lost",
				Name:       "MFA User",
				Email:      "mfalost@example.com",
				Role:       models.RoleClusterAdmin,
				Realm:      "sparkve-local",
				Status:     "active",
				MFAEnabled: true,
			},
			PasswordAlgo:    pbkdf2AlgoName,
			PasswordIter:    pbkdf2Iterations,
			PasswordSaltHex: salt,
			PasswordHashHex: hash,
		})
		router := NewRouter(store)
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"email":"mfalost@example.com","password":"StrongAuditPass!1"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte("MFA_UNAVAILABLE")) {
			t.Fatalf("expected 503 MFA_UNAVAILABLE, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("active-totp-reenroll-requires-current-code", func(t *testing.T) {
		store := NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
		store.users = append(store.users, models.StoredUser{
			UserAccount: models.UserAccount{
				ID:     "u-totp-1",
				Name:   "TOTP Admin",
				Email:  "totp@example.com",
				Role:   models.RoleSuperAdmin,
				Realm:  "sparkve-local",
				Status: "active",
			},
		})
		tok := "svs_test_totp_reenroll_token"
		store.tokens[hashTokenRaw(tok)] = tokenPrincipal{
			Actor: "totp@example.com",
			Role:  models.RoleSuperAdmin,
			User:  &models.AuthUser{ID: "u-totp-1", Name: "TOTP Admin", Email: "totp@example.com", Role: models.RoleSuperAdmin, Realm: "sparkve-local"},
		}
		enroll, err := store.totpStore.Begin("SparkVE", "u-totp-1")
		if err != nil {
			t.Fatal(err)
		}
		code, err := totp.GenerateCode(enroll.Secret, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.totpStore.Confirm("u-totp-1", code, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		router := NewRouter(store)
		req := httptest.NewRequest(http.MethodPost, "/api/auth/mfa/totp/enroll", bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || !bytes.Contains(rec.Body.Bytes(), []byte("CURRENT_MFA_REQUIRED")) {
			t.Fatalf("expected 401 CURRENT_MFA_REQUIRED, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("integrity-error-blocks-dev-seed-and-local-login", func(t *testing.T) {
		t.Setenv("SPARKVE_ENV", "development")
		t.Setenv("SPARKVE_CAPTCHA_REQUIRED", "0")
		store := NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
		store.integrityError = "corrupt checksum"
		if store.SeedDevDefaultAdmin() {
			t.Fatal("SeedDevDefaultAdmin must fail closed when integrityError is set")
		}
		salt, hash, _ := HashPasswordPBKDF2("StrongAuditPass!2")
		store.users = append(store.users, models.StoredUser{
			UserAccount: models.UserAccount{
				ID:     "u-local",
				Name:   "Local User",
				Email:  "local@example.com",
				Role:   models.RoleSuperAdmin,
				Realm:  "sparkve-local",
				Status: "active",
			},
			PasswordAlgo:    pbkdf2AlgoName,
			PasswordIter:    pbkdf2Iterations,
			PasswordSaltHex: salt,
			PasswordHashHex: hash,
		})
		router := NewRouter(store)
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"email":"local@example.com","password":"StrongAuditPass!2"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte("STATE_STORE_LOCKED")) {
			t.Fatalf("expected 503 STATE_STORE_LOCKED, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("sla-live-uses-ringstore-bucket-interval", func(t *testing.T) {
		store := NewStore(&hypervisor.UnavailableDriver{Reason: "test"})
		store.tsdb = tsdb.NewRingStore()
		store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
		now := time.Now().UTC().Truncate(5 * time.Minute)
		for i := range 288 {
			store.tsdb.Record(tsdb.Sample{
				Timestamp: now.Add(-time.Duration(287-i) * 5 * time.Minute),
				CPUPct:    12.5,
				MemoryPct: 40.0,
			})
		}
		router := NewRouter(store)
		req := httptest.NewRequest(http.MethodGet, "/api/observability/sla/live?window=24h", nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 sla/live, got %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Report struct {
				CoveragePct float64 `json:"coveragePct"`
			} `json:"report"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Report.CoveragePct < 95.0 {
			t.Fatalf("expected 24h RingStore coverage >= 95%%, got %.2f%%", body.Report.CoveragePct)
		}
	})

	t.Run("secret-ref-and-ssrf-cidr-guards", func(t *testing.T) {
		for _, bad := range []string{"env:", "vault:   ", "plain:secret", "env:FOO\nBAR"} {
			if isValidSecretRefGo(bad) {
				t.Fatalf("expected invalid secretRef %q to be rejected", bad)
			}
		}
		for _, ok := range []string{"", "env:MY_KEY", "vault:secret/data/sparkve"} {
			if !isValidSecretRefGo(ok) {
				t.Fatalf("expected valid secretRef %q to pass", ok)
			}
		}
		for _, blocked := range []string{"192.0.2.10", "198.51.100.10", "203.0.113.10", "2002:0a00:0001::1", "2001:db8::1"} {
			if !isDisallowedIPGo(net.ParseIP(blocked)) {
				t.Fatalf("expected SSRF CIDR IP %s to be blocked", blocked)
			}
		}
	})
}
