# SparkVE-HyperVisor `v0.14.1` — Google SRE Production Readiness Review (PRR) Scorecard

- **Release Target:** `v0.14.1` *(supersedes static pre-rollout snapshot [`PRR_SCORECARD_v0.14.0.md`](PRR_SCORECARD_v0.14.0.md), preserved untouched for history)*
- **Live Cluster Baseline:** `node3 → node2 → node1` rolled out to `v0.14.0` on `2027-01-02`; CI/MegaLinter/CodeQL green @ `b297f70`; `30` fresh `v0.14.0` screenshots captured
- **Companion Kernel/ISO Release:** [`v0.14.0-kernel.1`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.0-kernel.1) (`13` SHA-256 verified Debian 13/14 `7.3.11-sparkve-alsyundawy` + OpenZFS `2.4.5` `.deb`/`.tar.xz` assets; `build-iso.yml` run `53220730988`, `6/6` jobs green)
- **Audit Date:** `2027-01-02`
- **Verified Disk Snapshot:** `286` `.go` files (`116` `*_test.go`, `70` Go package dirs), `29` `sparkve-cli` commands (`28` excl. `version`), `8` PostgreSQL migration files (`0001`–`0004` + `*.down.sql`), `111` distinct `sparkve_*` metrics, `29` Prometheus alert rules (`29/29` with `runbook:` deep-links), `42` Grafana dashboard panels, `16` operator manual chapters (`docs/manual/01`–`16-*.md`)

## 1. Methodology & Honesty Policy

No control is marked `PASS` without repository or empirical live evidence. Items requiring live drills on `node1`–`node3` (or target standalone hosts) remain `PENDING_LIVE_ROLLOUT`, minor unfinished code items stay explicitly flagged, and the `6` `G.3` hardware/vendor/third-party gates remain `EXTERNAL_GATE`. No credentials, tokens, private keys, public IPs, or SSH ports appear in this file.

See companion governance docs: [`ONCALL_ESCALATION_MATRIX.md`](ONCALL_ESCALATION_MATRIX.md) (`G.5 #10.1`) and [`POSTMORTEM_TEMPLATE.md`](POSTMORTEM_TEMPLATE.md) (`G.5 #12.2`).

## 2. Summary of `PRR_SCORECARD_v0.14.0.md` Gaps Closed in `v0.14.0`–`v0.14.1`

| Former Gap (`v0.14.0` §7) | Current Status (`v0.14.1`) | Evidence on Disk |
| --- | --- | --- |
| #1 `db.VerifySchemaVersion` at boot (`G.5 #7.1`) | **CLOSED (Code)** | Called at startup in [`backend-go/cmd/sparkved/main.go`](../../backend-go/cmd/sparkved/main.go) (`0004_enterprise_iam_and_tasks`). Live `v0.14.0 -> v0.14.1` upgrade drill still pending. |
| #2 `sparkve-cli lock force-unlock` (`G.5 #9.2`, `G.4 #10`) | **CLOSED (Code)** | Implemented in [`backend-go/cmd/sparkve-cli/lock_unlock.go`](../../backend-go/cmd/sparkve-cli/lock_unlock.go) (`29` CLI commands total / `28` excl. `version`). |
| #3 `sparkved-helper` in `ci.yml` + signature check (`G.5 #1.3`, `#8.3`) | **PARTIALLY CLOSED** | `ci.yml` builds/bundles `sparkved-helper` and reads version dynamically from `package.json`; [`deploy/packaging/verify-release.sh`](../../deploy/packaging/verify-release.sh) adds `--require-signature`. **Open:** automated `cosign`/GPG bundle emission inside `ci.yml` and offline KEK escrow drill. |
| #4 ICMPv4/IPv6 PMTUD rules + firewall rollback timer (`G.4 #7`, `G.5 #7.3`) | **PARTIALLY CLOSED** | `backend-go/internal/firewall/nftables.go` emits IPv6 `packet-too-big` PMTUD rules. **Open:** verify IPv4 `fragmentation-needed` + add firewall dead-man rollback timer and live `MTU 9000` test. |
| #5 `swtpm` NVRAM backup + host-config backup (`G.6 #5`, `#6`) | **CLOSED (Code/Templates)** | [`backend-go/internal/backup/swtpm.go`](../../backend-go/internal/backup/swtpm.go) + [`deploy/backup/sparkve-host-config-backup.sh`](../../deploy/backup/sparkve-host-config-backup.sh) (`.service`/`.timer`). Live off-host execution drill pending. |
| #6 `3d+6h` ticket alert + OOM drop-ins (`G.5 #3.2`, `G.4 #4`) | **PARTIALLY CLOSED** | `SparkVESLABurnRateTicket` in [`deploy/observability/sparkve-alerts.yml`](../../deploy/observability/sparkve-alerts.yml) (`29` rules) and `deploy/systemd/{libvirtd-oom.conf,postgresql-oom.conf}` exist. **Open:** priority load-shedding for `health`/`fence`/`drain` and `x86-64-v2-AES` cluster CPU default. |
| #7 `sdnotify` helper, `CPUQuota`, `OnFailure`, installer (`G.1`, `G.5 #4.3`) | **CLOSED (Code/Templates)** | `internal/sdnotify` wired in `cmd/sparkved-helper/main.go`; `CPUQuota=200%`/`100%` and `OnFailure=sparkve-failure-notify@%n.service` wired; `sparkve-failure-notify@.service` packaged in `build-deb.sh` alongside disabled backup/OOM examples; `install-sparkve-debian13.sh` & `playbook.yml` support Debian `13`/`14`, optional `--helper`, OOM drop-ins, and staged disabled backup timers. |
| #8 Hardcoded `"clusterName":"standalone-local"` (`G.1`) | **OPEN** | Still present at `backend-go/internal/api/router.go:384` (and `router_test.go:431`). |
| #9 Alert `runbook:` deep-links, on-call/postmortem docs (`G.5 #9.1`, `#10.1`, `#12.2`) | **CLOSED (Docs/Config)** | **29/29** rules in `sparkve-alerts.yml` now include verified `runbook:` links to `docs/manual/01`–`16-*.md`; [`ONCALL_ESCALATION_MATRIX.md`](ONCALL_ESCALATION_MATRIX.md) and [`POSTMORTEM_TEMPLATE.md`](POSTMORTEM_TEMPLATE.md) committed. **Open:** coordinator sync of `README.md`, `README.id.md`, `DOCNOTE.md`, `CHANGELOG.md`, and screenshot recapture after Track 1–3 merge. |
| #10 Firmware/ISO supply-chain hardening & smoke checks (`build-{iso,kernel}.yml`) | **CLOSED (CI)** | `build-iso.yml` verifies `linux-firmware-*.tar.xz` against `sha256sums.asc` and fails loudly on empty QEMU BIOS/UEFI smoke logs; `build-kernel.yml` checks OpenZFS GitHub Release `.digest` / `.sha256` when published. |

