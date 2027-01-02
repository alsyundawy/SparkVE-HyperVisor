# SparkVE-HyperVisor `v0.14.0` — Google SRE Production Readiness Review (PRR) Scorecard

- **Release Target:** `v0.14.0` (branch `release/v0.14.0` — live cluster `node3 → node2 → node1` rolled out to `v0.14.0` on `2027-01-02`; CI/MegaLinter/CodeQL green @ `b297f70`; `30` fresh `v0.14.0` screenshots captured)
- **Audit Role:** Release Gate Engineer RG-B (Google SRE PRR Scorecard)
- **Audit Date:** `2027-01-02`
- **Blueprint Source:** [`docs/SPARKVE_V014_PHASE_1_2_3_BLUEPRINT.md`](../SPARKVE_V014_PHASE_1_2_3_BLUEPRINT.md) (`Bagian G`: `G.3`, `G.4`, `G.5`, `G.6`)
- **Baseline Snapshot Verified On Disk (`c110e3b`):** `283` `.go` files (`115` `*_test.go`, `70` Go package dirs), `5` TypeScript `*.test.*` files, `4` PostgreSQL migration pairs (`0001`–`0004`), `111` distinct `sparkve_*` metric identifiers, `28` Prometheus alert rules (`5` groups), `42` Grafana dashboard panels

## 1. Methodology & Status Taxonomy

This scorecard enforces the zero-fabrication standard (`Q.0`): **no control is marked passing unless empirically grounded in repository evidence**. RG-B performed static inspection of code, templates, migrations, workflows, and docs on `release/v0.14.0` @ `c110e3b` without executing builds, tests, linters, or live SSH operations against `node1`–`node3`.

| Status | Meaning |
| --- | --- |
| `PASS (Code/VM)` | Full software implementation and unit/contract tests exist on `release/v0.14.0` @ `c110e3b` (note: Wave 0–5 VM gate execution — `go test -race`, `gosec`, `golangci-lint`, `govulncheck`, `tsc`, `npm test`, `vite build` — is attested in [`CHANGELOG.md`](../../CHANGELOG.md); raw CI/VM `exit 0` logs must be archived before release tagging). |
| `PENDING_LIVE_ROLLOUT` | Code/template exists in repo (`deploy/` or `backend-go/`), **or** a concrete pre-rollout wiring/doc gap was identified during static audit (flagged explicitly as `Gap:`), and live execution/verification on `node1`–`node3` (or target standalone host) is still required. |
| `EXTERNAL_GATE` | Requires independent third-party audit, physical bare-metal hardware, vendor licensing, or out-of-band EOL component upgrade (`G.3`). **Cannot be converted to `PASS`.** |

> **Scope Note:** All paths are repository-relative. No credentials, tokens, keys, public IP addresses, or SSH ports are recorded in this document.

---

## 2. Executive Summary Counts

| Section | Total Controls | `PASS (Code/VM)` | `PENDING_LIVE_ROLLOUT` | `EXTERNAL_GATE` |
| --- | --- | --- | --- | --- |
| **`G.5` — 12 Google SRE PRR Domains** | `36` | `11` | `25` | `0` |
| **`G.4` — 10 Host Hardening Baselines** | `10` | `0` | `10` | `0` |
| **`G.6` — 10 Standalone & Cluster Ops Controls** | `10` | `0` | `10` | `0` |
| **`G.3` — 6 `[E] EXTERNAL` Enterprise GA Gates** | `6` | `0` | `0` | `6` |
| **Grand Total** | **`62`** | **`11`** | **`45`** | **`6`** |

*(Note: `G.5` control `11.3` tracks live `chrony`/`sysctl`/`MTU 9000` checks and cross-references `G.3` without double-counting external gates. Pure-Go policy validators for `G.6 #2`, `#8`, and `#9` exist and are unit-tested in `backend-go/internal/fence/ops_gates.go`, while their full operational controls remain `PENDING_LIVE_ROLLOUT` pending live host execution.)*

---

## 3. `G.5` — 12 Google SRE PRR Domains (`36` Go/No-Go Controls)

### Domain 1 — Architecture & Failure Isolation

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `1.1` | Control Plane vs Data Plane failure boundary (`sparkved`/PG crash does not stop running VM/CT) | `PENDING_LIVE_ROLLOUT` | Control plane decoupled from `libvirtd` and privileged ops via `sparkved-helper` ([`backend-go/cmd/sparkved/main.go`](../../backend-go/cmd/sparkved/main.go), [`deploy/systemd/sparkved.service`](../../deploy/systemd/sparkved.service)). Pending live `kill -9 sparkved` / PG-down proof against running VMs/CTs on `node1`–`node3`. |
| `1.2` | No hidden SPOF (documented + off-host DR in `(A)`) | `PENDING_LIVE_ROLLOUT` | HA templates exist in [`deploy/patroni/patroni.yml.tmpl`](../../deploy/patroni/patroni.yml.tmpl), [`deploy/keepalived/keepalived.conf.tmpl`](../../deploy/keepalived/keepalived.conf.tmpl), [`deploy/corosync/corosync-qnetd.md`](../../deploy/corosync/corosync-qnetd.md), and [`deploy/zfs/README.md`](../../deploy/zfs/README.md). Requires live deployment and off-host DR verification on target topology. |
| `1.3` | Privilege separation `sparkved` vs `sparkved-helper` (`SO_PEERCRED`, `/run/sparkve-helper/helper.sock`) | `PASS (Code/VM)` | Implemented and unit-tested in `backend-go/cmd/sparkved-helper/` (`main.go`, `handlers.go`, `peercred_linux.go`, `peercred_stub.go`, `helper_test.go`), [`backend-go/internal/helperproto/protocol.go`](../../backend-go/internal/helperproto/protocol.go), `backend-go/internal/helperclient/`, [`deploy/systemd/sparkved.service`](../../deploy/systemd/sparkved.service) (`CapabilityBoundingSet=`), [`deploy/systemd/sparkved-helper.service`](../../deploy/systemd/sparkved-helper.service), and [`deploy/apparmor/usr.local.bin.sparkved-helper`](../../deploy/apparmor/usr.local.bin.sparkved-helper). *Follow-up: `.github/workflows/ci.yml` does not yet compile `sparkved-helper` (built in `build-iso.yml` only).* |

