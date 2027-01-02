# SparkVE-HyperVisor — Actionable TODO Checklist (`v0.14.3` → `v1.0`)

**Canonical Plan:** [`SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`](./SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md) · **Roadmap:** [`ROADMAP.md`](./ROADMAP.md) · **PRR Scorecard:** [`docs/dev/PRR_SCORECARD_v0.14.3.md`](./docs/dev/PRR_SCORECARD_v0.14.3.md) · **RFC Compliance:** [`docs/SPARKVE_RFC_COMPLIANCE.md`](./docs/SPARKVE_RFC_COMPLIANCE.md) · **Admin Manual:** [`docs/manual/README.md`](./docs/manual/README.md)

## Completed in `v0.14.3` (All 6 Helper Executors, AppArmor `enforce`, Bare-Metal Kernel, Greenfield UEFI 3-Node Cluster & Peer Token Fix)

- [x] **6/6 Privileged `sparkved-helper` Executors Live** — Implemented `sdn.apply`, `lxc.exec`, `lxc.usernsexec`, `virtv2v.run`, `storage.mount`, and `apt.apply` (zero `NOT_CONFIGURED` stubs, `os.OpenRoot`, shell/interpreter blocklist, `SPARKVE_HELPER_ENABLE_APPLY=1` opt-in). Hardened AppArmor `enforce` profiles (+ `libvirtd` `ptrace (read)` override); verified `18/18` live RPCs on all 3 nodes (`0` denials).
- [x] **Custom Bare-Metal Kernel `7.3.11-sparkve-alsyundawy` (`build-kernel.yml` run `53262739565`)** — Enabled UEFI FB/DRM/VMWGFX (`1f26abf`), MBR/GPT/EFI/initramfs/microcode (`c0e0cd2`), full Dell `Rx1x`+ & HPE `Gen7`+ storage/NIC/IPMI/GPU/EDAC/firmware drivers + Kconfig parent switches + `phanfw.bin` (`8fb347e`, `252974c`). Verified live `BAREMETAL_SYM_CHECK_BAD=0`, `MISS_MOD=0` (`43/43` modules), MOK-signed OpenZFS `2.4.5` (`7.3.11-zabbly+` fallback).
- [x] **Greenfield 3-Node UEFI `256/512/512` Cluster & `SPARKVE_CLUSTER_TOKEN` Fix (`3fcdaf9`)** — Reset clone identities, ordered `/etc/hosts`, `-net.ipv6.conf.*` (`SYSCTL_V6_ERR=0`, `IP6=0`), `libvirtd.socket` `0660 root:libvirt`, `/etc/corosync/uidgid.d/sparkve`, `auth_allow_insecure_global_id_reclaim=false`, fresh Let's Encrypt TLS, Corosync `3/3`, `etcd 3/3`, Ceph `18.2.7` `3` MON/MGR/OSD (`32 active+clean`), PG `17.12` (`0001`–`0004`), `registerEnvTokens` least-privilege `RoleAuditor` (`federated /api/telemetry` `3/3`, mutating `POST` `403`).
- [x] **Clean Public Repo (`8f24c14` / `v0.14.3-clean`) & Dependabot Fix** — Scrubbed real hostnames/IPs to RFC dummy values (legacy immutable releases archived privately); fixed `.github/dependabot.yml` `"npm"` → `"bun"` matching `bun.lock` (run `53254493173`).

## Completed in `v0.14.2` (Helper Executors, `swtpm` Packaging, Live Force-Unlock, Load-Shedding, Cosign & Draft-First ISO Publisher)