## 3. Remaining Open Controls by Category

| Category | Status | Open Items Requiring Closure Before Full Production Sign-Off |
| --- | --- | --- |
| **Minor Repo Gaps** | `OPEN` | Replace `"clusterName":"standalone-local"` (`router.go:384`), add priority load-shedding (`health`/`fence`/`drain`), firewall dead-man rollback timer, `x86-64-v2-AES` cluster CPU default, `cosign` bundle step in `ci.yml`, and coordinator refresh of `README*`/`DOCNOTE`/`CHANGELOG`/screenshots. |
| **Live Verification Drills (`node1`–`node3` / Standalone)** | `PENDING_LIVE_ROLLOUT` | Live `v0.14.0 -> v0.14.1` rolling upgrade, `aa-enforce` switch (`sparkved` + `sparkved-helper`), `kill -9 sparkved` data-plane isolation proof, PG switchover + PITR WAL archiving, off-host DR rebuild with measured RTO/RPO, `pprof` `>= 150%` soak report, `UPS`/`NUT` `fsd` drill, degraded 1-disk boot drill, `MTU 9000` PMTUD test, `etcd` mTLS + staggered defrag, `corosync-qnetd` witness test, Nginx `512m` + Alertmanager live firing test. |
| **`G.3` Enterprise GA Gates (`6` total)** | `EXTERNAL_GATE` | (1) Third-party penetration test; (2) Bare-metal UEFI/RAID/HBA + HCL certification; (3) Physical BMC/IPMI/Redfish fencing drill; (4) Physical power-loss fault injection; (5) Licensed Microsoft Windows ISOs + live `DiskSpd` scores; (6) Ceph staged upgrade off EOL `Reef 18.2.7` (`18.2 -> 20.2 -> 21.2`). |

## 4. Final Readiness Verdict (`v0.14.1`)

| Deployment Tier | Verdict | Rationale |
| --- | --- | --- |
| **`(A)` Standalone (1 Node)** — internal / SMB | **CONDITIONAL GO (Pending Live Drills)** | Code/packaging/manual/alert/backup foundations are significantly stronger than `v0.14.0` baseline (`29/29` runbook alerts, `VerifySchemaVersion`, `host-config` + `swtpm` backups, `sparkve-failure-notify@.service`, `512m` Nginx cap). Final sign-off still requires live standalone `aa-enforce`, `UPS`/NUT, degraded boot, off-host DR rebuild, and upgrade drills. |
| **`(B)` 2-Node + Arbiter** — internal / SMB | **CONDITIONAL GO (Pending Witness & Drills)** | Requires physical external `corosync-qnetd` witness (`two_node: 0`, `ffsplit`, 3rd non-PG `etcd` voter), `libvirt-guests` masked, live `etcd` mTLS switch, and failover drills. |
| **`(C)` 3+ Node Cluster HA** — internal / SMB | **CONDITIONAL GO (Pending Live `v0.14.1` Rollout & Drills)** | `v0.14.0` is live on `node1`–`node3`; sign-off requires closing minor repo gaps, running VM lint/race + `v0.14.1` rolling update, `kill -9`/Patroni/MTU/soak chaos proofs, and measured DR RTO/RPO. |
| **`v1.0.0` Enterprise / Regulated GA** | **NO-GO (`6` `EXTERNAL_GATE` open)** | Cannot advance to regulated/enterprise GA until all `6` `G.3` external gates pass independently. |
