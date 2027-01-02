// Package totp — per-user TOTP enrollment state, replay-window protection, and SHA-256 recovery codes (IAM-02).
package totp

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

// ErrNotEnrolled indicates no TOTP enrollment exists for the requested account key.
var ErrNotEnrolled = errors.New("TOTP enrollment not found")

// Record captures the serializable, envelope-ready MFA state for one account key.
// Secrets are sealed with SecretEnvelope whenever configured on EnrollmentStore.
type Record struct {
	AccountKey     string    `json:"accountKey"`
	PendingSecret  string    `json:"pendingSecret,omitempty"`
	ActiveSecret   string    `json:"activeSecret,omitempty"`
	LastUsedStep   int64     `json:"lastUsedStep"`
	RecoveryHashes []string  `json:"recoveryHashes,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// PersistenceHook persists and reloads TOTP records (e.g., PostgreSQL write-through).
type PersistenceHook interface {
	SaveRecord(rec Record) error
	DeleteRecord(accountKey string) error
	LoadRecords() ([]Record, error)
}

// Store defines the thread-safe TOTP enrollment and verification interface.
type Store interface {
	Begin(issuer, actor string) (EnrollmentResult, error)
	Confirm(actor, code string, now time.Time) (EnrollmentResult, error)
	VerifyActive(actor, code string, now time.Time) bool
	Disable(actor string) error
	Status(actor string) EnrollmentStatus
}

// EnrollmentStatus describes a user's MFA enrollment state without leaking secrets.
type EnrollmentStatus struct {
	Actor               string `json:"actor"`
	Pending             bool   `json:"pending"`
	Enabled             bool   `json:"enabled"`
	RecoveryCodesRemain int    `json:"recoveryCodesRemaining"`
}

// EnrollmentResult returns one-time provisioning material during Begin/Confirm.
type EnrollmentResult struct {
	Secret        string   `json:"secret"`
	URI           string   `json:"uri"`
	RecoveryCodes []string `json:"recoveryCodes,omitempty"`
}

type userEntry struct {
	pendingSecret  string
	activeSecret   string
	lastUsedStep   int64
	recoveryHashes []string
}

func cloneUserEntry(e *userEntry) *userEntry {
	if e == nil {
		return nil
	}
	cp := *e
	if e.recoveryHashes != nil {
		cp.recoveryHashes = make([]string, len(e.recoveryHashes))
		copy(cp.recoveryHashes, e.recoveryHashes)
	}
	return &cp
}

// EnrollmentStore tracks per-user TOTP enrollment with replay protection and optional persistence.
type EnrollmentStore struct {
	mu      sync.Mutex
	entries map[string]*userEntry
	hook    PersistenceHook
	env     SecretEnvelope
}

var _ Store = (*EnrollmentStore)(nil)

// NewEnrollmentStore creates an empty EnrollmentStore.
func NewEnrollmentStore() *EnrollmentStore {
	return &EnrollmentStore{entries: make(map[string]*userEntry)}
}

// SetPersistence attaches a PG-ready persistence hook and optional AES-256-GCM envelope.
// Existing persisted records are loaded and decrypted atomically before switching over.
func (s *EnrollmentStore) SetPersistence(hook PersistenceHook, env SecretEnvelope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hook == nil {
		s.hook = nil
		s.env = env
		return nil
	}
	recs, err := hook.LoadRecords()
	if err != nil {
		return err
	}
	loaded := make(map[string]*userEntry, len(recs))
	for _, rec := range recs {
		key := strings.TrimSpace(rec.AccountKey)
		if key == "" {
			continue
		}
		pending := rec.PendingSecret
		active := rec.ActiveSecret
		if env != nil {
			pending, err = env.Open(pending)
			if err != nil {
				return err
			}
			active, err = env.Open(active)
			if err != nil {
				return err
			}
		} else if strings.HasPrefix(pending, envelopePrefix) || strings.HasPrefix(active, envelopePrefix) {
			return errors.New("TOTP envelope required to open encrypted persisted secrets")
		}
		var hashes []string
		if len(rec.RecoveryHashes) > 0 {
			hashes = make([]string, len(rec.RecoveryHashes))
			copy(hashes, rec.RecoveryHashes)
		}
		loaded[key] = &userEntry{
			pendingSecret:  pending,
			activeSecret:   active,
			lastUsedStep:   rec.LastUsedStep,
			recoveryHashes: hashes,
		}
	}
	s.hook = hook
	s.env = env
	s.entries = loaded
	return nil
}

func (s *EnrollmentStore) persistLocked(accountKey string, e *userEntry, now time.Time) error {
	if s.hook == nil {
		return nil
	}
	pending := e.pendingSecret
	active := e.activeSecret
	var err error
	if s.env != nil {
		pending, err = s.env.Seal(pending)
		if err != nil {
			return err
		}
		active, err = s.env.Seal(active)
		if err != nil {
			return err
		}
	}
	var hashes []string
	if len(e.recoveryHashes) > 0 {
		hashes = make([]string, len(e.recoveryHashes))
		copy(hashes, e.recoveryHashes)
	}
	return s.hook.SaveRecord(Record{
		AccountKey:     accountKey,
		PendingSecret:  pending,
		ActiveSecret:   active,
		LastUsedStep:   e.lastUsedStep,
		RecoveryHashes: hashes,
		UpdatedAt:      now.UTC(),
	})
}

func hashRecovery(code string) string {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

func generateRecoveryCodes(count int) ([]string, []string, error) {
	plain := make([]string, 0, count)
	hashed := make([]string, 0, count)
	for range count {
		buf := make([]byte, 5)
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, err
		}
		code := hex.EncodeToString(buf)
		plain = append(plain, code[:5]+"-"+code[5:])
		hashed = append(hashed, hashRecovery(code))
	}
	return plain, hashed, nil
}

// BeginForKey starts or rotates pending TOTP enrollment keyed strictly by accountKey,
// using accountLabel solely for the otpauth:// display label.
func (s *EnrollmentStore) BeginForKey(issuer, accountKey, accountLabel string) (EnrollmentResult, error) {
	cleanKey := strings.TrimSpace(accountKey)
	if cleanKey == "" {
		return EnrollmentResult{}, errors.New("account key required")
	}
	cleanLabel := strings.TrimSpace(accountLabel)
	if cleanLabel == "" {
		cleanLabel = cleanKey
	}
	secret, err := GenerateSecret()
	if err != nil {
		return EnrollmentResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, existed := s.entries[cleanKey]
	prevCopy := cloneUserEntry(prev)
	e := prev
	if !existed {
		e = &userEntry{}
		s.entries[cleanKey] = e
	}
	e.pendingSecret = secret
	if err := s.persistLocked(cleanKey, e, time.Now().UTC()); err != nil {
		if existed {
			s.entries[cleanKey] = prevCopy
		} else {
			delete(s.entries, cleanKey)
		}
		return EnrollmentResult{}, err
	}
	return EnrollmentResult{
		Secret: secret,
		URI:    KeyURI(issuer, cleanLabel, secret),
	}, nil
}

// Begin starts or rotates pending TOTP enrollment for actor.
func (s *EnrollmentStore) Begin(issuer, actor string) (EnrollmentResult, error) {
	return s.BeginForKey(issuer, actor, actor)
}

// Confirm verifies code against the user's pending secret, enables MFA, and returns one-time recovery codes.
func (s *EnrollmentStore) Confirm(actor, code string, now time.Time) (EnrollmentResult, error) {
	cleanActor := strings.TrimSpace(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[cleanActor]
	if !ok || e.pendingSecret == "" {
		return EnrollmentResult{}, errors.New("no pending TOTP enrollment")
	}
	matchedStep, valid := VerifyStep(e.pendingSecret, code, now, 1)
	if !valid {
		return EnrollmentResult{}, errors.New("invalid TOTP verification code")
	}
	plain, hashed, err := generateRecoveryCodes(6)
	if err != nil {
		return EnrollmentResult{}, err
	}
	prevCopy := cloneUserEntry(e)
	e.activeSecret = e.pendingSecret
	e.pendingSecret = ""
	e.lastUsedStep = matchedStep
	e.recoveryHashes = hashed
	if err := s.persistLocked(cleanActor, e, now); err != nil {
		s.entries[cleanActor] = prevCopy
		return EnrollmentResult{}, err
	}
	return EnrollmentResult{RecoveryCodes: plain}, nil
}

// VerifyActive validates a TOTP code (with exact-step replay guard) or consumes a one-time recovery code.
func (s *EnrollmentStore) VerifyActive(actor, code string, now time.Time) bool {
	cleanActor := strings.TrimSpace(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[cleanActor]
	if !ok || e.activeSecret == "" {
		return false
	}
	if matchedStep, valid := VerifyStep(e.activeSecret, code, now, 1); valid && matchedStep > e.lastUsedStep {
		prevStep := e.lastUsedStep
		e.lastUsedStep = matchedStep
		if err := s.persistLocked(cleanActor, e, now); err != nil {
			e.lastUsedStep = prevStep
			return false
		}
		return true
	}
	target := hashRecovery(code)
	matchIdx := -1
	for i, h := range e.recoveryHashes {
		if subtle.ConstantTimeCompare([]byte(h), []byte(target)) == 1 && matchIdx == -1 {
			matchIdx = i
		}
	}
	if matchIdx >= 0 {
		prevCopy := cloneUserEntry(e)
		e.recoveryHashes = append(e.recoveryHashes[:matchIdx], e.recoveryHashes[matchIdx+1:]...)
		if err := s.persistLocked(cleanActor, e, now); err != nil {
			s.entries[cleanActor] = prevCopy
			return false
		}
		return true
	}
	return false
}

// Disable removes all pending and active TOTP state for actor.
func (s *EnrollmentStore) Disable(actor string) error {
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		return errors.New("account key required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.entries[cleanActor]
	if !ok {
		return ErrNotEnrolled
	}
	delete(s.entries, cleanActor)
	if s.hook != nil {
		if err := s.hook.DeleteRecord(cleanActor); err != nil {
			s.entries[cleanActor] = prev
			return err
		}
	}
	return nil
}

// RecordSnapshot captures an opaque copy of actor's enrollment state for rollback on external sync errors.
type RecordSnapshot struct {
	actor  string
	exists bool
	entry  *userEntry
}

// Snapshot returns a deep copy of actor's current enrollment state.
func (s *EnrollmentStore) Snapshot(actor string) RecordSnapshot {
	cleanActor := strings.TrimSpace(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[cleanActor]
	if !ok {
		return RecordSnapshot{actor: cleanActor, exists: false}
	}
	return RecordSnapshot{actor: cleanActor, exists: true, entry: cloneUserEntry(e)}
}

// Restore reverts actor's enrollment state (in memory and via persistence hook) to snap.
func (s *EnrollmentStore) Restore(snap RecordSnapshot, now time.Time) error {
	cleanActor := strings.TrimSpace(snap.actor)
	if cleanActor == "" {
		return errors.New("account key required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !snap.exists || snap.entry == nil {
		delete(s.entries, cleanActor)
		if s.hook != nil {
			if err := s.hook.DeleteRecord(cleanActor); err != nil {
				return err
			}
		}
		return nil
	}
	cp := cloneUserEntry(snap.entry)
	s.entries[cleanActor] = cp
	return s.persistLocked(cleanActor, cp, now)
}

// Status reports safe non-secret MFA enrollment metadata for actor.
func (s *EnrollmentStore) Status(actor string) EnrollmentStatus {
	cleanActor := strings.TrimSpace(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[cleanActor]
	if !ok {
		return EnrollmentStatus{Actor: cleanActor}
	}
	return EnrollmentStatus{
		Actor:               cleanActor,
		Pending:             e.pendingSecret != "",
		Enabled:             e.activeSecret != "",
		RecoveryCodesRemain: len(e.recoveryHashes),
	}
}
