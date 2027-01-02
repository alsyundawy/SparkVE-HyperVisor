# 06 — Container LXC Unprivileged & Confinement

## 1. Fungsi & Kapan Dipakai

Gunakan LXC unprivileged untuk workload Linux ringan dengan isolasi namespace UID/GID tanpa overhead emulasi perangkat keras penuh. SparkVE memvalidasi confinement rootfs dengan `os.OpenRoot`, membatasi entri mount yang diizinkan, serta memverifikasi mapping `subuid`/`subgid` sebelum impor arsip container.

## 2. Prasyarat & RBAC

- Paket `lxc`, `uidmap` (`newuidmap`/`newgidmap`), dan kernel dengan cgroup v2 serta user namespaces aktif.
- File `/etc/subuid` dan `/etc/subgid` memiliki rentang mapping unprivileged yang valid (diverifikasi oleh `ValidateCTDefaultSubIDMaps` / `ValidateCTUnprivilegedUIDMap`).
- RBAC: baca daftar container `cluster:read`; pratinjau perintah / operasi mutasi `cluster:manage`.

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Images** (`#images`) untuk menginspeksi arsip template CT sebelum digunakan (`POST /api/images/inspect-ct`).
2. Gunakan panel **Terminal** (`#terminal`) atau **Cluster Ops** (`#cluster-ops`) untuk memeriksa kesiapan runtime host dan perintah LXC hasil validasi tanpa eksekusi shell liar.
3. Pantau telemetri container dan resource pada **MAIN MENU → Monitoring** (`#reports`).

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
sparkve-cli lxc-list
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/lxc/containers` | `cluster:read` | Daftar container LXC live dari host (`lxc-ls` / `lxc-info`) |
| `POST /api/lxc/command-preview` | `cluster:manage` | Membangun pratinjau argv LXC yang sudah tervalidasi |
| `POST /api/images/inspect-ct` | `storage:manage` | Inspeksi arsip CT & validasi `subuid`/`subgid` |

Pada host Debian (inspeksi baca-saja):

```bash
lxc-ls --fancy
grep -E '^[a-z0-9_-]+:' /etc/subuid /etc/subgid
```

## 5. Dampak Host / Cluster / DB

- Boundary `internal/lxc/confinement.go` (`OpenContainerRoot`, `ReadRootFSFile`, `ValidateMountEntry`) menolak path traversal, symlink escape, serta bind-mount direktori host sensitif.
- Profil AppArmor `sparkved` hanya mengizinkan `lxc-info` dan `lxc-ls` (`ix`). Binary mutasi (`lxc-start`, `lxc-stop`, `lxc-copy`, `lxc-destroy`, `lxc-attach`, `lxc-usernsexec`, `newuidmap`, `newgidmap`) berada pada boundary `sparkved-helper`.
- Status aktual (`v0.15.1`): metode RPC `lxc.exec` dan `lxc.usernsexec` pada `sparkved-helper` telah diimplementasikan penuh (`start`/`stop`/`freeze`/`unfreeze`/`snapshot`/`info`, blocklist shell/interpreter, validasi `uidMap`/`gidMap`, path absolut tanpa `/tmp`/`NUL`, `os.OpenRoot`) dengan opt-in `SPARKVE_HELPER_ENABLE_APPLY=1` (`APPLY_DISABLED` bila nonaktif, `BINARY_MISSING` bila binary LXC tidak terpasang). Terverifikasi live (`lxc.exec info` + `16` metode allowlist / `18` smoke check) di bawah AppArmor `enforce`.
- Skema rollup PostgreSQL (`metric_rollups_{5m,1h,1d}`) sudah mendukung `scope='ct'`, dan `backup_jobs`/`backup_archives` mendukung `guest_kind='ct'`.

## 6. Troubleshooting & Rollback

- **Daftar LXC kosong atau `BINARY_MISSING`**: pastikan paket `lxc` terpasang dan `/var/lib/lxc` dapat diakses oleh helper.
- **Impor arsip CT ditolak validasi subuid/subgid**: periksa konsistensi rentang UID/GID antara `/etc/subuid` dan `/etc/subgid`, lalu ulangi `POST /api/images/inspect-ct`.
- **Operasi `lxc.exec` mengembalikan `APPLY_DISABLED`**: pastikan `/etc/sparkve/sparkved-helper.env` menetapkan `SPARKVE_HELPER_ENABLE_APPLY=1` dan restart `sparkved-helper`. Untuk intervensi darurat dari konsol `root`, gunakan `lxc-attach` dengan tetap mencatat tindakan pada log perubahan.
