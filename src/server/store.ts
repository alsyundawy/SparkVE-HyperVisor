import { createHash, createHmac, randomUUID, timingSafeEqual } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import type {
  ApiTokenSummary,
  AuditEntry,
  AuditVerifyResult,
  BackupArchive,
  BackupJob,
  CephClusterPlan,
  CloudInitTemplate,
  FirewallRule,
  IPPool,
  IntegrationConnection,
  MigrationPlan,
  NetworkBridge,
  OSImage,
  OrchestratorPlan,
  Role,
  SnapshotPolicy,
  StoragePool,
  UserAccount,
} from '../types/sparkve.ts';

export interface StoredUser extends UserAccount {
  passwordSaltHex: string;
  passwordHashHex: string;
}

export interface StoredSession {
  id: string;
  tokenHash: string;
  userId: string;
  createdAt: string;
  expiresAt: string;
}

export interface StoredApiToken extends ApiTokenSummary {
  tokenHash: string;
}

export interface PersistedState {
  schemaVersion: 1;
  updatedAt: string;
  users: StoredUser[];
  sessions: StoredSession[];
  apiTokens: StoredApiToken[];
  storages: StoragePool[];
  networks: NetworkBridge[];
  ipPools: IPPool[];
  images: OSImage[];
  cloudInitTemplates: CloudInitTemplate[];
  backupJobs: BackupJob[];
  backupArchives: BackupArchive[];
  orchestrators: OrchestratorPlan[];
  cephPlans: CephClusterPlan[];
  firewallRules: FirewallRule[];
  snapshotPolicies: SnapshotPolicy[];
  integrations: IntegrationConnection[];
  migrationPlans: MigrationPlan[];
  auditLog: AuditEntry[];
  auditAnchorHash?: string;
  auditTruncatedCount?: number;
}

interface StateEnvelope {
  checksumSha256: string;
  hmacSha256?: string;
  payload: PersistedState;
}

const GENESIS_HASH = '0'.repeat(64);
const MAX_AUDIT_ENTRIES = 500;

export function computeAuditHash(entry: Omit<AuditEntry, 'hash'>): string {
  const canonical = [
    entry.prevHash,
    entry.id,
    entry.timestamp,
    entry.actor,
    entry.role,
    entry.action,
    entry.resource,
    entry.nodeId,
    entry.outcome,
    entry.detail,
  ].join('|');
  return createHash('sha256').update(canonical, 'utf8').digest('hex');
}

export function verifyAuditChain(
  entriesNewestFirst: AuditEntry[],
  anchorHash = GENESIS_HASH,
  truncatedCount = 0,
): AuditVerifyResult {
  const verifiedAt = new Date().toISOString();
  const truncated = truncatedCount > 0;
  if (entriesNewestFirst.length === 0) {
    return {
      valid: true,
      entriesChecked: 0,
      ...(truncated ? { truncated: true, truncatedCount } : {}),
      brokenAtId: null,
      verifiedAt,
    };
  }
  // Walk chronologically from oldest to newest starting from GENESIS_HASH (or persisted truncation anchor)
  const chronological = [...entriesNewestFirst].reverse();
  let expectedPrev = anchorHash || GENESIS_HASH;
  for (let i = 0; i < chronological.length; i++) {
    const entry = chronological[i];
    if (entry.prevHash !== expectedPrev) {
      return {
        valid: false,
        entriesChecked: i + 1,
        ...(truncated ? { truncated: true, truncatedCount } : {}),
        brokenAtId: entry.id,
        reason: `Broken prevHash link at ${entry.id}`,
        verifiedAt,
      };
    }
    const computed = computeAuditHash({
      id: entry.id,
      timestamp: entry.timestamp,
      actor: entry.actor,
      role: entry.role,
      action: entry.action,
      resource: entry.resource,
      nodeId: entry.nodeId,
      outcome: entry.outcome,
      detail: entry.detail,
      prevHash: entry.prevHash,
    });
    if (computed !== entry.hash) {
      return {
        valid: false,
        entriesChecked: i + 1,
        ...(truncated ? { truncated: true, truncatedCount } : {}),
        brokenAtId: entry.id,
        reason: `Payload checksum mismatch at ${entry.id}`,
        verifiedAt,
      };
    }
    expectedPrev = entry.hash;
  }
  return {
    valid: true,
    entriesChecked: chronological.length,
    ...(truncated ? { truncated: true, truncatedCount } : {}),
    brokenAtId: null,
    verifiedAt,
  };
}

