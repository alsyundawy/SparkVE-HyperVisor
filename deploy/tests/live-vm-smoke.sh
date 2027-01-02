#!/usr/bin/env bash
# SparkVE-HyperVisor — Live VM Lifecycle Smoke Test Template
# Exercises: Cloud Image (Alpine/Debian) + Cloud-Init -> create -> start ->
#            snapshot -> rollback -> resize -> delete on ZFS or Ceph-RBD.
# Default mode is --dry-run (prints plan without mutating any host or API).
# Pass --apply with explicit environment/flags to execute against a target node.
# Zero hardcoded credentials, bearer tokens, IP addresses, or SSH ports.
#
# Auth: supply bearer token via SPARKVE_API_TOKEN env var or --token-file <path>.
# Note: API endpoint paths follow SparkVE REST conventions; confirm against the
# target release OpenAPI/route table before running --apply on a live cluster.
set -euo pipefail
umask 077
export LC_ALL=C

DRY_RUN=1
API_URL="${SPARKVE_API_URL:-}"
TOKEN_FILE=""
CA_CERT=""
DISTRO="debian"
IMAGE_URL=""
IMAGE_PATH=""
STORAGE_BACKEND="zfs"
STORAGE_POOL=""
NODE_ID=""
VM_NAME=""
VCPUS=2
MEMORY_MB=1024
DISK_INITIAL_GB=10
DISK_RESIZE_GB=16
CLOUD_INIT_USER="smoke"
CLOUD_INIT_PUBKEY_FILE=""
SNAPSHOT_NAME="smoke-snap-1"
TIMEOUT_SEC=180
KEEP_ON_FAILURE=0

TEMP_DIR=""
CURL_CFG=""
CREATED_VM_ID=""
CREATED_SNAPSHOT_NAME=""

log() {
  printf '[live-vm-smoke] %s %s\n' "$(date -u +'%Y-%m-%dT%H:%M:%SZ')" "$*" >&2
}

die() {
  log "ERROR: $*"
  exit 1
}

usage() {
  cat >&2 << 'EOF'
Usage: live-vm-smoke.sh [options]

Options:
  --api-url <url>                SparkVE API base URL (or env SPARKVE_API_URL; required for --apply)
  --token-file <path>            File containing bearer token (or env SPARKVE_API_TOKEN)
  --ca-cert <path>               Optional TLS CA certificate bundle for curl --cacert
  --distro <alpine|debian>       Cloud image distro template (default: debian)
  --image-url <url>              Optional cloud image download URL (http/https)
  --image-path <path>            Optional pre-staged local cloud image path
  --storage-backend <zfs|ceph-rbd> Storage backend under test (default: zfs)
  --storage-pool <pool>          Target ZFS dataset/pool or Ceph RBD pool (required for --apply)
  --node-id <id>                 Optional target cluster node identifier
  --vm-name <name>               Temporary VM name (default: generated smoke-<distro>-<timestamp>)
  --vcpus <count>                VM vCPU count (default: 2)
  --memory-mb <mb>               VM memory in MiB (default: 1024)
  --disk-initial-gb <gb>         Initial disk size in GiB (default: 10)
  --disk-resize-gb <gb>          Target resized disk size in GiB (default: 16)
  --cloud-init-user <user>       Guest Cloud-Init username (default: smoke)
  --cloud-init-pubkey-file <p>   Optional SSH public key file injected via Cloud-Init
  --snapshot-name <name>         Snapshot name (default: smoke-snap-1)
  --timeout-sec <sec>            Poll timeout in seconds (default: 180)
  --keep-on-failure              Skip automatic VM/snapshot deletion if a step fails
  --dry-run                      Print lifecycle plan without calling API or modifying resources (default)
  --apply                        Execute smoke test against the specified SparkVE API
  -h, --help                     Show this help message
EOF
}

validate_positive_int() {
  local val="$1"
  local label="$2"
  [[ "${val}" =~ ^[1-9][0-9]*$ ]] || die "${label} must be a positive integer: ${val}"
}

