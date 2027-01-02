// Package api — authoritative PostgreSQL hydration, fail-closed security sync,
// and non-blocking write-through worker across durable v0.14.0 control-plane tables (ARCH-05 / ARCH-06 / B20).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sparkve/sparkved/internal/db"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/reconcile"
	"github.com/sparkve/sparkved/internal/secrets"
	"github.com/sparkve/sparkved/internal/totp"
)

const (
	criticalPGSyncTimeout = 4 * time.Second
	totpKeyringPrefix     = "kr:v1:"
)

var (
	errTOTPPGSync   = errors.New("failed to persist TOTP enrollment to PostgreSQL")
	totpEnvelopeAAD = []byte("sparkve:totp_enrollments:v1")
)

type keyringTOTPEnvelope struct {
	kr *secrets.Keyring
}

func (e *keyringTOTPEnvelope) Seal(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if e == nil || e.kr == nil {
		return "", secrets.ErrKeyMissing
	}
	env, err := e.kr.EncryptWithAAD([]byte(plaintext), totpEnvelopeAAD)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	return totpKeyringPrefix + string(raw), nil
}

func (e *keyringTOTPEnvelope) Open(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if e == nil || e.kr == nil {
		return "", secrets.ErrKeyMissing
	}
	rawJSON, ok := strings.CutPrefix(ciphertext, totpKeyringPrefix)
	if !ok {
		return "", errors.New("unsupported TOTP envelope prefix")
	}
	var env secrets.Envelope
	if err := json.Unmarshal([]byte(rawJSON), &env); err != nil {
		return "", fmt.Errorf("decode TOTP keyring envelope: %w", err)
	}
	plain, err := e.kr.DecryptWithAAD(env, totpEnvelopeAAD)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

type pgTOTPHook struct {
	store      *Store
	mu         sync.Mutex
	initial    []db.TOTPEnrollmentRecord
	enrolledAt map[string]time.Time
}

func extractEnvelopeKeyID(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var env secrets.Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return ""
	}
	return env.KeyID
}

func stripKeyringPrefix(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	rawJSON, ok := strings.CutPrefix(s, totpKeyringPrefix)
	if !ok {
		return nil, errors.New("expected keyring-sealed TOTP secret")
	}
	return []byte(rawJSON), nil
}

func (h *pgTOTPHook) LoadRecords() ([]totp.Record, error) {
	h.mu.Lock()
	recs := h.initial
	h.initial = nil
	if h.enrolledAt == nil {
		h.enrolledAt = make(map[string]time.Time, len(recs))
	}
	out := make([]totp.Record, 0, len(recs))
	for _, r := range recs {
		var pending, active string
		if len(r.PendingSecretEnc) > 0 {
			pending = totpKeyringPrefix + string(r.PendingSecretEnc)
		}
		if len(r.ActiveSecretEnc) > 0 {
			active = totpKeyringPrefix + string(r.ActiveSecretEnc)
		}
		if r.EnrolledAt != nil && !r.EnrolledAt.IsZero() {
			h.enrolledAt[r.UserID] = r.EnrolledAt.UTC()
		}
		out = append(out, totp.Record{
			AccountKey:     r.UserID,
			PendingSecret:  pending,
			ActiveSecret:   active,
			LastUsedStep:   r.LastUsedStep,
			RecoveryHashes: r.RecoveryHashes,
			UpdatedAt:      r.UpdatedAt,
		})
	}
	h.mu.Unlock()
	return out, nil
}

