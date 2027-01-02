// Package models defines shared domain, persistence, and API payload structures.
package models

import "time"

// Role defines an RBAC privilege level for SparkVE-HyperVisor principals.
type Role string

// Supported RBAC roles.
const (
	RoleSuperAdmin   Role = "SuperAdmin"
	RoleClusterAdmin Role = "ClusterAdmin"
	RoleVMOperator   Role = "VMOperator"
	RoleAuditor      Role = "Auditor"
)

// VMStatus represents the observed execution state of a virtual machine.
type VMStatus string

// Supported virtual machine lifecycle states.
const (
	VMRunning   VMStatus = "running"
	VMStopped   VMStatus = "stopped"
	VMPaused    VMStatus = "paused"
	VMMigrating VMStatus = "migrating"
)

// VMInstance describes a KVM/libvirt virtual machine and its live telemetry.
type VMInstance struct {
	ID            string    `json:"id"`
	VMID          int       `json:"vmid"`
	Name          string    `json:"name"`
	NodeID        string    `json:"nodeId"`
	Status        VMStatus  `json:"status"`
	OSType        string    `json:"osType"`
	VCPUs         int       `json:"vcpus"`
	MemoryGB      int       `json:"memoryGb"`
	DiskGB        int       `json:"diskGb"`
	DiskFormat    string    `json:"diskFormat"` // qcow2 | raw | rbd | vmdk
	StoragePool   string    `json:"storagePool"`
	NetworkBridge string    `json:"networkBridge"`
	VLAN          int       `json:"vlan"`
	IPAddress     string    `json:"ipAddress"`
	MACAddress    string    `json:"macAddress"`
	TPM2Enabled   bool      `json:"tpm2Enabled"`
	CloudInit     bool      `json:"cloudInit"`
	VirtIO        bool      `json:"virtio"`
	UEFI          bool      `json:"uefi"`
	HAEnabled     bool      `json:"haEnabled"`
	HAPriority    int       `json:"haPriority"`
	Tags          []string  `json:"tags"`
	CPUUsagePct   float64   `json:"cpuUsagePct"`
	MemoryUsedGB  float64   `json:"memoryUsedGb"`
	NetRxMbps     float64   `json:"netRxMbps"`
	NetTxMbps     float64   `json:"netTxMbps"`
	DiskIOPS      int       `json:"diskIops"`
	UptimeSeconds int64     `json:"uptimeSeconds"`
	LastSnapshot  string    `json:"lastSnapshot"`
	CreatedAt     time.Time `json:"createdAt"`
}

// StoragePool describes a configured storage backend definition and live verification status.
type StoragePool struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Type             string   `json:"type"` // Local | Ceph-RBD | NFS | ZFS | iSCSI
	Content          string   `json:"content"`
	Path             string   `json:"path"`
	Shared           bool     `json:"shared"`
	Enabled          bool     `json:"enabled"`
	Verified         bool     `json:"verified"`
	VerificationNote string   `json:"verificationNote"`
	MetadataOnly     bool     `json:"metadataOnly"`
	TotalGB          int      `json:"totalGb"`
	UsedGB           int      `json:"usedGb"`
	IOPS             *int     `json:"iops"`
	LatencyMs        *float64 `json:"latencyMs"`
	Monitors         string   `json:"monitors,omitempty"`
	PoolName         string   `json:"poolName,omitempty"`
	SecretRef        string   `json:"secretRef,omitempty"` // Env/Vault reference only — never plaintext keys
}

// NetworkBridge describes a Linux bridge, bond, or VLAN interface definition.
type NetworkBridge struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Type         string   `json:"type"` // bridge | bond | vlan
	NodeID       string   `json:"nodeId"`
	Slaves       []string `json:"slaves"`
	CIDR         string   `json:"cidr"`
	Gateway      string   `json:"gateway"`
	VLANID       int      `json:"vlanId,omitempty"`
	MTU          int      `json:"mtu"`
	Comment      string   `json:"comment"`
	Status       string   `json:"status"`
	MetadataOnly bool     `json:"metadataOnly"`
	LinkMbps     *int     `json:"linkMbps"`
	RxMbps       *float64 `json:"rxMbps"`
	TxMbps       *float64 `json:"txMbps"`
	Persistent   bool     `json:"persistent"`
}