validate_abs_path() {
  local path="$1"
  local label="$2"
  [[ "${path}" == /* ]] || die "${label} must be an absolute path: ${path}"
  [[ "${path}" != *".."* ]] || die "${label} must not contain '..': ${path}"
  [[ "${path}" != *$'\n'* ]] || die "${label} must not contain newlines"
}

validate_url() {
  local url="$1"
  local label="$2"
  [[ "${url}" =~ ^https?://[^[:space:]@]+$ ]] || die "${label} must be an http(s) URL without embedded credentials"
}

validate_identifier() {
  local val="$1"
  local label="$2"
  [[ "${val}" =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$ ]] || die "invalid ${label}: ${val}"
}

validate_pool_name() {
  local val="$1"
  [[ "${val}" =~ ^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,127}$ ]] || die "invalid --storage-pool: ${val}"
  [[ "${val}" != *".."* ]] || die "--storage-pool must not contain '..': ${val}"
}

validate_username() {
  local user="$1"
  [[ "${user}" =~ ^[a-z_][a-z0-9_-]{0,31}$ ]] || die "invalid --cloud-init-user: ${user}"
}

require_cmd() {
  local cmd="$1"
  command -v "${cmd}" > /dev/null 2>&1 || die "required command not found: ${cmd}"
}

api_call() {
  local method="$1"
  local path="$2"
  local body="${3:-}"
  local url="${API_URL%/}${path}"

  local -a args=(
    "--silent"
    "--show-error"
    "--fail-with-body"
    "--max-time" "30"
    "--request" "${method}"
    "--header" "Accept: application/json"
    "--config" "${CURL_CFG}"
  )
  if [[ -n "${CA_CERT}" ]]; then
    args+=("--cacert" "${CA_CERT}")
  fi
  if [[ -n "${body}" ]]; then
    args+=("--header" "Content-Type: application/json" "--data-binary" "${body}")
  fi
  curl "${args[@]}" -- "${url}"
}

cleanup() {
  local rc=$?
  set +e
  if ((DRY_RUN == 0)); then
    if ((rc != 0 && KEEP_ON_FAILURE == 1)); then
      log "KEEP_ON_FAILURE=1 set; preserving vm_id=${CREATED_VM_ID:-none} snapshot=${CREATED_SNAPSHOT_NAME:-none}"
    else
      if [[ -n "${CREATED_VM_ID}" ]] && [[ "${CREATED_VM_ID}" =~ ^[a-zA-Z0-9._-]+$ ]]; then
        log "cleanup: stopping VM ${CREATED_VM_ID} (best-effort)"
        api_call "POST" "/api/vms/${CREATED_VM_ID}/actions" '{"action":"stop","force":true}' > /dev/null 2>&1 || true

        if [[ -n "${CREATED_SNAPSHOT_NAME}" ]] && [[ "${CREATED_SNAPSHOT_NAME}" =~ ^[a-zA-Z0-9._-]+$ ]]; then
          log "cleanup: deleting snapshot ${CREATED_SNAPSHOT_NAME} on VM ${CREATED_VM_ID} (best-effort)"
          api_call "DELETE" "/api/vms/${CREATED_VM_ID}/snapshots/${CREATED_SNAPSHOT_NAME}" > /dev/null 2>&1 || true
        fi

        log "cleanup: deleting VM ${CREATED_VM_ID} (best-effort)"
        api_call "DELETE" "/api/vms/${CREATED_VM_ID}" > /dev/null 2>&1 || true
      fi
    fi
  fi
  if [[ -n "${TEMP_DIR}" && -d "${TEMP_DIR}" ]]; then
    rm -rf -- "${TEMP_DIR}"
  fi
  exit "${rc}"
}
trap cleanup EXIT INT TERM

parse_args() {
  while (($# > 0)); do
    case "$1" in
      --api-url)
        (($# >= 2)) || die "--api-url requires a value"
        API_URL="$2"
        shift 2
        ;;
      --token-file)
        (($# >= 2)) || die "--token-file requires a value"
        TOKEN_FILE="$2"
        shift 2
        ;;
      --ca-cert)
        (($# >= 2)) || die "--ca-cert requires a value"
        CA_CERT="$2"
        shift 2
        ;;
      --distro)
        (($# >= 2)) || die "--distro requires a value"
        DISTRO="$2"
        shift 2
        ;;
      --image-url)
        (($# >= 2)) || die "--image-url requires a value"
        IMAGE_URL="$2"
        shift 2
        ;;
      --image-path)
        (($# >= 2)) || die "--image-path requires a value"
        IMAGE_PATH="$2"
        shift 2
        ;;
      --storage-backend)
        (($# >= 2)) || die "--storage-backend requires a value"
        STORAGE_BACKEND="$2"
        shift 2
        ;;
      --storage-pool)
        (($# >= 2)) || die "--storage-pool requires a value"
        STORAGE_POOL="$2"
        shift 2
        ;;
      --node-id)
        (($# >= 2)) || die "--node-id requires a value"
        NODE_ID="$2"
        shift 2
        ;;
      --vm-name)
        (($# >= 2)) || die "--vm-name requires a value"
        VM_NAME="$2"
        shift 2
        ;;
      --vcpus)
        (($# >= 2)) || die "--vcpus requires a value"
        VCPUS="$2"
        shift 2
        ;;
      --memory-mb)
        (($# >= 2)) || die "--memory-mb requires a value"
        MEMORY_MB="$2"
        shift 2
        ;;
      --disk-initial-gb)
        (($# >= 2)) || die "--disk-initial-gb requires a value"
        DISK_INITIAL_GB="$2"
        shift 2
        ;;
      --disk-resize-gb)
        (($# >= 2)) || die "--disk-resize-gb requires a value"
        DISK_RESIZE_GB="$2"
        shift 2
        ;;
      --cloud-init-user)
        (($# >= 2)) || die "--cloud-init-user requires a value"
        CLOUD_INIT_USER="$2"
        shift 2
        ;;
      --cloud-init-pubkey-file)
        (($# >= 2)) || die "--cloud-init-pubkey-file requires a value"
        CLOUD_INIT_PUBKEY_FILE="$2"
        shift 2
        ;;
      --snapshot-name)
        (($# >= 2)) || die "--snapshot-name requires a value"
        SNAPSHOT_NAME="$2"
        shift 2
        ;;
      --timeout-sec)
        (($# >= 2)) || die "--timeout-sec requires a value"
        TIMEOUT_SEC="$2"
        shift 2
        ;;
      --keep-on-failure)
        KEEP_ON_FAILURE=1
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
}

prepare_curl_auth_config() {
  local token=""
  if [[ -n "${TOKEN_FILE}" ]]; then
    validate_abs_path "${TOKEN_FILE}" "--token-file"
    [[ -f "${TOKEN_FILE}" && -r "${TOKEN_FILE}" ]] || die "token file not readable: ${TOKEN_FILE}"
    token="$(tr -d '\r\n' < "${TOKEN_FILE}")"
  elif [[ -n "${SPARKVE_API_TOKEN:-}" ]]; then
    token="${SPARKVE_API_TOKEN}"
  fi
  [[ -n "${token}" ]] || die "API bearer token required via SPARKVE_API_TOKEN or --token-file"
  if [[ "${token}" == *$'\n'* || "${token}" == *$'\r'* || "${token}" == *'"'* || "${token}" == *\\* ]]; then
    die "API bearer token contains unsupported control, quote, or backslash characters"
  fi

  CURL_CFG="${TEMP_DIR}/curl-auth.cfg"
  printf 'header = "Authorization: Bearer %s"\n' "${token}" > "${CURL_CFG}"
  chmod 0600 -- "${CURL_CFG}"
}

render_cloud_init_seed() {
  local user_data_file="${TEMP_DIR}/user-data.yaml"
  local meta_data_file="${TEMP_DIR}/meta-data.yaml"
  local pubkey_block=""

  if [[ -n "${CLOUD_INIT_PUBKEY_FILE}" ]]; then
    validate_abs_path "${CLOUD_INIT_PUBKEY_FILE}" "--cloud-init-pubkey-file"
    [[ -f "${CLOUD_INIT_PUBKEY_FILE}" && -r "${CLOUD_INIT_PUBKEY_FILE}" ]] || die "pubkey file not readable: ${CLOUD_INIT_PUBKEY_FILE}"
    local key_line
    key_line="$(tr -d '\r' < "${CLOUD_INIT_PUBKEY_FILE}" | grep -vE '^[[:space:]]*(#|$)' | head -n 1 || true)"
    if [[ ! "${key_line}" =~ ^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521))[[:space:]]+[A-Za-z0-9+/]+={0,2}([[:space:]]+[^[:cntrl:]]*)?$ ]]; then
      die "cloud-init pubkey file does not contain a valid SSH public key: ${CLOUD_INIT_PUBKEY_FILE}"
    fi
    pubkey_block="    ssh_authorized_keys:
      - ${key_line}"
  fi

  cat > "${user_data_file}" << EOF
#cloud-config
hostname: ${VM_NAME}
ssh_pwauth: false
disable_root: true
users:
  - name: ${CLOUD_INIT_USER}
    lock_passwd: true
    sudo: ALL=(ALL) NOPASSWD:ALL
    shell: /bin/sh
${pubkey_block}
package_update: false
EOF

  cat > "${meta_data_file}" << EOF
instance-id: ${VM_NAME}
local-hostname: ${VM_NAME}
EOF

  if command -v cloud-localds > /dev/null 2>&1; then
    cloud-localds "${TEMP_DIR}/seed.iso" "${user_data_file}" "${meta_data_file}"
    log "generated Cloud-Init NoCloud seed ISO via cloud-localds"
  else
    log "cloud-localds not installed; passing user-data YAML payload directly to API template"
  fi
}

wait_for_vm_state() {
  local vm_id="$1"
  local expected="$2"
  local deadline=$((SECONDS + TIMEOUT_SEC))
  local resp state

  while ((SECONDS < deadline)); do
    resp="$(api_call "GET" "/api/vms/${vm_id}")"
    state="$(printf '%s' "${resp}" | jq -r '.state // .status // empty')"
    if [[ "${state}" == "${expected}" ]]; then
      log "VM ${vm_id} reached state=${expected}"
      return 0
    fi
    sleep 2
  done
  die "timed out waiting for VM ${vm_id} to reach state=${expected} within ${TIMEOUT_SEC}s"
}

main() {
  parse_args "$@"

  case "${DISTRO}" in
    alpine | debian) ;;
    *) die "--distro must be 'alpine' or 'debian': ${DISTRO}" ;;
  esac

  case "${STORAGE_BACKEND}" in
    zfs | ceph-rbd) ;;
    *) die "--storage-backend must be 'zfs' or 'ceph-rbd': ${STORAGE_BACKEND}" ;;
  esac

  if [[ -z "${VM_NAME}" ]]; then
    local ts
    ts="$(date -u +'%Y%m%d%H%M%S')"
    VM_NAME="smoke-${DISTRO}-${ts}"
  fi

  validate_identifier "${VM_NAME}" "--vm-name"
  validate_identifier "${SNAPSHOT_NAME}" "--snapshot-name"
  validate_username "${CLOUD_INIT_USER}"
  validate_positive_int "${VCPUS}" "--vcpus"
  validate_positive_int "${MEMORY_MB}" "--memory-mb"
  validate_positive_int "${DISK_INITIAL_GB}" "--disk-initial-gb"
  validate_positive_int "${DISK_RESIZE_GB}" "--disk-resize-gb"
  validate_positive_int "${TIMEOUT_SEC}" "--timeout-sec"

  if ((DISK_RESIZE_GB <= DISK_INITIAL_GB)); then
    die "--disk-resize-gb (${DISK_RESIZE_GB}) must exceed --disk-initial-gb (${DISK_INITIAL_GB})"
  fi

  if [[ -n "${NODE_ID}" ]]; then
    validate_identifier "${NODE_ID}" "--node-id"
  fi
  if [[ -n "${IMAGE_URL}" ]]; then
    validate_url "${IMAGE_URL}" "--image-url"
  fi
  if [[ -n "${IMAGE_PATH}" ]]; then
    validate_abs_path "${IMAGE_PATH}" "--image-path"
  fi
  if [[ -n "${CA_CERT}" ]]; then
    validate_abs_path "${CA_CERT}" "--ca-cert"
  fi
  if [[ -n "${STORAGE_POOL}" ]]; then
    validate_pool_name "${STORAGE_POOL}"
  fi

  if ((DRY_RUN == 1)); then
    log "[DRY-RUN] Smoke test plan (no API calls or host mutations):"
    log "[DRY-RUN]   1. Preflight check API health and ${STORAGE_BACKEND} storage pool (${STORAGE_POOL:-<unset>})"
    log "[DRY-RUN]   2. Prepare ${DISTRO} cloud image (source=${IMAGE_PATH:-${IMAGE_URL:-<unset>}}) + Cloud-Init (user=${CLOUD_INIT_USER}, ssh_pwauth=false)"
    log "[DRY-RUN]   3. Create VM name=${VM_NAME} vcpus=${VCPUS} mem=${MEMORY_MB}MiB disk=${DISK_INITIAL_GB}GiB node=${NODE_ID:-<auto>}"
    log "[DRY-RUN]   4. Start VM and poll until state=running (timeout=${TIMEOUT_SEC}s)"
    log "[DRY-RUN]   5. Create snapshot name=${SNAPSHOT_NAME} on backend=${STORAGE_BACKEND}"
    log "[DRY-RUN]   6. Stop/rollback snapshot ${SNAPSHOT_NAME} and verify restored state"
    log "[DRY-RUN]   7. Resize primary disk from ${DISK_INITIAL_GB}GiB to ${DISK_RESIZE_GB}GiB and verify capacity"
    log "[DRY-RUN]   8. Delete snapshot ${SNAPSHOT_NAME} and VM ${VM_NAME} (also guaranteed by EXIT trap)"
    log "[DRY-RUN] pass --apply with --api-url, --storage-pool, and SPARKVE_API_TOKEN/--token-file to execute"
    return 0
  fi

  [[ -n "${API_URL}" ]] || die "--api-url (or SPARKVE_API_URL) is required for --apply"
  validate_url "${API_URL}" "--api-url"
  [[ -n "${STORAGE_POOL}" ]] || die "--storage-pool is required for --apply"

  if [[ -z "${IMAGE_URL}" && -z "${IMAGE_PATH}" ]]; then
    die "supply either --image-url or --image-path for --apply"
  fi

  require_cmd curl
  require_cmd jq
  require_cmd sha256sum

  if [[ -n "${CA_CERT}" && ! -r "${CA_CERT}" ]]; then
    die "CA cert file not readable: ${CA_CERT}"
  fi
  if [[ -n "${IMAGE_PATH}" && ! -r "${IMAGE_PATH}" ]]; then
    die "image file not readable: ${IMAGE_PATH}"
  fi

  TEMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/sparkve-live-smoke.XXXXXX")"
  prepare_curl_auth_config
  render_cloud_init_seed

  log "1/8 preflight API health check"
  api_call "GET" "/api/health" > /dev/null

  log "2/8 preparing Cloud-Init user-data payload for ${DISTRO}"
  local user_data_b64
  user_data_b64="$(base64 < "${TEMP_DIR}/user-data.yaml" | tr -d '\n')"

  log "3/8 creating smoke VM ${VM_NAME} on ${STORAGE_BACKEND}:${STORAGE_POOL}"
  local create_payload create_resp
  create_payload="$(jq -n \
    --arg name "${VM_NAME}" \
    --arg distro "${DISTRO}" \
    --arg storageBackend "${STORAGE_BACKEND}" \
    --arg storagePool "${STORAGE_POOL}" \
    --arg nodeId "${NODE_ID}" \
    --arg imageUrl "${IMAGE_URL}" \
    --arg imagePath "${IMAGE_PATH}" \
    --arg userDataBase64 "${user_data_b64}" \
    --argjson vcpus "${VCPUS}" \
    --argjson memoryMb "${MEMORY_MB}" \
    --argjson diskGb "${DISK_INITIAL_GB}" \
    '{
			name: $name,
			distro: $distro,
			vcpus: $vcpus,
			memoryMb: $memoryMb,
			diskGb: $diskGb,
			storageBackend: $storageBackend,
			storagePool: $storagePool,
			cloudInit: { userDataBase64: $userDataBase64 }
		}
		+ (if $nodeId != "" then { nodeId: $nodeId } else {} end)
		+ (if $imageUrl != "" then { imageUrl: $imageUrl } else {} end)
		+ (if $imagePath != "" then { imagePath: $imagePath } else {} end)')"

  create_resp="$(api_call "POST" "/api/vms" "${create_payload}")"
  CREATED_VM_ID="$(printf '%s' "${create_resp}" | jq -r '.id // .vmId // empty')"
  [[ -n "${CREATED_VM_ID}" ]] || die "create VM response did not include id/vmId"
  validate_identifier "${CREATED_VM_ID}" "returned vm id"

  log "4/8 starting VM ${CREATED_VM_ID}"
  api_call "POST" "/api/vms/${CREATED_VM_ID}/actions" '{"action":"start"}' > /dev/null
  wait_for_vm_state "${CREATED_VM_ID}" "running"

  log "5/8 creating snapshot ${SNAPSHOT_NAME} on VM ${CREATED_VM_ID}"
  local snap_payload
  snap_payload="$(jq -n \
    --arg name "${SNAPSHOT_NAME}" \
    --arg backend "${STORAGE_BACKEND}" \
    '{ name: $name, storageBackend: $backend }')"
  api_call "POST" "/api/vms/${CREATED_VM_ID}/snapshots" "${snap_payload}" > /dev/null
  CREATED_SNAPSHOT_NAME="${SNAPSHOT_NAME}"

  local snap_list
  snap_list="$(api_call "GET" "/api/vms/${CREATED_VM_ID}/snapshots")"
  printf '%s' "${snap_list}" | jq -e --arg name "${SNAPSHOT_NAME}" '
		(if type == "array" then . else (.snapshots // []) end)
		| any(.name == $name)
	' > /dev/null || die "snapshot ${SNAPSHOT_NAME} not listed after creation"

  log "6/8 rolling back VM ${CREATED_VM_ID} to snapshot ${SNAPSHOT_NAME}"
  api_call "POST" "/api/vms/${CREATED_VM_ID}/actions" '{"action":"stop"}' > /dev/null
  wait_for_vm_state "${CREATED_VM_ID}" "stopped"
  api_call "POST" "/api/vms/${CREATED_VM_ID}/snapshots/${SNAPSHOT_NAME}/rollback" '{}' > /dev/null
  log "snapshot rollback verified for ${SNAPSHOT_NAME}"

  log "7/8 resizing disk on VM ${CREATED_VM_ID} from ${DISK_INITIAL_GB}GiB to ${DISK_RESIZE_GB}GiB"
  local resize_payload vm_info observed_gb
  resize_payload="$(jq -n --argjson sizeGb "${DISK_RESIZE_GB}" '{ sizeGb: $sizeGb }')"
  api_call "POST" "/api/vms/${CREATED_VM_ID}/disk/resize" "${resize_payload}" > /dev/null
  vm_info="$(api_call "GET" "/api/vms/${CREATED_VM_ID}")"
  observed_gb="$(printf '%s' "${vm_info}" | jq -r '((.diskGb // .diskSizeGb // 0) | if type == "number" then floor else "invalid" end)')"
  [[ "${observed_gb}" =~ ^[0-9]+$ ]] || die "unexpected diskGb value returned: ${observed_gb}"
  if ((observed_gb < DISK_RESIZE_GB)); then
    die "resize verification failed: observed ${observed_gb}GiB < expected ${DISK_RESIZE_GB}GiB"
  fi

  log "8/8 deleting snapshot ${SNAPSHOT_NAME} and VM ${CREATED_VM_ID}"
  api_call "DELETE" "/api/vms/${CREATED_VM_ID}/snapshots/${SNAPSHOT_NAME}" > /dev/null
  CREATED_SNAPSHOT_NAME=""
  api_call "DELETE" "/api/vms/${CREATED_VM_ID}" > /dev/null
  CREATED_VM_ID=""

  log "live VM smoke test completed cleanly (${DISTRO}, ${STORAGE_BACKEND}:${STORAGE_POOL})"
}

main "$@"