func (h *pgTOTPHook) SaveRecord(rec totp.Record) error {
	pendingEnc, err := stripKeyringPrefix(rec.PendingSecret)
	if err != nil {
		return err
	}
	activeEnc, err := stripKeyringPrefix(rec.ActiveSecret)
	if err != nil {
		return err
	}
	keyID := extractEnvelopeKeyID(activeEnc)
	if keyID == "" {
		keyID = extractEnvelopeKeyID(pendingEnc)
	}
	enabled := len(activeEnc) > 0
	updatedAt := rec.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}

	var enrolledAt *time.Time
	h.mu.Lock()
	if h.enrolledAt == nil {
		h.enrolledAt = make(map[string]time.Time)
	}
	if enabled {
		if prev, ok := h.enrolledAt[rec.AccountKey]; ok && !prev.IsZero() {
			cp := prev
			enrolledAt = &cp
		} else {
			cp := updatedAt
			enrolledAt = &cp
		}
	}
	h.mu.Unlock()

	dbRec := db.TOTPEnrollmentRecord{
		UserID:           rec.AccountKey,
		PendingSecretEnc: pendingEnc,
		ActiveSecretEnc:  activeEnc,
		KeyID:            keyID,
		LastUsedStep:     rec.LastUsedStep,
		RecoveryHashes:   rec.RecoveryHashes,
		Enabled:          enabled,
		EnrolledAt:       enrolledAt,
		UpdatedAt:        updatedAt,
	}
	ctx, cancel := context.WithTimeout(context.Background(), criticalPGSyncTimeout)
	defer cancel()
	if err := h.store.syncCriticalPG(ctx, pgWriteOp{kind: pgOpUpsertTOTPEnrollment, totpRecord: dbRec}); err != nil {
		return fmt.Errorf("%w: %w", errTOTPPGSync, err)
	}

	h.mu.Lock()
	if enabled && enrolledAt != nil {
		h.enrolledAt[rec.AccountKey] = *enrolledAt
	} else {
		delete(h.enrolledAt, rec.AccountKey)
	}
	h.mu.Unlock()
	return nil
}

func (h *pgTOTPHook) DeleteRecord(accountKey string) error {
	ctx, cancel := context.WithTimeout(context.Background(), criticalPGSyncTimeout)
	defer cancel()
	if err := h.store.syncCriticalPG(ctx, pgWriteOp{kind: pgOpDeleteTOTPEnrollment, id: accountKey}); err != nil {
		return fmt.Errorf("%w: %w", errTOTPPGSync, err)
	}
	h.mu.Lock()
	delete(h.enrolledAt, accountKey)
	h.mu.Unlock()
	return nil
}

type pgOpKind uint8

const (
	pgOpAudit pgOpKind = iota
	pgOpUpsertUser
	pgOpDeleteUser
	pgOpUpsertSession
	pgOpDeleteSession
	pgOpUpsertAPIToken
	pgOpRevokeAPIToken
	pgOpUpsertTOTPEnrollment
	pgOpDeleteTOTPEnrollment
	pgOpUpsertStoragePool
	pgOpDeleteStoragePool
	pgOpUpsertNetwork
	pgOpDeleteNetwork
	pgOpUpsertIPPool
	pgOpDeleteIPPool
	pgOpUpsertOSImage
	pgOpDeleteOSImage
	pgOpUpsertCloudInitTemplate
	pgOpDeleteCloudInitTemplate
	pgOpUpsertFirewallRule
	pgOpDeleteFirewallRule
	pgOpUpsertSnapshotPolicy
	pgOpDeleteSnapshotPolicy
	pgOpUpsertIntegration
	pgOpDeleteIntegration
	pgOpUpsertMigrationPlan
	pgOpDeleteMigrationPlan
	pgOpUpsertOrchestratorPlan
	pgOpDeleteOrchestratorPlan
	pgOpUpsertCephPlan
	pgOpDeleteCephPlan
	pgOpUpsertBackupJob
	pgOpDeleteBackupJob
	pgOpUpsertBackupArchive
	pgOpDeleteBackupArchive
	pgOpUpsertDesiredVM
	pgOpDeleteDesiredVM
)

type pgWriteOp struct {
	kind           pgOpKind
	id             string
	audit          models.AuditEvent
	user           models.StoredUser
	session        models.StoredSession
	apiToken       models.StoredAPIToken
	totpRecord     db.TOTPEnrollmentRecord
	storagePool    models.StoragePool
	network        models.NetworkBridge
	ipPool         models.IPPool
	osImage        models.OSImage
	cloudInitTpl   models.CloudInitTemplate
	firewallRule   models.FirewallRule
	snapshotPolicy models.SnapshotPolicy
	integration    models.IntegrationConnection
	migrationPlan  models.MigrationPlan
	orchestrator   models.OrchestratorPlan
	cephPlan       models.CephClusterPlan
	backupJob      models.BackupJob
	backupArchive  models.BackupArchive
	desiredVM      reconcile.DesiredSpec
}

func isCriticalPGOp(kind pgOpKind) bool {
	switch kind {
	case pgOpAudit,
		pgOpUpsertUser,
		pgOpDeleteUser,
		pgOpUpsertSession,
		pgOpDeleteSession,
		pgOpUpsertAPIToken,
		pgOpRevokeAPIToken,
		pgOpUpsertTOTPEnrollment,
		pgOpDeleteTOTPEnrollment,
		pgOpUpsertStoragePool:
		return true
	default:
		return false
	}
}