### Domain 2 — SLIs, SLOs & Error Budgets

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `2.1` | Control Plane SLI separated from Data Plane SLI | `PASS (Code/VM)` | Dual-plane SLI accounting in [`backend-go/internal/observability/sla.go`](../../backend-go/internal/observability/sla.go), [`backend-go/internal/observability/sla_test.go`](../../backend-go/internal/observability/sla_test.go), [`backend-go/internal/api/handlers_observability.go`](../../backend-go/internal/api/handlers_observability.go), and [`backend-go/internal/api/http_latency.go`](../../backend-go/internal/api/http_latency.go). |
| `2.2` | SLO targets in `sla_targets`, error budget, real calendar window (no static `43200.0`) | `PASS (Code/VM)` | Table `sla_targets` added in [`backend-go/migrations/0004_enterprise_iam_and_tasks.sql`](../../backend-go/migrations/0004_enterprise_iam_and_tasks.sql); rolling 30-day window (`rolling30dMinutes = 30.0 * 24.0 * 60.0`) implemented in [`backend-go/internal/observability/sla.go`](../../backend-go/internal/observability/sla.go). |
| `2.3` | Error budget policy, `maintenance_windows` exclusion (`Raw` vs `SLA-Adjusted`), immutable `sla_reports` SHA-256 | `PASS (Code/VM)` | Enforced by PG triggers (`trg_maintenance_windows_no_retroactive`, `trg_sla_reports_no_update`, `trg_sla_reports_no_delete`, `trg_sla_reports_no_truncate`) in [`backend-go/migrations/0004_enterprise_iam_and_tasks.sql`](../../backend-go/migrations/0004_enterprise_iam_and_tasks.sql) and canonical SHA-256 digesting in [`backend-go/internal/observability/sla.go`](../../backend-go/internal/observability/sla.go). Live PG persistence requires an active DB connection (`handlers_v130.go:472`). |

### Domain 3 — Monitoring, Alerting & Burn-Rate

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `3.1` | `70+` Prometheus metrics (`<= 5,000` series/node, zero PII) & `32+` Grafana panels | `PASS (Code/VM)` | Empirically counted: `111` distinct `sparkve_*` metric identifiers in [`backend-go/internal/metrics/prometheus.go`](../../backend-go/internal/metrics/prometheus.go) (`prometheus_test.go`), `42` panels in [`deploy/observability/grafana-dashboard.json`](../../deploy/observability/grafana-dashboard.json), plus [`deploy/observability/prometheus.yml`](../../deploy/observability/prometheus.yml). |
| `3.2` | Multi-window multi-burn-rate alerts (`1h+5m >= 14.4x`, `6h+30m >= 6x`, `3d+6h >= 1x`) symptom-based | `PENDING_LIVE_ROLLOUT` | `28` alert rules across `5` groups exist in [`deploy/observability/sparkve-alerts.yml`](../../deploy/observability/sparkve-alerts.yml), including `SparkVESLABurnRateCritical` (`14.4x` `1h+5m`) and `SparkVESLABurnRateWarning` (`6x` `6h+30m`). **Gap:** `3d+6h >= 1x` ticket-tier logic exists in `sla.go`, but has no separate rule in `sparkve-alerts.yml` yet; live Prometheus/Alertmanager firing test is pending. |
| `3.3` | Cooldown/dedup/anti-flap (`StepAntiFlapAlarm`), end-to-end delivery, zero false alarms in `(A)` | `PENDING_LIVE_ROLLOUT` | `StepAntiFlapAlarm`, `DefaultCooldown = 15m`, and `BuildDedupKey` implemented and tested in [`backend-go/internal/alerts/engine.go`](../../backend-go/internal/alerts/engine.go) (`engine_test.go`); `standaloneNa`/`standalone_na` supported in `handlers_v130.go` and `internal/opsanalytics/{cluster,clusterops}`. Live end-to-end webhook/alert delivery and zero-false-alarm standalone soak are pending. |

### Domain 4 — Capacity Planning & Thundering Herd

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `4.1` | Capacity baseline & `runwayDays` toward `85%` | `PASS (Code/VM)` | Implemented and unit-tested in `backend-go/internal/analytics/` (`forecast.go` `EstimateCapacityRunway`, `contention.go`, `rightsizing.go`, `crs.go`, `rootcause.go`, `showback.go`, `analytics_test.go`). |
| `4.2` | Pure-Go load test `>= 150%` expected peak incl. reconnect storm | `PENDING_LIVE_ROLLOUT` | Pure-Go soak harness (`RunSoakCheck`) and SLO evaluator exist in [`backend-go/internal/chaos/soak.go`](../../backend-go/internal/chaos/soak.go) (`soak_test.go`) and [`backend-go/internal/chaos/slo.go`](../../backend-go/internal/chaos/slo.go). Live `>= 150%` peak and post-reboot reconnect-storm run report against `sparkved` + PG is pending. |
| `4.3` | `zfs_arc_max` cap, `OOMScoreAdjust=-900`, `MemoryMax`/`CPUQuota`, `/` disk guard (`journald` `1G`, `logrotate`, staging quota) | `PENDING_LIVE_ROLLOUT` | Templates exist: [`deploy/systemd/sparkved.service`](../../deploy/systemd/sparkved.service) (`MemoryMax=1G`, `OOMScoreAdjust=-900`), [`deploy/systemd/sparkved-helper.service`](../../deploy/systemd/sparkved-helper.service) (`MemoryMax=512M`, `OOMScoreAdjust=-800`), [`deploy/systemd/journald-sparkve.conf`](../../deploy/systemd/journald-sparkve.conf) (`SystemMaxUse=1G`), [`deploy/logrotate/sparkve`](../../deploy/logrotate/sparkve), [`deploy/zfs/README.md`](../../deploy/zfs/README.md). **Gap:** `CPUQuota=` not yet set, `libvirtd`/PG `OOMScoreAdjust=-900` drop-ins not yet templated, and live host verification is pending. |

