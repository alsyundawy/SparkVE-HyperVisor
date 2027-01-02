// Package api implements the SparkVE-HyperVisor HTTP REST control-plane API.
package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/captcha"
	"github.com/sparkve/sparkved/internal/console"
	"github.com/sparkve/sparkved/internal/db"
	"github.com/sparkve/sparkved/internal/events"
	"github.com/sparkve/sparkved/internal/hypervisor"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/opsanalytics"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/reconcile"
	"github.com/sparkve/sparkved/internal/secrets"
	"github.com/sparkve/sparkved/internal/totp"
	"github.com/sparkve/sparkved/internal/tsdb"
)

// Version reports the semantic release version of sparkved.
const (
	Version         = "0.15.1"
	genesisHash     = "0000000000000000000000000000000000000000000000000000000000000000"
	maxAuditEntries = 500
)

var (
	validNetName       = regexp.MustCompile(`^(vmbr|bond|vlan)[0-9]{1,4}(\.[0-9]{1,4})?$`)
	validNetSlave      = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,15}$`)
	validPoolName      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{1,48}$`)
	validCephPoolName  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,48}$`)
	validIPPoolName    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,48}$`)
	validTemplateName  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,63}$`)
	validVMHostName    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,61}$`)
	validImageFile     = regexp.MustCompile(`(?i)^[a-zA-Z0-9][a-zA-Z0-9._-]{2,118}\.(iso|qcow2|raw|img)$`)
	validStorageTypes  = map[string]bool{"Local": true, "Ceph-RBD": true, "NFS": true, "ZFS": true, "iSCSI": true, "CIFS": true, "SMB": true, "CIFS/SMB": true, "Btrfs": true, "S3": true, "PBS": true}
	validNetTypes      = map[string]bool{"bridge": true, "bond": true, "vlan": true}
	validImageKinds    = map[string]bool{"iso": true, "base-image": true}
	validImageFormats  = map[string]bool{"iso": true, "qcow2": true, "raw": true}
	validBackupModes   = map[string]bool{"snapshot": true, "suspend": true, "stop": true}
	validCompressions  = map[string]bool{"zstd": true, "lz4": true, "gzip": true, "pigz": true, "lzo": true, "none": true}
	validOrchestrators = map[string]bool{"docker": true, "podman": true, "vagrant": true, "kubernetes": true}
	validProviders     = map[string]bool{"vmware": true, "proxmox": true}
	validFWDirections  = map[string]bool{"in": true, "out": true, "forward": true}
	validFWProtocols   = map[string]bool{"tcp": true, "udp": true, "icmp": true, "all": true}
	validFWActions     = map[string]bool{"accept": true, "drop": true, "reject": true}
	validMigSources    = map[string]bool{"kvm-live": true, "proxmox-vma": true, "vmware-v2v": true}
	validMigModes      = map[string]bool{"live-precopy": true, "live-postcopy": true, "offline": true, "import": true}
	validPortSpec      = regexp.MustCompile(`^([0-9]{1,5}(-[0-9]{1,5})?(,[0-9]{1,5}(-[0-9]{1,5})?)*|any|\*)$`)
	validVMAFile       = regexp.MustCompile(`(?i)^[a-zA-Z0-9][a-zA-Z0-9._-]{0,180}\.vma(\.(zst|gz|lzo))?$`)
	validOrchName      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,62}$`)
	blockedKeys        = map[string]bool{"__proto__": true, "constructor": true, "prototype": true}
)

var endpointCapabilities = []models.EndpointCapability{
	{Method: "GET", Path: "/api/health", Permission: "public", Mode: "live-host", Note: "Real host & HypervisorDriver health"},
	{Method: "GET", Path: "/api/metrics", Permission: "metrics:scrape or cluster:read", Mode: "live-host", Note: "Prometheus 0.0.4 exposition of live host, VM, quorum, etcd, Ceph & SSE metrics"},
	{Method: "GET", Path: "/api/host/hardware", Permission: "cluster:read", Mode: "live-host", Note: "Extended Linux sysfs inventory (NUMA, IOMMU, hugepages, TPM, PCI/GPU)"},
	{Method: "GET", Path: "/api/cluster/drs/recommendations", Permission: "cluster:read", Mode: "live-host", Note: "Advisory-first DRS placement recommendations (read-only)"},
	{Method: "GET", Path: "/api/cluster/ha/admission", Permission: "cluster:read", Mode: "live-host", Note: "N+1 HA memory failover admission control check"},
	{Method: "GET", Path: "/api/telemetry/history", Permission: "cluster:read", Mode: "live-host", Note: "Downsampled real host telemetry history (1h, 24h, 7d, 30d)"},
	{Method: "GET", Path: "/api/catalog/virtio-win", Permission: "cluster:read", Mode: "durable-config", Note: "VirtIO-Win 0.1.302 curated catalog (9 families incl. qxldod)"},
	{Method: "POST", Path: "/api/instances/{id}/console-ticket", Permission: "vm:operate", Mode: "live-host", Note: "Single-use HMAC console ticket (503 when hypervisor unavailable)"},
	{Method: "POST", Path: "/api/instances/{id}/qga", Permission: "vm:read / vm:operate", Mode: "real-qga-or-503", Note: "Allowlisted QGA Unix socket RPC (guest-exec forbidden; 503 when QGA socket absent or RPC fails)"},
	{Method: "POST", Path: "/api/cluster/migrate/preflight", Permission: "vm:migrate", Mode: "live-host", Note: "CPU/NUMA/PCI/block-mirror compatibility & TLS migration URI check"},
	{Method: "POST", Path: "/api/cluster/upgrade/plan", Permission: "cluster:manage", Mode: "live-host", Note: "Quorum-preserving rolling upgrade drain order planner"},
	{Method: "POST", Path: "/api/cloudinit/preview", Permission: "storage:manage", Mode: "durable-config", Note: "Validated NoCloud user-data/meta-data/network-config generator"},
	{Method: "POST", Path: "/api/network/sdn/preview", Permission: "network:manage", Mode: "durable-config", Note: "OVS/VXLAN, FRR EVPN, WireGuard & dual-stack dnsmasq preview (appliedToHost: false)"},
	{Method: "POST", Path: "/api/storage/san/validate", Permission: "storage:manage", Mode: "durable-config", Note: "NFS, iSCSI & NVMe-oF target URI validator"},
	{Method: "GET", Path: "/api/host/iommu-check", Permission: "cluster:read", Mode: "live-host", Note: "Real Linux sysfs PCI/IOMMU group isolation check"},
	{Method: "POST", Path: "/api/auth/mfa/totp/setup, /verify", Permission: "cluster:read", Mode: "live-host", Note: "RFC 6238 TOTP secret/URI generator & constant-time verifier"},
	{Method: "POST", Path: "/api/auth/oidc/pkce", Permission: "cluster:read", Mode: "live-host", Note: "SSRF-guarded OIDC issuer validator & RFC 7636 PKCE S256 pair"},
	{Method: "POST", Path: "/api/orchestrators/{kind}/inspect-command", Permission: "cluster:read", Mode: "durable-config", Note: "Shell-free argv-only orchestrator inspect command builder"},
	{Method: "POST", Path: "/api/windows/profiles/validate", Permission: "cluster:read", Mode: "durable-config", Note: "Windows OS compatibility guardrails (A-H) Secure Boot/vTPM 2.0 downgrade guard & EOL VLAN isolation checker"},
	{Method: "POST", Path: "/api/instances/hotplug/validate", Permission: "vm:operate", Mode: "durable-config", Note: "vCPU/RAM hotplug bounds & no-live-shrink validator"},
	{Method: "POST", Path: "/api/instances/snapshots/validate-chain", Permission: "vm:read", Mode: "durable-config", Note: "Snapshot volume-chain cycle & child-dependency checker"},
	{Method: "POST", Path: "/api/lxc/command-preview", Permission: "cluster:manage", Mode: "durable-config", Note: "Shell-free argv-only LXC clone/lifecycle/cgroups v2 builder"},
	{Method: "GET", Path: "/api/audit/siem-export", Permission: "cluster:read", Mode: "live-host", Note: "RFC 5424 structured syslog audit stream export (anti-CRLF)"},
	{Method: "POST", Path: "/api/cluster/enroll", Permission: "cluster:manage", Mode: "live-host", Note: "ECDSA P-256 node CSR signing via LoadRootCA (503 when CA cert/key unset)"},
	{Method: "POST", Path: "/api/cluster/ca/revoke", Permission: "cluster:manage", Mode: "durable-config", Note: "Certificate serial revocation registry update"},
	{Method: "GET", Path: "/api/cluster/reconcile", Permission: "cluster:read", Mode: "live-host", Note: "ADR-007 advisory desired-vs-observed VM drift plan (read-only)"},
	{Method: "PUT/DELETE", Path: "/api/cluster/desired-state/{id}", Permission: "cluster:manage", Mode: "live-host", Note: "Sets or deletes ADR-007 desired VM state entries for drift detection"},
	{Method: "GET", Path: "/api/host/smart", Permission: "cluster:read", Mode: "live-host", Note: "Shell-free smartctl JSON probe across physical block devices (503 when absent)"},
	{Method: "GET/POST", Path: "/api/system/outbox, /api/system/outbox/dispatch", Permission: "cluster:read / cluster:manage", Mode: "live-host", Note: "PostgreSQL transactional domain_events outbox status & SSE relay"},
	{Method: "GET", Path: "/api/system/db-entities", Permission: "cluster:read", Mode: "live-host", Note: "Live row counts across 20+ durable PostgreSQL tables"},
	{Method: "POST/GET", Path: "/api/auth/mfa/totp/enroll, /confirm, /api/auth/mfa/status", Permission: "cluster:read", Mode: "live-host", Note: "Per-user TOTP enrollment with replay protection & recovery codes"},
	{Method: "POST", Path: "/api/cluster/migrate/command-preview", Permission: "vm:migrate", Mode: "durable-config", Note: "Shell-free rbd cp & TLS-only virt-v2v argv builder"},
	{Method: "GET", Path: "/api/system/updates/pending", Permission: "cluster:read", Mode: "live-host", Note: "Read-only apt-get --just-print upgrade parser"},
	{Method: "GET", Path: "/api/instances/{id}/console/ws", Permission: "single-use ticket", Mode: "live-host", Note: "RFC 6455 WebSocket console relay with per-kind target routing (503 when target unset)"},
	{Method: "GET", Path: "/api/instances/{id}/console/virt-viewer", Permission: "vm:operate", Mode: "live-host", Note: "Downloads LF-only virt-viewer (.vv) descriptor for SPICE/VNC (503 when host/port unset)"},
	{Method: "POST", Path: "/api/host/vfio-xml", Permission: "cluster:read", Mode: "durable-config", Note: "Validated libvirt VFIO PCI hostdev XML generator"},
	{Method: "POST", Path: "/api/tenants/quota/check", Permission: "cluster:read", Mode: "durable-config", Note: "Multi-tenant hard ceiling check & monthly showback estimator"},
	{Method: "POST", Path: "/api/network/dry-run", Permission: "network:manage", Mode: "live-host", Note: "Read-only /etc/network/interfaces diff preview (appliedToHost: false)"},
	{Method: "POST", Path: "/api/windows/domain-xml", Permission: "vm:create", Mode: "durable-config", Note: "Full Windows KVM/libvirt XML builder (OVMF SB, swtpm vTPM 2.0, Hyper-V, QGA, VirtIO-Win)"},
	{Method: "POST", Path: "/api/cluster/fence/plan, /redfish-reset", Permission: "cluster:manage", Mode: "live-host", Note: "IPMI argv, watchdog probe, failover order & Redfish v1 HTTPS power control"},
	{Method: "GET", Path: "/api/lxc/containers", Permission: "cluster:read", Mode: "live-host", Note: "Live host lxc-ls --fancy container listing (503 when lxc-ls absent)"},
	{Method: "GET", Path: "/api/storage/discovery", Permission: "cluster:read", Mode: "live-host", Note: "Read-only LVM, NFS/CephFS mounts, iSCSI & multipath discovery"},
	{Method: "GET", Path: "/api/network/runtime", Permission: "cluster:read", Mode: "live-host", Note: "Read-only nftables, OVS, WireGuard & FRR runtime status"},
	{Method: "GET", Path: "/api/orchestrators/{kind}/runtime", Permission: "cluster:read", Mode: "live-host", Note: "Live host docker/podman/vagrant/kubectl CLI probes"},
	{Method: "POST", Path: "/api/cluster/slo/calculate", Permission: "cluster:read", Mode: "durable-config", Note: "Empirical RTO/RPO/detection/fencing SLO calculator from drill timestamps"},
	{Method: "POST", Path: "/api/integrations/proxmox/vma/inspect", Permission: "cluster:read", Mode: "live-host", Note: "Native Go Proxmox VMA header & config blob reader (os.OpenRoot confined)"},
	{Method: "POST", Path: "/api/auth/abac/check", Permission: "cluster:read", Mode: "durable-config", Note: "Deny-overrides-allow ABAC scope evaluator (IAM-03)"},
	{Method: "POST", Path: "/api/backups/rpo/check", Permission: "cluster:read", Mode: "durable-config", Note: "Backup RPO compliance & GFS retention selector (BKP-03)"},
	{Method: "POST", Path: "/api/cluster/quorum/evaluate", Permission: "cluster:read", Mode: "durable-config", Note: "Strict majority quorum & safe maintenance drain evaluator"},
	{Method: "POST", Path: "/api/instances/qemu-args", Permission: "vm:create", Mode: "durable-config", Note: "Shell-free qemu-system-x86_64 argv builder incl. DisableVhostNet mitigation"},
	{Method: "POST", Path: "/api/auth/ldap/validate", Permission: "cluster:manage", Mode: "durable-config", Note: "LDAPS-only config validator & RFC 4515 filter preview (CWE-90)"},
	{Method: "POST", Path: "/api/auth/saml/validate", Permission: "cluster:manage", Mode: "durable-config", Note: "SAML 2.0 AuthnRequest builder & structural/anti-XXE response validator (CWE-611; signatureVerified: false)"},
	{Method: "GET", Path: "/api/host/discovery", Permission: "cluster:read", Mode: "live-host", Note: "Real Linux /proc, /sys, /dev/kvm discovery"},
	{Method: "GET", Path: "/api/telemetry", Permission: "cluster:read", Mode: "live-host", Note: "Live host snapshot from sparkve-agent"},
	{Method: "GET", Path: "/api/cluster/overview", Permission: "cluster:read", Mode: "live-host", Note: "Observed host + persisted definitions"},
	{Method: "GET", Path: "/api/audit", Permission: "cluster:read", Mode: "durable-config", Note: "SHA-256 hash-chained audit trail"},
	{Method: "GET", Path: "/api/audit/verify", Permission: "cluster:read", Mode: "live-host", Note: "Verifies SHA-256 audit hash chain integrity"},
	{Method: "GET", Path: "/api/meta/capabilities", Permission: "cluster:read", Mode: "live-host", Note: "Honest endpoint execution-mode inventory"},
	{Method: "GET", Path: "/api/events", Permission: "cluster:read", Mode: "live-host", Note: "Authenticated SSE event stream with monotonic seq & Last-Event-ID replay"},
	{Method: "GET/POST/PUT/DELETE", Path: "/api/storages", Permission: "storage:manage", Mode: "live-host", Note: "Storage definitions verified live against OpenZFS & Ceph-RBD pools when reachable"},
	{Method: "GET/POST/DELETE", Path: "/api/storages/{id}/rbd-images", Permission: "cluster:read / storage:manage", Mode: "live-host", Note: "Real Ceph RBD ls/create/rm (503 when rbd CLI unreachable)"},
	{Method: "GET/POST/DELETE", Path: "/api/images", Permission: "storage:manage", Mode: "live-host", Note: "ISO/base-image registry merged with real files in SPARKVE_ISO_DIR"},
	{Method: "POST", Path: "/api/images/upload", Permission: "storage:manage", Mode: "live-host", Note: "Streaming SPARKVE_MAX_UPLOAD_BYTES-capped upload confined via os.OpenRoot with SHA-256"},
	{Method: "GET/POST/PUT/DELETE", Path: "/api/cloudinit-templates", Permission: "storage:manage", Mode: "durable-config", Note: "Cloud-Init YAML template CRUD"},
	{Method: "GET", Path: "/api/networks/interfaces-config", Permission: "cluster:read", Mode: "durable-config", Note: "Debian /etc/network/interfaces preview (appliedToHost: false)"},
	{Method: "GET/POST/PUT/DELETE", Path: "/api/networks", Permission: "network:manage", Mode: "durable-config", Note: "Bridge/bond/VLAN metadata definitions"},
	{Method: "GET/POST/PUT/DELETE", Path: "/api/ip-pools", Permission: "network:manage", Mode: "durable-config", Note: "IPAM CRUD, /stats, /assign (capacity 409) & /release"},
	{Method: "GET/POST/DELETE", Path: "/api/backups", Permission: "backup:manage", Mode: "durable-config", Note: "Backup schedules & archive record cleanup"},
	{Method: "POST", Path: "/api/backups/{id}/run, archives/{id}/restore", Permission: "backup:manage", Mode: "unavailable-503", Note: "Requires QEMU dirty-bitmap & storage backend"},
	{Method: "POST", Path: "/api/backups/swtpm/package", Permission: "backup:manage", Mode: "live-host", Note: "Packages swtpm vTPM 2.0 NVRAM permall files into manifest or SPKVBKP2 encrypted archive"},
	{Method: "POST", Path: "/api/cluster/locks/force-unlock", Permission: "cluster:manage (SuperAdmin)", Mode: "live-host", Note: "Atomically deletes a confirmed stale resource_locks row with immutable audit log"},
	{Method: "GET/POST/PUT/DELETE", Path: "/api/instances*", Permission: "vm:*", Mode: "live-host", Note: "Pure-Go libvirt + qemu-img/RBD disk provisioning, Cloud-Init seed ISO, resource resize & snapshot rollback (503 when unavailable)"},
	{Method: "GET/POST", Path: "/api/nodes/{id}/maintenance", Permission: "cluster:read / cluster:manage", Mode: "live-host", Note: "Quorum-guarded node maintenance toggle backed by Corosync votequorum (409 on quorum loss)"},
	{Method: "GET/POST/DELETE", Path: "/api/orchestrators/{kind}", Permission: "cluster:manage", Mode: "durable-config", Note: "Docker, Podman, Vagrant, Kubernetes plans (metadataOnly: true)"},
	{Method: "POST", Path: "/api/orchestrators/{kind}/{id}/action", Permission: "cluster:manage", Mode: "unavailable-503", Note: "Runtime actions require orchestrator binary + hypervisor"},
	{Method: "GET/POST/DELETE", Path: "/api/ceph/plans", Permission: "storage:manage", Mode: "durable-config", Note: "Desired Ceph bootstrap & node plans (metadataOnly: true)"},
	{Method: "GET/POST", Path: "/api/ceph/status, /api/ceph/actions", Permission: "cluster:read / storage:manage", Mode: "live-host", Note: "Live ceph status -f json + safe refresh & pool scrub actions"},
	{Method: "GET", Path: "/api/system/db-status", Permission: "cluster:read", Mode: "live-host", Note: "Live PostgreSQL connectivity & schema version probe"},
	{Method: "GET/POST/PUT/DELETE", Path: "/api/firewall/rules", Permission: "network:manage", Mode: "durable-config", Note: "Firewall rule metadata & nftables preview (appliedToHost: false)"},
	{Method: "GET", Path: "/api/firewall/nftables-config", Permission: "cluster:read", Mode: "durable-config", Note: "Debian /etc/nftables.conf preview"},
	{Method: "GET/POST/PUT/DELETE", Path: "/api/snapshots/policies", Permission: "backup:manage", Mode: "durable-config", Note: "Snapshot policy metadata"},
	{Method: "POST", Path: "/api/snapshots/run", Permission: "backup:manage", Mode: "live-host", Note: "Runs real libvirt snapshots across matched policy scope (503 when unavailable)"},
	{Method: "GET/POST/PUT/DELETE", Path: "/api/integrations/{provider}", Permission: "cluster:manage", Mode: "durable-config", Note: "VMware/Proxmox connection metadata (no plaintext passwords)"},
	{Method: "POST", Path: "/api/integrations/{provider}/{id}/test", Permission: "cluster:manage", Mode: "unavailable-503", Note: "SSRF-guarded test; requires govc/PVE connector"},
	{Method: "POST", Path: "/api/integrations/proxmox/vma/scan", Permission: "cluster:read", Mode: "live-host", Note: "Path-confined directory scan under SPARKVE_VMA_BACKUP_DIR"},
	{Method: "POST", Path: "/api/integrations/proxmox/vma/import", Permission: "vm:create", Mode: "unavailable-503", Note: "Requires Native Go VMA decoder or vma CLI, zstd, and KVM/QEMU runtime"},
	{Method: "GET/POST/DELETE", Path: "/api/migrations", Permission: "vm:migrate", Mode: "durable-config", Note: "Migration/import plan queue"},
	{Method: "GET", Path: "/api/system/updates", Permission: "cluster:read", Mode: "live-host", Note: "Read-only apt-get/dpkg availability check"},
	{Method: "GET/POST", Path: "/api/terminal/status, /api/terminal/run-diagnostic", Permission: "cluster:read", Mode: "live-host", Note: "Allowlisted read-only host diagnostics & PTY availability"},
	{Method: "GET", Path: "/api/auth/captcha", Permission: "public", Mode: "live-host", Note: "Rate-limited 6-char case-sensitive Go Bold tilted bright-color PNG CAPTCHA challenge (600x108, 120/min) for login"},
	{Method: "GET", Path: "/api/meta/boot-logo", Permission: "cluster:read", Mode: "live-host", Note: "ASCII boot splash banner & interactive PTY availability"},
	{Method: "POST", Path: "/api/images/inspect-vmdk", Permission: "storage:manage", Mode: "live-host", Note: "os.OpenRoot-confined VMDK header validation & qemu-img argv builder"},
	{Method: "POST", Path: "/api/images/inspect-ova", Permission: "storage:manage", Mode: "live-host", Note: "os.OpenRoot-confined OVA archive inspector (anti-XXE, zip-slip guarded)"},
	{Method: "POST", Path: "/api/images/inspect-ct", Permission: "storage:manage", Mode: "live-host", Note: "os.OpenRoot-confined LXC CT archive magic-byte & tar inspector"},
	{Method: "GET", Path: "/api/telemetry/deep", Permission: "cluster:read", Mode: "live-host", Note: "Deep Linux host telemetry snapshot"},
	{Method: "POST", Path: "/api/observability/sla/summary", Permission: "cluster:read", Mode: "durable-config", Note: "Empirical SLA availability & downtime summary calculator"},
	{Method: "GET", Path: "/api/observability/sla/live", Permission: "cluster:read", Mode: "live-host", Note: "SLA v2 calendar-accurate dual-plane live status (INSUFFICIENT_DATA when coverage < 95%)"},
	{Method: "GET/POST", Path: "/api/observability/sla/reports", Permission: "cluster:read / cluster:manage", Mode: "durable-config", Note: "Immutable SLA v2 report snapshots with canonical JSON SHA-256 fingerprint"},
	{Method: "GET", Path: "/api/observability/http-latency", Permission: "cluster:read", Mode: "live-host", Note: "Bounded per-route-template HTTP latency histogram (p50/p95/p99)"},
	{Method: "POST", Path: "/api/backups/prune/simulate", Permission: "cluster:read", Mode: "durable-config", Note: "Dry-run ISO-week GFS prune simulator preserving protected archives"},
	{Method: "GET/POST", Path: "/api/storages/capabilities, /api/storages/validate, /api/storages/{id}/probe", Permission: "cluster:read / storage:manage", Mode: "live-host", Note: "Storage backend registry, config validator & non-destructive read-only probe"},
	{Method: "GET", Path: "/api/ops/summary, /api/ops/{domain}/telemetry, /api/ops/{domain}/analytics", Permission: "cluster:read", Mode: "live-host", Note: "Per-domain OPERATIONS telemetry & analytics across all 9 domains (fail-closed 503)"},
	{Method: "POST", Path: "/api/terminal/ticket", Permission: "cluster:manage (SuperAdmin)", Mode: "live-host", Note: "Issues 30s single-use CSPRNG ticket for interactive host PTY (503 when disabled)"},
	{Method: "GET", Path: "/api/terminal/ws", Permission: "single-use ticket", Mode: "live-host", Note: "Origin-checked RFC 6455 interactive Linux PTY WebSocket relay"},
	{Method: "GET", Path: "/api/auth/status", Permission: "public", Mode: "live-host", Note: "Reports setup/env-bootstrap/session state without exposing users or secrets"},
	{Method: "POST", Path: "/api/auth/setup", Permission: "public (one-time)", Mode: "durable-config", Note: "One-time first-run SuperAdmin claim (permanently locked once any user or env password exists)"},
	{Method: "POST", Path: "/api/auth/login", Permission: "public (rate-limited)", Mode: "durable-config", Note: "PBKDF2-SHA256 login with 6-char CAPTCHA, 10x/15m lock, and optional TOTP MFA challenge"},
	{Method: "POST", Path: "/api/auth/login/mfa", Permission: "public (challenge-gated)", Mode: "live-host", Note: "Completes login by verifying single-use TOTP or recovery code against MFA challenge"},
	{Method: "POST", Path: "/api/auth/logout", Permission: "authenticated", Mode: "live-host", Note: "Revokes current opaque Bearer session token"},
	{Method: "GET", Path: "/api/auth/me", Permission: "cluster:read", Mode: "live-host", Note: "Returns current authenticated user principal"},
	{Method: "POST/DELETE", Path: "/api/auth/users, /api/auth/users/{id}", Permission: "rbac:manage", Mode: "durable-config", Note: "Creates or removes local RBAC users (purges sessions and TOTP enrollment on delete)"},
	{Method: "POST/DELETE", Path: "/api/auth/tokens, /api/auth/tokens/{id}", Permission: "rbac:manage", Mode: "durable-config", Note: "Issues or revokes scoped opaque API tokens"},
	{Method: "POST", Path: "/api/auth/mfa/totp/disable", Permission: "cluster:read", Mode: "live-host", Note: "Disables active TOTP MFA after verifying current TOTP or recovery code"},
	{Method: "POST", Path: "/api/auth/rbac/scope/check", Permission: "cluster:read", Mode: "durable-config", Note: "Evaluates scoped RBAC path permissions for least-privilege checks"},
	{Method: "POST", Path: "/api/auth/webauthn/validate", Permission: "cluster:manage", Mode: "durable-config", Note: "Validates WebAuthn RP ID and origin match against RP ID (no attestation verification)"},
	{Method: "POST", Path: "/api/secrets/openbao/validate", Permission: "cluster:manage", Mode: "durable-config", Note: "SSRF-guarded OpenBao endpoint and KV path validator"},
	{Method: "DELETE", Path: "/api/backups/archives/{id}", Permission: "backup:manage", Mode: "durable-config", Note: "Removes unprotected backup archive metadata row"},
	{Method: "GET", Path: "/api/windows/profiles", Permission: "cluster:read", Mode: "durable-config", Note: "Lists curated Windows A-L compatibility and Secure Boot/vTPM 2.0 profiles"},
}

type tokenPrincipal struct {
	Actor  string
	Role   models.Role
	User   *models.AuthUser
	Scopes []string
}

// Store holds mutex-protected control-plane state without seeded fake infrastructure.
// In production, PostgreSQL (migrations/0001–0004) is authoritative.
type Store struct {
	mu                  sync.RWMutex
	seq                 int64
	driver              hypervisor.Driver
	dbClient            *db.Client
	keyring             *secrets.Keyring
	collector           *agent.Collector
	tsdb                *tsdb.RingStore
	events              *events.Hub
	consoleTickets      *console.TicketStore
	ptyTickets          *console.TicketStore
	captcha             *captcha.Store
	totpStore           *totp.EnrollmentStore
	authChallenges      *authChallengeStore
	httpLatency         *HTTPLatencyTracker
	opsReg              *opsanalytics.Registry
	apiTokenTouchMu     sync.Mutex
	apiTokenLastTouch   map[string]time.Time
	mfaOpMu             sync.Mutex
	pgQueue             chan pgWriteOp
	pgWG                sync.WaitGroup
	pgDropped           atomic.Int64
	pgErrors            atomic.Int64
	limiter             *LoginRateLimiter
	captchaLimiter      *LoginRateLimiter
	captchaFailLimiter  *LoginRateLimiter
	totpLimiter         *LoginRateLimiter
	stateDir            string
	hmacKey             string
	integrityError      string
	tokens              map[string]tokenPrincipal
	users               []models.StoredUser
	sessions            []models.StoredSession
	apiTokens           []models.StoredAPIToken
	envSessions         map[string]envSession
	storages            []models.StoragePool
	networks            []models.NetworkBridge
	images              []models.OSImage
	ciTpls              []models.CloudInitTemplate
	ipPools             []models.IPPool
	backups             []models.BackupJob
	archives            []models.BackupArchive
	orchestrators       []models.OrchestratorPlan
	cephPlans           []models.CephClusterPlan
	firewallRules       []models.FirewallRule
	snapshotPolicies    []models.SnapshotPolicy
	integrations        []models.IntegrationConnection
	migrationPlans      []models.MigrationPlan
	auditLog            []models.AuditEvent
	auditAnchorHash     string
	auditTruncatedCount int
	maintenanceNodes    map[string]bool
	revokedSerials      map[string]bool
	desiredVMs          []reconcile.DesiredSpec
}

// NewStore creates an empty, honest SparkVE daemon store bound to a real HypervisorDriver.
func NewStore(driver hypervisor.Driver) *Store {
	if driver == nil {
		driver = &hypervisor.UnavailableDriver{}
	}
	col := agent.NewCollector()
	firstPt := col.Sample()
	hist := tsdb.NewRingStore()
	hist.Record(tsdb.Sample{
		Timestamp: time.Now().UTC(),
		CPUPct:    firstPt.CPUPct,
		MemoryPct: firstPt.MemoryPct,
		NetRxMbps: firstPt.NetRxMbps,
		NetTxMbps: firstPt.NetTxMbps,
	})
	ct, _ := console.NewTicketStore(512)
	pt, _ := console.NewTicketStore(64)
	return &Store{
		driver:             driver,
		collector:          col,
		tsdb:               hist,
		events:             events.NewHub(256),
		consoleTickets:     ct,
		ptyTickets:         pt,
		captcha:            captcha.NewStore(5*time.Minute, 8192),
		totpStore:          totp.NewEnrollmentStore(),
		authChallenges:     newAuthChallengeStore(),
		httpLatency:        NewHTTPLatencyTracker(0, 0),
		opsReg:             newDefaultOpsRegistry(),
		apiTokenLastTouch:  make(map[string]time.Time),
		pgQueue:            make(chan pgWriteOp, 512),
		limiter:            NewLoginRateLimiter(12, time.Minute, maxLimiterKeys),
		captchaLimiter:     NewLoginRateLimiter(120, time.Minute, maxLimiterKeys),
		captchaFailLimiter: NewLoginRateLimiter(10, 15*time.Minute, maxLimiterKeys),
		totpLimiter:        NewLoginRateLimiter(12, time.Minute, maxLimiterKeys),
		tokens:             make(map[string]tokenPrincipal),
		users:              make([]models.StoredUser, 0),
		sessions:           make([]models.StoredSession, 0),
		apiTokens:          make([]models.StoredAPIToken, 0),
		envSessions:        make(map[string]envSession),
		storages:           make([]models.StoragePool, 0),
		networks:           make([]models.NetworkBridge, 0),
		images:             make([]models.OSImage, 0),
		ciTpls:             make([]models.CloudInitTemplate, 0),
		ipPools:            make([]models.IPPool, 0),
		backups:            make([]models.BackupJob, 0),
		archives:           make([]models.BackupArchive, 0),
		orchestrators:      make([]models.OrchestratorPlan, 0),
		cephPlans:          make([]models.CephClusterPlan, 0),
		firewallRules:      make([]models.FirewallRule, 0),
		snapshotPolicies:   make([]models.SnapshotPolicy, 0),
		integrations:       make([]models.IntegrationConnection, 0),
		migrationPlans:     make([]models.MigrationPlan, 0),
		auditLog:           make([]models.AuditEvent, 0, 64),
		maintenanceNodes:   make(map[string]bool),
		revokedSerials:     make(map[string]bool),
		desiredVMs:         make([]reconcile.DesiredSpec, 0),
	}
}

// StartTelemetryLoop periodically samples real Linux /proc deltas until ctx is canceled.
func (s *Store) StartTelemetryLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pt := s.collector.Sample()
				s.tsdb.Record(tsdb.Sample{
					Timestamp: time.Now().UTC(),
					CPUPct:    pt.CPUPct,
					MemoryPct: pt.MemoryPct,
					NetRxMbps: pt.NetRxMbps,
					NetTxMbps: pt.NetTxMbps,
				})
			}
		}
	}()
}

// SetDB attaches an optional live PostgreSQL client for health and migration reporting.
func (s *Store) SetDB(c *db.Client) {
	s.mu.Lock()
	s.dbClient = c
	s.mu.Unlock()
}

// SetKeyring attaches an optional local secrets KEK keyring for encrypted TOTP persistence.
func (s *Store) SetKeyring(kr *secrets.Keyring) {
	s.mu.Lock()
	s.keyring = kr
	s.mu.Unlock()
}

// SetHTTPLatencyTracker attaches the process-wide route-template latency histogram tracker.
func (s *Store) SetHTTPLatencyTracker(t *HTTPLatencyTracker) {
	s.mu.Lock()
	s.httpLatency = t
	s.mu.Unlock()
}

func (s *Store) buildOverview() map[string]any {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	instances := []models.VMInstance{}
	if vms, err := s.driver.ListDomains(ctx); err == nil && vms != nil {
		instances = vms
	}
	hostPools := agent.ProbeZFSPools()
	quorum := agent.ProbeCorosyncQuorum()
	etcdHealth := agent.ProbeEtcdHealth()
	cephStatus := agent.ProbeCephStatus()
	peers := agent.ProbePeerNodes()
	s.mu.RLock()
	ov := s.buildOverviewLocked()
	storagesCopy := make([]models.StoragePool, len(s.storages))
	copy(storagesCopy, s.storages)
	maintCopy := make(map[string]bool, len(s.maintenanceNodes))
	for k, v := range s.maintenanceNodes {
		maintCopy[k] = v
	}
	s.mu.RUnlock()

	ov["instances"] = instances
	ov["hostPools"] = hostPools
	localNodes, _ := ov["nodes"].([]agent.ClusterNodeView)
	if len(localNodes) > 0 {
		ov["nodes"] = mergeClusterNodes(localNodes[0], peers, maintCopy, quorum)
	}
	if quorum.Available {
		ov["clusterName"] = "sparkve-cluster"
		ov["quorumHealthy"] = quorum.Quorate
		ov["quorumVotes"] = quorum.TotalVotes
		ov["quorumTotal"] = quorum.ExpectedVotes
	}
	ov["corosync"] = quorum
	ov["etcd"] = etcdHealth
	ov["ceph"] = cephStatus
	ov["storages"] = enrichStorages(ctx, storagesCopy, hostPools, cephStatus)
	return ov
}

func (s *Store) buildOverviewLocked() map[string]any {
	disc := agent.DiscoverHost()
	node := s.collector.BuildLocalNode(disc)
	hist := s.collector.History()
	var qemuVer any
	if node.QEMUVersion != "unavailable" {
		qemuVer = node.QEMUVersion
	}
	clusterName := strings.TrimSpace(disc.Hostname)
	if clusterName == "" {
		clusterName = "standalone-local"
	}
	return map[string]any{
		"clusterName":         clusterName,
		"datacenter":          disc.Hostname,
		"dataSource":          "live-host",
		"hypervisorAvailable": disc.HypervisorAvailable,
		"quorumHealthy":       nil,
		"quorumVotes":         1,
		"quorumTotal":         1,
		"kernelVersion":       disc.Kernel,
		"qemuVersion":         qemuVer,
		"debianBase":          disc.OSName,
		"host":                disc,
		"nodes":               []agent.ClusterNodeView{node},
		"instances":           []models.VMInstance{},
		"storages":            s.storages,
		"rbdImages":           []any{},
		"images":              s.images,
		"cloudInitTemplates":  s.ciTpls,
		"networks":            s.networks,
		"ipPools":             s.ipPools,
		"backupJobs":          s.backups,
		"backupArchives":      s.archives,
		"haRules":             []any{},
		"migrations":          []any{},
		"migrationPlans":      s.migrationPlans,
		"migrationPlanCount":  len(s.migrationPlans),
		"desiredStateCount":   len(s.desiredVMs),
		"orchestrators":       s.orchestrators,
		"cephPlans":           s.cephPlans,
		"firewallRules":       s.firewallRules,
		"snapshotPolicies":    s.snapshotPolicies,
		"integrations":        s.integrations,
		"users":               s.publicUsersLocked(),
		"apiTokens":           s.publicTokensLocked(),
		"auditLog":            s.auditLog,
		"telemetry":           hist,
	}
}

func (s *Store) nextIDLocked(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s-%d", prefix, s.seq)
}

// RegisterToken stores only the SHA-256 digest of a server-issued bearer token.
func (s *Store) RegisterToken(rawToken, actor string, role models.Role) {
	if len(rawToken) < 16 {
		return
	}
	sum := sha256.Sum256([]byte(rawToken))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[hex.EncodeToString(sum[:])] = tokenPrincipal{Actor: actor, Role: role}
}

// ComputeAuditHash computes the canonical SHA-256 digest linking an audit event to its predecessor.
func ComputeAuditHash(e models.AuditEvent) string {
	canonical := strings.Join([]string{
		e.PrevHash,
		e.ID,
		e.Timestamp.UTC().Format(time.RFC3339Nano),
		e.Actor,
		string(e.Role),
		e.Action,
		e.Resource,
		e.NodeID,
		e.Outcome,
		e.Detail,
	}, "|")
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// VerifyAuditChainAnchored walks the newest-first audit slice chronologically from anchorHash.
// When truncatedCount is 0, anchorHash defaults to genesisHash so deleting leading rows fails verification.
func VerifyAuditChainAnchored(newestFirst []models.AuditEvent, anchorHash string, truncatedCount int) models.AuditVerifyResult {
	res := models.AuditVerifyResult{
		Valid:          true,
		Truncated:      truncatedCount > 0,
		TruncatedCount: truncatedCount,
		VerifiedAt:     time.Now().UTC(),
	}
	if len(newestFirst) == 0 {
		return res
	}
	expectedPrev := anchorHash
	if expectedPrev == "" {
		expectedPrev = genesisHash
	}
	checked := 0
	for i := len(newestFirst) - 1; i >= 0; i-- {
		e := newestFirst[i]
		checked++
		if e.PrevHash != expectedPrev {
			id := e.ID
			res.Valid = false
			res.EntriesChecked = checked
			res.BrokenAtID = &id
			res.Reason = "broken prevHash link"
			return res
		}
		if ComputeAuditHash(e) != e.Hash {
			id := e.ID
			res.Valid = false
			res.EntriesChecked = checked
			res.BrokenAtID = &id
			res.Reason = "payload checksum mismatch"
			return res
		}
		expectedPrev = e.Hash
	}
	res.EntriesChecked = checked
	return res
}

// NewRouter builds the SparkVE Go daemon HTTP mux with strict Bearer authentication & RBAC.
// Client-controlled role headers (such as X-SparkVE-Role) are never trusted.
func NewRouter(store *Store) *http.ServeMux {
	mux := http.NewServeMux()
	store.registerAuthRoutes(mux)
	store.registerWindowsRoutes(mux)

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		disc := agent.DiscoverHost()
		_, drvErr := store.driver.Capabilities(r.Context())
		quorum := agent.ProbeCorosyncQuorum()
		etcdHealth := agent.ProbeEtcdHealth()
		store.mu.RLock()
		integrity := "ok"
		if store.integrityError != "" {
			integrity = "error"
		}
		dbc := store.dbClient
		store.mu.RUnlock()
		var dbStatus db.Status
		if dbc != nil {
			dbStatus = dbc.CheckStatus(r.Context())
		}
		status := "healthy"
		if drvErr != nil || !disc.HypervisorAvailable {
			status = "degraded"
		}
		publicEtcd := map[string]any{
			"configured": etcdHealth.Configured,
			"total":      etcdHealth.Total,
			"healthy":    etcdHealth.Healthy,
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"service":             "sparkved",
			"version":             Version,
			"engine":              "Go 1.27.5 Control Plane (sparkved single binary)",
			"os":                  disc.OSName,
			"kernel":              disc.Kernel,
			"arch":                disc.Arch,
			"hostname":            disc.Hostname,
			"hypervisorAvailable": disc.HypervisorAvailable,
			"stateStoreIntegrity": integrity,
			"corosync":            quorum,
			"etcd":                publicEtcd,
			"database":            dbStatus,
			"status":              status,
			"checkedAt":           disc.SampledAt,
		})
	})

	mux.HandleFunc("GET /api/system/db-status", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		dbc := store.dbClient
		store.mu.RUnlock()
		if dbc == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"configured": false, "connected": false, "error": "SPARKVE_DATABASE_URL not configured"})
			return
		}
		st := dbc.CheckStatus(r.Context())
		code := http.StatusOK
		if !st.Connected {
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, st)
	}))

	mux.HandleFunc("GET /api/meta/capabilities", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		_, drvErr := store.driver.Capabilities(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{
			"version":             Version,
			"hypervisorAvailable": drvErr == nil,
			"endpoints":           endpointCapabilities,
		})
	}))

	mux.HandleFunc("GET /api/host/discovery", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		writeJSON(w, http.StatusOK, map[string]any{
			"host":      agent.DiscoverHost(),
			"hostPools": agent.ProbeZFSPools(),
		})
	}))

	mux.HandleFunc("GET /api/events", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		var lastSeq int64
		if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
			if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
				lastSeq = parsed
			}
		} else if q := strings.TrimSpace(r.URL.Query().Get("since")); q != "" {
			if parsed, err := strconv.ParseInt(q, 10, 64); err == nil && parsed > 0 {
				lastSeq = parsed
			}
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)

		ch, replay, cancel := store.events.Subscribe(lastSeq, 32)
		defer cancel()
		writeSSE := func(evt events.Event) bool {
			data, err := json.Marshal(evt)
			if err != nil {
				return true
			}
			_, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", evt.Seq, evt.Type, data)
			if err != nil {
				return false
			}
			flusher.Flush()
			return true
		}
		for _, evt := range replay {
			if !writeSSE(evt) {
				return
			}
		}
		keepalive := time.NewTicker(15 * time.Second)
		defer keepalive.Stop()
		_, _ = fmt.Fprintf(w, ": connected\n\n")
		flusher.Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case evt, open := <-ch:
				if !open || !writeSSE(evt) {
					return
				}
			case <-keepalive.C:
				if _, err := fmt.Fprintf(w, ": keepalive\n\n"); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	}))

	mux.HandleFunc("GET /api/telemetry", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		disc := agent.DiscoverHost()
		hist := store.collector.History()
		node := store.collector.BuildLocalNode(disc)
		// Peer-to-peer polling passes ?local=1 to avoid recursive fan-out across cluster hosts.
		if r.URL.Query().Get("local") == "1" {
			writeJSON(w, http.StatusOK, map[string]any{
				"dataSource": "live-host",
				"latest":     hist[len(hist)-1],
				"telemetry":  hist,
				"nodes":      []agent.ClusterNodeView{node},
				"host":       disc,
			})
			return
		}
		quorum := agent.ProbeCorosyncQuorum()
		peers := agent.ProbePeerNodes()
		store.mu.RLock()
		maintCopy := make(map[string]bool, len(store.maintenanceNodes))
		for k, v := range store.maintenanceNodes {
			maintCopy[k] = v
		}
		store.mu.RUnlock()
		nodes := mergeClusterNodes(node, peers, maintCopy, quorum)
		resp := map[string]any{
			"dataSource": "live-host",
			"latest":     hist[len(hist)-1],
			"telemetry":  hist,
			"nodes":      nodes,
			"host":       disc,
		}
		if quorum.Available {
			resp["quorumHealthy"] = quorum.Quorate
			resp["quorumVotes"] = quorum.TotalVotes
			resp["quorumTotal"] = quorum.ExpectedVotes
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	mux.HandleFunc("GET /api/audit", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		limit := maxAuditEntries
		if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
			if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 && parsed <= maxAuditEntries {
				limit = parsed
			}
		}
		afterID := strings.TrimSpace(r.URL.Query().Get("after"))
		store.mu.RLock()
		defer store.mu.RUnlock()
		start := 0
		if afterID != "" {
			for i, evt := range store.auditLog {
				if evt.ID == afterID {
					start = i + 1
					break
				}
			}
		}
		if start > len(store.auditLog) {
			start = len(store.auditLog)
		}
		end := start + limit
		if end > len(store.auditLog) {
			end = len(store.auditLog)
		}
		page := store.auditLog[start:end]
		nextCursor := ""
		if end < len(store.auditLog) && len(page) > 0 {
			nextCursor = page[len(page)-1].ID
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"entries":    page,
			"total":      len(store.auditLog),
			"nextCursor": nextCursor,
			"integrity":  VerifyAuditChainAnchored(store.auditLog, store.auditAnchorHash, store.auditTruncatedCount),
		})
	}))

	mux.HandleFunc("GET /api/audit/verify", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		defer store.mu.RUnlock()
		writeJSON(w, http.StatusOK, VerifyAuditChainAnchored(store.auditLog, store.auditAnchorHash, store.auditTruncatedCount))
	}))

	mux.HandleFunc("GET /api/cluster/overview", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		writeJSON(w, http.StatusOK, store.buildOverview())
	}))

	// Hypervisor lifecycle routes — wired to real HypervisorDriver (LibvirtDriver or fail-closed 503 UnavailableDriver)
	mux.HandleFunc("GET /api/instances", store.withPerm(rbac.ActionReadVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		vms, err := store.driver.ListDomains(r.Context())
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"instances": vms})
	}))
	mux.HandleFunc("GET /api/instances/{id}", store.withPerm(rbac.ActionReadVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		vms, err := store.driver.ListDomains(r.Context())
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		target := r.PathValue("id")
		for _, vm := range vms {
			if vm.ID == target || vm.Name == target {
				writeJSON(w, http.StatusOK, vm)
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "domain not found"})
	}))
	mux.HandleFunc("POST /api/instances", store.withPerm(rbac.ActionCreateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if _, err := store.driver.Capabilities(r.Context()); err != nil {
			store.mu.Lock()
			sErr := err.Error()
			store.recordAuditLocked(p.Actor, p.Role, "vm:create", r.URL.Path, "local", "warning", sErr)
			store.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": sErr, "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		var req models.VMInstance
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := store.driver.CreateDomain(r.Context(), req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "vm:create", req.Name, "local", "success", "Provisioned disk and defined domain in libvirt")
		store.mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"id": req.Name, "name": req.Name, "overview": store.buildOverview()})
	}))
	mux.HandleFunc("POST /api/instances/cloudinit", store.withPerm(rbac.ActionCreateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if _, err := store.driver.Capabilities(r.Context()); err != nil {
			store.mu.Lock()
			sErr := err.Error()
			store.recordAuditLocked(p.Actor, p.Role, "vm:create-cloudinit", r.URL.Path, "local", "warning", sErr)
			store.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": sErr, "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		var req struct {
			TemplateID    string `json:"templateId"`
			Name          string `json:"name"`
			NodeID        string `json:"nodeId"`
			StoragePool   string `json:"storagePool"`
			DiskFormat    string `json:"diskFormat"`
			NetworkBridge string `json:"networkBridge"`
			VLAN          int    `json:"vlan"`
			VCPUs         int    `json:"vcpus"`
			MemoryGB      int    `json:"memoryGb"`
			DiskGB        int    `json:"diskGb"`
			HAEnabled     bool   `json:"haEnabled"`
		}
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		store.mu.RLock()
		var tpl *models.CloudInitTemplate
		for i := range store.ciTpls {
			if store.ciTpls[i].ID == req.TemplateID {
				copyTpl := store.ciTpls[i]
				tpl = &copyTpl
				break
			}
		}
		store.mu.RUnlock()
		if tpl == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "cloud-init template not found"})
			return
		}
		seedPath, cleanSeed, err := hypervisor.BuildCloudInitISO(r.Context(), req.Name, tpl.UserDataSnippet, req.Name)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		diskFmt := strings.ToLower(strings.TrimSpace(req.DiskFormat))
		if diskFmt == "" {
			diskFmt = "qcow2"
		}
		vm := models.VMInstance{
			Name:          req.Name,
			NodeID:        req.NodeID,
			OSType:        tpl.OSFamily,
			VCPUs:         req.VCPUs,
			MemoryGB:      req.MemoryGB,
			DiskGB:        req.DiskGB,
			DiskFormat:    diskFmt,
			StoragePool:   req.StoragePool,
			NetworkBridge: req.NetworkBridge,
			VLAN:          req.VLAN,
			CloudInit:     true,
			VirtIO:        true,
			HAEnabled:     req.HAEnabled,
		}
		if err := store.driver.CreateDomainWithSeed(r.Context(), vm, seedPath); err != nil {
			if cleanSeed != nil {
				cleanSeed()
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		vm.ID = req.Name
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "vm:create-cloudinit", req.Name, "local", "success", "Built seed ISO and defined Cloud-Init domain")
		store.mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"vm": vm, "seedIso": seedPath, "overview": store.buildOverview()})
	}))
	mux.HandleFunc("PUT /api/instances/{id}", store.withPerm(rbac.ActionOperateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if _, err := store.driver.Capabilities(r.Context()); err != nil {
			store.mu.Lock()
			sErr := err.Error()
			store.recordAuditLocked(p.Actor, p.Role, "vm:update", r.URL.Path, "local", "warning", sErr)
			store.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": sErr, "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		id := r.PathValue("id")
		var req struct {
			VCPUs    int `json:"vcpus"`
			MemoryGB int `json:"memoryGb"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := store.driver.UpdateDomainResources(r.Context(), id, req.VCPUs, req.MemoryGB); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "vm:update", id, "local", "success", fmt.Sprintf("updated resources to %d vCPU / %d GiB RAM", req.VCPUs, req.MemoryGB))
		store.mu.Unlock()
		ov := store.buildOverview()
		var updated models.VMInstance
		updated.ID = id
		updated.Name = id
		updated.VCPUs = req.VCPUs
		updated.MemoryGB = req.MemoryGB
		if list, ok := ov["instances"].([]models.VMInstance); ok {
			for _, v := range list {
				if v.ID == id || v.Name == id {
					updated = v
					break
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "vm": updated, "overview": ov})
	}))
	mux.HandleFunc("POST /api/instances/{id}/action", store.withPerm(rbac.ActionOperateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if _, err := store.driver.Capabilities(r.Context()); err != nil {
			store.mu.Lock()
			store.recordAuditLocked(p.Actor, p.Role, "vm:action", r.URL.Path, "local", "warning", err.Error())
			store.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		id := r.PathValue("id")
		var req struct {
			Action   string `json:"action"`
			SnapName string `json:"snapshotName"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		var opErr error
		switch strings.ToLower(strings.TrimSpace(req.Action)) {
		case "start":
			opErr = store.driver.StartDomain(r.Context(), id)
		case "stop", "shutdown":
			opErr = store.driver.ShutdownDomain(r.Context(), id, false)
		case "force-stop", "destroy":
			opErr = store.driver.ShutdownDomain(r.Context(), id, true)
		case "reboot":
			opErr = store.driver.RebootDomain(r.Context(), id, false)
		case "reset":
			opErr = store.driver.RebootDomain(r.Context(), id, true)
		case "pause", "suspend":
			opErr = store.driver.SuspendDomain(r.Context(), id)
		case "resume":
			opErr = store.driver.ResumeDomain(r.Context(), id)
		case "snapshot":
			snapName := strings.TrimSpace(req.SnapName)
			if snapName == "" {
				snapName = fmt.Sprintf("snap-%d", time.Now().Unix())
			}
			opErr = store.driver.CreateSnapshot(r.Context(), id, snapName)
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported action (allowed: start, stop, force-stop, reboot, reset, pause, resume, snapshot)"})
			return
		}
		if opErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": opErr.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "vm:"+req.Action, id, "local", "success", "Executed domain action via libvirt")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "action": req.Action, "overview": store.buildOverview()})
	}))
	mux.HandleFunc("POST /api/instances/{id}/migrate", store.withPerm(rbac.ActionMigrateVM, store.unavailableVM("vm:migrate")))
	mux.HandleFunc("POST /api/instances/{id}/migrate-rbd", store.withPerm(rbac.ActionMigrateVM, store.unavailableVM("vm:migrate-rbd")))
	mux.HandleFunc("POST /api/instances/{id}/snapshots/{snapId}/rollback", store.withPerm(rbac.ActionOperateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if _, err := store.driver.Capabilities(r.Context()); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		id, snapID := r.PathValue("id"), r.PathValue("snapId")
		if err := store.driver.RollbackSnapshot(r.Context(), id, snapID); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "vm:snapshot-rollback", id, "local", "success", "Reverted snapshot "+snapID)
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "snapshot": snapID, "overview": store.buildOverview()})
	}))
	mux.HandleFunc("DELETE /api/instances/{id}", store.withPerm(rbac.ActionDeleteVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if _, err := store.driver.Capabilities(r.Context()); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		id := r.PathValue("id")
		if err := store.driver.DeleteDomain(r.Context(), id); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "vm:delete", id, "local", "success", "Undefined domain in libvirt (NVRAM/TPM preserved)")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id, "overview": store.buildOverview()})
	}))

	mux.HandleFunc("GET /api/nodes/{id}/maintenance", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		id := strings.TrimSpace(r.PathValue("id"))
		if !validVMHostName.MatchString(id) || strings.Contains(id, "..") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid node identifier"})
			return
		}
		quorum := agent.ProbeCorosyncQuorum()
		store.mu.RLock()
		maint := isNodeInMaintenance(store.maintenanceNodes, id, id)
		store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"nodeId":      id,
			"maintenance": maint,
			"quorum":      quorum,
		})
	}))

	mux.HandleFunc("POST /api/nodes/{id}/maintenance", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := strings.TrimSpace(r.PathValue("id"))
		if !validVMHostName.MatchString(id) || strings.Contains(id, "..") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid node identifier"})
			return
		}
		var req struct {
			Maintenance *bool `json:"maintenance"`
		}
		if r.Body != nil && r.ContentLength != 0 {
			if err := decodeJSON(w, r, 4096, &req); err != nil && !errors.Is(err, io.EOF) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
				return
			}
		}
		quorum := agent.ProbeCorosyncQuorum()
		if !quorum.Available {
			msg := "cluster maintenance requires Corosync quorum and connected hypervisor nodes"
			store.mu.Lock()
			store.recordAuditLocked(p.Actor, p.Role, "cluster:maintenance", id, "local", "warning", msg)
			store.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": msg, "code": "CLUSTER_UNAVAILABLE"})
			return
		}

		shortID := shortHostname(id)
		store.mu.Lock()
		current := isNodeInMaintenance(store.maintenanceNodes, id, id)
		target := !current
		if req.Maintenance != nil {
			target = *req.Maintenance
		}
		if target {
			otherShort := make(map[string]bool)
			for nodeName, active := range store.maintenanceNodes {
				if active && shortHostname(nodeName) != shortID {
					otherShort[shortHostname(nodeName)] = true
				}
			}
			remaining := quorum.TotalVotes - len(otherShort) - 1
			if !quorum.Quorate || remaining < quorum.Quorum {
				msg := fmt.Sprintf("refusing maintenance on %s: remaining online votes (%d) would fall below Corosync quorum (%d)", id, remaining, quorum.Quorum)
				store.recordAuditLocked(p.Actor, p.Role, "cluster:maintenance", id, id, "denied", msg)
				store.mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]any{"error": msg, "code": "QUORUM_REQUIRED", "quorum": quorum})
				return
			}
			store.maintenanceNodes[shortID] = true
		} else {
			for k := range store.maintenanceNodes {
				if shortHostname(k) == shortID {
					delete(store.maintenanceNodes, k)
				}
			}
		}
		stateLabel := "online"
		if target {
			stateLabel = "maintenance"
		}
		store.recordAuditLocked(p.Actor, p.Role, "cluster:maintenance", id, id, "success", "node state set to "+stateLabel)
		store.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"nodeId":      id,
			"maintenance": target,
			"quorum":      quorum,
			"overview":    store.buildOverview(),
		})
	}))

	store.registerStorageRoutes(mux)
	store.registerNetworkRoutes(mux)
	store.registerBackupRoutes(mux)
	store.registerObservabilityRoutes(mux)
	store.registerV040Routes(mux)
	store.registerV060Routes(mux)
	store.registerV070Routes(mux)
	store.registerV080Routes(mux)
	store.registerV090Routes(mux)
	store.registerV100Routes(mux)
	store.registerV120Routes(mux)
	store.registerV130Routes(mux)
	store.registerSLAV2Routes(mux)
	store.registerOpsAnalyticsRoutes(mux)

	store.registerEnterpriseRoutes(mux)

	return mux
}

// NewPriorityRouter returns NewRouter(store) wrapped with priority load-shedding middleware.
func NewPriorityRouter(store *Store) http.Handler {
	return NewPriorityLimiterFromEnv().Wrap(NewRouter(store))
}

func (s *Store) unavailableVM(action string) func(http.ResponseWriter, *http.Request, tokenPrincipal) {
	return func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		_, err := s.driver.Capabilities(r.Context())
		if err != nil {
			s.mu.Lock()
			s.recordAuditLocked(p.Actor, p.Role, action, r.URL.Path, "local", "warning", err.Error())
			s.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "operation requires live backend executor wiring on this host", "code": "BACKEND_UNAVAILABLE"})
	}
}

func (s *Store) withPerm(action rbac.Action, next func(http.ResponseWriter, *http.Request, tokenPrincipal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _, ok := s.resolvePrincipal(r.Header.Get("Authorization"))
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required: valid Bearer token missing"})
			return
		}
		if !rbac.CanPerform(p.Role, action) {
			s.mu.Lock()
			s.recordAuditLocked(p.Actor, p.Role, string(action), r.URL.Path, "local", "denied", "RBAC policy denied request")
			s.mu.Unlock()
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "access denied by server-side RBAC policy"})
			return
		}
		next(w, r, p)
	}
}

func (s *Store) withScope(scope string, fallback rbac.Action, next func(http.ResponseWriter, *http.Request, tokenPrincipal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _, ok := s.resolvePrincipal(r.Header.Get("Authorization"))
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required: valid Bearer token missing"})
			return
		}
		if hasTokenScope(p.Scopes, scope) || rbac.CanPerform(p.Role, fallback) {
			next(w, r, p)
			return
		}
		s.mu.Lock()
		s.recordAuditLocked(p.Actor, p.Role, scope, r.URL.Path, "local", "denied", "RBAC/scope policy denied request")
		s.mu.Unlock()
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "access denied by server-side RBAC/scope policy"})
	}
}

func (s *Store) recordAuditLocked(actor string, role models.Role, action, resource, nodeID, outcome, detail string) {
	prev := genesisHash
	if len(s.auditLog) > 0 {
		prev = s.auditLog[0].Hash
	}
	entry := models.AuditEvent{
		ID:        s.nextIDLocked("aud"),
		Timestamp: time.Now().UTC(),
		Actor:     actor,
		Role:      role,
		Action:    action,
		Resource:  resource,
		NodeID:    nodeID,
		Outcome:   outcome,
		Detail:    detail,
		PrevHash:  prev,
	}
	entry.Hash = ComputeAuditHash(entry)
	s.auditLog = append([]models.AuditEvent{entry}, s.auditLog...)
	if len(s.auditLog) > maxAuditEntries {
		dropped := s.auditLog[len(s.auditLog)-1]
		s.auditAnchorHash = dropped.Hash
		s.auditTruncatedCount++
		s.auditLog = s.auditLog[:maxAuditEntries]
	}
	if s.events != nil {
		s.events.Publish(events.Event{
			Type:          "audit",
			AggregateType: action,
			AggregateID:   resource,
			CorrelationID: entry.ID,
			Detail:        detail,
			Timestamp:     entry.Timestamp,
		})
	}
	s.enqueuePGLocked(pgWriteOp{kind: pgOpAudit, audit: entry})
	s.persistLocked()
}

func shortHostname(name string) string {
	trimmed := strings.ToLower(strings.TrimSpace(name))
	short, _, _ := strings.Cut(trimmed, ".")
	return short
}

func isNodeInMaintenance(maint map[string]bool, id, hostname string) bool {
	if len(maint) == 0 {
		return false
	}
	wantID := shortHostname(id)
	wantHost := shortHostname(hostname)
	for k, active := range maint {
		if !active {
			continue
		}
		ks := shortHostname(k)
		if (wantID != "" && ks == wantID) || (wantHost != "" && ks == wantHost) {
			return true
		}
	}
	return false
}

func (s *Store) resolveRBDPool(id string) (pool, errMsg string, bad bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, st := range s.storages {
		if st.ID == id || strings.EqualFold(st.Name, id) {
			if st.Type != "Ceph-RBD" {
				return "", "storage pool is not of type Ceph-RBD", true
			}
			if strings.TrimSpace(st.PoolName) != "" {
				return strings.TrimSpace(st.PoolName), "", false
			}
			return st.Name, "", false
		}
	}
	if !validPoolName.MatchString(id) || strings.Contains(id, "..") {
		return "", "invalid Ceph-RBD storage or pool identifier", true
	}
	return id, "", false
}

func verifyStoragePoolHost(ctx context.Context, p models.StoragePool, hostPools []agent.HostZFSPool, cephStatus agent.CephLiveStatus) models.StoragePool {
	switch p.Type {
	case "ZFS":
		target := p.PoolName
		if target == "" {
			target = p.Name
		}
		for _, hp := range hostPools {
			if strings.EqualFold(hp.Name, target) || strings.EqualFold(hp.Name, p.Name) {
				p.Verified = true
				p.MetadataOnly = false
				if hp.Alloc >= 0 {
					used := hp.Alloc / (1024 * 1024 * 1024)
					if used <= int64(math.MaxInt) {
						p.UsedGB = int(used)
					}
				}
				p.VerificationNote = "Verified live OpenZFS pool " + hp.Name + " (" + hp.Health + ")"
				return p
			}
		}
	case "Ceph-RBD":
		if cephStatus.Available {
			poolName := p.PoolName
			if poolName == "" {
				poolName = p.Name
			}
			if _, err := agent.ListRBDImages(ctx, poolName); err == nil {
				p.Verified = true
				p.MetadataOnly = false
				p.VerificationNote = "Verified live Ceph-RBD pool " + poolName + " (" + cephStatus.Health + ")"
				return p
			}
		}
	}
	p.Verified = false
	p.MetadataOnly = true
	p.UsedGB = 0
	p.VerificationNote = fmt.Sprintf("Backend %s not probed on host — definition persisted only", p.Type)
	return p
}

func enrichStorages(ctx context.Context, list []models.StoragePool, hostPools []agent.HostZFSPool, cephStatus agent.CephLiveStatus) []models.StoragePool {
	out := make([]models.StoragePool, len(list))
	for i, st := range list {
		out[i] = verifyStoragePoolHost(ctx, st, hostPools, cephStatus)
	}
	return out
}
