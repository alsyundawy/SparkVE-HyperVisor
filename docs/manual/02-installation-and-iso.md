# 02 — Instalasi Host, Paket `.deb`, ISO Kustom & Boot Disk Redundan

## 1. Fungsi & Kapan Dipakai

Bab ini dipakai saat provisioning host bare-metal baru Debian 13 (`trixie`, default stabil) atau Debian 14 (`forky`, preview/canary), membangun paket `.deb` yang dapat direproduksi, maupun menyiapkan ISO instalasi otomatis melalui GitHub Actions (100% tanpa build lokal di workstation). Untuk panduan langkah demi langkah mode **Standalone Single-Node** (tanpa Corosync/etcd/Ceph) maupun **Cluster 3-Node**, lihat [docs/DEPLOYMENT_GUIDE.md](../DEPLOYMENT_GUIDE.md).

## 2. Prasyarat & RBAC

- Hardware `amd64` dengan UEFI (disarankan), dua disk boot identik untuk `ZFS mirror` dengan partisi EFI `>= 1 GiB` (`1536 MiB` direkomendasikan) — pool boot `stripe` single-disk dilarang untuk produksi (`G.6 #3`).
- Akses `root` lokal/konsol IPMI saat instalasi; setelah aktif, konfigurasi `/etc/sparkve/sparkved.env` harus tetap `0600 root:root`.
- Untuk workflow `.github/workflows/build-iso.yml` dan `.github/workflows/build-kernel.yml`, diperlukan ruang disk runner `>= 40 GiB` dan secret repositori opsional `APT_SIGN_GPG_KEY`, `MOK_SIGNING_KEY`, serta `MOK_SIGNING_CERT`.

## 3. Langkah GUI (GitHub Actions & Profil Installer GRUB)

1. Untuk **offline pool / ISO & profil firmware**: buka GitHub Actions → **Build SparkVE Debian Custom ISO** (`build-iso.yml`) → pilih `target` (`trixie`, `forky`, atau `both`), `kernel_source` (**`custom-korg-pve-7.3-lts` sebagai default**, `zabbly-7.3-lts`, atau `debian-stock`), **`firmware_profile` (`server-slim` default untuk memangkas blob GPU Radeon/AMDGPU sambil mempertahankan firmware NIC/storage/microcode server + `phanfw.bin`, atau `full-amd-gpu`)**, serta opsi `include_dkms`, `latest_linux_firmware`, dan `sign_mok`. Workflow juga menulis `${SUITE}-iso-size-report.txt` (rincian byte base ISO, setiap `.deb`, `.iso`, `.iso.tar.xz`, `.img`, dan `.img.xz`) dan `${SUITE}-fw-sizes.txt` bila tersedia.
   Catatan: pada target `forky`, pilihan `zabbly-7.3-lts` otomatis fallback ke `custom-korg-pve-7.3-lts`; pada target `trixie` (termasuk `target=both`), `zabbly-7.3-lts` tidak membundel paket `.deb` Zabbly sehingga metadata ISO mencatat fallback `debian-stock` disertai peringatan. Ukuran ISO di atas `1 GiB` terutama berasal dari base `debian-13.8.0-amd64-netinst.iso` (`758 MiB`) / `debian-testing-amd64-netinst.iso` (`940 MiB`) yang sudah terkompresi XZ di upstream; rincian penuh tersedia di `docs/DEPLOYMENT_GUIDE.md`.
2. Saat installer GRUB berjalan, pilih salah satu dari 5 profil yang dihasilkan:
   - `Standalone Mode (Single-Node, 7.3 LTS)` (`sparkve.mode=standalone`)
   - `2-Node Arbiter / Witness Mode` (`sparkve.mode=arbiter`)
   - `Cluster Node Mode (3+ Nodes, 7.3 LTS)` (`sparkve.mode=cluster`)
   - `Safe Mode (Stock Signed Debian Kernel / Secure Boot)` (`sparkve.kernel=stock`)
   - `Rescue Shell / Hardware & NIC Firmware Diagnostic`
3. Catatan artifact: `build-iso.yml` menghasilkan hybrid `.iso`, arsip `.iso.tar.xz` (`xz -9 -T0`), raw hybrid `.img` & `.img.xz` (`dd` / BalenaEtcher), `pool/sparkve/*.deb` (kini mengecualikan `linux-libc-dev` dan hanya menyertakan `linux-headers` bila `include_dkms=true`), `${SUITE}-iso-size-report.txt`, `${SUITE}-iso-overhead-breakdown.txt`, `${SUITE}-img-partition-table.txt`, manifest, CycloneDX SBOM, dan checksum SHA-256 relatif (tanpa prefiks `iso-publish/`) dengan hard guard `1.9 GiB` (`2040109465` byte) per aset release GitHub.

