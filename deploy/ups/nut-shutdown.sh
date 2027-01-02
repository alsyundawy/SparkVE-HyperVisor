#!/usr/bin/env bash
# SparkVE-HyperVisor — NUT Power-Loss Ordered Shutdown Script (G.6 #2)
# Installs to: /usr/local/sbin/nut-shutdown.sh (mode 0755 root:root)
#
# Ordering invariant: guests -> PostgreSQL/Patroni -> host poweroff.
# Timing invariant:   FINALDELAY > max(SHUTDOWN_TIMEOUT) + PG_stop_timeout + OS_buffer
#
# Zero hardcoded passwords, tokens, keys, SSH ports, or public IPs.
set -euo pipefail
umask 077
export LC_ALL=C

DRY_RUN=1
CHECK_ONLY=0
CLUSTER_MODE="standalone"
FINAL_DELAY=""
MAX_SHUTDOWN_TIMEOUT=300
PG_STOP_TIMEOUT=120
OS_BUFFER=60
UPSMON_CONF="/etc/nut/upsmon.conf"
MAX_ALLOWED_SEC=604800

log() {
  printf '[nut-shutdown] %s %s\n' "$(date -u +'%Y-%m-%dT%H:%M:%SZ')" "$*" >&2
}

die() {
  log "ERROR: $*"
  exit 1
}

usage() {
  cat >&2 << 'EOF'
Usage: nut-shutdown.sh [options]

Options:
  --cluster-mode <standalone|cluster>  Node role (default: standalone; libvirt-guests is standalone-only)
  --final-delay <sec>                  UPS FINALDELAY seconds (otherwise parsed from --upsmon-conf)
  --max-shutdown-timeout <sec>         max(SHUTDOWN_TIMEOUT) across guests (default: 300)
  --pg-stop-timeout <sec>              PostgreSQL/Patroni graceful stop budget (default: 120)
  --os-buffer <sec>                    OS sync/flush/poweroff buffer (default: 60)
  --upsmon-conf <path>                 Path to upsmon.conf for FINALDELAY lookup (default: /etc/nut/upsmon.conf)
  --check-timing                       Validate G.6 #2 FINALDELAY invariant and exit
  --dry-run                            Validate invariant and print ordered shutdown plan (default)
  --apply                              Execute ordered shutdown: guests -> PG -> host
  -h, --help                           Show this help message
EOF
}

validate_positive_int() {
  local val="$1"
  local label="$2"
  [[ "${val}" =~ ^[0-9]+$ ]] || die "${label} must be a positive integer: ${val}"
  ((val > 0)) || die "${label} must be > 0: ${val}"
  ((val <= MAX_ALLOWED_SEC)) || die "${label} exceeds max allowed ${MAX_ALLOWED_SEC}s: ${val}"
}

parse_final_delay_from_conf() {
  local conf="$1"
  [[ -r "${conf}" ]] || die "cannot read upsmon.conf for FINALDELAY: ${conf}"
  local parsed
  parsed="$(awk '
		/^[[:space:]]*#/ { next }
		$1 == "FINALDELAY" && NF >= 2 { val = $2 }
		END { if (val != "") print val }
	' "${conf}")"
  [[ -n "${parsed}" ]] || die "FINALDELAY directive not found in ${conf}"
  printf '%s' "${parsed}"
}