func normalizeNetworkForDB(n models.NetworkBridge) models.NetworkBridge {
	if n.Slaves != nil {
		cloned := make([]string, len(n.Slaves))
		copy(cloned, n.Slaves)
		n.Slaves = cloned
	}
	if n.CIDR == "manual" || n.CIDR == "LACP 802.3ad" {
		n.CIDR = ""
	}
	if n.Gateway == "-" {
		n.Gateway = ""
	}
	return n
}

// enqueuePGLocked submits a non-blocking write-through operation while s.mu is held.
// SQL I/O never runs under s.mu; critical security mutations should prefer syncCriticalPG.
func (s *Store) enqueuePGLocked(op pgWriteOp) {
	if s.pgQueue == nil || s.dbClient == nil {
		return
	}
	if op.kind == pgOpUpsertNetwork {
		op.network = normalizeNetworkForDB(op.network)
	}
	select {
	case s.pgQueue <- op:
	default:
		s.pgDropped.Add(1)
		if isCriticalPGOp(op.kind) {
			log.Printf("ERROR: critical PostgreSQL write queue full (op=%d); use syncCriticalPG for fail-closed writes", op.kind)
		}
	}
}

// syncCriticalPG executes a fail-closed, bounded-timeout write for security-critical
// tables (users, sessions, api_tokens, totp_enrollments, storage_pools, audit_log)
// without holding s.mu and without dropping on a full background queue.
// Returns nil when PostgreSQL is not configured.
func (s *Store) syncCriticalPG(ctx context.Context, op pgWriteOp) error {
	s.mu.RLock()
	dbc := s.dbClient
	s.mu.RUnlock()
	if dbc == nil {
		return nil
	}
	if op.kind == pgOpUpsertNetwork {
		op.network = normalizeNetworkForDB(op.network)
	}
	return s.executePGWriteOp(ctx, dbc, op)
}

func maxTrailingSeq(ids ...string) int64 {
	var best int64
	for _, id := range ids {
		idx := strings.LastIndexByte(id, '-')
		if idx < 0 || idx+1 >= len(id) {
			continue
		}
		if n, err := strconv.ParseInt(id[idx+1:], 10, 64); err == nil && n > best {
			best = n
		}
	}
	return best
}

func (s *Store) advanceSeqPastEntitiesLocked() {
	total := len(s.users) + len(s.sessions) + len(s.apiTokens) +
		len(s.storages) + len(s.networks) + len(s.ipPools) +
		len(s.images) + len(s.ciTpls) + len(s.firewallRules) +
		len(s.snapshotPolicies) + len(s.integrations) + len(s.migrationPlans) +
		len(s.orchestrators) + len(s.cephPlans) + len(s.backups) +
		len(s.archives) + len(s.auditLog)
	ids := make([]string, 0, total)
	for _, v := range s.users {
		ids = append(ids, v.ID)
	}
	for _, v := range s.sessions {
		ids = append(ids, v.ID)
	}
	for _, v := range s.apiTokens {
		ids = append(ids, v.ID)
	}
	for _, v := range s.storages {
		ids = append(ids, v.ID)
	}
	for _, v := range s.networks {
		ids = append(ids, v.ID)
	}
	for _, v := range s.ipPools {
		ids = append(ids, v.ID)
	}
	for _, v := range s.images {
		ids = append(ids, v.ID)
	}
	for _, v := range s.ciTpls {
		ids = append(ids, v.ID)
	}
	for _, v := range s.firewallRules {
		ids = append(ids, v.ID)
	}
	for _, v := range s.snapshotPolicies {
		ids = append(ids, v.ID)
	}
	for _, v := range s.integrations {
		ids = append(ids, v.ID)
	}
	for _, v := range s.migrationPlans {
		ids = append(ids, v.ID)
	}
	for _, v := range s.orchestrators {
		ids = append(ids, v.ID)
	}
	for _, v := range s.cephPlans {
		ids = append(ids, v.ID)
	}
	for _, v := range s.backups {
		ids = append(ids, v.ID)
	}
	for _, v := range s.archives {
		ids = append(ids, v.ID)
	}
	for _, v := range s.auditLog {
		ids = append(ids, v.ID)
	}
	if best := maxTrailingSeq(ids...); s.seq < best {
		s.seq = best
	}
}

func reverseAuditEvents(asc []models.AuditEvent) []models.AuditEvent {
	out := make([]models.AuditEvent, len(asc))
	for i := range asc {
		out[len(asc)-1-i] = asc[i]
	}
	return out
}

