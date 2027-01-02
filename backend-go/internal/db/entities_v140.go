// Package db — v0.14.0 PostgreSQL repositories for IAM, TOTP enrollments, scoped API tokens,
// IPAM, images, Cloud-Init templates, backup archives, orchestrators, Ceph plans, and desired VM state.
package db

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/reconcile"
)

const zeroSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"

// TOTPEnrollmentRecord stores encrypted per-user TOTP enrollment material keyed by user_id.
type TOTPEnrollmentRecord struct {
	UserID           string     `json:"userId"`
	PendingSecretEnc []byte     `json:"pendingSecretEnc,omitempty"`
	ActiveSecretEnc  []byte     `json:"activeSecretEnc,omitempty"`
	KeyID            string     `json:"keyId,omitempty"`
	LastUsedStep     int64      `json:"lastUsedStep"`
	RecoveryHashes   []string   `json:"recoveryHashes"`
	Enabled          bool       `json:"enabled"`
	EnrolledAt       *time.Time `json:"enrolledAt,omitempty"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

func parseOptionalRFC3339(raw *string) (*time.Time, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*raw))
	if err != nil {
		return nil, err
	}
	u := t.UTC()
	return &u, nil
}

func formatOptionalRFC3339(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339Nano)
	return &s
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// UpsertUser persists a local or federated RBAC user account.
func (c *Client) UpsertUser(ctx context.Context, u models.StoredUser) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(u.ID) == "" || strings.TrimSpace(u.Email) == "" {
		return errors.New("user id and email required")
	}
	algo := strings.TrimSpace(u.PasswordAlgo)
	if algo == "" {
		algo = "pbkdf2-sha256"
	}
	iter := u.PasswordIter
	if iter == 0 {
		iter = 600_000
	}
	status := strings.TrimSpace(u.Status)
	if status == "" {
		status = "active"
	}
	lastActive, err := parseOptionalRFC3339(u.LastActive)
	if err != nil {
		return errors.New("invalid user lastActive timestamp")
	}
	_, err = c.pool.Exec(ctx,
		`INSERT INTO users (
			id, name, email, role, realm, password_algo, password_iter,
			password_salt_hex, password_hash_hex, mfa_enabled, status, last_active_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),NULLIF($9,''),$10,$11,$12,NOW())
		ON CONFLICT (id) DO UPDATE SET
			name=EXCLUDED.name, email=EXCLUDED.email, role=EXCLUDED.role, realm=EXCLUDED.realm,
			password_algo=EXCLUDED.password_algo, password_iter=EXCLUDED.password_iter,
			password_salt_hex=EXCLUDED.password_salt_hex, password_hash_hex=EXCLUDED.password_hash_hex,
			mfa_enabled=EXCLUDED.mfa_enabled, status=EXCLUDED.status,
			last_active_at=EXCLUDED.last_active_at, updated_at=NOW()`,
		u.ID, u.Name, u.Email, string(u.Role), u.Realm, algo, iter,
		u.PasswordSaltHex, u.PasswordHashHex, u.MFAEnabled, status, lastActive,
	)
	return err
}

// UpsertUserIfAbsent inserts a user only when no row with the same id already exists.
// Returns (true, nil) when a new row was inserted and (false, nil) on conflict.
func (c *Client) UpsertUserIfAbsent(ctx context.Context, u models.StoredUser) (bool, error) {
	if err := c.requirePool(); err != nil {
		return false, err
	}
	if strings.TrimSpace(u.ID) == "" || strings.TrimSpace(u.Email) == "" {
		return false, errors.New("user id and email required")
	}
	algo := strings.TrimSpace(u.PasswordAlgo)
	if algo == "" {
		algo = "pbkdf2-sha256"
	}
	iter := u.PasswordIter
	if iter == 0 {
		iter = 600_000
	}
	status := strings.TrimSpace(u.Status)
	if status == "" {
		status = "active"
	}
	lastActive, err := parseOptionalRFC3339(u.LastActive)
	if err != nil {
		return false, errors.New("invalid user lastActive timestamp")
	}
	tag, err := c.pool.Exec(ctx,
		`INSERT INTO users (
			id, name, email, role, realm, password_algo, password_iter,
			password_salt_hex, password_hash_hex, mfa_enabled, status, last_active_at, updated_at
		)
		SELECT $1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),NULLIF($9,''),$10,$11,$12,NOW()
		WHERE NOT EXISTS (SELECT 1 FROM users)
		ON CONFLICT DO NOTHING`,
		u.ID, u.Name, u.Email, string(u.Role), u.Realm, algo, iter,
		u.PasswordSaltHex, u.PasswordHashHex, u.MFAEnabled, status, lastActive,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ListUsers reads all persisted users ordered by email.
func (c *Client) ListUsers(ctx context.Context) ([]models.StoredUser, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, email, role, realm,
		        COALESCE(password_algo, 'pbkdf2-sha256'), COALESCE(password_iter, 600000),
		        COALESCE(password_salt_hex, ''), COALESCE(password_hash_hex, ''),
		        mfa_enabled, status, last_active_at
		 FROM users ORDER BY LOWER(email) ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.StoredUser, 0)
	for rows.Next() {
		var u models.StoredUser
		var role string
		var lastActive *time.Time
		if scanErr := rows.Scan(
			&u.ID, &u.Name, &u.Email, &role, &u.Realm,
			&u.PasswordAlgo, &u.PasswordIter,
			&u.PasswordSaltHex, &u.PasswordHashHex,
			&u.MFAEnabled, &u.Status, &lastActive,
		); scanErr != nil {
			return nil, scanErr
		}
		u.Role = models.Role(role)
		u.LastActive = formatOptionalRFC3339(lastActive)
		out = append(out, u)
	}
	return out, rows.Err()
}

// UpsertSession persists an active Bearer session hash.
func (c *Client) UpsertSession(ctx context.Context, s models.StoredSession) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.TokenHash) == "" || strings.TrimSpace(s.UserID) == "" {
		return errors.New("session id, tokenHash, and userId required")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s.CreatedAt))
	if err != nil {
		return errors.New("invalid session createdAt timestamp")
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s.ExpiresAt))
	if err != nil {
		return errors.New("invalid session expiresAt timestamp")
	}
	if !expiresAt.After(createdAt) {
		return errors.New("session expiresAt must be after createdAt")
	}
	_, err = c.pool.Exec(ctx,
		`INSERT INTO sessions (id, token_hash, user_id, created_at, expires_at)
		 VALUES ($1,$2,$3,$4,$5)
		 ON CONFLICT (id) DO UPDATE SET
		   token_hash=EXCLUDED.token_hash, user_id=EXCLUDED.user_id, expires_at=EXCLUDED.expires_at`,
		s.ID, s.TokenHash, s.UserID, createdAt.UTC(), expiresAt.UTC(),
	)
	return err
}

// ListSessions reads unexpired persisted sessions ordered by created_at descending.
func (c *Client) ListSessions(ctx context.Context) ([]models.StoredSession, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, TRIM(token_hash), user_id, created_at, expires_at
		 FROM sessions WHERE expires_at > NOW() ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.StoredSession, 0)
	for rows.Next() {
		var s models.StoredSession
		var createdAt, expiresAt time.Time
		if scanErr := rows.Scan(&s.ID, &s.TokenHash, &s.UserID, &createdAt, &expiresAt); scanErr != nil {
			return nil, scanErr
		}
		s.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
		s.ExpiresAt = expiresAt.UTC().Format(time.RFC3339Nano)
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteSession removes a session row by ID.
func (c *Client) DeleteSession(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id)
	return err
}

// UpsertAPIToken persists a scoped API token hash and its scopes array.
// created_by may be either a users.id or a users.email address; matching users.id is resolved automatically.
func (c *Client) UpsertAPIToken(ctx context.Context, t models.StoredAPIToken) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.TokenHash) == "" || strings.TrimSpace(t.CreatedBy) == "" {
		return errors.New("api token id, tokenHash, and createdBy required")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(t.CreatedAt))
	if err != nil {
		createdAt = time.Now().UTC()
	}
	lastUsedAt, err := parseOptionalRFC3339(t.LastUsedAt)
	if err != nil {
		return errors.New("invalid api token lastUsedAt timestamp")
	}
	expiresAt, err := parseOptionalRFC3339(t.ExpiresAt)
	if err != nil {
		return errors.New("invalid api token expiresAt timestamp")
	}
	_, err = c.pool.Exec(ctx,
		`INSERT INTO api_tokens (
			id, name, prefix, token_hash, role, scopes, created_by, revoked, last_used_at, expires_at, created_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,
			COALESCE((SELECT id FROM users WHERE id = $7 OR LOWER(email) = LOWER($7) LIMIT 1), $7),
			$8,$9,$10,$11
		)
		ON CONFLICT (id) DO UPDATE SET
			name=EXCLUDED.name, prefix=EXCLUDED.prefix, role=EXCLUDED.role, scopes=EXCLUDED.scopes,
			revoked=EXCLUDED.revoked, last_used_at=EXCLUDED.last_used_at, expires_at=EXCLUDED.expires_at`,
		t.ID, t.Name, t.Prefix, t.TokenHash, string(t.Role), nonNilStrings(t.Scopes),
		t.CreatedBy, t.Revoked, lastUsedAt, expiresAt, createdAt.UTC(),
	)
	return err
}

// ListAPITokens reads all persisted API tokens including their scopes array.
func (c *Client) ListAPITokens(ctx context.Context) ([]models.StoredAPIToken, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, prefix, TRIM(token_hash), role, COALESCE(scopes, '{}'), created_by,
		        revoked, last_used_at, expires_at, created_at
		 FROM api_tokens ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.StoredAPIToken, 0)
	for rows.Next() {
		var t models.StoredAPIToken
		var role string
		var createdAt time.Time
		var lastUsedAt, expiresAt *time.Time
		if scanErr := rows.Scan(
			&t.ID, &t.Name, &t.Prefix, &t.TokenHash, &role, &t.Scopes, &t.CreatedBy,
			&t.Revoked, &lastUsedAt, &expiresAt, &createdAt,
		); scanErr != nil {
			return nil, scanErr
		}
		t.Role = models.Role(role)
		if t.Scopes == nil {
			t.Scopes = []string{}
		}
		t.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
		t.LastUsedAt = formatOptionalRFC3339(lastUsedAt)
		t.ExpiresAt = formatOptionalRFC3339(expiresAt)
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAPIToken marks an API token revoked in PostgreSQL.
func (c *Client) RevokeAPIToken(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `UPDATE api_tokens SET revoked = TRUE WHERE id = $1`, id)
	return err
}

// UpsertTOTPEnrollment persists an encrypted TOTP enrollment record keyed by user_id.
func (c *Client) UpsertTOTPEnrollment(ctx context.Context, rec TOTPEnrollmentRecord) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(rec.UserID) == "" {
		return errors.New("totp enrollment userId required")
	}
	if rec.Enabled && (len(rec.ActiveSecretEnc) == 0 || strings.TrimSpace(rec.KeyID) == "") {
		return errors.New("enabled totp enrollment requires activeSecretEnc and keyId")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO totp_enrollments (
			user_id, pending_secret_enc, active_secret_enc, key_id, last_used_step,
			recovery_hashes, enabled, enrolled_at, updated_at
		) VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,$8,NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			pending_secret_enc=EXCLUDED.pending_secret_enc,
			active_secret_enc=EXCLUDED.active_secret_enc,
			key_id=EXCLUDED.key_id,
			last_used_step=EXCLUDED.last_used_step,
			recovery_hashes=EXCLUDED.recovery_hashes,
			enabled=EXCLUDED.enabled,
			enrolled_at=EXCLUDED.enrolled_at,
			updated_at=NOW()`,
		rec.UserID, rec.PendingSecretEnc, rec.ActiveSecretEnc, rec.KeyID,
		rec.LastUsedStep, nonNilStrings(rec.RecoveryHashes), rec.Enabled, rec.EnrolledAt,
	)
	return err
}