- [x] **Prior Releases Recorded (`v0.14.1` @ `4668dee` & `v0.14.1-iso.1`)** — `v0.14.1` tagged and released; draft-first `.github/workflows/publish-iso-release.yml` (run `53229265542`) published [`v0.14.1-iso.1`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.1-iso.1) (`15` assets incl. Debian 13 `trixie` & Debian 14 `forky` ISOs); keyless Sigstore `cosign sign-blob` (`v3.1.5`) emits `SHA256SUMS.txt.bundle` (`11K`) in `ci.yml`; `4` cluster ops analytics tabs mounted (`e6d3ec0`).
- [x] **Backend Hardening & APIs (`v0.14.2` Track 1)** — `POST /api/backups/swtpm/package` (`backup:manage`, dry-run default, atomic `.spkvbkp2`), `POST /api/cluster/locks/force-unlock` (`SuperAdmin`, `confirm: true`, immutable audit) + live `sparkve-cli lock force-unlock` remote call, pure-Go `vma.extract`, `SPARKVE_HELPER_ENABLE_APPLY=1`-gated `network.apply`/`firewall.apply` (`systemd-run` dead-man rollback) & typed staging guards for `sdn.apply`/`lxc.*`/`virtv2v.run`/`storage.mount`/`apt.apply`, priority load-shedding (`SPARKVE_BULK_MAX_CONCURRENT`, `503 LOAD_SHED_BULK` + `Retry-After: 2`), and `ResolveGuestCPUXML()` `x86-64-v2-AES` cluster default.
- [x] **UI, OpenAPI & Docs (`v0.14.2` Tracks 2 & 3)** — Track 2 bumped `package.json`/`server.ts`/`src/utils/version.ts` to `0.14.2` with `ConfirmButton` (`12` view components), empty states, and `handleTabListKeyDown` ARIA tablists (`10` components; `tsc 0`, `41/41`, `vite build 1.55s`). Track 3 bumped `docs/openapi.yaml` (`0.14.2`, `138` paths / `163` ops), `deploy/ansible/playbook.yml`, `deploy/observability/prometheus.yml`, `docs/manual/{README,01,06,07,08,10}`, `docs/DEPLOYMENT_GUIDE.md`, `docs/dev/PRR_SCORECARD_v0.14.2.md`, and living docs.

## Completed in `v0.14.0`–`v0.14.1` (Live Rollout, Kernel/ISO CI & PRR Gap Remediation)

- [x] **Live `v0.14.0` Cluster Rollout & Companion Kernel Release** — Rolled out `sparkved`, `sparkved-helper` (`SO_PEERCRED`, `Type=notify`, `WatchdogSec=30s`), and `sparkve-cli` sequentially `node3 → node2 → node1` with PG `0001`–`0004` migrations and green CI/MegaLinter/CodeQL (`b297f70`). Published `13` SHA-256 verified Debian 13/14 `7.3.11-sparkve-alsyundawy` + OpenZFS `2.4.5` `.deb`/`.tar.xz` assets on [`v0.14.0-kernel.1`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.0-kernel.1) (CI run `53220730988`, `6/6` jobs green).
- [x] **Observability, CLI & Startup Hardening (`v0.14.0`–`v0.14.1`)** — `111` distinct `sparkve_*` metrics, `42` Grafana panels, `29` Prometheus alert rules (`SparkVESLABurnRateTicket` added and **29/29** rules deep-linked to `docs/manual/01`–`16-*.md`), `29` `sparkve-cli` commands (`28` excl. `version`, incl. `support-bundle`, `cluster promote`, `lock force-unlock`), `db.VerifySchemaVersion` wired at `sparkved` startup, `internal/sdnotify` wired in `sparkved-helper`, `internal/backup/swtpm.go`, and `deploy/backup/sparkve-host-config-backup.{sh,service,timer}`.
- [x] **Deploy, Packaging, Installer & CI Hardening (`v0.14.1` Track 3)** — Nginx `client_max_body_size 512m;` + IPv6 comment; `CPUQuota=200%`/`100%` + `OnFailure=sparkve-failure-notify@%n.service` wired with new `sparkve-failure-notify@.service`; `build-deb.sh` packages notifier + disabled backup/OOM examples; `install-sparkve-debian13.sh` & `playbook.yml` support Debian `13`/`14` (`0.14.1`), optional `--helper`, OOM drop-ins, and staged disabled backup timers; `verify-release.sh --require-signature`; `ci.yml` dynamic version from `package.json`; `build-iso.yml` `linux-firmware` SHA-256 verification + non-empty QEMU smoke-log assertions; `build-kernel.yml` optional OpenZFS digest verification; `docs/openapi.yaml` bumped to `0.14.1`; `ONCALL_ESCALATION_MATRIX.md`, `POSTMORTEM_TEMPLATE.md`, and `PRR_SCORECARD_v0.14.1.md`.

## Completed in `v0.13.2` (Deep Parallel Audit Remediation, Vector CAPTCHA & Lazy Bundle Split)

