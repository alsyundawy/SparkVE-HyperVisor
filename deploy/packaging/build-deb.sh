#!/usr/bin/env bash
# Builds a reproducible Debian (.deb) package for sparkved + sparkve-cli (SC-01 / I.2).
# Usage: ./build-deb.sh <version> <sparkved-bin> <sparkve-cli-bin> <out-dir>
# Optional: set SPARKVED_HELPER_BIN or place sparkved-helper next to <sparkved-bin>.
set -Eeuo pipefail
IFS=$'\n\t'

[[ $# -eq 4 ]] || {
  echo "Usage: $0 <version> <sparkved-bin> <sparkve-cli-bin> <out-dir>" >&2
  exit 2
}
VERSION="$1"
SPARKVED_BIN="$2"
CLI_BIN="$3"
OUT_DIR="$4"

[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+([.+~-][0-9A-Za-z.]+)?$ ]] || {
  echo "Invalid version: $VERSION" >&2
  exit 2
}
[[ -f "$SPARKVED_BIN" ]] || {
  echo "Missing sparkved binary: $SPARKVED_BIN" >&2
  exit 1
}
[[ -f "$CLI_BIN" ]] || {
  echo "Missing sparkve-cli binary: $CLI_BIN" >&2
  exit 1
}
command -v dpkg-deb > /dev/null || {
  echo "dpkg-deb is required" >&2
  exit 1
}

HELPER_BIN="${SPARKVED_HELPER_BIN:-}"
if [[ -n "$HELPER_BIN" ]]; then
  [[ -f "$HELPER_BIN" ]] || {
    echo "Missing sparkved-helper binary: $HELPER_BIN" >&2
    exit 1
  }
elif [[ -f "$(dirname -- "$SPARKVED_BIN")/sparkved-helper" ]]; then
  HELPER_BIN="$(dirname -- "$SPARKVED_BIN")/sparkved-helper"
fi

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
DEPLOY_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd)"

for req_file in \
  "$DEPLOY_ROOT/systemd/sparkved.service" \
  "$DEPLOY_ROOT/systemd/sparkve-failure-notify@.service" \
  "$DEPLOY_ROOT/systemd/journald-sparkve.conf" \
  "$DEPLOY_ROOT/logrotate/sparkve" \
  "$DEPLOY_ROOT/nginx/sparkve.conf" \
  "$DEPLOY_ROOT/apparmor/usr.local.bin.sparkved"; do
  [[ -f "$req_file" ]] || {
    echo "Missing deploy asset: $req_file" >&2
    exit 1
  }
done

STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

install -d -m 0755 "$OUT_DIR" \
  "$STAGE/DEBIAN" \
  "$STAGE/usr/local/bin" \
  "$STAGE/lib/systemd/system" \
  "$STAGE/etc/systemd/journald.conf.d" \
  "$STAGE/etc/logrotate.d" \
  "$STAGE/etc/nginx/sites-available" \
  "$STAGE/etc/apparmor.d" \
  "$STAGE/etc/apparmor.d/local" \
  "$STAGE/etc/systemd/system/libvirtd.socket.d" \
  "$STAGE/etc/systemd/system/libvirtd-ro.socket.d" \
  "$STAGE/usr/share/sparkve-hypervisor/migrations" \
  "$STAGE/usr/share/doc/sparkve-hypervisor/examples"

