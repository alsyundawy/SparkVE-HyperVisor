// Package api implements the SparkVE-HyperVisor HTTP REST control-plane API.
package api

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/pki"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/totp"
)

const (
	pbkdf2AlgoName      = "pbkdf2-sha256"
	pbkdf2Iterations    = 600_000
	maxPBKDF2Iterations = 5_000_000
	pbkdf2KeyLen        = 32
	saltLen             = 16
	sessionTTL          = 12 * time.Hour
	maxEnvSessions      = 10_000
	maxSessions         = 5_000
	maxLimiterKeys      = 10_000
	stateFileName       = "state.json"
	dummySaltHex        = "000102030405060708090a0b0c0d0e0f"
	dummyHashHex        = "0000000000000000000000000000000000000000000000000000000000000000"
)

var validRoles = map[models.Role]bool{
	models.RoleSuperAdmin:   true,
	models.RoleClusterAdmin: true,
	models.RoleVMOperator:   true,
	models.RoleAuditor:      true,
}

type envSession struct {
	User      models.AuthUser
	ExpiresAt time.Time
}

type stateEnvelope struct {
	ChecksumSHA256 string                `json:"checksumSha256"`
	HMACSHA256     string                `json:"hmacSha256,omitempty"`
	Payload        models.PersistedState `json:"payload"`
}

// LoginRateLimiter bounds in-memory authentication failure tracking per client key.
type LoginRateLimiter struct {
	mu          sync.Mutex
	attempts    map[string][]time.Time
	maxAttempts int
	window      time.Duration
	maxKeys     int
}

// NewLoginRateLimiter constructs a bounded sliding-window rate limiter.
func NewLoginRateLimiter(maxAttempts int, window time.Duration, maxKeys int) *LoginRateLimiter {
	if maxKeys <= 0 {
		maxKeys = maxLimiterKeys
	}
	return &LoginRateLimiter{
		attempts:    make(map[string][]time.Time),
		maxAttempts: maxAttempts,
		window:      window,
		maxKeys:     maxKeys,
	}
}

func (l *LoginRateLimiter) pruneLocked(now time.Time) {
	cutoff := now.Add(-l.window)
	for k, list := range l.attempts {
		kept := list[:0]
		for _, ts := range list {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(l.attempts, k)
		} else {
			l.attempts[k] = kept
		}
	}
	for len(l.attempts) > l.maxKeys {
		var evictKey string
		var evictLocked bool
		var evictCount int
		var evictTime time.Time
		first := true
		for k, list := range l.attempts {
			count := len(list)
			locked := count >= l.maxAttempts
			var t time.Time
			if count > 0 {
				t = list[0]
			}
			prefer := first ||
				(!locked && evictLocked) ||
				(locked == evictLocked && count < evictCount) ||
				(locked == evictLocked && count == evictCount && (t.Before(evictTime) || (t.Equal(evictTime) && k < evictKey)))
			if prefer {
				evictKey = k
				evictLocked = locked
				evictCount = count
				evictTime = t
				first = false
			}
		}
		if first {
			break
		}
		delete(l.attempts, evictKey)
	}
}

// Check reports whether key may attempt authentication and the retry-after delay in seconds.
func (l *LoginRateLimiter) Check(key string, now time.Time) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	list := l.attempts[key]
	if len(list) >= l.maxAttempts {
		retry := int(list[0].Add(l.window).Sub(now).Seconds()) + 1
		if retry < 1 {
			retry = 1
		}
		return false, retry
	}
	return true, 0
}

// RecordFailure records a failed authentication attempt for key.
func (l *LoginRateLimiter) RecordFailure(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	l.attempts[key] = append(l.attempts[key], now)
}

// Clear removes tracked authentication failures for key.
func (l *LoginRateLimiter) Clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

// RemainingAttempts returns how many additional failures are permitted before key is locked out.
func (l *LoginRateLimiter) RemainingAttempts(key string, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	rem := l.maxAttempts - len(l.attempts[key])
	if rem < 0 {
		return 0
	}
	return rem
}

func writeCaptchaProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string, attemptsRemaining *int, retryAfterSec *int) {
	title := http.StatusText(status)
	if title == "" {
		title = "Error"
	}
	instance := ""
	if r != nil && r.URL != nil {
		instance = r.URL.Path
	}
	if retryAfterSec != nil {
		retry := *retryAfterSec
		if retry < 1 {
			retry = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(retry))
	}
	body := struct {
		ProblemDetails
		AttemptsRemaining *int `json:"attemptsRemaining,omitempty"`
		RetryAfterSeconds *int `json:"retryAfterSeconds,omitempty"`
	}{
		ProblemDetails: ProblemDetails{
			Type:     problemTypeURI(code),
			Title:    title,
			Status:   status,
			Detail:   detail,
			Instance: instance,
			Code:     code,
		},
		AttemptsRemaining: attemptsRemaining,
		RetryAfterSeconds: retryAfterSec,
	}
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// HashPasswordPBKDF2 hashes a password using Go stdlib PBKDF2-HMAC-SHA256 (600k iterations, OWASP 2024-2026).
func HashPasswordPBKDF2(password string) (saltHex, hashHex string, err error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", "", err
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		return "", "", err
	}
	return hex.EncodeToString(salt), hex.EncodeToString(derived), nil
}

// VerifyPasswordPBKDF2 validates a candidate password in constant time.
func VerifyPasswordPBKDF2(password, saltHex, expectedHex string, iterations int) bool {
	if password == "" || saltHex == "" || expectedHex == "" {
		return false
	}
	if iterations <= 0 {
		iterations = pbkdf2Iterations
	}
	if iterations > maxPBKDF2Iterations {
		return false
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil || len(salt) < 8 {
		return false
	}
	expected, err := hex.DecodeString(expectedHex)
	if err != nil || len(expected) != pbkdf2KeyLen {
		return false
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, iterations, pbkdf2KeyLen)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derived, expected) == 1
}

func generateOpaqueToken(prefix string) (raw, digest, displayPrefix string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", err
	}
	secret := base64.RawURLEncoding.EncodeToString(buf)
	raw = prefix + "_" + secret
	sum := sha256.Sum256([]byte(raw))
	digest = hex.EncodeToString(sum[:])
	short := secret
	if len(short) > 6 {
		short = short[:6]
	}
	return raw, digest, prefix + "_" + short + "…", nil
}

func safeStringEqual(a, b string) bool {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
	}
	ma := hmac.New(sha256.New, key)
	_, _ = ma.Write([]byte(a))
	mb := hmac.New(sha256.New, key)
	_, _ = mb.Write([]byte(b))
	return hmac.Equal(ma.Sum(nil), mb.Sum(nil))
}