// OSImage describes an ISO or base disk image stored in the image catalog.
type OSImage struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Filename       string    `json:"filename"`
	Kind           string    `json:"kind"` // iso | base-image
	OSFamily       string    `json:"osFamily"`
	Version        string    `json:"version"`
	SizeGB         float64   `json:"sizeGb"`
	Format         string    `json:"format"` // iso | qcow2 | raw
	StoragePool    string    `json:"storagePool"`
	ChecksumSHA256 string    `json:"checksumSha256"`
	UploadedAt     time.Time `json:"uploadedAt"`
}

// CloudInitTemplate stores a reusable NoCloud Cloud-Init provisioning template.
type CloudInitTemplate struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	OSFamily         string    `json:"osFamily"`
	DefaultUser      string    `json:"defaultUser"`
	Packages         []string  `json:"packages"`
	SSHKeyConfigured bool      `json:"sshKeyConfigured"`
	UserDataSnippet  string    `json:"userDataSnippet"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// IPPool defines an IPAM subnet range and current address assignments.
type IPPool struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	InterfaceName string            `json:"interfaceName"`
	Network       string            `json:"network"`
	Gateway       string            `json:"gateway"`
	DNS1          string            `json:"dns1"`
	DNS2          string            `json:"dns2"`
	StartIP       string            `json:"startIp"`
	EndIP         string            `json:"endIp"`
	TotalIPs      int               `json:"totalIps"`
	AssignedIPs   map[string]string `json:"assignedIps"`
	Enabled       bool              `json:"enabled"`
}

// IPPoolStats summarizes capacity and utilization metrics for an IPPool.
type IPPoolStats struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	TotalIPs       int     `json:"totalIps"`
	AssignedCount  int     `json:"assignedCount"`
	AvailableCount int     `json:"availableCount"`
	UtilizationPct float64 `json:"utilizationPct"`
	Enabled        bool    `json:"enabled"`
}

// BackupJob describes a scheduled VM backup policy.
type BackupJob struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	TargetStorage string     `json:"targetStorage"`
	Scope         string     `json:"scope"`
	Schedule      string     `json:"schedule"`
	RetentionGFS  string     `json:"retentionGfs"`
	Mode          string     `json:"mode"` // snapshot | suspend | stop
	Compression   string     `json:"compression"`
	Encryption    bool       `json:"encryption"`
	LastRunAt     *time.Time `json:"lastRunAt"`
	LastDurationS *int       `json:"lastDurationS"`
	LastSizeGB    *float64   `json:"lastSizeGb"`
	Status        string     `json:"status"`
	DedupeRatio   *float64   `json:"dedupeRatio"`
}

// BackupArchive describes a recorded VM backup artifact.
type BackupArchive struct {
	ID        string    `json:"id"`
	VMID      int       `json:"vmid"`
	VMName    string    `json:"vmName"`
	Storage   string    `json:"storage"`
	CreatedAt time.Time `json:"createdAt"`
	SizeGB    float64   `json:"sizeGb"`
	DurationS int       `json:"durationS"`
	Verified  bool      `json:"verified"`
}

// AuditEvent represents one hash-chained audit trail record.
type AuditEvent struct {
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Actor     string    `json:"actor"`
	Role      Role      `json:"role"`
	Action    string    `json:"action"`
	Resource  string    `json:"resource"`
	NodeID    string    `json:"nodeId"`
	Outcome   string    `json:"outcome"`
	Detail    string    `json:"detail"`
	PrevHash  string    `json:"prevHash"`
	Hash      string    `json:"hash"`
}

// AuditVerifyResult reports the outcome of SHA-256 audit chain verification.
type AuditVerifyResult struct {
	Valid          bool      `json:"valid"`
	EntriesChecked int       `json:"entriesChecked"`
	Truncated      bool      `json:"truncated,omitempty"`
	TruncatedCount int       `json:"truncatedCount,omitempty"`
	BrokenAtID     *string   `json:"brokenAtId"`
	Reason         string    `json:"reason,omitempty"`
	VerifiedAt     time.Time `json:"verifiedAt"`
}

// EndpointCapability documents an API route's permission and runtime mode.
type EndpointCapability struct {
	Method     string `json:"method"`
	Path       string `json:"path"`
	Permission string `json:"permission"`
	Mode       string `json:"mode"`
	Note       string `json:"note"`
}

// OrchestratorPlan describes a desired Docker, Podman, Vagrant, or Kubernetes plan.
type OrchestratorPlan struct {
	ID              string    `json:"id"`
	Kind            string    `json:"kind"` // docker | podman | vagrant | kubernetes
	Name            string    `json:"name"`
	Mode            string    `json:"mode"` // cluster | standalone
	PrimaryCount    int       `json:"primaryCount"`
	WorkerCount     int       `json:"workerCount"`
	PrimaryVCPUs    int       `json:"primaryVcpus"`
	PrimaryMemoryGB int       `json:"primaryMemoryGb"`
	PrimaryDiskGB   int       `json:"primaryDiskGb"`
	WorkerVCPUs     int       `json:"workerVcpus"`
	WorkerMemoryGB  int       `json:"workerMemoryGb"`
	WorkerDiskGB    int       `json:"workerDiskGb"`
	BaseImage       string    `json:"baseImage"`
	StoragePool     string    `json:"storagePool"`
	NetworkBridge   string    `json:"networkBridge"`
	ConsolePort     *int      `json:"consolePort"`
	LoginUser       string    `json:"loginUser"`
	Status          string    `json:"status"`
	MetadataOnly    bool      `json:"metadataOnly"`
	AppliedToHost   bool      `json:"appliedToHost"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// CephClusterNodePlan describes a member node in a Ceph bootstrap plan.