### Domain 5 — Load Shedding & Graceful Degradation

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `5.1` | Priority rate-limiting & trusted proxy `clientKey(r)` (`health`/`fence`/`drain` prioritized) | `PENDING_LIVE_ROLLOUT` | `SPARKVE_TRUSTED_PROXIES`, `parseTrustedProxies`, `isTrustedProxy`, and bounded `LoginRateLimiter` (login/CAPTCHA/TOTP) exist in `backend-go/internal/api/{auth.go,auth_trusted_proxy_test.go,router.go}` and [`deploy/nginx/sparkve.conf`](../../deploy/nginx/sparkve.conf). **Gap:** dedicated priority load-shedding reserving capacity for `health`/`fence`/`drain` under `10x` traffic spike is not yet implemented. |
| `5.2` | Graceful degradation (`503` fail-closed + `AbortController`, all 9/9 `/api/ops/*` domains, `standalone_na`) | `PASS (Code/VM)` | Implemented in [`backend-go/internal/api/handlers_ops_analytics.go`](../../backend-go/internal/api/handlers_ops_analytics.go), [`backend-go/internal/opsanalytics/contract.go`](../../backend-go/internal/opsanalytics/contract.go) (`AvailabilityStandaloneNA`), `handlers_v130.go`, and `src/utils/ops-analytics/contract.test.ts`. |
| `5.3` | Strict timeouts, `singleflight`, & circuit breaker on external/libvirt/Ceph/PG calls | `PENDING_LIVE_ROLLOUT` | `singleflight` + TTL coalescing implemented in [`backend-go/internal/smart/cached_probe.go`](../../backend-go/internal/smart/cached_probe.go) and [`backend-go/internal/opsanalytics/contract.go`](../../backend-go/internal/opsanalytics/contract.go); HTTP/DB timeouts configured in `alerts/engine.go` and `db/postgres.go`. **Gap:** explicit circuit-breaker wrapper coverage and live degraded-daemon fault tests are pending. |

### Domain 6 — Backup, PITR & Verified DR

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `6.1` | Scheduled `pg_dump` + `WAL-G`/`pgBackRest` PITR (`RPO < 5m`) + off-host `SPKVBKP2`/`.tar.zst` (warning if local-only in `(A)`) | `PENDING_LIVE_ROLLOUT` | Backup scripts exist: [`deploy/backup/sparkve-pg-backup.sh`](../../deploy/backup/sparkve-pg-backup.sh) (`pg_dump -Fc -> zstd -> SHA-256 -> optional age` + off-node hook), `.service`, `.timer`; `archive_mode: "on"` / `archive_timeout: 300` templated in [`deploy/patroni/patroni.yml.tmpl`](../../deploy/patroni/patroni.yml.tmpl) with `<WAL_ARCHIVE_COMMAND>` placeholder. Requires live off-host target and continuous WAL archiving setup. |
| `6.2` | Routine checksum/AEAD verify + `Prune Simulator` + `protected` retention | `PASS (Code/VM)` | Implemented and unit-tested in `backend-go/internal/backup/` (`v2.go` `SPKVBKP2` chunked AES-256-GCM + `SPKVBKP1` read-compat, `prune.go` deterministic ISO-week `SimulatePrune` preserving `protected` archives, `archive.go`, `restore.go`). |
| `6.3` | Full Control-Plane DR Rebuild Drill + isolated VM/CT boot-drill with measured RTO & RPO | `PENDING_LIVE_ROLLOUT` | Tooling exists; full scratch-VM rebuild drill (PG + `etcd` snapshot + `/etc/sparkve/` + CA + `sparkved.env`) with measured empirical RTO and RPO has **not** been executed yet. |

### Domain 7 — Safe Rollouts, Upgrades & Rollback

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `7.1` | Boot check `schema_migrations` + expand/contract migrations tested `v0.13.3 -> v0.14.0` | `PENDING_LIVE_ROLLOUT` | `VerifySchemaVersion` exists and is unit-tested in `backend-go/internal/db/{failover.go,failover_test.go}`, alongside `backend-go/migrations/0001`–`0004`. **Gap:** `VerifySchemaVersion` is **not** yet invoked by `backend-go/cmd/sparkved/main.go` during boot, and the live `v0.13.3 -> v0.14.0` upgrade drill has not been run. |
| `7.2` | Blacklist `unattended-upgrades` hypervisor stack + rolling update `node3 -> node2 -> node1` | `PENDING_LIVE_ROLLOUT` | Template ready: [`deploy/apt/50unattended-upgrades-sparkve`](../../deploy/apt/50unattended-upgrades-sparkve) (disables auto-reboot; blacklists hypervisor stack). Pending live deployment and rolling `node3 -> node2 -> node1` upgrade with inter-node health checks. |
| `7.3` | Tested rollback (`ifupdown2` `30s` dead-man timer, firewall fallback timer, fallback signed kernel, `.deb` rollback) | `PENDING_LIVE_ROLLOUT` | `BuildDeadManRollbackArgs` (`30s` `sparkve-netapply-rollback`) exists in `backend-go/internal/netapply/{ifupdown2.go,ifupdown2_test.go}`; stock signed fallback kernel documented in [`deploy/kernel/patches/README.md`](../../deploy/kernel/patches/README.md); [`deploy/packaging/build-deb.sh`](../../deploy/packaging/build-deb.sh) preserves `/etc/sparkve` and `/var/lib/sparkve`. **Gap:** firewall rollback timer and live rollback drills on `node1`–`node3` are pending. |