// HydrateFromDB authoritatively loads control-plane state from PostgreSQL when active.
// DB rows overwrite any stale local state.json entries.
func (s *Store) HydrateFromDB(ctx context.Context) {
	if err := s.HydrateFromDBStrict(ctx); err != nil {
		log.Printf("WARNING: PostgreSQL authoritative hydrate failed: %v", err)
	}
}

// HydrateFromDBStrict authoritatively replaces in-memory state from PostgreSQL in FK-safe order
// (security tables first, storage_pools before backup_jobs/backup_archives) and fails closed
// if any critical security table cannot be read.
func (s *Store) HydrateFromDBStrict(ctx context.Context) error {
	s.mu.RLock()
	dbc := s.dbClient
	kr := s.keyring
	s.mu.RUnlock()
	if dbc == nil {
		return nil
	}
	hCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	// 1. Critical security tables first (fail-closed on read error).
	users, uErr := dbc.ListUsers(hCtx)
	if uErr != nil {
		return fmt.Errorf("hydrate users: %w", uErr)
	}
	sessions, sessErr := dbc.ListSessions(hCtx)
	if sessErr != nil {
		return fmt.Errorf("hydrate sessions: %w", sessErr)
	}
	apiTokens, tokErr := dbc.ListAPITokens(hCtx)
	if tokErr != nil {
		return fmt.Errorf("hydrate api_tokens: %w", tokErr)
	}
	totpRecords, totpErr := dbc.ListTOTPEnrollments(hCtx)
	if totpErr != nil {
		return fmt.Errorf("hydrate totp_enrollments: %w", totpErr)
	}

	// 2. Counts & storage_pools before backup_jobs / backup_archives (prevents FK 23503).
	counts, err := dbc.CountEntities(hCtx)
	if err != nil {
		return fmt.Errorf("hydrate entity counts: %w", err)
	}
	storages, sErr := dbc.ListStoragePools(hCtx)
	if sErr != nil {
		return fmt.Errorf("hydrate storage_pools: %w", sErr)
	}

	// 3. Remaining durable entity tables.
	maxAudID, maxErr := dbc.MaxAuditIDSeq(hCtx)
	nets, nErr := dbc.ListNetworks(hCtx)
	ipPools, ipErr := dbc.ListIPPools(hCtx)
	images, imgErr := dbc.ListOSImages(hCtx)
	ciTpls, ciErr := dbc.ListCloudInitTemplates(hCtx)
	rules, fErr := dbc.ListFirewallRules(hCtx)
	snaps, spErr := dbc.ListSnapshotPolicies(hCtx)
	ints, iErr := dbc.ListIntegrationConnections(hCtx)
	migs, mErr := dbc.ListMigrationPlans(hCtx)
	orchs, oErr := dbc.ListOrchestratorPlans(hCtx)
	cephs, cErr := dbc.ListCephClusterPlans(hCtx)
	bks, bErr := dbc.ListBackupJobs(hCtx)
	arcs, arcErr := dbc.ListBackupArchives(hCtx)
	desired, dErr := dbc.ListDesiredVMs(hCtx)
	audStart := max(int64(0), counts.AuditLog-int64(maxAuditEntries))
	audPage, aErr := dbc.ListAuditEvents(hCtx, audStart, maxAuditEntries)

	if kr != nil {
		hook := &pgTOTPHook{store: s, initial: totpRecords}
		if err := s.totpStore.SetPersistence(hook, &keyringTOTPEnvelope{kr: kr}); err != nil {
			return fmt.Errorf("hydrate totp_enrollments into store: %w", err)
		}
		if len(totpRecords) > 0 {
			log.Printf("INFO: hydrated %d encrypted totp_enrollments rows from PostgreSQL", len(totpRecords))
		}
	} else if len(totpRecords) > 0 {
		log.Printf("ERROR: loaded %d totp_enrollments rows from PostgreSQL, but SPARKVE_SECRETS_KEY keyring is not configured; MFA-enrolled accounts will fail closed (503 MFA_UNAVAILABLE) until key is restored", len(totpRecords))
	}

	// Surface read failures on non-core tables instead of swallowing them silently.
	for _, tbl := range []struct {
		name string
		err  error
	}{
		{"networks", nErr}, {"ip_pools", ipErr}, {"images", imgErr}, {"cloud_init_templates", ciErr},
		{"firewall_rules", fErr}, {"snapshot_policies", spErr}, {"integrations", iErr}, {"migration_plans", mErr},
		{"orchestrators", oErr}, {"ceph_plans", cErr}, {"backup_jobs", bErr}, {"backup_archives", arcErr},
		{"desired_vms", dErr}, {"audit_log", aErr},
	} {
		if tbl.err != nil {
			log.Printf("WARNING: PostgreSQL hydration failed for table %s (retaining fallback state): %v", tbl.name, tbl.err)
		}
	}

	// Authoritative overwrite: DB state replaces any stale local state.json slice on success.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seq < counts.AuditLog {
		s.seq = counts.AuditLog
	}
	if s.seq < counts.DomainEvents {
		s.seq = counts.DomainEvents
	}
	if maxErr == nil && s.seq < maxAudID {
		s.seq = maxAudID
	}
	s.users = users
	s.sessions = sessions
	s.apiTokens = apiTokens
	s.storages = storages
	if nErr == nil {
		s.networks = nets
	}
	if ipErr == nil {
		s.ipPools = ipPools
	}
	if imgErr == nil {
		s.images = images
	}
	if ciErr == nil {
		s.ciTpls = ciTpls
	}
	if fErr == nil {
		s.firewallRules = rules
	}
	if spErr == nil {
		s.snapshotPolicies = snaps
	}
	if iErr == nil {
		s.integrations = ints
	}
	if mErr == nil {
		s.migrationPlans = migs
	}
	if oErr == nil {
		s.orchestrators = orchs
	}
	if cErr == nil {
		s.cephPlans = cephs
	}
	if bErr == nil {
		s.backups = bks
	}
	if arcErr == nil {
		s.archives = arcs
	}
	if dErr == nil {
		s.desiredVMs = desired
	}
	if aErr == nil {
		if len(audPage.Entries) > 0 {
			s.auditAnchorHash = audPage.Entries[0].PrevHash
			s.auditTruncatedCount = int(audStart)
			s.auditLog = reverseAuditEvents(audPage.Entries)
		} else {
			s.auditAnchorHash = ""
			s.auditTruncatedCount = 0
			s.auditLog = make([]models.AuditEvent, 0)
		}
	}
	s.advanceSeqPastEntitiesLocked()
	return nil
}

