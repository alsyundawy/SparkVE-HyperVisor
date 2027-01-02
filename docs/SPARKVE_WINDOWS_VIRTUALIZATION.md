# SparkVE — Windows Virtualization Optimization Engine

**Reference Date:** `2027-01-03` · **Version:** `0.15.1`
**Driver Source:** Official Fedora/Red Hat VirtIO-Win (`https://github.com/virtio-win/virtio-win-pkg-scripts`, catalog `0.1.302` — 9 driver families: `viostor`, `vioscsi`, `NetKVM`, `Balloon`, `vioserial`, `viorng`, `qxldod`, `virtiofs`, `qemu-ga`).
**Compliance:** SparkVE never distributes Microsoft ISOs, bypasses licensing/activation, or injects unsigned Windows drivers.

## 1. Software Status vs External Qualification

- **Complete in `v0.14.3` (`VERIFIED` software engines & harness):**
  - Security downgrade blocker (`backend-go/internal/winprofile/guard.go`, `POST /api/windows/profiles/validate`, UI Security Guard) and `swtpm` vTPM 2.0 NVRAM backup helper + API (`backend-go/internal/backup/swtpm.go`, `POST /api/backups/swtpm/package`, dry-run default, atomic `.spkvbkp2`).
  - Full KVM libvirt domain XML renderer (`backend-go/internal/winprofile/domain_xml.go`, `POST /api/windows/domain-xml`) supporting OVMF Secure Boot (`smm=on`), `swtpm` vTPM 2.0 (`tpm-crb`), Hyper-V enlightenments, VirtIO-Win ISO attach, SMBIOS `manufacturer=SparkVE-HyperVisor`, pure-Go `640×480` BMP boot splash (`internal/bootsplash/`, SeaBIOS `fw_cfg` for non-LXC VMs; `GET /api/meta/boot-logo`), and `org.qemu.guest_agent.0`.
  - VirtIO-Win `0.1.302` SHA-256 verifier (`backend-go/internal/catalog/virtiowin.go`, `GET /api/catalog/virtio-win`).
  - Microsoft DiskSpd benchmark PowerShell harness (`deploy/benchmarks/run-windows-diskspd.ps1`, zero fabricated scores).
- **Remaining (`[E] EXTERNAL`):** Profiles A–L and `guestOsPresets.ts` are engineering reference specs. Live Windows guest boot, Secure Boot/vTPM attestation, WHQL driver install, and DiskSpd benchmark scores require a bare-metal KVM host with licensed Microsoft Windows ISOs.

## 2. Profiles A–L Summary

| Code | Profile | Firmware / Security | Disk Controller / Cache / Balloon | Network |
| --- | --- | --- | --- | --- |
| A | Windows Desktop General Purpose | UEFI + Secure Boot + vTPM 2.0 | `virtio-scsi`, `none`, `io_uring`, Balloon ON | VirtIO Net (NetKVM), multiqueue |
| B | Windows 10/11 Performance | UEFI + Secure Boot + vTPM 2.0 + HVCI/VBS | `virtio-scsi` IOThread, `none`, `io_uring`, Discard ON | VirtIO Net, multiqueue = vCPU |
| C | Windows Server General Purpose | UEFI + Secure Boot + vTPM 2.0 | `virtio-scsi`, `none`, `io_uring`, Balloon ON | VirtIO Net, multiqueue |
| D | Windows Server Database | UEFI + Secure Boot + vTPM 2.0 | `virtio-scsi` IOThread, `writethrough`/`none`, **Balloon OFF**, Hugepages | VirtIO Net + vhost-net |
| E | Windows Server Active Directory | UEFI + Secure Boot + vTPM 2.0 | `virtio-scsi`, **`writethrough`** (strict durability), **Balloon OFF** | VirtIO Net |
| F | Windows Server File Server | UEFI + Secure Boot + vTPM 2.0 | `virtio-scsi` IOThread, `none`, Discard ON | VirtIO Net multiqueue / SR-IOV |
| G | Windows Server RDS | UEFI + Secure Boot + vTPM 2.0 | `virtio-scsi` IOThread, `none`, Hugepages | VirtIO Net multiqueue |
| H | Windows Server IIS | UEFI + Secure Boot + vTPM 2.0 | `virtio-scsi`, `none`, `io_uring` | VirtIO Net multiqueue |
| I | Windows Server SQL | UEFI + Secure Boot + vTPM 2.0 | Dedicated `virtio-scsi` queues + IOThread pinning, **Balloon OFF**, NUMA pin | VirtIO Net / SR-IOV |
| J | Windows Developer Workstation | UEFI + Secure Boot + vTPM 2.0 + Nested virt | `virtio-scsi` / NVMe emulation, `none`, Discard ON | VirtIO Net |
| K | Windows GPU Workstation | UEFI + Secure Boot + vTPM 2.0 + VFIO | `virtio-scsi` IOThread, `none`, **Balloon OFF**, NUMA pin | VirtIO Net / SR-IOV |
| L | Windows Legacy Compatibility | SeaBIOS / UEFI (no SB/TPM on Win7/2008R2) | SATA / `ide` fallback → `viostor`, Balloon cautious | `e1000e` legacy non-VirtIO / avoid `e1000` (`CVE-2026-144214`) → NetKVM legacy |

## 3. Legacy & Security Risk Classification

- **Windows 7 SP1 / Server 2008 R2 / 8.1 / Server 2012 / 2012 R2 / Windows 10:** `Windows 10` is marked **`eol-legacy`** and `Windows 11` aligned to **`26H2`**. Legacy guests lacking Secure Boot, vTPM, or active vendor security updates must run isolated behind strict firewall VLANs with explicit operator acknowledgement. Never silently downgrade security defaults for Windows 11 or Server 2025.
- **Legacy `e1000` NIC (`CVE-2026-144214` — PHY loopback UAF):** Emulated Intel PRO/1000 (`e1000`) is affected by a QEMU PHY loopback use-after-free vulnerability. Restrict any legacy guest requiring `e1000` to an air-gapped or strictly ACL-isolated VLAN (`VLAN > 0`), never expose it directly to untrusted networks, verify host QEMU security patches before power-on, and migrate to `virtio-net-pci` (`NetKVM`) once drivers are installed.
- **Legacy non-VirtIO `e1000e` NIC (separate caution):** `e1000e` is a distinct PCIe emulated Intel NIC and is separate from the `e1000` PHY loopback advisory (`CVE-2026-144214`). It still represents legacy non-VirtIO emulation requiring caution, restricted VLAN isolation, and host QEMU patch verification; prefer `NetKVM` (`virtio-net-pci`) for supported Windows guests.