- [x] **DB/PG Atomic Sync & Migrations** — Fixed `ApplyMigrations` `checksum` column/drift check, `audit_log` `BEFORE TRUNCATE` trigger, `chk_users_password_iter_floor`, `AppendAuditAndEvent`, `ClaimUnpublishedDomainEvents` (`FOR UPDATE SKIP LOCKED`), `UpsertIntegrationConnection` probe fields, startup hydration ordering & full-entity `s.seq` recovery.
- [x] **WS/PTY Concurrency, Auth & CAPTCHA Hardening** — `ws_relay` `writeMu`/10s deadline/control-frame isolation/`FIN`+`RSV` check; `pty_relay` process-group reap + `ErrPTYStartFailed`; vector `<path>` SVG CAPTCHA (`internal/captcha`, `src/server/captcha.ts`); isolated `captchaLimiter`/`totpLimiter`; timing-equalized PBKDF2 + upper iteration cap; strict `connect-src 'self'` CSP; upload semaphore + TOCTOU guards; DNS SSRF outside lock; NAT64/TEST-NET/benchmark SSRF blocks.
- [x] **Frontend Contracts, UX & Performance** — Fixed VM action/create/rollback contracts, `ClusterHAView` `satisfied`/`minFreeMemAfterGb`, `ProxmoxView` `relativePath`, `OrchestratorView` `key={section}` + `probeSeqRef`, `ClusterOpsView` `Promise.allSettled`, `InstancesView` QGA wiring, `ConfirmButton` two-step delete/revoke, `src/utils/version.ts`, responsive tables/grids, and `vendor-react`/`OverviewView` lazy split (`chartsOnAuth=false`, `LCP 380 ms`, `CLS 0.0055`).

## Completed in `v0.13.0` (SVG CAPTCHA, VMDK/OVA/CT Import, Boot Splash, PTY WS Terminal, Deep SRE Telemetry, Gin `v1.13.0`, RFC 9457 & Font Awesome `7.3.1`)

- [x] **Custom 8-Char SVG CAPTCHA (`internal/captcha/`, `AuthGate.tsx`)** — `GET /api/auth/captcha` using CSPRNG `ACDEFGHJKLMNPQRTUVWXY34679`, single-use, `5m` TTL, zero external service.
- [x] **VMDK, OVA & Proxmox VE CT Inspection (`internal/vmimport/`)** — `POST /api/images/inspect-{vmdk,ova,ct}` (`vzdump-lxc-*.tar.*`) with anti-XXE XML parsing and zip-slip-confined `os.OpenRoot`.
- [x] **QEMU/KVM `SparkVE-HyperVisor` Boot Logo (`internal/bootsplash/`)** — Pure-Go 24-bit `640×480` BMP + SeaBIOS `fw_cfg` + SMBIOS `manufacturer=SparkVE-HyperVisor` for all non-LXC VMs (`GET /api/meta/boot-logo`).
- [x] **Interactive Full PTY WebSocket Terminal (`@xterm/xterm 6.0.0`, `creack/pty v1.1.25`)** — Added `@xterm/addon-fit 0.11.0`, `@xterm/addon-web-links 0.12.0`, `POST /api/terminal/ticket` (SuperAdmin-only), and `GET /api/terminal/ws` while preserving allowlisted read-only diagnostics.
- [x] **Deep Telemetry & SRE SLA Observatory (`internal/observability/`, `ReportsView.tsx`)** — Adapted from `SparkDNSGuard`, `SparkMailServer`, `SparkPanelHost`, and `SparkVPN-Manager`: `GET /api/telemetry/deep`, `POST /api/observability/sla/summary` (per-core `/proc/stat`, slab/dirty/pageTables, Linux PSI, error budget, `1h`/`6h` burn rate, MTTD/MTTR, `p50`/`p95`/`p99`, perceptual `log1p` heatmap).
- [x] **Gin `v1.13.0` + Plugins & RFC 9457 / RFC 6585** — Wrapped `sparkved` mux with Gin `v1.13.0`, `gin-contrib/gzip v1.2.12`, `gin-contrib/cors v1.7.13`, `gin-contrib/requestid v1.0.12`, `gin.Recovery()`; adopted `application/problem+json` + `Retry-After` ([`docs/SPARKVE_RFC_COMPLIANCE.md`](./docs/SPARKVE_RFC_COMPLIANCE.md)).
- [x] **Tailwind v4 + Font Awesome `7.3.1` UI/UX** — Added `@fortawesome/fontawesome-free 7.3.1`; intentionally excluded Bootstrap & jQuery to avoid CSS cascade conflicts and React 19 DOM clashes.
- [x] **OpenAPI `3.1.0` Expansion (`docs/openapi.yaml`)** — Expanded `127` → **`136`** unique paths (`152` → **`161`** HTTP ops). Verified `167` `.go` / `67` `*_test.go` / `45/45` `-race` `ok`, CWV `LCP 452 ms` / `INP 104 ms` / `CLS 0.0249`, and `30` fresh `v0.13.0` screenshots.

