#!/usr/bin/env bash
# SparkVE-HyperVisor — Staggered Follower-First etcd Defragmentation Script (G.6 #7)
# Installs to: /usr/local/sbin/etcd-defrag.sh (mode 0755 root:root)
#
# ORDERING (G.6 #7):
#   1. Auto-compaction / revision check + DB size check against offline threshold (default 1 GiB)
#   2. Defrag each follower one-by-one (--command-timeout=60s) -> wait for endpoint health
#   3. Verify full cluster health -> move-leader to a healthy voting follower
#   4. Wait for leader transfer + health -> defrag former leader
#   5. Final cluster-wide endpoint health & status summary
#
# OFFLINE NOTE (G.6 #7):
#   Online bbolt defragmentation blocks read/write traffic and can breach Patroni TTL on slow disks.
#   If any member dbSize exceeds --offline-threshold-bytes (default 1 GiB), this script refuses
#   online defrag by default and prints the offline etcdutl command:
#     etcdutl defrag --data-dir <ETCD_DATA_DIR>
#
# Zero hardcoded passwords, tokens, keys, SSH ports, or public IPs.
set -euo pipefail
umask 077
export LC_ALL=C
export ETCDCTL_API=3

DRY_RUN=1
ALLOW_LARGE_ONLINE=0
ENDPOINTS=""
CACERT=""
CERT=""
KEY=""
COMMAND_TIMEOUT="60s"
OFFLINE_THRESHOLD_BYTES=1073741824 # 1 GiB
DATA_DIR="/var/lib/etcd"
HEALTH_RETRIES=12
HEALTH_INTERVAL_SEC=5

log() {
  printf '[etcd-defrag] %s %s\n' "$(date -u +'%Y-%m-%dT%H:%M:%SZ')" "$*" >&2
}

die() {
  log "ERROR: $*"
  exit 1
}

usage() {
  cat >&2 << 'EOF'
Usage: etcd-defrag.sh --endpoints <ep1,ep2,ep3> [options]

Options:
  --endpoints <csv>                  Comma-separated etcd client URLs (required)
  --cacert <path>                    CA certificate path for etcd mTLS
  --cert <path>                      Client certificate path for etcd mTLS
  --key <path>                       Client private key path for etcd mTLS
  --command-timeout <duration>       Per-command timeout (default: 60s)
  --offline-threshold-bytes <bytes>  Refuse online defrag above this dbSize (default: 1073741824)
  --data-dir <path>                  etcd data dir shown in offline etcdutl guidance (default: /var/lib/etcd)
  --allow-large-online               Override refusal when dbSize exceeds threshold (maintenance only)
  --dry-run                          Inspect cluster and print plan without mutating (default)
  --apply                            Execute staggered follower-first defragmentation
  -h, --help                         Show this help message
EOF
}

require_cmd() {
  local cmd="$1"
  command -v "${cmd}" > /dev/null 2>&1 || die "required command not found: ${cmd}"
}