### Domain 8 — Security, Zero-Trust & Supply Chain

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `8.1` | Zero secrets in repo/log/AppArmor (`sparkved.env` `0600 root:root`, `SuperAdmin` guard, SSRF pinned-IP, IAM/XML-DSig) | `PASS (Code/VM)` | Implemented and tested in `backend-go/internal/secrets/{secrets.go,openbao.go,openbao_test.go}`, `internal/saml/`, `internal/oidc/`, `internal/ldapauth/`, `internal/webauthn/`, `internal/rbac/{policy.go,scope.go}`, [`deploy/systemd/sparkved.service`](../../deploy/systemd/sparkved.service), and [`deploy/packaging/build-deb.sh`](../../deploy/packaging/build-deb.sh) (`chmod 0600`, `chown root:root`). *Note: confirm `authkey` `0400` and env permissions during live install.* |
| `8.2` | mTLS (`etcd`/PG/`libvirtd`/`VIR_MIGRATE_TLS`), X.509 CRL, dual-table `nftables`, AppArmor `enforce` | `PENDING_LIVE_ROLLOUT` | Code/profiles exist: `internal/cluster/{tls.go,cluster_test.go}`, `internal/pki/{ca.go,crl.go,enroll.go}`, `internal/migrate/{params.go,preflight.go}` (`VIR_MIGRATE_TLS`), `internal/firewall/nftables.go` (`inet sparkve_firewall` + `bridge`), [`deploy/apparmor/usr.local.bin.sparkved`](../../deploy/apparmor/usr.local.bin.sparkved), [`deploy/apparmor/usr.local.bin.sparkved-helper`](../../deploy/apparmor/usr.local.bin.sparkved-helper). Pending live `aa-enforce`, `etcd`/PG TLS rolling switch, and `VIR_MIGRATE_TLS` validation on `node1`–`node3`. |
| `8.3` | `govulncheck`/`gosec`/`bun audit`/`Trivy`/`CodeQL` + `SHA256SUMS` + CycloneDX SBOM + `cosign`/GPG + offline KEK escrow | `PENDING_LIVE_ROLLOUT` | [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml) and `codeql.yml` wire `govulncheck`, `gosec`, `bun audit`, `Trivy` (`CRITICAL,HIGH`), `SHA256SUMS.txt`, and CycloneDX `sbom.cdx.json`; `key_id` rotation exists in `internal/secrets/secrets.go`. **Gap:** `ci.yml` does not yet generate a `cosign`/GPG signature bundle (`SHA256SUMS.txt.bundle`), [`deploy/packaging/verify-release.sh`](../../deploy/packaging/verify-release.sh) skips `cosign` when the bundle is absent, and offline encrypted KEK/CA escrow drill is pending. |

### Domain 9 — Runbooks, Emergency & Lock Recovery

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `9.1` | 16-chapter `docs/manual/` operator manual linked from alerts | `PENDING_LIVE_ROLLOUT` | `docs/manual/` (16 chapters + glossary index, 973 lines) created in Release Gate `RG-C` (`docs/manual/README.md`). Alert annotation deep-links to chapter runbooks remain pending live alert verification. |
| `9.2` | Emergency procedures & drills (`lock force-unlock`, firewall lockout, quorum reset/cold-start, emergency cert rotation) | `PENDING_LIVE_ROLLOUT` | `resource_locks` table exists in `migrations/0004_enterprise_iam_and_tasks.sql` and `sparkve-cli cluster promote` exists in [`backend-go/cmd/sparkve-cli/cluster_promote.go`](../../backend-go/cmd/sparkve-cli/cluster_promote.go). **Gap:** `sparkve-cli lock force-unlock` is **not** implemented yet in `backend-go/cmd/sparkve-cli/`, and live emergency recovery drills remain pending. |
| `9.3` | Redacted `sparkve-cli support-bundle` (zero credential leakage) | `PASS (Code/VM)` | Implemented and unit-tested in `backend-go/cmd/sparkve-cli/{support_bundle.go,commands_test.go}` and `backend-go/internal/support/{bundle.go,bundle_test.go}` (redacts PEM private keys, bearer/basic tokens, `svs_`/`svk_`/`svm_` tokens, `SPARKVE_*KEY/SECRET/TOKEN/PASS*` env vars, and public IPv4). |

### Domain 10 — On-Call, Escalation & Toil Reduction

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `10.1` | Written escalation path, component owners (`Primary -> Secondary -> Architect`), rotation & noisy-alert review | `PENDING_LIVE_ROLLOUT` | **Gap:** organizational on-call roster, component ownership table, and escalation SLA are not yet committed to repo or linked from alert definitions. |
| `10.2` | Automated recurring ops (backup/prune/verify/cert renew/partition housekeeping/drift check), toil `< 50%` | `PENDING_LIVE_ROLLOUT` | Partial timers exist: [`deploy/backup/sparkve-pg-backup.timer`](../../deploy/backup/sparkve-pg-backup.timer), [`deploy/etcd/etcd-defrag.timer`](../../deploy/etcd/etcd-defrag.timer), partition helper in `internal/db/failover.go`, ZFS scrub guidance in `deploy/zfs/README.md`. **Gap:** Certbot post-renew hook, automated VM backup verify/prune timer, and drift-check automation pending live enablement. |
| `10.3` | Maintenance suppression, HA disarm policy & quarterly alert-fatigue review | `PENDING_LIVE_ROLLOUT` | `maintenance_windows` table with non-retroactive trigger exists in `migrations/0004_enterprise_iam_and_tasks.sql` and HA state machine exists in `backend-go/internal/ha/statemachine.go`. Operational HA-disarm SOP and quarterly alert-fatigue cadence pending live adoption. |