## Completed in `v0.11.0`–`v0.12.1` (PG Sequence Fix, 9-Table Write-Through, `executil`, Redfish `env:`, Atomic CRL, Desired-State API, WS Origin, TOTP Rate Limit, CLI SDK & 22 UI Panels)

- [x] **Full 9-Table PG Write-Through (`ARCH-05`/`06`, `internal/api/pg_sync.go`)** — Write-through across all 9 durable tables (`storage_pools`, `networks`, `firewall_rules`, `snapshot_policies`, `integration_connections`, `migration_plans`, `backup_jobs`, `audit_log`, `domain_events`) with drop/error counters.
- [x] **Redfish `env:` Prefix Allowlist (`HA-01`, `internal/fence/fence.go`)** — Enforced strict `env:` secretRef prefix allowlist alongside `SPARKVE_REDFISH_ALLOWED_HOSTS` SSRF guard.
- [x] **QGA Dead-Branch Fix (`HYP-04`)** — Removed unreachable dead branch in QGA Unix-socket handling.
- [x] **CRL `os.OpenRoot` Atomic Temp Save (`AGENT-02`/`IAM-04`, `internal/pki/crl.go`)** — Atomic temp-file CRL persistence confined under `os.OpenRoot`.
- [x] **Shared `internal/executil` Package** — Consolidated bounded shell-free command execution.
- [x] **`sparkve-cli` Reuses `pkg/sparkveclient` (`ECO-01`)** — `25` commands reusing the shared Go SDK.
- [x] **`PUT /api/cluster/desired-state/{id}` (`ADR-007`)** — Persists explicit desired VM state for advisory drift reconciliation.
- [x] **WebSocket `Origin` Check (`HYP-04`)** — Validates `Origin` on `GET /api/instances/{id}/console/ws`.
- [x] **TOTP Rate Limiting (`IAM-02`)** — Rate limits MFA verification/confirmation endpoints.
- [x] **`22` Newly Wired UI Panels (`src/components/`)** — Exposed live backend capabilities in React SPA.
- [x] **OpenAPI `3.1.0` Full Go Path Coverage (`docs/openapi.yaml`)** — Covers all unique Go API paths.
- [x] **PostgreSQL `audit_log` Sequence Collision Fix (`v0.12.1`, `SQLSTATE 23505`)** — Added `MaxAuditIDSeq(ctx)` in `internal/db/entities.go` and advanced `s.seq` past `max(counts.AuditLog, counts.DomainEvents, maxAudID)` during `HydrateFromDB`.
- [x] **Orphan Screenshot Cleanup & Docs Sync** — Deleted `v6-auth-setup.png`, `v6-overview-live.png`, `v6-rbac-audit.png`, `v6-windows-profiles.png`; reconciled docs and refreshed all `30` `v0.13.0` screenshots in `docs/screenshots/` (`22` viewports / `175/175` full-tier / `265` checks, `0` errors).

## Completed in `v0.10.0` (Windows XML + DiskSpd, IPMI/Redfish Fence, LXC/SAN/SDN/Orch Probes, Native VMA, SLO Evaluator & ISO Builder)

- [x] **`WIN-03`/`04` (`internal/winprofile/domain_xml.go`, `deploy/benchmarks/run-windows-diskspd.ps1`)** — Windows KVM XML + DiskSpd PowerShell harness.
- [x] **`HA-01`/`03` (`internal/fence/fence.go`)** — IPMI argv, HTTPS Redfish reset client, `/dev/watchdog` probe & failover ordering (`POST /api/cluster/fence/plan`, `/redfish-reset`).
- [x] **`LXC-02` / `ST-01`–`03` / `NW-02`–`04` / `ECO-04`** — Live host probes (`GET /api/lxc/containers`, `/api/storage/discovery`, `/api/network/runtime`, `/api/orchestrators/{kind}/runtime`).
- [x] **`MIG-04` (`internal/vma/extract.go`)** — Native Go `.vma` header & config blob inspector (`POST /api/integrations/proxmox/vma/inspect`).
- [x] **`FI-01`/`02` (`internal/chaos/slo.go`)** — Empirical RTO/RPO/detection/fencing SLO evaluator (`POST /api/cluster/slo/calculate`).
- [x] **`INS-01`/`02`** — `deploy/installer/preseed-debian13.cfg` & `build-iso.sh`.

