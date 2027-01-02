# Debian 13 Redundant Boot Disk (`ZFS mirror` + `systemd-boot` Dual ESP) (`G.6 #3` & `G.6 #4`)

Debian 13 (`trixie`) does **not** ship `proxmox-boot-tool`.  
For production SparkVE-HyperVisor hosts, single-disk `stripe` pools are **prohibited** — use a **`ZFS mirror` (or hardware/mdadm `RAID1`)** with **dual `>= 1 GiB` VFAT ESPs** mirrored by [`zz-sync-esp`](./zz-sync-esp).

---

## 1. Canonical Boot Layout (`systemd-boot`)

On **both** boot disks (`<DISK1>` and `<DISK2>`):

| Partition | Size | Type / FS | Purpose |
| --- | --- | --- | --- |
| Partition 1 | **`>= 1 GiB`** (recommended `1536 MiB`) | EFI System (`EF00`), `FAT32` (`vfat`) | `systemd-boot` + Zabbly `7.3.x` LTS kernel + fallback signed Debian stock kernel |
| Partition 2 | Remainder | Solaris Root (`BF00`) | `<POOL_NAME>` (`ZFS mirror` across `<DISK1>` and `<DISK2>`) |

> **Alternative (`GRUB`):** If legacy BIOS or GRUB is mandatory, keep a separate `bpool` created with `-o compatibility=grub2` and **never run `zpool upgrade bpool`**.

---

## 2. Configure `zz-sync-esp` Mirror Hook

1. Create `/etc/sparkve/esp-sync.conf` (mode `0644 root:root`):

   ```bash
   PRIMARY_ESP="/boot/efi"
   SECONDARY_ESPS=("UUID=<ESP2_UUID>")
   MIN_ESP_MIB=1024
   ```

   Retrieve `<ESP2_UUID>` with `blkid -s UUID -o value <DISK2_ESP_PART>`.

2. Install the hook executable (`0755 root:root`) into both dpkg/kernel hooks:

   ```bash
   install -m 0755 deploy/zfs/zz-sync-esp /etc/kernel/postinst.d/zz-sync-esp
   install -m 0755 deploy/zfs/zz-sync-esp /etc/initramfs/post-update.d/zz-sync-esp
   ```

3. Dry-run and perform initial sync:

   ```bash
   /etc/kernel/postinst.d/zz-sync-esp --dry-run
   /etc/kernel/postinst.d/zz-sync-esp
   ```

> **Important:** `zz-sync-esp` syncs **filesystem contents only**. It does **not** register UEFI NVRAM boot entries.

---

## 3. Dual `efibootmgr` Registration

Register **both** mirrored disks in UEFI NVRAM (adjust `--part` if ESP is not partition `1`):

```bash
efibootmgr --create --disk <DISK1> --part 1 \
  --label "SparkVE Debian 13 (Disk 1)" \
  --loader '\EFI\systemd\systemd-bootx64.efi'

efibootmgr --create --disk <DISK2> --part 1 \
  --label "SparkVE Debian 13 (Disk 2)" \
  --loader '\EFI\systemd\systemd-bootx64.efi'

efibootmgr -v
```

Confirm both entries appear in `BootOrder` and `bootctl status` reports no errors.

---

## 4. Degraded 1-Disk Boot Drill (Mandatory PRR Evidence — `G.5 #11.2`)

Execute during an approved maintenance window after verifying off-host backups:

1. Record healthy baseline: `zpool status <POOL_NAME>`, `efibootmgr -v`, `bootctl status`.
2. Power off the host and physically detach (or disconnect virtual controller for) `<DISK1>`.
3. Power on and confirm UEFI automatically boots from `SparkVE Debian 13 (Disk 2)` into the expected kernel.
4. Verify degraded quorum & services come online cleanly:
   - `zpool status <POOL_NAME>` (`DEGRADED`, zero data errors)
   - `systemctl is-active libvirtd postgresql sparkved`
5. Power off, reattach `<DISK1>`, boot back, run `zpool online` / `zpool scrub <POOL_NAME>` (or `zpool replace` if replaced), and wait for `0` errors.
6. Repeat the same test isolating `<DISK2>` to confirm Disk 1 boots independently.
7. Archive timestamps, screenshots/logs, and `zpool status` output in the release PRR scorecard.

---

## 5. Companion ZFS & SSD Maintenance (`G.6 #4`)

```bash
# Cap ZFS ARC to protect guest RAM (G.4 #2):
#   /etc/modprobe.d/zfs.conf -> options zfs zfs_arc_max=<ZFS_ARC_MAX_BYTES>
#   update-initramfs -u -k all

# Enable monthly scrub, SSD/NVMe autotrim, and periodic guest/host fstrim:
systemctl enable --now zfs-scrub-monthly@<POOL_NAME>.timer
zpool set autotrim=on <POOL_NAME>
systemctl enable --now fstrim.timer
```

Wire `smartd` health alerts through the authenticated `sparkved-helper` IPC or a local authenticated alert token — **never** expose unauthenticated alert webhooks.
