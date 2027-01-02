# SparkVE-HyperVisor — Installation Guide (Standalone Single-Node & 3-Node Cluster)

**Release Version:** `v0.15.1` *(companion ISO & kernel release [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) `22` assets; prior `v0.15.0` / `v0.14.2` / `v0.14.1` retained)*  
**Verified Baseline:** Debian `13` (Trixie stable) & Debian `14` (Forky testing) `x86_64` UEFI · Custom **`7.3.11-sparkve-alsyundawy`** (`LSM=lockdown,capability,yama,apparmor`; `7.3.11-zabbly+` optional fallback) · QEMU `11.1.4` · libvirt `12.9.0` · OpenZFS `2.4.5` · Ceph `18.2.7` *(cluster only)* · Corosync `3.1.9` *(cluster only)* · PostgreSQL `17.12` (`0001`–`0004`, optional in standalone) · Go `1.27.5` · Bun `1.5.0` · Node `v26.15.1` LTS · `etcd` `3.7.5` *(cluster only)*  
**Reference Date:** `2027-01-02`

> **Security & Privacy Notice:** This repository uses strictly **RFC 5737 / RFC 1918 / RFC 2606 dummy hostnames and addresses** (`node1.example.com`–`node3.example.com`, `sparkve.example.com`, `203.0.113.10`–`12`, `10.200.0.101`–`103`). Never commit real hostnames, public IPs, SSH ports, passwords, API tokens, or TLS private keys. Keep real environment mappings exclusively in gitignored local files (`.env.vm`, `.env.cluster`, `.local/CLUSTER_SETUP_LOCAL.md`, `chmod 600`).

---

## 0. Standalone Single-Node Installation (Debian 13 / 14 — No Cluster Required)

Use **Standalone Mode** (`SPARKVE_MODE=standalone`) for a single server, lab host, or edge node. It requires **no Corosync, no `etcd`, no Ceph, and no secondary private NIC**; cluster analytics tabs show `Standalone N/A` cleanly instead of errors.

### 0.1 Standalone Prerequisites

- **OS:** Fresh Debian `13` (`trixie`) or Debian `14` (`forky`, preview) `amd64` (UEFI recommended; BIOS supported).
- **CPU / RAM:** `x86_64` with `VT-x`/`AMD-V` enabled (`/dev/kvm` present), minimum `4 vCPU / 8 GiB RAM` (`16+ GiB` recommended for VMs).
- **Network:** Single NIC (e.g., `ens192` or `eth0`) with static IPv4 (`203.0.113.10/24`) and DNS record `sparkve.example.com` → `203.0.113.10`.
- **Storage:** OS disk (`sda`, ext4 or ZFS mirror). Optional second disk (`sdb`) for local OpenZFS pool `sparkve-zfs`.

### 0.2 Automated Standalone Install (Recommended)

Verify release checksums first (`sha256sum -c SHA256SUMS.txt` + `cosign verify-blob`), then run the unattended installer:

```bash
sudo ./deploy/installer/install-sparkve-debian13.sh --mode=standalone --dry-run
sudo ./deploy/installer/install-sparkve-debian13.sh \
  --mode=standalone \
  --sparkved /path/to/sparkved-linux-amd64 \
  --helper /path/to/sparkved-helper-linux-amd64 \
  --cli /path/to/sparkve-cli-linux-amd64
```

The installer installs core packages (`qemu-system-x86`, `libvirt`, `ovmf`, `swtpm`, `zfsutils-linux`, `nginx`, `certbot`, `postgresql-17`, `chrony`, `nftables`, `apparmor-utils`, etc.), applies `libvirtd{,-ro}.socket.d/10-sparkve-perms.conf` (`0660 root:libvirt`), loads both AppArmor profiles, creates `/etc/sparkve/sparkved.env` (`SPARKVE_MODE=standalone`, `0600 root:root`), and starts `libvirtd`, `sparkved-helper`, and `sparkved`.

### 0.3 Manual Standalone Configuration & First-Time SuperAdmin Login

1. **Minimal `/etc/sparkve/sparkved.env` (`0600 root:root`):**

   ```ini
   SPARKVE_MODE=standalone
   SPARKVE_LISTEN_ADDR=127.0.0.1:8080
   SPARKVE_STATE_DIR=/var/lib/sparkve
   SPARKVE_LIBVIRT_SOCKET=/run/libvirt/libvirt-sock
   SPARKVE_TLS_ENABLED=true
   SPARKVE_CORS_ORIGIN=https://sparkve.example.com
   SPARKVE_STATE_HMAC_KEY=<CSPRNG_64_HEX_ON_HOST>
   SPARKVE_CAPTCHA_REQUIRED=1
   SPARKVE_PTY_ENABLED=1
   # Optional PostgreSQL 17 DSN (leave unset to use built-in HMAC-verified state.json):
   # SPARKVE_DATABASE_URL=<POSTGRES_DSN_GENERATED_ON_HOST>
   # Optional headless bootstrap password (unset = seeds admin@sparkve.local / sparkve-admin; set SPARKVE_DEV_DEFAULT_LOGIN=0 to open Setup):
   # SPARKVE_ADMIN_PASSWORD=<STRONG_PASSWORD_GENERATED_ON_HOST>
   ```

   *(Omit `SPARKVE_CLUSTER_PEERS`, `SPARKVE_CLUSTER_TOKEN`, and `SPARKVE_ETCD_ENDPOINTS` in standalone mode.)*

