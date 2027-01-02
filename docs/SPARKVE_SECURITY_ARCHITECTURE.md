# SparkVE — Security Architecture

**Reference Date:** `2027-01-02` · **Version:** `0.14.2`

## 1. Trust Boundaries

1. **Browser Client (Untrusted):** Holds only an in-memory `Authorization: Bearer <token>` (never `localStorage` or `sessionStorage`). Never trusted for roles, node ownership, or permissions.
2. **Control-Plane API (`sparkved` production w/ Gin `v1.13.0` / `server.ts` dev-only):** Enforces authentication (`401`), least-privilege RBAC/ABAC (`403`), SuperAdmin-only PTY ticket issuance (`POST /api/terminal/ticket`), strict schema validation (`400`), WebSocket `Origin` validation, bounded login and TOTP rate limiting (`429` with RFC 6585 `Retry-After`), RFC 9457 Problem Details (`application/problem+json`, [`SPARKVE_RFC_COMPLIANCE.md`](./SPARKVE_RFC_COMPLIANCE.md)), and SHA-256 hash-chained audit logging.
3. **CLI Client (`sparkve-cli`):** `29` commands (`28` excl. `version`, incl. `support-bundle`, `cluster promote`, `lock force-unlock`) reusing `pkg/sparkveclient`, reading `SPARKVE_TOKEN` strictly from environment (never CLI flags), enforcing TLS 1.2+ (`SPARKVE_CA_FILE` opt-in), disabling redirects, and capping responses at `16 MiB`.
4. **Privilege-Separated Node & Helper Layer (`sparkved` + `sparkved-helper`):** `sparkved` drops privileges (`CapabilityBoundingSet=`, `CPUQuota=200%`, `OnFailure=sparkve-failure-notify@%n.service`) and delegates root RPCs (`ceph.rbd`, `smart.probe`, `docker.sock`/`podman.sock` GET-only, `systemd.failed_units`, `ksm.set`, pure-Go `vma.extract`, and `SPARKVE_HELPER_ENABLE_APPLY=1`-gated `network.apply`/`firewall.apply` dead-man rollback + typed staging guards) over `SO_PEERCRED`-verified `/run/sparkve-helper/helper.sock` (`CPUQuota=100%`, `Type=notify`).

## 2. Implemented Safeguards (`v0.14.2`)

- **Release & Supply-Chain Hardening (`v0.14.1`–`v0.14.2`):** Keyless Sigstore `cosign sign-blob` (`v3.1.5` via `sigstore/cosign-installer@v4.1.4`) generates `SHA256SUMS.txt.bundle` (`11K`) in `ci.yml`; `publish-iso-release.yml` stages draft releases before atomic publish (`v0.14.1-iso.1`, `15` assets, run `53229265542`); `verify-release.sh --require-signature` fails closed when bundle or `cosign` is missing; `build-iso.yml` verifies `linux-firmware` against `sha256sums.asc` and fails on empty QEMU smoke logs; `build-kernel.yml` checks OpenZFS release digest when published; `deploy/nginx/sparkve.conf` tightens `/api/images/upload` `client_max_body_size 512m;`; `sparkve-failure-notify@.service` logs failed units with `DynamicUser=yes` and zero secrets.
- **Database, Backups, Load-Shedding & PRR (`v0.14.0`–`v0.14.2`):** PG `0001`–`0004` (`sla_reports` immutable trigger, `VerifySchemaVersion` at boot), `SPKVBKP2` + `POST /api/backups/swtpm/package` (atomic `0600` `.spkvbkp2`), SuperAdmin-only `POST /api/cluster/locks/force-unlock` (audit-logged, `confirm: true`), `PriorityLimiter` (`SPARKVE_BULK_MAX_CONCURRENT`, protecting `/api/health`, `/api/metrics`, fencing, and maintenance), `deploy/backup/sparkve-host-config-backup.{sh,service,timer}`, `ONCALL_ESCALATION_MATRIX.md`, `POSTMORTEM_TEMPLATE.md`, and `PRR_SCORECARD_v0.14.2.md`.