## Completed in `v0.9.0` (PG Hydration, RFC 6455 WS Relay, Persistent CRL, VFIO XML, Dry-Run Diff & Tenant Quota API)

- [x] **`ARCH-05`/`06` PG Hydration (`internal/api/pg_sync.go`)** — Startup hydration + non-blocking worker writing `audit_log` & `domain_events` + `SettingsView` 9-table counts.
- [x] **`HYP-04` WebSocket Relay (`internal/console/ws_relay.go`)** — Stdlib RFC 6455 handshake/framing + `GET /api/instances/{id}/console/ws?ticket=...`.
- [x] **`AGENT-02`/`IAM-04` CRL (`internal/pki/crl.go`)** — Persistent `0600` `revoked-serials.json` reloaded on startup.
- [x] **`VM-04` VFIO XML (`internal/iommu/vfio_xml.go`)** — `POST /api/host/vfio-xml` + `sparkve-cli vfio-xml`.
- [x] **`NW-01` Dry-Run Diff (`internal/netapply/diff.go`)** — `POST /api/network/dry-run`.
- [x] **`TEN-01` Quota API** — `POST /api/tenants/quota/check` (`409` on breach + showback).
- [x] **`SC-01` / `ECO-03`** — `deploy/packaging/verify-release.sh` & `deploy/ansible/sparkve-inventory.example.ini`.

## Completed in `v0.7.0`–`v0.8.0` (QGA Client, TOTP Store, DB CRUD/Counts, Drift, SMART, Audit Pagination, Outbox & APT Probe)

- [x] **`HYP-04` QGA Transport (`internal/console/qga_client.go`)** — Confined Unix-socket JSON-RPC client (`POST /api/instances/{id}/qga`, `503` when absent).
- [x] **`IAM-02` TOTP Store (`internal/totp/store.go`)** — Replay-protected enrollment + 6 SHA-256 recovery codes (`enroll`/`confirm`/`status`).
- [x] **`ARCH-05` DB CRUD & Telemetry (`internal/db/{entities,stats}.go`)** — Parameterized `pgx/v5` CRUD + `GET /api/system/db-entities`.
- [x] **`ARCH-06` Outbox Relay (`GET /api/system/outbox`, `POST /api/system/outbox/dispatch`)** — Pending count + replay from `domain_events`.
- [x] **`AGENT-02` / `IAM-04` (`internal/pki/enroll.go`)** — `LoadRootCA`, `SignNodeCSR`, `POST /api/cluster/enroll` & `POST /api/cluster/ca/revoke`.
- [x] **`HYP-03` Live Drift (`GET /api/cluster/reconcile`)** — `ADR-007` advisory drift report against live `libvirt`.
- [x] **`ST-04` Live SMART (`internal/smart/probe.go`, `GET /api/host/smart`)** — Shell-free `smartctl --json` probe (`503` when absent).
- [x] **`MIG-02`/`04` Argv (`internal/migrate/exec.go`)** — Shell-free `rbd cp` & TLS-only `virt-v2v` builder.
- [x] **`UPD-01` APT Probe (`internal/upgrade/apt_probe.go`)** — Read-only `apt-get --just-print upgrade` parser.
- [x] **`ARCH-03` Audit Pagination** — `?limit=&after=` (`total`, `nextCursor`) on `GET /api/audit`.

## Completed in `v0.1.1`–`v0.6.0` (Foundation Hardening, Single-Binary Go, Core Engines & CI)