2. **Optional local OpenZFS pool (`sdb` — verify with `lsblk` first, never touch `sda`):**

   ```bash
   sudo wipefs -a /dev/sdb
   sudo zpool create -f -o ashift=12 -O compression=lz4 -O atime=off \
     -O xattr=sa -O acltype=posixacl sparkve-zfs /dev/sdb
   sudo zfs create -p sparkve-zfs/vms
   sudo zfs create -p sparkve-zfs/isos
   sudo zfs create -p sparkve-zfs/backups
   ```

3. **AppArmor `enforce` (both profiles + `libvirtd` peer rule, zero denials on `zpool list`):**

   ```bash
   sudo install -m 0644 deploy/apparmor/usr.local.bin.sparkved /etc/apparmor.d/usr.local.bin.sparkved
   sudo install -m 0644 deploy/apparmor/usr.local.bin.sparkved-helper /etc/apparmor.d/usr.local.bin.sparkved-helper
   printf 'ptrace (read) peer=/usr/local/bin/sparkved,\n' | sudo tee /etc/apparmor.d/local/usr.sbin.libvirtd
   sudo rm -f /etc/apparmor.d/force-complain/usr.local.bin.sparkve*
   sudo apparmor_parser -r -W /etc/apparmor.d/usr.local.bin.sparkved /etc/apparmor.d/usr.local.bin.sparkved-helper /etc/apparmor.d/usr.sbin.libvirtd
   ```

4. **Helper opt-in (`/etc/sparkve/sparkved-helper.env`, `0600 root:root`, optional):**

   ```ini
   SPARKVE_HELPER_ENABLE_APPLY=1
   ```

5. **Nginx + TLS:** copy `deploy/nginx/sparkve.conf`, replace `<SERVER_NAME>` with `sparkve.example.com` (comment out `listen [::]:*` if IPv4-only), run `sudo nginx -t && sudo systemctl reload nginx`, and issue TLS via `sudo certbot --nginx -d sparkve.example.com --redirect`.

6. **First-Time SuperAdmin Login (Default Fresh-Install Credentials):**
   - When zero users exist and `SPARKVE_ADMIN_PASSWORD` is unset, `sparkved` automatically seeds **`admin@sparkve.local`** / **`sparkve-admin`** (`RoleSuperAdmin`) into PostgreSQL/`state.json` on every fresh install (ISO, `.deb`, Standalone, or Cluster). Rotate the password after first sign-in under **RBAC & Audit**.
   - **Option A (Disable Default Seed — Interactive Setup):** Set `SPARKVE_DEV_DEFAULT_LOGIN=0` in `/etc/sparkve/sparkved.env`, restart `sparkved`, open `https://sparkve.example.com/`, and complete the **One-Time First-Run Setup** form (name, email, password `min 10 chars`). Setup locks automatically after the first `SuperAdmin` is created.
   - **Option B (Headless / Override Password):** Set `SPARKVE_ADMIN_PASSWORD=<STRONG_PASSWORD>` in `/etc/sparkve/sparkved.env`, restart `sparkved`, and sign in as `admin@sparkve.local`.
   - **Verify:**

     ```bash
     curl -fsS https://sparkve.example.com/api/health
     systemctl is-active libvirtd sparkved-helper sparkved nginx chrony
     sudo stat -c '%a %U:%G' /run/libvirt/libvirt-sock   # 660 root:libvirt
     sudo journalctl -u sparkved -n 20 --no-pager         # confirms bootstrap mode
     ```

7. **Upgrade Later to Multi-Node Cluster (Dry-Run Planner):**

   ```bash
   sparkve-cli cluster promote --mode=2node-arbiter --cluster-name=sparkve-prod \
     --node-ip=10.200.0.101 --arbiter-ip=10.200.0.200
   ```

---

## 1. 3-Node Cluster Topology & DNS Plan (Greenfield from Scratch)

Three-node hypervisor cluster separating **public management/guest traffic (`ens192`)** from **private cluster/storage/migration traffic (`ens224`)**.

