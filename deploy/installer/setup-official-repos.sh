#!/usr/bin/env bash
# SparkVE-HyperVisor - Official Upstream APT Repository Setup (Debian 13/14)
# Configures verified upstream APT repositories for Ceph, Docker, Podman (Debian native),
# HashiCorp Vagrant, and Kubernetes. Defaults to --dry-run; pass --apply as root to write.
set -Eeuo pipefail
shopt -s inherit_errexit
IFS=$'\n\t'

DRY_RUN=1
# Default Umbrella (21.2) is for fresh installs; existing Reef (18.2) clusters require staged cephadm upgrade (18.2 -> 20.2 -> 21.2).
CEPH_RELEASE="umbrella"
K8S_MINOR="v1.33"
COMPONENTS="ceph,docker,podman,vagrant,kubernetes"
CODENAME=""
ARCH=""
TMP_DIR=""

readonly DEFAULT_COMPONENTS="ceph,docker,podman,vagrant,kubernetes"
readonly CEPH_DOCS_URL="https://docs.ceph.com/en/latest/install/get-packages/#debian-and-ubuntu"

log() { printf '[sparkve-repos] %s\n' "$*"; }
warn() { printf '[sparkve-repos] WARNING: %s\n' "$*" >&2; }
die() {
  printf '[sparkve-repos] ERROR: %s\n' "$*" >&2
  exit 1
}

cleanup() {
  local rc=$?
  if [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]]; then
    rm -rf -- "$TMP_DIR"
  fi
  exit "$rc"
}
trap cleanup EXIT

usage() {
  cat << EOF
Usage: setup-official-repos.sh [options]

Options:
  --dry-run                Print planned repository actions without modifying host (default)
  --apply                  Download GPG keys and write APT source definitions (requires root)
  --codename NAME          Override Debian codename (default: auto-detected from /etc/os-release)
  --ceph-release NAME      Ceph upstream release series (default: ${CEPH_RELEASE}, e.g., squid, tentacle, umbrella)
  --k8s-minor VERSION      Kubernetes minor channel (default: ${K8S_MINOR}, format: vX.Y)
  --components LIST        Comma-separated list (default: ${DEFAULT_COMPONENTS})
  -h, --help               Show this help message
EOF
}

detect_codename() {
  if [[ -n "$CODENAME" ]]; then
    return 0
  fi
  if [[ -r /etc/os-release ]]; then
    local line val
    while IFS= read -r line; do
      if [[ "$line" == VERSION_CODENAME=* ]]; then
        val="${line#VERSION_CODENAME=}"
        val="${val#\"}"
        val="${val%\"}"
        CODENAME="$val"
        break
      fi
    done < /etc/os-release
  fi
  if [[ -z "$CODENAME" ]]; then
    CODENAME="trixie"
    warn "Could not detect VERSION_CODENAME from /etc/os-release; defaulting to ${CODENAME}"
  fi
}

detect_arch() {
  if command -v dpkg > /dev/null 2>&1; then
    ARCH="$(dpkg --print-architecture)"
  else
    ARCH="amd64"
  fi
}

validate_inputs() {
  [[ "$CODENAME" =~ ^[a-z0-9-]+$ ]] || die "Invalid Debian codename: ${CODENAME}"
  [[ "$CEPH_RELEASE" =~ ^[a-z0-9-]+$ ]] || die "Invalid Ceph release name: ${CEPH_RELEASE}"
  [[ "$K8S_MINOR" =~ ^v[0-9]+\.[0-9]+$ ]] || die "Invalid Kubernetes minor version: ${K8S_MINOR} (expected vX.Y)"
  [[ "$ARCH" =~ ^[a-z0-9]+$ ]] || die "Invalid architecture: ${ARCH}"
}

download_key() {
  local url="$1"
  local dest="$2"
  local dearmor="$3"
  local tmp_key

  tmp_key="$(mktemp -p "$TMP_DIR")"
  timeout 30s curl -fsSL "$url" -o "$tmp_key"
  if [[ "$dearmor" -eq 1 ]]; then
    gpg --batch --yes --dearmor -o "$dest" "$tmp_key"
  else
    install -m 0644 "$tmp_key" "$dest"
  fi
  chmod 0644 "$dest"
}

