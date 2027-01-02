# SparkVE — Atomic Engineering Task List

**Reference Date:** `2027-01-03` · **Version:** `0.15.1`
**Canonical Master Plan:** [`../SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`](../SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md) · **PRR Scorecard:** [`dev/PRR_SCORECARD_v0.15.1.md`](./dev/PRR_SCORECARD_v0.15.1.md) · **Actionable Checklist:** [`../TODO.md`](../TODO.md) · **RFC Compliance:** [`SPARKVE_RFC_COMPLIANCE.md`](./SPARKVE_RFC_COMPLIANCE.md)

**Status Legend:** `[x] VERIFIED` | `[~] PARTIAL` | `[E] EXTERNAL`

## Baseline & `v0.15.1` Session Summary (`SESSION-001` → `SESSION-027`)

| Task ID | Description | Files Affected | Status |
| --- | --- | --- | --- |
| `SESSION-001` | Fresh repository audit | `docs/SPARKVE_CURRENT_STATE_AUDIT.md` | `[x] VERIFIED` |
| `SESSION-002` | Tracked git branch & public CI setup | `origin/main`, `.github/workflows/` | `[x] VERIFIED` |
| `SESSION-003` | Feature gap matrix | `docs/SPARKVE_FEATURE_GAP_MATRIX.md` | `[x] VERIFIED` |
| `SESSION-004` | Remove dummy/random/simulated prod paths | `server.ts`, `src/components/*.tsx`, `backend-go/` | `[x] VERIFIED` |
| `SESSION-005` | Remove spoofable `X-SparkVE-Role` | `server.ts`, `src/App.tsx`, `backend-go/` | `[x] VERIFIED` |
| `SESSION-006` | Durable fail-closed state + full 9-table PG write-through + drop/error counters | `src/server/store.ts`, `backend-go/internal/api/pg_sync.go`, `migrations/0001–0003` | `[x] VERIFIED` |
| `SESSION-007` | ADRs & OpenAPI `3.1.0` (`136` unique paths / `161` HTTP ops) | `docs/SPARKVE_ENGINEERING_DECISIONS.md` (`ADR-001`–`ADR-011`), `docs/openapi.yaml` | `[x] VERIFIED` |
| `SESSION-008` | `HypervisorDriver` + pure-Go `go-libvirt` + provisioning | `backend-go/internal/hypervisor/{driver,libvirt,provision}.go` | `[x] VERIFIED` |
| `SESSION-009` | PostgreSQL migrations + rollbacks + CRUD repo | `backend-go/migrations/0001–0003*.sql`, `internal/db/{entities,stats}.go` | `[x] VERIFIED` |
| `SESSION-010` | In-process node agent (`internal/agent/` inside `sparkved`, not separate binary) | `backend-go/internal/agent/{discovery,hardware,cluster,peers,rbd,zfs}.go` | `[~] PARTIAL` (BMC telemetry pending) |
| `SESSION-011` | `sparkve-cli` (`25` commands reusing `pkg/sparkveclient`) | `backend-go/cmd/sparkve-cli/`, `backend-go/pkg/sparkveclient/` | `[x] VERIFIED` |
| `SESSION-012` | `ADR-007` desired-state API & advisory reconcile | `PUT /api/cluster/desired-state/{id}`, `GET /api/cluster/reconcile`, `internal/reconcile/` | `[x] VERIFIED` |
| `SESSION-013` | Real Linux telemetry, Deep SRE Observatory & UI gallery | `src/server/hostCollector.ts`, `internal/observability/`, `ReportsView.tsx`, `docs/screenshots/*.png` | `[x] VERIFIED` (`30` fresh `v0.13.0` PNGs) |
| `SESSION-014` | Shared `internal/executil`, QGA dead-branch fix, atomic `os.OpenRoot` CRL, Redfish `env:` allowlist | `internal/{executil,console,pki,fence}/` | `[x] VERIFIED` |
| `SESSION-015` | Auth, Bearer tokens, audit chain, WS `Origin` check, TOTP rate limit | `auth.ts`, `auth.go`, `handlers_v090.go`, `totp/` | `[x] VERIFIED` |
| `SESSION-016` | KVM VM lifecycle on `node1`–`node3` (resize/snapshot/delete + QGA/WS) | `backend-go/internal/hypervisor/`, `internal/console/` | `[~] PARTIAL` (live QMP hotplug & linked clones pending) |
| `SESSION-017` | Windows Guard + Domain XML + VirtIO-Win `0.1.302` + DiskSpd harness | `internal/winprofile/`, `internal/catalog/`, `deploy/benchmarks/` | `[E] EXTERNAL` (needs licensed Windows ISOs) |
| `SESSION-018` | ZFS/Ceph RBD CRUD + ISO upload + SMART/SAN/SDN probes | `internal/{agent,smart,sdn,netapply}/` | `[~] PARTIAL` (SAN mounts & netlink apply pending) |
| `SESSION-019` | Regression, a11y, CLI, CodeQL (`0` alerts) & automatic public CI | `*.test.ts`, `*_test.go`, `.github/workflows/` | `[x] VERIFIED` |
| `SESSION-020` | Reconcile docs & Section 34 matrix to `v0.13.0` | Root & `docs/*.md`, `SPARKVE_ENTERPRISE_HYPERVISOR.md` | `[x] VERIFIED` |
| `SESSION-021` | `v0.13.0`–`v0.13.2`: Vector `<path>` SVG CAPTCHA, VMDK/OVA/CT, boot splash, PTY WS (`-pgid` reap), `ws_relay` mutex/deadline, atomic PG migration/outbox `SKIP LOCKED`, Gin `v1.13.0` + RFC 9457/6585, Font Awesome `7.3.1`, AppArmor/TS/`server.ts` hardening, `ConfirmButton`, lazy `vendor-charts` | `internal/{captcha,vmimport,bootsplash,observability,console,db,api}/`, `deploy/apparmor/`, `server.ts`, `src/`, `vite.config.ts` | `[x] VERIFIED` (`169` `.go`, `46/46` `-race`, `LCP 380 ms`, `CLS 0.0055`) |
| `SESSION-022` | `v0.14.0` + `v0.14.0-kernel.1`: `sparkved-helper` (`SO_PEERCRED`), PG `0004`, Dual-Plane SLA v2, `9/9` `opsanalytics/*`, `SPKVBKP2`, live `node3 → node2 → node1` rollout, CI/MegaLinter/CodeQL green (`b297f70`), `30` `v0.14.0` screenshots, unified Debian 13/14 `7.3.11-sparkve-alsyundawy` + OpenZFS `2.4.5` + firmware + hybrid ISOs (`13` assets) | `backend-go/`, `src/`, `deploy/`, `.github/workflows/`, `docs/manual/`, `docs/screenshots/` | `[x] VERIFIED` (`v0.14.0` live) |
| `SESSION-023` | `v0.14.1` (`4668dee`) + `v0.14.1-iso.1`: PRR remediation, `29/29` alert `runbook:` deep-links, Nginx `512m` + IPv6 comment, `sparkve-failure-notify@.service` + `CPUQuota` + `OnFailure`, `build-deb.sh` examples, Debian `13`/`14` installer + Ansible, `verify-release.sh --require-signature`, `ci.yml` dynamic version + keyless Cosign `SHA256SUMS.txt.bundle`, `publish-iso-release.yml` (`15` assets), `4` mounted cluster ops tabs (`e6d3ec0`), `PRR_SCORECARD_v0.14.1.md` | `deploy/`, `.github/workflows/`, `src/`, `docs/dev/`, `docs/manual/` | `[x] VERIFIED` (released `4668dee` / `v0.14.1-iso.1`) |
| `SESSION-024` | `v0.14.2` Tracks 1–3: `POST /api/backups/swtpm/package`, `POST /api/cluster/locks/force-unlock` + live `sparkve-cli lock force-unlock`, pure-Go `vma.extract`, `SPARKVE_HELPER_ENABLE_APPLY=1`-gated `network.apply`/`firewall.apply` dead-man rollback + typed staging guards, `PriorityLimiter`, `x86-64-v2-AES` cluster CPU default, `ConfirmButton` (`12` views) + empty states + ARIA tablists (`10` components), `openapi.yaml` `0.14.2` (`138`/`163`), `PRR_SCORECARD_v0.14.2.md`, deploy/manual/living docs sync | `backend-go/`, `src/`, `deploy/`, `docs/`, root living docs | `[x] VERIFIED` |
| `SESSION-025` | `v0.14.3`: `6/6` live `sparkved-helper` executors (`18/18` RPCs/node), AppArmor **`enforce`** (`0` denials), custom `7.3.11-sparkve-alsyundawy` kernel (`build-kernel.yml` run `53262739565`, UEFI FB/DRM `1f26abf`, MBR/GPT/EFI `c0e0cd2`, Dell `Rx1x`+/HPE `Gen7`+ + `phanfw.bin` `8fb347e`/`252974c`, `MISS_MOD=0`), greenfield UEFI `256/512/512` 3-node rollout (`libvirtd.socket 0660`, `uidgid.d/sparkve`, `-net.ipv6.conf.*`, `auth_allow_insecure_global_id_reclaim=false`, Let's Encrypt TLS), `SPARKVE_CLUSTER_TOKEN` least-privilege `RoleAuditor` (`3fcdaf9`), clean repo (`8f24c14` / `v0.14.3-clean`), `.github/dependabot.yml` `bun` fix, `PRR_SCORECARD_v0.14.3.md` & full `v0.14.3` docs rebuild | `backend-go/`, `deploy/`, `.github/`, `docs/`, root living docs | `[x] VERIFIED` (live `3/3`; `6` `EXTERNAL_GATE` open) |
| `SESSION-026` | `v0.15.0`: `560×112` Go Mono Bold PNG CAPTCHA (`04f764a`, `18`-char disjoint, `120/min`, `10x/15m` lock), fresh-install default `admin@sparkve.local` / `sparkve-admin` (`98ac8f6`), zero-scroll 720p login + two-line `@alsyundawy` footer + two-step TOTP MFA, `42` `xterm.js` snippets, Serial/VNC/SPICE + `.vv` (`authToken`), official upstream APT repo scripts, ISO >1 GiB audit + `server-slim` profile (`0cf2e0d`), `291` `.go` / `120` tests, `87` `.ts`/`.tsx`, `PRR_SCORECARD_v0.15.0.md` | `backend-go/`, `src/`, `deploy/`, `.github/workflows/`, `docs/`, root living docs | `[x] VERIFIED` (live `3/3`; `6` `EXTERNAL_GATE` open) |
| `SESSION-027` | `v0.15.1`: deep-audit fixes across Tracks 1-3 (`mfaOpMu` + TOTP snapshot rollback, `250ms` `ErrBusy` semaphore, `WHERE NOT EXISTS` seed, `reserveAttempt`, two-pass `resolveSafeTarLink` + `gosec G305` clean, extended SSRF CIDRs, `AuthGate`/`RBAC`/`Instances`/`Terminal` WCAG + race fixes, `build-kernel.yml` `realtek_sha256` fail-closed + single-quote fix, `build-deb.sh` helper-first restart, `sparkve_auth_mfa`, `openapi.yaml` `143`/`168`, `PRR_SCORECARD_v0.15.1.md`, `30` refreshed `v0.15.1` PNGs, `0` issues across all VM linters) | `backend-go/`, `src/`, `server.ts`, `.github/`, `deploy/`, `docs/`, root `*.md` | `[~] PARTIAL` (VM + Playwright verified; CI & live rollout next) |

## Remaining Software & External Items (`v0.15.1` → `v1.0.0`)

- **IAM Federation (`IAM-01`–`04`):** Persistent OIDC/SAML/LDAP sessions, WebAuthn & Vault rotation — `[~] PARTIAL`
- **Live Migration & `migrate-rbd` (`MIG-01`–`02`):** Streaming libvirt migration execution (`503`) — `[~] PARTIAL`
- **Backup Runner & Restore (`BKP-01`–`03`):** QEMU dirty-bitmap backup, S3/NFS offload & bootable restore (`503`) — `[~] PARTIAL`
- **LXC Daemon Exec (`LXC-02`):** Start/stop/destroy orchestration (`ADR-005`) — `[~] PARTIAL`
- **Ecosystem & Upgrades (`ECO-02`/`04`, `UPD-01`):** Full Terraform Plugin Framework provider, orchestrator daemon runners & live rolling package apply/rollback — `[~] PARTIAL`
- **External Hardware / Media / Audits (`INS`, `WIN-03`/`04`, `HA-01`/`03`, `FI`, `HCL`, `GA-01`):** Physical bare-metal UEFI installer boot, licensed Windows ISOs, physical BMC fencing drills, power-loss fault injection, vendor HCL cert, and third-party pen-test — `[E] EXTERNAL`
