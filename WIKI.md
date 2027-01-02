# SparkVE-HyperVisor `v0.15.0` Operational Wiki & Runbook

> **Full Step-by-Step Cluster Install & Deployment:** See [`docs/DEPLOYMENT_GUIDE.md`](./docs/DEPLOYMENT_GUIDE.md) (vSphere UEFI `256/512/512` prep, clone identity reset, IPv4-only `-net.ipv6.conf.*`, `libvirtd.socket` `0660`, Corosync `uidgid.d/sparkve`, Dell `Rx1x`+/HPE `Gen7`+ kernel notes). **Admin Manual (`16` ch):** [`docs/manual/README.md`](./docs/manual/README.md). **RFC Error & Protocol Standards:** See [`docs/SPARKVE_RFC_COMPLIANCE.md`](./docs/SPARKVE_RFC_COMPLIANCE.md). **PRR Scorecard:** [`docs/dev/PRR_SCORECARD_v0.15.0.md`](./docs/dev/PRR_SCORECARD_v0.15.0.md).

## 1. Host Prerequisites (Verified 3-Node Debian 13 Lab & Debian 14 Support)

- **Host OS & Kernel (`ADR-009` / `v0.14.3-iso`):** Production baseline is **Debian `13` Stable** (`x86_64`), with **Debian `14` (`forky`)** installer/Ansible/ISO preview support. Live cluster `node1`–`node3` run custom bare-metal **`7.3.11-sparkve-alsyundawy`** (`build-kernel.yml` run `53262739565`, UEFI FB/DRM, MBR/GPT/EFI, microcode, Dell `Rx1x`+ & HPE `Gen7`+ drivers, `MISS_MOD=0`, `ipv6.disable=1`; `7.3.11-zabbly+` kept as GRUB fallback). Companion release [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) publishes `22` SHA-256 verified Debian 13/14 assets.
- **Virtualization Stack (`trixie-backports`):** **QEMU `11.1.4`** (`1:11.1.4+ds-1~bpo13+2`), **libvirt `12.9.0`**, **OpenZFS `2.4.5`** (`zfs-dkms`), `ovmf`, `swtpm 0.7.1`, `ceph-common 18.2.7` (Reef — EOL, staged `cephadm` upgrade path documented in `PRR_SCORECARD_v0.15.0.md`), `corosync 3.1.9`, `corosync-qdevice`, `bridge-utils`, `vlan`, `lvm2`, `open-iscsi`, `multipath-tools`.
- **Control-Plane Toolchain (SHA-256 verified upstream):** **Go `1.27.5`**, **Node.js `v26.15.1` LTS**, **Bun `1.5.0`**, **etcd `3.7.5`**.
- **Fresh Production SuperAdmin Bootstrap vs Dev Default:** `deploy/systemd/sparkved.service` pins `Environment=SPARKVE_ENV=production`, which intentionally disables `admin@sparkve.local` / `sparkve-admin` (`CWE-798`/`CWE-1188`). Fresh Standalone or Cluster deploys use Web UI **One-Time First-Run Setup** (`POST /api/auth/setup`, min 10-char password) when `SPARKVE_ADMIN_PASSWORD` is unset, or sign in as `admin@sparkve.local` with the password stored in `/etc/sparkve/sparkved.env` (`0600 root:root`). Startup logs report the active mode in `journalctl -u sparkved`. Pre-`v1.0.0` dev default `admin@sparkve.local` / `sparkve-admin` applies only when `SPARKVE_ENV!=production` and zero users exist. See [`docs/DEPLOYMENT_GUIDE.md`](./docs/DEPLOYMENT_GUIDE.md) for Standalone Single-Node and 3-Node Cluster guides.
- **Cluster Domain Convention:** Public panel **`https://sparkve.example.com`** is live on **`v0.15.0`** (`3fcdaf9`, `node3 → node2 → node1`) running privilege-separated **`sparkved` + `sparkved-helper`** (`SO_PEERCRED` over `/run/sparkve-helper/helper.sock`, AppArmor **`enforce`** with `0` denials, `6/6` live executors `18/18` RPCs/node, `SPARKVE_CLUSTER_TOKEN` least-privilege `RoleAuditor` for `3/3` federated telemetry, `Type=notify`, `WatchdogSec=30s`, `CPUQuota=200%`/`100%`, `OnFailure=sparkve-failure-notify@%n.service`, Gin `v1.13.0`, RFC 9457 / RFC 6585, `9/9` `opsanalytics/*`, Dual-Plane SLA v2, `SPKVBKP2`, `110` non-meta `sparkve_*` metrics + `2` meta gauges, `29` runbook-linked alert rules, `42` Grafana entries, PG `17.12` `0001`–`0004`) behind IPv4-only HTTP/2 + Gzip Nginx (`client_max_body_size 512m;`) + Let's Encrypt TLS.
- **IPv4-Only Nginx Pitfall:** When `ipv6.disable=1` is active, Debian's default `/etc/nginx/sites-enabled/default` fails `nginx -t` with `socket() [::]:80 failed`. Remove `sites-enabled/default` and comment out both `listen [::]:80;` and `listen [::]:443 ssl;` directives in `deploy/nginx/sparkve.conf` (see [`docs/DEPLOYMENT_GUIDE.md`](./docs/DEPLOYMENT_GUIDE.md)).
- **Clone Pitfall (`libvirtd` `status=243/CREDENTIALS`):** After resetting `/etc/machine-id` on fresh clones, run `systemd-creds setup`, remove the stale `/var/lib/libvirt/secrets/secrets-encryption-key` (fresh hosts with zero secrets only), and restart `virt-secret-init-encryption.service` + `libvirtd`.
- **QEMU Security (`CVE-2026-137688`, CVSS 8.2):** Monitor Debian Security updates for `vhost-net` (interim toggle: `SPARKVE_DISABLE_VHOST_NET=true`). After updating QEMU packages, perform a **cold stop/start** of VMs (or live-migrate to a patched host); guest reboots do not reload host QEMU binaries.
- **Guest / Driver Baselines:** Debian `13.8`, Ubuntu `24.04.5` LTS, FreeBSD `15.2-RELEASE` (or `14.5-RELEASE`), `virtio-win-0.1.302.iso`, live PostgreSQL `17.12` (migrations `0001`–`0004` + `*.down.sql`, forward-compatible with PostgreSQL `19`).