type CephClusterNodePlan struct {
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
	Admin    bool   `json:"admin"`
}

// CephClusterPlan describes a desired cephadm cluster deployment plan.
type CephClusterPlan struct {
	ID                 string                `json:"id"`
	Name               string                `json:"name"`
	AdminNodeIP        string                `json:"adminNodeIp"`
	PublicNetworkCIDR  string                `json:"publicNetworkCidr"`
	ClusterNetworkCIDR string                `json:"clusterNetworkCidr"`
	Nodes              []CephClusterNodePlan `json:"nodes"`
	DesiredOSDs        int                   `json:"desiredOsds"`
	DesiredPools       []string              `json:"desiredPools"`
	Status             string                `json:"status"`
	MetadataOnly       bool                  `json:"metadataOnly"`
	AppliedToHost      bool                  `json:"appliedToHost"`
	UpdatedAt          time.Time             `json:"updatedAt"`
}

// FirewallRule describes a scoped nftables rule definition.
type FirewallRule struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Direction  string    `json:"direction"` // in | out | forward
	Protocol   string    `json:"protocol"`  // tcp | udp | icmp | all
	Port       string    `json:"port"`
	SourceCIDR string    `json:"sourceCidr"`
	DestCIDR   string    `json:"destCidr"`
	Action     string    `json:"action"` // accept | drop | reject
	Enabled    bool      `json:"enabled"`
	Comment    string    `json:"comment"`
	CreatedAt  time.Time `json:"createdAt"`
}

// SnapshotPolicy describes a scheduled VM snapshot retention policy.
type SnapshotPolicy struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	TargetScope    string    `json:"targetScope"`
	Schedule       string    `json:"schedule"`
	RetentionCount int       `json:"retentionCount"`
	IncludeRAM     bool      `json:"includeRam"`
	Enabled        bool      `json:"enabled"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"createdAt"`
}

// IntegrationConnection describes a VMware or Proxmox connection using secret references only.
type IntegrationConnection struct {
	ID            string     `json:"id"`
	Provider      string     `json:"provider"` // vmware | proxmox
	Name          string     `json:"name"`
	EndpointURL   string     `json:"endpointUrl"`
	Username      string     `json:"username"`
	Datacenter    string     `json:"datacenter"`
	SecretRef     string     `json:"secretRef"` // env/vault ref only — never plaintext
	VerifyTLS     bool       `json:"verifyTls"`
	Status        string     `json:"status"`
	LastCheckedAt *time.Time `json:"lastCheckedAt"`
	LastError     *string    `json:"lastError"`
	MetadataOnly  bool       `json:"metadataOnly"`
	CreatedAt     time.Time  `json:"createdAt"`
}