func hashTokenRaw(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// SeedDevDefaultAdmin creates the default SuperAdmin account (admin@sparkve.local / sparkve-admin)
// on fresh installs when no users or SPARKVE_ADMIN_PASSWORD exist.
// Operators can disable default seeding by setting SPARKVE_DEV_DEFAULT_LOGIN=0 or supplying SPARKVE_ADMIN_PASSWORD.
func (s *Store) SeedDevDefaultAdmin() bool {
	if strings.TrimSpace(os.Getenv("SPARKVE_DEV_DEFAULT_LOGIN")) == "0" {
		return false
	}
	if envAdminPassword() != "" {
		return false
	}
	s.mu.RLock()
	locked := s.integrityError != ""
	userCount := len(s.users)
	dbc := s.dbClient
	s.mu.RUnlock()
	if locked || userCount > 0 {
		return false
	}
	const devEmail = "admin@sparkve.local"
	const devPass = "sparkve-admin"
	saltHex, hashHex, err := HashPasswordPBKDF2(devPass)
	if err != nil {
		return false
	}
	defaultUser := models.StoredUser{
		UserAccount: models.UserAccount{
			ID:     "default-superadmin",
			Name:   "SuperAdmin",
			Email:  devEmail,
			Role:   models.RoleSuperAdmin,
			Realm:  "sparkve-local",
			Status: "active",
		},
		PasswordAlgo:    pbkdf2AlgoName,
		PasswordIter:    pbkdf2Iterations,
		PasswordSaltHex: saltHex,
		PasswordHashHex: hashHex,
	}
	if dbc != nil {
		pgCtx, pgCancel := context.WithTimeout(context.Background(), criticalPGSyncTimeout)
		inserted, dbErr := dbc.UpsertUserIfAbsent(pgCtx, defaultUser)
		pgCancel()
		if dbErr != nil {
			log.Printf("WARNING: default SuperAdmin insert into PostgreSQL failed: %v", dbErr)
			return false
		}
		if !inserted {
			log.Println("INFO: PostgreSQL already contains user accounts; skipping default SuperAdmin seed")
			return false
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.integrityError != "" || len(s.users) > 0 {
			return false
		}
		s.users = append(s.users, defaultUser)
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.integrityError != "" || len(s.users) > 0 {
		return false
	}
	s.users = append(s.users, defaultUser)
	s.persistLocked()
	return true
}

// AuthBootstrapStatus reports the count of persistent local users and whether
// SPARKVE_ADMIN_PASSWORD is configured for environment bootstrap sign-in.
func (s *Store) AuthBootstrapStatus() (int, bool) {
	s.mu.RLock()
	userCount := len(s.users)
	s.mu.RUnlock()
	return userCount, envAdminPassword() != ""
}

func envAdminPassword() string {
	return strings.TrimSpace(os.Getenv("SPARKVE_ADMIN_PASSWORD"))
}

func parseTrustedProxies(raw string) []netip.Prefix {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var prefixes []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		if pfx, err := netip.ParsePrefix(entry); err == nil {
			addr := pfx.Addr().Unmap()
			bits := pfx.Bits()
			if pfx.Addr().Is4In6() && bits >= 96 {
				bits -= 96
			}
			if norm := netip.PrefixFrom(addr, bits).Masked(); norm.IsValid() {
				prefixes = append(prefixes, norm)
			}
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil && addr.Zone() == "" {
			unmapped := addr.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(unmapped, unmapped.BitLen()))
		}
	}
	return prefixes
}

func isTrustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	if !addr.IsValid() || len(trusted) == 0 {
		return false
	}
	unmapped := addr.Unmap()
	for _, pfx := range trusted {
		if pfx.Contains(unmapped) {
			return true
		}
	}
	return false
}

func parseStrictIP(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(s)
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func parseRemoteAddrIP(remoteAddr string) (netip.Addr, bool) {
	raw := strings.TrimSpace(remoteAddr)
	if raw == "" {
		return netip.Addr{}, false
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		return parseStrictIP(host)
	}
	raw = strings.TrimPrefix(strings.TrimSuffix(raw, "]"), "[")
	return parseStrictIP(raw)
}

func extractRightmostUntrustedXFF(values []string, trusted []netip.Prefix) (netip.Addr, bool) {
	var hops []string
	for _, val := range values {
		for _, part := range strings.Split(val, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				hops = append(hops, trimmed)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		addr, ok := parseStrictIP(hops[i])
		if !ok {
			// Stop immediately on malformed entries so we never step leftward into spoofed values.
			return netip.Addr{}, false
		}
		if !isTrustedProxy(addr, trusted) {
			return addr, true
		}
	}
	return netip.Addr{}, false
}

func clientKey(r *http.Request) string {
	remoteIP, hasRemoteIP := parseRemoteAddrIP(r.RemoteAddr)
	if hasRemoteIP {
		trusted := parseTrustedProxies(os.Getenv("SPARKVE_TRUSTED_PROXIES"))
		if isTrustedProxy(remoteIP, trusted) {
			xffValues := r.Header.Values("X-Forwarded-For")
			if len(xffValues) > 0 {
				if xffIP, ok := extractRightmostUntrustedXFF(xffValues, trusted); ok {
					return xffIP.String()
				}
				return remoteIP.String()
			}
			if realIP, ok := parseStrictIP(r.Header.Get("X-Real-IP")); ok && !isTrustedProxy(realIP, trusted) {
				return realIP.String()
			}
		}
		return remoteIP.String()
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func checksumState(p models.PersistedState) (string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func hmacState(p models.PersistedState, key string) (string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// EnablePersistence activates fail-closed atomic JSON state persistence matching DurableStore.
func (s *Store) EnablePersistence(stateDir, hmacKey string) error {
	dir := strings.TrimSpace(stateDir)
	if dir == "" {
		return nil
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stateDir = absDir
	s.hmacKey = strings.TrimSpace(hmacKey)
	s.integrityError = ""
	if loaded, crlErr := pki.LoadRevokedSerials(absDir); crlErr != nil {
		log.Printf("WARNING: failed to load revoked serials from %s: %v", absDir, crlErr)
	} else {
		for k, v := range loaded {
			if v {
				s.revokedSerials[k] = true
			}
		}
	}
	return s.loadStateLocked()
}

func (s *Store) preserveCorruptLocked() {
	root, err := os.OpenRoot(s.stateDir)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile(stateFileName)
	if err != nil {
		return
	}
	backupName := fmt.Sprintf("%s.corrupt.%d", stateFileName, time.Now().UnixMilli())
	f, err := root.OpenFile(backupName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(raw)
	_ = f.Close()
}

func (s *Store) loadStateLocked() error {
	root, err := os.OpenRoot(s.stateDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	raw, err := root.ReadFile(stateFileName)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		s.integrityError = "Failed to read state file; store locked fail-closed."
		return fmt.Errorf("%s", s.integrityError)
	}
	var env stateEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Payload.SchemaVersion != 1 {
		s.integrityError = "State file schema mismatch or invalid JSON; store locked fail-closed."
		s.preserveCorruptLocked()
		return errors.New(s.integrityError)
	}
	computed, err := checksumState(env.Payload)
	if err != nil || !safeStringEqual(computed, env.ChecksumSHA256) {
		s.integrityError = "State file SHA-256 integrity check failed; store locked fail-closed."
		s.preserveCorruptLocked()
		return errors.New(s.integrityError)
	}
	if s.hmacKey != "" {
		expected, err := hmacState(env.Payload, s.hmacKey)
		if err != nil || env.HMACSHA256 == "" || !safeStringEqual(expected, env.HMACSHA256) {
			s.integrityError = "State file HMAC signature check failed; store locked fail-closed."
			s.preserveCorruptLocked()
			return errors.New(s.integrityError)
		}
	}

	p := env.Payload
	if p.Users != nil {
		s.users = p.Users
	}
	if p.Sessions != nil {
		s.sessions = p.Sessions
	}
	if p.APITokens != nil {
		s.apiTokens = p.APITokens
	}
	if p.Storages != nil {
		s.storages = p.Storages
	}
	if p.Networks != nil {
		s.networks = p.Networks
	}
	if p.IPPools != nil {
		s.ipPools = p.IPPools
	}
	if p.Images != nil {
		s.images = p.Images
	}
	if p.CloudInitTemplates != nil {
		s.ciTpls = p.CloudInitTemplates
	}
	if p.BackupJobs != nil {
		s.backups = p.BackupJobs
	}
	if p.BackupArchives != nil {
		s.archives = p.BackupArchives
	}
	if p.Orchestrators != nil {
		s.orchestrators = p.Orchestrators
	}
	if p.CephPlans != nil {
		s.cephPlans = p.CephPlans
	}
	if p.FirewallRules != nil {
		s.firewallRules = p.FirewallRules
	}
	if p.SnapshotPolicies != nil {
		s.snapshotPolicies = p.SnapshotPolicies
	}
	if p.Integrations != nil {
		s.integrations = p.Integrations
	}
	if p.MigrationPlans != nil {
		s.migrationPlans = p.MigrationPlans
	}
	if p.AuditLog != nil {
		s.auditLog = p.AuditLog
	}
	s.auditAnchorHash = p.AuditAnchorHash
	s.auditTruncatedCount = p.AuditTruncatedCount
	s.maintenanceNodes = make(map[string]bool, len(p.MaintenanceNodes))
	for _, host := range p.MaintenanceNodes {
		if trimmed := strings.TrimSpace(host); trimmed != "" {
			s.maintenanceNodes[trimmed] = true
		}
	}
	return nil
}

func (s *Store) persistLocked() {
	if s.stateDir == "" || s.integrityError != "" {
		return
	}
	now := time.Now().UTC()
	activeSessions := make([]models.StoredSession, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if exp, err := time.Parse(time.RFC3339Nano, sess.ExpiresAt); err == nil && exp.After(now) {
			activeSessions = append(activeSessions, sess)
		}
	}
	if len(activeSessions) > maxSessions {
		activeSessions = activeSessions[len(activeSessions)-maxSessions:]
	}
	s.sessions = activeSessions

	maintList := make([]string, 0, len(s.maintenanceNodes))
	for host, active := range s.maintenanceNodes {
		if active {
			maintList = append(maintList, host)
		}
	}
	sort.Strings(maintList)

	payload := models.PersistedState{
		SchemaVersion:       1,
		UpdatedAt:           now.Format(time.RFC3339Nano),
		Users:               s.users,
		Sessions:            s.sessions,
		APITokens:           s.apiTokens,
		Storages:            s.storages,
		Networks:            s.networks,
		IPPools:             s.ipPools,
		Images:              s.images,
		CloudInitTemplates:  s.ciTpls,
		BackupJobs:          s.backups,
		BackupArchives:      s.archives,
		Orchestrators:       s.orchestrators,
		CephPlans:           s.cephPlans,
		FirewallRules:       s.firewallRules,
		SnapshotPolicies:    s.snapshotPolicies,
		Integrations:        s.integrations,
		MigrationPlans:      s.migrationPlans,
		AuditLog:            s.auditLog,
		AuditAnchorHash:     s.auditAnchorHash,
		AuditTruncatedCount: s.auditTruncatedCount,
		MaintenanceNodes:    maintList,
	}
	sum, err := checksumState(payload)
	if err != nil {
		log.Printf("WARNING: state checksum failed: %v", err)
		return
	}
	env := stateEnvelope{ChecksumSHA256: sum, Payload: payload}
	if s.hmacKey != "" {
		mac, err := hmacState(payload, s.hmacKey)
		if err != nil {
			log.Printf("WARNING: state HMAC failed: %v", err)
			return
		}
		env.HMACSHA256 = mac
	}
	serialized, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		log.Printf("WARNING: state marshal failed: %v", err)
		return
	}
	root, err := os.OpenRoot(s.stateDir)
	if err != nil {
		log.Printf("WARNING: state directory open failed: %v", err)
		return
	}
	defer func() { _ = root.Close() }()

	tmpName := fmt.Sprintf(".state.%d.%s.tmp", os.Getpid(), s.nextIDLocked("tmp"))
	f, err := root.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("WARNING: state temp file open failed: %v", err)
		return
	}
	if _, err := f.Write(serialized); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpName)
		log.Printf("WARNING: state write failed: %v", err)
		return
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpName)
		log.Printf("WARNING: state sync failed: %v", err)
		return
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpName)
		log.Printf("WARNING: state close failed: %v", err)
		return
	}
	if err := root.Rename(tmpName, stateFileName); err != nil {
		_ = root.Remove(tmpName)
		log.Printf("WARNING: state rename failed: %v", err)
		return
	}
	if dir, err := root.Open("."); err != nil {
		log.Printf("WARNING: state directory sync open failed: %v", err)
	} else {
		if err := dir.Sync(); err != nil {
			log.Printf("WARNING: state directory sync failed: %v", err)
		}
		_ = dir.Close()
	}
}

func (s *Store) appendSessionLocked(sess models.StoredSession) {
	now := time.Now().UTC()
	kept := make([]models.StoredSession, 0, len(s.sessions)+1)
	for _, existing := range s.sessions {
		if exp, err := time.Parse(time.RFC3339Nano, existing.ExpiresAt); err == nil && exp.After(now) {
			kept = append(kept, existing)
		}
	}
	kept = append(kept, sess)
	if len(kept) > maxSessions {
		kept = kept[len(kept)-maxSessions:]
	}
	s.sessions = kept
}

func (s *Store) publicUsersLocked() []models.UserAccount {
	out := make([]models.UserAccount, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u.UserAccount)
	}
	return out
}

func (s *Store) publicTokensLocked() []models.APITokenSummary {
	out := make([]models.APITokenSummary, 0, len(s.apiTokens))
	for _, t := range s.apiTokens {
		out = append(out, t.APITokenSummary)
	}
	return out
}

func (s *Store) pruneEnvSessionsLocked(now time.Time) {
	for k, v := range s.envSessions {
		if !v.ExpiresAt.After(now) {
			delete(s.envSessions, k)
		}
	}
	for len(s.envSessions) >= maxEnvSessions {
		for k := range s.envSessions {
			delete(s.envSessions, k)
			break
		}
	}
}

func (s *Store) resolvePrincipal(authHeader string) (tokenPrincipal, string, bool) {
	parts := strings.Fields(strings.TrimSpace(authHeader))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return tokenPrincipal{}, "", false
	}
	raw := strings.TrimSpace(parts[1])
	if len(raw) < 16 || len(raw) > 512 {
		return tokenPrincipal{}, "", false
	}
	digest := hashTokenRaw(raw)
	now := time.Now().UTC()

	s.mu.RLock()
	// 1. Pre-issued static tokens (bootstrap / tests)
	if p, ok := s.tokens[digest]; ok {
		s.mu.RUnlock()
		return p, digest, true
	}

	// 2. Env admin sessions (memory only; prune runs on write paths, filter expired here)
	if sess, ok := s.envSessions[digest]; ok && sess.ExpiresAt.After(now) {
		u := sess.User
		s.mu.RUnlock()
		return tokenPrincipal{Actor: u.Email, Role: u.Role, User: &u}, digest, true
	}

	// 3. Durable local user sessions
	for _, sess := range s.sessions {
		if sess.TokenHash != digest {
			continue
		}
		if exp, err := time.Parse(time.RFC3339Nano, sess.ExpiresAt); err != nil || !exp.After(now) {
			continue
		}
		for _, u := range s.users {
			if u.ID == sess.UserID && u.Status == "active" {
				au := models.AuthUser{ID: u.ID, Name: u.Name, Email: u.Email, Role: u.Role, Realm: u.Realm}
				s.mu.RUnlock()
				return tokenPrincipal{Actor: u.Email, Role: u.Role, User: &au}, digest, true
			}
		}
	}

	// 4. Scoped API tokens (never impersonate creator email/ID on Actor or MFA state)
	for i := range s.apiTokens {
		t := s.apiTokens[i]
		if t.TokenHash != digest || t.Revoked {
			continue
		}
		if t.ExpiresAt != nil {
			if exp, err := time.Parse(time.RFC3339Nano, *t.ExpiresAt); err != nil || !exp.After(now) {
				continue
			}
		}
		var scopes []string
		if len(t.Scopes) > 0 {
			scopes = make([]string, len(t.Scopes))
			copy(scopes, t.Scopes)
		}
		s.mu.RUnlock()
		s.touchAPIToken(t.ID, now)
		au := models.AuthUser{ID: "tok:" + t.ID, Name: "API Token: " + t.Name, Email: "token+" + t.ID + "@sparkve.local", Role: t.Role, Realm: "api-token"}
		return tokenPrincipal{Actor: "tok:" + t.ID, Role: t.Role, User: &au, Scopes: scopes}, digest, true
	}
	s.mu.RUnlock()

	return tokenPrincipal{}, "", false
}

const (
	envSuperAdminID         = "env-superadmin"
	maxMFAChallengeFailures = 3
)

func isEnvSuperAdmin(p tokenPrincipal) bool {
	return (p.User != nil && p.User.ID == envSuperAdminID) || p.Actor == envSuperAdminID
}

func mfaAccountKey(p tokenPrincipal) (string, bool) {
	if isEnvSuperAdmin(p) {
		return "", false
	}
	if p.User != nil {
		if strings.HasPrefix(p.User.ID, "tok:") {
			return "", false
		}
		if p.User.ID != "" {
			return p.User.ID, true
		}
	}
	if strings.HasPrefix(p.Actor, "tok:") || strings.TrimSpace(p.Actor) == "" {
		return "", false
	}
	return p.Actor, true
}

func (s *Store) touchAPIToken(id string, now time.Time) {
	s.apiTokenTouchMu.Lock()
	if s.apiTokenLastTouch == nil {
		s.apiTokenLastTouch = make(map[string]time.Time)
	}
	if len(s.apiTokenLastTouch) >= 512 {
		cutoff := now.Add(-5 * time.Minute)
		for k, ts := range s.apiTokenLastTouch {
			if ts.Before(cutoff) {
				delete(s.apiTokenLastTouch, k)
			}
		}
		for len(s.apiTokenLastTouch) >= 4096 {
			for k := range s.apiTokenLastTouch {
				delete(s.apiTokenLastTouch, k)
				break
			}
		}
	}
	prev := s.apiTokenLastTouch[id]
	if !prev.IsZero() && now.Sub(prev) < 30*time.Second {
		s.apiTokenTouchMu.Unlock()
		return
	}
	s.apiTokenLastTouch[id] = now
	s.apiTokenTouchMu.Unlock()
	stamp := now.Format(time.RFC3339Nano)
	go func() {
		s.mu.Lock()
		for i := range s.apiTokens {
			if s.apiTokens[i].ID == id {
				s.apiTokens[i].LastUsedAt = &stamp
				break
			}
		}
		s.mu.Unlock()
	}()
}

type mfaChallenge struct {
	UserID    string
	ExpiresAt time.Time
	Failures  int
}

type authChallengeStore struct {
	mu    sync.Mutex
	items map[string]mfaChallenge
}

func newAuthChallengeStore() *authChallengeStore {
	return &authChallengeStore{items: make(map[string]mfaChallenge)}
}

func (c *authChallengeStore) issue(userID string, now time.Time, ttl time.Duration) (string, error) {
	raw, hash, _, err := generateOpaqueToken("svm")
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range c.items {
		if !v.ExpiresAt.After(now) {
			delete(c.items, k)
		}
	}
	if len(c.items) >= 2048 {
		return "", errors.New("too many pending MFA challenges")
	}
	c.items[hash] = mfaChallenge{UserID: userID, ExpiresAt: now.Add(ttl)}
	return raw, nil
}

func (c *authChallengeStore) reserveAttempt(raw string, now time.Time) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 16 || len(raw) > 512 {
		return "", "", false
	}
	hash := hashTokenRaw(raw)
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.items[hash]
	if !ok {
		return "", "", false
	}
	if !ch.ExpiresAt.After(now) || ch.Failures >= maxMFAChallengeFailures {
		delete(c.items, hash)
		return "", "", false
	}
	// Reserve this attempt slot atomically before running VerifyActive so concurrent requests
	// cannot exceed maxMFAChallengeFailures or burn extra recovery codes after exhaustion.
	ch.Failures++
	c.items[hash] = ch
	return ch.UserID, hash, true
}

