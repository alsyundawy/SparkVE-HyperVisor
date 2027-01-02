# SparkVE Custom Kernel Patches (`custom-korg-pve-7.3-lts`)

This directory holds curated **GPL-2.0** Linux kernel patches used exclusively by `.github/workflows/build-kernel.yml` (also called directly by `.github/workflows/build-iso.yml`) to build the custom `7.3.x` LTS kernel (`-sparkve-alsyundawy`) plus native OpenZFS `.deb` modules for both **Debian 13 (`trixie`)** and **Debian 14 (`forky`)**.

## License Separation & Clean-Room Boundary (`I8`)

- **SparkVE Control Plane (`backend-go/`, `src/`):** Pure Go `1.27.5` (`CGO_ENABLED=0`) and strict TypeScript/React implementation. **Zero** `AGPL-3.0` Proxmox userspace source code may be copied into `sparkved`, `sparkve-cli`, `sparkved-helper`, or the web UI.
- **Linux Kernel Patches (`deploy/kernel/patches/`):** Strictly **GPL-2.0** artifacts packaged separately as `linux-image-<kver>-sparkve-alsyundawy` `.deb` packages by `build-kernel.yml`. They are never embedded in or linked into SparkVE control-plane binaries.
- **Attribution & `Signed-off-by` Gate:** Every `*.patch` file added here **must** preserve original copyright headers and include at least one `Signed-off-by:` trailer. `.github/workflows/build-kernel.yml` fails closed if any patch lacks `Signed-off-by:` or matches `*Revert-UBUNTU-SAUCE*`.

## Proxmox `pve-kernel` Curation Policy

Do **not** blindly apply the full patch set from `github.com/proxmox/pve-kernel` (which tracks an Ubuntu kernel base with hundreds of Ubuntu sauce reverts and backports already present in upstream Linux `7.3.x` LTS).

Only curated virtualization, stability, and passthrough patches verified with `git apply --check` against `kernel.org` `7.3.11` LTS are committed in this directory:

- `0001-Make-mkcompile_h-accept-an-alternate-timestamp-strin.patch` — reproducible build timestamp (`git apply --check` **PASS** on `7.3.11`)
- `0003-bridge-keep-MAC-of-first-assigned-port.patch` — stable Linux bridge MAC for Corosync/DHCP/OVS (`git apply --check` **PASS** on `7.3.11`)
- `0006-net-core-downgrade-unregister_netdevice-refcount-lea.patch` — avoid panic during `veth`/`tap` teardown (`git apply --check` **PASS** on `7.3.11`)
- `0008-kvm-xsave-set-mask-out-PKRU-bit-in-xfeatures-if-vCPU.patch` — safer cross-CPU live migration (`git apply --check` **PASS** on `7.3.11`)

Deferred pending rebase from `proxmox/pve-kernel` (`master` tracks `6.17` context lines; failed `git apply --check` on `7.3.11` so excluded until rebased):

- `0004-pci-Enable-overrides-for-missing-ACS-capabilities-4..patch` (`Documentation/admin-guide/kernel-parameters.txt:5093`)
- `0005-kvm-disable-default-dynamic-halt-polling-growth.patch` (`virt/kvm/kvm_main.c:82`; runtime alternative: `options kvm halt_poll_ns_grow=0`)
- `0009-allow-opt-in-to-allow-pass-through-on-broken-hardwar.patch` (`drivers/iommu/intel/iommu.c:216`)

### Kconfig Tuning Baseline

Applied in `.github/workflows/build-kernel.yml` (adapted from `proxmox/pve-kernel` `debian/rules.d/config-{common,amd64}.opts` for `7.3.x` LTS):