// ListTOTPEnrollments returns all persisted encrypted TOTP enrollment records.
func (c *Client) ListTOTPEnrollments(ctx context.Context) ([]TOTPEnrollmentRecord, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT user_id, pending_secret_enc, active_secret_enc, COALESCE(key_id, ''),
		        last_used_step, COALESCE(recovery_hashes, '{}'), enabled, enrolled_at, updated_at
		 FROM totp_enrollments ORDER BY user_id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]TOTPEnrollmentRecord, 0)
	for rows.Next() {
		var rec TOTPEnrollmentRecord
		if scanErr := rows.Scan(
			&rec.UserID, &rec.PendingSecretEnc, &rec.ActiveSecretEnc, &rec.KeyID,
			&rec.LastUsedStep, &rec.RecoveryHashes, &rec.Enabled, &rec.EnrolledAt, &rec.UpdatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		if rec.RecoveryHashes == nil {
			rec.RecoveryHashes = []string{}
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// UpsertIPPool persists an IPAM pool definition.
func (c *Client) UpsertIPPool(ctx context.Context, p models.IPPool) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Name) == "" {
		return errors.New("ip pool id and name required")
	}
	if _, err := netip.ParsePrefix(p.Network); err != nil {
		return errors.New("invalid ip pool network cidr")
	}
	if _, err := netip.ParseAddr(p.StartIP); err != nil {
		return errors.New("invalid ip pool startIp")
	}
	if _, err := netip.ParseAddr(p.EndIP); err != nil {
		return errors.New("invalid ip pool endIp")
	}
	assigned := p.AssignedIPs
	if assigned == nil {
		assigned = map[string]string{}
	}
	assignedJSON, err := json.Marshal(assigned)
	if err != nil {
		return err
	}
	_, err = c.pool.Exec(ctx,
		`INSERT INTO ip_pools (
			id, name, interface_name, network_cidr, gateway, dns1, dns2,
			start_ip, end_ip, total_ips, assigned_ips, enabled, updated_at
		) VALUES (
			$1,$2,$3,$4::cidr,NULLIF($5,'')::inet,NULLIF($6,'')::inet,NULLIF($7,'')::inet,
			$8::inet,$9::inet,$10,$11::jsonb,$12,NOW()
		)
		ON CONFLICT (id) DO UPDATE SET
			name=EXCLUDED.name, interface_name=EXCLUDED.interface_name, network_cidr=EXCLUDED.network_cidr,
			gateway=EXCLUDED.gateway, dns1=EXCLUDED.dns1, dns2=EXCLUDED.dns2,
			start_ip=EXCLUDED.start_ip, end_ip=EXCLUDED.end_ip, total_ips=EXCLUDED.total_ips,
			assigned_ips=EXCLUDED.assigned_ips, enabled=EXCLUDED.enabled, updated_at=NOW()`,
		p.ID, p.Name, p.InterfaceName, p.Network, p.Gateway, p.DNS1, p.DNS2,
		p.StartIP, p.EndIP, p.TotalIPs, string(assignedJSON), p.Enabled,
	)
	return err
}

// ListIPPools reads persisted IPAM pools ordered by name.
func (c *Client) ListIPPools(ctx context.Context) ([]models.IPPool, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, interface_name, network_cidr::text, COALESCE(gateway::text,''),
		        COALESCE(dns1::text,''), COALESCE(dns2::text,''), start_ip::text, end_ip::text,
		        total_ips, assigned_ips, enabled
		 FROM ip_pools ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.IPPool, 0)
	for rows.Next() {
		var p models.IPPool
		var rawAssigned []byte
		if scanErr := rows.Scan(
			&p.ID, &p.Name, &p.InterfaceName, &p.Network, &p.Gateway,
			&p.DNS1, &p.DNS2, &p.StartIP, &p.EndIP,
			&p.TotalIPs, &rawAssigned, &p.Enabled,
		); scanErr != nil {
			return nil, scanErr
		}
		p.AssignedIPs = make(map[string]string)
		if len(rawAssigned) > 0 {
			if err := json.Unmarshal(rawAssigned, &p.AssignedIPs); err != nil {
				return nil, err
			}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteIPPool removes an IPAM pool row by ID.
func (c *Client) DeleteIPPool(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM ip_pools WHERE id = $1`, id)
	return err
}

// UpsertOSImage persists an OS ISO or base image catalog entry.
func (c *Client) UpsertOSImage(ctx context.Context, img models.OSImage) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(img.ID) == "" || strings.TrimSpace(img.Filename) == "" {
		return errors.New("os image id and filename required")
	}
	sizeBytes := int64(math.Round(img.SizeGB * float64(bytesPerGiB)))
	if sizeBytes < 0 {
		sizeBytes = 0
	}
	uploadedAt := img.UploadedAt.UTC()
	if uploadedAt.IsZero() {
		uploadedAt = time.Now().UTC()
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO os_images (
			id, name, filename, kind, os_family, version, size_bytes, format, storage_pool, checksum_sha256, uploaded_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (id) DO UPDATE SET
			name=EXCLUDED.name, filename=EXCLUDED.filename, kind=EXCLUDED.kind,
			os_family=EXCLUDED.os_family, version=EXCLUDED.version, size_bytes=EXCLUDED.size_bytes,
			format=EXCLUDED.format, storage_pool=EXCLUDED.storage_pool, checksum_sha256=EXCLUDED.checksum_sha256`,
		img.ID, img.Name, img.Filename, img.Kind, img.OSFamily, img.Version,
		sizeBytes, img.Format, img.StoragePool, strings.ToLower(strings.TrimSpace(img.ChecksumSHA256)), uploadedAt,
	)
	return err
}

// ListOSImages reads persisted OS images ordered by uploaded_at descending.
func (c *Client) ListOSImages(ctx context.Context) ([]models.OSImage, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, filename, kind, os_family, version, size_bytes, format, storage_pool,
		        TRIM(checksum_sha256), uploaded_at
		 FROM os_images ORDER BY uploaded_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.OSImage, 0)
	for rows.Next() {
		var img models.OSImage
		var sizeBytes int64
		if scanErr := rows.Scan(
			&img.ID, &img.Name, &img.Filename, &img.Kind, &img.OSFamily, &img.Version,
			&sizeBytes, &img.Format, &img.StoragePool, &img.ChecksumSHA256, &img.UploadedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		img.SizeGB = float64(sizeBytes) / float64(bytesPerGiB)
		out = append(out, img)
	}
	return out, rows.Err()
}

// DeleteOSImage removes an OS image record by ID.
func (c *Client) DeleteOSImage(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM os_images WHERE id = $1`, id)
	return err
}

// UpsertCloudInitTemplate persists a Cloud-Init provisioning template.
func (c *Client) UpsertCloudInitTemplate(ctx context.Context, tpl models.CloudInitTemplate) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(tpl.ID) == "" || strings.TrimSpace(tpl.Name) == "" {
		return errors.New("cloud-init template id and name required")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO cloudinit_templates (
			id, name, os_family, default_user, packages, ssh_key_configured, user_data_snippet, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,NOW())
		ON CONFLICT (id) DO UPDATE SET
			name=EXCLUDED.name, os_family=EXCLUDED.os_family, default_user=EXCLUDED.default_user,
			packages=EXCLUDED.packages, ssh_key_configured=EXCLUDED.ssh_key_configured,
			user_data_snippet=EXCLUDED.user_data_snippet, updated_at=NOW()`,
		tpl.ID, tpl.Name, tpl.OSFamily, tpl.DefaultUser, nonNilStrings(tpl.Packages),
		tpl.SSHKeyConfigured, tpl.UserDataSnippet,
	)
	return err
}

// ListCloudInitTemplates reads persisted Cloud-Init templates ordered by name.
func (c *Client) ListCloudInitTemplates(ctx context.Context) ([]models.CloudInitTemplate, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, os_family, default_user, COALESCE(packages, '{}'),
		        ssh_key_configured, user_data_snippet, updated_at
		 FROM cloudinit_templates ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.CloudInitTemplate, 0)
	for rows.Next() {
		var tpl models.CloudInitTemplate
		if scanErr := rows.Scan(
			&tpl.ID, &tpl.Name, &tpl.OSFamily, &tpl.DefaultUser, &tpl.Packages,
			&tpl.SSHKeyConfigured, &tpl.UserDataSnippet, &tpl.UpdatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		if tpl.Packages == nil {
			tpl.Packages = []string{}
		}
		out = append(out, tpl)
	}
	return out, rows.Err()
}

// DeleteCloudInitTemplate removes a Cloud-Init template by ID.
func (c *Client) DeleteCloudInitTemplate(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM cloudinit_templates WHERE id = $1`, id)
	return err
}

// UpsertBackupArchive persists a backup archive metadata record.
func (c *Client) UpsertBackupArchive(ctx context.Context, a models.BackupArchive) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(a.ID) == "" || strings.TrimSpace(a.Storage) == "" {
		return errors.New("backup archive id and storage required")
	}
	sizeBytes := int64(math.Round(a.SizeGB * float64(bytesPerGiB)))
	if sizeBytes < 0 {
		sizeBytes = 0
	}
	var verifiedAt *time.Time
	if a.Verified {
		now := time.Now().UTC()
		verifiedAt = &now
	}
	createdAt := a.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO backup_archives (
			id, vmid, vm_name, storage_id, archive_uri, size_bytes, duration_s, checksum_sha256, verified_at, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (id) DO UPDATE SET
			vmid=EXCLUDED.vmid, vm_name=EXCLUDED.vm_name, storage_id=EXCLUDED.storage_id,
			size_bytes=EXCLUDED.size_bytes, duration_s=EXCLUDED.duration_s, verified_at=EXCLUDED.verified_at`,
		a.ID, a.VMID, a.VMName, a.Storage, "", sizeBytes, a.DurationS, zeroSHA256, verifiedAt, createdAt,
	)
	return err
}

