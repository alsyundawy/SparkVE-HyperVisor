# 05 — Virtual Machines: KVM/QEMU, Cloud-Init, Windows & VFIO

## 1. Fungsi & Kapan Dipakai

Bab ini mencakup provisioning VM KVM/QEMU via `go-libvirt`, injeksi konfigurasi Cloud-Init (NoCloud), validasi hotplug QMP dan rantai snapshot, penerapan **Windows Profiles (`A`-`L`)** dengan guard Secure Boot/vTPM 2.0, serta persiapan PCI/GPU passthrough (VFIO/IOMMU).

## 2. Prasyarat & RBAC

- Node host aktif dalam mode `KVM ONLINE` (`/dev/kvm` dan `/run/libvirt/libvirt-sock` dapat diakses user `sparkve`).
- Paket `qemu-system-x86`, `qemu-utils`, `libvirt-daemon-system`, `ovmf`, `swtpm`, dan `cloud-image-utils` terpasang.
- Untuk VM Windows modern (`win11-26h2`, `win11-24h2`, `win2025`), paket `ovmf` dan `swtpm` wajib tersedia serta tidak boleh di-downgrade diam-diam.
- RBAC: `vm:read` (lihat), `vm:create` (buat / Cloud-Init / `domain-xml` / `qemu-args`), `vm:operate` (start/stop/reboot/suspend/resume/snapshot/console-ticket/hotplug), `vm:delete` (hapus).

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Instances** (`#instances`) untuk melihat daftar VM, status daya, resource, dan aksi lifecycle.
2. Klik deploy untuk membuka **Deploy VM Modal** (`27-deploy-vm-modal.png`) — dilengkapi pratinjau boot logo ASCII/SeaBIOS BMP (`GET /api/meta/boot-logo`), generator Cloud-Init, serta pratinjau argumen QEMU.
3. Buka **GOVERNANCE → Windows Profiles** (`#windows`) untuk melihat **12 profil workload (`A`-`L`)** (`GET /api/windows/profiles`, selaras antara `api/windows_profiles.go` dan `src/data/windowsProfiles.ts`). Secara terpisah, validator **`POST /api/windows/profiles/validate`** (`internal/winprofile/guard.go`) menerapkan **8 guardrail keamanan OS (`A`-`H`)** pada tabel di bawah.
4. Buka **MAIN MENU → Snapshots** (`#snapshots`) untuk kebijakan snapshot dan rollback.
5. Gunakan konsol VM melalui panel konsol bertab: **Serial (`xterm.js` WS)** (`Sec-WebSocket-Protocol: binary`, `SPARKVE_SERIAL_TARGET`), **VNC**, atau **SPICE** (tiket satu kali → `/api/instances/{id}/console/ws` atau unduh descriptor LF-only `.vv` via `GET /api/instances/{id}/console/virt-viewer?kind=spice|vnc`, fail-closed HTTP `503` bila `SPARKVE_{SPICE,VNC}_{HOST,PORT}` belum diset). Untuk konsol server/host, **Terminal** menyediakan **Snippets Drawer** (`42` snippet bawaan lintas `7` kategori + CRUD `localStorage` + ekspor/impor JSON), kontrol ukuran font `11–18px`, copy/paste/unduh transkrip `.txt`, fullscreen, timer sesi, dan reconnect.