- **Custom 8-Character SVG CAPTCHA (`v0.13.0`, `internal/captcha/`, `AuthGate.tsx`):** `GET /api/auth/captcha` draws 8 chars from the non-ambiguous CSPRNG alphabet `ACDEFGHJKLMNPQRTUVWXY34679`, enforces single-use redemption with a `5m` TTL, and requires zero external CAPTCHA services.
- **Anti-XXE & Zip-Slip-Confined VM Import (`v0.13.0`, `internal/vmimport/`):** `POST /api/images/inspect-{vmdk,ova,ct}` validates `.vmdk`, `.ova`, and Proxmox VE CT (`vzdump-lxc-*.tar.*`) archives inside `os.OpenRoot` with anti-XXE XML parsing and path-traversal guards.
- **SuperAdmin PTY WebSocket Gate (`v0.13.0`):** `POST /api/terminal/ticket` requires `SuperAdmin` role before upgrading `GET /api/terminal/ws` (`github.com/creack/pty v1.1.25`); allowlisted read-only host diagnostics remain preserved.
- **Gin `v1.13.0` Middleware & RFC Error Standards (`v0.13.0`):** Wraps `sparkved` HTTP mux with Gin `v1.13.0`, `gin-contrib/gzip v1.2.12`, `gin-contrib/cors v1.7.13`, `gin-contrib/requestid v1.0.12`, and `gin.Recovery()`. Emits **RFC 9457 Problem Details** (`application/problem+json`) and **RFC 6585 `Retry-After`** headers (see [`SPARKVE_RFC_COMPLIANCE.md`](./SPARKVE_RFC_COMPLIANCE.md)).

- **Removal of `X-SparkVE-Role`:** Removed and regression-tested across Go, TS, and React.
- **Password, Token & MFA Security:** Go `PBKDF2-HMAC-SHA256` (`600,000` iter); TS `scrypt`; 32-byte CSPRNG opaque tokens stored strictly as SHA-256 hashes; replay-guarded per-user TOTP enrollment (`internal/totp/store.go`) with **rate limiting (`v0.12.1`)** and 6 SHA-256 recovery codes.
- **Fail-Closed Durable State & 9-Table PG Write-Through:** Corrupt `state.json` triggers `.corrupt.<ts>`, refuses overwrites, and returns `503 STATE_STORE_LOCKED`. Full 9-table PostgreSQL write-through (`internal/api/pg_sync.go`) tracks atomic drop/error counters and resolves `audit_log` sequence collisions via `MaxAuditIDSeq` (`v0.12.1`).
- **WebSocket `Origin` Validation (`v0.12.1`):** `GET /api/instances/{id}/console/ws` enforces single-use HMAC ticket, `Origin` check, and `ValidateBackendTarget` confinement (`503` when `SPARKVE_CONSOLE_TARGET` unset).
- **Redfish `env:` Prefix Allowlist & SSRF Defenses:** `internal/fence/fence.go` restricts Redfish secret references strictly to the **`env:`** prefix alongside `SPARKVE_REDFISH_ALLOWED_HOSTS` (zero request-tainted URL fields). General SSRF guard resolves DNS and blocks loopback, private, CGNAT, link-local, `::ffff:*`, `.local`, and `.internal`.
- **Atomic `os.OpenRoot` CRL Persistence (`v0.12.1`):** `internal/pki/crl.go` saves revoked serials atomically via temp file + rename inside `os.OpenRoot` (`0600`).
- **QGA Dead-Branch Cleanup (`v0.12.1`):** Removed unreachable dead branch in QGA Unix-socket client/handler path; `guest-exec` remains forbidden.
- **Bounded Rate Limiter & Error Hygiene:** `LoginRateLimiter` (`maxKeys=10_000`), `express-rate-limit v8.7.6`, trailing JSON `io.EOF` checks, and `CWE-200` `/api/health` redaction of internal `etcd` endpoints.
- **Audit Integrity & Headers:** SHA-256 hash chain + `auditAnchorHash` + PG `0003` immutability triggers + RFC 5424 SIEM export; `CSP`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`, `Permissions-Policy`, optional `HSTS`, `Cache-Control: no-store`.
- **Supply-Chain CI:** Automatic SHA-pinned `ci.yml`, `mega-linter.yml`, `codeql.yml` (`0` open CodeQL alerts), `bun audit` (`0` vuln; patched `vite ^8.4.6`, `react ^19.3.1`), `govulncheck`/`gosec` clean, `pgx/v5 v5.14.1` (`CVE-2026-41889`), `SPARKVE_DISABLE_VHOST_NET` (`CVE-2026-137688`), `.deb` + `.sha256` + CycloneDX SBOM + `verify-release.sh`.

## 3. Remaining Hardening & External Audit

- **Software Integration (`PARTIAL`):** Persistent federated OIDC/SAML/LDAP sessions, WebAuthn MFA, Vault secret rotation, and live rolling package apply/rollback.
- **External Qualification (`EXTERNAL`):** Independent third-party penetration test (`HOSTSEC-02` / `GA-01`).
