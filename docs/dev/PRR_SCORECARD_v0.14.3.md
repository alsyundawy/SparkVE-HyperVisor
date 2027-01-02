# SparkVE-HyperVisor `v0.14.3` — Google SRE Production Readiness Review (PRR) Scorecard

- **Release Target:** `v0.14.3` *(supersedes immutable historical snapshots [`PRR_SCORECARD_v0.14.0.md`](PRR_SCORECARD_v0.14.0.md), [`PRR_SCORECARD_v0.14.1.md`](PRR_SCORECARD_v0.14.1.md), and [`PRR_SCORECARD_v0.14.2.md`](PRR_SCORECARD_v0.14.2.md), preserved untouched)*
- **Live Cluster Baseline:** `node3 → node2 → node1.example.com` running **`v0.14.3`** on custom kernel **`7.3.11-sparkve-alsyundawy`** (`LSM=lockdown,capability,yama,apparmor`, OpenZFS `2.4.5` DKMS MOK-signed, `vmw_pvscsi`, `vmxnet3`, `kvm_intel`, AppArmor **`enforce`** on both `sparkved` and `sparkved-helper` with `APPARMOR_ZERO_DENIALS_POSTBOOT`, PostgreSQL `17.12` `0001`–`0004`, Corosync `3/3`, `etcd 3/3`, Ceph `3/3` MON/OSD)
- **Companion ISO/Kernel Release:** [`v0.14.3-iso.1`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso.1) (`15` assets, `build-iso.yml` run `53245310026`, `7/7` `success`, including `sparkve-debian-trixie-v0.14.3-amd64.iso` and `sparkve-debian-forky-v0.14.3-amd64.iso`)
- **Audit Date:** `2027-01-02`

## 1. `v0.14.2` → `v0.14.3` Closures (Empirically Verified Live)

| Former Open Item | Status (`v0.14.3`) | Live / Repository Evidence |
| --- | --- | --- |
| `sparkved-helper` 6 gated stubs (`sdn.apply`, `lxc.exec`, `lxc.usernsexec`, `virtv2v.run`, `storage.mount`, `apt.apply`) | **CLOSED (Code + Live)** | Implemented in [`backend-go/cmd/sparkved-helper/handlers.go`](../../backend-go/cmd/sparkved-helper/handlers.go) with zero `NOT_CONFIGURED` stubs (`os.OpenRoot`, shell/interpreter blocking, WireGuard `0600` + hook rejection, `suid`/`dev` mount rejection, `virt-v2v` URI scheme allowlist, `SPARKVE_HELPER_ENABLE_APPLY=1` opt-in). Verified **`18/18` live RPC checks (`HELPER_SMOKE_FAILS=0`)** across `node3`, `node2`, and `node1` under AppArmor `enforce`, plus live `apt.apply update` (`ok=true`) and `lxc.exec info` invocation. |
| Missing helper host CLIs (`ifupdown2`, `nfs-common`, `wireguard-tools`) & optional CLI verification | **CLOSED (Live)** | Installed `ifupdown2`, `nfs-common`, and `wireguard-tools` across `node3`, `node2`, and `node1` (`ifreload -a -n` exit `0`). Confirmed `docker`, `podman`, `vagrant`, `kubectl`, `govc`, `virt-v2v`, `nft`, `smartctl`, `ovs-vsctl`, `vtysh`, `dnsmasq`, and `lxc-*` are all installed on all 3 nodes. |
| AppArmor `enforce` mode (`sparkved` + `sparkved-helper`) | **CLOSED (Live)** | Profiles [`usr.local.bin.sparkved`](../../deploy/apparmor/usr.local.bin.sparkved) and [`usr.local.bin.sparkved-helper`](../../deploy/apparmor/usr.local.bin.sparkved-helper) hardened via empirical audit denials, loaded via `apparmor_parser -r -W` in **`enforce`** mode on `node3`, `node2`, and `node1` (`APPARMOR_ZERO_DENIALS_POSTBOOT`). |
| Live cluster kernel swap (`7.3.11-zabbly+` → `7.3.11-sparkve-alsyundawy`) | **CLOSED (Live)** | Fixed missing kernel symbols in [`.github/workflows/build-kernel.yml`](../../.github/workflows/build-kernel.yml) caught during pre-boot inspection (`CONFIG_VMWARE_PVSCSI`, `OVERLAY_FS`, `DM_THIN_PROVISIONING`, `VXLAN`, `GENEVE`, `WIREGUARD`, `TUN`, `VHOST_VSOCK`, `NF_TABLES_*`, `USER_NS`, `BPF_SYSCALL`, `CGROUP_BPF`, `SECURITY_APPARMOR`, `SECURITY_YAMA`, `SECURITYFS`, `SECCOMP_FILTER`, `CFS_BANDWIDTH`, `BRIDGE_VLAN_FILTERING`) plus CI assertions. Rolled out `node3 → node2 → node1` with `grub-reboot` validation first, then pinned `GRUB_DEFAULT` (`7.3.11-zabbly+` retained as fallback). |
| `sparkved-helper.service` env override drop-in | **CLOSED (Code + Live)** | Added `EnvironmentFile=-/etc/sparkve/sparkved-helper.env` to [`deploy/systemd/sparkved-helper.service`](../../deploy/systemd/sparkved-helper.service); deployed `0600 root:root` on all 3 nodes with `SPARKVE_HELPER_ENABLE_APPLY=1`. |

## 2. Honestly Open External / Major Gates

| Gate | Status | Verified Empirical Reason |
| --- | --- | --- |
| **Ceph `18.2.7` Reef Upgrade** | `EXTERNAL_GATE` | Empirically probed `download.ceph.com` from `node3`: `debian-squid/trixie` (`19.2`) → **HTTP `404`**, `debian-tentacle/trixie` (`20.2`) → **HTTP `404`**, `debian-umbrella/trixie` (`21.2.2`) → HTTP `200` (CPU supports `x86-64-v3`). Skipping Reef `18.2` directly to Umbrella `21.2` is unsupported by Ceph; requires staged containerized `cephadm` migration (`18.2.7 → 20.2.6 → 21.2.2`) in a dedicated maintenance window. |
| **Physical Hardware & Independent GA Gates (`5` remaining)** | `EXTERNAL_GATE` | (1) Third-party penetration test; (2) Bare-metal UEFI/RAID/HBA + HCL certification; (3) Physical BMC/IPMI/Redfish fencing drill; (4) Physical power-loss fault injection; (5) Licensed Microsoft Windows ISOs + live `DiskSpd` scores. |
| **Other Runtime Items** | `OPEN` | Live libvirt TLS migration / `migrate-rbd` (`503`), dirty-bitmap backup/S3/bootable restore (`503`), full Terraform Plugin Framework provider, and standalone `UPS`/NUT + off-host DR RTO/RPO drills. Note: `k3s` server daemon is intentionally not installed on `node1`–`node3` to avoid competing with cluster `etcd` / ports (`kubectl` CLI is installed). |

## 3. Readiness Verdict (`v0.14.3`)

- **3-Node Lab / Internal Cluster (`node1`–`node3`):** **GO (Live Verified)** — `v0.14.3`, custom `7.3.11-sparkve-alsyundawy` kernel, AppArmor `enforce`, `18/18` live helper RPC checks, `0` CVEs, `0` CodeQL alerts.
- **`v1.0.0` Enterprise / Regulated GA:** **NO-GO (`6` `EXTERNAL_GATE` open above, including staged Ceph `18.2 → 20.2 → 21.2` migration).**
