# SparkVE — Current State Repository Audit

**Reference Date:** `2027-01-02`
**Audited Version:** `0.14.2` *(prior `v0.14.1` @ `4668dee`; live cluster `v0.14.0` `node3 → node2 → node1`; companion releases [`v0.14.1-iso.1`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.1-iso.1) `15` assets & [`v0.14.0-kernel.1`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.0-kernel.1) `13` assets; privilege-separated `sparkved` + `sparkved-helper` + `sparkve-cli` `29` commands (`28` excl. `version`); `290` `.go` / `119` `*_test.go` / `70` pkg dirs; `0001`–`0004` migrations; `111` distinct `sparkve_*` metrics; `29` runbook-linked alert rules; `42` Grafana panels; `6` CI workflows)*
**Verification Environment:** Dedicated Debian `13` build/lint VM (`build-vm`, `.env.vm` + `vm-exec.sh`) + automatic SHA-pinned GitHub Actions (`SparkVE CI` w/ keyless Cosign, `MegaLinter v10.2.0`, `CodeQL v4`, plus `build-iso.yml`, `build-kernel.yml`, and `publish-iso-release.yml`).

## 1. Current Repository Architecture (`v0.14.2`)

| Path | Layer | Role | Status (`v0.14.2`) |
| --- | --- | --- | --- |
| `backend-go/cmd/sparkved/` | Go Control Plane | Production single binary (`//go:embed all:dist`, `CGO_ENABLED=0`, in-process `internal/agent/`, `VerifySchemaVersion` boot check, `PriorityLimiter`, `Type=notify`, `CPUQuota=200%`, `OnFailure=sparkve-failure-notify@%n.service`) | `VERIFIED` (`v0.14.0` live; `v0.14.2` ready) |
| `backend-go/cmd/sparkved-helper/` | Privileged Helper | Root RPC helper (`SO_PEERCRED` over `/run/sparkve-helper/helper.sock`, `Type=notify`, `WatchdogSec=30s`, `CPUQuota=100%`, pure-Go `vma.extract`, `SPARKVE_HELPER_ENABLE_APPLY=1`-gated `network.apply`/`firewall.apply` dead-man rollback + typed staging guards) | `VERIFIED` (`v0.14.0` live; `v0.14.2` ready) |
| `backend-go/cmd/sparkve-cli/` | Go CLI (`ECO-01`) | Stdlib-only CLI (`29` commands / `28` excl. `version`, reusing `pkg/sparkveclient`, incl. `support-bundle`, `cluster promote`, `lock force-unlock` w/ remote POST) | `VERIFIED` |
| `backend-go/internal/api/` | Go REST/WS/SSE API | Gin `v1.13.0` (`gzip`/`cors`/`requestid`/`Recovery()`), RFC 9457 / RFC 6585, `POST /api/backups/swtpm/package`, `POST /api/cluster/locks/force-unlock`, `PriorityLimiter`, `9/9` `/api/ops/{domain}/*`, Dual-Plane SLA v2, `pg_sync.go` | `VERIFIED` |
| `backend-go/internal/db/` & `migrations/` | PostgreSQL Pool & DDL | `pgx/v5 v5.14.1` (`CVE-2026-41889` patched), `8` files (`0001`–`0004` + `*.down.sql`), partitioned `metric_rollups_{5m,1h,1d}`, `sla_*`, `resource_locks`, `tasks`, `webauthn_credentials` | `VERIFIED` |
| `deploy/observability/` | Monitoring & Alerts | `111` distinct `sparkve_*` metrics (`internal/metrics/prometheus.go`), `29` alert rules (`29/29` `runbook:` deep-links to `docs/manual/01`–`16-*.md`), `42` Grafana panels, `prometheus.yml` `v0.14.2` | `VERIFIED` (live firing drill pending) |
| `docs/manual/` & `docs/dev/` | Manual & PRR | `16` manual chapters + `README.md`, `PRR_SCORECARD_v0.14.{0,1}.md`, **`PRR_SCORECARD_v0.14.2.md`**, `ONCALL_ESCALATION_MATRIX.md`, `POSTMORTEM_TEMPLATE.md` | `VERIFIED` |
| `backend-go/internal/executil/` | Shared Exec Helper | Bounded shell-free command execution helper | `VERIFIED` |
| `backend-go/internal/hypervisor/` | Virtualization Driver | Pure-Go `go-libvirt` + `qemu-img`/RBD + `cloud-localds` provisioning | `VERIFIED` (live on `node1`–`node3`) |
| `backend-go/internal/agent/` | In-Process Node Agent | 26 cached Linux probes + sysfs HW + ZFS, Ceph/RBD, Corosync, etcd, peer federation | `PARTIAL` (BMC telemetry pending) |
| `backend-go/internal/db/` & `migrations/` | PostgreSQL Pool & DDL | `pgx/v5 v5.14.1` (`CVE-2026-41889` patched), `0001`–`0003` + `*.down.sql`, CRUD + full 9-table write-through + `MaxAuditIDSeq` (`v0.12.1`) | `VERIFIED` |
| `backend-go/internal/{captcha,vmimport,bootsplash,observability}/` | `v0.13.x` Engines | 8-char vector-`<path>` CSPRNG SVG CAPTCHA, VMDK/OVA/CT inspector (`os.OpenRoot`, anti-XXE, zip-slip safe), pure-Go `640×480` BMP SeaBIOS `fw_cfg` boot logo + SMBIOS, Deep Telemetry & SRE SLA Observatory | `VERIFIED` (`169` `.go`, `69` `*_test.go`, `46/46` `-race` `ok`) |
| `backend-go/internal/{console,fence,pki,totp,winprofile,lxc,smart,sdn,vma,chaos,upgrade,migrate,backup,drs,ha,reconcile,orchestrator,tenant,abac,oidc,saml,ldapauth,siem,tsdb,metrics,events,catalog,cloudinit,cluster,iommu,kvm,netapply,vmops}/` | Enterprise Engines | Core engines, probes, validators, XML/argv builders, PTY WS (`creack/pty v1.1.25`), RFC 6455 WS relay + `Origin` check, QGA dead-branch fix, Redfish `env:` allowlist, atomic `os.OpenRoot` CRL | `VERIFIED` / `PARTIAL` / `EXTERNAL` (see Matrix) |
| `src/` | React 19 UI | `46` `.ts`/`.tsx` in `src/` (`48` total, `29` components), Tailwind v4 + Font Awesome `7.3.1` (no Bootstrap / no jQuery), `@xterm/xterm 6.0.0`, vector-`<path>` SVG CAPTCHA (`AuthGate.tsx`), `ConfirmButton`, lazy `OverviewView`/`vendor-charts`, SRE Observatory (`ReportsView.tsx`) | `VERIFIED` |
| `server.ts` | Express 5 Harness | **Dev/preview only** (`ADR-008`, `2,358`L, `92` routes) | `VERIFIED` (HTTP tests in `src/server/server.test.ts`) |
| `docs/openapi.yaml` | API Contract | OpenAPI `3.1.0` (`version: "0.14.2"`, `138` unique paths / `163` HTTP ops, incl. `swtpm/package` and `locks/force-unlock`) | `VERIFIED` |
| `docs/SPARKVE_RFC_COMPLIANCE.md` | RFC Standards | RFC 9457 Problem Details, RFC 6585 `Retry-After`, RFC 6455, RFC 5424, RFC 4515 compliance map | `VERIFIED` |
| `docs/screenshots/` | UI Gallery | `30` fresh `v0.13.0` PNGs (`22` viewports / `175/175` full-tier / `265` checks, `0` errors; `LCP 452 ms`) | `VERIFIED` |
| `.github/workflows/` | Public CI/CD | Automatic `ci.yml` (dynamic `package.json` version + keyless Cosign `SHA256SUMS.txt.bundle`), `mega-linter.yml`, `codeql.yml`, plus `build-iso.yml`, `build-kernel.yml`, & draft-first `publish-iso-release.yml` (`v0.14.1-iso.1`) | `VERIFIED` (`0` open CodeQL alerts) |

