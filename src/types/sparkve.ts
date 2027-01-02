export type Role = 'SuperAdmin' | 'ClusterAdmin' | 'VMOperator' | 'Auditor';

export type RBACAction =
  | 'cluster:read'
  | 'cluster:manage'
  | 'vm:read'
  | 'vm:operate'
  | 'vm:create'
  | 'vm:delete'
  | 'vm:migrate'
  | 'storage:manage'
  | 'network:manage'
  | 'backup:manage'
  | 'rbac:manage';

export type NodeStatus = 'online' | 'maintenance' | 'offline';
export type VMStatus = 'running' | 'stopped' | 'paused' | 'migrating';
export type DiskFormat = 'qcow2' | 'raw' | 'rbd' | 'vmdk';
export type StorageType = 'Local' | 'Ceph-RBD' | 'NFS' | 'ZFS' | 'iSCSI';
export type NetworkType = 'bridge' | 'bond' | 'vlan';
export type NavSection =
  | 'overview'
  | 'instances'
  | 'storage'
  | 'images'
  | 'networks'
  | 'firewall'
  | 'topology'
  | 'snapshots'
  | 'backups'
  | 'reports'
  | 'ceph-monitor'
  | 'ceph-management'
  | 'terminal'
  | 'cluster'
  | 'cluster-ops'
  | 'docker'
  | 'podman'
  | 'vagrant'
  | 'kubernetes'
  | 'migration'
  | 'vmware'
  | 'proxmox'
  | 'windows'
  | 'rbac'
  | 'settings';

export type OrchestratorKind = 'docker' | 'podman' | 'vagrant' | 'kubernetes';
export type IntegrationProvider = 'vmware' | 'proxmox';

export type SubsystemTier = 'core' | 'hardware' | 'cluster' | 'optional' | 'integration';

export interface SubsystemStatus {
  id: string;
  name: string;
  category: 'hypervisor' | 'storage' | 'cluster' | 'security' | 'database' | 'orchestrator' | 'integration';
  tier?: SubsystemTier;
  available: boolean;
  path?: string;
  reason: string;
  checkedAt: string;
}

export interface HostNetworkInterface {
  name: string;
  addresses: string[];
  mac: string;
  internal: boolean;
  rxBytes: number;
  txBytes: number;
  rxErrors: number;
  txErrors: number;
}

export interface HostDiscovery {
  hostname: string;
  osName: string;
  osId: string;
  osVersion: string;
  kernel: string;
  arch: string;
  cpuModel: string;
  cpuCores: number;
  cpuFlags: string[];
  virtCapable: boolean;
  virtExtension: 'vmx' | 'svm' | 'none';
  memoryTotalBytes: number;
  memoryAvailableBytes: number;
  rootDiskTotalBytes: number | null;
  rootDiskUsedBytes: number | null;
  rootDiskAvailBytes: number | null;
  uptimeSeconds: number;
  loadAverage: [number, number, number];
  interfaces: HostNetworkInterface[];
  subsystems: SubsystemStatus[];
  hypervisorAvailable: boolean;
  sampledAt: string;
  warnings: string[];
}

export interface ClusterNode {
  id: string;
  hostname: string;
  role: 'Primary Controller' | 'Compute + Storage' | 'Compute Node' | 'Witness / Quorum' | 'Control Plane Host';
  ip: string;
  status: NodeStatus;
  os: string;
  kernel: string;
  qemuVersion: string;
  cpuModel: string;
  cpuCores: number;
  cpuUsagePct: number;
  memoryTotalGb: number;
  memoryUsedGb: number;
  storageTotalTb: number;
  storageUsedTb: number;
  uptimeSeconds: number;
  quorumVotes: number;
  haState: 'active' | 'standby' | 'fenced' | 'standalone' | 'maintenance';
  fenceAgent: string;
  temperatureC: number | null;
  loadAverage: [number, number, number];
  nicSpeedGbps: number | null;
}

export interface VMInstance {
  id: string;
  vmid: number;
  name: string;
  nodeId: string;
  status: VMStatus;
  osType:
    | 'Debian 13'
    | 'Debian 14'
    | 'Ubuntu 24.04'
    | 'RHEL 9'
    | 'FreeBSD 15'
    | 'Windows 11'
    | 'Windows Server 2025'
    | (string & {});
  vcpus: number;
  memoryGb: number;
  diskGb: number;
  diskFormat: DiskFormat;
  storagePool: string;
  networkBridge: string;
  vlan: number;
  ipAddress: string;
  macAddress: string;
  tpm2Enabled: boolean;
  cloudInit: boolean;
  virtio: boolean;
  uefi: boolean;
  haEnabled: boolean;
  haPriority: number;
  tags: string[];
  cpuUsagePct: number;
  memoryUsedGb: number;
  netRxMbps: number;
  netTxMbps: number;
  diskIops: number;
  uptimeSeconds: number;
  lastSnapshot: string;
  snapshots?: VMSnapshot[];
  createdAt: string;
  description: string;
}

