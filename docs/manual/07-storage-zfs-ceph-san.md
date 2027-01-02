# 07 — Storage: Local, OpenZFS, Ceph RBD/CephFS & SAN

## 1. Fungsi & Kapan Dipakai

Bab ini mengelola seluruh pool penyimpanan VM/CT, image ISO, dan target backup. Skema `storage_pools` (`0004_enterprise_iam_and_tasks.sql`) mendukung tipe: `Local`, `Ceph-RBD`, `CephFS`, `NFS`, `ZFS`, `LVM-thin`, `iSCSI`, `FC`, `NVMe-oF`, `cifs`, `smb`, `btrfs`, `s3`, dan `pbs`, lengkap dengan kolom `content_types`, `prune_policy`, `max_protected_backups`, `node_scope`, dan `shared`.

## 2. Prasyarat & RBAC

- Paket sesuai backend: `zfsutils-linux` (OpenZFS 2.4), `open-iscsi` + `multipath-tools` (SAN), `ceph` / `rbd` (Ceph HCI).
- Untuk **Ceph baru di produksi**: jangan deploy Ceph Reef `18.2` (EOL) untuk instalasi baru; rencanakan jalur upgrade sekuensial `18.2 → Tentacle 20.2 → Umbrella 21.2` sesuai peringatan `cluster promote`.
- RBAC: baca/probe `cluster:read`; buat/ubah/hapus pool, RBD image, dan validasi SAN `storage:manage`.

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Storages** (`#storage`) untuk mendaftarkan pool, menjalankan validasi/probe konektivitas, serta melihat kapabilitas backend.
2. Buka **MAIN MENU → Images** (`#images`) untuk unggah ISO streaming (batas default proxy Nginx `/api/images/upload` `512m` sesuai `SPARKVE_MAX_UPLOAD_BYTES`, `proxy_request_buffering off`) dan mengelola template Cloud-Init.
3. Buka **MAIN MENU → Ceph Monitor** (`#ceph-monitor`) untuk kesehatan cluster Ceph dan **Ceph Management** (`#ceph-management`) untuk rencana OSD/pool serta manajemen RBD image.

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
sparkve-cli storages
sparkve-cli storage-discovery
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/storages`, `GET /api/storages/capabilities`, `GET /api/storage/discovery` | `cluster:read` | Inventaris pool, kapabilitas, & discovery host |
| `POST /api/storages/validate`, `POST /api/storages/{id}/probe` | `storage:manage` / `cluster:read` | Validasi definisi & probe liveness pool |
| `POST/PUT/DELETE /api/storages`, `/api/storages/{id}` | `storage:manage` | CRUD pool penyimpanan |
| `GET/POST/DELETE /api/storages/{id}/rbd-images[/{imageName}]` | `cluster:read` / `storage:manage` | Daftar, buat, dan hapus RBD image via helper |
| `GET /api/ceph/status`, `GET /api/ceph/plans`, `POST /api/ceph/actions`, `POST/DELETE /api/ceph/plans` | `cluster:read` / `storage:manage` | Status, rencana, dan aksi Ceph |
| `POST /api/storage/san/validate` | `storage:manage` | Validasi parameter iSCSI/FC/NVMe-oF |
| `GET/POST/PUT/DELETE /api/cloudinit-templates` | `cluster:read` / `storage:manage` | Template Cloud-Init |

## 5. Dampak Host / Cluster / DB

- **`sparkved-helper` untuk Ceph**: membaca `/etc/ceph/**` hanya di helper (bukan `sparkved`). `ceph.rbd` memverifikasi keberadaan pool via `ceph osd pool ls`, menolak penghapusan image berstatus `protected` atau sedang terkunci (`CONFLICT`), dan mengembalikan `NOT_CONFIGURED` untuk `export-diff` yang belum terkonfigurasi.
- **Tuning OpenZFS (`G.4 #2`, `G.6 #4`)**: batasi ARC di `/etc/modprobe.d/zfs.conf` (`options zfs zfs_arc_max=<ZFS_ARC_MAX_BYTES>` lalu `update-initramfs -u -k all`), aktifkan `zpool set autotrim=on <POOL_NAME>`, `zfs-scrub-monthly@<POOL_NAME>.timer`, dan `fstrim.timer`.
- **Dual boot disk**: setiap perubahan kernel/initramfs memicu `/etc/kernel/postinst.d/zz-sync-esp` untuk menyalin ESP utama ke ESP kedua (`MIN_ESP_MIB=1024`).

## 6. Troubleshooting & Rollback

- **`CEPH_UNAVAILABLE` / `NOT_CONFIGURED`**: pastikan paket `ceph`/`rbd` terpasang dan keyring di `/etc/ceph/` terbaca oleh `sparkved-helper` (`root`).
- **Hapus RBD ditolak (`CONFLICT`)**: lepas lock atau unprotect snapshot RBD terkait sebelum menghapus image.
- **Space menipis / latency disk tinggi (`> 50 ms`)**: jalankan `fstrim`, periksa `zpool status` & `smartctl` melalui `sparkve-cli smart`, dan hindari menghapus pool yang masih dirujuk `backup_jobs.fleecing_storage_id`.