# Bundle SQL migrations so fresh PostgreSQL setups do not depend on a git checkout.
REPO_ROOT="$(cd -- "$DEPLOY_ROOT/.." && pwd)"
if [[ -d "$REPO_ROOT/backend-go/migrations" ]]; then
  for sql_file in "$REPO_ROOT/backend-go/migrations"/*.sql; do
    [[ -f "$sql_file" ]] || continue
    install -m 0644 "$sql_file" "$STAGE/usr/share/sparkve-hypervisor/migrations/$(basename -- "$sql_file")"
  done
fi

for sock_unit in libvirtd.socket libvirtd-ro.socket; do
  cat > "$STAGE/etc/systemd/system/${sock_unit}.d/10-sparkve-perms.conf" << 'SOCKEOF'
[Socket]
SocketGroup=libvirt
SocketMode=0660
SOCKEOF
done

cat > "$STAGE/etc/apparmor.d/local/usr.sbin.libvirtd" << 'AAEOF'
# Required so sparkved can query /run/libvirt/libvirt-sock under AppArmor enforce.
ptrace (read) peer=/usr/local/bin/sparkved,
AAEOF

install -m 0755 "$SPARKVED_BIN" "$STAGE/usr/local/bin/sparkved"
install -m 0755 "$CLI_BIN" "$STAGE/usr/local/bin/sparkve-cli"
if [[ -n "$HELPER_BIN" ]]; then
  install -m 0755 "$HELPER_BIN" "$STAGE/usr/local/bin/sparkved-helper"
  if [[ -f "$DEPLOY_ROOT/systemd/sparkved-helper.service" ]]; then
    install -m 0644 "$DEPLOY_ROOT/systemd/sparkved-helper.service" "$STAGE/lib/systemd/system/sparkved-helper.service"
  fi
  if [[ -f "$DEPLOY_ROOT/apparmor/usr.local.bin.sparkved-helper" ]]; then
    install -m 0644 "$DEPLOY_ROOT/apparmor/usr.local.bin.sparkved-helper" "$STAGE/etc/apparmor.d/usr.local.bin.sparkved-helper"
  fi
  printf 'Bundling optional sparkved-helper from %s\n' "$HELPER_BIN"
fi

install -m 0644 "$DEPLOY_ROOT/systemd/sparkved.service" "$STAGE/lib/systemd/system/sparkved.service"
install -m 0644 "$DEPLOY_ROOT/systemd/sparkve-failure-notify@.service" "$STAGE/lib/systemd/system/sparkve-failure-notify@.service"
install -m 0644 "$DEPLOY_ROOT/systemd/journald-sparkve.conf" "$STAGE/etc/systemd/journald.conf.d/sparkve.conf"
install -m 0644 "$DEPLOY_ROOT/logrotate/sparkve" "$STAGE/etc/logrotate.d/sparkve"
install -m 0644 "$DEPLOY_ROOT/nginx/sparkve.conf" "$STAGE/etc/nginx/sites-available/sparkve.conf.template"
install -m 0644 "$DEPLOY_ROOT/apparmor/usr.local.bin.sparkved" "$STAGE/etc/apparmor.d/usr.local.bin.sparkved"

# Stage optional backup scripts/timers and systemd drop-ins as disabled examples (zero live-upgrade side effects).
for example_script in \
  "$DEPLOY_ROOT/backup/sparkve-pg-backup.sh" \
  "$DEPLOY_ROOT/backup/sparkve-host-config-backup.sh"; do
  if [[ -f "$example_script" ]]; then
    install -m 0755 "$example_script" "$STAGE/usr/share/doc/sparkve-hypervisor/examples/$(basename -- "$example_script")"
  fi
done
for example_unit in \
  "$DEPLOY_ROOT/backup/sparkve-pg-backup.service" \
  "$DEPLOY_ROOT/backup/sparkve-pg-backup.timer" \
  "$DEPLOY_ROOT/backup/sparkve-host-config-backup.service" \
  "$DEPLOY_ROOT/backup/sparkve-host-config-backup.timer" \
  "$DEPLOY_ROOT/systemd/libvirtd-oom.conf" \
  "$DEPLOY_ROOT/systemd/postgresql-oom.conf" \
  "$DEPLOY_ROOT/systemd/libvirt-guests-cluster-override.conf"; do
  if [[ -f "$example_unit" ]]; then
    install -m 0644 "$example_unit" "$STAGE/usr/share/doc/sparkve-hypervisor/examples/$(basename -- "$example_unit")"
  fi
done

cat > "$STAGE/DEBIAN/conffiles" << 'EOF'
/etc/systemd/journald.conf.d/sparkve.conf
/etc/logrotate.d/sparkve
/etc/nginx/sites-available/sparkve.conf.template
/etc/apparmor.d/usr.local.bin.sparkved
/etc/apparmor.d/local/usr.sbin.libvirtd
/etc/systemd/system/libvirtd.socket.d/10-sparkve-perms.conf
/etc/systemd/system/libvirtd-ro.socket.d/10-sparkve-perms.conf
EOF
if [[ -f "$STAGE/etc/apparmor.d/usr.local.bin.sparkved-helper" ]]; then
  printf '%s\n' '/etc/apparmor.d/usr.local.bin.sparkved-helper' >> "$STAGE/DEBIAN/conffiles"
fi

cat > "$STAGE/DEBIAN/control" << EOF
Package: sparkve-hypervisor
Version: ${VERSION}
Section: admin
Priority: optional
Architecture: amd64
Maintainer: SparkVE-HyperVisor Maintainers <noreply@alsyundawy.com>
Homepage: https://github.com/alsyundawy/SparkVE-HyperVisor
Depends: adduser, ca-certificates, apparmor-utils, libvirt-daemon-system, qemu-system-x86, qemu-utils, ovmf, swtpm
Recommends: bash-completion, nginx, python3-certbot-nginx, logrotate, postgresql-17 | postgresql, zfsutils-linux, zfs-zed, smartmontools, nvme-cli, ipmitool, lvm2, bridge-utils, vlan, jq, nfs-common, dnsmasq, wireguard-tools, chrony, nftables, corosync, etcd, ceph-common
Description: SparkVE-HyperVisor single-binary Go control plane and CLI
 Enterprise bare-metal virtualization control plane (sparkved) and
 stdlib-only command-line client (sparkve-cli) for Debian 13 (trixie) and Debian 14 (forky).
EOF

cat > "$STAGE/DEBIAN/postinst" << 'EOF'
#!/bin/sh
set -e

if [ "${1:-}" = "configure" ]; then
  if ! id -u sparkve > /dev/null 2>&1; then
    adduser --system --group --home /var/lib/sparkve --no-create-home --shell /usr/sbin/nologin sparkve
  fi
  if getent group libvirt > /dev/null 2>&1; then
    usermod -aG libvirt sparkve || true
  fi
  if getent group kvm > /dev/null 2>&1; then
    usermod -aG kvm sparkve || true
  fi

  install -d -m 0750 -o root -g sparkve /etc/sparkve
  install -d -m 0750 -o sparkve -g sparkve \
    /var/lib/sparkve \
    /var/lib/sparkve/images \
    /var/lib/sparkve/iso \
    /var/lib/sparkve/cloudinit \
    /var/lib/sparkve/nvram \
    /var/lib/sparkve/staging \
    /var/lib/sparkve/backups/vma \
    /var/log/sparkve
  install -d -m 0750 -o root -g sparkve /var/backups/sparkve
  install -d -m 0700 -o sparkve -g sparkve /var/backups/sparkve/postgres
  install -d -m 0700 -o root -g root /var/backups/sparkve/host-config
  install -d -m 0700 -o root -g root /var/backups/sparkve/firewall

  # Migrate legacy /etc/sparkve/sparkve.env only when upgrading an older install.
  if [ -f /etc/sparkve/sparkve.env ] && [ ! -L /etc/sparkve/sparkve.env ]; then
    if [ ! -f /etc/sparkve/sparkved.env ]; then
      mv /etc/sparkve/sparkve.env /etc/sparkve/sparkved.env
      ln -sfn sparkved.env /etc/sparkve/sparkve.env
    else
      echo "sparkve-hypervisor: WARNING: both /etc/sparkve/sparkve.env and /etc/sparkve/sparkved.env exist; review manually." >&2
    fi
  fi

  if [ ! -f /etc/sparkve/sparkved.env ]; then
    (
      umask 077
      cat > /etc/sparkve/sparkved.env << 'ENVEOF'
SPARKVE_MODE=standalone
SPARKVE_LISTEN_ADDR=127.0.0.1:8080
SPARKVE_STATE_DIR=/var/lib/sparkve
SPARKVE_LIBVIRT_SOCKET=/run/libvirt/libvirt-sock
SPARKVE_VMA_BACKUP_DIR=/var/lib/sparkve/backups/vma
# Production cutover settings (never commit real secrets or hostnames):
# SPARKVE_DATABASE_URL=<POSTGRES_DSN_GENERATED_ON_HOST>
# SPARKVE_SECRETS_KEY=
# SPARKVE_STATE_HMAC_KEY=
# SPARKVE_TRUSTED_PROXIES=127.0.0.1/32
# SPARKVE_CORS_ORIGIN=https://sparkve.example.com
# SPARKVE_CLUSTER_PEERS=
# SPARKVE_CONSOLE_TARGET=
# SPARKVE_SERIAL_TARGET=
# SPARKVE_VNC_TARGET=
# SPARKVE_SPICE_TARGET=
# SPARKVE_REDFISH_ALLOWED_HOSTS=
# SPARKVE_BACKUP_DIR=/var/backups/sparkve
# SPARKVE_DISABLE_VHOST_NET=true
ENVEOF
    )
  fi
  chmod 0600 /etc/sparkve/sparkved.env
  chown root:root /etc/sparkve/sparkved.env

  if [ ! -f /etc/sparkve/sparkved-helper.env ]; then
    (
      umask 077
      cat > /etc/sparkve/sparkved-helper.env << 'HENVEOF'
# Optional privileged helper overrides (0600 root:root).
# SPARKVE_HELPER_BACKUP_ROOTS=/var/lib/sparkve/backups,/var/backups/sparkve
# VAGRANT_HOME=/var/lib/sparkve/vagrant
# KUBECONFIG=/etc/sparkve/kubeconfig
HENVEOF
    )
  fi
  chmod 0600 /etc/sparkve/sparkved-helper.env
  chown root:root /etc/sparkve/sparkved-helper.env

  if command -v apparmor_parser > /dev/null 2>&1 \
    && [ -d /sys/kernel/security/apparmor ]; then
    if [ -f /etc/apparmor.d/usr.local.bin.sparkved ]; then
      apparmor_parser -r /etc/apparmor.d/usr.local.bin.sparkved
    fi
    if [ -f /etc/apparmor.d/usr.local.bin.sparkved-helper ]; then
      apparmor_parser -r /etc/apparmor.d/usr.local.bin.sparkved-helper
    fi
    if [ -f /etc/apparmor.d/usr.sbin.libvirtd ]; then
      apparmor_parser -r /etc/apparmor.d/usr.sbin.libvirtd || true
    fi
  fi

  if [ -d /run/systemd/system ] && command -v systemctl > /dev/null 2>&1; then
    if [ -f /etc/systemd/system/sparkved.service ]; then
      echo "sparkve-hypervisor: WARNING: /etc/systemd/system/sparkved.service shadows /lib/systemd/system/sparkved.service." >&2
    fi
    if [ -f /etc/systemd/system/sparkved-helper.service ]; then
      echo "sparkve-hypervisor: WARNING: /etc/systemd/system/sparkved-helper.service shadows /lib/systemd/system/sparkved-helper.service." >&2
    fi
    systemctl daemon-reload
    systemctl restart libvirtd.socket libvirtd-ro.socket libvirtd.service || true
    if [ -f /lib/systemd/system/sparkved-helper.service ]; then
      systemctl enable sparkved-helper.service || true
      if systemctl is-active --quiet sparkved-helper.service; then
        systemctl try-restart sparkved-helper.service || true
      else
        systemctl start sparkved-helper.service || true
      fi
    fi
    systemctl enable sparkved.service || true
    if systemctl is-active --quiet sparkved.service; then
      systemctl try-restart sparkved.service || true
    else
      systemctl start sparkved.service || true
    fi
  fi
fi

exit 0
EOF

cat > "$STAGE/DEBIAN/prerm" << 'EOF'
#!/bin/sh
set -e

case "${1:-}" in
  remove | deconfigure)
    if [ -d /run/systemd/system ] && command -v systemctl > /dev/null 2>&1; then
      systemctl stop sparkved.service || true
      systemctl disable sparkved.service || true
      if [ -f /lib/systemd/system/sparkved-helper.service ] || [ -f /etc/systemd/system/sparkved-helper.service ]; then
        systemctl stop sparkved-helper.service || true
        systemctl disable sparkved-helper.service || true
      fi
    fi
    ;;
esac

exit 0
EOF

cat > "$STAGE/DEBIAN/postrm" << 'EOF'
#!/bin/sh
set -e

case "${1:-}" in
  remove)
    if [ -d /run/systemd/system ] && command -v systemctl > /dev/null 2>&1; then
      systemctl daemon-reload || true
    fi
    ;;
  purge)
    if command -v apparmor_parser > /dev/null 2>&1 \
      && [ -d /sys/kernel/security/apparmor ]; then
      if [ -f /etc/apparmor.d/usr.local.bin.sparkved ]; then
        apparmor_parser -R /etc/apparmor.d/usr.local.bin.sparkved || true
      fi
      if [ -f /etc/apparmor.d/usr.local.bin.sparkved-helper ]; then
        apparmor_parser -R /etc/apparmor.d/usr.local.bin.sparkved-helper || true
      fi
    fi
    if [ -d /run/systemd/system ] && command -v systemctl > /dev/null 2>&1; then
      systemctl daemon-reload || true
    fi
    echo "sparkve-hypervisor: preserved /etc/sparkve and /var/lib/sparkve to prevent accidental data loss."
    ;;
esac

exit 0
EOF

chmod 0755 "$STAGE/DEBIAN/postinst" "$STAGE/DEBIAN/prerm" "$STAGE/DEBIAN/postrm"

DEB_PATH="${OUT_DIR}/sparkve-hypervisor_${VERSION}_amd64.deb"
dpkg-deb --root-owner-group --build "$STAGE" "$DEB_PATH"
(cd "$OUT_DIR" && sha256sum "$(basename "$DEB_PATH")" > "$(basename "$DEB_PATH").sha256")
printf 'Built %s\n' "$DEB_PATH"