export interface VMSnapshot {
  id: string;
  name: string;
  createdAt: string;
  sizeGb: number;
  includeRam: boolean;
  description: string;
}

export interface RBDImage {
  name: string;
  pool?: string;
  poolId?: string;
  poolName?: string;
  sizeBytes?: number;
  sizeGb?: number;
  format: number;
  usedGb?: number | null;
  protected: boolean;
  inUse?: boolean;
  attachedVm?: string;
  createdAt?: string;
}

export interface StoragePool {
  id: string;
  name: string;
  type: StorageType;
  content: string;
  path: string;
  shared: boolean;
  enabled: boolean;
  verified: boolean;
  verificationNote: string;
  totalGb: number;
  usedGb: number;
  iops: number | null;
  latencyMs: number | null;
  monitors?: string;
  poolName?: string;
  secretRef?: string;
}

export interface OSImage {
  id: string;
  name: string;
  filename: string;
  kind: 'iso' | 'base-image';
  osFamily: string;
  version: string;
  sizeGb: number;
  format: 'iso' | 'qcow2' | 'raw';
  storagePool: string;
  checksumSha256: string;
  uploadedAt: string;
}

export interface CloudInitTemplate {
  id: string;
  name: string;
  osFamily: string;
  defaultUser: string;
  packages: string[];
  sshKeyConfigured: boolean;
  userDataSnippet: string;
  updatedAt: string;
}

export interface NetworkBridge {
  id: string;
  name: string;
  type: NetworkType;
  nodeId: string;
  slaves: string[];
  cidr: string;
  gateway: string;
  vlanId?: number;
  mtu: number;
  status: 'up' | 'down' | 'configured';
  linkMbps: number | null;
  rxMbps: number | null;
  txMbps: number | null;
  persistent: boolean;
  comment: string;
}

export interface IPPool {
  id: string;
  name: string;
  interfaceName: string;
  network: string;
  gateway: string;
  dns1: string;
  dns2: string;
  startIp: string;
  endIp: string;
  totalIps: number;
  assignedIps: Record<string, string>;
  enabled: boolean;
}

export interface BackupJob {
  id: string;
  name: string;
  targetStorage: string;
  scope: string;
  schedule: string;
  retentionGfs: string;
  mode: 'snapshot' | 'suspend' | 'stop';
  compression: 'zstd' | 'lz4' | 'gzip';
  encryption: boolean;
  lastRunAt: string | null;
  lastDurationS: number | null;
  lastSizeGb: number | null;
  status: 'scheduled' | 'verified' | 'running' | 'warning' | 'unavailable';
  dedupeRatio: number | null;
}

export interface BackupArchive {
  id: string;
  jobId: string;
  vmName: string;
  vmid: number;
  storage: string;
  createdAt: string;
  sizeGb: number;
  durationS: number;
  checksumSha256: string;
  verified: boolean;
  encrypted: boolean;
}

export interface UserAccount {
  id: string;
  name: string;
  email: string;
  role: Role;
  realm: 'sparkve-local' | 'env-bootstrap';
  mfaEnabled: boolean;
  lastActive: string | null;
  status: 'active' | 'locked';
}

export interface ApiTokenSummary {
  id: string;
  name: string;
  prefix: string;
  role: Role;
  createdBy: string;
  createdAt: string;
  lastUsedAt: string | null;
  expiresAt: string | null;
  revoked: boolean;
}

export interface AuditEntry {
  id: string;
  timestamp: string;
  actor: string;
  role: Role;
  action: string;
  resource: string;
  nodeId: string;
  outcome: 'success' | 'denied' | 'warning';
  detail: string;
  prevHash: string;
  hash: string;
}

export interface AuditVerifyResult {
  valid: boolean;
  entriesChecked: number;
  truncated?: boolean;
  truncatedCount?: number;
  brokenAtId: string | null;
  reason?: string;
  verifiedAt: string;
}

export interface TelemetryPoint {
  time: string;
  cpuPct: number;
  memoryPct: number;
  netRxMbps: number;
  netTxMbps: number;
  diskIops: number | null;
  readLatencyMs: number | null;
  writeLatencyMs: number | null;
  cpuReadyMs: number | null;
}

export interface HARule {
  id: string;
  vmid: number;
  vmName: string;
  primaryNode: string;
  failoverNodes: string[];
  state: 'started' | 'standby' | 'ignored';
  maxRestart: number;
  maxRelocate: number;
  priority: number;
}

export interface MigrationJob {
  id: string;
  vmId: string;
  vmName: string;
  fromNode: string;
  toNode: string;
  mode: 'live-precopy' | 'live-postcopy' | 'offline';
  progressPct: number;
  transferredGb: number;
  totalGb: number;
  downtimeMs: number;
  startedAt: string;
  status: 'completed' | 'in-progress';
}