// ListBackupArchives reads persisted backup archives ordered by created_at descending.
func (c *Client) ListBackupArchives(ctx context.Context) ([]models.BackupArchive, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, COALESCE(vmid, 0), vm_name, storage_id, created_at, size_bytes, duration_s, verified_at
		 FROM backup_archives ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.BackupArchive, 0)
	for rows.Next() {
		var a models.BackupArchive
		var sizeBytes int64
		var verifiedAt *time.Time
		if scanErr := rows.Scan(
			&a.ID, &a.VMID, &a.VMName, &a.Storage, &a.CreatedAt, &sizeBytes, &a.DurationS, &verifiedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		a.SizeGB = float64(sizeBytes) / float64(bytesPerGiB)
		a.Verified = verifiedAt != nil
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteBackupArchive removes a backup archive record by ID.
func (c *Client) DeleteBackupArchive(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM backup_archives WHERE id = $1`, id)
	return err
}

// UpsertOrchestratorPlan persists a Docker/Podman/Vagrant/Kubernetes plan.
func (c *Client) UpsertOrchestratorPlan(ctx context.Context, o models.OrchestratorPlan) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(o.ID) == "" || strings.TrimSpace(o.Name) == "" {
		return errors.New("orchestrator plan id and name required")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO orchestrator_plans (
			id, kind, name, mode, primary_count, worker_count, primary_vcpus, primary_memory_gb, primary_disk_gb,
			worker_vcpus, worker_memory_gb, worker_disk_gb, base_image, storage_pool, network_bridge,
			console_port, login_user, status, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,NOW())
		ON CONFLICT (id) DO UPDATE SET
			kind=EXCLUDED.kind, name=EXCLUDED.name, mode=EXCLUDED.mode,
			primary_count=EXCLUDED.primary_count, worker_count=EXCLUDED.worker_count,
			primary_vcpus=EXCLUDED.primary_vcpus, primary_memory_gb=EXCLUDED.primary_memory_gb,
			primary_disk_gb=EXCLUDED.primary_disk_gb, worker_vcpus=EXCLUDED.worker_vcpus,
			worker_memory_gb=EXCLUDED.worker_memory_gb, worker_disk_gb=EXCLUDED.worker_disk_gb,
			base_image=EXCLUDED.base_image, storage_pool=EXCLUDED.storage_pool,
			network_bridge=EXCLUDED.network_bridge, console_port=EXCLUDED.console_port,
			login_user=EXCLUDED.login_user, status=EXCLUDED.status, updated_at=NOW()`,
		o.ID, o.Kind, o.Name, o.Mode, o.PrimaryCount, o.WorkerCount,
		o.PrimaryVCPUs, o.PrimaryMemoryGB, o.PrimaryDiskGB,
		o.WorkerVCPUs, o.WorkerMemoryGB, o.WorkerDiskGB,
		o.BaseImage, o.StoragePool, o.NetworkBridge, o.ConsolePort, o.LoginUser, o.Status,
	)
	return err
}

// ListOrchestratorPlans reads persisted orchestrator plans ordered by created_at descending.
func (c *Client) ListOrchestratorPlans(ctx context.Context) ([]models.OrchestratorPlan, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, kind, name, mode, primary_count, worker_count, primary_vcpus, primary_memory_gb, primary_disk_gb,
		        worker_vcpus, worker_memory_gb, worker_disk_gb, base_image, storage_pool, network_bridge,
		        console_port, login_user, status, created_at, updated_at
		 FROM orchestrator_plans ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.OrchestratorPlan, 0)
	for rows.Next() {
		var o models.OrchestratorPlan
		if scanErr := rows.Scan(
			&o.ID, &o.Kind, &o.Name, &o.Mode, &o.PrimaryCount, &o.WorkerCount,
			&o.PrimaryVCPUs, &o.PrimaryMemoryGB, &o.PrimaryDiskGB,
			&o.WorkerVCPUs, &o.WorkerMemoryGB, &o.WorkerDiskGB,
			&o.BaseImage, &o.StoragePool, &o.NetworkBridge, &o.ConsolePort,
			&o.LoginUser, &o.Status, &o.CreatedAt, &o.UpdatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		o.MetadataOnly = true
		out = append(out, o)
	}
	return out, rows.Err()
}

// DeleteOrchestratorPlan removes an orchestrator plan by ID.
func (c *Client) DeleteOrchestratorPlan(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM orchestrator_plans WHERE id = $1`, id)
	return err
}

// UpsertCephClusterPlan persists a cephadm cluster deployment plan.
func (c *Client) UpsertCephClusterPlan(ctx context.Context, cp models.CephClusterPlan) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(cp.ID) == "" || strings.TrimSpace(cp.Name) == "" {
		return errors.New("ceph cluster plan id and name required")
	}
	if _, err := netip.ParseAddr(cp.AdminNodeIP); err != nil {
		return errors.New("invalid ceph adminNodeIp")
	}
	if _, err := netip.ParsePrefix(cp.PublicNetworkCIDR); err != nil {
		return errors.New("invalid ceph publicNetworkCidr")
	}
	if _, err := netip.ParsePrefix(cp.ClusterNetworkCIDR); err != nil {
		return errors.New("invalid ceph clusterNetworkCidr")
	}
	nodes := cp.Nodes
	if nodes == nil {
		nodes = []models.CephClusterNodePlan{}
	}
	nodesJSON, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	_, err = c.pool.Exec(ctx,
		`INSERT INTO ceph_cluster_plans (
			id, name, admin_node_ip, public_network_cidr, cluster_network_cidr,
			nodes, desired_osds, desired_pools, status, updated_at
		) VALUES ($1,$2,$3::inet,$4::cidr,$5::cidr,$6::jsonb,$7,$8,$9,NOW())
		ON CONFLICT (id) DO UPDATE SET
			name=EXCLUDED.name, admin_node_ip=EXCLUDED.admin_node_ip,
			public_network_cidr=EXCLUDED.public_network_cidr,
			cluster_network_cidr=EXCLUDED.cluster_network_cidr,
			nodes=EXCLUDED.nodes, desired_osds=EXCLUDED.desired_osds,
			desired_pools=EXCLUDED.desired_pools, status=EXCLUDED.status, updated_at=NOW()`,
		cp.ID, cp.Name, cp.AdminNodeIP, cp.PublicNetworkCIDR, cp.ClusterNetworkCIDR,
		string(nodesJSON), cp.DesiredOSDs, nonNilStrings(cp.DesiredPools), cp.Status,
	)
	return err
}

// ListCephClusterPlans reads persisted Ceph cluster plans ordered by name.
func (c *Client) ListCephClusterPlans(ctx context.Context) ([]models.CephClusterPlan, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, admin_node_ip::text, public_network_cidr::text, cluster_network_cidr::text,
		        nodes, desired_osds, COALESCE(desired_pools, '{}'), status, updated_at
		 FROM ceph_cluster_plans ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.CephClusterPlan, 0)
	for rows.Next() {
		var cp models.CephClusterPlan
		var rawNodes []byte
		if scanErr := rows.Scan(
			&cp.ID, &cp.Name, &cp.AdminNodeIP, &cp.PublicNetworkCIDR, &cp.ClusterNetworkCIDR,
			&rawNodes, &cp.DesiredOSDs, &cp.DesiredPools, &cp.Status, &cp.UpdatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		if len(rawNodes) > 0 {
			if err := json.Unmarshal(rawNodes, &cp.Nodes); err != nil {
				return nil, err
			}
		}
		if cp.Nodes == nil {
			cp.Nodes = []models.CephClusterNodePlan{}
		}
		if cp.DesiredPools == nil {
			cp.DesiredPools = []string{}
		}
		cp.MetadataOnly = true
		out = append(out, cp)
	}
	return out, rows.Err()
}

// DeleteCephClusterPlan removes a Ceph cluster plan by ID.
func (c *Client) DeleteCephClusterPlan(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM ceph_cluster_plans WHERE id = $1`, id)
	return err
}

