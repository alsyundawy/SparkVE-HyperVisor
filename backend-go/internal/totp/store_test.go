package totp

import (
	"crypto/rand"
	"strings"
	"testing"
	"time"
)

type memTOTPHook struct {
	records map[string]Record
}

func (m *memTOTPHook) SaveRecord(rec Record) error {
	m.records[rec.AccountKey] = rec
	return nil
}

func (m *memTOTPHook) DeleteRecord(accountKey string) error {
	delete(m.records, accountKey)
	return nil
}

func (m *memTOTPHook) LoadRecords() ([]Record, error) {
	out := make([]Record, 0, len(m.records))
	for _, r := range m.records {
		out = append(out, r)
	}
	return out, nil
}

func TestEnrollmentStoreReplayAndRecovery(t *testing.T) {
	store := NewEnrollmentStore()
	res, err := store.Begin("SparkVE", "admin@sparkve.local")
	if err != nil || res.Secret == "" {
		t.Fatalf("Begin failed: %v", err)
	}
	now := time.Unix(1700000000, 0).UTC()
	code, err := GenerateCode(res.Secret, now)
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := store.Confirm("admin@sparkve.local", code, now)
	if err != nil || len(confirmed.RecoveryCodes) != 6 {
		t.Fatalf("Confirm failed: %v %+v", err, confirmed)
	}
	// Replay inside same 30s timestep must fail.
	if store.VerifyActive("admin@sparkve.local", code, now) {
		t.Fatal("expected replayed TOTP code in same step to fail")
	}
	// Next timestep must pass.
	next := now.Add(30 * time.Second)
	nextCode, err := GenerateCode(res.Secret, next)
	if err != nil {
		t.Fatal(err)
	}
	if !store.VerifyActive("admin@sparkve.local", nextCode, next) {
		t.Fatal("expected fresh timestep code to pass")
	}
	// Recovery code works once and cannot be reused.
	rc := confirmed.RecoveryCodes[0]
	if !store.VerifyActive("admin@sparkve.local", rc, next) {
		t.Fatal("expected recovery code to pass once")
	}
	if store.VerifyActive("admin@sparkve.local", rc, next) {
		t.Fatal("expected consumed recovery code to fail on reuse")
	}
	if st := store.Status("admin@sparkve.local"); !st.Enabled || st.RecoveryCodesRemain != 5 {
		t.Fatalf("unexpected MFA status: %+v", st)
	}
}

func TestEnrollmentStoreEnvelopePersistenceAndDisable(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	env, err := NewAESGCMEnvelope(key)
	if err != nil {
		t.Fatal(err)
	}
	hook := &memTOTPHook{records: make(map[string]Record)}
	store := NewEnrollmentStore()
	if err := store.SetPersistence(hook, env); err != nil {
		t.Fatal(err)
	}
	res, err := store.BeginForKey("SparkVE", "usr-1", "alice@sparkve.local")
	if err != nil || (!strings.Contains(res.URI, "alice@sparkve.local") && !strings.Contains(res.URI, "alice%40sparkve.local")) {
		t.Fatalf("BeginForKey failed: %v %q", err, res.URI)
	}
	rec := hook.records["usr-1"]
	if rec.PendingSecret == "" || rec.PendingSecret == res.Secret || !strings.HasPrefix(rec.PendingSecret, envelopePrefix) {
		t.Fatalf("expected sealed pending secret, got %q", rec.PendingSecret)
	}
	now := time.Unix(1700000000, 0).UTC()
	code, err := GenerateCode(res.Secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Confirm("usr-1", code, now); err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	// Reload into a fresh store and confirm encrypted active state hydrates cleanly.
	reloaded := NewEnrollmentStore()
	if err := reloaded.SetPersistence(hook, env); err != nil {
		t.Fatal(err)
	}
	if st := reloaded.Status("usr-1"); !st.Enabled || st.RecoveryCodesRemain != 6 {
		t.Fatalf("unexpected reloaded status: %+v", st)
	}
	// Replaying code from +1 skew step at the next wall-clock tick must fail.
	future := now.Add(30 * time.Second)
	futureCode, err := GenerateCode(res.Secret, future)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.VerifyActive("usr-1", futureCode, now) {
		t.Fatal("expected +1 skew code to pass")
	}
	if reloaded.VerifyActive("usr-1", futureCode, future) {
		t.Fatal("expected +1 skew code replay to fail")
	}
	if err := reloaded.Disable("usr-1"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	if _, exists := hook.records["usr-1"]; exists {
		t.Fatal("expected deleted hook record after Disable")
	}
}