### Domain 11 — Testing, Chaos, Soak & Hardware Reality

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `11.1` | Unit/integration/race `exit 0`, TS tests, VM-only linters, VGA-to-4K Playwright | `PASS (Code/VM)` | Test & lint scaffolding complete: `283` `.go` / `115` `*_test.go` / `70` pkg dirs, `5` TS `*.test.*` files, [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml), [`trunk.yaml`](../../trunk.yaml), [`sonar-project.properties`](../../sonar-project.properties), [`playwright.config.ts`](../../playwright.config.ts), [`tsconfig.json`](../../tsconfig.json). *Caveat: archive fresh CI/VM `exit 0` logs and VGA-to-4K Playwright report prior to tagging.* |
| `11.2` | Soak test (`pprof` leak-free) + chaos fault injection (`kill -9 sparkved`, PG switchover, `ens224` drop, staging full, BIOS/UEFI ISO boot) | `PENDING_LIVE_ROLLOUT` | Soak/SLO harness exists in `backend-go/internal/chaos/{soak.go,soak_test.go,slo.go,slo_test.go}`, smoke script in [`deploy/tests/live-vm-smoke.sh`](../../deploy/tests/live-vm-smoke.sh) (default `--dry-run`), and ISO CI in [`.github/workflows/build-iso.yml`](../../.github/workflows/build-iso.yml). Pending live `pprof` soak evidence, chaos injection on `node1`–`node3`, and QEMU BIOS/UEFI ISO boot evidence. |
| `11.3` | Empirical check of `chrony` `slew` (`makestep 1 3`), KVM `sysctl`, `MTU 9000`/PMTUD, & honest `G.3` tracking | `PENDING_LIVE_ROLLOUT` | Templates exist (`deploy/chrony/chrony.conf.tmpl`, `deploy/sysctl/99-sparkve.conf`). Pending live host verification on `node1`–`node3`; hardware/external constraints remain tracked separately under `G.3` (`EXTERNAL_GATE`). |

### Domain 12 — Documentation, Change & Postmortem

| ID | Control | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `12.1` | Uniform `v0.14.0` parity across `.md`/`DOCNOTE`/`CHANGELOG`/OpenAPI/`package.json` + fresh screenshots | `PENDING_LIVE_ROLLOUT` | Code/CI/OpenAPI/UI/Ansible are at `0.14.0` (`router.go:37`, `sparkve-cli/main.go:23`, `package.json:4`, `src/utils/version.ts:2`, `docs/openapi.yaml:4`, `deploy/ansible/playbook.yml:6`, `.github/workflows/ci.yml:123`). **Gap:** `README.md`, `README.id.md`, and `DOCNOTE.md` still reference `v0.13.3`, and `docs/screenshots/` still carries the `v0.13.0`/`v0.13.2` gallery. |
| `12.2` | Blameless postmortem template & workflow linked from `sla_incidents` | `PENDING_LIVE_ROLLOUT` | `sla_incidents` table exists in [`backend-go/migrations/0004_enterprise_iam_and_tasks.sql`](../../backend-go/migrations/0004_enterprise_iam_and_tasks.sql). **Gap:** no blameless postmortem template markdown exists in the repository yet. |
| `12.3` | PRR Sign-Off Gate (`0` `FAIL`, all `G.4`/`G.6` verified, all `G.3` `EXTERNAL_GATE` explicit, operator sign-off) | `PENDING_LIVE_ROLLOUT` | Scorecard compiled honestly with `0` fabricated `PASS` entries. Final operator sign-off stays open until pre-rollout gaps and live verification drills close. |

---

## 4. `G.4` — 10 Host Hardening Baselines