// UpsertDesiredVM persists an ADR-007 desired VM specification.
func (c *Client) UpsertDesiredVM(ctx context.Context, d reconcile.DesiredSpec) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(d.VMID) == "" || strings.TrimSpace(d.Name) == "" {
		return errors.New("desired vm id and name required")
	}
	gen := d.Generation
	if gen < 1 {
		gen = 1
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO desired_vms (vm_id, name, node_id, power_state, vcpus, memory_gb, generation, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,NOW())
		 ON CONFLICT (vm_id) DO UPDATE SET
		   name=EXCLUDED.name, node_id=EXCLUDED.node_id, power_state=EXCLUDED.power_state,
		   vcpus=EXCLUDED.vcpus, memory_gb=EXCLUDED.memory_gb, generation=EXCLUDED.generation, updated_at=NOW()`,
		d.VMID, d.Name, d.NodeID, d.PowerState, d.VCPUs, d.MemoryGB, gen,
	)
	return err
}

// ListDesiredVMs reads all persisted ADR-007 desired VM specs ordered by vm_id.
func (c *Client) ListDesiredVMs(ctx context.Context) ([]reconcile.DesiredSpec, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT vm_id, name, node_id, power_state, vcpus, memory_gb, generation
		 FROM desired_vms ORDER BY vm_id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]reconcile.DesiredSpec, 0)
	for rows.Next() {
		var d reconcile.DesiredSpec
		if scanErr := rows.Scan(&d.VMID, &d.Name, &d.NodeID, &d.PowerState, &d.VCPUs, &d.MemoryGB, &d.Generation); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeleteDesiredVM removes a desired VM spec by vm_id.
func (c *Client) DeleteDesiredVM(ctx context.Context, vmID string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM desired_vms WHERE vm_id = $1`, vmID)
	return err
}