| Node | Hostname (FQDN) | Panel Alias | `ens192` Public (`VMXNET3`) | `ens224` Private (`VMXNET3`, No GW) | Disks (`PVSCSI`) |
| --- | --- | --- | --- | --- | --- |
| **Node 1** | `node1.example.com` | `sparkve.example.com` | `203.0.113.10/28` | `10.200.0.101/28` | `sda` 256G OS (UEFI) · `sdb` 512G ZFS · `sdc` 512G raw (Ceph) |
| **Node 2** | `node2.example.com` | — | `203.0.113.11/28` | `10.200.0.102/28` | `sda` 256G OS (UEFI) · `sdb` 512G ZFS · `sdc` 512G raw (Ceph) |
| **Node 3** | `node3.example.com` | — | `203.0.113.12/28` | `10.200.0.103/28` | `sda` 256G OS (UEFI) · `sdb` 512G ZFS · `sdc` 512G raw (Ceph) |

> **Subnet Pitfall (`/29` vs `/28`):** Do **not** use `/29` (`10.200.0.96/29`) if Node 3 uses `.103`, because `.103` is the **broadcast address** of `/29`. Use `/28` (`10.200.0.96/28`, usable `.97`–`.110`, broadcast `.111`).

### Public DNS Records (DNS-Only / No Proxy)

| Type | Name | Target | Purpose |
| --- | --- | --- | --- |
| `A` | `sparkve` | `203.0.113.10` | Primary Web UI / TLS endpoint (Node 1 or future VIP) |
| `A` | `node1` | `203.0.113.10` | Node 1 management FQDN |
| `A` | `node2` | `203.0.113.11` | Node 2 management FQDN |
| `A` | `node3` | `203.0.113.12` | Node 3 management FQDN |

> Do **not** publish `*.internal` records to public DNS; resolve `node1.internal`–`node3.internal` strictly via `/etc/hosts` for Corosync, Ceph, `etcd`, PostgreSQL, and live migration.

---

## 2. VMware vSphere Master Prerequisites (Powered Off, Before Cloning)

1. **Firmware:** **UEFI** mode. Disable **Secure Boot** before loading DKMS OpenZFS modules, **or** prepare MOK enrollment (`mokutil` + `sbsigntool`) so signed OpenZFS `2.4.5` modules load cleanly.
2. **CPU:** Enable **Expose hardware assisted virtualization to the guest OS** (`vhv.enable = TRUE` under `Edit Settings → Virtual Hardware → CPU`) so `/dev/kvm` is exposed.
3. **Optional Virtual TPM 2.0:** Attach a vTPM device in vSphere if you want `/dev/tpmrm0` reported as available (`IPMI BMC /dev/ipmi0` and `IOMMU` remain bare-metal/passthrough features).
4. **NICs (`VMXNET3` ×2):**
   - `vNIC 1` (`ens192`): Attach to a trunk Port Group (`VDS` VLAN trunk range or `VSS` `VLAN ID: 4095`). Override Security Policy (`MAC address changes`, `Forged transmits`, `Promiscuous mode`) to **`Accept`** *(or enable `MAC Learning` on VDS)*.
   - `vNIC 2` (`ens224`): Attach to an **isolated private Port Group** shared solely by the 3 nodes (no gateway, no internet exposure).
5. **Storage (`PVSCSI`, `256 / 512 / 512`):**
   - `sda` (`256 GB`): Debian `13` UEFI OS (`/boot/efi` FAT32 `512M–1G`, `/boot`, `swap`, `/` ext4; see `deploy/zfs/zz-sync-esp` if using ZFS root).
   - `sdb` (`512 GB`): OpenZFS pool `sparkve-zfs`.
   - `sdc` (`512 GB`): Empty unformatted raw disk reserved for Ceph BlueStore OSD.
6. **Snapshot:** Take a clean vSphere snapshot (`master-baseline-uefi`) once Section 4 is complete, before cloning Nodes 2 and 3.

---

## 3. Master Host OS, APT, Custom Kernel & Packages (Debian 13 Trixie UEFI)

### 3.1 APT Repositories

Configure `/etc/apt/sources.list` with `main contrib non-free non-free-firmware` plus `trixie-backports`:

```text
deb http://deb.debian.org/debian trixie main contrib non-free non-free-firmware
deb http://deb.debian.org/debian-security trixie-security main contrib non-free non-free-firmware
deb http://deb.debian.org/debian trixie-updates main contrib non-free non-free-firmware
deb http://deb.debian.org/debian trixie-backports main contrib non-free non-free-firmware
```

```bash
sudo apt-get update && sudo DEBIAN_FRONTEND=noninteractive apt-get full-upgrade -y
```

### 3.2 Install Custom Kernel `7.3.11-sparkve-alsyundawy` & OpenZFS `2.4.5`

Download and verify the matching Debian `13` (`trixie`) kernel and OpenZFS packages from [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) (also includes `.iso`, high-compression `.iso.tar.xz`, raw `.img` / `.img.xz` for `dd` and BalenaEtcher, `SHA256SUMS.txt`, and Cosign `SHA256SUMS.txt.bundle`; keep stock Debian kernel or `7.3.11-zabbly+` as the GRUB fallback entry):