## 2. Classification Key

- **A** — `VERIFIED` (implemented and verified in VM/CI/live lab)
- **B** — Implemented, deeper integration/automation pending (`PARTIAL`)
- **C** — Partial subsystem (`PARTIAL`)
- **E** — Engine/harness complete; final qualification requires external hardware/media/auditor (`EXTERNAL`)

## 3. Audit Matrix (`AUDIT-001` → `AUDIT-020`)

| ID | Area | Pre-Audit Class | Current Class (`v0.13.0`) | Current Verified State |
| --- | --- | --- | --- | --- |
| `AUDIT-001` | Repository structure | A | **A (`VERIFIED`)** | Clean tracked `origin/main`, `4` orphaned root `v6-*.png` deleted, `30` fresh `v0.13.0` PNGs verified |
| `AUDIT-002` | Implementation inventory | A | **A (`VERIFIED`)** | Shared `internal/executil`, `4` new `v0.13.0` packages (`captcha`, `vmimport`, `bootsplash`, `observability`), `sparkve-cli` (`25` commands reusing `pkg/sparkveclient`) |
| `AUDIT-003` | Frontend architecture | B | **A (`VERIFIED`)** | React `19.3.1`, strict TS `7.1.2`, Tailwind `4.3.5`, Font Awesome `7.3.1` (no Bootstrap / no jQuery), `@xterm/xterm 6.0.0`, SVG CAPTCHA, SRE Observatory |
| `AUDIT-004` | Go backend architecture | C | **A (`VERIFIED`)** | Single-binary `sparkved` wrapped with Gin `v1.13.0` (`gzip`/`cors`/`requestid`/`Recovery()`), RFC 9457 / RFC 6585, in-process `internal/agent/` |
| `AUDIT-005` | TypeScript API inventory | C | **A (`VERIFIED`)** | Dev/preview harness (`server.ts`, `2,358`L) covered by `src/server/server.test.ts` |
| `AUDIT-006` | API contract consistency | C | **A (`VERIFIED`)** | OpenAPI `3.1.0` (`docs/openapi.yaml`: `136` unique paths / `161` HTTP ops) + RFC 9457 Problem Details + RFC 6585 `Retry-After` + `503` fail-closed contract |
| `AUDIT-007` | QEMU/KVM implementation | E | **A (`VERIFIED`)** | Pure-Go `go-libvirt` + `qemu-img`/RBD + `cloud-localds` + pure-Go `640×480` BMP `SparkVE-HyperVisor` SeaBIOS `fw_cfg` boot logo + SMBIOS + `SPARKVE_DISABLE_VHOST_NET` (`CVE-2026-137688`) |
| `AUDIT-008` | VM lifecycle & console | H | **C (`PARTIAL`)** | Lifecycle + SuperAdmin PTY WS terminal (`creack/pty v1.1.25`) + QGA (dead-branch fix) + WS relay (`Origin` check); live QMP hotplug & linked clones pending |
| `AUDIT-009` | Storage & import | E | **C (`PARTIAL`)** | OpenZFS `2.4.5`, Ceph `18.2.7` RBD CRUD, `512 MiB` ISO upload, SMART/SAN probes, `internal/vmimport/` VMDK/OVA/CT inspector (`os.OpenRoot`); automated NFS/iSCSI/NVMe-oF mount lifecycle pending |
| `AUDIT-010` | Networking implementation | C | **C (`PARTIAL`)** | Anti-CRLF `interfaces`, dry-run diff, SDN preview, live `network/runtime` probe, IPAM/Firewall full-PUT; netlink/OVS/FRR EVPN apply + rollback pending |
| `AUDIT-011` | Cluster implementation | F | **C (`PARTIAL`)** | Corosync `3.1.9` (`3/3`), etcd `3.7.5` (`3/3`), peer federation, `PUT /api/cluster/desired-state/{id}`, advisory reconcile; QDevice host pending |
| `AUDIT-012` | HA & fencing | F | **E (`EXTERNAL`)** | HA state machine, N+1 admission, IPMI/watchdog/Redfish (`env:` allowlist + SSRF guard) complete; physical BMC drill required |
| `AUDIT-013` | Backup implementation | H | **C (`PARTIAL`)** | `SPKVBKP1` AES-256-GCM, GFS, RPO, durable schedules & live snapshots; dirty-bitmap/S3/bootable restore return `503` |
| `AUDIT-014` | Authentication, CAPTCHA & MFA | H | **A (`VERIFIED`)** | Custom 8-char CSPRNG SVG CAPTCHA (`internal/captcha/`), PBKDF2/scrypt + Bearer SHA-256 + replay-guarded TOTP store with rate limiting + atomic `os.OpenRoot` CRL |
| `AUDIT-015` | RBAC / ABAC | H | **A (`VERIFIED`)** | Server-side RBAC + `internal/abac/` deny-overrides-allow; SuperAdmin PTY ticket gate; `X-SparkVE-Role` removed |
| `AUDIT-016` | Telemetry & SRE | H | **A (`VERIFIED`)** | Real `/proc`, 26 cached probes, Prometheus `/api/metrics`, bounded TSDB, plus `v0.13.0` Deep Telemetry & SRE SLA Observatory (`internal/observability/`) |
| `AUDIT-017` | Database persistence | G | **A (`VERIFIED`)** | PG `17.12` + `pgx/v5 v5.14.1` + `0001`–`0003` + `*.down.sql` + full 9-table write-through + `MaxAuditIDSeq` fix (`v0.12.1`) |
| `AUDIT-018` | CI/CD | B | **A (`VERIFIED`)** | Automatic SHA-pinned `ci.yml`, `mega-linter.yml`, `codeql.yml` (`0` open CodeQL alerts) |
| `AUDIT-019` | Dependencies & vulns | A | **A (`VERIFIED`)** | `bun audit` `0` vuln (patched `vite ^8.4.6`, `react ^19.3.1`), `govulncheck`/`gosec` clean, `bun.lock` sole lockfile |
| `AUDIT-020` | Documentation accuracy | C | **A (`VERIFIED`)** | Reconciled to **`0.14.2`** with `docs/manual/` (`16` ch), `PRR_SCORECARD_v0.14.2.md`, `ONCALL_ESCALATION_MATRIX.md`, `POSTMORTEM_TEMPLATE.md`, and `docs/SPARKVE_RFC_COMPLIANCE.md` |