func (c *authChallengeStore) finalizeFailure(hash string) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.items[hash]
	if !ok {
		return 0, true
	}
	if ch.Failures >= maxMFAChallengeFailures {
		delete(c.items, hash)
		return 0, true
	}
	return maxMFAChallengeFailures - ch.Failures, false
}

func (c *authChallengeStore) complete(hash string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.items[hash]
	if !ok {
		return false
	}
	delete(c.items, hash)
	return ch.ExpiresAt.After(now)
}

func hasTokenScope(scopes []string, want string) bool {
	for _, sc := range scopes {
		if strings.EqualFold(strings.TrimSpace(sc), want) {
			return true
		}
	}
	return false
}

var allowedTokenScopes = map[string]bool{
	"metrics:scrape": true,
	"cluster:read":   true,
	"audit:read":     true,
}

func sanitizeTokenScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		norm := strings.ToLower(strings.TrimSpace(s))
		if norm == "" {
			continue
		}
		if !allowedTokenScopes[norm] {
			return nil, fmt.Errorf("unsupported API token scope %q", norm)
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out, nil
}

func (s *Store) registerAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/status", func(w http.ResponseWriter, r *http.Request) {
		envConfigured := envAdminPassword() != ""
		s.mu.RLock()
		needsSetup := !envConfigured && len(s.users) == 0
		s.mu.RUnlock()

		var user *models.AuthUser
		authenticated := false
		if p, _, ok := s.resolvePrincipal(r.Header.Get("Authorization")); ok {
			authenticated = true
			if p.User != nil {
				user = p.User
			} else {
				user = &models.AuthUser{ID: "token", Name: p.Actor, Email: p.Actor, Role: p.Role, Realm: "env-bootstrap"}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"needsSetup":            needsSetup,
			"envPasswordConfigured": envConfigured,
			"authenticated":         authenticated,
			"user":                  user,
		})
	})

	mux.HandleFunc("POST /api/auth/setup", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		key := "setup:" + clientKey(r)
		if allowed, retry := s.limiter.Check(key, now); !allowed {
			writeTooManyRequests(w, r, retry, fmt.Sprintf("Too many attempts. Retry in %ds.", retry))
			return
		}
		s.mu.RLock()
		locked := s.integrityError != ""
		userCount := len(s.users)
		s.mu.RUnlock()
		if locked {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "State store integrity check failed; initial setup is locked.", "code": "STATE_STORE_LOCKED"})
			return
		}
		if envAdminPassword() != "" {
			s.limiter.RecordFailure(key, now)
			writeJSON(w, http.StatusConflict, map[string]string{"error": "SPARKVE_ADMIN_PASSWORD is configured in environment; use Sign In instead."})
			return
		}
		if userCount > 0 {
			s.limiter.RecordFailure(key, now)
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Initial administrator account has already been claimed."})
			return
		}
		var req struct {
			Name     string `json:"name"`
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			s.limiter.RecordFailure(key, now)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON payload."})
			return
		}
		name := strings.TrimSpace(req.Name)
		emailAddr, emailErr := mail.ParseAddress(strings.TrimSpace(req.Email))
		if len(name) < 2 || len(name) > 80 || emailErr != nil || len(req.Password) < 10 || len(req.Password) > 256 {
			s.limiter.RecordFailure(key, now)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Provide name, valid email, and password (min 10 chars)."})
			return
		}
		saltHex, hashHex, err := HashPasswordPBKDF2(req.Password)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to hash password."})
			return
		}
		rawTok, tokHash, _, err := generateOpaqueToken("svs")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to issue session token."})
			return
		}
		emailLower := strings.ToLower(emailAddr.Address)
		nowStr := now.Format(time.RFC3339Nano)
		expStr := now.Add(sessionTTL).Format(time.RFC3339Nano)
		host := agent.DiscoverHost().Hostname

		s.mu.Lock()
		if s.integrityError != "" {
			s.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "State store integrity check failed; initial setup is locked.", "code": "STATE_STORE_LOCKED"})
			return
		}
		if len(s.users) > 0 {
			s.mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Initial administrator account has already been claimed."})
			return
		}
		userID := s.nextIDLocked("usr")
		newUser := models.StoredUser{
			UserAccount: models.UserAccount{
				ID: userID, Name: name, Email: emailLower, Role: models.RoleSuperAdmin, Realm: "sparkve-local", LastActive: &nowStr, Status: "active",
			},
			PasswordAlgo: pbkdf2AlgoName, PasswordIter: pbkdf2Iterations, PasswordSaltHex: saltHex, PasswordHashHex: hashHex,
		}
		newSess := models.StoredSession{ID: s.nextIDLocked("ses"), TokenHash: tokHash, UserID: userID, CreatedAt: nowStr, ExpiresAt: expStr}
		s.users = append(s.users, newUser)
		s.appendSessionLocked(newSess)
		s.mu.Unlock()

		pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		pgUserErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertUser, user: newUser})
		pgCancel()
		if pgUserErr != nil {
			s.mu.Lock()
			s.removeUserAndSessionLocked(userID, newSess.ID)
			s.mu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist administrator account to PostgreSQL.")
			return
		}
		pgCtx, pgCancel = context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		pgSessErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertSession, session: newSess})
		pgCancel()
		if pgSessErr != nil {
			s.mu.Lock()
			s.removeUserAndSessionLocked(userID, newSess.ID)
			s.mu.Unlock()
			delCtx, delCancel := context.WithTimeout(context.Background(), criticalPGSyncTimeout)
			_ = s.syncCriticalPG(delCtx, pgWriteOp{kind: pgOpDeleteUser, id: userID})
			delCancel()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist initial session to PostgreSQL.")
			return
		}

		s.mu.Lock()
		s.recordAuditLocked(emailLower, models.RoleSuperAdmin, "auth:setup", userID, host, "success", "Claimed initial SuperAdmin account")
		s.mu.Unlock()

		writeJSON(w, http.StatusCreated, map[string]any{
			"token":     rawTok,
			"expiresAt": expStr,
			"user":      models.AuthUser{ID: userID, Name: name, Email: emailLower, Role: models.RoleSuperAdmin, Realm: "sparkve-local"},
		})
	})

	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		cKey := clientKey(r)
		capLockKey := "captcha-lock:" + cKey
		if allowed, retry := s.captchaFailLimiter.Check(capLockKey, now); !allowed {
			writeCaptchaProblem(w, r, http.StatusTooManyRequests, "CAPTCHA_LOCKED", fmt.Sprintf("Locked for 15 minutes after 10 invalid CAPTCHA attempts. Retry in %ds.", retry), nil, &retry)
			return
		}
		key := "login:" + cKey
		if allowed, retry := s.limiter.Check(key, now); !allowed {
			writeTooManyRequests(w, r, retry, fmt.Sprintf("Too many failed sign-in attempts. Retry in %ds.", retry))
			return
		}
		var req struct {
			Email         string `json:"email"`
			Password      string `json:"password"`
			CaptchaID     string `json:"captchaId"`
			CaptchaAnswer string `json:"captchaAnswer"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			s.limiter.RecordFailure(key, now)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON payload."})
			return
		}
		emailLower := strings.ToLower(strings.TrimSpace(req.Email))
		if len(emailLower) < 2 || req.Password == "" || len(req.Password) > 256 {
			s.limiter.RecordFailure(key, now)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid email/username and password are required."})
			return
		}
		host := agent.DiscoverHost().Hostname
		if strings.TrimSpace(os.Getenv("SPARKVE_CAPTCHA_REQUIRED")) != "0" {
			if !s.captcha.Verify(req.CaptchaID, req.CaptchaAnswer) {
				s.captchaFailLimiter.RecordFailure(capLockKey, now)
				if allowed, retry := s.captchaFailLimiter.Check(capLockKey, now); !allowed {
					s.mu.Lock()
					s.recordAuditLocked(emailLower, models.RoleAuditor, "auth:login", "session", host, "denied", "Locked for 15 minutes after 10 invalid CAPTCHA attempts")
					s.mu.Unlock()
					writeCaptchaProblem(w, r, http.StatusTooManyRequests, "CAPTCHA_LOCKED", fmt.Sprintf("Locked for 15 minutes after 10 invalid CAPTCHA attempts. Retry in %ds.", retry), nil, &retry)
					return
				}
				rem := s.captchaFailLimiter.RemainingAttempts(capLockKey, now)
				s.mu.Lock()
				s.recordAuditLocked(emailLower, models.RoleAuditor, "auth:login", "session", host, "denied", "Invalid or expired CAPTCHA challenge")
				s.mu.Unlock()
				writeCaptchaProblem(w, r, http.StatusBadRequest, "INVALID_CAPTCHA", fmt.Sprintf("Invalid or expired CAPTCHA challenge. %d attempt(s) remaining before 15-minute lockout.", rem), &rem, nil)
				return
			}
			s.captchaFailLimiter.Clear(capLockKey)
		}

		if envPw := envAdminPassword(); envPw != "" && (emailLower == "admin" || emailLower == "admin@sparkve.local" || emailLower == "superadmin") && safeStringEqual(req.Password, envPw) {
			s.mu.Lock()
			if s.integrityError != "" {
				s.mu.Unlock()
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "State store integrity check failed; sign-in is locked.", "code": "STATE_STORE_LOCKED"})
				return
			}
			s.limiter.Clear(key)
			rawTok, tokHash, _, err := generateOpaqueToken("svs")
			if err != nil {
				s.mu.Unlock()
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to issue session token."})
				return
			}
			exp := now.Add(sessionTTL)
			user := models.AuthUser{ID: envSuperAdminID, Name: "Environment SuperAdmin", Email: "admin@sparkve.local", Role: models.RoleSuperAdmin, Realm: "env-bootstrap"}
			s.pruneEnvSessionsLocked(now)
			s.envSessions[tokHash] = envSession{User: user, ExpiresAt: exp}
			s.recordAuditLocked(user.Email, user.Role, "auth:login", user.ID, host, "success", "Authenticated via environment admin credential")
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"token": rawTok, "expiresAt": exp.Format(time.RFC3339Nano), "user": user})
			return
		}

		s.mu.RLock()
		var matched *models.StoredUser
		for i := range s.users {
			if strings.EqualFold(s.users[i].Email, emailLower) && s.users[i].Status == "active" {
				copyU := s.users[i]
				matched = &copyU
				break
			}
		}
		s.mu.RUnlock()

		var passwordOK bool
		if matched == nil {
			// Constant-work dummy derivation to avoid leaking whether an email exists.
			_ = VerifyPasswordPBKDF2(req.Password, dummySaltHex, dummyHashHex, pbkdf2Iterations)
		} else {
			passwordOK = VerifyPasswordPBKDF2(req.Password, matched.PasswordSaltHex, matched.PasswordHashHex, matched.PasswordIter)
		}
		if matched == nil || !passwordOK {
			s.limiter.RecordFailure(key, now)
			s.mu.Lock()
			s.recordAuditLocked(emailLower, models.RoleAuditor, "auth:login", "session", host, "denied", "Invalid credentials")
			s.mu.Unlock()
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid credentials."})
			return
		}

		// Fail closed if state.json failed integrity verification on local login path.
		s.mu.RLock()
		storeIntegrityErr := s.integrityError
		s.mu.RUnlock()
		if storeIntegrityErr != "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "State store integrity check failed; sign-in is locked.", "code": "STATE_STORE_LOCKED"})
			return
		}

		// Fail closed when user record declares MFA enabled but encrypted TOTP secret store is unavailable.
		totpEnabled := s.totpStore.Status(matched.ID).Enabled
		if matched.MFAEnabled && !totpEnabled {
			writeProblem(w, r, http.StatusServiceUnavailable, "MFA_UNAVAILABLE", "Account requires TOTP MFA, but encrypted MFA enrollment state is unavailable.")
			return
		}

		// Enforce single-use TOTP login challenge when active MFA is enrolled for this user.
		if totpEnabled {
			chTok, chErr := s.authChallenges.issue(matched.ID, now, 90*time.Second)
			if chErr != nil {
				writeProblem(w, r, http.StatusServiceUnavailable, "MFA_CHALLENGE_ERROR", "Unable to issue MFA challenge.")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"mfaRequired":    true,
				"challengeToken": chTok,
				"expiresInSec":   90,
			})
			return
		}

		s.limiter.Clear(key)
		rawTok, tokHash, _, err := generateOpaqueToken("svs")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to issue session token."})
			return
		}
		nowStr := now.Format(time.RFC3339Nano)
		expStr := now.Add(sessionTTL).Format(time.RFC3339Nano)
		s.mu.Lock()
		var prevLastActive *string
		var updatedUser models.StoredUser
		userFound := false
		for i := range s.users {
			if s.users[i].ID == matched.ID {
				prevLastActive = s.users[i].LastActive
				s.users[i].LastActive = &nowStr
				updatedUser = s.users[i]
				userFound = true
				break
			}
		}
		newSess := models.StoredSession{ID: s.nextIDLocked("ses"), TokenHash: tokHash, UserID: matched.ID, CreatedAt: nowStr, ExpiresAt: expStr}
		s.appendSessionLocked(newSess)
		s.mu.Unlock()

		if userFound {
			pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
			pgUserErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertUser, user: updatedUser})
			pgCancel()
			if pgUserErr != nil {
				s.mu.Lock()
				s.restoreUserLastActiveAndRemoveSessionLocked(matched.ID, prevLastActive, newSess.ID)
				s.mu.Unlock()
				writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist login state to PostgreSQL.")
				return
			}
		}
		pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		pgSessErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertSession, session: newSess})
		pgCancel()
		if pgSessErr != nil {
			s.mu.Lock()
			s.restoreUserLastActiveAndRemoveSessionLocked(matched.ID, prevLastActive, newSess.ID)
			s.mu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist session to PostgreSQL.")
			return
		}

		s.mu.Lock()
		s.recordAuditLocked(matched.Email, matched.Role, "auth:login", matched.ID, host, "success", "Authenticated via local PBKDF2-SHA256 session")
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"token":     rawTok,
			"expiresAt": expStr,
			"user":      models.AuthUser{ID: matched.ID, Name: matched.Name, Email: matched.Email, Role: matched.Role, Realm: matched.Realm},
		})
	})

	mux.HandleFunc("POST /api/auth/login/mfa", func(w http.ResponseWriter, r *http.Request) {
		rlKey, rlNow, allowed := s.allowTOTPRateLimit(w, r)
		if !allowed {
			return
		}
		var req struct {
			ChallengeToken string `json:"challengeToken"`
			Code           string `json:"code"`
		}
		if err := decodeJSON(w, r, 2048, &req); err != nil {
			s.totpLimiter.RecordFailure(rlKey, rlNow)
			writeProblem(w, r, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload.")
			return
		}
		s.mu.RLock()
		preIntegrityErr := s.integrityError
		s.mu.RUnlock()
		if preIntegrityErr != "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "State store integrity check failed; sign-in is locked.", "code": "STATE_STORE_LOCKED"})
			return
		}
		userID, chHash, ok := s.authChallenges.reserveAttempt(req.ChallengeToken, rlNow)
		if !ok {
			s.totpLimiter.RecordFailure(rlKey, rlNow)
			writeProblem(w, r, http.StatusUnauthorized, "INVALID_MFA_CHALLENGE", "Invalid or expired MFA challenge.")
			return
		}
		if !s.totpStore.VerifyActive(userID, req.Code, rlNow) {
			s.totpLimiter.RecordFailure(rlKey, rlNow)
			s.authChallenges.finalizeFailure(chHash)
			writeProblem(w, r, http.StatusUnauthorized, "INVALID_TOTP_CODE", "Invalid TOTP or recovery code.")
			return
		}
		if !s.authChallenges.complete(chHash, rlNow) {
			s.totpLimiter.RecordFailure(rlKey, rlNow)
			writeProblem(w, r, http.StatusUnauthorized, "INVALID_MFA_CHALLENGE", "Invalid or expired MFA challenge.")
			return
		}
		s.mu.RLock()
		var matched *models.StoredUser
		for i := range s.users {
			if s.users[i].ID == userID && s.users[i].Status == "active" {
				cp := s.users[i]
				matched = &cp
				break
			}
		}
		s.mu.RUnlock()
		if matched == nil {
			writeProblem(w, r, http.StatusUnauthorized, "ACCOUNT_UNAVAILABLE", "User account no longer active.")
			return
		}
		s.totpLimiter.Clear(rlKey)
		s.limiter.Clear("login:" + clientKey(r))
		rawTok, tokHash, _, err := generateOpaqueToken("svs")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to issue session token."})
			return
		}
		nowStr := rlNow.Format(time.RFC3339Nano)
		expStr := rlNow.Add(sessionTTL).Format(time.RFC3339Nano)
		host := agent.DiscoverHost().Hostname
		s.mu.Lock()
		var prevLastActive *string
		var updatedUser models.StoredUser
		userFound := false
		for i := range s.users {
			if s.users[i].ID == matched.ID {
				prevLastActive = s.users[i].LastActive
				s.users[i].LastActive = &nowStr
				updatedUser = s.users[i]
				userFound = true
				break
			}
		}
		newSess := models.StoredSession{ID: s.nextIDLocked("ses"), TokenHash: tokHash, UserID: matched.ID, CreatedAt: nowStr, ExpiresAt: expStr}
		s.appendSessionLocked(newSess)
		s.mu.Unlock()

		if userFound {
			pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
			pgUserErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertUser, user: updatedUser})
			pgCancel()
			if pgUserErr != nil {
				s.mu.Lock()
				s.restoreUserLastActiveAndRemoveSessionLocked(matched.ID, prevLastActive, newSess.ID)
				s.mu.Unlock()
				writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist login state to PostgreSQL.")
				return
			}
		}
		pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		pgSessErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertSession, session: newSess})
		pgCancel()
		if pgSessErr != nil {
			s.mu.Lock()
			s.restoreUserLastActiveAndRemoveSessionLocked(matched.ID, prevLastActive, newSess.ID)
			s.mu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist session to PostgreSQL.")
			return
		}

		s.mu.Lock()
		s.recordAuditLocked(matched.Email, matched.Role, "auth:login-mfa", matched.ID, host, "success", "Authenticated via PBKDF2-SHA256 + TOTP MFA")
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"token":     rawTok,
			"expiresAt": expStr,
			"user":      models.AuthUser{ID: matched.ID, Name: matched.Name, Email: matched.Email, Role: matched.Role, Realm: matched.Realm},
		})
	})

	mux.HandleFunc("GET /api/auth/me", s.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, p tokenPrincipal) {
		writeJSON(w, http.StatusOK, map[string]any{"user": p.User})
	}))

	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if _, digest, ok := s.resolvePrincipal(r.Header.Get("Authorization")); ok {
			s.mu.Lock()
			delete(s.envSessions, digest)
			filtered := make([]models.StoredSession, 0, len(s.sessions))
			var removed []models.StoredSession
			for _, sess := range s.sessions {
				if sess.TokenHash != digest {
					filtered = append(filtered, sess)
				} else {
					removed = append(removed, sess)
				}
			}
			s.sessions = filtered
			s.mu.Unlock()

			for i, sess := range removed {
				pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
				pgErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpDeleteSession, id: sess.ID})
				pgCancel()
				if pgErr != nil {
					s.mu.Lock()
					for _, restore := range removed[i:] {
						s.appendSessionLocked(restore)
					}
					s.persistLocked()
					s.mu.Unlock()
					writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to revoke session in PostgreSQL.")
					return
				}
			}

			s.mu.Lock()
			s.persistLocked()
			s.mu.Unlock()
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("POST /api/auth/users", s.withPerm(rbac.ActionManageRBAC, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req struct {
			Name     string      `json:"name"`
			Email    string      `json:"email"`
			Role     models.Role `json:"role"`
			Password string      `json:"password"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON payload."})
			return
		}
		name := strings.TrimSpace(req.Name)
		emailAddr, err := mail.ParseAddress(strings.TrimSpace(req.Email))
		if len(name) < 2 || len(name) > 80 || err != nil || !validRoles[req.Role] || len(req.Password) < 10 || len(req.Password) > 256 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid name, email, role, and password (min 10 chars) required."})
			return
		}
		emailLower := strings.ToLower(emailAddr.Address)
		saltHex, hashHex, err := HashPasswordPBKDF2(req.Password)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to hash password."})
			return
		}
		host := agent.DiscoverHost().Hostname
		s.mu.Lock()
		for _, u := range s.users {
			if strings.EqualFold(u.Email, emailLower) {
				s.mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": "A user with this email already exists."})
				return
			}
		}
		u := models.StoredUser{
			UserAccount:     models.UserAccount{ID: s.nextIDLocked("usr"), Name: name, Email: emailLower, Role: req.Role, Realm: "sparkve-local", Status: "active"},
			PasswordAlgo:    pbkdf2AlgoName,
			PasswordIter:    pbkdf2Iterations,
			PasswordSaltHex: saltHex,
			PasswordHashHex: hashHex,
		}
		s.users = append(s.users, u)
		s.mu.Unlock()
		pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		pgErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertUser, user: u})
		pgCancel()
		if pgErr != nil {
			s.mu.Lock()
			for i := range s.users {
				if s.users[i].ID == u.ID {
					s.users = append(s.users[:i], s.users[i+1:]...)
					break
				}
			}
			s.mu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist user account to PostgreSQL.")
			return
		}
		s.mu.Lock()
		s.recordAuditLocked(p.Actor, p.Role, "rbac:user-create", emailLower, host, "success", "Created local user with role "+string(req.Role))
		s.mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"user": u.UserAccount, "overview": s.buildOverview()})
	}))

	mux.HandleFunc("DELETE /api/auth/users/{id}", s.withPerm(rbac.ActionManageRBAC, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		if p.User != nil && p.User.ID == id {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "You cannot delete your own active account."})
			return
		}
		host := agent.DiscoverHost().Hostname
		s.mu.Lock()
		idx := -1
		activeSuper := 0
		for i, u := range s.users {
			if u.Role == models.RoleSuperAdmin && u.Status == "active" {
				activeSuper++
			}
			if u.ID == id {
				idx = i
			}
		}
		if idx == -1 {
			s.mu.Unlock()
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "User not found."})
			return
		}
		target := s.users[idx]
		if target.Role == models.RoleSuperAdmin && activeSuper <= 1 {
			s.mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Cannot delete the last active SuperAdmin."})
			return
		}
		s.users = append(s.users[:idx], s.users[idx+1:]...)
		kept := make([]models.StoredSession, 0, len(s.sessions))
		var removedSessions []models.StoredSession
		for _, sess := range s.sessions {
			if sess.UserID != id {
				kept = append(kept, sess)
			} else {
				removedSessions = append(removedSessions, sess)
			}
		}
		s.sessions = kept
		s.mu.Unlock()

		pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		pgErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpDeleteUser, id: id})
		pgCancel()
		if pgErr != nil {
			s.mu.Lock()
			s.users = append(s.users, target)
			for _, sess := range removedSessions {
				s.appendSessionLocked(sess)
			}
			s.mu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to delete user account from PostgreSQL.")
			return
		}

		if err := s.totpStore.Disable(id); err != nil && !errors.Is(err, totp.ErrNotEnrolled) {
			// #nosec G706 -- id matches an existing store.users entry and is quoted with %q.
			log.Printf("WARNING: failed to disable TOTP enrollment for deleted user %q: %v", id, err)
		}
		s.mu.Lock()
		s.recordAuditLocked(p.Actor, p.Role, "rbac:user-delete", target.Email, host, "success", "Removed local user")
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"deletedId": id, "overview": s.buildOverview()})
	}))

	mux.HandleFunc("POST /api/auth/tokens", s.withPerm(rbac.ActionManageRBAC, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req struct {
			Name          string      `json:"name"`
			Role          models.Role `json:"role"`
			Scopes        []string    `json:"scopes,omitempty"`
			ExpiresInDays int         `json:"expiresInDays"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON payload."})
			return
		}
		scopes, scopeErr := sanitizeTokenScopes(req.Scopes)
		if scopeErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": scopeErr.Error()})
			return
		}
		name := strings.TrimSpace(req.Name)
		if req.ExpiresInDays == 0 {
			req.ExpiresInDays = 30
		}
		if len(name) < 2 || len(name) > 64 || !validRoles[req.Role] || req.ExpiresInDays < 1 || req.ExpiresInDays > 365 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid API token configuration."})
			return
		}
		rawTok, tokHash, prefix, err := generateOpaqueToken("svk")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to generate token."})
			return
		}
		now := time.Now().UTC()
		createdAt := now.Format(time.RFC3339Nano)
		expiresAt := now.Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour).Format(time.RFC3339Nano)
		host := agent.DiscoverHost().Hostname

		s.mu.Lock()
		tok := models.StoredAPIToken{
			APITokenSummary: models.APITokenSummary{
				ID: s.nextIDLocked("tok"), Name: name, Prefix: prefix, Role: req.Role, Scopes: scopes, CreatedBy: p.Actor, CreatedAt: createdAt, ExpiresAt: &expiresAt, Revoked: false,
			},
			TokenHash: tokHash,
		}
		s.apiTokens = append([]models.StoredAPIToken{tok}, s.apiTokens...)
		s.mu.Unlock()
		pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		pgErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertAPIToken, apiToken: tok})
		pgCancel()
		if pgErr != nil {
			s.mu.Lock()
			for i := range s.apiTokens {
				if s.apiTokens[i].ID == tok.ID {
					s.apiTokens = append(s.apiTokens[:i], s.apiTokens[i+1:]...)
					break
				}
			}
			s.mu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist API token to PostgreSQL.")
			return
		}
		s.mu.Lock()
		s.recordAuditLocked(p.Actor, p.Role, "rbac:token-create", name, host, "success", "Issued scoped API token "+prefix)
		s.mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"token": rawTok, "tokenSummary": tok.APITokenSummary, "overview": s.buildOverview()})
	}))

	mux.HandleFunc("DELETE /api/auth/tokens/{id}", s.withPerm(rbac.ActionManageRBAC, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		host := agent.DiscoverHost().Hostname
		s.mu.Lock()
		found := false
		var tokName, tokPrefix string
		var prevRevoked bool
		for i := range s.apiTokens {
			if s.apiTokens[i].ID == id {
				prevRevoked = s.apiTokens[i].Revoked
				s.apiTokens[i].Revoked = true
				tokName = s.apiTokens[i].Name
				tokPrefix = s.apiTokens[i].Prefix
				found = true
				break
			}
		}
		if !found {
			s.mu.Unlock()
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "API token not found."})
			return
		}
		s.mu.Unlock()

		pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		pgErr := s.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpRevokeAPIToken, id: id})
		pgCancel()
		if pgErr != nil {
			s.mu.Lock()
			for i := range s.apiTokens {
				if s.apiTokens[i].ID == id {
					s.apiTokens[i].Revoked = prevRevoked
					break
				}
			}
			s.mu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to revoke API token in PostgreSQL.")
			return
		}

		s.apiTokenTouchMu.Lock()
		delete(s.apiTokenLastTouch, id)
		s.apiTokenTouchMu.Unlock()
		s.mu.Lock()
		s.recordAuditLocked(p.Actor, p.Role, "rbac:token-revoke", tokName, host, "success", "Revoked API token "+tokPrefix)
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"revokedId": id, "overview": s.buildOverview()})
	}))
}

func (s *Store) removeUserAndSessionLocked(userID, sessionID string) {
	for i := range s.users {
		if s.users[i].ID == userID {
			s.users = append(s.users[:i], s.users[i+1:]...)
			break
		}
	}
	for i := range s.sessions {
		if s.sessions[i].ID == sessionID {
			s.sessions = append(s.sessions[:i], s.sessions[i+1:]...)
			break
		}
	}
}

func (s *Store) restoreUserLastActiveAndRemoveSessionLocked(userID string, prevLastActive *string, sessionID string) {
	for i := range s.users {
		if s.users[i].ID == userID {
			s.users[i].LastActive = prevLastActive
			break
		}
	}
	for i := range s.sessions {
		if s.sessions[i].ID == sessionID {
			s.sessions = append(s.sessions[:i], s.sessions[i+1:]...)
			break
		}
	}
}