func (s *Store) executePGWriteOp(ctx context.Context, dbc *db.Client, op pgWriteOp) error {
	wCtx, cancel := context.WithTimeout(ctx, criticalPGSyncTimeout)
	defer cancel()
	var err error
	switch op.kind {
	case pgOpAudit:
		err = dbc.AppendAuditAndEvent(wCtx, op.audit, "audit", op.audit.Action, op.audit.Resource, op.audit.ID, op.audit)
	case pgOpUpsertUser:
		err = dbc.UpsertUser(wCtx, op.user)
	case pgOpDeleteUser:
		err = dbc.DeleteUser(wCtx, op.id)
	case pgOpUpsertSession:
		err = dbc.UpsertSession(wCtx, op.session)
	case pgOpDeleteSession:
		err = dbc.DeleteSession(wCtx, op.id)
	case pgOpUpsertAPIToken:
		err = dbc.UpsertAPIToken(wCtx, op.apiToken)
	case pgOpRevokeAPIToken:
		err = dbc.RevokeAPIToken(wCtx, op.id)
	case pgOpUpsertTOTPEnrollment:
		err = dbc.UpsertTOTPEnrollment(wCtx, op.totpRecord)
	case pgOpDeleteTOTPEnrollment:
		err = dbc.DeleteTOTPEnrollment(wCtx, op.id)
	case pgOpUpsertStoragePool:
		err = dbc.UpsertStoragePool(wCtx, op.storagePool)
	case pgOpDeleteStoragePool:
		err = dbc.DeleteStoragePool(wCtx, op.id)
	case pgOpUpsertNetwork:
		err = dbc.UpsertNetwork(wCtx, op.network)
	case pgOpDeleteNetwork:
		err = dbc.DeleteNetwork(wCtx, op.id)
	case pgOpUpsertIPPool:
		err = dbc.UpsertIPPool(wCtx, op.ipPool)
	case pgOpDeleteIPPool:
		err = dbc.DeleteIPPool(wCtx, op.id)
	case pgOpUpsertOSImage:
		err = dbc.UpsertOSImage(wCtx, op.osImage)
	case pgOpDeleteOSImage:
		err = dbc.DeleteOSImage(wCtx, op.id)
	case pgOpUpsertCloudInitTemplate:
		err = dbc.UpsertCloudInitTemplate(wCtx, op.cloudInitTpl)
	case pgOpDeleteCloudInitTemplate:
		err = dbc.DeleteCloudInitTemplate(wCtx, op.id)
	case pgOpUpsertFirewallRule:
		err = dbc.UpsertFirewallRule(wCtx, op.firewallRule)
	case pgOpDeleteFirewallRule:
		err = dbc.DeleteFirewallRule(wCtx, op.id)
	case pgOpUpsertSnapshotPolicy:
		err = dbc.UpsertSnapshotPolicy(wCtx, op.snapshotPolicy)
	case pgOpDeleteSnapshotPolicy:
		err = dbc.DeleteSnapshotPolicy(wCtx, op.id)
	case pgOpUpsertIntegration:
		err = dbc.UpsertIntegrationConnection(wCtx, op.integration)
	case pgOpDeleteIntegration:
		err = dbc.DeleteIntegrationConnection(wCtx, op.id)
	case pgOpUpsertMigrationPlan:
		err = dbc.UpsertMigrationPlan(wCtx, op.migrationPlan)
	case pgOpDeleteMigrationPlan:
		err = dbc.DeleteMigrationPlan(wCtx, op.id)
	case pgOpUpsertOrchestratorPlan:
		err = dbc.UpsertOrchestratorPlan(wCtx, op.orchestrator)
	case pgOpDeleteOrchestratorPlan:
		err = dbc.DeleteOrchestratorPlan(wCtx, op.id)
	case pgOpUpsertCephPlan:
		err = dbc.UpsertCephClusterPlan(wCtx, op.cephPlan)
	case pgOpDeleteCephPlan:
		err = dbc.DeleteCephClusterPlan(wCtx, op.id)
	case pgOpUpsertBackupJob:
		// Ensure referenced storage pool exists in PG before backup_jobs insert (prevents FK 23503).
		if op.storagePool.ID != "" {
			if poolErr := dbc.UpsertStoragePool(wCtx, op.storagePool); poolErr != nil {
				err = fmt.Errorf("sync storage_pools before backup_jobs: %w", poolErr)
				break
			}
		}
		err = dbc.UpsertBackupJob(wCtx, op.backupJob)
	case pgOpDeleteBackupJob:
		err = dbc.DeleteBackupJob(wCtx, op.id)
	case pgOpUpsertBackupArchive:
		if op.storagePool.ID != "" {
			if poolErr := dbc.UpsertStoragePool(wCtx, op.storagePool); poolErr != nil {
				err = fmt.Errorf("sync storage_pools before backup_archives: %w", poolErr)
				break
			}
		}
		err = dbc.UpsertBackupArchive(wCtx, op.backupArchive)
	case pgOpDeleteBackupArchive:
		err = dbc.DeleteBackupArchive(wCtx, op.id)
	case pgOpUpsertDesiredVM:
		err = dbc.UpsertDesiredVM(wCtx, op.desiredVM)
	case pgOpDeleteDesiredVM:
		err = dbc.DeleteDesiredVM(wCtx, op.id)
	default:
		return nil
	}
	if err != nil {
		s.pgErrors.Add(1)
		log.Printf("WARNING: PostgreSQL write-through failed (op=%d): %v", op.kind, err)
	}
	return err
}