## 4. Langkah CLI (`install-sparkve-debian13.sh`, `build-deb.sh` & Boot Mirror)

```bash
# 1. Validasi checksum dan optional Cosign signature release
./deploy/packaging/verify-release.sh <ARTIFACT_DIR>

# 2. Simulasi lalu instal host Debian 13/14 (--mode=standalone atau --mode=cluster; opsional --official-repos)
sudo ./deploy/installer/install-sparkve-debian13.sh --mode=standalone --dry-run
sudo ./deploy/installer/setup-official-repos.sh --dry-run --codename trixie
sudo ./deploy/installer/install-sparkve-debian13.sh \
  --mode=standalone \
  --official-repos \
  --sparkved <PATH_TO_SPARKVED> \
  --helper <PATH_TO_SPARKVED_HELPER> \
  --cli <PATH_TO_SPARKVE_CLI>

# Alternatif paket .deb (memuat migrasi SQL di /usr/share/sparkve-hypervisor/migrations/):
sudo dpkg -i sparkve-hypervisor_0.15.1_amd64.deb || sudo apt-get -f install -y

# Untuk node cluster 3-node, ganti --mode=standalone menjadi --mode=cluster (lihat docs/DEPLOYMENT_GUIDE.md)

# 3. Konfigurasi dual ESP mirror (deploy/zfs/README.md)
sudo install -m 0755 deploy/zfs/zz-sync-esp /etc/kernel/postinst.d/zz-sync-esp
sudo install -m 0755 deploy/zfs/zz-sync-esp /etc/initramfs/post-update.d/zz-sync-esp
sudo /etc/kernel/postinst.d/zz-sync-esp --dry-run
sudo /etc/kernel/postinst.d/zz-sync-esp

# 4. Daftarkan kedua disk boot di UEFI NVRAM
sudo efibootmgr --create --disk <DISK1> --part 1 --label "SparkVE Debian 13 (Disk 1)" --loader '\EFI\systemd\systemd-bootx64.efi'
sudo efibootmgr --create --disk <DISK2> --part 1 --label "SparkVE Debian 13 (Disk 2)" --loader '\EFI\systemd\systemd-bootx64.efi'
```

## 5. Dampak Host / Cluster / DB

- Paket `.deb` (`deploy/packaging/build-deb.sh`) memasang binary ke `/usr/local/bin/`, unit systemd ke `/lib/systemd/system/` (**jangan** disalin ke `/etc/systemd/system/` agar tidak menutupi pembaruan paket), profil AppArmor ke `/etc/apparmor.d/`, template Nginx, logrotate, dan `journald-sparkve.conf`.
- `postinst` membuat user sistem `sparkve`, direktori state `/var/lib/sparkve/{images,iso,cloudinit,nvram,staging}`, memigrasikan `sparkve.env` lama ke `sparkved.env` (`0600 root:root`), serta memuat profil AppArmor.
- `sparkve-kernel-pin` menahan seri `linux-image-7.3.*-zabbly+` dan `linux-image-7.3.*-sparkve-alsyundawy` (priority `990`) dan memblokir `7.4*` non-LTS (priority `-1`).
- `/etc/sparkve/esp-sync.conf` hanya menyinkronkan isi filesystem ESP (`MIN_ESP_MIB=1024`); entri NVRAM tetap harus dibuat dengan `efibootmgr`.

## 6. Troubleshooting & Rollback

- **Instalasi gagal di tengah jalan**: `install-sparkve-debian13.sh` menjalankan trap `rollback` otomatis yang memulihkan binary `sparkved`, unit systemd, dan profil AppArmor sebelumnya lalu menjalankan `systemctl daemon-reload`.
- **Secure Boot menolak kernel Zabbly / kustom**: reboot ke entri GRUB `Safe Mode (Stock Signed Debian Kernel)` atau aktifkan `sign_mok=true` pada `build-kernel.yml` dan daftarkan sertifikat MOK.
- **Uji boot terdegradasi 1 disk (`G.5 #11.2`)**: lepas `<DISK1>` saat maintenance window, pastikan UEFI boot otomatis dari Disk 2 dengan `zpool status` `DEGRADED` namun `0` error, pasang kembali, lalu jalankan `zpool scrub <POOL_NAME>`.
- **Hapus/purge paket**: `postrm purge` secara sengaja mempertahankan `/etc/sparkve` dan `/var/lib/sparkve` untuk mencegah kehilangan data.