- `linux-image-7.3.11-sparkve-alsyundawy_7.3.11-trixie1_amd64.deb`
- `linux-headers-7.3.11-sparkve-alsyundawy_7.3.11-trixie1_amd64.deb`
- `sparkve-openzfs-modules-7.3.11-sparkve-alsyundawy_2.4.5-trixie1_amd64.deb`

Built-in assertions guarantee `VMWARE_PVSCSI`, `VMXNET3`, `KVM_INTEL`/`KVM_AMD`, `NF_TABLES`, `SECURITY_APPARMOR`, `SECURITYFS`, `SECURITY_YAMA`, `SECCOMP_FILTER`, `CFS_BANDWIDTH`, `BRIDGE_VLAN_FILTERING`, `PARTITION_ADVANCED`, `MSDOS_PARTITION` (MBR), `EFI_PARTITION` (GPT), `EFI`/`EFI_STUB`/`EFIVAR_FS` (UEFI), `BLK_DEV_INITRD`/`RD_ZSTD`, `MICROCODE`, and UEFI/VM display drivers (`FB`, `FB_EFI`, `FB_VESA`, `FRAMEBUFFER_CONSOLE`, `DRM_FBDEV_EMULATION`, `DRM_SIMPLEDRM`, `DRM_VMWGFX`, `DRM_BOCHS`, `DRM_QXL`, `DRM_AST`, `DRM_MGAG200`) are enabled.

> **Host kernel, LXC & microcode:** LXC containers share the host kernel, so a host kernel upgrade requires rebooting the host (restarting its containers with it); containers do not carry or reboot a separate kernel. On bare-metal hosts, install `intel-microcode` / `amd64-microcode` (`non-free-firmware`) so `update-initramfs` embeds CPU microcode, and confirm `root=UUID=...` in `/boot/grub/grub.cfg` matches `/etc/fstab` before rebooting.

### 3.3 Install Hypervisor, Storage, Cluster & Security Packages

> Install `ifupdown2` **only when you have active vSphere console access** (swapping `ifupdown` → `ifupdown2` can briefly drop remote SSH).

```bash
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
  ovmf swtpm swtpm-tools bridge-utils vlan lvm2 open-iscsi multipath-tools \
  ceph-common corosync corosync-qdevice cloud-image-utils jq nftables nfs-common \
  wireguard-tools smartmontools nvme-cli pciutils usbutils ethtool dnsutils \
  lm-sensors socat tmux htop zstd lz4 ipmitool dosfstools parted gdisk \
  openvswitch-switch frr dnsmasq nginx certbot python3-certbot-nginx \
  postgresql-17 apparmor mokutil sbsigntool ca-certificates python3 \
  curl git rsync unzip tar chrony

# Upgrade QEMU, libvirt, and OpenZFS tooling (matching kernel headers) from trixie-backports
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -t trixie-backports --no-install-recommends \
  qemu-system-x86 qemu-utils libvirt-daemon-system libvirt-clients \
  zfsutils-linux zfs-dkms zfs-zed

# Keep unconfigured cluster/SDN daemons disabled before cloning
sudo systemctl disable --now corosync frr openvswitch-switch
sudo systemctl enable --now libvirtd zfs-zed chrony
sudo usermod -aG kvm,libvirt <LAB_USER>
```

Optional orchestration/migration CLIs (detected automatically via `sparkved` `PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin`):

- `docker` (`/usr/bin/docker`), `podman` (`/usr/bin/podman`), `vagrant` (`/usr/bin/vagrant`), `kubectl` (`/usr/bin/kubectl`), `govc` (`/usr/local/bin/govc`), and `virt-v2v` (`/usr/bin/virt-v2v`).
- **Do not install `k3s`** on cluster nodes running `etcd` to avoid competing consensus stores.
- External `vma` CLI is absent on Debian `13`; `sparkved` uses its built-in pure-Go decoder (`builtin:internal/vma`).

### 3.4 Control-Plane Toolchain (`/usr/local`, SHA-256 Verified)

- **`etcd` `3.7.5` + `etcdctl`** (`github.com/etcd-io/etcd` `v3.7.5`; keep unstarted until Section 6).
- Optional on hypervisor hosts (required on build VM only): **Go `1.27.5`**, **Bun `1.5.0`**, **Node.js `v26.15.1` LTS**.

### 3.5 Pre-Clone System Tuning, Hardening & IPv4-Only Baseline

1. **libvirt socket hardening (Debian `13` socket activation + daemon config):**
   - `/etc/libvirt/libvirtd.conf`:

     ```ini
     unix_sock_group = "libvirt"
     unix_sock_rw_perms = "0660"
     ```

   - `/etc/systemd/system/libvirtd{,-ro}.socket.d/10-sparkve-perms.conf` *(required on Debian `13` systemd socket activation so `/run/libvirt/libvirt-sock` is `0660 root:libvirt` instead of `0666`, mitigating `CVE-2026-15268`)*:

     ```ini
     [Socket]
     SocketGroup=libvirt
     SocketMode=0660
     ```