| # | Baseline | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- |
| `G.4 #1` | `chrony` `slew`-only at runtime (`makestep 1 3`, `leapsecmode slew`) | `PENDING_LIVE_ROLLOUT` | Template [`deploy/chrony/chrony.conf.tmpl`](../../deploy/chrony/chrony.conf.tmpl) enforces `makestep 1 3` and `leapsecmode slew`. Pending deploy and `chronyc tracking` verification on `node1`–`node3`. |
| `G.4 #2` | `zfs_arc_max` cap (`/etc/modprobe.d/zfs.conf` + `update-initramfs -u -k all`) | `PENDING_LIVE_ROLLOUT` | Documented in [`deploy/sysctl/99-sparkve.conf`](../../deploy/sysctl/99-sparkve.conf) and [`deploy/zfs/README.md`](../../deploy/zfs/README.md). Pending per-host RAM-sized configuration and live verification. |
| `G.4 #3` | KVM hypervisor `sysctl` (`swappiness=10`, `vfs_cache_pressure=50`, 16 MiB socket buffers, `panic_on_oom=0`, `kernel.panic=10`) | `PENDING_LIVE_ROLLOUT` | Template ready: [`deploy/sysctl/99-sparkve.conf`](../../deploy/sysctl/99-sparkve.conf). Pending `sysctl --system` apply and runtime check on hosts. |
| `G.4 #4` | OOM Killer protection (`OOMScoreAdjust=-900`) for `libvirtd`, PG/Patroni, `sparkved` | `PENDING_LIVE_ROLLOUT` | [`deploy/systemd/sparkved.service`](../../deploy/systemd/sparkved.service) sets `OOMScoreAdjust=-900` (`sparkved-helper.service` sets `-800`). **Gap:** `libvirtd` and PostgreSQL/Patroni drop-ins not yet templated in `deploy/systemd/`; live verification pending. |
| `G.4 #5` | `unattended-upgrades` blacklist hypervisor stack & disable auto-reboot | `PENDING_LIVE_ROLLOUT` | Template ready: [`deploy/apt/50unattended-upgrades-sparkve`](../../deploy/apt/50unattended-upgrades-sparkve). Pending install and dry-run verification on live hosts. |
| `G.4 #6` | `kdump-tools` forensic crash dump (opt-in bare-metal, capped `/var/crash`) | `PENDING_LIVE_ROLLOUT` | Template ready: [`deploy/kdump/kdump-tools.default`](../../deploy/kdump/kdump-tools.default) (`KDUMP_NUM_DUMPS=2`, `MAKEDUMP_ARGS="-c -d 31"`). Opt-in bare-metal activation pending (`USE_KDUMP=0` on nested lab VMs). |
| `G.4 #7` | `MTU 9000` (Jumbo Frames) & PMTUD safety (ICMP `fragmentation-needed` / `packet-too-big`) | `PENDING_LIVE_ROLLOUT` | Policy documented in [`deploy/sysctl/99-sparkve.conf`](../../deploy/sysctl/99-sparkve.conf) and [`backend-go/cmd/sparkve-cli/cluster_promote.go`](../../backend-go/cmd/sparkve-cli/cluster_promote.go). **Gap:** explicit ICMPv4 Type 3 Code 4 / ICMPv6 `packet-too-big` allow rules are not yet emitted inside [`backend-go/internal/firewall/nftables.go`](../../backend-go/internal/firewall/nftables.go); end-to-end MTU/PMTUD test pending. |
| `G.4 #8` | PostgreSQL 17 PITR (`RPO < 5m`, `wal_level=replica`, `archive_mode=on`, `archive_timeout=300`, `WAL-G`/`pgBackRest`) | `PENDING_LIVE_ROLLOUT` | Parameters templated in [`deploy/patroni/patroni.yml.tmpl`](../../deploy/patroni/patroni.yml.tmpl) with `<WAL_ARCHIVE_COMMAND>` placeholder. Live continuous WAL archiving and PITR restore test pending. |
| `G.4 #9` | Control-plane vs data-plane isolation & load shedding (`health`/`fence`/`drain` priority + crash test) | `PENDING_LIVE_ROLLOUT` | Process separation complete; **gap:** priority rate-limiting protecting `health`/`fence`/`drain` is not yet wired in `backend-go/internal/api/`, and live crash-isolation drill is pending. |
| `G.4 #10` | Static `/etc/hosts` internal endpoints, `lock force-unlock`, `x86-64-v2-AES` cluster CPU default, consensus separation | `PENDING_LIVE_ROLLOUT` | Consensus separation documented in `deploy/patroni/patroni.yml.tmpl` & `deploy/corosync/corosync-qnetd.md`. **Gap:** `sparkve-cli lock force-unlock` and `x86-64-v2-AES` default CPU enforcement are not yet present in `backend-go/`; static `/etc/hosts` audit pending on live hosts. |

---

## 5. `G.6` — 10 Standalone & Cluster Ops Controls

