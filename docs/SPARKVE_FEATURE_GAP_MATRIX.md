# SparkVE — Feature Gap Matrix

**Reference Date:** `2027-01-03` · **Version:** `0.15.1`
**Status Legend:** `VERIFIED` | `PARTIAL` | `EXTERNAL` *(software complete; requires external hardware, licensed ISO, HCL lab, or third-party auditor)*

| Subsystem | Feature | Status (`v0.15.1`) | Evidence / Remaining Boundary |
| --- | --- | --- | --- |
| Security & IAM | PBKDF2 (`600k` Go) / `scrypt` (TS), Bearer SHA-256, API tokens, no `X-SparkVE-Role`, fresh-install default `admin@sparkve.local` / `sparkve-admin`, **6-char unique disjoint `600×108` Go Bold tilted PNG CAPTCHA (`120/min`, `10x/15m` lock)** | `VERIFIED` | `auth.go`, `auth.ts`, `internal/captcha/` (`golang.org/x/image v0.49.0`, `gofont/gobold`, dev SVG fallback `src/server/captcha.ts`; `ADEHMRT`+`bfgnpy`+`23478`, 2+2+2 unique, single-use, `5m` TTL, `429 CAPTCHA_LOCKED`) |
| API Middleware & RFC | **Gin `v1.13.0` + plugins**, **RFC 9457 Problem Details**, **RFC 6585 `Retry-After`** | `VERIFIED` | `gzip v1.2.12`, `cors v1.7.13`, `requestid v1.0.12`, `gin.Recovery()`, [`SPARKVE_RFC_COMPLIANCE.md`](./SPARKVE_RFC_COMPLIANCE.md) |
| Security & IAM | One-time setup lock, bounded login limiter + **`v0.12.1` TOTP rate limit** | `VERIFIED` | `409`/`429`/`503` verified |
| Security & IAM | Hash-chained audit log + anchor + PG `0003` trigger + RFC 5424 SIEM export | `VERIFIED` | `internal/siem/rfc5424.go`, `GET /api/audit/siem-export` |
| Security & IAM | `CWE-200` `/api/health` redaction, `CSP`/`HSTS`/`XFO`, **WS `Origin` check** | `VERIFIED` | `GET /api/instances/{id}/console/ws` |
| Security & IAM | TOTP MFA store + OIDC/SAML/LDAP core validators | `PARTIAL` | Replay-guarded TOTP done; persistent IdP sessions & WebAuthn pending |
| Security & IAM | ECDSA P-256 CA + CSR sign/revoke + **`os.OpenRoot` atomic temp CRL** | `PARTIAL` | `internal/pki/{ca,enroll,crl}.go`; Vault secret rotation pending |
| Security & IAM | Independent third-party penetration test | `EXTERNAL` | Requires external auditor |
| Host Discovery | In-process `internal/agent/`: `/proc`, 26 cached probes, sysfs HW, peer federation | `PARTIAL` | BMC firmware telemetry pending |
| Persistence | Fail-closed `state.json` (`os.OpenRoot`, optional HMAC) | `VERIFIED` | Dev fallback only when `SPARKVE_DATABASE_URL` unset |
| Persistence | PostgreSQL `0001`–`0004` + `*.down.sql` + partitioned rollups + `VerifySchemaVersion` boot check | `VERIFIED` | `internal/api/pg_sync.go`, `internal/db/{entities,entities_v140,failover,stats}.go`, `cmd/sparkved/main.go` |
| Hypervisor Engine | Pure-Go `go-libvirt` + `QEMU 11.1.4` + `SPARKVE_DISABLE_VHOST_NET` | `VERIFIED` | Live on `node1`–`node3` (`0660 root:libvirt`) |
| Hypervisor Engine | VM create/start/stop/reboot/suspend/resume/resize/snapshot/delete + hotplug/chain guards | `PARTIAL` | Live QMP hotplug & linked clones pending |
| Hypervisor Engine | HMAC console tickets, **SuperAdmin PTY WS terminal (`@xterm/xterm 6.0.0`, `creack/pty v1.1.25`)**, QGA client, RFC 6455 WS relay + `Origin` | `VERIFIED` | `POST /api/terminal/ticket` + `GET /api/terminal/ws`; read-only diagnostics preserved; console fails closed `503` when target absent |
| Hypervisor Engine | **Pure-Go `640×480` BMP `SparkVE-HyperVisor` boot splash** (SeaBIOS `fw_cfg` + SMBIOS) | `VERIFIED` | `internal/bootsplash/`, `GET /api/meta/boot-logo` (all non-LXC VMs) |
| Windows Virt | Profiles A–L, Guard UI, Domain XML (SB/vTPM/Hyper-V), VirtIO-Win `0.1.302` (`qxldod`) | `VERIFIED` | `internal/winprofile/{guard,domain_xml}.go`, `internal/catalog/` |
| Windows Virt | Live Windows guest boot & DiskSpd scores (`run-windows-diskspd.ps1`) | `EXTERNAL` | Harness ready; requires licensed Microsoft ISOs |
| LXC Containers | Separate `internal/lxc/` (`ADR-005`), unprivileged ID map, cgroups v2, `GET /api/lxc/containers` | `PARTIAL` | Daemon start/stop execution pending |
| Storage | OpenZFS `2.4.5`, Ceph `18.2.7` RBD CRUD, `512 MiB` ISO upload, SMART probe (`GET /api/host/smart`) | `VERIFIED` | Shell-free `smartctl --json` + `os.OpenRoot` upload |
| Storage | NFS / iSCSI / NVMe-oF / `multipathd` discovery (`GET /api/storage/discovery`) | `PARTIAL` | Automated mount lifecycle pending |
| Networking | Anti-CRLF `interfaces`, dry-run diff, SDN preview, runtime probe, IPAM/Firewall full-PUT | `PARTIAL` | Netlink/OVS/FRR EVPN apply + watchdog rollback pending |
| Cluster & HA | Corosync `3.1.9` (`3/3`), etcd `3.7.5` (`3/3`), leases, **`PUT /api/cluster/desired-state/{id}`**, advisory drift | `PARTIAL` | QDevice host & auto-evacuation pending |
| Cluster & HA | HA state machine, N+1 admission, IPMI/watchdog/Redfish (**`env:` prefix allowlist** + SSRF guard) | `EXTERNAL` | Engine complete; physical BMC drill required (`HA Restart != vSphere FT`) |
| Migration & Import | Preflight, TLS-only `qemu+tls://` & `rbd cp`/`virt-v2v` builders, advisory DRS, native `.vma`, **VMDK/OVA/CT inspector (`internal/vmimport/`)** | `PARTIAL` | `POST /api/images/inspect-{vmdk,ova,ct}` (anti-XXE, zip-slip `os.OpenRoot`); live libvirt migration stream & `migrate-rbd` return `503` |
| Observability & SRE | `111` distinct `sparkve_*` metrics, `29` runbook-linked alerts, `42` Grafana panels, Dual-Plane SLA v2, `9/9` `opsanalytics/*` | `VERIFIED` | `internal/metrics/prometheus.go`, `deploy/observability/`, `internal/observability/sla.go`, `internal/opsanalytics/*`; live Alertmanager firing drill pending |
| Backup & DR | `SPKVBKP2` (`SPKVBKP1` compat), `POST /api/backups/swtpm/package`, host-config backup script/timer, GFS prune, RPO | `PARTIAL` | `swtpm` packaging API live in code (dry-run default, atomic `.spkvbkp2`); live off-host DR rebuild drill, dirty-bitmap runner, S3/NFS offload & bootable restore pending |
| Bare-Metal ISO & Kernel | Debian `13`/`14` installer, `preseed-debian{13,14}.cfg`, `build-{iso,kernel}.yml` (`7.3.11-sparkve-alsyundawy`, run `53262739565`, UEFI FB/DRM, MBR/GPT/EFI, Dell `Rx1x`+/HPE `Gen7`+, `phanfw.bin`), `publish-iso-release.yml` (`v0.14.3-iso`, `22` assets) | `PARTIAL` (`EXTERNAL` physical cert) | Live UEFI cluster boot verified (`MISS_MOD=0`); physical bare-metal UEFI/RAID/HBA cert pending |
| Ecosystem & UI | OpenAPI `3.1.0` (`version: "0.15.1"`, `170` paths / `196` ops), `sparkve-cli` (`29` cmds / `28` excl. `version`, live `lock force-unlock`), `6/6` live helper executors (`16` allowlisted RPCs / `18` smoke checks), keyless Cosign `SHA256SUMS.txt.bundle`, `ConfirmButton` (`12` views), ARIA tablists (`10` components) | `PARTIAL` | Full Terraform Plugin Framework provider pending |
| Multi-Tenancy | Hard quota ceiling (`409`) & showback (`POST /api/tenants/quota/check`) | `VERIFIED` | Billing export pipeline pending |
| Fault Injection / HCL | Empirical SLO evaluator (`POST /api/cluster/slo/calculate`) | `EXTERNAL` | Power-loss drills & vendor HCL cert require physical labs |
| Shared Exec Hygiene | `backend-go/internal/executil/` shared bounded runner | `VERIFIED` | Added in `v0.12.1` |