// MigrationPlan describes a staged cross-hypervisor migration request.
type MigrationPlan struct {
	ID            string    `json:"id"`
	SourceType    string    `json:"sourceType"` // kvm-live | proxmox-vma | vmware-v2v
	VMName        string    `json:"vmName"`
	SourceRef     string    `json:"sourceRef"`
	TargetNode    string    `json:"targetNode"`
	TargetStorage string    `json:"targetStorage"`
	Mode          string    `json:"mode"`
	VCPUs         int       `json:"vcpus"`
	MemoryMB      int       `json:"memoryMb"`
	Status        string    `json:"status"`
	MetadataOnly  bool      `json:"metadataOnly"`
	CreatedAt     time.Time `json:"createdAt"`
}

// AuthUser identifies an authenticated control-plane principal.
type AuthUser struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  Role   `json:"role"`
	Realm string `json:"realm"`
}

// UserAccount represents the public view of a local RBAC user account.
type UserAccount struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Email      string  `json:"email"`
	Role       Role    `json:"role"`
	Realm      string  `json:"realm"`
	MFAEnabled bool    `json:"mfaEnabled"`
	LastActive *string `json:"lastActive"`
	Status     string  `json:"status"`
}

// StoredUser extends UserAccount with PBKDF2 password hashing metadata.
type StoredUser struct {
	UserAccount
	PasswordAlgo    string `json:"passwordAlgo"`
	PasswordIter    int    `json:"passwordIter"`
	PasswordSaltHex string `json:"passwordSaltHex"`
	PasswordHashHex string `json:"passwordHashHex"`
}

// StoredSession stores a hashed opaque Bearer session token.
type StoredSession struct {
	ID        string `json:"id"`
	TokenHash string `json:"tokenHash"`
	UserID    string `json:"userId"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
}

// APITokenSummary represents the public view of a scoped API token.
type APITokenSummary struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Prefix     string   `json:"prefix"`
	Role       Role     `json:"role"`
	Scopes     []string `json:"scopes,omitempty"`
	CreatedBy  string   `json:"createdBy"`
	CreatedAt  string   `json:"createdAt"`
	LastUsedAt *string  `json:"lastUsedAt"`
	ExpiresAt  *string  `json:"expiresAt"`
	Revoked    bool     `json:"revoked"`
}

// StoredAPIToken extends APITokenSummary with the SHA-256 token digest.
type StoredAPIToken struct {
	APITokenSummary
	TokenHash string `json:"tokenHash"`
}

// PersistedState represents the atomic JSON state snapshot written to disk.
type PersistedState struct {
	SchemaVersion       int                     `json:"schemaVersion"`
	UpdatedAt           string                  `json:"updatedAt"`
	Users               []StoredUser            `json:"users"`
	Sessions            []StoredSession         `json:"sessions"`
	APITokens           []StoredAPIToken        `json:"apiTokens"`
	Storages            []StoragePool           `json:"storages"`
	Networks            []NetworkBridge         `json:"networks"`
	IPPools             []IPPool                `json:"ipPools"`
	Images              []OSImage               `json:"images"`
	CloudInitTemplates  []CloudInitTemplate     `json:"cloudInitTemplates"`
	BackupJobs          []BackupJob             `json:"backupJobs"`
	BackupArchives      []BackupArchive         `json:"backupArchives"`
	Orchestrators       []OrchestratorPlan      `json:"orchestrators"`
	CephPlans           []CephClusterPlan       `json:"cephPlans"`
	FirewallRules       []FirewallRule          `json:"firewallRules"`
	SnapshotPolicies    []SnapshotPolicy        `json:"snapshotPolicies"`
	Integrations        []IntegrationConnection `json:"integrations"`
	MigrationPlans      []MigrationPlan         `json:"migrationPlans"`
	AuditLog            []AuditEvent            `json:"auditLog"`
	AuditAnchorHash     string                  `json:"auditAnchorHash,omitempty"`
	AuditTruncatedCount int                     `json:"auditTruncatedCount,omitempty"`
	MaintenanceNodes    []string                `json:"maintenanceNodes,omitempty"`
}