| Profile | OS ID | UEFI | Secure Boot | vTPM 2.0 | Rekomendasi NIC / Disk | Catatan |
| --- | --- | --- | --- | --- | --- | --- |
| `A` | `win11-26h2`, `win11-24h2` | Wajib | Wajib | Wajib | `virtio-net-pci` / `virtio-scsi` | Hyper-V enlightenments aktif |
| `B` | `win10-22h2` | Wajib | Wajib | Opsional | `virtio-net-pci` / `virtio-scsi` | EOL warning: isolasi VLAN |
| `C` | `win2025` | Wajib | Wajib | Wajib | `virtio-net-pci` / `virtio-scsi` | Hyper-V enlightenments aktif |
| `D` / `E` | `win2022`, `win2019` | Wajib | Wajib | Opsional | `virtio-net-pci` / `virtio-scsi` | Standar server modern |
| `F` | `win2016` | Wajib | Opsional | Opsional | `virtio-net-pci` / `virtio-scsi` | Extended support: isolasi VLAN |
| `G` | `win2012r2-legacy` | Opsional | Opsional | Opsional | `e1000e` / `sata` | EOL: air-gap/ACL, utamakan NetKVM |
| `H` | `win7-legacy` | Opsional | Opsional | Opsional | `e1000` / `sata` | EOL: isolasi ketat (`CVE-2026-144214`) |

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
sparkve-cli vms
sparkve-cli vm start <VM_ID>
sparkve-cli vm stop <VM_ID>
sparkve-cli vm force-stop <VM_ID>
sparkve-cli vm reboot <VM_ID>
sparkve-cli vm suspend <VM_ID>
sparkve-cli vm resume <VM_ID>
sparkve-cli vm delete <VM_ID>
sparkve-cli vfio-xml 0000:<BUS>:<DEV>.<FN>
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/instances`, `GET /api/instances/{id}` | `vm:read` | Inventaris & detail VM |
| `POST /api/instances`, `POST /api/instances/cloudinit` | `vm:create` | Deploy VM & Cloud-Init NoCloud ISO |
| `PUT /api/instances/{id}`, `POST /api/instances/{id}/action` | `vm:operate` | Ubah konfigurasi & aksi lifecycle |
| `POST /api/instances/{id}/console-ticket`, `GET /api/instances/{id}/console/ws` | `vm:operate` / ticket | Tiket & relay WebSocket konsol VM (`binary` subprotocol, `SPARKVE_{SERIAL,VNC,SPICE}_TARGET`) |
| `GET /api/instances/{id}/console/virt-viewer?kind=spice\|vnc` | `vm:operate` | Unduh descriptor LF-only `virt-viewer` (`.vv`), fail-closed `503` bila host/port belum diset |
| `POST /api/instances/{id}/qga` | `vm:read` | Kueri QEMU Guest Agent |
| `POST /api/instances/hotplug/validate`, `.../snapshots/validate-chain` | `vm:operate` / `vm:read` | Validasi hotplug QMP & rantai snapshot |
| `POST /api/instances/{id}/snapshots/{snapId}/rollback` | `vm:operate` | Rollback snapshot |
| `POST /api/windows/profiles/validate`, `POST /api/windows/domain-xml` | `cluster:read` / `vm:create` | Validasi guard Windows & buat domain XML |
| `GET /api/host/iommu-check`, `POST /api/host/vfio-xml` | `cluster:read` | Cek IOMMU group & XML VFIO (`hideRom: true`) |
| `GET /api/catalog/virtio-win` | `cluster:read` | Katalog ISO driver VirtIO Windows |

## 5. Dampak Host / Cluster / DB

- Pembuatan VM menulis disk ke storage pool (mis. `/var/lib/sparkve/` atau `/sparkve-zfs/`), seed Cloud-Init ke `/var/lib/sparkve/cloudinit`, NVRAM OVMF ke `/var/lib/sparkve/nvram`, serta metadata ke tabel `vms` (mendukung `qcow2`, `raw`, `rbd`, `vmdk`).
- Guard `winprofile.Validate` menolak keras penonaktifan UEFI/Secure Boot/vTPM 2.0 pada profil yang mewajibkannya dan memberi peringatan VLAN terisolasi (`vlan > 0`) untuk OS legacy/EOL.
- `e1000` pada profil `H` (`win7-legacy`) ditandai rentan terhadap QEMU PHY loopback UAF (`CVE-2026-144214`); wajib isolasi VLAN ketat dan migrasi ke NetKVM/`virtio-net-pci` setelah setup.
- Setelah upgrade paket QEMU host, lakukan **cold stop/start** (bukan sekadar reboot dalam guest) agar proses QEMU memuat binary baru (`G.6 #10`).

## 6. Troubleshooting & Rollback

- **Error `vfio-xml` / passthrough gagal**: cek `GET /api/host/iommu-check`, pastikan IOMMU aktif di BIOS/kernel (`intel_iommu=on` / `amd_iommu=on`) dan seluruh device di IOMMU group tidak sedang dipakai host.
- **Guest agent (`qga`) tidak merespons**: pastikan paket `qemu-guest-agent` berjalan di dalam VM dan channel virtio-serial terdefinisi.
- **Rollback VM bermasalah**: gunakan `POST /api/instances/{id}/snapshots/{snapId}/rollback` atau kembalikan dari arsip backup `SPKVBKP2` bila rantai snapshot rusak.