write_repo_file() {
  local dest="$1"
  local content="$2"
  printf '%s\n' "$content" > "$dest"
  chmod 0644 "$dest"
}

probe_url_status() {
  local url="$1"
  local code="000"
  code="$(timeout 10s curl -fsI -o /dev/null -w '%{http_code}' "$url" 2> /dev/null || true)"
  if [[ -z "$code" ]]; then
    code="000"
  fi
  printf '%s' "$code"
}

setup_ceph() {
  local key_url="https://download.ceph.com/keys/release.asc"
  local key_path="/usr/share/keyrings/ceph-release.gpg"
  local list_path="/etc/apt/sources.list.d/ceph.list"
  local repo_base="https://download.ceph.com/debian-${CEPH_RELEASE}/"
  local release_url="${repo_base}dists/${CODENAME}/Release"
  local line="deb [signed-by=${key_path}] ${repo_base} ${CODENAME} main"

  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN [ceph]: probe ${release_url} with curl -fsI before writing"
    log "DRY-RUN [ceph]: note that squid/tentacle may return 404 on trixie while umbrella returns 200; verify ${CEPH_DOCS_URL}"
    log "DRY-RUN [ceph]: download ${key_url} -> ${key_path} (dearmored)"
    log "DRY-RUN [ceph]: write ${list_path}: ${line}"
    return 0
  fi

  local http_code
  http_code="$(probe_url_status "$release_url")"
  if [[ "$http_code" != "200" ]]; then
    warn "Ceph release '${CEPH_RELEASE}' for '${CODENAME}' returned HTTP ${http_code} at ${release_url}."
    warn "Some Ceph releases (e.g., squid/tentacle) may return 404 on trixie while umbrella returns 200."
    warn "Skipping ${list_path} to avoid breaking apt-get update. Check ${CEPH_DOCS_URL}."
    return 0
  fi

  download_key "$key_url" "$key_path" 1
  write_repo_file "$list_path" "$line"
  log "Configured Ceph (${CEPH_RELEASE}) repository for ${CODENAME}."
}

setup_docker() {
  local key_url="https://download.docker.com/linux/debian/gpg"
  local key_path="/etc/apt/keyrings/docker.asc"
  local list_path="/etc/apt/sources.list.d/docker.list"
  local line="deb [arch=${ARCH} signed-by=${key_path}] https://download.docker.com/linux/debian ${CODENAME} stable"

  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN [docker]: download ${key_url} -> ${key_path}"
    log "DRY-RUN [docker]: write ${list_path}: ${line}"
    return 0
  fi

  download_key "$key_url" "$key_path" 0
  write_repo_file "$list_path" "$line"
  log "Configured Docker official Debian repository for ${CODENAME}."
}

setup_podman() {
  log "Podman uses the official Debian repository on ${CODENAME} (no third-party repo required): apt-get install -y podman"
}

setup_vagrant() {
  local key_url="https://apt.releases.hashicorp.com/gpg"
  local key_path="/usr/share/keyrings/hashicorp-archive-keyring.gpg"
  local list_path="/etc/apt/sources.list.d/hashicorp.list"
  local line="deb [arch=${ARCH} signed-by=${key_path}] https://apt.releases.hashicorp.com ${CODENAME} main"

  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN [vagrant]: download ${key_url} -> ${key_path} (dearmored)"
    log "DRY-RUN [vagrant]: write ${list_path}: ${line}"
    return 0
  fi

  if ! timeout 15s curl -fsI "https://apt.releases.hashicorp.com/dists/${CODENAME}/Release" > /dev/null 2>&1; then
    warn "HashiCorp Vagrant APT repository does not yet publish dists/${CODENAME}/Release; skipping hashicorp.list."
    return 0
  fi
  download_key "$key_url" "$key_path" 1
  write_repo_file "$list_path" "$line"
  log "Configured HashiCorp Vagrant repository for ${CODENAME}."
}