## 2. CLI Usage (`sparkve-cli v0.15.0`)

`sparkve-cli` (`29` commands total / `28` excluding `version`, incl. `support-bundle`, `cluster promote`, and `lock force-unlock` — posts to `POST /api/cluster/locks/force-unlock` when `--dry-run=false` and `SPARKVE_URL`/`SPARKVE_API_URL` is set) reuses `pkg/sparkveclient`, reads `SPARKVE_TOKEN` strictly from environment (never CLI flags), enforces TLS 1.2+ (`SPARKVE_CA_FILE` opt-in bundle), disables HTTP redirects, and caps responses at `16 MiB`:

```bash
export SPARKVE_URL="https://sparkve.example.com"
export SPARKVE_TOKEN="<operator-api-token>"
sparkve-cli health
sparkve-cli reconcile
sparkve-cli db-entities
sparkve-cli lxc-list
sparkve-cli storage-discovery
sparkve-cli network-runtime
```

## 3. Cluster Quorum, QDevice, Desired State & Fencing

- **Minimum 3 votes:** Production HA clusters should run at least 3 odd-numbered nodes. For even-node clusters (2 or 4 nodes), deploy an external `corosync-qnetd` QDevice on an independent witness host.
- **Dedicated Corosync network:** Isolate Corosync ring traffic on a redundant NIC with RTT `< 5 ms`.
- **Desired State (`ADR-007`):** Operators record intended VM state via `PUT /api/cluster/desired-state/{id}` and inspect advisory drift via `GET /api/cluster/reconcile` (`sparkve-cli reconcile`) without silent mutations.
- **Redfish & Watchdog Fencing:** `POST /api/cluster/fence/redfish-reset` enforces HTTPS, `SPARKVE_REDFISH_ALLOWED_HOSTS` SSRF allowlisting, and strict **`env:`** `secretRef` prefix validation (zero request-tainted URL fields). Prefer hardware watchdogs (`iTCO_wdt` / `ipmi_watchdog`) over `softdog`.

## 4. CPU Type Compatibility & Live Migration

- **Homogeneous clusters:** Use `host` (host-passthrough) for maximum instruction-set support.
- **Heterogeneous CPU clusters:** `ResolveGuestCPUXML()` defaults to migration-safe **`x86-64-v2-AES`** when `SPARKVE_MODE=cluster` (and `host-passthrough` in `standalone`); override explicitly via `SPARKVE_CPU_MODE` (`host-passthrough`, `x86-64-v2-AES`, or `x86-64-v3`).
- Isolate migration traffic on a dedicated VLAN (MTU `9000`) with identical shared storage (`Ceph-RBD` or `NFS-Archive`). Live libvirt migration execution and `migrate-rbd` currently return **`HTTP 503 BACKEND_UNAVAILABLE`** until Track 6 streaming migration lands.