function emptyState(): PersistedState {
  return {
    schemaVersion: 1,
    updatedAt: new Date().toISOString(),
    users: [],
    sessions: [],
    apiTokens: [],
    storages: [],
    networks: [],
    ipPools: [],
    images: [],
    cloudInitTemplates: [],
    backupJobs: [],
    backupArchives: [],
    orchestrators: [],
    cephPlans: [],
    firewallRules: [],
    snapshotPolicies: [],
    integrations: [],
    migrationPlans: [],
    auditLog: [],
  };
}

function checksumPayload(payload: PersistedState): string {
  return createHash('sha256').update(JSON.stringify(payload), 'utf8').digest('hex');
}

function hmacPayload(payload: PersistedState, key: string): string {
  return createHmac('sha256', key).update(JSON.stringify(payload), 'utf8').digest('hex');
}

function safeDigestEqual(a: string, b: string): boolean {
  const bufA = Buffer.from(a, 'utf8');
  const bufB = Buffer.from(b, 'utf8');
  if (bufA.length !== bufB.length) return false;
  return timingSafeEqual(bufA, bufB);
}

export class DurableStore {
  public readonly filePath: string;
  public state: PersistedState;
  public loadedFromDisk = false;
  public integrityError: string | null = null;
  public readonly lockedReason: string | null = null;
  private readonly hmacKey: string;

  constructor(stateDir?: string, hmacKey = process.env.SPARKVE_STATE_HMAC_KEY ?? '') {
    const baseDir = path.resolve(stateDir || process.env.SPARKVE_STATE_DIR || path.join(process.cwd(), '.sparkve-data'));
    this.filePath = path.join(baseDir, 'state.json');
    this.hmacKey = hmacKey.trim();
    fs.mkdirSync(baseDir, { recursive: true, mode: 0o700 });
    this.state = this.load();
    this.lockedReason = this.integrityError;
  }

  private preserveCorruptCopy(): void {
    try {
      const backupPath = `${this.filePath}.corrupt.${Date.now()}`;
      if (fs.existsSync(this.filePath) && !fs.existsSync(backupPath)) {
        fs.copyFileSync(this.filePath, backupPath);
        fs.chmodSync(backupPath, 0o600);
      }
    } catch {
      // Best-effort forensic copy; never overwrite original corrupt file
    }
  }

  private load(): PersistedState {
    if (!fs.existsSync(this.filePath)) {
      return emptyState();
    }
    try {
      const raw = fs.readFileSync(this.filePath, 'utf8');
      const parsed = JSON.parse(raw) as StateEnvelope;
      if (!parsed || typeof parsed !== 'object' || !parsed.payload || parsed.payload.schemaVersion !== 1) {
        this.integrityError = 'State file schema version mismatch; store locked fail-closed.';
        this.preserveCorruptCopy();
        return emptyState();
      }
      const computed = checksumPayload(parsed.payload);
      if (typeof parsed.checksumSha256 !== 'string' || !safeDigestEqual(computed, parsed.checksumSha256)) {
        this.integrityError = 'State file SHA-256 integrity check failed; store locked fail-closed.';
        this.preserveCorruptCopy();
        return emptyState();
      }
      if (this.hmacKey) {
        if (typeof parsed.hmacSha256 !== 'string') {
          this.integrityError = 'State file missing required HMAC signature; store locked fail-closed.';
          this.preserveCorruptCopy();
          return emptyState();
        }
        const expectedHmac = hmacPayload(parsed.payload, this.hmacKey);
        if (!safeDigestEqual(expectedHmac, parsed.hmacSha256)) {
          this.integrityError = 'State file HMAC integrity check failed; store locked fail-closed.';
          this.preserveCorruptCopy();
          return emptyState();
        }
      }
      this.loadedFromDisk = true;
      // Backward-compatible hydration AFTER SHA-256 / HMAC verification succeeds
      return {
        ...emptyState(),
        ...parsed.payload,
        orchestrators: Array.isArray(parsed.payload.orchestrators) ? parsed.payload.orchestrators : [],
        cephPlans: Array.isArray(parsed.payload.cephPlans) ? parsed.payload.cephPlans : [],
        firewallRules: Array.isArray(parsed.payload.firewallRules) ? parsed.payload.firewallRules : [],
        snapshotPolicies: Array.isArray(parsed.payload.snapshotPolicies) ? parsed.payload.snapshotPolicies : [],
        integrations: Array.isArray(parsed.payload.integrations) ? parsed.payload.integrations : [],
        migrationPlans: Array.isArray(parsed.payload.migrationPlans) ? parsed.payload.migrationPlans : [],
      };
    } catch (err) {
      this.integrityError = `Failed to load state file (locked fail-closed): ${err instanceof Error ? err.message : 'unknown error'}`;
      this.preserveCorruptCopy();
      return emptyState();
    }
  }