parse_args() {
  while (($# > 0)); do
    case "$1" in
      --cluster-mode)
        (($# >= 2)) || die "--cluster-mode requires a value"
        CLUSTER_MODE="$2"
        shift 2
        ;;
      --final-delay)
        (($# >= 2)) || die "--final-delay requires a value"
        FINAL_DELAY="$2"
        shift 2
        ;;
      --max-shutdown-timeout)
        (($# >= 2)) || die "--max-shutdown-timeout requires a value"
        MAX_SHUTDOWN_TIMEOUT="$2"
        shift 2
        ;;
      --pg-stop-timeout)
        (($# >= 2)) || die "--pg-stop-timeout requires a value"
        PG_STOP_TIMEOUT="$2"
        shift 2
        ;;
      --os-buffer)
        (($# >= 2)) || die "--os-buffer requires a value"
        OS_BUFFER="$2"
        shift 2
        ;;
      --upsmon-conf)
        (($# >= 2)) || die "--upsmon-conf requires a value"
        UPSMON_CONF="$2"
        shift 2
        ;;
      --check-timing)
        CHECK_ONLY=1
        shift
        ;;
      --dry-run)
        DRY_RUN=1
        shift
        ;;
      --apply)
        DRY_RUN=0
        shift
        ;;
      -h | --help)
        usage
        exit 0
        ;;
      *)
        die "unknown argument: $1"
        ;;
    esac
  done

  case "${CLUSTER_MODE}" in
    standalone | cluster) ;;
    *) die "invalid --cluster-mode: ${CLUSTER_MODE} (expected standalone or cluster)" ;;
  esac
}

validate_timing_invariant() {
  validate_positive_int "${MAX_SHUTDOWN_TIMEOUT}" "--max-shutdown-timeout"
  validate_positive_int "${PG_STOP_TIMEOUT}" "--pg-stop-timeout"
  validate_positive_int "${OS_BUFFER}" "--os-buffer"

  if [[ -z "${FINAL_DELAY}" ]]; then
    FINAL_DELAY="$(parse_final_delay_from_conf "${UPSMON_CONF}")"
  fi
  validate_positive_int "${FINAL_DELAY}" "FINALDELAY"

  local required
  required=$((MAX_SHUTDOWN_TIMEOUT + PG_STOP_TIMEOUT + OS_BUFFER))
  if ((FINAL_DELAY <= required)); then
    die "G.6 #2 timing violation: FINALDELAY (${FINAL_DELAY}s) must be strictly greater than max(SHUTDOWN_TIMEOUT) (${MAX_SHUTDOWN_TIMEOUT}s) + PG_stop_timeout (${PG_STOP_TIMEOUT}s) + OS_buffer (${OS_BUFFER}s) = ${required}s"
  fi
  log "timing invariant OK: FINALDELAY=${FINAL_DELAY}s > ${required}s (${MAX_SHUTDOWN_TIMEOUT}+${PG_STOP_TIMEOUT}+${OS_BUFFER})"
}

stop_guests() {
  if [[ "${CLUSTER_MODE}" == "standalone" ]]; then
    if ((DRY_RUN == 1)); then
      log "DRY-RUN [1/3 guests]: timeout ${MAX_SHUTDOWN_TIMEOUT}s systemctl stop libvirt-guests.service"
      return 0
    fi
    if command -v systemctl > /dev/null 2>&1 && systemctl is-active --quiet libvirt-guests.service; then
      log "[1/3 guests] stopping libvirt-guests.service (timeout=${MAX_SHUTDOWN_TIMEOUT}s)"
      timeout "${MAX_SHUTDOWN_TIMEOUT}" systemctl stop libvirt-guests.service || log "WARNING: libvirt-guests stop exceeded timeout or failed"
      return 0
    fi
    log "[1/3 guests] libvirt-guests.service not active; attempting direct virsh shutdown"
  else
    if ((DRY_RUN == 1)); then
      log "DRY-RUN [1/3 guests]: cluster mode (libvirt-guests disabled per G.6 #1); gracefully stop remaining local libvirt domains within ${MAX_SHUTDOWN_TIMEOUT}s"
      return 0
    fi
    log "[1/3 guests] cluster mode: gracefully shutting down local libvirt domains (timeout=${MAX_SHUTDOWN_TIMEOUT}s)"
  fi

  if command -v virsh > /dev/null 2>&1; then
    local -a domains=()
    mapfile -t domains < <(virsh list --name --state-running 2> /dev/null || true)
    local dom
    if ((${#domains[@]} > 0)); then
      for dom in "${domains[@]}"; do
        [[ -n "${dom}" ]] || continue
        virsh shutdown "${dom}" > /dev/null 2>&1 || true
      done
      local waited=0
      while ((waited < MAX_SHUTDOWN_TIMEOUT)); do
        local remaining
        remaining="$(virsh list --name --state-running 2> /dev/null | awk 'NF > 0 { c++ } END { print c + 0 }')"
        if ((remaining == 0)); then
          log "[1/3 guests] all running libvirt domains stopped cleanly"
          break
        fi
        sleep 5
        waited=$((waited + 5))
      done
    fi
  fi
}

stop_postgres() {
  if ((DRY_RUN == 1)); then
    log "DRY-RUN [2/3 pg]: stop patroni.service (if active) else postgresql.service (timeout=${PG_STOP_TIMEOUT}s)"
    return 0
  fi
  if systemctl is-active --quiet patroni.service; then
    log "[2/3 pg] stopping patroni.service (timeout=${PG_STOP_TIMEOUT}s)"
    timeout "${PG_STOP_TIMEOUT}" systemctl stop patroni.service || log "WARNING: patroni.service stop exceeded timeout or failed"
  elif systemctl is-active --quiet postgresql.service; then
    log "[2/3 pg] stopping postgresql.service (timeout=${PG_STOP_TIMEOUT}s)"
    timeout "${PG_STOP_TIMEOUT}" systemctl stop postgresql.service || log "WARNING: postgresql.service stop exceeded timeout or failed"
  else
    log "[2/3 pg] neither patroni.service nor postgresql.service is active"
  fi
}

poweroff_host() {
  if ((DRY_RUN == 1)); then
    log "DRY-RUN [3/3 host]: sync && systemctl poweroff --no-block"
    return 0
  fi
  log "[3/3 host] syncing filesystems and powering off host"
  sync
  systemctl poweroff --no-block
}

main() {
  parse_args "$@"
  validate_timing_invariant
  if ((CHECK_ONLY == 1)); then
    exit 0
  fi
  stop_guests
  stop_postgres
  poweroff_host
}

main "$@"