// DeleteUser removes a local or federated RBAC user account by ID (cascading sessions and TOTP rows).
func (c *Client) DeleteUser(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	return err
}

// DeleteTOTPEnrollment removes a persisted TOTP enrollment record by user_id.
func (c *Client) DeleteTOTPEnrollment(ctx context.Context, userID string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM totp_enrollments WHERE user_id = $1`, userID)
	return err
}

// SLAReportRecord represents an immutable snapshot row in the append-only sla_reports table.
type SLAReportRecord struct {
	ID                string          `json:"id"`
	DocID             string          `json:"docId"`
	PeriodKind        string          `json:"periodKind"`
	PeriodStart       time.Time       `json:"periodStart"`
	PeriodEnd         time.Time       `json:"periodEnd"`
	SnapshotJSON      json.RawMessage `json:"snapshot"`
	FingerprintSHA256 string          `json:"fingerprintSha256"`
	GeneratedBy       string          `json:"generatedBy"`
	GeneratedAt       time.Time       `json:"generatedAt"`
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		ch := s[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

// InsertSLAReport appends an immutable SLA v2 report snapshot into sla_reports.
func (c *Client) InsertSLAReport(ctx context.Context, rec SLAReportRecord) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(rec.ID) == "" || strings.TrimSpace(rec.DocID) == "" || strings.TrimSpace(rec.GeneratedBy) == "" {
		return errors.New("sla report id, docId, and generatedBy required")
	}
	switch rec.PeriodKind {
	case "monthly", "quarterly", "custom":
	default:
		return errors.New("sla report periodKind must be monthly, quarterly, or custom")
	}
	if !rec.PeriodEnd.After(rec.PeriodStart) {
		return errors.New("sla report periodEnd must be after periodStart")
	}
	fp := strings.ToLower(strings.TrimSpace(rec.FingerprintSHA256))
	if !isLowerHex64(fp) {
		return errors.New("sla report fingerprintSha256 must be 64 lowercase hex characters")
	}
	if len(rec.SnapshotJSON) == 0 || !json.Valid(rec.SnapshotJSON) {
		return errors.New("sla report snapshot JSON must be valid")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO sla_reports (
			id, doc_id, period_kind, period_start, period_end, snapshot_json, fingerprint_sha256, generated_by
		) VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8)`,
		rec.ID, rec.DocID, rec.PeriodKind, rec.PeriodStart.UTC(), rec.PeriodEnd.UTC(),
		string(rec.SnapshotJSON), fp, rec.GeneratedBy,
	)
	return err
}