  public persist(): void {
    // Fail-closed: NEVER overwrite a corrupted or tampered state.json on disk
    if (this.integrityError !== null) {
      throw new Error(`Refusing to persist state while integrity error is active: ${this.integrityError}`);
    }
    this.state.updatedAt = new Date().toISOString();
    // Prune expired sessions before persisting
    const nowMs = Date.now();
    this.state.sessions = this.state.sessions.filter((s) => Date.parse(s.expiresAt) > nowMs);

    const envelope: StateEnvelope = {
      checksumSha256: checksumPayload(this.state),
      ...(this.hmacKey ? { hmacSha256: hmacPayload(this.state, this.hmacKey) } : {}),
      payload: this.state,
    };
    const dir = path.dirname(this.filePath);
    const tmpPath = path.join(dir, `.state.${process.pid}.${randomUUID()}.tmp`);
    const serialized = JSON.stringify(envelope, null, 2);

    const fd = fs.openSync(tmpPath, 'w', 0o600);
    try {
      fs.writeFileSync(fd, serialized, 'utf8');
      fs.fsyncSync(fd);
    } finally {
      fs.closeSync(fd);
    }
    fs.renameSync(tmpPath, this.filePath);
    try {
      const dirFd = fs.openSync(dir, 'r');
      try {
        fs.fsyncSync(dirFd);
      } finally {
        fs.closeSync(dirFd);
      }
    } catch {
      // Directory fsync may be unsupported on some virtual filesystems
    }
  }

  public appendAudit(
    actor: string,
    role: Role,
    action: string,
    resource: string,
    nodeId: string,
    outcome: AuditEntry['outcome'],
    detail: string,
  ): AuditEntry {
    const prevHash = this.state.auditLog[0]?.hash ?? GENESIS_HASH;
    const base: Omit<AuditEntry, 'hash'> = {
      id: `aud-${randomUUID().slice(0, 8)}`,
      timestamp: new Date().toISOString(),
      actor,
      role,
      action,
      resource,
      nodeId,
      outcome,
      detail,
      prevHash,
    };
    const entry: AuditEntry = { ...base, hash: computeAuditHash(base) };
    this.state.auditLog.unshift(entry);
    if (this.state.auditLog.length > MAX_AUDIT_ENTRIES) {
      const dropped = this.state.auditLog.pop();
      if (dropped) {
        this.state.auditAnchorHash = dropped.hash;
        this.state.auditTruncatedCount = (this.state.auditTruncatedCount ?? 0) + 1;
      }
    }
    if (this.integrityError === null) {
      this.persist();
    }
    return entry;
  }

  public verifyAudit(): AuditVerifyResult {
    return verifyAuditChain(
      this.state.auditLog,
      this.state.auditAnchorHash ?? GENESIS_HASH,
      this.state.auditTruncatedCount ?? 0,
    );
  }

  public publicUsers(): UserAccount[] {
    return this.state.users.map(({ passwordHashHex: _h, passwordSaltHex: _s, ...pub }) => pub);
  }

  public publicApiTokens(): ApiTokenSummary[] {
    return this.state.apiTokens.map(({ tokenHash: _h, ...pub }) => pub);
  }
}