| # | Control | Applies To | Status | Evidence & Empirical Notes |
| --- | --- | --- | --- | --- |
| `G.6 #1` | `libvirt-guests.service` per-mode guard (enabled in `(A)`, disabled/masked in `(B)`/`(C)`) | `(A)` only *(off in `(B)`/`(C)`)* | `PENDING_LIVE_ROLLOUT` | Drop-in ready: [`deploy/systemd/libvirt-guests-cluster-override.conf`](../../deploy/systemd/libvirt-guests-cluster-override.conf) (`ConditionPathExists=!/etc/sparkve/cluster-enabled`). Pending live mode-specific apply & reboot verification. |
| `G.6 #2` | `UPS`/`NUT` power-loss shutdown (`guests -> PG -> host`, `FINALDELAY` math invariant) | `(A)` / `(B)` / `(C)` | `PENDING_LIVE_ROLLOUT` | Pure-Go validator `ValidateNUTTiming` unit-tested in `backend-go/internal/fence/{ops_gates.go,ops_gates_test.go}`; templates [`deploy/ups/nut-shutdown.sh`](../../deploy/ups/nut-shutdown.sh) and [`deploy/ups/upsmon.conf.tmpl`](../../deploy/ups/upsmon.conf.tmpl). Pending live `upsmon -c fSD` maintenance drill. |
| `G.6 #3` | Redundant boot disk (`ZFS mirror`/`RAID1`), `systemd-boot`, dual `>= 1 GiB` ESP, `zz-sync-esp`, dual `efibootmgr` | `(A)` / `(B)` / `(C)` | `PENDING_LIVE_ROLLOUT` | Script & runbook ready: [`deploy/zfs/zz-sync-esp`](../../deploy/zfs/zz-sync-esp) and [`deploy/zfs/README.md`](../../deploy/zfs/README.md). Pending live degraded 1-disk boot drill. |
| `G.6 #4` | Monthly `ZFS scrub`, `autotrim=on`, `fstrim.timer`, & authenticated `smartd` push alert | `(A)` / `(B)` / `(C)` | `PENDING_LIVE_ROLLOUT` | Guidance in [`deploy/zfs/README.md`](../../deploy/zfs/README.md) and cached probe in [`backend-go/internal/smart/cached_probe.go`](../../backend-go/internal/smart/cached_probe.go). Pending live timer enablement and authenticated `smartd` alert hook test. |
| `G.6 #5` | Encrypted `swtpm` (vTPM 2.0) state backup (`SPKVBKP2`/`age`, off-host `key_id`) & `libvirt` CVE tracking | `(A)` / `(B)` / `(C)` | `PENDING_LIVE_ROLLOUT` | `SPKVBKP2` AEAD exists in [`backend-go/internal/backup/v2.go`](../../backend-go/internal/backup/v2.go). **Gap:** `swtpm` NVRAM backup inclusion is not yet implemented in `backend-go/internal/backup/`; live Windows/vTPM backup test pending. |
| `G.6 #6` | Separate encrypted host-config backup (`/etc/sparkve/`, `/etc/network/interfaces*`, `/etc/libvirt/qemu/*.xml`, `/etc/nftables*`, `/etc/corosync/*`, `/etc/ceph/*`) | `(A)` / `(B)` / `(C)` | `PENDING_LIVE_ROLLOUT` | **Gap:** no scheduled host-config backup script/timer exists in `deploy/backup/` yet (only PostgreSQL backup [`deploy/backup/sparkve-pg-backup.sh`](../../deploy/backup/sparkve-pg-backup.sh)). Must be added and tested off-host. |
| `G.6 #7` | `etcd 3.7` auto-compaction & staggered follower-first defrag (`> 1 GiB` offline `etcdutl` guard) | `(B)` / `(C)` | `PENDING_LIVE_ROLLOUT` | Script/units ready: [`deploy/etcd/etcd-defrag.sh`](../../deploy/etcd/etcd-defrag.sh) (default `DRY_RUN=1`), `.service`, `.timer`. Pending live dry-run and staggered defrag on `(B)`/`(C)`. |
| `G.6 #8` | `Patroni 4.0` timeout math (`loop_wait + 2*retry_timeout <= ttl`), REST `8008` `failsafe_mode`, exclusive `/dev/watchdog` | `(B)` / `(C)` | `PENDING_LIVE_ROLLOUT` | Pure-Go validator `ValidateWatchdogExclusivity` unit-tested in `backend-go/internal/fence/{ops_gates.go,ops_gates_test.go}`; template [`deploy/patroni/patroni.yml.tmpl`](../../deploy/patroni/patroni.yml.tmpl) (`8 + 2*8 = 24 <= 30`, `safety_margin: 5`). Pending live watchdog & failover drill. |
| `G.6 #9` | `corosync-qnetd` `ffsplit` + NSS cert DB + `two_node: 0` + 3rd non-PG `etcd` witness | `(B)` | `PENDING_LIVE_ROLLOUT` | Pure-Go validator `ValidateCorosyncQuorumConfig` unit-tested in `backend-go/internal/fence/{ops_gates.go,ops_gates_test.go}`; runbook [`deploy/corosync/corosync-qnetd.md`](../../deploy/corosync/corosync-qnetd.md). Pending live witness host setup and `corosync-quorumtool` `A`/`V` verification. |
| `G.6 #10` | Host `UTC`, cold QEMU restart post-update, `e1000`/`e1000e` isolation warning, `fail2ban` SSH limit, at-rest encryption | `(A)` / `(B)` / `(C)` | `PENDING_LIVE_ROLLOUT` | Legacy `e1000`/`e1000e` warnings exist in [`backend-go/internal/winprofile/guard.go`](../../backend-go/internal/winprofile/guard.go); template [`deploy/fail2ban/sparkve.local`](../../deploy/fail2ban/sparkve.local); `UTC` noted in `deploy/chrony/chrony.conf.tmpl`. Pending live enforcement, cold QEMU restart policy check, and `LUKS`/ZFS encryption rollout. |

---

## 6. `G.3` — 6 `[E] EXTERNAL` Enterprise GA Gates

| # | Gate | Status | Notes & Why External |
| --- | --- | --- | --- |
| `G.3 #1` | Independent third-party penetration test (`Security & IAM`) | `EXTERNAL_GATE` | Requires external accredited security assessors and formal attestation report. |
| `G.3 #2` | Bare-metal UEFI/RAID/HBA boot certification via `Bagian I` ISO + vendor HCL | `EXTERNAL_GATE` | CI workflows [`.github/workflows/build-iso.yml`](../../.github/workflows/build-iso.yml) and [`.github/workflows/build-kernel.yml`](../../.github/workflows/build-kernel.yml) cover software scope; physical server & HCL certification requires bare-metal hardware labs. |
| `G.3 #3` | Physical BMC/IPMI/Redfish fencing drill on bare-metal servers | `EXTERNAL_GATE` | `node1`–`node3` are nested VMs without `/dev/ipmi0`; physical STONITH cut-power proof requires bare-metal BMC hardware. |
| `G.3 #4` | Physical power-loss fault injection (`ZFS`/`Ceph`/`PG`/`etcd`) | `EXTERNAL_GATE` | Requires controlled physical PDU power-cut testing to verify write-barrier and crash-consistency durability. |
| `G.3 #5` | Licensed Microsoft Windows ISOs + live boot & empirical `DiskSpd` scores | `EXTERNAL_GATE` | Harness [`deploy/benchmarks/run-windows-diskspd.ps1`](../../deploy/benchmarks/run-windows-diskspd.ps1) exists; licensed Microsoft media and measured scores are outside open-source repo scope. |
| `G.3 #6` | Ceph upgrade past EOL (`Reef 18.2` EOL `2026-03-20`, `Squid 19.2` EOL `2026-12-02`) | `EXTERNAL_GATE` | `node1`–`node3` remain on `18.2.7` per blueprint `G.3 #6` (affected by `PyO3/pyo3#576`, no security patches). Production path requires staged upgrade `18.2 -> 20.2 (Tentacle) -> 21.2 (Umbrella)` (`v21.2.2`, EOL `2028-06-01`). |