## 5. Role-Based Access Control (RBAC) & MFA

- **SuperAdmin:** Full cluster, RBAC, storage, networking, backup, and VM lifecycle control.
- **ClusterAdmin:** Infrastructure operations without RBAC mutation rights.
- **VMOperator:** Day-to-day workload operations without deletion or host/storage edits.
- **Auditor:** Read-only access across dashboards, inventory, reports, and audit logs.
- **TOTP MFA:** Replay-protected per-user enrollment with 6 SHA-256 recovery codes and endpoint rate limiting (`POST /api/auth/mfa/totp/*`).

## 6. Storage, Backup & Ceph-RBD Volume Operations

- **Create/List/Delete RBD volumes** under **Storages → RBD Images** (`GET/POST/DELETE /api/storages/{id}/rbd-images`); protected or VM-attached volumes are guarded with `409 Conflict`.
- **PostgreSQL Persistence:** Mutations write through all 9 durable tables (`internal/api/pg_sync.go`) with drop/error counters exposed for observability.
- **Backup Workflow:** Pair scheduled libvirt snapshots (`POST /api/snapshots/run`) with durable backup job definitions; dirty-bitmap incremental backup execution and bootable restore remain `503` pending Track 7.

## 7. Persistent Networking, Firewall, Image Import, Boot Splash & Terminal

- **Persistent Networking:** Inspect anti-CRLF Debian bridge/bond/VLAN stanzas (`GET /api/networks/interfaces-config`) and non-destructive diffs (`POST /api/network/dry-run`) before applying on the host.
- **Firewall Preview:** Review scoped `table inet sparkve_firewall` rules (`GET /api/firewall/nftables-config`) before loading with `nft -f /etc/nftables.conf`.
- **Proxmox VMA, VMDK, OVA & CT Import:** Place `.vma`, `.vma.zst`, `.vma.gz`, or `.vma.lzo` backups inside `SPARKVE_VMA_BACKUP_DIR` (defaults to `.sparkve-vma-backups/`). Native VMA inspection runs via `POST /api/integrations/proxmox/vma/inspect`; VMDK, OVA, and Proxmox VE CT (`vzdump-lxc-*.tar.*`) inspection runs via `POST /api/images/inspect-{vmdk,ova,ct}` with anti-XXE XML parsing and zip-slip-confined `os.OpenRoot`.
- **QEMU/KVM Boot Splash Logo:** All non-LXC VMs receive a pure-Go 24-bit `640×480` BMP `SparkVE-HyperVisor` ASCII-art splash via SeaBIOS `fw_cfg` with SMBIOS `manufacturer=SparkVE-HyperVisor` (`GET /api/meta/boot-logo`).
- **Interactive PTY Terminal & Diagnostic Console:** Use **Terminal** for allowlisted read-only host probes **or** (SuperAdmin-only) an interactive PTY WebSocket session (`@xterm/xterm 6.0.0`, `POST /api/terminal/ticket` → `GET /api/terminal/ws` backed by `github.com/creack/pty v1.1.25`). VM console relay (`GET /api/instances/{id}/console/ws`) enforces single-use HMAC tickets, `Origin` validation, and `503` fail-closed behavior when `SPARKVE_CONSOLE_TARGET` is unset.
- **Deep Telemetry & SRE SLA Observatory:** Inspect per-core `/proc/stat`, kernel slab/dirty/pageTables memory, Linux PSI, error budgets, `1h`/`6h` burn rates, MTTD/MTTR, `p50`/`p95`/`p99`, and perceptual `log1p` heatmaps via **Reports** (`ReportsView.tsx`, `GET /api/telemetry/deep`, `POST /api/observability/sla/summary`).
- **Sign-In CAPTCHA:** `AuthGate.tsx` renders an inline 6-character unique disjoint `560×112` 2× Retina **Go Mono Bold** PNG CAPTCHA from `GET /api/auth/captcha` (`ADEHMRT`, `bfgnpy`, `23478`, 2+2+2 CSPRNG Fisher-Yates, zero duplicates/lookalikes/XML, high-contrast White/Cyan/Amber glyphs, single-use, `5m` TTL, `120/min` budget, auto-regenerate on error, and `10x` invalid attempts lock the IP for `15m` with `HTTP 429 CAPTCHA_LOCKED` + `Retry-After`).
