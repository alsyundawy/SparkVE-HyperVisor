# SparkVE — Competitor Feature Parity Matrix

**Version:** `0.14.3` · **Reference Date:** `2027-01-02`

**Benchmarks:**

- **Proxmox VE 9.3** (Debian 13 Trixie base, QEMU/KVM, LXC, Corosync, Ceph, PBS)
- **VMware vSphere 9.1 / VCF 9.1** (ESXi, vCenter, DRS, vMotion, vSAN, NSX; `ESXi 8.0` EoGS Oct 11, 2027)
- **Citrix XenServer 9** (XAPI, Xen, resource pools, Windows PV drivers, MCS/PVS)

> **Policy:** Benchmark products define functional targets only. SparkVE implements equivalent capabilities exclusively with documented open-source components (KVM, QEMU, libvirt, OVMF, swtpm, VirtIO, ZFS, LVM, Ceph, Corosync, etcd/Raft, PostgreSQL, Open vSwitch, FRR). No proprietary code, trademarks, or protocols are copied. Status legend: `VERIFIED`, `PARTIAL`, `EXTERNAL`.

| Capability Area | Proxmox VE 9.3 | VMware vSphere 9.1 / VCF 9.1 | Citrix XenServer 9 | SparkVE Open-Source Implementation | Status (`v0.14.3`) |
| --- | --- | --- | --- | --- | --- |
| Bare-metal host OS | Debian 13 | ESXi | Xen dom0 | Debian `13`/`14` + `build-{iso,kernel}.yml` (`7.3.11-sparkve-alsyundawy`, run `53262739565`, Dell `Rx1x`+/HPE `Gen7`+) + `publish-iso-release.yml` (`v0.14.3-iso.1`, `15` assets) | `PARTIAL` (`EXTERNAL` physical boot cert) |
| Hypervisor engine | QEMU/KVM | VMkernel | Xen | Pure-Go `go-libvirt` + `libvirt 12.9.0` + `QEMU 11.1.4` | `VERIFIED` (core KVM live) |
| Linux containers | LXC (native) | Pod/Supervisor | N/A | Separate `internal/lxc/` (`ADR-005`, never QEMU) + `GET /api/lxc/containers` | `PARTIAL` (daemon start/stop pending) |
| Central management | Web UI / API | vCenter Server | Pool Coordinator | Single-binary `sparkved` (Gin `v1.13.0`, RFC 9457, in-process `internal/agent/`) + embedded React 19 + Tailwind v4 + Font Awesome `7.3.1` UI + SuperAdmin PTY WS terminal | `VERIFIED` |
| Multi-node quorum | Corosync + QDevice | vSphere HA | Pool HA | Corosync `3.1.9` (`3/3`) + etcd `3.7.5` (`3/3`) + `internal/cluster/lease.go` + `PUT /api/cluster/desired-state/{id}` | `PARTIAL` (QDevice host pending) |
| Host fencing | Watchdog / STONITH | Host Isolation / HA | HA Heartbeat | `internal/fence/fence.go` (IPMI argv, watchdog, Redfish HTTPS w/ `env:` allowlist + SSRF guard) | `EXTERNAL` (engine complete; needs physical BMC) |
| Live migration | QEMU migrate | vMotion | XenMotion | `internal/migrate/{preflight,exec}.go` (TLS-only `qemu+tls://` preflight/argv) | `PARTIAL` (live stream returns `503`) |
| Storage migration | Online move disk | Storage vMotion | Storage XenMotion | `rbd cp` argv preview (`internal/migrate/exec.go`) | `PARTIAL` (`migrate-rbd` returns `503`) |
| Dynamic scheduling | CRS / Dynamic Load Balancer | DRS | Workload Balancing | `internal/drs/advisor.go` (`GET /api/cluster/drs/recommendations`, advisory-first) | `VERIFIED` (advisory mode) |
| Fault Tolerance | N/A (HA restart) | vSphere FT (lockstep) | N/A | Honest policy only (`HA Restart != vSphere FT`, `ADR-008`) | Not claimed |
| Distributed storage | Ceph RBD / CephFS | vSAN | Shared SR | OpenZFS `2.4.5` + Ceph `18.2.7` RBD CRUD + streaming `512 MiB` ISO upload | `VERIFIED` (ZFS/RBD/ISO live) |
| SAN / Multipath | iSCSI / FC / multipathd | VMFS / NVMe-oF | iSCSI / FC SR | `internal/smart/{probe,san_probe}.go` (`GET /api/{host/smart,storage/discovery}`) | `PARTIAL` (mount lifecycle pending) |
| SDN / Overlay | SDN (VXLAN/EVPN/VRF) | NSX DVS / DFW | Open vSwitch | `internal/netapply/{tx,diff}.go`, `internal/sdn/{sdn,probe}.go`, scoped `sparkve_firewall` | `PARTIAL` (netlink apply/rollback pending) |
| Windows optimization | VirtIO-win + Hyper-V | VMware Tools / PVSCSI | Xen PV drivers | Profiles A–L + `internal/winprofile/{guard,domain_xml}.go` + VirtIO-Win `0.1.302` + DiskSpd harness | `EXTERNAL` (needs licensed Windows ISO) |
| Secure Boot + vTPM | OVMF + swtpm | vTPM 2.0 + KMS | UEFI SB + vTPM | `internal/winprofile/domain_xml.go` + `internal/kvm/qemu.go` (`smm=on`, `tpm-crb`) | `VERIFIED` (XML/argv spec) |
| Backup & DR | Proxmox Backup Server | VADP ecosystem | VM Export / Snapshot | `SPKVBKP2` (`SPKVBKP1` compat) + `POST /api/backups/swtpm/package` + host-config backup script/timer + GFS prune | `PARTIAL` (dirty-bitmap/S3/DR drill pending) |
| Enterprise IAM | PAM / LDAP / OIDC / TFA | SSO / SAML / OIDC | AD / RBAC | PBKDF2/scrypt, Bearer SHA-256, RBAC/ABAC, TOTP store + rate limit, OIDC/SAML/LDAP core, atomic `os.OpenRoot` CRL | `PARTIAL` (persistent IdP/WebAuthn pending) |
| Audit integrity | Text/task logs | Event/Audit stream | Audit log | SHA-256 hash chain + anchor + PG `0003` trigger + full 9-table write-through + `MaxAuditIDSeq` fix + RFC 5424 SIEM export | `VERIFIED` |
| Observability & SRE | RRD graphs | vRealize / vCenter Perf | Performance metrics | `111` distinct `sparkve_*` metrics, `29` runbook-linked alerts, `42` Grafana panels, Dual-Plane SLA v2, `9/9` `opsanalytics/*` | `VERIFIED` (live firing drill pending) |
| Cross-hypervisor import | VMA / CT `vzdump` | OVF / OVA / VMDK | XVA | Native Go `.vma` inspector + `v0.13.0` `internal/vmimport/` VMDK/OVA/CT inspector (`os.OpenRoot`, anti-XXE, zip-slip safe) | `PARTIAL` (end-to-end conversion exec pending) |
| Automation | API / Terraform / Ansible | PowerCLI / Terraform | xe CLI / SDK | OpenAPI `3.1.0` (`version: "0.14.3"`, `138` paths / `163` ops), `sparkve-cli` (`29` commands / `28` excl. `version`, live `lock force-unlock`), TF starter, Ansible (`13`/`14`) | `PARTIAL` (full TF provider binary pending) |
