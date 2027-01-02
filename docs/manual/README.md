# Buku Manual Administrator SparkVE-HyperVisor (`v0.15.1` — Bagian M)

Panduan operasional ringkas dan berbasis kode aktual (`v0.15.1`, rilis bersih `8f24c14` / `v0.14.3-clean`, companion ISO [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) `22` aset, kernel bare-metal `7.3.11-sparkve-alsyundawy` dari `build-kernel.yml` run `53262739565`) untuk mengoperasikan **SparkVE-HyperVisor** pada host Debian 13 (`trixie`, default stabil) dan Debian 14 (`forky`, preview/canary). Seluruh prosedur mengikuti prinsip **zero-simulation / fail-closed**: subsistem atau daemon yang belum tersedia mengembalikan HTTP `503` atau status `unavailable` / `standalone_na` tanpa data sintetis.

## Struktur Bab

| Bab | File | Cakupan Utama |
| --- | --- | --- |
| 01 | [01-architecture-and-modes.md](01-architecture-and-modes.md) | Arsitektur `sparkved` + `sparkved-helper`, mode `standalone`/`cluster`, DB `0001`–`0004` |
| 02 | [02-installation-and-iso.md](02-installation-and-iso.md) | Installer Debian 13/14, `--official-repos`, `.deb`, `build-iso.yml` (`firmware_profile: server-slim`, `${SUITE}-iso-size-report.txt`), `build-kernel.yml` (`7.3.11-sparkve-alsyundawy`, `v0.14.3-iso`), ZFS mirror dual-ESP |
| 03 | [03-first-login-iam-and-mfa.md](03-first-login-iam-and-mfa.md) | First-run setup, CAPTCHA, TOTP, WebAuthn, OIDC/SAML/LDAP, RBAC/ABAC & scope pool |
| 04 | [04-datacenter-and-cluster-ha.md](04-datacenter-and-cluster-ha.md) | Corosync `knet`/`qnetd`, etcd v3.7, Patroni v4.0, Keepalived, watchdog & `G.6` |
| 05 | [05-vms-kvm-qemu-and-windows.md](05-vms-kvm-qemu-and-windows.md) | KVM/QEMU/libvirt, Cloud-Init, hotplug QMP, 8 guard OS Windows (`A`-`H`) & 12 profil workload (`A`-`L`), VFIO/IOMMU |
| 06 | [06-lxc-containers.md](06-lxc-containers.md) | LXC unprivileged, confinement `os.OpenRoot`, validasi `subuid`/`subgid` |
| 07 | [07-storage-zfs-ceph-san.md](07-storage-zfs-ceph-san.md) | Local/ZFS/Ceph-RBD/NFS/SMB/iSCSI/FC/NVMe-oF/S3/PBS & `zz-sync-esp` |
| 08 | [08-networking-sdn-and-firewall.md](08-networking-sdn-and-firewall.md) | Linux bridge, VLAN, OVS/VXLAN/FRR, IPAM, `nftables`, WireGuard, Nginx proxy |
| 09 | [09-backup-restore-and-prune.md](09-backup-restore-and-prune.md) | Format `SPKVBKP2` (`SPKVBKP1` compat), GFS prune simulator, RPO check, PG backup |
| 10 | [10-migration-vmdk-ova-vma-ct.md](10-migration-vmdk-ova-vma-ct.md) | Migrasi VMware VMDK/OVA, Proxmox VMA, CT archive, preflight & `VIR_MIGRATE_TLS` |
| 11 | [11-monitoring-telemetry-and-alerts.md](11-monitoring-telemetry-and-alerts.md) | Deep telemetry `/proc` & PSI, TSDB ring, `110` metrik non-meta (+ `2` meta) `/api/metrics`, `29` alert rules (`runbook:`), `42` entri Grafana (`36` panel + `6` row) |
| 12 | [12-sla-reports-and-analytics.md](12-sla-reports-and-analytics.md) | Dual-plane SLA v2, `sla_reports` append-only, TOPSIS CRS, forecast & showback |
| 13 | [13-operations-domain-modules.md](13-operations-domain-modules.md) | 9 domain `opsanalytics/*`: Cluster, Cluster Ops, Docker, Podman, Vagrant, K8s, Migration, VMware, Proxmox |
| 14 | [14-upgrades-kernel-and-maintenance.md](14-upgrades-kernel-and-maintenance.md) | `50unattended-upgrades-sparkve`, rolling upgrade, kernel `7.3.x` LTS, cold restart QEMU |
| 15 | [15-security-apparmor-mtls-and-audit.md](15-security-apparmor-mtls-and-audit.md) | AppArmor, systemd hardening, ECDSA P-256 mTLS, OpenBao, fail2ban, SIEM RFC 5424 |
| 16 | [16-troubleshooting-dr-and-support.md](16-troubleshooting-dr-and-support.md) | `sparkve-cli support-bundle`, NUT shutdown `G.6 #2`, `etcd-defrag.sh`, DR & soak |