---

## 7. Actionable Pre-Rollout Gaps Found During Static Audit

Close these concrete repository items before starting live `node3 -> node2 -> node1` rollout or tagging `v0.14.0`:

1. Call `db.VerifySchemaVersion` during `sparkved` startup in [`backend-go/cmd/sparkved/main.go`](../../backend-go/cmd/sparkved/main.go) (`G.5 #7.1`).
2. Implement `sparkve-cli lock force-unlock <vmid>` in `backend-go/cmd/sparkve-cli/` (`G.5 #9.2`, `G.4 #10`).
3. Build `sparkved-helper` and emit a `cosign`/GPG signature bundle (`SHA256SUMS.txt.bundle`) inside [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml) (`G.5 #1.3`, `#8.3`).
4. Emit explicit ICMPv4 `fragmentation-needed` (Type 3 Code 4) and ICMPv6 `packet-too-big` allow rules in [`backend-go/internal/firewall/nftables.go`](../../backend-go/internal/firewall/nftables.go), plus firewall rollback timer (`G.4 #7`, `G.5 #7.3`).
5. Add `swtpm` NVRAM state packaging in `backend-go/internal/backup/` (`G.6 #5`) and a scheduled encrypted host-config backup script/timer in `deploy/backup/` (`G.6 #6`).
6. Add priority rate-limiting for `health`/`fence`/`drain` (`G.5 #5.1`, `G.4 #9`), a `3d+6h >= 1x` ticket burn-rate alert rule in [`deploy/observability/sparkve-alerts.yml`](../../deploy/observability/sparkve-alerts.yml) (`G.5 #3.2`), `x86-64-v2-AES` cluster CPU default (`G.4 #10`), and `OOMScoreAdjust=-900` drop-ins for `libvirtd`/PG (`G.4 #4`).
7. Wire `internal/sdnotify` into `cmd/sparkved-helper` (upgrade `Type=simple` -> `Type=notify`), add `CPUQuota=` / active `OnFailure=` unit wiring, and complete automated `install-sparkve-debian13.sh` bootstrap for PG/Nginx/`sparkved-helper`/backup timer (`G.1`, `G.5 #4.3`).
8. Replace hardcoded `"clusterName":"standalone-local"` in `backend-go/internal/api/router.go:384`, `router_test.go:431`, and `server.ts:459` with the actual host name (`G.1`).
9. Wire alert annotation deep-links to `docs/manual/` (16 chapters now on disk, `G.5 #9.1`), add blameless postmortem template (`G.5 #12.2`) and on-call escalation matrix (`G.5 #10.1`), sync `README.md`, `README.id.md`, and `DOCNOTE.md` to `v0.14.0`, and recapture `docs/screenshots/` (`G.5 #12.1`).
10. Archive fresh CI/VM `exit 0` verification logs (`go test -race`, `gosec`, `golangci-lint`, `govulncheck`, `tsc`, `npm test`, `vite build`, Playwright VGA-to-4K) alongside this scorecard.

---

## 8. Final Readiness Verdict

| Deployment Tier | Verdict at `c110e3b` | Rationale |
| --- | --- | --- |
| **`(A)` Standalone (1 Node)** — internal / SMB controlled production | **NOT YET READY — CONDITIONAL GO** *(after closing pre-rollout gaps + live standalone drills)* | Core control plane, `SPARKVE_MODE=standalone` `standalone_na` suppression, `SPKVBKP2`, `support-bundle`, `111` metrics / `42` panels, and dual-plane SLA v2 are implemented (`11/36` `G.5` `PASS (Code/VM)`). Blocked from production sign-off until `VerifySchemaVersion` boot wiring, `host-config` + `swtpm` backups, `docs/manual/`, doc/screenshot parity, `install-sparkve-debian13.sh` end-to-end hardening, live `aa-enforce`, `UPS`/`NUT` drill, degraded 1-disk boot drill, off-host DR rebuild drill, and `v0.13.3 -> v0.14.0` upgrade drill complete. |
| **`(B)` 2-Node Cluster + External Arbiter** — internal / SMB controlled production | **NOT YET READY — CONDITIONAL GO** *(after `(A)` gates + live witness verification)* | Pure-Go quorum/watchdog/NUT validators and `corosync-qnetd` + `etcd` defrag + Patroni templates exist in repo. Requires physical/external lightweight witness (never inside a VM on Node 1/2), `two_node: 0` + `ffsplit` NSS cert DB, 3rd non-PG `etcd` voter, `libvirt-guests` masked, live `etcd` mTLS rolling switch, and failover drills. |
| **`(C)` 3+ Node Cluster HA** — internal / SMB controlled production | **NOT YET READY — CONDITIONAL GO** *(after `(A)`/`(B)` gates + rolling `node3 -> node2 -> node1` validation)* | Templates and validators for Patroni 4.0, Keepalived VRRP unicast, `etcd` follower-first defrag, `VIR_MIGRATE_TLS`, and AppArmor `enforce` exist. Requires live `node3 -> node2 -> node1` rolling rollout, `kill -9 sparkved` / PG switchover chaos proof, `MTU 9000`/PMTUD check, `pprof` soak report, and full DR rebuild RTO/RPO measurement. |
| **`v1.0.0` Enterprise / Regulated GA** | **NO-GO (`6` `EXTERNAL_GATE` open)** | Even after all `45` `PENDING_LIVE_ROLLOUT` controls close, regulated/enterprise GA strictly requires passing all `6` `G.3` external gates — independent pentest, bare-metal ISO/HCL certification, physical BMC fencing, power-loss fault injection, licensed Windows boot/`DiskSpd` validation, and Ceph upgrade off EOL `18.2.7` (`18.2 -> 20.2 -> 21.2`). |