2. **Sysctl tuning:**
   - `/etc/sysctl.d/30-ceph-osd.conf`:

     ```ini
     fs.aio-max-nr = 1048576
     kernel.pid_max = 4194304
     ```

   - `/etc/sysctl.d/30-lxc-inotify.conf`:

     ```ini
     fs.inotify.max_user_instances = 1024
     ```

   - Apply `deploy/sysctl/99-sparkve.conf` to `/etc/sysctl.d/99-sparkve.conf`.

3. **IPv4-only configuration (persistent across reboot):**
   - `/etc/sysctl.d/99-disable-ipv6.conf` *(leading `-` prevents `systemd-sysctl` errors once `ipv6.disable=1` removes the procfs keys)*:

     ```ini
     -net.ipv6.conf.all.disable_ipv6 = 1
     -net.ipv6.conf.default.disable_ipv6 = 1
     -net.ipv6.conf.lo.disable_ipv6 = 1
     ```

   - `/etc/ssh/sshd_config.d/99-ipv4-only.conf`:

     ```text
     AddressFamily inet
     ```

     Verify with `sudo sshd -t`.
   - `/etc/default/lxc-net`: set `LXC_IPV6_ENABLE="false"` *(prevents `lxc-net.service` startup failure when IPv6 is disabled)*.
   - `/etc/default/grub`: append `ipv6.disable=1` to `GRUB_CMDLINE_LINUX_DEFAULT`, then run `sudo update-grub`.

Take the vSphere snapshot `master-baseline-uefi`, then clone to Nodes 2 and 3.

---

## 4. Post-Clone Identity Reset (Mandatory on Every Fresh Clone)

Run on **each node** (`node1`, `node2`, `node3`) before starting any cluster service:

```bash
# 1. Unique FQDN hostname (adjust node1 / node2 / node3)
sudo hostnamectl set-hostname node2.example.com

# 2. Reset machine-id and dbus symlink
sudo truncate -s 0 /etc/machine-id
sudo rm -f /var/lib/dbus/machine-id
sudo systemd-machine-id-setup
sudo ln -sf /etc/machine-id /var/lib/dbus/machine-id

# 3. Regenerate SSH host keys
sudo rm -f /etc/ssh/ssh_host_*
sudo DEBIAN_FRONTEND=noninteractive dpkg-reconfigure openssh-server

# 4. Regenerate systemd-creds + libvirt 12.9 secrets encryption key
# Fixes libvirtd failure: status=243/CREDENTIALS ("Failed to determine local credential key")
sudo systemd-creds setup
sudo rm -f /var/lib/libvirt/secrets/secrets-encryption-key
sudo systemctl reset-failed virt-secret-init-encryption.service libvirtd.service libvirtd.socket libvirtd-ro.socket libvirtd-admin.socket
sudo systemctl start virt-secret-init-encryption.service
sudo systemctl restart libvirtd.socket libvirtd-ro.socket libvirtd-admin.socket libvirtd.service
```

> Only remove `secrets-encryption-key` on fresh greenfield clones containing zero libvirt secrets.

---

## 5. Networking, `/etc/hosts` & Storage Disk Initialization

### 5.1 `/etc/hosts` (No `127.0.1.1`, No Duplicate Lines)

```text
127.0.0.1     localhost

# Public Web / TLS / Management
203.0.113.10  sparkve.example.com node1.example.com node1
203.0.113.11  node2.example.com node2
203.0.113.12  node3.example.com node3

# Private Internal (Corosync / Ceph / etcd / PostgreSQL / Live Migration)
10.200.0.101  node1.internal node1-priv
10.200.0.102  node2.internal node2-priv
10.200.0.103  node3.internal node3-priv
```

### 5.2 Interfaces (Single Default Gateway on `ens192` Only)

`/etc/network/interfaces`:

```text
source /etc/network/interfaces.d/*

auto lo
iface lo inet loopback

allow-hotplug ens192
iface ens192 inet static
    address 203.0.113.<10|11|12>/28
    gateway 203.0.113.1
    dns-nameservers 1.1.1.1 8.8.8.8
```

`/etc/network/interfaces.d/ens224`:

```text
# Secondary private interface — IPv4 only, NO gateway
auto ens224
iface ens224 inet static
    address 10.200.0.<101|102|103>/28
```

### 5.3 Data Disks (`2× 512 GB`)

Verify device names with `lsblk` **before** running `wipefs` (never touch `sda`).

```bash
# sdb (512G): OpenZFS pool for VM disks, ISOs, and backups
sudo wipefs -a /dev/sdb
sudo zpool create -f -o ashift=12 -O compression=lz4 -O atime=off \
  -O xattr=sa -O acltype=posixacl sparkve-zfs /dev/sdb
sudo zfs create -p sparkve-zfs/vms
sudo zfs create -p sparkve-zfs/isos
sudo zfs create -p sparkve-zfs/backups

# sdc (512G): Leave completely RAW & unformatted for Ceph BlueStore OSD
sudo wipefs -a /dev/sdc
```