validate_readable_file() {
  local path="$1"
  local label="$2"
  [[ -n "${path}" ]] || return 0
  [[ "${path}" == /* ]] || die "${label} must be an absolute path: ${path}"
  [[ -r "${path}" ]] || die "${label} is not readable: ${path}"
}

parse_args() {
  while (($# > 0)); do
    case "$1" in
      --endpoints)
        (($# >= 2)) || die "--endpoints requires a value"
        ENDPOINTS="$2"
        shift 2
        ;;
      --cacert)
        (($# >= 2)) || die "--cacert requires a value"
        CACERT="$2"
        shift 2
        ;;
      --cert)
        (($# >= 2)) || die "--cert requires a value"
        CERT="$2"
        shift 2
        ;;
      --key)
        (($# >= 2)) || die "--key requires a value"
        KEY="$2"
        shift 2
        ;;
      --command-timeout)
        (($# >= 2)) || die "--command-timeout requires a value"
        COMMAND_TIMEOUT="$2"
        shift 2
        ;;
      --offline-threshold-bytes)
        (($# >= 2)) || die "--offline-threshold-bytes requires a value"
        OFFLINE_THRESHOLD_BYTES="$2"
        shift 2
        ;;
      --data-dir)
        (($# >= 2)) || die "--data-dir requires a value"
        DATA_DIR="$2"
        shift 2
        ;;
      --allow-large-online)
        ALLOW_LARGE_ONLINE=1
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

  [[ -n "${ENDPOINTS}" ]] || die "--endpoints is required"
  [[ "${COMMAND_TIMEOUT}" =~ ^[0-9]+(ms|s|m)$ ]] || die "invalid --command-timeout: ${COMMAND_TIMEOUT}"
  [[ "${OFFLINE_THRESHOLD_BYTES}" =~ ^[0-9]+$ ]] || die "invalid --offline-threshold-bytes: ${OFFLINE_THRESHOLD_BYTES}"
  ((OFFLINE_THRESHOLD_BYTES > 0)) || die "--offline-threshold-bytes must be positive"
  [[ "${DATA_DIR}" == /* && "${DATA_DIR}" != *".."* ]] || die "invalid --data-dir: ${DATA_DIR}"
  validate_readable_file "${CACERT}" "--cacert"
  validate_readable_file "${CERT}" "--cert"
  validate_readable_file "${KEY}" "--key"
}

build_etcd_args() {
  ETCD_BASE_ARGS=("--command-timeout=${COMMAND_TIMEOUT}")
  if [[ -n "${CACERT}" ]]; then
    ETCD_BASE_ARGS+=("--cacert=${CACERT}")
  fi
  if [[ -n "${CERT}" ]]; then
    ETCD_BASE_ARGS+=("--cert=${CERT}")
  fi
  if [[ -n "${KEY}" ]]; then
    ETCD_BASE_ARGS+=("--key=${KEY}")
  fi
}

wait_endpoint_health() {
  local target="$1"
  local attempt
  for ((attempt = 1; attempt <= HEALTH_RETRIES; attempt++)); do
    if etcdctl "${ETCD_BASE_ARGS[@]}" --endpoints="${target}" endpoint health > /dev/null 2>&1; then
      log "endpoint healthy: ${target} (attempt ${attempt}/${HEALTH_RETRIES})"
      return 0
    fi
    log "waiting for healthy endpoint ${target} (${attempt}/${HEALTH_RETRIES})"
    sleep "${HEALTH_INTERVAL_SEC}"
  done
  return 1
}

defrag_member() {
  local ep="$1"
  local role="$2"
  if ((DRY_RUN == 1)); then
    log "DRY-RUN: would run etcdctl --endpoints=${ep} defrag --command-timeout=${COMMAND_TIMEOUT} (${role})"
    log "DRY-RUN: would wait for endpoint health on ${ep}"
    return 0
  fi
  log "defragmenting ${role}: ${ep}"
  etcdctl "${ETCD_BASE_ARGS[@]}" --endpoints="${ep}" defrag
  wait_endpoint_health "${ep}" || die "endpoint did not return healthy after defrag: ${ep}"
}

main() {
  parse_args "$@"
  require_cmd etcdctl
  require_cmd jq
  require_cmd awk
  build_etcd_args

  local status_json
  status_json="$(etcdctl "${ETCD_BASE_ARGS[@]}" --endpoints="${ENDPOINTS}" endpoint status --cluster -w json)" \
    || die "failed to query etcd endpoint status (JSON)"

  local status_plain
  status_plain="$(etcdctl "${ETCD_BASE_ARGS[@]}" --endpoints="${ENDPOINTS}" endpoint status --cluster)" \
    || die "failed to query etcd endpoint status (plain)"

  # Extract exact hex member ID, isLeader, and isLearner from plain output to avoid uint64 float rounding.
  local -a ep_rows=()
  mapfile -t ep_rows < <(printf '%s\n' "${status_plain}" | awk -F', *' 'NF >= 6 && $1 != "" {print $1 "\t" $2 "\t" $5 "\t" $6}')
  ((${#ep_rows[@]} > 0)) || die "no etcd cluster members returned"

  local -a followers=()
  local -a voter_followers=()
  local -a voter_follower_ids=()
  local leader_ep=""
  local leader_id=""
  local large_db_found=0

  local row ep hex_id is_leader is_learner db_size db_in_use revision
  for row in "${ep_rows[@]}"; do
    IFS=$'\t' read -r ep hex_id is_leader is_learner <<< "${row}"
    db_size="$(printf '%s\n' "${status_json}" | jq -r --arg ep "${ep}" '.[] | select(.Endpoint == $ep) | (.Status.dbSize // 0)')"
    db_in_use="$(printf '%s\n' "${status_json}" | jq -r --arg ep "${ep}" '.[] | select(.Endpoint == $ep) | (.Status.dbSizeInUse // 0)')"
    revision="$(printf '%s\n' "${status_json}" | jq -r --arg ep "${ep}" '.[] | select(.Endpoint == $ep) | (.Status.header.revision // 0)')"
    [[ "${db_size}" =~ ^[0-9]+$ ]] || db_size=0
    log "member ep=${ep} id=${hex_id} leader=${is_leader} learner=${is_learner} rev=${revision} dbSize=${db_size} dbSizeInUse=${db_in_use}"

    if ((db_size > OFFLINE_THRESHOLD_BYTES)); then
      large_db_found=1
      log "WARNING (G.6 #7): ${ep} dbSize=${db_size} exceeds threshold=${OFFLINE_THRESHOLD_BYTES} bytes."
      log "Offline defrag recommended to avoid blocking bbolt past Patroni TTL:"
      log "  systemctl stop etcd && etcdutl defrag --data-dir ${DATA_DIR} && systemctl start etcd"
    fi

    if [[ "${is_leader}" == "true" ]]; then
      leader_ep="${ep}"
      leader_id="${hex_id}"
    else
      followers+=("${ep}")
      if [[ "${is_learner}" != "true" ]]; then
        voter_followers+=("${ep}")
        voter_follower_ids+=("${hex_id}")
      fi
    fi
  done

  [[ -n "${leader_ep}" ]] || die "unable to determine current etcd leader"

  if ((large_db_found == 1 && ALLOW_LARGE_ONLINE == 0 && DRY_RUN == 0)); then
    die "refusing online defrag because at least one member exceeds ${OFFLINE_THRESHOLD_BYTES} bytes; use offline etcdutl or pass --allow-large-online in a maintenance window"
  fi

  # Step 1: Compact check (report revision; rely on --auto-compaction-mode=periodic --auto-compaction-retention=1h).
  log "compaction check complete; proceeding follower-first defragmentation (leader=${leader_ep}, id=${leader_id})"

  # Step 2: Defrag each follower one-by-one and wait for endpoint health.
  if ((${#followers[@]} > 0)); then
    local fep
    for fep in "${followers[@]}"; do
      defrag_member "${fep}" "follower"
    done
  else
    log "no follower members found; single-member cluster"
  fi

  # Step 3: Ensure full cluster health before moving leadership.
  if ((DRY_RUN == 0)); then
    wait_endpoint_health "${ENDPOINTS}" || die "cluster failed health check before move-leader"
  fi

  # Step 4: Move leader to a healthy voting follower, then defrag former leader.
  if ((${#voter_follower_ids[@]} > 0)); then
    local target_ep target_id
    target_ep="${voter_followers[0]}"
    target_id="${voter_follower_ids[0]}"
    if ((DRY_RUN == 1)); then
      log "DRY-RUN: would run etcdctl --endpoints=${leader_ep} move-leader ${target_id} (target=${target_ep})"
    else
      log "moving leadership from ${leader_ep} (${leader_id}) to ${target_ep} (${target_id})"
      etcdctl "${ETCD_BASE_ARGS[@]}" --endpoints="${leader_ep}" move-leader "${target_id}"
      wait_endpoint_health "${ENDPOINTS}" || die "cluster failed health check after move-leader"
    fi
  else
    log "no voting follower available for move-leader; defragmenting leader in place"
  fi

  defrag_member "${leader_ep}" "former-leader"

  # Step 5: Final cluster-wide health verification.
  if ((DRY_RUN == 1)); then
    log "DRY-RUN: would verify final cluster endpoint health across ${ENDPOINTS}"
  else
    wait_endpoint_health "${ENDPOINTS}" || die "final cluster health verification failed"
    etcdctl "${ETCD_BASE_ARGS[@]}" --endpoints="${ENDPOINTS}" endpoint status --cluster -w table >&2
    log "follower-first etcd defragmentation completed cleanly"
  fi
}

main "$@"
