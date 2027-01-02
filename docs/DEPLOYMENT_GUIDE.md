# SparkVE-HyperVisor — Installation Guide (4 Paths: ISO & Fresh Debian, Standalone & 3-Node Cluster)

**Release Version:** `v0.15.1` *(companion ISO & kernel release [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso), `22` assets; `v0.15.1-iso` is not yet published)*
**Verified Baseline:** Debian `13` (Trixie stable) & Debian `14` (Forky testing, preview) `x86_64` UEFI · Custom kernel `7.3.11-sparkve-alsyundawy` (`LSM=lockdown,yama,integrity,apparmor`, `capability` implicit first; `7.3.11-zabbly+` fallback) · QEMU `11.1.4` · libvirt `12.9.0` · OpenZFS `2.4.5` · Ceph `18.2.7` *(cluster only)* · Corosync `3.1.9` *(cluster only)* · PostgreSQL `17.12` (`0001`-`0004`) · `etcd` `3.7.5` *(cluster only)* · Go `1.27.5` · Bun `1.5.0` · Node `v26.15.1` LTS
**Reference Date:** `2027-01-03`

> **Production Readiness Notice:** `v0.15.1` is suitable for lab, evaluation, and internal 3-node testing only. It is **not** approved for `v1.0.0` enterprise GA production yet. See [`docs/dev/PRR_SCORECARD_v0.15.1.md`](dev/PRR_SCORECARD_v0.15.1.md) for open code, live-runtime, and external hardware gates.
>
> **Security & Privacy Notice:** Every hostname, IP address, and domain in this file uses RFC 5737 / RFC 1918 / RFC 2606 placeholders (`node1.example.com`-`node3.example.com`, `sparkve.example.com`, `203.0.113.10`-`12`, `10.200.0.96/28`, `10.200.0.101`-`103`). Keep real lab/production values strictly inside gitignored local files (`.env.vm`, `.env.cluster`, `.local/`, `chmod 600`).

---

## 0. Choose Your Installation Path (4 Supported Modes)

| Path | Best For | Base Media | Cluster Daemons | PostgreSQL |
| --- | --- | --- | --- | --- |
| **Path A: Standalone via ISO** | Single bare-metal or VM server, zero manual APT prep | `sparkve-debian-trixie-v*-amd64.iso` (or `.img` via `dd`/BalenaEtcher) | Disabled (`SPARKVE_MODE=standalone`) | Optional (`state.json` fallback) or local PG 17 |
| **Path B: Standalone via Fresh Debian 13/14** | Existing clean Debian 13/14 host or VPS/lab VM | Official Debian 13/14 netinst + `.deb` or installer script | Disabled (`SPARKVE_MODE=standalone`) | Optional or local PG 17 |
| **Path C: 3-Node Cluster via ISO** | Fresh greenfield 3-node HA cluster from boot media | Same hybrid ISO/IMG booted with **Cluster Node Mode** | Corosync + `etcd` + Ceph + peer mesh (`SPARKVE_MODE=cluster`) | Required on Primary `node1` (optional Patroni HA) |
| **Path D: 3-Node Cluster via Fresh Debian 13/14** | Existing 3 clean Debian 13/14 hosts (bare-metal or cloned VMs) | Official Debian 13/14 + custom kernel + installer / `.deb` | Corosync + `etcd` + Ceph + peer mesh (`SPARKVE_MODE=cluster`) | Required on Primary `node1` (optional Patroni HA) |

---

## 1. Path A: Standalone Single-Node via SparkVE ISO