Reboot all 3 nodes (`sudo systemctl reboot`) and verify:

```bash
hostname -f
uname -r                                               # 7.3.11-sparkve-alsyundawy
cat /sys/kernel/security/lsm                           # lockdown,capability,yama,apparmor
cat /etc/machine-id                                    # unique per node
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub       # unique per node
ip -6 addr | wc -l                                     # 0
ping -c 1 10.200.0.101 && ping -c 1 10.200.0.102 && ping -c 1 10.200.0.103
test -c /dev/kvm && echo KVM_OK
zpool list -o name,size,health                         # sparkve-zfs ONLINE
lsblk -dn -o NAME,SIZE,FSTYPE /dev/sdc                 # FSTYPE empty (raw)
systemctl is-active libvirtd zfs-zed chrony ssh        # all active
```

---

## 6. Cluster Services & SparkVE `v0.15.1` Deployment

### 6.1 Corosync `3.1.9`, `etcd` `3.7.5`, Ceph `18.2.7` & PostgreSQL `17.12`

- **Corosync (`knet`, `aes256`/`sha256`, `secauth: on`):** bind `ring0_addr` strictly to `10.200.0.101`–`103` (`quorum: 2/3`), and add `/etc/corosync/uidgid.d/sparkve` (`uidgid { uid: sparkve gid: sparkve }`) so non-root `sparkved` can query CMAP quorum status.
- **`etcd` `3.7.5`:** create `/etc/systemd/system/etcd.service` (hardened `User=etcd`, `ProtectSystem=strict`, `NoNewPrivileges=true`), listening on `10.200.0.<101|102|103>:2380` (peer) and `10.200.0.<101|102|103>:2379,127.0.0.1:2379` (client).
- **Ceph `18.2.7` (Reef, Debian `13`):** bind `public_network` & `cluster_network` to `10.200.0.96/28`, set `ms_bind_ipv6 = false`, `ms_bind_ipv4 = true`, `osd_pool_default_size = 3`, `osd_pool_default_min_size = 2`, run `ceph config set mon auth_allow_insecure_global_id_reclaim false`, and bootstrap `3 MON / 3 MGR / 3 OSD` using raw `sdc` (`512 GB`).
  - *Note:* Upstream `debian-squid/trixie` (`19.2`) and `debian-tentacle/trixie` (`20.2`) return HTTP `404`; direct jump Reef `18.2` → Umbrella `21.2` is unsupported by Ceph. Keep Reef `18.2.7` until staged `cephadm` migration (`18.2.7 → 20.2.6 → 21.2.2`).
- **PostgreSQL `17.12` (Primary `node1`):**
  - `listen_addresses = '127.0.0.1,10.200.0.101'` in `/etc/postgresql/17/main/postgresql.conf`.
  - `/etc/postgresql/17/main/pg_hba.conf`: `host sparkve sparkve 10.200.0.96/28 scram-sha-256`.
  - For HA PostgreSQL + VIP failover, see `deploy/patroni/patroni.yml.tmpl` and `deploy/keepalived/keepalived.conf.tmpl`.

### 6.2 Install `sparkved`, `sparkved-helper` & `sparkve-cli` (`v0.15.1`)

Use verified release artifacts for `v0.15.1` once published (or prior [`v0.15.0`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.15.0); verify with `sha256sum -c SHA256SUMS.txt` + `cosign verify-blob`), then install via `deploy/installer/install-sparkve-debian13.sh` (pass `--official-repos` to also configure upstream Ceph/Docker/Podman/Vagrant/Kubernetes APT repositories):

```bash
sudo ./deploy/installer/install-sparkve-debian13.sh --dry-run
sudo ./deploy/installer/install-sparkve-debian13.sh \
  --sparkved /path/to/sparkved-linux-amd64 \
  --helper /path/to/sparkved-helper-linux-amd64 \
  --cli /path/to/sparkve-cli-linux-amd64
```

### 6.3 Canonical Environment Files & AppArmor `enforce`

Use `/etc/sparkve/sparkved.env` directly (`0600 root:root`; do **not** create legacy `sparkved.env -> sparkve.env` symlinks). Generate all secrets locally with CSPRNG:

- **Primary (`node1`):**

  ```ini
  SPARKVE_LISTEN_ADDR=127.0.0.1:8080
  SPARKVE_STATE_DIR=/var/lib/sparkve
  SPARKVE_TLS_ENABLED=true
  SPARKVE_CORS_ORIGIN=https://sparkve.example.com
  SPARKVE_ADMIN_PASSWORD=<CSPRNG_GENERATED_ON_HOST>
  SPARKVE_STATE_HMAC_KEY=<CSPRNG_64_HEX_ON_HOST>
  SPARKVE_DATABASE_URL=<POSTGRES_DSN_GENERATED_ON_HOST>
  SPARKVE_CLUSTER_PEERS=http://10.200.0.102:8080,http://10.200.0.103:8080
  SPARKVE_CLUSTER_TOKEN=<CSPRNG_64_HEX_SHARED>
  SPARKVE_ETCD_ENDPOINTS=http://10.200.0.101:2379,http://10.200.0.102:2379,http://10.200.0.103:2379
  SPARKVE_CAPTCHA_REQUIRED=1
  SPARKVE_PTY_ENABLED=1
  ```

  *(Set `SPARKVE_DATABASE_URL` on-host to your `pgx/v5`-compatible DSN for `127.0.0.1:5432` database/user `sparkve` with `sslmode=disable` and the locally generated `scram-sha-256` password.)*