- [x] **`SEC-FIX-01`–`08` & `DEP-SEC-01`** — Closed `F-01`–`F-10`, CodeQL `#1`–`#12` (`0` open alerts), tightened `package.json` floors (`vite ^8.4.6`, `react ^19.3.1`), removed `package-lock.json` (`bun.lock` sole lockfile) and dead deps.
- [x] **`CVE-QEMU-01`** — Added `DisableVhostNet` option + cold VM power-cycle policy (`CVE-2026-137688`).
- [x] **`HYG-01`–`06` & `QA-01`–`03`** — TS/Go validation parity, 30s TTL probe cache, `AbortController`, modal a11y + Edit CRUD UIs, `0` `eslint-disable`, `src/server/server.test.ts`, VM `.env.vm` active.
- [x] **`ARCH-02` / `ARCH-04` / `ARCH-07`** — Go `//go:embed all:dist` single-binary `sparkved` live at `https://sparkve.example.com`; `router.go` modularized (`1,974L → 1,216L`) across `auth.go`, `validators.go`, `windows_profiles.go`, `pg_sync.go`, and `handlers_*.go`.
- [x] **`OBS-01`–`02`, `MIG-03`, `HA-02`, `WIN-01`–`02`, `VM-01`–`04`, `BKP-01`–`03` Core, `IAM-01`–`03` Core, `LXC-01`, `NW-01`–`04` Core, `HOSTSEC-01`–`02`, `SC-01`–`02`, `ECO-02`–`03` Starter** — All core packages verified in VM/CI.
- [x] **`DOC-01`–`02`** — Recorded `ADR-001`–`ADR-011` and reconciled all `25` `.md` docs.

## Remaining Runtime & External Work (`v0.14.2` → `v1.0.0`)

- [ ] **Open PRR Code/Ops Gaps (`PRR_SCORECARD_v0.14.2.md`)** — Staged host execution backends for `sdn.apply`, `lxc.exec`, `lxc.usernsexec`, `virtv2v.run`, `storage.mount`, and `apt.apply` (currently return `NOT_CONFIGURED` after `SPARKVE_HELPER_ENABLE_APPLY=1` + binary check), live `node1`–`node3` `v0.14.0 -> v0.14.2` upgrade, `aa-enforce`, DR rebuild, `pprof` soak, `UPS`/degraded-boot, `MTU 9000` PMTUD + dead-man rollback live tests, `swtpm` live archive/restore drill, and coordinator refresh of `README*`/`DOCNOTE`/`CHANGELOG`/screenshots.

- [~] **`ARCH-01`** — Optional split of dev-only `server.ts` (`2,358`L) and `App.tsx` (`1,103`L).
- [ ] **`HYP-01`/`VM-01`–`02`** — Live QMP/libvirt hotplug & linked-clone orchestration.
- [ ] **`LXC-02`** — Daemon `lxc-start`/`lxc-stop`/`lxc-destroy` orchestration (`ADR-005`).
- [ ] **`ST-03` / `NW-02`–`04`** — Automated NFS/iSCSI/NVMe-oF mount lifecycle & netlink/OVS/FRR EVPN apply + hardware watchdog rollback.
- [ ] **`CL-01`–`03`** — External QDevice host & automated VM evacuation.
- [ ] **`MIG-01`–`02`** — Live libvirt TLS migration execution & `migrate-rbd` (currently `503`).
- [ ] **`BKP-01`–`03`** — QEMU dirty-bitmap incremental backup runner, S3/NFS offload & bootable VM restore drill (currently `503`).
- [ ] **`IAM-01`–`04`** — Persistent federated OIDC/SAML/LDAP sessions, WebAuthn & Vault secret rotation.
- [ ] **`ECO-02`/`04` & `UPD-01`** — Full Terraform Plugin Framework provider, orchestrator daemon runners & live rolling package apply/rollback.
- [ ] **`EXTERNAL` Qualification** — Bare-metal UEFI/RAID/HBA installer (`INS-01`/`02`), licensed Windows ISO boot + DiskSpd (`WIN-03`/`04`), physical IPMI/Redfish/watchdog fencing (`HA-01`/`03`), power-loss fault injection (`FI-01`/`02`), vendor HCL cert (`HCL-01`), and third-party pen-test (`HOSTSEC-02`/`GA-01`).

## Operator Decisions

- [x] ~~Confirm **kernel baseline**~~ — Closed by **`ADR-009`** (Debian `13` Stable kernel baseline; `linux-zabbly` opt-in lab only).
- [x] ~~Confirm **git remote strategy** for local orphan `6a8e145`~~ — Resolved via lossless merge `0c0bb30` pushed to `origin/main`.
- [x] ~~Provide **`.env.vm`** target VM credentials~~ — Configured locally (gitignored, `chmod 600`).
- [ ] Confirm **`server.ts` disposition** post-`v1.0.0` (keep dev/preview harness vs remove).