1. Download `sparkve-debian-trixie-v*-amd64.iso` (or `sparkve-debian-trixie-v*-amd64.img.xz` for USB `dd`/BalenaEtcher) and `SHA256SUMS.txt` from the [Releases page](https://github.com/alsyundawy/SparkVE-HyperVisor/releases). Verify checksums:

   ```bash
   sha256sum -c SHA256SUMS.txt
   ```

2. Flash the `.iso`/`.img` to USB (`dd if=sparkve-debian-trixie-amd64.img of=/dev/sdX bs=4M status=progress conv=fsync`) or mount it via IPMI/iDRAC/iLO/vSphere virtual media.
3. At the boot menu (both **UEFI GRUB** and **BIOS ISOLINUX** expose the same entries):
   - Choose **`Install SparkVE - Standalone Mode`** (`sparkve.mode=standalone`).
   - If Secure Boot rejects the unsigned custom kernel on your server, choose **`Install SparkVE - Safe Mode (Stock Signed Debian Kernel)`** (`sparkve.kernel=stock`).
4. The preseed (`deploy/installer/preseed-debian13.cfg` or `preseed-debian14.cfg`) writes APT sources (`main contrib non-free non-free-firmware`), installs QEMU/KVM/libvirt/OVMF/swtpm/PostgreSQL/Nginx/OpenZFS/smartmontools/chrony/nftables/apparmor-utils, pins `sparkve-kernel-pin`, installs `sparkve-hypervisor_*.deb`, sets `0660 root:libvirt` socket drop-ins and the `usr.sbin.libvirtd` local AppArmor `ptrace` rule, disables unconfigured `corosync`/`etcd`, and enables `sparkved-helper` and `sparkved`.
   - Check `/var/log/sparkve-install.log` after first boot if any package step reported a warning.
5. Continue at **Section 3 (Post-Install Configuration, Optional PG Migrations, Secrets, Nginx TLS & First Login)**.

---

## 2. Path B: Standalone Single-Node via Fresh Debian 13 / 14

Start from a clean Debian `13` (`trixie`) or Debian `14` (`forky`, preview) `amd64` host with `/dev/kvm` available.

### 2.1 Configure APT & Optional Custom Kernel

```bash
cat <<'EOF' | sudo tee /etc/apt/sources.list
deb http://deb.debian.org/debian trixie main contrib non-free non-free-firmware
deb http://deb.debian.org/debian-security trixie-security main contrib non-free non-free-firmware
deb http://deb.debian.org/debian trixie-updates main contrib non-free non-free-firmware
deb http://deb.debian.org/debian trixie-backports main contrib non-free non-free-firmware
EOF
sudo apt-get update && sudo DEBIAN_FRONTEND=noninteractive apt-get full-upgrade -y
```

*(For Debian 14, replace `trixie` with `forky`.)* Optionally download and install `linux-image-7.3.11-sparkve-alsyundawy_*.deb`, `linux-headers-*`, and `sparkve-openzfs-modules-*` from [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) (`sudo dpkg -i *.deb && sudo apt-get -f install -y`).

### 2.2 Option B1: Install via `.deb` Package (Recommended for Binary Deploy)

```bash
sudo dpkg -i sparkve-hypervisor_0.15.1_amd64.deb || sudo apt-get -f install -y
```

`postinst` creates user `sparkve` (`kvm`, `libvirt`), installs units under `/lib/systemd/system/`, ships SQL migrations under `/usr/share/sparkve-hypervisor/migrations/`, installs `libvirtd{,-ro}.socket.d/10-sparkve-perms.conf`, adds `/etc/apparmor.d/local/usr.sbin.libvirtd`, writes template `/etc/sparkve/sparkved.env` and `/etc/sparkve/sparkved-helper.env` (`0600 root:root`), reloads AppArmor, and enables/starts `sparkved-helper` and `sparkved`.

### 2.3 Option B2: Install via `install-sparkve-debian13.sh` (Supports Debian 13 & 14)

```bash
sudo ./deploy/installer/install-sparkve-debian13.sh --mode=standalone --dry-run
sudo ./deploy/installer/install-sparkve-debian13.sh \
  --mode=standalone \
  --sparkved /path/to/sparkved-linux-amd64 \
  --helper /path/to/sparkved-helper-linux-amd64 \
  --cli /path/to/sparkve-cli-linux-amd64
```

Pass `--official-repos` only if you also want upstream APT repos for Ceph, Docker, Vagrant, or Kubernetes (cannot be combined with `--offline`).

---

## 3. Standalone Post-Install: Optional PostgreSQL, Env, Nginx TLS & Login

### 3.1 Optional Local PostgreSQL 17 + Mandatory Migrations (`0001`-`0004`)

Skip this subsection if you want built-in HMAC-verified `state.json`. If you set `SPARKVE_DATABASE_URL`, `sparkved` enforces schema version `0004_enterprise_iam_and_tasks` at startup under `SPARKVE_ENV=production` and exits fatally if migrations are missing (`sparkved` does **not** run `ApplyMigrations` automatically).

```bash
PG_PASS="$(openssl rand -hex 24)"
sudo -u postgres psql -v ON_ERROR_STOP=1 <<EOF
CREATE ROLE sparkve WITH LOGIN PASSWORD '${PG_PASS}';
CREATE DATABASE sparkve OWNER sparkve;
EOF

# Apply 0001 through 0004 in exact order (shipped inside the .deb and installer):
MIG_DIR=/usr/share/sparkve-hypervisor/migrations
# (Or backend-go/migrations when deploying from a git checkout.)
for f in \
  0001_initial_schema.sql \
  0002_indexes_and_enterprise_entities.sql \
  0003_constraints_triggers_migrations.sql \
  0004_enterprise_iam_and_tasks.sql; do
  sudo -u postgres psql -v ON_ERROR_STOP=1 -d sparkve -f "${MIG_DIR}/${f}"
done
echo "Save password securely for SPARKVE_DATABASE_URL: ${PG_PASS}"
```

### 3.2 `/etc/sparkve/sparkved.env` (`0600 root:root`)

Generate distinct keys on the host (`SPARKVE_SECRETS_KEY` **must differ** from `SPARKVE_STATE_HMAC_KEY`):

```bash
openssl rand -hex 32   # use for SPARKVE_STATE_HMAC_KEY
openssl rand -hex 32   # use a second value for SPARKVE_SECRETS_KEY
```

```ini
SPARKVE_MODE=standalone
SPARKVE_LISTEN_ADDR=127.0.0.1:8080
SPARKVE_STATE_DIR=/var/lib/sparkve
SPARKVE_LIBVIRT_SOCKET=/run/libvirt/libvirt-sock
SPARKVE_VMA_BACKUP_DIR=/var/lib/sparkve/backups/vma
SPARKVE_TLS_ENABLED=true
SPARKVE_CORS_ORIGIN=https://sparkve.example.com
SPARKVE_TRUSTED_PROXIES=127.0.0.1,::1
SPARKVE_STATE_HMAC_KEY=<CSPRNG_HEX_1>
SPARKVE_SECRETS_KEY=<CSPRNG_HEX_2_DIFFERENT>
SPARKVE_CAPTCHA_REQUIRED=1
SPARKVE_PTY_ENABLED=1
# Uncomment only after running Section 3.1 migrations:
# SPARKVE_DATABASE_URL=<POSTGRES_DSN_GENERATED_ON_HOST>
# Optional guest console relay targets (leave unset to fail closed HTTP 503):
# SPARKVE_CONSOLE_TARGET=127.0.0.1:5900
# SPARKVE_SERIAL_TARGET=
# SPARKVE_VNC_TARGET=
# SPARKVE_SPICE_TARGET=
# For .vv virt-viewer descriptor downloads:
# SPARKVE_SPICE_HOST=sparkve.example.com
# SPARKVE_SPICE_PORT=5900
# SPARKVE_SPICE_TLS_PORT=
# SPARKVE_VNC_HOST=sparkve.example.com
# SPARKVE_VNC_PORT=5900
# Optional headless password override (unset seeds admin@sparkve.local / sparkve-admin; set 0 on DEV_DEFAULT_LOGIN to open Setup):
# SPARKVE_ADMIN_PASSWORD=<STRONG_PASSWORD>
# SPARKVE_DEV_DEFAULT_LOGIN=0
```

Omit `SPARKVE_CLUSTER_PEERS`, `SPARKVE_CLUSTER_TOKEN`, and `SPARKVE_ETCD_ENDPOINTS` in standalone mode.

### 3.3 Nginx Reverse Proxy + TLS Certificate

```bash
# 1. Issue TLS certificate FIRST (before enabling sparkve.conf with <TLS_CERT_PATH> placeholders):
sudo rm -f /etc/nginx/sites-enabled/default
sudo systemctl stop nginx
sudo certbot certonly --standalone -d sparkve.example.com
sudo systemctl start nginx

# 2. Copy template and substitute placeholders (comment out listen [::] lines if IPv4-only):
sudo cp deploy/nginx/sparkve.conf /etc/nginx/sites-available/sparkve.conf
sudo sed -i \
  -e 's/<SERVER_NAME>/sparkve.example.com/g' \
  -e 's|<TLS_CERT_PATH>|/etc/letsencrypt/live/sparkve.example.com/fullchain.pem|g' \
  -e 's|<TLS_KEY_PATH>|/etc/letsencrypt/live/sparkve.example.com/privkey.pem|g' \
  /etc/nginx/sites-available/sparkve.conf
sudo ln -sf /etc/nginx/sites-available/sparkve.conf /etc/nginx/sites-enabled/sparkve.conf
sudo nginx -t && sudo systemctl reload nginx
```

### 3.4 First Login & Verification

- Default credentials on every fresh install (when zero users exist and `SPARKVE_ADMIN_PASSWORD` is unset): **`admin@sparkve.local` / `sparkve-admin`** (`RoleSuperAdmin`). Rotate the password immediately under **RBAC & Audit**.
- Set `SPARKVE_DEV_DEFAULT_LOGIN=0` to disable default seeding and use **One-Time First-Run Setup** instead.
- Check health and services:

```bash
curl -fsS https://sparkve.example.com/api/health
sudo systemctl is-active libvirtd sparkved-helper sparkved nginx chrony
sudo stat -c '%a %U:%G' /run/libvirt/libvirt-sock    # 660 root:libvirt
sudo aa-status | grep sparkved                       # enforce mode
```

---

## 4. Path C & Path D: 3-Node Cluster (via ISO or Fresh Debian 13 / 14)

### 4.1 Topology & Subnet Plan

| Node | Hostname (FQDN) | Public NIC (`ens192` / bare-metal NIC 1) | Private NIC (`ens224` / bare-metal NIC 2, NO GW) | Disks |
| --- | --- | --- | --- | --- |
| **Node 1 (Primary)** | `node1.example.com` (`sparkve.example.com`) | `203.0.113.10/28` | `10.200.0.101/28` | `sda` 256G OS · `sdb` 512G ZFS · `sdc` 512G raw Ceph |
| **Node 2 (Worker)** | `node2.example.com` | `203.0.113.11/28` | `10.200.0.102/28` | `sda` 256G OS · `sdb` 512G ZFS · `sdc` 512G raw Ceph |
| **Node 3 (Worker)** | `node3.example.com` | `203.0.113.12/28` | `10.200.0.103/28` | `sda` 256G OS · `sdb` 512G ZFS · `sdc` 512G raw Ceph |

> **Subnet Warning:** Do **not** use `/29` (`10.200.0.96/29`) if Node 3 uses `.103`, because `.103` is the broadcast address of `/29`. Use `/28` (`10.200.0.96/28`, usable `.97`-`.110`).

### 4.2 Hardware Notes: Bare-Metal Servers vs Nested vSphere

- **Bare-Metal (Dell `Rx1x`+, HPE `Gen7`+):**
  - Identify real NIC names via `ip -br link` (e.g., `eno1`/`eno2` or `ens1f0`/`ens1f1`) and real disk paths via `lsblk -d -o NAME,SIZE,MODEL,SERIAL`.
  - Use **UEFI** mode; enable **VT-x/AMD-V** and **VT-d/AMD-Vi (IOMMU)** in BIOS if using PCI/GPU passthrough.
  - Install `intel-microcode` or `amd64-microcode` so `update-initramfs` embeds microcode, and confirm `root=UUID=...` matches `/etc/fstab` before rebooting.
  - Configure Dell iDRAC / HPE iLO out-of-band management on a separate BMC VLAN (never expose BMC publicly).
- **Nested VMware vSphere:**
  - UEFI mode, `vhv.enable = TRUE` for `/dev/kvm`, `VMXNET3` ×2 (`ens192` trunk / `Accept` security overrides, `ens224` isolated private Port Group), `PVSCSI` disks (`256 / 512 / 512`).
  - Disable Secure Boot or enroll MOK before loading unsigned DKMS/custom OpenZFS modules.
  - On fresh **cloned VMs**, reset identity on **every node** before joining the cluster:

```bash
sudo hostnamectl set-hostname node2.example.com   # adjust per node
sudo truncate -s 0 /etc/machine-id
sudo rm -f /var/lib/dbus/machine-id
sudo systemd-machine-id-setup
sudo ln -sf /etc/machine-id /var/lib/dbus/machine-id
sudo rm -f /etc/ssh/ssh_host_*
sudo DEBIAN_FRONTEND=noninteractive dpkg-reconfigure openssh-server
sudo systemd-creds setup
sudo rm -f /var/lib/libvirt/secrets/secrets-encryption-key
sudo systemctl reset-failed virt-secret-init-encryption libvirtd libvirtd.socket libvirtd-ro.socket libvirtd-admin.socket
sudo systemctl start virt-secret-init-encryption
sudo systemctl restart libvirtd.socket libvirtd-ro.socket libvirtd-admin.socket libvirtd
```

### 4.3 Install Base OS & SparkVE Packages (Path C vs Path D)

- **Path C (ISO):** Boot all 3 nodes with the SparkVE hybrid ISO/IMG and pick **`Install SparkVE - Cluster Node Mode (3+ Nodes)`** (`sparkve.mode=cluster`) in UEFI GRUB or BIOS ISOLINUX. Check `/var/log/sparkve-install.log` after reboot.
- **Path D (Fresh Debian 13/14):** Configure APT (Section 2.1), optionally install custom kernel `7.3.11-sparkve-alsyundawy` + OpenZFS `2.4.5`, then run on all 3 nodes:

```bash
sudo ./deploy/installer/install-sparkve-debian13.sh \
  --mode=cluster \
  --sparkved /path/to/sparkved-linux-amd64 \
  --helper /path/to/sparkved-helper-linux-amd64 \
  --cli /path/to/sparkve-cli-linux-amd64
```

*(Install `ifupdown2` only while console/IPMI access is open; swapping `ifupdown` can briefly bounce SSH.)*

### 4.4 Networking, `/etc/hosts`, ZFS Pool & Raw Ceph Disk

Apply on **all 3 nodes** (adjusting last octet `.10/.11/.12` and `.101/.102/.103`):

```bash
cat <<'EOF' | sudo tee /etc/hosts
127.0.0.1     localhost
203.0.113.10  sparkve.example.com node1.example.com node1
203.0.113.11  node2.example.com node2
203.0.113.12  node3.example.com node3
10.200.0.101  node1.internal node1-priv
10.200.0.102  node2.internal node2-priv
10.200.0.103  node3.internal node3-priv
EOF

# Data disks (verify with lsblk FIRST; NEVER wipe OS disk sda):
sudo wipefs -a /dev/sdb
sudo zpool create -f -o ashift=12 -O compression=lz4 -O atime=off \
  -O xattr=sa -O acltype=posixacl sparkve-zfs /dev/sdb
sudo zfs create -p sparkve-zfs/vms
sudo zfs create -p sparkve-zfs/isos
sudo zfs create -p sparkve-zfs/backups
sudo wipefs -a /dev/sdc   # leave completely unformatted for Ceph BlueStore
```

### 4.5 Corosync `3.1.9` Quorum (`knet`, `aes256`/`sha256`)

On `node1`, generate `/etc/corosync/authkey` once and copy it securely (`0400 root:root`) to `node2` and `node3`:

```bash
sudo corosync-keygen -l -k /etc/corosync/authkey
sudo chmod 0400 /etc/corosync/authkey
```

Write `/etc/corosync/corosync.conf` on **all 3 nodes**:

```text
totem {
  version: 2
  cluster_name: sparkve-prod
  transport: knet
  crypto_cipher: aes256
  crypto_hash: sha256
  secauth: on
  interface {
    ringnumber: 0
    knet_transport: udp
  }
}

quorum {
  provider: corosync_votequorum
  expected_votes: 3
}

nodelist {
  node {
    name: node1
    nodeid: 1
    ring0_addr: 10.200.0.101
  }
  node {
    name: node2
    nodeid: 2
    ring0_addr: 10.200.0.102
  }
  node {
    name: node3
    nodeid: 3
    ring0_addr: 10.200.0.103
  }
}

logging {
  to_syslog: yes
  to_logfile: no
}
```

Ensure `/etc/corosync/uidgid.d/sparkve` exists (`uidgid { uid: sparkve gid: sparkve }`), then enable and verify:

```bash
sudo systemctl enable --now corosync
sudo corosync-quorumtool -s   # Quorate: Yes, Nodes: 3
```

### 4.6 `etcd` `3.7.5` (3-Node Consensus Store)

Create `/etc/systemd/system/etcd.service` on each node (replace `MY_NAME` with `node1`/`node2`/`node3` and `MY_IP` with `10.200.0.101`/`.102`/`.103`):

```ini
[Unit]
Description=etcd distributed key-value store
After=network-online.target
Wants=network-online.target

[Service]
Type=notify
User=etcd
Group=etcd
ExecStart=/usr/local/bin/etcd \
  --name=MY_NAME \
  --data-dir=/var/lib/etcd \
  --listen-peer-urls=http://MY_IP:2380 \
  --listen-client-urls=http://MY_IP:2379,http://127.0.0.1:2379 \
  --initial-advertise-peer-urls=http://MY_IP:2380 \
  --advertise-client-urls=http://MY_IP:2379 \
  --initial-cluster=node1=http://10.200.0.101:2380,node2=http://10.200.0.102:2380,node3=http://10.200.0.103:2380 \
  --initial-cluster-token=sparkve-etcd-cluster \
  --initial-cluster-state=new
Restart=on-failure
RestartSec=5s
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/var/lib/etcd
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
```

Enable and check all 3 members:

```bash
sudo systemctl daemon-reload && sudo systemctl enable --now etcd
ETCDCTL_API=3 etcdctl --endpoints=http://10.200.0.101:2379,http://10.200.0.102:2379,http://10.200.0.103:2379 endpoint health
```

*(Use TLS peer/client certs in untrusted networks; never run `k3s`/`kubelet` server on these `etcd` hosts.)*

### 4.7 Ceph `18.2.7` Reef Bootstrap (3 MON / 3 MGR / 3 OSD on Raw `sdc`)

On all 3 nodes, bind Ceph strictly to the private subnet (`ms_bind_ipv6 = false`):

```ini
# /etc/ceph/ceph.conf (adjust fsid generated by uuidgen)
[global]
fsid = <UUID_FROM_UUIDGEN>
mon_initial_members = node1,node2,node3
mon_host = 10.200.0.101,10.200.0.102,10.200.0.103
public_network = 10.200.0.96/28
cluster_network = 10.200.0.96/28
ms_bind_ipv4 = true
ms_bind_ipv6 = false
auth_cluster_required = cephx
auth_service_required = cephx
auth_client_required = cephx
osd_pool_default_size = 3
osd_pool_default_min_size = 2
```

Bootstrap MONs/MGRs using standard Debian `ceph-mon`/`ceph-mgr` keyrings (or `cephadm`), disable insecure reclaim (`ceph config set mon auth_allow_insecure_global_id_reclaim false`), then prepare raw `/dev/sdc` on each node (`sudo ceph-volume lvm create --data /dev/sdc`).

> **Upstream Reef Note:** Upstream `debian-squid/trixie` (`19.2`) and `debian-tentacle/trixie` (`20.2`) return HTTP `404`. Direct jump Reef `18.2` -> Umbrella `21.2` is unsupported by Ceph. Keep Reef `18.2.7` until staged containerized `cephadm` migration (`18.2.7 -> 20.2.6 -> 21.2.2`). Debian `13` `ceph-mgr 18.2.7` also exhibits an upstream PyO3 `HEALTH_WARN` on 13 manager modules.

### 4.8 PostgreSQL `17.12` on Primary (`node1`) + Mandatory `0001`-`0004` Migrations

Run Section 3.1 on `node1`, then allow private subnet connections:

- `/etc/postgresql/17/main/postgresql.conf`: `listen_addresses = '127.0.0.1,10.200.0.101'`
- `/etc/postgresql/17/main/pg_hba.conf`: `host sparkve sparkve 10.200.0.96/28 scram-sha-256`
- Reload: `sudo systemctl restart postgresql`
- For HA PostgreSQL failover across 3 nodes, adapt `deploy/patroni/patroni.yml.tmpl` and `deploy/keepalived/keepalived.conf.tmpl`.

### 4.9 Cluster `/etc/sparkve/sparkved.env` (`0600 root:root`)

**Primary (`node1`):**

```ini
SPARKVE_MODE=cluster
SPARKVE_LISTEN_ADDR=127.0.0.1:8080
SPARKVE_STATE_DIR=/var/lib/sparkve
SPARKVE_LIBVIRT_SOCKET=/run/libvirt/libvirt-sock
SPARKVE_VMA_BACKUP_DIR=/var/lib/sparkve/backups/vma
SPARKVE_TLS_ENABLED=true
SPARKVE_CORS_ORIGIN=https://sparkve.example.com
SPARKVE_TRUSTED_PROXIES=127.0.0.1,::1
SPARKVE_STATE_HMAC_KEY=<CSPRNG_HEX_SHARED>
SPARKVE_SECRETS_KEY=<CSPRNG_HEX_2_DIFFERENT>
SPARKVE_DATABASE_URL=<POSTGRES_DSN_GENERATED_ON_HOST>
SPARKVE_CLUSTER_PEERS=http://10.200.0.102:8080,http://10.200.0.103:8080
SPARKVE_CLUSTER_TOKEN=<CSPRNG_HEX_SHARED_TOKEN>
SPARKVE_ETCD_ENDPOINTS=http://10.200.0.101:2379,http://10.200.0.102:2379,http://10.200.0.103:2379
SPARKVE_CAPTCHA_REQUIRED=1
SPARKVE_PTY_ENABLED=1
```

> **`http://` vs `https://` Peer URL Rule (`internal/agent/cluster.go`):** Use `http://` in `SPARKVE_CLUSTER_PEERS` **only** on isolated private RFC 1918 networks (`10.200.0.96/28`). For routed or cross-DC links, terminate TLS on workers and use `https://` with your CA certificate at `/etc/sparkve/ca.crt`.

**Workers (`node2`, `node3`):**

- Set `SPARKVE_MODE=cluster` and `SPARKVE_LISTEN_ADDR=10.200.0.<102|103>:8080`.
- Copy the shared `SPARKVE_CLUSTER_TOKEN` (automatically registered as least-privilege `RoleAuditor` for peer `GET /api/telemetry?local=1`), `SPARKVE_STATE_HMAC_KEY`, and `SPARKVE_SECRETS_KEY`.
- **Omit** `SPARKVE_DATABASE_URL` on workers (Primary-Worker model; workers never write directly to PG unless running Patroni failover).

Restart sequentially: `node3 -> node2 -> node1` (`sudo systemctl restart sparkved-helper sparkved`).

### 4.10 Firewall (`ufw` / `nftables`) & Host Config Backup Timer

Always add your custom SSH port **before** enabling `ufw` so you never lose access:

```bash
SSH_PORT="<YOUR_CUSTOM_SSH_PORT>"
PRIV_IF="<YOUR_PRIVATE_NIC>"   # e.g. ens34 / ens224 / eno2 (check with: ip -br -4 addr)
# On IPv4-only hosts (ipv6.disable=1), set IPV6=no or ufw-init fails on ip6tables-restore:
[ ! -d /proc/sys/net/ipv6 ] && sudo sed -i 's/^IPV6=yes/IPV6=no/' /etc/default/ufw
sudo ufw default deny incoming
sudo ufw default allow outgoing
sudo ufw allow "${SSH_PORT}/tcp" comment 'SSH management'
sudo ufw allow in on "${PRIV_IF}" from 10.200.0.96/28 comment 'Private cluster/storage/PG/etcd/Corosync/Ceph'
# On node1 (Nginx HTTPS frontend):
sudo ufw allow 80/tcp comment 'ACME HTTP challenge'
sudo ufw allow 443/tcp comment 'SparkVE HTTPS UI'
sudo ufw --force enable
sudo ufw status verbose
```

Enable daily encrypted host configuration backups (create `ReadWritePaths` directories first or systemd returns `status=226/NAMESPACE`):

```bash
sudo install -d -m 0750 -o root -g sparkve /var/backups/sparkve
sudo install -d -m 0700 -o root -g root /var/backups/sparkve/host-config
sudo install -d -m 0700 -o sparkve -g sparkve /var/backups/sparkve/postgres
sudo install -m 0755 deploy/backup/sparkve-host-config-backup.sh /usr/local/sbin/sparkve-host-config-backup.sh
sudo install -m 0644 deploy/backup/sparkve-host-config-backup.service /etc/systemd/system/
sudo install -m 0644 deploy/backup/sparkve-host-config-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now sparkve-host-config-backup.timer
```

---

## 5. Official Upstream APT Repositories (`setup-official-repos.sh`)

```bash
sudo ./deploy/installer/setup-official-repos.sh --dry-run --codename trixie
sudo ./deploy/installer/setup-official-repos.sh --apply --codename trixie --ceph-release umbrella --k8s-minor v1.33
```

| Component | Upstream Repository | Notes |
| --- | --- | --- |
| **Ceph** | `https://download.ceph.com/debian-<release>/` | Probes `dists/<codename>/Release` via `curl -fsI` first and skips on non-200 |
| **Docker** | `https://download.docker.com/linux/debian` | Signed with `/etc/apt/keyrings/docker.asc` |
| **Podman** | Native Debian `trixie`/`forky` archive | No external repo required |
| **Vagrant** | `https://apt.releases.hashicorp.com` | Signed with `/etc/apt/keyrings/hashicorp-archive-keyring.gpg` |
| **Kubernetes** | `https://pkgs.k8s.io/core:/stable:/v1.33/deb/` | Pins `kubelet kubeadm kubectl`; do not run on `etcd` nodes |

---

## 6. Developer & CI Build Offload (`100% Zero-Local-Build`)

Run builds, tests, and linters strictly on a Linux build VM via `.env.vm` (`chmod 600`):

```bash
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh lint --all
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- 'bun install --frozen-lockfile && bun audit && npm test && npm run build'
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- 'cd backend-go && gofmt -l . && go vet ./... && go test -race -count=1 ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o sparkved ./cmd/sparkved'
```

---

## 7. ISO Size Breakdown (`>1 GiB` Audit & `server-slim` Profile)

Empirical measurements from `v0.14.3-iso` (`build-iso.yml` run `53275632897`):

| Layer | Debian 13 (`trixie`) | Debian 14 (`forky`) | Notes |
| --- | ---: | ---: | --- |
| Base upstream `netinst` ISO | `794,820,608` B (`758 MiB`) | `985,661,440` B (`940 MiB`) | Already XZ-compressed upstream |
| `sparkve-nic-firmware` (`20261224`) | `~79 MiB` | `~79 MiB` | Includes desktop Radeon/AMDGPU blobs unless `server-slim` is selected |
| `linux-image-7.3.11-sparkve-alsyundawy` | `~32 MiB` | `~32 MiB` | Bare-metal Dell/HPE, UEFI FB/DRM, MBR/GPT/EFI |
| `sparkve-hypervisor` `.deb` | `~10.6 MiB` | `~10.6 MiB` | Static `sparkved`, `sparkved-helper`, `sparkve-cli` |
| `linux-headers` + `openzfs` + `linux-libc-dev` | `~12.7 MiB` | `~12.7 MiB` | `9.5` + `1.7` + `1.5` MiB |
| `xorriso` extraction / metadata overhead | `~194 MiB` | `~323 MiB` | Rebuilt ISO metadata & installer structures |
| **Final `.iso` / `.img`** | **`1,128,595,456` B** | **`1,442,840,576` B** | Hybrid BIOS/UEFI ISO & raw `dd`/BalenaEtcher image |
| **`.iso.tar.xz` / `.img.xz` (`xz -9 -T0`)** | **`1,078,815,092` B (`-4.4%`)** | **`1,408,392,696` B (`-2.4%`)** | Marginal gain because base netinst is pre-compressed |

`build-iso.yml` defaults `firmware_profile` to `server-slim` (omits desktop `amd`/`amdgpu`/`radeon` blobs while retaining NIC/storage/HBA/microcode/`phanfw.bin`), excludes `linux-libc-dev` (and `linux-headers` unless `include_dkms=true`), emits `${SUITE}-iso-size-report.txt` and `${SUITE}-iso-overhead-breakdown.txt`, and writes SparkVE boot profiles to **both** UEFI `boot/grub/grub.cfg` and BIOS `isolinux/txt.cfg`.

---

## 8. Troubleshooting & Post-Install Checks

If PTY WebSocket closes with `code 1006`, Podman reports `cannot clone: Permission denied`, Vagrant reports `Errno::EROFS`, Ceph returns `503`, or systemd units are shadowed, follow [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md) (also covers `podman.socket`, `VAGRANT_HOME=/var/lib/sparkve/vagrant`, `bash-completion`, `NoNewPrivileges=true` + AppArmor `ix`, CAPTCHA `429`, `sparkved-helper` apply guards, and backup timer directories).