export interface AuthUser {
  id: string;
  name: string;
  email: string;
  role: Role;
  realm: 'sparkve-local' | 'env-bootstrap';
}

export interface AuthStatus {
  needsSetup: boolean;
  envPasswordConfigured: boolean;
  authenticated: boolean;
  user: AuthUser | null;
}

export interface OrchestratorPlan {
  id: string;
  kind: OrchestratorKind;
  name: string;
  mode: 'cluster' | 'standalone';
  primaryCount: number;
  workerCount: number;
  primaryVcpus: number;
  primaryMemoryGb: number;
  primaryDiskGb: number;
  workerVcpus: number;
  workerMemoryGb: number;
  workerDiskGb: number;
  baseImage: string;
  storagePool: string;
  networkBridge: string;
  consolePort: number | null;
  loginUser: string;
  status: 'planned' | 'unavailable';
  metadataOnly: boolean;
  appliedToHost: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface CephClusterNodePlan {
  hostname: string;
  ip: string;
  admin: boolean;
}

export interface CephClusterPlan {
  id: string;
  name: string;
  adminNodeIp: string;
  publicNetworkCidr: string;
  clusterNetworkCidr: string;
  nodes: CephClusterNodePlan[];
  desiredOsds: number;
  desiredPools: string[];
  status: 'planned' | 'unavailable';
  metadataOnly: boolean;
  appliedToHost: boolean;
  updatedAt: string;
}

export interface FirewallRule {
  id: string;
  name: string;
  direction: 'in' | 'out' | 'forward';
  protocol: 'tcp' | 'udp' | 'icmp' | 'all';
  port: string;
  sourceCidr: string;
  destCidr: string;
  action: 'accept' | 'drop' | 'reject';
  enabled: boolean;
  comment: string;
  createdAt: string;
}

export interface SnapshotPolicy {
  id: string;
  name: string;
  targetScope: string;
  schedule: string;
  retentionCount: number;
  includeRam: boolean;
  enabled: boolean;
  status: 'scheduled' | 'unavailable';
  createdAt: string;
}

export interface IntegrationConnection {
  id: string;
  provider: IntegrationProvider;
  name: string;
  endpointUrl: string;
  username: string;
  datacenter: string;
  secretRef: string;
  verifyTls: boolean;
  status: 'unverified' | 'unreachable' | 'unavailable';
  lastCheckedAt: string | null;
  lastError: string | null;
  metadataOnly: boolean;
  createdAt: string;
}

export interface MigrationPlan {
  id: string;
  sourceType: 'kvm-live' | 'proxmox-vma' | 'vmware-v2v';
  vmName: string;
  sourceRef: string;
  targetNode: string;
  targetStorage: string;
  mode: 'live-precopy' | 'live-postcopy' | 'offline' | 'import';
  vcpus: number;
  memoryMb: number;
  status: 'planned' | 'unavailable';
  metadataOnly: boolean;
  createdAt: string;
}

export interface SystemUpdateStatus {
  available: boolean;
  packageManager: 'apt-get' | 'dpkg' | 'unavailable';
  reason: string;
  pendingCount: number | null;
  checkedAt: string;
}

export interface TerminalDiagnosticResult {
  commandId: string;
  label: string;
  output: string;
  checkedAt: string;
  readOnly: true;
}

export interface HostZFSPool {
  name: string;
  sizeBytes: number;
  allocBytes: number;
  freeBytes: number;
  health: string;
}

export interface ClusterOverview {
  clusterName: string;
  datacenter: string;
  dataSource: 'live-host';
  hypervisorAvailable: boolean;
  quorumHealthy: boolean | null;
  quorumVotes: number;
  quorumTotal: number;
  kernelVersion: string;
  qemuVersion: string | null;
  debianBase: string;
  host: HostDiscovery;
  nodes: ClusterNode[];
  instances: VMInstance[];
  storages: StoragePool[];
  hostPools?: HostZFSPool[];
  rbdImages: RBDImage[];
  images: OSImage[];
  cloudInitTemplates: CloudInitTemplate[];
  networks: NetworkBridge[];
  ipPools: IPPool[];
  backupJobs: BackupJob[];
  backupArchives: BackupArchive[];
  haRules: HARule[];
  migrations: MigrationJob[];
  migrationPlans: MigrationPlan[];
  orchestrators: OrchestratorPlan[];
  cephPlans: CephClusterPlan[];
  firewallRules: FirewallRule[];
  snapshotPolicies: SnapshotPolicy[];
  integrations: IntegrationConnection[];
  users: UserAccount[];
  apiTokens: ApiTokenSummary[];
  auditLog: AuditEntry[];
  telemetry: TelemetryPoint[];
}

export interface WidgetConfig {
  id: string;
  label: string;
  visible: boolean;
  order: number;
}