// StartDBWriter drains buffered entity, audit & outbox writes into PostgreSQL without ever blocking HTTP handlers.
func (s *Store) StartDBWriter(ctx context.Context) {
	if s.pgQueue == nil {
		return
	}
	s.pgWG.Add(1)
	go func() {
		defer s.pgWG.Done()
		drain := func() {
			drainCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			for {
				if drainCtx.Err() != nil {
					log.Printf("WARNING: PostgreSQL write-through drain timed out during shutdown")
					return
				}
				select {
				case op := <-s.pgQueue:
					s.mu.RLock()
					dbc := s.dbClient
					s.mu.RUnlock()
					if dbc == nil {
						continue
					}
					_ = s.executePGWriteOp(drainCtx, dbc, op)
				default:
					return
				}
			}
		}
		for {
			select {
			case <-ctx.Done():
				drain()
				return
			case op := <-s.pgQueue:
				s.mu.RLock()
				dbc := s.dbClient
				s.mu.RUnlock()
				if dbc == nil {
					continue
				}
				_ = s.executePGWriteOp(ctx, dbc, op)
			}
		}
	}()
}

// WaitDBWriter waits for the background PostgreSQL writer to finish draining on shutdown.
func (s *Store) WaitDBWriter() {
	s.pgWG.Wait()
}