- **Memory & latency:** `CONFIG_TRANSPARENT_HUGEPAGE_MADVISE=y` (`ALWAYS` disabled), `CONFIG_CPU_FREQ_DEFAULT_GOV_PERFORMANCE=y`, `CONFIG_ZSTD_COMPRESS=y`, `CONFIG_SQUASHFS_DECOMP_MULTI_PERCPU=y`, `CONFIG_UNWINDER_ORC=y`.
- **Virtualization, storage & networking:** `CONFIG_KVM=y`, `CONFIG_KVM_INTEL=m`, `CONFIG_KVM_AMD=m`, `CONFIG_VHOST_NET=m`, `CONFIG_CEPH_FS=m`, `CONFIG_BLK_DEV_RBD=m`, `CONFIG_BLK_DEV_NBD=m`, `CONFIG_BLK_DEV_UBLK=m`, `CONFIG_BLK_DEV_NVME=m`, `CONFIG_VFIO=m`, `CONFIG_VFIO_PCI=m`, `CONFIG_VFIO_IOMMU_TYPE1=m`, `CONFIG_HYPERV=y`, `CONFIG_BRIDGE=y`, `CONFIG_BRIDGE_NETFILTER=y`, `CONFIG_OPENVSWITCH=m`, `CONFIG_NF_TABLES=m`, `CONFIG_MEMCG_KMEM=y`.
- **Security & AppArmor:** `CONFIG_DEFAULT_SECURITY_APPARMOR=y`, `CONFIG_LSM="lockdown,yama,integrity,apparmor"`, `CONFIG_SECURITY_LOCKDOWN_LSM=y`, `CONFIG_MODULE_SIG=y`, `CONFIG_MODULE_SIG_ALL=y`, `CONFIG_MODULE_SIG_SHA512=y`, `CONFIG_PAGE_TABLE_ISOLATION=y`, `CONFIG_MODULE_ALLOW_BTF_MISMATCH=y`.
- **CI footprint & auto-latest resolution:** `CONFIG_RUST` disabled by default; `build-kernel.yml` defaults to `kernel_version=auto` (latest `7.3.x` from `kernel.org/releases.json`) and `openzfs_version=auto` (highest stable semver from OpenZFS GitHub releases). OpenZFS `spl.ko` / `zfs.ko` are compiled natively, signed, pre-creating `usr/local/share/zfs` to avoid the `common.sh` install warning, and packaged as both `sparkve-openzfs-modules-<krel>_<zver>-<suite>1_amd64.deb` and `.tar.xz`.

## Firmware & NIC Driver Policy

- **In-kernel NIC drivers (preferred):** Intel (`ice`, `i40e`, `igc`, `igb`, `ixgbe`, `e1000e`), Mellanox/NVIDIA (`mlx5_core`), Broadcom (`bnxt_en`, `bnx2x`, `tg3`), Marvell/Aquantia (`atlantic`), Solarflare (`sfc`), Realtek (`r8169`), and virtual NICs (`virtio_net`, `vmxnet3`).
- **Firmware packages (installer `initrd` and target `initramfs`):** `firmware-linux`, `firmware-linux-nonfree`, `firmware-misc-nonfree`, `firmware-realtek`, `firmware-intel-misc`, `firmware-bnx2`, `firmware-bnx2x`, `firmware-qlogic`, `firmware-marvell-prestera`, `firmware-netronome`, `firmware-cavium`, `firmware-myricom`, `amd64-microcode`, `intel-microcode`, `rdma-core`, `ibverbs-providers` (with optional latest `linux-firmware` tag override).
- **Out-of-tree DKMS (opt-in only):** `r8125-dkms` and pinned `r8126-dkms` must pass `dkms build` against the matching `7.3.x` headers in CI; compilation failures abort the build.

## Secure Boot & Fallback

Third-party `zabbly-7.3-lts` and `custom-korg-pve-7.3-lts` kernels are not signed by Microsoft or Debian CA keys. Keep a stock signed Debian kernel installed as the GRUB fallback entry, or opt into `sign_mok=true` using GitHub Secrets (`MOK_SIGNING_KEY`, `MOK_SIGNING_CERT`) for custom MOK enrollment.