## Glosarium VMware vSphere/vCenter ↔ Proxmox VE ↔ SparkVE-HyperVisor

| Konsep | VMware vSphere / vCenter | Proxmox VE | SparkVE-HyperVisor (`v0.15.1`) |
| --- | --- | --- | --- |
| Management Daemon | `vpxd` / `hostd` | `pvedaemon` / `pveproxy` | `sparkved` (Go `1.27.5`, `CGO_ENABLED=0`, embedded React 19 UI) |
| Privileged Boundary | Root host daemon | `pvedaemon` (root Perl) | `sparkved-helper` (Unix socket `/run/sparkve-helper/helper.sock`, peercred) |
| Hypervisor Engine | ESXi `vmx` | QEMU/KVM + LXC | QEMU/KVM (`go-libvirt`) + LXC unprivileged |
| Cluster Quorum | vCenter HA / vSphere Cluster | Corosync `votequorum` + `qnetd` | Corosync `knet` + `corosync-qnetd` (`ffsplit`, `two_node: 0`) |
| DB & Consensus | vCenter PostgreSQL (embedded) | `pmxcfs` (Corosync + SQLite) | PostgreSQL 17+ (`0001`–`0004`) + Patroni v4.0 + etcd v3.7 Raft |
| Placement / Balancing | DRS (Distributed Resource Scheduler) | CRS (`basic` / `static` / `dynamic`) | TOPSIS CRS (`internal/analytics/crs.go`) + Advisory DRS |
| Node Fencing | HA host isolation / IPMI | Watchdog / softdog / `fence_ipmilan` | Exclusive `/dev/watchdog` (Patroni) + Redfish reset planner (`internal/fence`) |
| Distributed Storage | vSAN / VMFS / NFS | Ceph RBD / ZFS / PBS / LVM-thin | OpenZFS 2.4, Ceph RBD/CephFS, NFS, SMB, iSCSI, FC, NVMe-oF, S3, PBS |
| Software-Defined Net | vDS / NSX-T | Proxmox SDN (`ifupdown2` + FRR) | Linux bridge, VLAN, OVS/VXLAN, FRR, IPAM, `nftables`, WireGuard |
| Backup Format | VADP / CBT | VMA / PBS `.pxar` | `SPKVBKP2` streaming chunked AES-256-GCM (`SPKVBKP1` read-compat) |
| Boot Disk Mirroring | Boot from SAN / SD RAID1 | `proxmox-boot-tool` | `ZFS mirror` + dual `>= 1 GiB` ESP + `zz-sync-esp` + `efibootmgr` |
| CLI Utama | `govc` / `esxcli` / PowerCLI | `qm` / `pct` / `pvesh` | `sparkve-cli` (`29` perintah / `28` tanpa `version`: `support-bundle`, `cluster promote`, `lock force-unlock`) |
| Audit & Observability | vCenter Events / vROps | Syslog / RRD / InfluxDB | SHA-256 hash-chain audit + RFC 5424 SIEM + `/api/metrics` + SLA v2 |
| Guest Console | VMware VMRC / WebMKS | noVNC / xterm.js | Ticketed WebSocket (`/api/instances/{id}/console/ws`, `/api/terminal/ws`) |
| RBAC Roles | Administrator / PowerUser / ReadOnly | `PVEAdmin` / `PVEVMAdmin` / `PVEAuditor` | `SuperAdmin`, `ClusterAdmin`, `VMOperator`, `Auditor` (+ `ScopeRule` & ABAC) |

## Konvensi Keamanan Dokumen & Perintah

- Ganti seluruh token `<PLACEHOLDER>` (`<NODE_IP>`, `<SPARKVE_URL>`, `<WITNESS_IP>`, `<CLUSTER_VIP>`, `<SSH_PORT>`) sebelum eksekusi.
- Token API dikirim melalui environment variable `SPARKVE_TOKEN`, **bukan** argumen CLI atau URL query string.
- Alamat contoh `10.200.0.96/28` merujuk ke subnet privat interconnect RFC 1918 pada template `deploy/`.
- Dokumen terkait di repositori: [docs/DEPLOYMENT_GUIDE.md](../DEPLOYMENT_GUIDE.md), [docs/TROUBLESHOOTING.md](../TROUBLESHOOTING.md), [docs/openapi.yaml](../openapi.yaml), [docs/dev/PRR_SCORECARD_v0.15.1.md](../dev/PRR_SCORECARD_v0.15.1.md), [docs/dev/ONCALL_ESCALATION_MATRIX.md](../dev/ONCALL_ESCALATION_MATRIX.md), dan [docs/SPARKVE_SECURITY_ARCHITECTURE.md](../SPARKVE_SECURITY_ARCHITECTURE.md).