- **Workers (`node2`, `node3`):** bind `SPARKVE_LISTEN_ADDR=10.200.0.<102|103>:8080`, keep the shared `SPARKVE_CLUSTER_TOKEN` (automatically registered with least-privilege `RoleAuditor` for peer `GET /api/telemetry?local=1`), `SPARKVE_STATE_DIR`, `SPARKVE_STATE_HMAC_KEY`, and **omit** `SPARKVE_DATABASE_URL` (Primary–Worker pattern).
- **Helper opt-in (`/etc/sparkve/sparkved-helper.env`, `0600 root:root`):**

  ```ini
  SPARKVE_HELPER_ENABLE_APPLY=1
  ```

- **AppArmor `enforce` (both profiles + `libvirtd` peer rule):**

  ```bash
  sudo install -m 0644 deploy/apparmor/usr.local.bin.sparkved /etc/apparmor.d/usr.local.bin.sparkved
  sudo install -m 0644 deploy/apparmor/usr.local.bin.sparkved-helper /etc/apparmor.d/usr.local.bin.sparkved-helper
  printf 'ptrace (read) peer=/usr/local/bin/sparkved,\n' | sudo tee /etc/apparmor.d/local/usr.sbin.libvirtd
  sudo rm -f /etc/apparmor.d/force-complain/usr.local.bin.sparkve*
  sudo apparmor_parser -r -W /etc/apparmor.d/usr.local.bin.sparkved /etc/apparmor.d/usr.local.bin.sparkved-helper /etc/apparmor.d/usr.sbin.libvirtd
  ```

  Verify `0` denials in `journalctl -k | grep -i apparmor`.

- **Bare-Metal Dell `Rx1x`+ & HPE `Gen7`+ Driver Coverage (`build-kernel.yml` run `53262739565`):** includes `FUSION`/`FUSION_SAS`/`FUSION_SPI`, `MEGARAID_SAS`, `SCSI_MPT3SAS`, `SCSI_HPSA`, `SCSI_SMARTPQI`, `SCSI_ISCI`, `SCSI_AACRAID`, `SCSI_QLA_FC`, `SCSI_LPFC`, `VMD`, `MD_RAID{0,1,10,456}`, `DM_RAID`, `BNX2`/`BNX2X`+SR-IOV, `BNXT`, `TIGON3`+HWMON, `QLCNIC`, `NETXEN_NIC` (`phanfw.bin` in `sparkve-nic-firmware`), `BE2NET`, `QED`/`QEDE`+SR-IOV, `MLX4_EN`, `MLX5_CORE`, `IPMI_*`, `HP_ILO`/`HP_WATCHDOG`, `DCDBAS`, `DELL_SMBIOS_{SMM,WMI}`/`DELL_RBU`/`DELL_WMI`, `I6300ESB_WDT`/`ITCO_WDT`, `DRM_{AST,MGAG200,RADEON,AMDGPU,NOUVEAU}`, `EDAC_*`, `SENSORS_{CORETEMP,K10TEMP}`, `POWERCAP`/`INTEL_RAPL`, and `FW_LOADER_COMPRESS_{XZ,ZSTD}` (legacy pre-`P410` `cciss` is omitted in Linux `7.3`).

- **Nginx IPv4-Only Reverse Proxy:** copy `deploy/nginx/sparkve.conf` (`client_max_body_size 512m;` on `/api/images/upload`), comment out `listen [::]:80;` and `listen [::]:443 ssl;` on IPv4-only hosts, remove `/etc/nginx/sites-enabled/default`, run `nginx -t`, and issue TLS via `certbot --nginx -d sparkve.example.com --redirect`.

### 6.4 Developer / CI Build Offload (`100% Zero-Local-Build` on macOS)

Store build VM credentials exclusively in gitignored `.env.vm` (`chmod 600`):

```bash
VM_HOST='<BUILD_VM_HOST>'
VM_SSH_PORT='<SSH_PORT>'
VM_SSH_USER='<LAB_USER>'
VM_WORKSPACE_DIR='/home/<LAB_USER>/workspaces/SparkVE-HyperVisor'
```

Run linters, tests, and builds strictly on the build VM:

```bash
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh lint --all
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- \
  'bun install --frozen-lockfile && bun audit && npm test && npm run build'
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- \
  'cd backend-go && gofmt -l . && go vet ./... && go test -race -count=1 ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o sparkved ./cmd/sparkved'
```