// ListSLAReports returns persisted immutable SLA v2 report snapshots ordered newest first.
func (c *Client) ListSLAReports(ctx context.Context, limit int) ([]SLAReportRecord, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	lim := ClampPageLimit(limit)
	rows, err := c.pool.Query(ctx,
		`SELECT id, doc_id, period_kind, period_start, period_end, snapshot_json,
		        TRIM(fingerprint_sha256), generated_by, generated_at
		 FROM sla_reports ORDER BY generated_at DESC, seq DESC LIMIT $1`,
		lim,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SLAReportRecord, 0)
	for rows.Next() {
		var rec SLAReportRecord
		if scanErr := rows.Scan(
			&rec.ID, &rec.DocID, &rec.PeriodKind, &rec.PeriodStart, &rec.PeriodEnd,
			&rec.SnapshotJSON, &rec.FingerprintSHA256, &rec.GeneratedBy, &rec.GeneratedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ErrResourceLockNotFound is returned when a queried or deleted resource_locks row does not exist.
var ErrResourceLockNotFound = errors.New("resource lock not found")

// ResourceLockRecord represents a persisted row in resource_locks (migration 0004).
type ResourceLockRecord struct {
	ResourceKey string    `json:"resourceKey"`
	LockKind    string    `json:"lockKind"`
	HolderID    string    `json:"holderId"`
	TaskID      *string   `json:"taskId,omitempty"`
	AcquiredAt  time.Time `json:"acquiredAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// GetResourceLock fetches a single row from resource_locks by resource_key.
func (c *Client) GetResourceLock(ctx context.Context, resourceKey string) (*ResourceLockRecord, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(resourceKey)
	if key == "" {
		return nil, errors.New("resource key required")
	}
	var rec ResourceLockRecord
	err := c.pool.QueryRow(ctx,
		`SELECT resource_key, lock_kind, holder_id, task_id, acquired_at, expires_at
		 FROM resource_locks WHERE resource_key = $1`,
		key,
	).Scan(&rec.ResourceKey, &rec.LockKind, &rec.HolderID, &rec.TaskID, &rec.AcquiredAt, &rec.ExpiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrResourceLockNotFound
		}
		return nil, err
	}
	return &rec, nil
}

// DeleteResourceLock atomically deletes and returns a resource_locks row by resource_key.
func (c *Client) DeleteResourceLock(ctx context.Context, resourceKey string) (*ResourceLockRecord, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(resourceKey)
	if key == "" {
		return nil, errors.New("resource key required")
	}
	var rec ResourceLockRecord
	err := c.pool.QueryRow(ctx,
		`DELETE FROM resource_locks WHERE resource_key = $1
		 RETURNING resource_key, lock_kind, holder_id, task_id, acquired_at, expires_at`,
		key,
	).Scan(&rec.ResourceKey, &rec.LockKind, &rec.HolderID, &rec.TaskID, &rec.AcquiredAt, &rec.ExpiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrResourceLockNotFound
		}
		return nil, err
	}
	return &rec, nil
}
