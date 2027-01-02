# 14 — Upgrade Rolling, Kernel `7.3.x` LTS & Maintenance Host

## 1. Fungsi & Kapan Dipakai

Bab ini mengatur prosedur pembaruan terkontrol paket hypervisor, control plane (`sparkve-hypervisor`), kernel `7.3.x` LTS (Zabbly atau `custom-korg-pve-7.3-lts`), dan OpenZFS `2.4.x`. Pembaruan otomatis **dilarang** untuk stack hypervisor agar mencegah *version skew* dan reboot tak terduga (`G.4 #5`).

## 2. Prasyarat & RBAC

- Pasang `/etc/apt/apt.conf.d/50unattended-upgrades-sparkve` (`Automatic-Reboot "false"`, blacklist `^linux-`, `^qemu-`, `^libvirt-`, `^openzfs`, `^zfs-`, `^corosync`, `^etcd`, `^patroni`, `^ceph-`, `^keepalived`, `^postgresql-`, `^openvswitch-`, `^frr`, `^ifupdown2`, `^sparkve-hypervisor`).
- Verifikasi backup PostgreSQL (`sparkve-pg-backup.sh --restore-test`) dan backup off-host sebelum maintenance.
- Untuk cluster 3-node, jadwalkan **rolling upgrade berurutan** (node terakhir → primer, mis. `node3 → node2 → node1`).
- RBAC: cek update `cluster:read`; buat rencana upgrade & toggle maintenance `cluster:manage`.

## 3. Langkah GUI (UI Aktual)

1. Buka **OPERATIONS → Cluster** (`#cluster`) → tinjau panel **System Updates** dan **Rolling Upgrade Plan**.
2. Buka **OPERATIONS → Cluster Ops** (`#cluster-ops`) → aktifkan **Node Maintenance Controls** pada node target sebelum drain/reboot.
3. Pantau `Desired vs Observed Drift` dan konfirmasi kesehatan seluruh layanan setelah node kembali online.

## 4. Langkah CLI (`sparkve-cli`), Workflow Kernel & HTTP API

```bash
sparkve-cli pending-updates

# Periksa rencana upgrade via API
curl -fsS -X POST "https://<SERVER_NAME>/api/cluster/upgrade/plan" \
  -H "Authorization: Bearer ${SPARKVE_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"nodes":["<NODE3>","<NODE2>","<NODE1>"]}'

# Verifikasi integritas artefak release sebelum instalasi
./deploy/packaging/verify-release.sh <ARTIFACT_DIR>
sudo dpkg -i <ARTIFACT_DIR>/sparkve-hypervisor_<VERSION>_amd64.deb
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/system/updates`, `GET /api/system/updates/pending` | `cluster:read` | Status pembaruan APT (read-only) |
| `POST /api/cluster/upgrade/plan` | `cluster:manage` | Buat rencana rolling upgrade |
| `POST /api/nodes/{id}/maintenance` | `cluster:manage` | Aktifkan/nonaktifkan maintenance node |

## 5. Dampak Host / Cluster / DB

- **Kernel kustom (`build-kernel.yml`)**: membangun `linux-7.3.x` LTS (`7.3.11-sparkve-alsyundawy`, run `53262739565`) dari `kernel.org` dengan verifikasi `sha256sums.asc` + GPG (`torvalds`/`gregkh`/`autosigner`), patch **GPL-2.0** terkurasi yang wajib memiliki `Signed-off-by:` (menolak `*Revert-UBUNTU-SAUCE*`), dukungan MBR/GPT/EFI (`MSDOS_PARTITION`, `EFI_PARTITION`, `EFI`, `MICROCODE`, `RD_ZSTD`), konsol UEFI (`FB_EFI`, `DRM_SIMPLEDRM`, `DRM_VMWGFX`, `DRM_AST`, `DRM_MGAG200`), driver bare-metal Dell `Rx1x`+ dan HPE `Gen7`+ (`MEGARAID_SAS`, `MPT3SAS`, `HPSA`, `SMARTPQI`, `BNX2X`, `BNXT`, `TIGON3`, `QEDE`, `MLX5_CORE`, `IPMI_*`, `HP_ILO`, `DELL_SMBIOS_*`, `EDAC_*`), Kconfig hardening (`THP=madvise`, `DEFAULT_GOV_PERFORMANCE`, `DEFAULT_SECURITY_APPARMOR`, `LOCKDOWN`, `MODULE_SIG_SHA512`, `CONFIG_RUST=n`), serta kompilasi native OpenZFS (`zfs.ko`/`spl.ko`). Kontainer LXC berbagi kernel host sehingga pembaruan kernel host mengharuskan reboot host.
- **Pemisahan lisensi (`I8`)**: patch kernel GPL-2.0 terpisah total dari binary pure-Go control plane `sparkved`/`sparkve-cli`/`sparkved-helper`.
- **Aturan cold restart QEMU (`G.6 #10`)**: setelah upgrade paket `qemu-*`, wajib lakukan **cold stop/start** seluruh VM yang berjalan agar proses QEMU lama diganti binary terpatch.
- **Pinning kernel & ESP**: pin `7.3.*` mencegah lompatan tak sengaja ke `7.4*`; setiap kernel baru otomatis menjalankan `zz-sync-esp` untuk menyalin ESP ke disk mirror kedua.
- **Kdump opsional (`G.4 #6`)**: konfigurasi crash dump host tersedia di `deploy/kdump/kdump-tools.default`.

## 6. Troubleshooting & Rollback

- **Node gagal boot setelah upgrade kernel**: pilih entri GRUB fallback **stock signed Debian kernel** (atau boot dari Disk 2 `ZFS mirror`), periksa `journalctl -b -1`, lalu tahan paket kernel bermasalah via `apt-mark hold`.
- **Boot gagal karena MOK/Secure Boot**: pastikan workflow dijalankan dengan `sign_mok=true` menggunakan `MOK_SIGNING_KEY` dan `MOK_SIGNING_CERT` atau gunakan kernel Debian tertanda tangan.
- **Migrasi DB atau `.deb` bermasalah**: rollback ke `.deb` versi sebelumnya setelah memastikan kompatibilitas skema (`migrations/*.down.sql` hanya dijalankan setelah snapshot `pg_dump` segar).