---

## 7. Official Upstream APT Repositories (`setup-official-repos.sh`)

To configure upstream repositories explicitly without embedding vendor binaries into SparkVE packages, run `deploy/installer/setup-official-repos.sh` (defaults to `--dry-run`; pass `--apply` to write APT sources and keyrings):

```bash
sudo ./deploy/installer/setup-official-repos.sh --dry-run --codename trixie
sudo ./deploy/installer/setup-official-repos.sh --apply --codename trixie --ceph-release umbrella --k8s-minor v1.33
```

| Component | Upstream Repository | Notes |
| --- | --- | --- |
| **Ceph** | `https://download.ceph.com/debian-<release>/` | Probes `dists/<codename>/Release` via `curl -fsI` first and skips writing `ceph.list` on non-200 (`debian-squid`/`debian-tentacle` return `404` on `trixie`; `debian-umbrella` returns `200`). Never skip Reef `18.2` directly to Umbrella `21.2`. |
| **Docker** | `https://download.docker.com/linux/debian` | Signed with `/etc/apt/keyrings/docker.asc`. |
| **Podman** | Native Debian `trixie`/`forky` archive | No external repo required. |
| **Vagrant** | `https://apt.releases.hashicorp.com` | Signed with `/etc/apt/keyrings/hashicorp-archive-keyring.gpg`. |
| **Kubernetes** | `https://pkgs.k8s.io/core:/stable:/v1.33/deb/` | Signed with `/etc/apt/keyrings/kubernetes-apt-keyring.gpg`; pins `apt-mark hold kubelet kubeadm kubectl`. Do **not** run `k3s`/`kubelet` server on cluster nodes running `etcd`. |

---

## 8. ISO Size Breakdown (`>1 GiB` Empirical Audit & `server-slim` Profile)

Empirical measurements from `v0.14.3-iso` (`build-iso.yml` run `53275632897`) explain why both bootable hybrid ISOs exceed `1 GiB`:

| Layer | Debian 13 (`trixie`) | Debian 14 (`forky`) | Notes |
| --- | ---: | ---: | --- |
| Base upstream `netinst` ISO | `794,820,608` B (`758 MiB`) | `985,661,440` B (`940 MiB`) | SquashFS + `.deb` pool are already XZ-compressed upstream |
| `sparkve-nic-firmware` (`20261224`) | `~79 MiB` | `~79 MiB` | Includes Radeon/AMDGPU blobs alongside NIC/storage/CPU microcode |
| `linux-image-7.3.11-sparkve-alsyundawy` | `~32 MiB` | `~32 MiB` | Bare-metal Dell `Rx1x`+/HPE `Gen7`+, UEFI FB/DRM, MBR/GPT/EFI |
| `sparkve-hypervisor` `.deb` | `~10.6 MiB` | `~10.6 MiB` | Single static `sparkved`, `sparkved-helper`, `sparkve-cli` |
| `linux-headers` + `openzfs` + `linux-libc-dev` | `~12.7 MiB` | `~12.7 MiB` | `9.5` + `1.7` + `1.5` MiB |
| `xorriso` extraction / Joliet / overhead | `~194 MiB` | `~323 MiB` | Rebuilt ISO metadata & uncompressed installer structures |
| **Final `.iso` / `.img`** | **`1,128,595,456` B** | **`1,442,840,576` B** | Hybrid BIOS/UEFI ISO & raw `dd`/BalenaEtcher disk image |
| **`.iso.tar.xz` / `.img.xz` (`xz -9 -T0`)** | **`1,078,815,092` B (`-4.4%`)** | **`1,408,392,696` B (`-2.4%`)** | Marginal gain because base netinst is pre-compressed |

Starting in `v0.15.0`, `.github/workflows/build-iso.yml` defaults `firmware_profile` to `server-slim` (omitting `amd`, `amdgpu`, and `radeon` desktop GPU blobs while retaining all server NIC, storage/HBA, CPU microcode, and `phanfw.bin` firmware; select `full-amd-gpu` when AMD GPU passthrough blobs are needed), excludes `linux-libc-dev` (and `linux-headers` unless `include_dkms=true`) from `pool/sparkve/`, checks for broken firmware symlinks, and emits both `iso-size-report.txt` and `iso-overhead-breakdown.txt` (`xorriso -du /` vs extracted `WORK_DIR`) alongside each build. Note that `.iso`, `.iso.tar.xz`, `.img`, and `.img.xz` are all retained for direct optical, `dd`, and BalenaEtcher workflows.

For reverse-proxy deployments using `deploy/nginx/sparkve.conf`, `sparkve_auth_captcha` is tuned to `rate=120r/m; burst=40 nodelay`, and `/etc/sparkve/sparkved.env` should set `SPARKVE_TRUSTED_PROXIES=127.0.0.1,::1` so rate limits and `10x/15m` CAPTCHA lockouts track real client IPs instead of collapsing onto `127.0.0.1`.