setup_kubernetes() {
  local key_url="https://pkgs.k8s.io/core:/stable:/${K8S_MINOR}/deb/Release.key"
  local key_path="/etc/apt/keyrings/kubernetes-apt-keyring.gpg"
  local list_path="/etc/apt/sources.list.d/kubernetes.list"
  local line="deb [signed-by=${key_path}] https://pkgs.k8s.io/core:/stable:/${K8S_MINOR}/deb/ /"

  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN [kubernetes]: download ${key_url} -> ${key_path} (dearmored)"
    log "DRY-RUN [kubernetes]: write ${list_path}: ${line}"
  else
    download_key "$key_url" "$key_path" 1
    write_repo_file "$list_path" "$line"
    log "Configured Kubernetes (${K8S_MINOR}) repository."
  fi
  log "Kubernetes reminder: run 'apt-mark hold kubelet kubeadm kubectl' after installing."
  log "Kubernetes reminder: do NOT run kubelet or k3s server on SparkVE cluster nodes running etcd."
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --dry-run)
        DRY_RUN=1
        shift
        ;;
      --apply)
        DRY_RUN=0
        shift
        ;;
      --codename)
        [[ $# -ge 2 ]] || die "--codename requires a value"
        CODENAME="$2"
        shift 2
        ;;
      --codename=*)
        CODENAME="${1#--codename=}"
        shift
        ;;
      --ceph-release)
        [[ $# -ge 2 ]] || die "--ceph-release requires a value"
        CEPH_RELEASE="$2"
        shift 2
        ;;
      --ceph-release=*)
        CEPH_RELEASE="${1#--ceph-release=}"
        shift
        ;;
      --k8s-minor)
        [[ $# -ge 2 ]] || die "--k8s-minor requires a value (e.g., v1.33)"
        K8S_MINOR="$2"
        shift 2
        ;;
      --k8s-minor=*)
        K8S_MINOR="${1#--k8s-minor=}"
        shift
        ;;
      --components)
        [[ $# -ge 2 ]] || die "--components requires a comma-separated list"
        COMPONENTS="$2"
        shift 2
        ;;
      --components=*)
        COMPONENTS="${1#--components=}"
        shift
        ;;
      -h | --help)
        usage
        exit 0
        ;;
      *)
        die "Unknown option: $1"
        ;;
    esac
  done
}

main() {
  parse_args "$@"
  detect_codename
  detect_arch
  validate_inputs

  if [[ "$DRY_RUN" -eq 0 ]]; then
    [[ "$EUID" -eq 0 ]] || die "Run as root with --apply (or omit --apply for --dry-run)"
    command -v curl > /dev/null 2>&1 || die "curl is required for --apply"
    command -v gpg > /dev/null 2>&1 || die "gpg is required for --apply"
    TMP_DIR="$(mktemp -d /tmp/sparkve-repos.XXXXXX)"
    install -d -m 0755 /etc/apt/keyrings /usr/share/keyrings
  fi

  local -a comp_list=()
  IFS=',' read -r -a comp_list <<< "$COMPONENTS"
  [[ "${#comp_list[@]}" -gt 0 ]] || die "--components must not be empty"

  log "Official upstream APT setup (codename=${CODENAME}, arch=${ARCH}, ceph=${CEPH_RELEASE}, k8s=${K8S_MINOR}, dry_run=${DRY_RUN})"

  local raw_comp comp
  for raw_comp in "${comp_list[@]}"; do
    comp="${raw_comp// /}"
    case "$comp" in
      ceph) setup_ceph ;;
      docker) setup_docker ;;
      podman) setup_podman ;;
      vagrant) setup_vagrant ;;
      kubernetes) setup_kubernetes ;;
      *) die "Unsupported component: ${raw_comp} (allowed: ceph,docker,podman,vagrant,kubernetes)" ;;
    esac
  done

  if [[ "$DRY_RUN" -eq 0 ]]; then
    log "Run 'apt-get update' to refresh package indexes from newly configured repositories."
  fi
}

main "$@"
