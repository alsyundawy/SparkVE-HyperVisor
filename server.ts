import express, { type NextFunction, type Request, type Response } from 'express';
import { rateLimit } from 'express-rate-limit';
import path from 'node:path';
import { isIP } from 'node:net';
import { lookup } from 'node:dns/promises';
import { pathToFileURL } from 'node:url';
import { randomUUID } from 'node:crypto';
import { z } from 'zod';
import {
  extractBearerToken,
  generateOpaqueToken,
  hashPassword,
  hashToken,
  LoginRateLimiter,
  safeCompareStrings,
  validatePasswordStrength,
  verifyPassword,
} from './src/server/auth.ts';
import { HostCollector } from './src/server/hostCollector.ts';
import { DurableStore } from './src/server/store.ts';
import { CaptchaStore } from './src/server/captcha.ts';
import {
  VIRTIO_DRIVER_FAMILIES,
  VIRTIO_WIN_CATALOG_SOURCE,
  VIRTIO_WIN_CATALOG_VERSION,
  WINDOWS_COMPATIBILITY_MATRIX,
  WINDOWS_HARDWARE_PROFILES,
} from './src/data/windowsProfiles.ts';
import fs from 'node:fs';
import os from 'node:os';
import {
  calculateIPPoolStats,
  generateInterfacesConfig,
  generateNftablesConfig,
  hasPermission,
  isDisallowedProbeHost,
  isSafeVmaFilename,
  isValidCidr,
  sanitizeImageFilename,
  validateFirewallRule,
  validateIntegrationEndpointUrl,
  validateOrchestratorInput,
} from './src/utils/sparkve.ts';
import type {
  AuthUser,
  ClusterOverview,
  IntegrationProvider,
  OrchestratorKind,
  RBACAction,
  Role,
} from './src/types/sparkve.ts';

const SPARKVE_VERSION = '0.15.1';
const PORT = Number(process.env.PORT ?? 3000);
const isProduction = process.env.NODE_ENV === 'production';
const SESSION_TTL_MS = 12 * 60 * 60 * 1000;
const MAX_ENV_SESSIONS = 10_000;
const BLOCKED_KEYS = new Set(['__proto__', 'constructor', 'prototype']);
const SAFE_SLAVE_RE = /^[a-zA-Z0-9._-]{1,15}$/;

function isValidSecretRef(ref: string | undefined): boolean {
  const trimmed = (ref ?? '').trim();
  if (trimmed === '') return true;
  if (/[\r\n\0]/.test(trimmed)) return false;
  for (const prefix of ['env:', 'vault:']) {
    if (trimmed.startsWith(prefix)) {
      return trimmed.slice(prefix.length).trim() !== '';
    }
  }
  return false;
}

function ipToBigInt(ip: string): { version: 4 | 6; value: bigint } | null {
  const v = isIP(ip.trim());
  if (v === 4) {
    const value = ip
      .trim()
      .split('.')
      .reduce((acc, part) => (acc << 8n) + BigInt(Number(part)), 0n);
    return { version: 4, value };
  }
  if (v === 6) {
    const raw = ip.trim().toLowerCase();
    const [head, tail] = raw.split('::');
    const left = head ? head.split(':').filter(Boolean) : [];
    const right = tail !== undefined && tail ? tail.split(':').filter(Boolean) : [];
    // Handle IPv4-mapped suffix inside IPv6 literal
    const expandTail = (parts: string[]): string[] => {
      if (parts.length > 0 && parts[parts.length - 1].includes('.')) {
        const ipv4Parts = parts[parts.length - 1].split('.').map(Number);
        const hi = ((ipv4Parts[0] << 8) | ipv4Parts[1]).toString(16);
        const lo = ((ipv4Parts[2] << 8) | ipv4Parts[3]).toString(16);
        return [...parts.slice(0, -1), hi, lo];
      }
      return parts;
    };
    const lParts = expandTail(left);
    const rParts = expandTail(right);
    const missing = 8 - (lParts.length + rParts.length);
    if (missing < 0) return null;
    const full = tail !== undefined ? [...lParts, ...Array<string>(missing).fill('0'), ...rParts] : lParts;
    if (full.length !== 8) return null;
    const value = full.reduce((acc, g) => (acc << 16n) + BigInt(Number.parseInt(g, 16)), 0n);
    return { version: 6, value };
  }
  return null;
}

function isIpInCidr(ip: string, cidr: string): boolean {
  const [netAddr, prefixStr] = cidr.trim().split('/');
  if (!netAddr || !prefixStr || !/^\d+$/.test(prefixStr)) return false;
  const parsedIp = ipToBigInt(ip);
  const parsedNet = ipToBigInt(netAddr);
  if (!parsedIp || !parsedNet || parsedIp.version !== parsedNet.version) return false;
  const bits = parsedIp.version === 4 ? 32 : 128;
  const prefix = Number(prefixStr);
  if (prefix < 0 || prefix > bits) return false;
  if (prefix === 0) return true;
  const shift = BigInt(bits - prefix);
  return (parsedIp.value >> shift) === (parsedNet.value >> shift);
}

function isIpInRange(ip: string, startIp: string, endIp: string): boolean {
  const p = ipToBigInt(ip);
  const s = ipToBigInt(startIp);
  const e = ipToBigInt(endIp);
  if (!p || !s || !e || p.version !== s.version || p.version !== e.version) return false;
  return p.value >= s.value && p.value <= e.value;
}

function isValidIpPoolRange(network: string, gateway: string, startIp: string, endIp: string): boolean {
  if (!isIpInCidr(gateway, network) || !isIpInCidr(startIp, network) || !isIpInCidr(endIp, network)) {
    return false;
  }
  return isIpInRange(startIp, startIp, endIp);
}

const CAPTCHA_MAX_FAILURES = 10;
const CAPTCHA_LOCKOUT_MS = 15 * 60 * 1000;
const CAPTCHA_LOCKOUT_RETRY_AFTER_SEC = Math.floor(CAPTCHA_LOCKOUT_MS / 1000);
const CAPTCHA_MAX_TRACKED_KEYS = 10_000;

let store = new DurableStore();
const hostCollector = new HostCollector();
let loginLimiter = new LoginRateLimiter(12, 60_000, 10_000);
let captchaFailLimiter = new LoginRateLimiter(CAPTCHA_MAX_FAILURES, CAPTCHA_LOCKOUT_MS, CAPTCHA_MAX_TRACKED_KEYS);
let captchaStore = new CaptchaStore();
let setupInFlight = false;
const pendingCreateEmails = new Set<string>();
const dummyPasswordHashPromise = hashPassword('sparkve-timing-dummy-value-never-used');

// Initial warm-up sample so /proc/stat delta starts populating immediately
hostCollector.sampleTelemetry();
const telemetryTimer = setInterval(() => {
  hostCollector.sampleTelemetry();
}, 5000);
telemetryTimer.unref();

// Env passcode sessions live in memory only; local DB users persist hashed sessions
interface AuthenticatedRequest extends Request {
  authUser?: AuthUser;
  authTokenHash?: string;
}

const envSessions = new Map<string, { user: AuthUser; expiresAtMs: number }>();

const roleSchema = z.enum(['SuperAdmin', 'ClusterAdmin', 'VMOperator', 'Auditor']);

const setupSchema = z.object({
  name: z.string().trim().min(2).max(80),
  email: z.string().trim().email().max(120),
  password: z.string().min(10).max(256),
});

const loginSchema = z.object({
  email: z.string().trim().min(2).max(120),
  password: z.string().min(1).max(256),
  captchaId: z.string().trim().max(128).optional(),
  captchaAnswer: z.string().trim().max(128).optional(),
});

const createUserSchema = z.object({
  name: z.string().trim().min(2).max(80),
  email: z.string().trim().email().max(120),
  role: roleSchema,
  password: z.string().min(10).max(256),
});

const createTokenSchema = z.object({
  name: z.string().trim().min(2).max(64),
  role: roleSchema,
  expiresInDays: z.number().int().min(1).max(365).default(30),
});

const storageSchema = z.object({
  name: z.string().trim().regex(/^[a-zA-Z0-9][a-zA-Z0-9_-]{1,48}$/),
  type: z.enum(['Local', 'Ceph-RBD', 'NFS', 'ZFS', 'iSCSI']),
  content: z.string().trim().min(2).max(120),
  path: z
    .string()
    .trim()
    .min(2)
    .max(180)
    .refine((v) => v.startsWith('/') && !v.includes('..') && !v.includes('\\') && !v.includes('\0'), 'Must be a valid absolute path without traversal'),
  shared: z.boolean(),
  totalGb: z.number().int().min(64).max(1048576),
  monitors: z.string().trim().max(200).optional(),
  secretRef: z
    .string()
    .trim()
    .max(120)
    .refine((v) => isValidSecretRef(v), 'secretRef must start with env: or vault:')
    .optional(),
});

const networkSchema = z.object({
  name: z.string().trim().regex(/^(vmbr|bond|vlan)[0-9]{1,4}(\.[0-9]{1,4})?$/),
  type: z.enum(['bridge', 'bond', 'vlan']),
  nodeId: z.string().trim().min(1).max(64).refine((v) => !/[\r\n]/.test(v), 'Invalid nodeId'),
  slaves: z.array(z.string().trim().regex(SAFE_SLAVE_RE, 'Invalid slave interface name')).min(1).max(8),
  cidr: z
    .string()
    .trim()
    .min(3)
    .max(43)
    .refine(
      (v) => v === 'manual' || v === 'LACP 802.3ad' || isValidCidr(v),
      'Must be a valid IPv4/IPv6 CIDR, "manual", or "LACP 802.3ad"',
    ),
  gateway: z
    .string()
    .trim()
    .max(45)
    .refine((v) => v === '' || v === '-' || isIP(v) !== 0, 'Invalid gateway IP')
    .default('-'),
  vlanId: z.number().int().min(0).max(4094).optional(),
  mtu: z.number().int().min(576).max(9216).default(1500),
  comment: z.string().trim().max(160).refine((v) => !/[\r\n]/.test(v), 'Newlines not allowed in comment').default(''),
});

const backupJobSchema = z.object({
  name: z.string().trim().min(3).max(80),
  targetStorage: z.string().trim().min(1).max(64),
  scope: z.string().trim().min(2).max(120),
  schedule: z.string().trim().min(5).max(40),
  retentionGfs: z.string().trim().min(3).max(40),
  mode: z.enum(['snapshot', 'suspend', 'stop']).default('snapshot'),
  compression: z.enum(['zstd', 'lz4', 'gzip']).default('zstd'),
  encryption: z.boolean().default(true),
});

const ipPoolActionSchema = z.object({
  ip: z
    .string()
    .trim()
    .refine((v) => !BLOCKED_KEYS.has(v) && isIP(v) !== 0, 'Must be a valid IPv4 or IPv6 address'),
  vmName: z
    .string()
    .trim()
    .regex(/^[a-zA-Z0-9][a-zA-Z0-9.-]{0,61}$/)
    .optional(),
});

const imageSchema = z.object({
  name: z.string().trim().min(2).max(100),
  filename: z.string().trim().min(4).max(128),
  kind: z.enum(['iso', 'base-image']),
  osFamily: z.string().trim().min(2).max(40),
  version: z.string().trim().min(1).max(40),
  sizeGb: z.number().positive().max(256),
  format: z.enum(['iso', 'qcow2', 'raw']),
  storagePool: z.string().trim().min(1).max(64),
  checksumSha256: z.string().trim().regex(/^[a-fA-F0-9]{16,64}$/, 'Provide a 16-64 hex SHA-256 digest').optional(),
});

const cloudInitTemplateSchema = z.object({
  name: z.string().trim().regex(/^[a-zA-Z0-9][a-zA-Z0-9._-]{2,63}$/),
  osFamily: z.string().trim().min(2).max(40),
  defaultUser: z.string().trim().regex(/^[a-z_][a-z0-9_-]{1,31}$/),
  packages: z.array(z.string().trim().regex(/^[a-zA-Z0-9._+-]{1,48}$/)).max(32).default([]),
  sshKeyConfigured: z.boolean().default(true),
  userDataSnippet: z.string().trim().min(10).max(4096),
});

const ipPoolCreateSchema = z.object({
  name: z.string().trim().regex(/^[a-zA-Z0-9][a-zA-Z0-9._-]{2,48}$/),
  interfaceName: z.string().trim().min(2).max(32),
  network: z.string().trim().refine((v) => isValidCidr(v), 'Must be a valid IPv4/IPv6 CIDR'),
  gateway: z.string().trim().refine((v) => isIP(v) !== 0, 'Invalid gateway IP'),
  dns1: z.string().trim().refine((v) => isIP(v) !== 0, 'Invalid primary DNS IP').default('1.1.1.1'),
  dns2: z.string().trim().refine((v) => isIP(v) !== 0, 'Invalid secondary DNS IP').default('9.9.9.9'),
  startIp: z.string().trim().refine((v) => isIP(v) !== 0, 'Invalid start IP'),
  endIp: z.string().trim().refine((v) => isIP(v) !== 0, 'Invalid end IP'),
  totalIps: z.number().int().min(1).max(65534),
  enabled: z.boolean().default(true),
});

interface EndpointCapabilityEntry {
  method: string;
  path: string;
  permission: string;
  mode: 'public' | 'live-host' | 'durable-config' | 'reference-catalog' | 'unavailable-503';
  note: string;
}

const ENDPOINT_CAPABILITIES: EndpointCapabilityEntry[] = [
  { method: 'GET', path: '/api/health', permission: 'public', mode: 'live-host', note: 'Real OS/kernel/arch & subsystem status' },
  { method: 'GET', path: '/api/auth/status', permission: 'public', mode: 'live-host', note: 'Setup & session state without leaking secrets' },
  { method: 'POST', path: '/api/auth/setup', permission: 'public (one-time)', mode: 'durable-config', note: 'Initial SuperAdmin claim, locks with 409 afterward' },
  { method: 'GET', path: '/api/auth/captcha', permission: 'public (rate-limited)', mode: 'live-host', note: 'Single-use 6-char mixed-case dev SVG CAPTCHA fallback (5m TTL; 120/min; 10x fail = 15m lock)' },
  { method: 'POST', path: '/api/auth/login', permission: 'public (rate-limited)', mode: 'durable-config', note: 'scrypt / env password check with 429 limiter' },
  { method: 'GET', path: '/api/auth/me', permission: 'authenticated', mode: 'live-host', note: 'Current verified principal' },
  { method: 'POST', path: '/api/auth/logout', permission: 'authenticated', mode: 'durable-config', note: 'Revokes active session token' },
  { method: 'POST/DELETE', path: '/api/auth/users', permission: 'rbac:manage', mode: 'durable-config', note: 'Local scrypt user management (guards last SuperAdmin)' },
  { method: 'POST/DELETE', path: '/api/auth/tokens', permission: 'rbac:manage', mode: 'durable-config', note: 'Scoped API tokens stored as SHA-256 digests' },
  { method: 'GET', path: '/api/audit', permission: 'cluster:read', mode: 'durable-config', note: 'SHA-256 hash-chained append-only audit stream' },
  { method: 'GET', path: '/api/audit/verify', permission: 'cluster:read', mode: 'live-host', note: 'Cryptographically verifies entire audit chain' },
  { method: 'GET', path: '/api/host/discovery', permission: 'cluster:read', mode: 'live-host', note: 'Real /proc, /sys, statfs & 26 subsystem probes' },
  { method: 'GET', path: '/api/cluster/overview', permission: 'cluster:read', mode: 'live-host', note: 'Combined host telemetry + durable config records' },
  { method: 'GET', path: '/api/telemetry', permission: 'cluster:read', mode: 'live-host', note: '5s /proc/stat, /proc/meminfo, /proc/net/dev deltas' },
  { method: 'GET', path: '/api/windows/profiles', permission: 'cluster:read', mode: 'reference-catalog', note: 'Profiles A-L & VirtIO-win 0.1.302 metadata (no live benchmarks)' },
  { method: 'GET', path: '/api/meta/capabilities', permission: 'cluster:read', mode: 'live-host', note: 'This endpoint capability & honest-mode inventory' },
  { method: 'GET/POST/PUT/DELETE', path: '/api/storages', permission: 'storage:manage', mode: 'durable-config', note: 'Metadata-only definitions (verified: false until real probe)' },
  { method: 'GET/POST/DELETE', path: '/api/storages/:id/rbd-images', permission: 'cluster:read / storage:manage', mode: 'unavailable-503', note: 'Dev harness 503 (live CRUD in Go sparkved)' },
  { method: 'GET/POST/DELETE', path: '/api/images', permission: 'storage:manage', mode: 'durable-config', note: 'ISO / base-image metadata registry (checksum unverified until upload)' },
  { method: 'GET/POST/PUT/DELETE', path: '/api/cloudinit-templates', permission: 'storage:manage', mode: 'durable-config', note: 'Persisted Cloud-Init YAML profiles' },
  { method: 'GET', path: '/api/networks/interfaces-config', permission: 'cluster:read', mode: 'durable-config', note: 'Generates Debian /etc/network/interfaces preview (appliedToHost: false)' },
  { method: 'GET/POST/PUT/DELETE', path: '/api/networks', permission: 'network:manage', mode: 'durable-config', note: 'Persisted bridge/bond/VLAN definitions (not applied to host)' },
  { method: 'GET/POST/PUT/DELETE', path: '/api/ip-pools', permission: 'network:manage', mode: 'durable-config', note: 'IPAM CRUD, /stats, /assign (capacity 409) & /release' },
  { method: 'GET/POST/DELETE', path: '/api/backups', permission: 'backup:manage', mode: 'durable-config', note: 'Backup schedule definitions & archive record cleanup' },
  { method: 'POST', path: '/api/backups/:id/run, archives/:id/restore', permission: 'backup:manage', mode: 'unavailable-503', note: 'Requires QEMU dirty-bitmap & storage backend' },
  { method: 'POST', path: '/api/backups/swtpm/package', permission: 'backup:manage', mode: 'unavailable-503', note: 'Dev harness 503 (deterministic swtpm vTPM 2.0 NVRAM archive in Go sparkved)' },
  { method: 'POST', path: '/api/cluster/locks/force-unlock', permission: 'cluster:manage', mode: 'unavailable-503', note: 'Dev harness 503 (audited VM lock force-unlock in Go sparkved)' },
  { method: 'GET/POST/PUT/DELETE', path: '/api/instances*', permission: 'vm:*', mode: 'unavailable-503', note: 'Requires KVM + QEMU + libvirt runtime' },
  { method: 'GET', path: '/api/instances/:id/console/virt-viewer', permission: 'vm:operate', mode: 'unavailable-503', note: 'SPICE/VNC .vv virt-viewer descriptor (503 CONSOLE_UNAVAILABLE when host target unset)' },
  { method: 'POST', path: '/api/nodes/:id/maintenance', permission: 'cluster:manage', mode: 'unavailable-503', note: 'Dev harness 503 (quorum-guarded live toggle in Go sparkved)' },
  { method: 'GET/POST/DELETE', path: '/api/orchestrators/:kind', permission: 'cluster:manage', mode: 'durable-config', note: 'Docker, Podman, Vagrant, Kubernetes cluster plan definitions (metadataOnly: true)' },
  { method: 'POST', path: '/api/orchestrators/:kind/:id/action', permission: 'cluster:manage', mode: 'unavailable-503', note: 'Build/deploy/restart/token actions require real runtime + hypervisor' },
  { method: 'GET/POST/DELETE', path: '/api/ceph/plans', permission: 'storage:manage', mode: 'durable-config', note: 'Desired Ceph bootstrap & node plan definitions (metadataOnly: true)' },
  { method: 'GET/POST', path: '/api/ceph/status, /api/ceph/actions', permission: 'cluster:read / storage:manage', mode: 'unavailable-503', note: 'Dev harness 503 (live status, refresh & scrub-pool in Go sparkved)' },
  { method: 'GET/POST/PUT/DELETE', path: '/api/firewall/rules', permission: 'network:manage', mode: 'durable-config', note: 'Validated firewall rules & nftables preview (appliedToHost: false)' },
  { method: 'GET', path: '/api/firewall/nftables-config', permission: 'cluster:read', mode: 'durable-config', note: 'Renders Debian /etc/nftables.conf preview (appliedToHost: false)' },
  { method: 'GET/POST/PUT/DELETE', path: '/api/snapshots/policies', permission: 'backup:manage', mode: 'durable-config', note: 'Snapshot schedule policy metadata' },
  { method: 'POST', path: '/api/snapshots/run', permission: 'backup:manage', mode: 'unavailable-503', note: 'Requires KVM/QEMU/Ceph-RBD snapshot backend' },
  { method: 'GET/POST/PUT/DELETE', path: '/api/integrations/:provider', permission: 'cluster:manage', mode: 'durable-config', note: 'VMware/Proxmox connection metadata (no plaintext passwords)' },
  { method: 'POST', path: '/api/integrations/:provider/:id/test', permission: 'cluster:manage', mode: 'unavailable-503', note: 'SSRF-guarded connectivity check; live API requires govc/PVE backend' },
  { method: 'POST', path: '/api/integrations/proxmox/vma/scan', permission: 'cluster:read', mode: 'live-host', note: 'Path-confined directory scan inside SPARKVE_VMA_BACKUP_DIR' },
  { method: 'POST', path: '/api/integrations/proxmox/vma/import', permission: 'vm:create', mode: 'unavailable-503', note: 'Requires vma, zstd, and KVM/QEMU hypervisor runtime' },
  { method: 'GET/POST/DELETE', path: '/api/migrations', permission: 'vm:migrate', mode: 'durable-config', note: 'Migration/import plan queue (execution returns 503 without hypervisor)' },
  { method: 'GET', path: '/api/system/updates', permission: 'cluster:read', mode: 'live-host', note: 'Reports apt-get/dpkg availability without executing package mutations' },
  { method: 'GET/POST', path: '/api/terminal/status, /api/terminal/run-diagnostic', permission: 'cluster:read', mode: 'live-host', note: 'Safe allowlisted read-only host diagnostics (no shell exec / PTY)' },
];

function envAdminPassword(): string {
  return process.env.SPARKVE_ADMIN_PASSWORD?.trim() ?? '';
}

function getClientKey(req: Request): string {
  const ip = req.ip || req.socket.remoteAddress || 'unknown';
  return ip;
}

function pruneEnvSessions(nowMs = Date.now()): void {
  for (const [k, v] of envSessions.entries()) {
    if (v.expiresAtMs <= nowMs) envSessions.delete(k);
  }
  while (envSessions.size >= MAX_ENV_SESSIONS) {
    const oldestKey = envSessions.keys().next().value;
    if (oldestKey === undefined) break;
    envSessions.delete(oldestKey);
  }
}

function resolvePrincipal(req: Request): { user: AuthUser; tokenHash: string } | null {
  const rawToken = extractBearerToken(req.header('authorization'));
  if (!rawToken) return null;
  const tokenHash = hashToken(rawToken);
  const nowMs = Date.now();
  pruneEnvSessions(nowMs);

  // 1. Check env bootstrap sessions
  const envSess = envSessions.get(tokenHash);
  if (envSess && envSess.expiresAtMs > nowMs) {
    return { user: envSess.user, tokenHash };
  }

  // 2. Check durable user sessions
  const sess = store.state.sessions.find((s) => s.tokenHash === tokenHash);
  if (sess && Date.parse(sess.expiresAt) > nowMs) {
    const user = store.state.users.find((u) => u.id === sess.userId && u.status === 'active');
    if (user) {
      return {
        user: {
          id: user.id,
          name: user.name,
          email: user.email,
          role: user.role,
          realm: user.realm,
        },
        tokenHash,
      };
    }
  }

  // 3. Check scoped API tokens
  const apiTok = store.state.apiTokens.find(
    (t) => t.tokenHash === tokenHash && !t.revoked && (!t.expiresAt || Date.parse(t.expiresAt) > nowMs),
  );
  if (apiTok) {
    const lastMs = apiTok.lastUsedAt ? Date.parse(apiTok.lastUsedAt) : 0;
    if (!Number.isFinite(lastMs) || nowMs - lastMs > 60_000) {
      apiTok.lastUsedAt = new Date(nowMs).toISOString();
      store.persist();
    }
    return {
      user: {
        id: `tok:${apiTok.id}`,
        name: `API Token: ${apiTok.name}`,
        email: apiTok.createdBy,
        role: apiTok.role,
        realm: 'sparkve-local',
      },
      tokenHash,
    };
  }

  return null;
}

function requireAuth(req: AuthenticatedRequest, res: Response, next: NextFunction) {
  const resolved = resolvePrincipal(req);
  if (!resolved) {
    res.status(401).json({
      error: 'Authentication required. Provide a valid Authorization: Bearer token.',
    });
    return;
  }
  req.authUser = resolved.user;
  req.authTokenHash = resolved.tokenHash;
  next();
}

function requirePermission(action: RBACAction) {
  return (req: AuthenticatedRequest, res: Response, next: NextFunction) => {
    const user = req.authUser;
    if (!user) {
      res.status(401).json({ error: 'Authentication required.' });
      return;
    }
    if (!hasPermission(user.role, action)) {
      const host = hostCollector.discoverHost().hostname;
      store.appendAudit(
        user.email,
        user.role,
        action,
        String(req.params.id ?? req.path),
        host,
        'denied',
        `Role ${user.role} lacks ${action} permission`,
      );
      res.status(403).json({
        error: `Access denied: role '${user.role}' does not have '${action}' permission.`,
      });
      return;
    }
    next();
  };
}

function buildClusterOverview(): ClusterOverview {
  const discovery = hostCollector.discoverHost();
  const localNode = hostCollector.buildLocalNodeSnapshot(discovery);
  const qemuSub = discovery.subsystems.find((s) => s.id === 'qemu');

  return {
    clusterName: discovery.hostname || 'standalone-local',
    datacenter: discovery.hostname,
    dataSource: 'live-host',
    hypervisorAvailable: discovery.hypervisorAvailable,
    quorumHealthy: null,
    quorumVotes: 1,
    quorumTotal: 1,
    kernelVersion: discovery.kernel,
    qemuVersion: qemuSub?.available ? 'installed (unprobed)' : null,
    debianBase: discovery.osName,
    host: discovery,
    nodes: [localNode],
    instances: [],
    storages: store.state.storages,
    rbdImages: [],
    images: store.state.images,
    cloudInitTemplates: store.state.cloudInitTemplates,
    networks: store.state.networks,
    ipPools: store.state.ipPools,
    backupJobs: store.state.backupJobs,
    backupArchives: store.state.backupArchives,
    haRules: [],
    migrations: [],
    migrationPlans: store.state.migrationPlans,
    orchestrators: store.state.orchestrators,
    cephPlans: store.state.cephPlans,
    firewallRules: store.state.firewallRules,
    snapshotPolicies: store.state.snapshotPolicies,
    integrations: store.state.integrations,
    users: store.publicUsers(),
    apiTokens: store.publicApiTokens(),
    auditLog: store.state.auditLog,
    telemetry: hostCollector.getTelemetryHistory(),
  };
}

function unavailableHypervisorResponse(req: AuthenticatedRequest, res: Response, action: string, resource: string) {
  const discovery = hostCollector.discoverHost();
  const missing = discovery.subsystems
    .filter((s) => ['kvm', 'qemu', 'libvirt'].includes(s.id) && !s.available)
    .map((s) => `${s.id}: ${s.reason}`);
  const detail = missing.length > 0
    ? `Hypervisor runtime unavailable (${missing.join('; ')})`
    : 'Hypervisor execution driver not connected on this host';

  if (req.authUser) {
    store.appendAudit(req.authUser.email, req.authUser.role, action, resource, discovery.hostname, 'warning', detail);
  }
  res.status(503).json({
    error: detail,
    code: 'HYPERVISOR_UNAVAILABLE',
    subsystems: discovery.subsystems.filter((s) => s.category === 'hypervisor'),
  });
}

function paramId(req: Request, key = 'id'): string {
  const val = req.params[key];
  return Array.isArray(val) ? String(val[0] ?? '') : String(val ?? '');
}

export function createApp(options?: { stateDir?: string; hmacKey?: string }): express.Express {
  if (options?.stateDir !== undefined || options?.hmacKey !== undefined) {
    store = new DurableStore(options.stateDir, options.hmacKey);
    envSessions.clear();
    loginLimiter = new LoginRateLimiter(12, 60_000, 10_000);
    captchaFailLimiter = new LoginRateLimiter(CAPTCHA_MAX_FAILURES, CAPTCHA_LOCKOUT_MS, CAPTCHA_MAX_TRACKED_KEYS);
    captchaStore = new CaptchaStore();
    setupInFlight = false;
    pendingCreateEmails.clear();
  }
  const app = express();
  app.disable('x-powered-by');
  const trustProxyRaw = process.env.SPARKVE_TRUST_PROXY?.trim();
  if (trustProxyRaw === 'true') {
    app.set('trust proxy', 1);
  } else if (trustProxyRaw && /^\d+$/.test(trustProxyRaw)) {
    app.set('trust proxy', Number(trustProxyRaw));
  } else {
    app.set('trust proxy', false);
  }
  const tlsEnabled = process.env.SPARKVE_TLS_ENABLED?.trim().toLowerCase() === 'true';
  app.use(express.json({ limit: '256kb' }));

  app.use((_req, res, next) => {
    res.setHeader('X-Content-Type-Options', 'nosniff');
    res.setHeader('X-Frame-Options', 'DENY');
    res.setHeader('Referrer-Policy', 'strict-origin-when-cross-origin');
    res.setHeader('Permissions-Policy', 'camera=(), microphone=(), geolocation=()');
    res.setHeader(
      'Content-Security-Policy',
      "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; script-src 'self'; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'",
    );
    if (tlsEnabled) {
      res.setHeader('Strict-Transport-Security', 'max-age=31536000; includeSubDomains');
    }
    next();
  });

  const authRouteLimiter = rateLimit({
    windowMs: 60_000,
    limit: 30,
    standardHeaders: 'draft-8',
    legacyHeaders: false,
    message: { error: 'Too many authentication requests. Please retry shortly.' },
  });
  const captchaRouteLimiter = rateLimit({
    windowMs: 60_000,
    limit: 120,
    standardHeaders: 'draft-8',
    legacyHeaders: false,
    message: { error: 'Too many CAPTCHA refreshes. Please wait a moment and retry.' },
  });
  const apiLimiter = rateLimit({
    windowMs: 60_000,
    limit: 300,
    standardHeaders: 'draft-8',
    legacyHeaders: false,
    message: { error: 'Too many API requests. Please retry shortly.' },
  });

  app.use('/api', apiLimiter, (_req, res, next) => {
    res.setHeader('Cache-Control', 'no-store');
    next();
  });

  // Public health endpoint — reports real host capabilities, never fakes hypervisor health
  app.get('/api/health', (_req, res) => {
    const discovery = hostCollector.discoverHost();
    res.json({
      service: 'sparkve-control-plane',
      version: SPARKVE_VERSION,
      engine: 'TypeScript Control Plane (live /proc collector) + Go Daemon Spec (backend-go/)',
      os: discovery.osName,
      kernel: discovery.kernel,
      arch: discovery.arch,
      hypervisorAvailable: discovery.hypervisorAvailable,
      stateStoreIntegrity: store.integrityError ? 'error' : 'ok',
      status: discovery.hypervisorAvailable ? 'healthy' : 'degraded',
      checkedAt: discovery.sampledAt,
    });
  });

  // Auth status (public metadata only — never exposes users or secrets)
  app.get('/api/auth/status', (req: AuthenticatedRequest, res) => {
    const envConfigured = envAdminPassword().length > 0;
    const needsSetup = !envConfigured && store.state.users.length === 0;
    const resolved = resolvePrincipal(req);
    res.json({
      needsSetup,
      envPasswordConfigured: envConfigured,
      authenticated: Boolean(resolved),
      user: resolved?.user ?? null,
    });
  });

  app.get('/api/auth/captcha', captchaRouteLimiter, (_req, res) => {
    res.setHeader('Cache-Control', 'no-store');
    res.json(captchaStore.generate());
  });

  // One-time first-run admin claim (permanently locked once any user exists or env passcode is configured)
  app.post('/api/auth/setup', authRouteLimiter, async (req, res) => {
    const setupKey = `setup:${getClientKey(req)}`;
    const limit = loginLimiter.check(setupKey);
    if (!limit.allowed) {
      res.setHeader('Retry-After', String(limit.retryAfterSec));
      res.status(429).json({
        error: `Too many attempts. Retry in ${limit.retryAfterSec}s.`,
        retryAfterSeconds: limit.retryAfterSec,
      });
      return;
    }
    // Fail-closed: NEVER re-open first-run SuperAdmin claim when state.json failed integrity verification
    if (store.integrityError !== null) {
      res.status(503).json({
        error: 'State store integrity check failed; initial setup is locked until an operator inspects/restores state.json.',
        code: 'STATE_STORE_LOCKED',
      });
      return;
    }
    if (envAdminPassword().length > 0) {
      loginLimiter.recordFailure(setupKey);
      res.status(409).json({ error: 'SPARKVE_ADMIN_PASSWORD is configured in environment; use Sign In instead.' });
      return;
    }
    if (setupInFlight || store.state.users.length > 0) {
      loginLimiter.recordFailure(setupKey);
      res.status(409).json({ error: 'Initial administrator account has already been claimed.' });
      return;
    }
    const parsed = setupSchema.safeParse(req.body);
    if (!parsed.success) {
      loginLimiter.recordFailure(setupKey);
      res.status(400).json({ error: 'Provide name, valid email, and a password of at least 10 characters.' });
      return;
    }
    const pwErr = validatePasswordStrength(parsed.data.password);
    if (pwErr) {
      loginLimiter.recordFailure(setupKey);
      res.status(400).json({ error: pwErr });
      return;
    }
    setupInFlight = true;
    try {
      const { saltHex, hashHex } = await hashPassword(parsed.data.password);
      if (store.state.users.length > 0) {
        res.status(409).json({ error: 'Initial administrator account has already been claimed.' });
        return;
      }
      const nowIso = new Date().toISOString();
      const userId = `usr-${randomUUID().slice(0, 8)}`;
      store.state.users.push({
        id: userId,
        name: parsed.data.name,
        email: parsed.data.email.toLowerCase(),
        role: 'SuperAdmin',
        realm: 'sparkve-local',
        mfaEnabled: false,
        lastActive: nowIso,
        status: 'active',
        passwordSaltHex: saltHex,
        passwordHashHex: hashHex,
      });
      const sessionTok = generateOpaqueToken('svs');
      const expiresAt = new Date(Date.now() + SESSION_TTL_MS).toISOString();
      store.state.sessions.push({
        id: `ses-${randomUUID().slice(0, 8)}`,
        tokenHash: sessionTok.hash,
        userId,
        createdAt: nowIso,
        expiresAt,
      });
      const host = hostCollector.discoverHost().hostname;
      store.appendAudit(parsed.data.email.toLowerCase(), 'SuperAdmin', 'auth:setup', userId, host, 'success', 'Claimed initial SuperAdmin account');
      res.status(201).json({
        token: sessionTok.raw,
        expiresAt,
        user: {
          id: userId,
          name: parsed.data.name,
          email: parsed.data.email.toLowerCase(),
          role: 'SuperAdmin' as Role,
          realm: 'sparkve-local',
        },
      });
    } finally {
      setupInFlight = false;
    }
  });

  app.post('/api/auth/login', authRouteLimiter, async (req, res) => {
    const captchaKey = `captcha:${getClientKey(req)}`;
    const capLimit = captchaFailLimiter.check(captchaKey);
    if (!capLimit.allowed) {
      res.setHeader('Retry-After', String(capLimit.retryAfterSec));
      res.status(429).type('application/problem+json').json({
        type: 'urn:sparkve:problem:captcha-locked',
        title: 'Too Many Requests',
        status: 429,
        detail: 'Locked for 15 minutes after 10 invalid CAPTCHA attempts.',
        error: 'Locked for 15 minutes after 10 invalid CAPTCHA attempts.',
        instance: '/api/auth/login',
        code: 'CAPTCHA_LOCKED',
        retryAfterSeconds: capLimit.retryAfterSec,
      });
      return;
    }
    const clientKey = `login:${getClientKey(req)}`;
    const limit = loginLimiter.check(clientKey);
    if (!limit.allowed) {
      res.setHeader('Retry-After', String(limit.retryAfterSec));
      res.status(429).type('application/problem+json').json({
        type: 'urn:sparkve:problem:rate-limited',
        title: 'Too Many Requests',
        status: 429,
        detail: `Too many failed sign-in attempts. Retry in ${limit.retryAfterSec}s.`,
        error: `Too many failed sign-in attempts. Retry in ${limit.retryAfterSec}s.`,
        instance: '/api/auth/login',
        code: 'RATE_LIMITED',
        retryAfterSeconds: limit.retryAfterSec,
      });
      return;
    }
    const parsed = loginSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Valid email/username and password are required.' });
      return;
    }
    const emailLower = parsed.data.email.toLowerCase();
    const envPw = envAdminPassword();
    const nowIso = new Date().toISOString();
    const host = hostCollector.discoverHost().hostname;

    if (process.env.SPARKVE_CAPTCHA_REQUIRED?.trim() !== '0') {
      const capId = parsed.data.captchaId ?? '';
      const capAnswer = parsed.data.captchaAnswer ?? '';
      if (!captchaStore.verify(capId, capAnswer)) {
        const nowMs = Date.now();
        captchaFailLimiter.recordFailure(captchaKey, nowMs);
        const postCapLimit = captchaFailLimiter.check(captchaKey, nowMs);
        if (!postCapLimit.allowed) {
          const retryAfterSeconds = postCapLimit.retryAfterSec || CAPTCHA_LOCKOUT_RETRY_AFTER_SEC;
          res.setHeader('Retry-After', String(retryAfterSeconds));
          res.status(429).type('application/problem+json').json({
            type: 'urn:sparkve:problem:captcha-locked',
            title: 'Too Many Requests',
            status: 429,
            detail: 'Locked for 15 minutes after 10 invalid CAPTCHA attempts.',
            error: 'Locked for 15 minutes after 10 invalid CAPTCHA attempts.',
            instance: '/api/auth/login',
            code: 'CAPTCHA_LOCKED',
            retryAfterSeconds,
          });
          return;
        }
        const attemptsRemaining = captchaFailLimiter.remainingAttempts(captchaKey, nowMs);
        const detail = `Invalid or expired CAPTCHA challenge. ${attemptsRemaining} attempt(s) remaining before 15-minute lockout.`;
        res.status(400).type('application/problem+json').json({
          type: 'urn:sparkve:problem:invalid-captcha',
          title: 'Bad Request',
          status: 400,
          detail,
          error: detail,
          instance: '/api/auth/login',
          code: 'INVALID_CAPTCHA',
          attemptsRemaining,
        });
        return;
      }
      captchaFailLimiter.clear(captchaKey);
    }

    // 1. Check SPARKVE_ADMIN_PASSWORD env override first
    if (envPw && (emailLower === 'admin' || emailLower === 'admin@sparkve.local' || emailLower === 'superadmin') && safeCompareStrings(parsed.data.password, envPw)) {
      if (store.integrityError !== null) {
        res.status(503).json({ error: 'State store integrity check failed; sign-in is locked.', code: 'STATE_STORE_LOCKED' });
        return;
      }
      loginLimiter.clear(clientKey);
      const tok = generateOpaqueToken('svs');
      const expiresAtMs = Date.now() + SESSION_TTL_MS;
      const user: AuthUser = {
        id: 'env-superadmin',
        name: 'Environment SuperAdmin',
        email: 'admin@sparkve.local',
        role: 'SuperAdmin',
        realm: 'env-bootstrap',
      };
      pruneEnvSessions();
      envSessions.set(tok.hash, { user, expiresAtMs });
      store.appendAudit(user.email, user.role, 'auth:login', user.id, host, 'success', 'Authenticated via environment admin credential');
      res.json({ token: tok.raw, expiresAt: new Date(expiresAtMs).toISOString(), user });
      return;
    }

    // 2. Check durable local user records (scrypt + timingSafeEqual; equalize timing when absent)
    if (store.integrityError !== null) {
      res.status(503).json({
        error: 'State store integrity check failed; sign-in is locked.',
        code: 'STATE_STORE_LOCKED',
      });
      return;
    }
    const user = store.state.users.find((u) => u.email.toLowerCase() === emailLower && u.status === 'active');
    let ok = false;
    if (user) {
      ok = await verifyPassword(parsed.data.password, user.passwordSaltHex, user.passwordHashHex);
    } else {
      const dummy = await dummyPasswordHashPromise;
      await verifyPassword(parsed.data.password, dummy.saltHex, dummy.hashHex);
    }
    if (!user || !ok) {
      loginLimiter.recordFailure(clientKey);
      store.appendAudit(emailLower, 'Auditor', 'auth:login', 'session', host, 'denied', 'Invalid credentials');
      res.status(401).json({ error: 'Invalid credentials.' });
      return;
    }

    loginLimiter.clear(clientKey);
    user.lastActive = nowIso;
    const tok = generateOpaqueToken('svs');
    const expiresAt = new Date(Date.now() + SESSION_TTL_MS).toISOString();
    store.state.sessions.push({
      id: `ses-${randomUUID().slice(0, 8)}`,
      tokenHash: tok.hash,
      userId: user.id,
      createdAt: nowIso,
      expiresAt,
    });
    store.appendAudit(user.email, user.role, 'auth:login', user.id, host, 'success', 'Authenticated via local scrypt session');
    res.json({
      token: tok.raw,
      expiresAt,
      user: {
        id: user.id,
        name: user.name,
        email: user.email,
        role: user.role,
        realm: user.realm,
      },
    });
  });

  // Everything below requires valid server-side Bearer authentication (X-SparkVE-Role is NEVER trusted)
  app.use('/api', requireAuth);

  app.get('/api/auth/me', (req: AuthenticatedRequest, res) => {
    res.json({ user: req.authUser });
  });

  app.post('/api/auth/logout', (req: AuthenticatedRequest, res) => {
    if (req.authTokenHash) {
      envSessions.delete(req.authTokenHash);
      store.state.sessions = store.state.sessions.filter((s) => s.tokenHash !== req.authTokenHash);
      store.persist();
    }
    res.json({ ok: true });
  });

  app.post('/api/auth/users', requirePermission('rbac:manage'), async (req: AuthenticatedRequest, res) => {
    const parsed = createUserSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Valid name, email, role, and password (min 10 chars) are required.' });
      return;
    }
    const pwErr = validatePasswordStrength(parsed.data.password);
    if (pwErr) {
      res.status(400).json({ error: pwErr });
      return;
    }
    const emailLower = parsed.data.email.toLowerCase();
    if (pendingCreateEmails.has(emailLower) || store.state.users.some((u) => u.email.toLowerCase() === emailLower)) {
      res.status(409).json({ error: 'An account with this email already exists.' });
      return;
    }
    pendingCreateEmails.add(emailLower);
    let id = '';
    try {
      const { saltHex, hashHex } = await hashPassword(parsed.data.password);
      if (store.state.users.some((u) => u.email.toLowerCase() === emailLower)) {
        res.status(409).json({ error: 'An account with this email already exists.' });
        return;
      }
      id = `usr-${randomUUID().slice(0, 8)}`;
      store.state.users.push({
        id,
        name: parsed.data.name,
        email: emailLower,
        role: parsed.data.role,
        realm: 'sparkve-local',
        mfaEnabled: false,
        lastActive: null,
        status: 'active',
        passwordSaltHex: saltHex,
        passwordHashHex: hashHex,
      });
    } finally {
      pendingCreateEmails.delete(emailLower);
    }
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'rbac:user-create', emailLower, host, 'success', `Created ${parsed.data.role} user`);
    res.status(201).json({ users: store.publicUsers(), overview: buildClusterOverview() });
  });

  app.delete('/api/auth/users/:id', requirePermission('rbac:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.users.findIndex((u) => u.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'User account not found.' });
      return;
    }
    const target = store.state.users[idx];
    if (target.id === req.authUser!.id) {
      res.status(409).json({ error: 'Cannot delete the currently authenticated account.' });
      return;
    }
    if (target.role === 'SuperAdmin') {
      const remainingAdmins = store.state.users.filter((u) => u.role === 'SuperAdmin' && u.status === 'active' && u.id !== target.id);
      if (remainingAdmins.length === 0 && envAdminPassword().length === 0) {
        res.status(409).json({ error: 'Cannot delete the last active SuperAdmin account.' });
        return;
      }
    }
    store.state.users.splice(idx, 1);
    store.state.sessions = store.state.sessions.filter((s) => s.userId !== target.id);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'rbac:user-delete', target.email, host, 'success', `Deleted ${target.role} user and revoked active sessions`);
    res.json({ deletedId: target.id, users: store.publicUsers(), overview: buildClusterOverview() });
  });

  app.post('/api/auth/tokens', requirePermission('rbac:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = createTokenSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid API token configuration.' });
      return;
    }
    const generated = generateOpaqueToken('svk');
    const id = `tok-${randomUUID().slice(0, 8)}`;
    const nowIso = new Date().toISOString();
    const expiresAt = new Date(Date.now() + parsed.data.expiresInDays * 86_400_000).toISOString();
    store.state.apiTokens.unshift({
      id,
      name: parsed.data.name,
      prefix: generated.displayPrefix,
      role: parsed.data.role,
      createdBy: req.authUser!.email,
      createdAt: nowIso,
      lastUsedAt: null,
      expiresAt,
      revoked: false,
      tokenHash: generated.hash,
    });
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'rbac:token-create', id, host, 'success', `Issued scoped ${parsed.data.role} API token (${id})`);
    res.status(201).json({
      token: generated.raw,
      prefix: generated.displayPrefix,
      expiresAt,
      overview: buildClusterOverview(),
    });
  });

  app.delete('/api/auth/tokens/:id', requirePermission('rbac:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const tok = store.state.apiTokens.find((t) => t.id === id);
    if (!tok) {
      res.status(404).json({ error: 'API token not found.' });
      return;
    }
    if (tok.revoked) {
      res.status(409).json({ error: 'API token is already revoked.' });
      return;
    }
    tok.revoked = true;
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'rbac:token-revoke', id, host, 'success', `Revoked API token ${id}`);
    res.json({ revokedId: tok.id, overview: buildClusterOverview() });
  });

  app.get('/api/audit', requirePermission('cluster:read'), (_req, res) => {
    res.json({ entries: store.state.auditLog, integrity: store.verifyAudit() });
  });

  app.get('/api/audit/verify', requirePermission('cluster:read'), (_req, res) => {
    res.json(store.verifyAudit());
  });

  app.get('/api/meta/capabilities', requirePermission('cluster:read'), (_req, res) => {
    const discovery = hostCollector.discoverHost();
    res.json({
      version: SPARKVE_VERSION,
      hypervisorAvailable: discovery.hypervisorAvailable,
      endpoints: ENDPOINT_CAPABILITIES,
    });
  });

  app.get('/api/host/discovery', requirePermission('cluster:read'), (_req, res) => {
    res.json(hostCollector.discoverHost());
  });

  app.get('/api/cluster/overview', requirePermission('cluster:read'), (_req, res) => {
    res.json(buildClusterOverview());
  });

  app.post('/api/cluster/locks/force-unlock', requirePermission('cluster:manage'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'cluster:lock-force-unlock', String(req.body?.vmId ?? 'lock'));
  });

  app.get('/api/telemetry', requirePermission('cluster:read'), (_req, res) => {
    const discovery = hostCollector.discoverHost();
    const localNode = hostCollector.buildLocalNodeSnapshot(discovery);
    res.json({
      dataSource: 'live-host',
      telemetry: hostCollector.getTelemetryHistory(),
      nodes: [localNode],
      host: discovery,
    });
  });

  app.get('/api/windows/profiles', requirePermission('cluster:read'), (_req, res) => {
    res.json({
      classification: 'reference-configuration-catalog',
      benchmarksVerified: false,
      virtioSource: VIRTIO_WIN_CATALOG_SOURCE,
      virtioCatalogVersion: VIRTIO_WIN_CATALOG_VERSION,
      profiles: WINDOWS_HARDWARE_PROFILES,
      compatibilityMatrix: WINDOWS_COMPATIBILITY_MATRIX,
      driverFamilies: VIRTIO_DRIVER_FAMILIES,
    });
  });

  // Hypervisor execution routes — FAIL CLOSED with explicit 503 when KVM/QEMU/libvirt unavailable
  app.get('/api/instances', requirePermission('vm:read'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:list', 'instances');
  });

  app.get('/api/instances/:id', requirePermission('vm:read'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:read', paramId(req));
  });

  app.post('/api/instances', requirePermission('vm:create'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:create', String(req.body?.name ?? 'new-vm'));
  });

  app.post('/api/instances/cloudinit', requirePermission('vm:create'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:create-cloudinit', String(req.body?.name ?? 'new-vm'));
  });

  app.put('/api/instances/:id', requirePermission('vm:operate'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:update', paramId(req));
  });

  app.post('/api/instances/:id/action', requirePermission('vm:operate'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:action', paramId(req));
  });

  app.post('/api/instances/:id/migrate', requirePermission('vm:migrate'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:migrate', paramId(req));
  });

  app.post('/api/instances/:id/migrate-rbd', requirePermission('vm:migrate'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:migrate-rbd', paramId(req));
  });

  app.post('/api/instances/:id/snapshots/:snapId/rollback', requirePermission('vm:operate'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:snapshot-rollback', paramId(req));
  });

  app.get('/api/instances/:id/console/virt-viewer', requirePermission('vm:operate'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req).trim();
    if (!/^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$/.test(id) || id.includes('..')) {
      res.status(400).json({
        error: 'Invalid VM identifier for virt-viewer descriptor.',
        code: 'INVALID_VM_ID',
      });
      return;
    }
    const rawKind = String(req.query.kind ?? 'spice').trim().toLowerCase();
    if (rawKind !== 'vnc' && rawKind !== 'spice') {
      res.status(400).json({
        error: 'Console kind must be "vnc" or "spice".',
        code: 'INVALID_CONSOLE_KIND',
      });
      return;
    }
    const discovery = hostCollector.discoverHost();
    const requiredEnv =
      rawKind === 'vnc'
        ? ['SPARKVE_VNC_HOST', 'SPARKVE_VNC_PORT']
        : ['SPARKVE_SPICE_HOST', 'SPARKVE_SPICE_PORT'];
    const detail = `${rawKind.toUpperCase()} virt-viewer (.vv) descriptor unavailable: configure ${requiredEnv.join(' / ')} on sparkved attached to KVM/libvirt.`;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'vm:console-virt-viewer', id, discovery.hostname, 'warning', detail);
    res.status(503).json({
      error: detail,
      code: 'CONSOLE_UNAVAILABLE',
      kind: rawKind,
      requiredEnv,
    });
  });

  app.delete('/api/instances/:id', requirePermission('vm:delete'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'vm:delete', paramId(req));
  });

  app.post('/api/nodes/:id/maintenance', requirePermission('cluster:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const discovery = hostCollector.discoverHost();
    const detail = 'Multi-node cluster maintenance/evacuation requires Corosync quorum and connected hypervisor nodes.';
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'cluster:maintenance', id, discovery.hostname, 'warning', detail);
    res.status(503).json({ error: detail, code: 'CLUSTER_UNAVAILABLE' });
  });

  // Storage configuration definitions (persisted durably, honestly marked unverified until real backend probes succeed)
  app.get('/api/storages', requirePermission('cluster:read'), (_req, res) => {
    res.json({ metadataOnly: true, appliedToHost: false, storages: store.state.storages });
  });

  app.post('/api/storages', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = storageSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid storage pool definition or disallowed path traversal.' });
      return;
    }
    if (store.state.storages.some((s) => s.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: 'A storage pool with this name already exists.' });
      return;
    }
    const pool = {
      id: `str-${randomUUID().slice(0, 6)}`,
      ...parsed.data,
      enabled: true,
      verified: false,
      verificationNote: `Backend ${parsed.data.type} not probed on host — definition persisted only`,
      usedGb: 0,
      iops: null,
      latencyMs: null,
    };
    store.state.storages.push(pool);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'storage:create', pool.name, host, 'success', `Saved unverified ${pool.type} definition`);
    res.status(201).json({ metadataOnly: true, appliedToHost: false, pool, overview: buildClusterOverview() });
  });

  app.put('/api/storages/:id', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const pool = store.state.storages.find((s) => s.id === id);
    if (!pool) {
      res.status(404).json({ error: 'Storage pool not found.' });
      return;
    }
    const parsed = storageSchema.partial().safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid storage pool update.' });
      return;
    }
    if (
      parsed.data.name &&
      store.state.storages.some((s) => s.id !== id && s.name.toLowerCase() === parsed.data.name!.toLowerCase())
    ) {
      res.status(409).json({ error: 'A storage pool with this name already exists.' });
      return;
    }
    Object.assign(pool, parsed.data, {
      verified: false,
      verificationNote: `Backend ${parsed.data.type ?? pool.type} not probed on host — definition updated only`,
    });
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'storage:update', pool.name, host, 'success', 'Updated storage pool definition');
    res.json({ metadataOnly: true, appliedToHost: false, pool, overview: buildClusterOverview() });
  });

  app.delete('/api/storages/:id', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.storages.findIndex((s) => s.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Storage pool not found.' });
      return;
    }
    const [removed] = store.state.storages.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'storage:delete', removed.name, host, 'success', `Removed storage definition ${removed.name}`);
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  app.get('/api/storages/:id/rbd-images', requirePermission('cluster:read'), (_req, res) => {
    res.status(503).json({
      error: 'Ceph RBD CLI/cluster is unavailable on this host. Real RBD image enumeration cannot run.',
      code: 'CEPH_UNAVAILABLE',
    });
  });

  app.post('/api/storages/:id/rbd-images', requirePermission('storage:manage'), (_req, res) => {
    res.status(503).json({
      error: 'Ceph RBD CLI/cluster is unavailable on this host. Real RBD image creation cannot run.',
      code: 'CEPH_UNAVAILABLE',
    });
  });

  app.delete('/api/storages/:id/rbd-images/:imageName', requirePermission('storage:manage'), (_req, res) => {
    res.status(503).json({ error: 'Ceph RBD CLI/cluster is unavailable on this host.', code: 'CEPH_UNAVAILABLE' });
  });

  // Images & Cloud-Init template metadata (persisted durably)
  app.get('/api/images', requirePermission('cluster:read'), (_req, res) => {
    res.json({ metadataOnly: true, images: store.state.images });
  });

  app.post('/api/images', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = imageSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid image metadata payload.' });
      return;
    }
    const safeFile = sanitizeImageFilename(parsed.data.filename);
    if (!safeFile) {
      res.status(400).json({ error: 'Image filename must be safe and end in .iso, .qcow2, .raw, or .img.' });
      return;
    }
    const image = {
      id: `img-${randomUUID().slice(0, 6)}`,
      ...parsed.data,
      filename: safeFile,
      checksumSha256: parsed.data.checksumSha256 ?? 'unverified-pending-upload',
      uploadedAt: new Date().toISOString(),
    };
    store.state.images.unshift(image);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'image:register', image.filename, host, 'success', `Registered ${image.kind} metadata`);
    res.status(201).json({ image, overview: buildClusterOverview() });
  });

  app.delete('/api/images/:id', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.images.findIndex((i) => i.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Image not found.' });
      return;
    }
    const [removed] = store.state.images.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'image:delete', removed.filename, host, 'success', 'Removed image metadata');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  app.get('/api/cloudinit-templates', requirePermission('cluster:read'), (_req, res) => {
    res.json({ metadataOnly: true, templates: store.state.cloudInitTemplates });
  });

  app.post('/api/cloudinit-templates', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = cloudInitTemplateSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid Cloud-Init template configuration.' });
      return;
    }
    if (store.state.cloudInitTemplates.some((t) => t.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: 'Cloud-Init profile name already exists.' });
      return;
    }
    const template = {
      id: `ci-${randomUUID().slice(0, 6)}`,
      ...parsed.data,
      updatedAt: new Date().toISOString(),
    };
    store.state.cloudInitTemplates.unshift(template);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'cloudinit:create', template.name, host, 'success', 'Saved Cloud-Init profile');
    res.status(201).json({ metadataOnly: true, template, overview: buildClusterOverview() });
  });

  app.put('/api/cloudinit-templates/:id', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const existing = store.state.cloudInitTemplates.find((t) => t.id === id);
    if (!existing) {
      res.status(404).json({ error: 'Cloud-Init profile not found.' });
      return;
    }
    const parsed = cloudInitTemplateSchema.partial().safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid Cloud-Init update.' });
      return;
    }
    if (
      parsed.data.name &&
      store.state.cloudInitTemplates.some((t) => t.id !== id && t.name.toLowerCase() === parsed.data.name!.toLowerCase())
    ) {
      res.status(409).json({ error: 'Cloud-Init profile name already exists.' });
      return;
    }
    Object.assign(existing, parsed.data, { updatedAt: new Date().toISOString() });
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'cloudinit:update', existing.name, host, 'success', 'Updated Cloud-Init profile');
    res.json({ metadataOnly: true, template: existing, overview: buildClusterOverview() });
  });

  app.delete('/api/cloudinit-templates/:id', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.cloudInitTemplates.findIndex((t) => t.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Cloud-Init profile not found.' });
      return;
    }
    const [removed] = store.state.cloudInitTemplates.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'cloudinit:delete', removed.name, host, 'success', 'Deleted Cloud-Init profile');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  // Network config definitions & Debian /etc/network/interfaces preview (never mutates host network automatically)
  app.get('/api/networks', requirePermission('cluster:read'), (_req, res) => {
    res.json({ metadataOnly: true, appliedToHost: false, networks: store.state.networks });
  });

  app.get('/api/networks/interfaces-config', requirePermission('cluster:read'), (_req, res) => {
    res.json({
      path: '/etc/network/interfaces',
      appliedToHost: false,
      content: generateInterfacesConfig(store.state.networks),
    });
  });

  app.post('/api/networks', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = networkSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid network bridge/bond/VLAN configuration.' });
      return;
    }
    if (store.state.networks.some((n) => n.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: 'A network interface definition with this name already exists.' });
      return;
    }
    const netDef = {
      id: `net-${randomUUID().slice(0, 6)}`,
      ...parsed.data,
      status: 'configured' as const,
      linkMbps: null,
      rxMbps: null,
      txMbps: null,
      persistent: true,
    };
    store.state.networks.push(netDef);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'network:create', netDef.name, host, 'success', 'Saved network config definition (not applied to host)');
    res.status(201).json({ metadataOnly: true, appliedToHost: false, network: netDef, overview: buildClusterOverview() });
  });

  app.put('/api/networks/:id', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const netDef = store.state.networks.find((n) => n.id === id);
    if (!netDef) {
      res.status(404).json({ error: 'Network interface not found.' });
      return;
    }
    const parsed = networkSchema.partial().safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid network update.' });
      return;
    }
    if (
      parsed.data.name &&
      store.state.networks.some((n) => n.id !== id && n.name.toLowerCase() === parsed.data.name!.toLowerCase())
    ) {
      res.status(409).json({ error: 'A network interface definition with this name already exists.' });
      return;
    }
    Object.assign(netDef, parsed.data);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'network:update', netDef.name, host, 'success', 'Updated network definition');
    res.json({ metadataOnly: true, appliedToHost: false, network: netDef, overview: buildClusterOverview() });
  });

  app.delete('/api/networks/:id', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.networks.findIndex((n) => n.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Network interface not found.' });
      return;
    }
    const [removed] = store.state.networks.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'network:delete', removed.name, host, 'success', 'Removed network definition');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  // IPAM Pools (durable real CRUD)
  app.get('/api/ip-pools', requirePermission('cluster:read'), (_req, res) => {
    res.json({ pools: store.state.ipPools.map((p) => ({ ...p, stats: calculateIPPoolStats(p) })) });
  });

  app.post('/api/ip-pools', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = ipPoolCreateSchema.safeParse(req.body);
    if (!parsed.success || !isValidIpPoolRange(parsed.data.network, parsed.data.gateway, parsed.data.startIp, parsed.data.endIp)) {
      res.status(400).json({ error: 'Invalid IP pool configuration (gateway, startIp, and endIp must sit within network CIDR with startIp <= endIp).' });
      return;
    }
    if (store.state.ipPools.some((p) => p.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: 'IP pool name already exists.' });
      return;
    }
    const pool = {
      id: `pool-${randomUUID().slice(0, 6)}`,
      ...parsed.data,
      assignedIps: Object.create(null) as Record<string, string>,
    };
    store.state.ipPools.push(pool);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'network:ipam-create', pool.name, host, 'success', `Created IPAM pool ${pool.network}`);
    res.status(201).json({ pool, overview: buildClusterOverview() });
  });

  app.put('/api/ip-pools/:id', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const pool = store.state.ipPools.find((p) => p.id === id);
    if (!pool) {
      res.status(404).json({ error: 'IP pool not found.' });
      return;
    }
    const parsed = ipPoolCreateSchema.partial().safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid IP pool update.' });
      return;
    }
    if (
      parsed.data.name &&
      store.state.ipPools.some((p) => p.id !== id && p.name.toLowerCase() === parsed.data.name!.toLowerCase())
    ) {
      res.status(409).json({ error: 'IP pool name already exists.' });
      return;
    }
    const merged = { ...pool, ...parsed.data };
    if (!isValidIpPoolRange(merged.network, merged.gateway, merged.startIp, merged.endIp)) {
      res.status(400).json({ error: 'Invalid IP pool network/gateway/range.' });
      return;
    }
    const assignedCount = Object.keys(pool.assignedIps).length;
    if (merged.totalIps < assignedCount) {
      res.status(409).json({ error: `Cannot shrink totalIps below currently assigned count (${assignedCount}).` });
      return;
    }
    Object.assign(pool, parsed.data);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'network:ipam-update', pool.name, host, 'success', 'Updated IPAM pool definition');
    res.json({ metadataOnly: true, pool, overview: buildClusterOverview() });
  });

  app.get('/api/ip-pools/:id/stats', requirePermission('cluster:read'), (req, res) => {
    const id = paramId(req);
    const pool = store.state.ipPools.find((p) => p.id === id);
    if (!pool) {
      res.status(404).json({ error: 'IP pool not found.' });
      return;
    }
    res.json(calculateIPPoolStats(pool));
  });

  app.delete('/api/ip-pools/:id', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.ipPools.findIndex((p) => p.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'IP pool not found.' });
      return;
    }
    const [removed] = store.state.ipPools.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'network:ipam-delete', removed.name, host, 'success', 'Removed IPAM pool');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  app.post('/api/ip-pools/:id/assign', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const pool = store.state.ipPools.find((p) => p.id === id);
    if (!pool) {
      res.status(404).json({ error: 'IP pool not found.' });
      return;
    }
    const parsed = ipPoolActionSchema.safeParse(req.body);
    if (!parsed.success || !parsed.data.vmName) {
      res.status(400).json({ error: 'Valid IPv4/IPv6 address and VM hostname are required.' });
      return;
    }
    const { ip, vmName } = parsed.data;
    if (BLOCKED_KEYS.has(ip)) {
      res.status(400).json({ error: 'Invalid IP key.' });
      return;
    }
    if (Object.prototype.hasOwnProperty.call(pool.assignedIps, ip)) {
      res.status(409).json({ error: `IP ${ip} is already assigned.` });
      return;
    }
    if (Object.keys(pool.assignedIps).length >= pool.totalIps) {
      res.status(409).json({ error: `IP pool ${pool.name} has reached its capacity (${pool.totalIps}).` });
      return;
    }
    if (!isIpInRange(ip, pool.startIp, pool.endIp)) {
      res.status(400).json({ error: `IP ${ip} is outside pool range (${pool.startIp}–${pool.endIp}).` });
      return;
    }
    Object.defineProperty(pool.assignedIps, ip, {
      value: vmName,
      writable: true,
      enumerable: true,
      configurable: true,
    });
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'network:ipam-assign', pool.name, host, 'success', `Assigned ${ip} to ${vmName}`);
    res.json({ pool, overview: buildClusterOverview() });
  });

  app.post('/api/ip-pools/:id/release', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const pool = store.state.ipPools.find((p) => p.id === id);
    if (!pool) {
      res.status(404).json({ error: 'IP pool not found.' });
      return;
    }
    const parsed = ipPoolActionSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Valid IPv4/IPv6 address is required.' });
      return;
    }
    const { ip } = parsed.data;
    if (Object.prototype.hasOwnProperty.call(pool.assignedIps, ip)) {
      delete pool.assignedIps[ip];
    }
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'network:ipam-release', pool.name, host, 'success', `Released ${ip}`);
    res.json({ pool, overview: buildClusterOverview() });
  });

  // Backup schedules persist durably; execution/restore honestly fail-closed with 503 when hypervisor unavailable
  app.get('/api/backups', requirePermission('cluster:read'), (_req, res) => {
    res.json({
      metadataOnly: true,
      executionAvailable: hostCollector.discoverHost().hypervisorAvailable,
      jobs: store.state.backupJobs,
      archives: store.state.backupArchives,
    });
  });

  app.post('/api/backups', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = backupJobSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid backup schedule configuration.' });
      return;
    }
    const job = {
      id: `bkp-${randomUUID().slice(0, 6)}`,
      ...parsed.data,
      lastRunAt: null,
      lastDurationS: null,
      lastSizeGb: null,
      status: 'scheduled' as const,
      dedupeRatio: null,
    };
    store.state.backupJobs.unshift(job);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'backup:create', job.name, host, 'success', `Saved ${job.mode} backup schedule (${job.schedule})`);
    res.status(201).json({ metadataOnly: true, job, overview: buildClusterOverview() });
  });

  app.post('/api/backups/:id/run', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'backup:run', paramId(req));
  });

  app.post('/api/backups/swtpm/package', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'backup:swtpm-package', String(req.body?.vmId ?? 'swtpm'));
  });

  app.delete('/api/backups/:id', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.backupJobs.findIndex((b) => b.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Backup schedule not found.' });
      return;
    }
    const [removed] = store.state.backupJobs.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'backup:delete', removed.name, host, 'success', `Removed backup schedule ${removed.name}`);
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  app.post('/api/backups/archives/:id/restore', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'backup:restore', paramId(req));
  });

  app.delete('/api/backups/archives/:id', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.backupArchives.findIndex((a) => a.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Backup archive not found.' });
      return;
    }
    const [removed] = store.state.backupArchives.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'backup:archive-delete', removed.vmName, host, 'success', `Removed backup archive record ${removed.id}`);
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  // =========================================================================
  // Orchestrators (Docker, Podman, Vagrant, Kubernetes) — durable plans + 503
  // =========================================================================
  const VALID_ORCHESTRATOR_KINDS = new Set<OrchestratorKind>(['docker', 'podman', 'vagrant', 'kubernetes']);
  const orchestratorPlanSchema = z.object({
    name: z.string().trim().min(2).max(49),
    mode: z.enum(['cluster', 'standalone']).default('cluster'),
    primaryCount: z.number().int().min(1).max(7).default(1),
    workerCount: z.number().int().min(0).max(64).default(2),
    primaryVcpus: z.number().int().min(1).max(64).default(2),
    primaryMemoryGb: z.number().int().min(1).max(512).default(4),
    primaryDiskGb: z.number().int().min(10).max(4096).default(40),
    workerVcpus: z.number().int().min(1).max(64).default(2),
    workerMemoryGb: z.number().int().min(1).max(512).default(4),
    workerDiskGb: z.number().int().min(10).max(4096).default(40),
    baseImage: z.string().trim().min(1).max(120).default('debian-13-cloud'),
    storagePool: z.string().trim().min(1).max(64).default('local-lvm'),
    networkBridge: z.string().trim().min(1).max(32).default('vmbr0'),
    consolePort: z.number().int().min(1).max(65535).nullable().default(null),
    loginUser: z.string().trim().regex(/^[a-z_][a-z0-9_-]{0,31}$/).default('opsadmin'),
  });

  app.get('/api/orchestrators/:kind', requirePermission('cluster:read'), (req, res) => {
    const kind = paramId(req, 'kind') as OrchestratorKind;
    if (!VALID_ORCHESTRATOR_KINDS.has(kind)) {
      res.status(400).json({ error: 'Invalid orchestrator kind.' });
      return;
    }
    const discovery = hostCollector.discoverHost();
    const sub = discovery.subsystems.find((s) => s.id === kind);
    res.json({
      kind,
      metadataOnly: true,
      appliedToHost: false,
      runtimeAvailable: Boolean(sub?.available) && discovery.hypervisorAvailable,
      runtimeReason: sub?.reason ?? 'Runtime unavailable',
      plans: store.state.orchestrators.filter((p) => p.kind === kind),
    });
  });

  app.post('/api/orchestrators/:kind', requirePermission('cluster:manage'), (req: AuthenticatedRequest, res) => {
    const kind = paramId(req, 'kind') as OrchestratorKind;
    if (!VALID_ORCHESTRATOR_KINDS.has(kind)) {
      res.status(400).json({ error: 'Invalid orchestrator kind.' });
      return;
    }
    const parsed = orchestratorPlanSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid orchestrator plan configuration.' });
      return;
    }
    const fieldErrs = validateOrchestratorInput(parsed.data);
    if (Object.keys(fieldErrs).length > 0) {
      res.status(400).json({ error: Object.values(fieldErrs)[0] });
      return;
    }
    if (store.state.orchestrators.some((p) => p.kind === kind && p.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: `A ${kind} plan with this name already exists.` });
      return;
    }
    const nowIso = new Date().toISOString();
    const plan = {
      id: `orch-${randomUUID().slice(0, 8)}`,
      kind,
      ...parsed.data,
      status: 'planned' as const,
      metadataOnly: true,
      appliedToHost: false,
      createdAt: nowIso,
      updatedAt: nowIso,
    };
    store.state.orchestrators.unshift(plan);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, `orchestrator:${kind}-create`, plan.name, host, 'success', `Saved ${kind} deployment plan (metadata only)`);
    res.status(201).json({ metadataOnly: true, appliedToHost: false, plan, overview: buildClusterOverview() });
  });

  app.delete('/api/orchestrators/:kind/:id', requirePermission('cluster:manage'), (req: AuthenticatedRequest, res) => {
    const kind = paramId(req, 'kind') as OrchestratorKind;
    const id = paramId(req, 'id');
    if (!VALID_ORCHESTRATOR_KINDS.has(kind)) {
      res.status(400).json({ error: 'Invalid orchestrator kind.' });
      return;
    }
    const idx = store.state.orchestrators.findIndex((p) => p.kind === kind && p.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Orchestrator plan not found.' });
      return;
    }
    const [removed] = store.state.orchestrators.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, `orchestrator:${kind}-delete`, removed.name, host, 'success', `Removed ${kind} deployment plan`);
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  app.post('/api/orchestrators/:kind/:id/action', requirePermission('cluster:manage'), (req: AuthenticatedRequest, res) => {
    const kind = paramId(req, 'kind') as OrchestratorKind;
    const id = paramId(req, 'id');
    const action = String(req.body?.action ?? 'deploy').slice(0, 32);
    if (!VALID_ORCHESTRATOR_KINDS.has(kind)) {
      res.status(400).json({ error: 'Invalid orchestrator kind.' });
      return;
    }
    const discovery = hostCollector.discoverHost();
    const sub = discovery.subsystems.find((s) => s.id === kind);
    const detail = `${kind} runtime action '${action}' unavailable: ${sub?.reason ?? 'binary not found'}; hypervisor ready: ${discovery.hypervisorAvailable}.`;
    store.appendAudit(req.authUser!.email, req.authUser!.role, `orchestrator:${kind}-${action}`, id, discovery.hostname, 'warning', detail);
    res.status(503).json({ error: detail, code: 'ORCHESTRATOR_UNAVAILABLE' });
  });

  // =========================================================================
  // Ceph Cluster Monitor & Management Plans
  // =========================================================================
  const cephPlanSchema = z.object({
    name: z.string().trim().regex(/^[a-zA-Z0-9][a-zA-Z0-9_-]{1,48}$/),
    adminNodeIp: z.string().trim().refine((v) => isIP(v) !== 0, 'Invalid admin node IP'),
    publicNetworkCidr: z.string().trim().refine((v) => isValidCidr(v), 'Invalid public network CIDR'),
    clusterNetworkCidr: z.string().trim().refine((v) => v === '' || isValidCidr(v), 'Invalid cluster network CIDR').default(''),
    nodes: z
      .array(
        z.object({
          hostname: z.string().trim().regex(/^[a-zA-Z0-9][a-zA-Z0-9.-]{0,61}$/),
          ip: z.string().trim().refine((v) => isIP(v) !== 0, 'Invalid node IP'),
          admin: z.boolean().default(false),
        }),
      )
      .min(1)
      .max(32),
    desiredOsds: z.number().int().min(1).max(1024).default(3),
    desiredPools: z.array(z.string().trim().regex(/^[a-zA-Z0-9][a-zA-Z0-9._-]{1,48}$/)).max(32).default(['rbd-vms']),
  });

  app.get('/api/ceph/status', requirePermission('cluster:read'), (_req, res) => {
    const discovery = hostCollector.discoverHost();
    const cephSub = discovery.subsystems.find((s) => s.id === 'ceph_cli');
    const rbdSub = discovery.subsystems.find((s) => s.id === 'ceph');
    res.status(503).json({
      error: `Ceph cluster unavailable (${cephSub?.reason ?? 'ceph CLI missing'}; ${rbdSub?.reason ?? 'ceph.conf missing'}). Live OSD, monitor, pool, and I/O telemetry cannot be queried.`,
      code: 'CEPH_UNAVAILABLE',
      subsystems: [cephSub, rbdSub].filter(Boolean),
    });
  });

  app.get('/api/ceph/plans', requirePermission('cluster:read'), (_req, res) => {
    res.json({ metadataOnly: true, appliedToHost: false, plans: store.state.cephPlans });
  });

  app.post('/api/ceph/plans', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = cephPlanSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid Ceph cluster plan configuration.' });
      return;
    }
    if (store.state.cephPlans.some((p) => p.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: 'Ceph cluster plan name already exists.' });
      return;
    }
    const plan = {
      id: `ceph-${randomUUID().slice(0, 8)}`,
      ...parsed.data,
      status: 'planned' as const,
      metadataOnly: true,
      appliedToHost: false,
      updatedAt: new Date().toISOString(),
    };
    store.state.cephPlans.unshift(plan);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'ceph:plan-create', plan.name, host, 'success', `Saved Ceph bootstrap plan (${plan.nodes.length} nodes, metadata only)`);
    res.status(201).json({ metadataOnly: true, appliedToHost: false, plan, overview: buildClusterOverview() });
  });

  app.delete('/api/ceph/plans/:id', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.cephPlans.findIndex((p) => p.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Ceph cluster plan not found.' });
      return;
    }
    const [removed] = store.state.cephPlans.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'ceph:plan-delete', removed.name, host, 'success', 'Removed Ceph cluster plan');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  app.post('/api/ceph/actions', requirePermission('storage:manage'), (req: AuthenticatedRequest, res) => {
    const action = String(req.body?.action ?? 'bootstrap').slice(0, 32);
    const host = hostCollector.discoverHost().hostname;
    const detail = `Ceph action '${action}' requires installed ceph/cephadm CLI and root cluster keyring on a real host.`;
    store.appendAudit(req.authUser!.email, req.authUser!.role, `ceph:${action}`, 'cluster', host, 'warning', detail);
    res.status(503).json({ error: detail, code: 'CEPH_UNAVAILABLE' });
  });

  // =========================================================================
  // Firewall Rules & Debian nftables preview (appliedToHost: false)
  // =========================================================================
  const firewallRuleSchema = z.object({
    name: z.string().trim().min(2).max(64).refine((v) => !/[\r\n]/.test(v), 'Invalid rule name'),
    direction: z.enum(['in', 'out', 'forward']).default('in'),
    protocol: z.enum(['tcp', 'udp', 'icmp', 'all']).default('tcp'),
    port: z.string().trim().max(64).default('any'),
    sourceCidr: z.string().trim().max(43).default('any'),
    destCidr: z.string().trim().max(43).default('any'),
    action: z.enum(['accept', 'drop', 'reject']).default('accept'),
    enabled: z.boolean().default(true),
    comment: z.string().trim().max(160).refine((v) => !/[\r\n]/.test(v), 'Newlines not allowed in comment').default(''),
  });

  app.get('/api/firewall/rules', requirePermission('cluster:read'), (_req, res) => {
    const nftSub = hostCollector.discoverHost().subsystems.find((s) => s.id === 'nftables');
    res.json({
      metadataOnly: true,
      appliedToHost: false,
      nftablesAvailable: Boolean(nftSub?.available),
      rules: store.state.firewallRules,
    });
  });

  app.get('/api/firewall/nftables-config', requirePermission('cluster:read'), (_req, res) => {
    res.json({
      path: '/etc/nftables.conf',
      appliedToHost: false,
      content: generateNftablesConfig(store.state.firewallRules),
    });
  });

  app.post('/api/firewall/rules', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = firewallRuleSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid firewall rule payload.' });
      return;
    }
    const fieldErrs = validateFirewallRule(parsed.data);
    if (Object.keys(fieldErrs).length > 0) {
      res.status(400).json({ error: Object.values(fieldErrs)[0] });
      return;
    }
    const rule = {
      id: `fw-${randomUUID().slice(0, 8)}`,
      ...parsed.data,
      createdAt: new Date().toISOString(),
    };
    store.state.firewallRules.unshift(rule);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'firewall:create', rule.name, host, 'success', `${rule.direction} ${rule.protocol}/${rule.port} -> ${rule.action} (preview only)`);
    res.status(201).json({ metadataOnly: true, appliedToHost: false, rule, overview: buildClusterOverview() });
  });

  app.put('/api/firewall/rules/:id', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const existing = store.state.firewallRules.find((r) => r.id === id);
    if (!existing) {
      res.status(404).json({ error: 'Firewall rule not found.' });
      return;
    }
    const parsed = firewallRuleSchema.partial().safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid firewall rule update.' });
      return;
    }
    const merged = { ...existing, ...parsed.data };
    const fieldErrs = validateFirewallRule(merged);
    if (Object.keys(fieldErrs).length > 0) {
      res.status(400).json({ error: Object.values(fieldErrs)[0] });
      return;
    }
    Object.assign(existing, parsed.data);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'firewall:update', existing.name, host, 'success', 'Updated firewall rule definition');
    res.json({ metadataOnly: true, appliedToHost: false, rule: existing, overview: buildClusterOverview() });
  });

  app.delete('/api/firewall/rules/:id', requirePermission('network:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.firewallRules.findIndex((r) => r.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Firewall rule not found.' });
      return;
    }
    const [removed] = store.state.firewallRules.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'firewall:delete', removed.name, host, 'success', 'Removed firewall rule definition');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  // =========================================================================
  // Snapshot Policies
  // =========================================================================
  const snapshotPolicySchema = z.object({
    name: z.string().trim().min(2).max(64),
    targetScope: z.string().trim().min(2).max(120),
    schedule: z.string().trim().min(5).max(40),
    retentionCount: z.number().int().min(1).max(365).default(7),
    includeRam: z.boolean().default(false),
    enabled: z.boolean().default(true),
  });

  app.get('/api/snapshots/policies', requirePermission('cluster:read'), (_req, res) => {
    res.json({ metadataOnly: true, policies: store.state.snapshotPolicies });
  });

  app.post('/api/snapshots/policies', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    const parsed = snapshotPolicySchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid snapshot policy configuration.' });
      return;
    }
    if (store.state.snapshotPolicies.some((p) => p.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: 'Snapshot policy name already exists.' });
      return;
    }
    const policy = {
      id: `snap-${randomUUID().slice(0, 8)}`,
      ...parsed.data,
      status: 'scheduled' as const,
      createdAt: new Date().toISOString(),
    };
    store.state.snapshotPolicies.unshift(policy);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'snapshot:policy-create', policy.name, host, 'success', `Saved snapshot policy (${policy.schedule})`);
    res.status(201).json({ metadataOnly: true, policy, overview: buildClusterOverview() });
  });

  app.put('/api/snapshots/policies/:id', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const existing = store.state.snapshotPolicies.find((p) => p.id === id);
    if (!existing) {
      res.status(404).json({ error: 'Snapshot policy not found.' });
      return;
    }
    const parsed = snapshotPolicySchema.partial().safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid snapshot policy update.' });
      return;
    }
    if (
      parsed.data.name &&
      store.state.snapshotPolicies.some((p) => p.id !== id && p.name.toLowerCase() === parsed.data.name!.toLowerCase())
    ) {
      res.status(409).json({ error: 'Snapshot policy name already exists.' });
      return;
    }
    Object.assign(existing, parsed.data);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'snapshot:policy-update', existing.name, host, 'success', 'Updated snapshot policy metadata');
    res.json({ metadataOnly: true, policy: existing, overview: buildClusterOverview() });
  });

  app.delete('/api/snapshots/policies/:id', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.snapshotPolicies.findIndex((p) => p.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Snapshot policy not found.' });
      return;
    }
    const [removed] = store.state.snapshotPolicies.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'snapshot:policy-delete', removed.name, host, 'success', 'Removed snapshot policy');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  app.post('/api/snapshots/run', requirePermission('backup:manage'), (req: AuthenticatedRequest, res) => {
    unavailableHypervisorResponse(req, res, 'snapshot:run', String(req.body?.targetScope ?? 'cluster'));
  });

  // =========================================================================
  // VMware & Proxmox Integrations (NO plaintext passwords; SSRF-safe)
  // =========================================================================
  const VALID_PROVIDERS = new Set<IntegrationProvider>(['vmware', 'proxmox']);
  const integrationSchema = z.object({
    name: z.string().trim().min(2).max(64),
    endpointUrl: z.string().trim().min(8).max(256),
    username: z.string().trim().min(1).max(120),
    datacenter: z.string().trim().max(80).default(''),
    secretRef: z
      .string()
      .trim()
      .max(120)
      .refine((v) => isValidSecretRef(v), 'secretRef must start with env: or vault:')
      .default(''),
    verifyTls: z.boolean().default(true),
  });

  app.get('/api/integrations/:provider', requirePermission('cluster:read'), (req, res) => {
    const provider = paramId(req, 'provider') as IntegrationProvider;
    if (!VALID_PROVIDERS.has(provider)) {
      res.status(400).json({ error: 'Invalid integration provider.' });
      return;
    }
    const discovery = hostCollector.discoverHost();
    res.json({
      provider,
      metadataOnly: true,
      connections: store.state.integrations.filter((c) => c.provider === provider),
      tools: discovery.subsystems.filter((s) =>
        provider === 'vmware' ? s.id === 'govc' || s.id === 'virt_v2v' : s.id === 'vma' || s.id === 'zstd',
      ),
    });
  });

  app.post('/api/integrations/:provider', requirePermission('cluster:manage'), (req: AuthenticatedRequest, res) => {
    const provider = paramId(req, 'provider') as IntegrationProvider;
    if (!VALID_PROVIDERS.has(provider)) {
      res.status(400).json({ error: 'Invalid integration provider.' });
      return;
    }
    const parsed = integrationSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid integration connection profile.' });
      return;
    }
    const urlCheck = validateIntegrationEndpointUrl(parsed.data.endpointUrl);
    if (!urlCheck.valid || !urlCheck.normalized) {
      res.status(400).json({ error: urlCheck.reason ?? 'Invalid endpoint URL.' });
      return;
    }
    if (store.state.integrations.some((c) => c.provider === provider && c.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: 'Integration connection name already exists.' });
      return;
    }
    const connection = {
      id: `int-${randomUUID().slice(0, 8)}`,
      provider,
      name: parsed.data.name,
      endpointUrl: urlCheck.normalized,
      username: parsed.data.username,
      datacenter: parsed.data.datacenter,
      secretRef: parsed.data.secretRef,
      verifyTls: parsed.data.verifyTls,
      status: 'unverified' as const,
      lastCheckedAt: null,
      lastError: null,
      metadataOnly: true,
      createdAt: new Date().toISOString(),
    };
    store.state.integrations.unshift(connection);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, `integration:${provider}-create`, connection.name, host, 'success', `Saved ${provider} connection metadata (no plaintext secret stored)`);
    res.status(201).json({ metadataOnly: true, connection, overview: buildClusterOverview() });
  });

  app.put('/api/integrations/:provider/:id', requirePermission('cluster:manage'), (req: AuthenticatedRequest, res) => {
    const provider = paramId(req, 'provider') as IntegrationProvider;
    const id = paramId(req, 'id');
    if (!VALID_PROVIDERS.has(provider)) {
      res.status(400).json({ error: 'Invalid integration provider.' });
      return;
    }
    const existing = store.state.integrations.find((c) => c.provider === provider && c.id === id);
    if (!existing) {
      res.status(404).json({ error: 'Connection profile not found.' });
      return;
    }
    const parsed = integrationSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid integration connection profile.' });
      return;
    }
    const urlCheck = validateIntegrationEndpointUrl(parsed.data.endpointUrl);
    if (!urlCheck.valid || !urlCheck.normalized) {
      res.status(400).json({ error: urlCheck.reason ?? 'Invalid endpoint URL.' });
      return;
    }
    if (store.state.integrations.some((c) => c.provider === provider && c.id !== id && c.name.toLowerCase() === parsed.data.name.toLowerCase())) {
      res.status(409).json({ error: 'Integration connection name already exists.' });
      return;
    }
    existing.name = parsed.data.name;
    existing.endpointUrl = urlCheck.normalized;
    existing.username = parsed.data.username;
    existing.datacenter = parsed.data.datacenter;
    existing.secretRef = parsed.data.secretRef;
    existing.verifyTls = parsed.data.verifyTls;
    existing.status = 'unverified';
    existing.lastCheckedAt = null;
    existing.lastError = null;
    existing.metadataOnly = true;
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, `integration:${provider}-update`, existing.name, host, 'success', `Updated ${provider} connection metadata (no plaintext secret stored)`);
    res.json({ metadataOnly: true, connection: existing, overview: buildClusterOverview() });
  });

  app.delete('/api/integrations/:provider/:id', requirePermission('cluster:manage'), (req: AuthenticatedRequest, res) => {
    const provider = paramId(req, 'provider') as IntegrationProvider;
    const id = paramId(req, 'id');
    if (!VALID_PROVIDERS.has(provider)) {
      res.status(400).json({ error: 'Invalid integration provider.' });
      return;
    }
    const idx = store.state.integrations.findIndex((c) => c.provider === provider && c.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Connection profile not found.' });
      return;
    }
    const [removed] = store.state.integrations.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, `integration:${provider}-delete`, removed.name, host, 'success', 'Removed integration connection profile');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  app.post('/api/integrations/:provider/:id/test', requirePermission('cluster:manage'), async (req: AuthenticatedRequest, res) => {
    const provider = paramId(req, 'provider') as IntegrationProvider;
    const id = paramId(req, 'id');
    if (!VALID_PROVIDERS.has(provider)) {
      res.status(400).json({ error: 'Invalid integration provider.' });
      return;
    }
    const conn = store.state.integrations.find((c) => c.provider === provider && c.id === id);
    if (!conn) {
      res.status(404).json({ error: 'Connection profile not found.' });
      return;
    }
    let parsedUrl: URL;
    try {
      parsedUrl = new URL(conn.endpointUrl);
    } catch {
      res.status(400).json({ error: 'Stored endpoint URL is invalid.' });
      return;
    }
    const probeHost = parsedUrl.hostname.trim().toLowerCase().replace(/^\[|\]$/g, '');
    let blockedReason: string | null = null;
    if (isDisallowedProbeHost(probeHost)) {
      blockedReason = `private/loopback/reserved host '${probeHost}'`;
    } else if (isIP(probeHost) === 0) {
      try {
        const records = await lookup(probeHost, { all: true });
        const bad = records.find((r) => isDisallowedProbeHost(r.address));
        if (bad) {
          blockedReason = `host '${probeHost}' resolved to disallowed address '${bad.address}'`;
        }
      } catch {
        blockedReason = `unable to resolve host '${probeHost}'`;
      }
    }
    if (blockedReason) {
      const msg = `Server-side connectivity test blocked (${blockedReason}). Run verification directly from the management host daemon.`;
      conn.status = 'unavailable';
      conn.lastCheckedAt = new Date().toISOString();
      conn.lastError = msg;
      store.persist();
      res.status(503).json({ error: msg, code: 'INTEGRATION_PROBE_BLOCKED' });
      return;
    }
    const msg = `${provider === 'vmware' ? 'vCenter (govc)' : 'Proxmox VE API'} connector daemon is not active on this host. Connection metadata is persisted safely.`;
    conn.status = 'unavailable';
    conn.lastCheckedAt = new Date().toISOString();
    conn.lastError = msg;
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, `integration:${provider}-test`, conn.name, host, 'warning', msg);
    res.status(503).json({ error: msg, code: 'INTEGRATION_UNAVAILABLE', overview: buildClusterOverview() });
  });

  // Proxmox VMA Backup Directory Scanner (strictly confined under SPARKVE_VMA_BACKUP_DIR)
  const VMA_BASE_DIR = path.resolve(process.env.SPARKVE_VMA_BACKUP_DIR || path.join(process.cwd(), '.sparkve-vma-backups'));
  app.post('/api/integrations/proxmox/vma/scan', requirePermission('cluster:read'), (req, res) => {
    const requestedSub = String(req.body?.subDir ?? '').trim();
    if (requestedSub.includes('\0') || requestedSub.includes('..') || requestedSub.includes('\\') || path.isAbsolute(requestedSub)) {
      res.status(400).json({ error: 'Invalid directory path. Relative subdirectory names without ".." or backslashes are required.' });
      return;
    }
    const targetDir = requestedSub ? path.resolve(VMA_BASE_DIR, requestedSub) : VMA_BASE_DIR;
    if (targetDir !== VMA_BASE_DIR && !targetDir.startsWith(VMA_BASE_DIR + path.sep)) {
      res.status(400).json({ error: 'Requested directory escapes the configured VMA backup directory.' });
      return;
    }
    const discovery = hostCollector.discoverHost();
    const vmaReady = discovery.subsystems.find((s) => s.id === 'vma')?.available ?? false;
    const zstdReady = discovery.subsystems.find((s) => s.id === 'zstd')?.available ?? false;
    if (!fs.existsSync(targetDir)) {
      res.json({
        baseDir: VMA_BASE_DIR,
        scannedDir: targetDir,
        vmaToolAvailable: vmaReady,
        zstdToolAvailable: zstdReady,
        files: [],
        note: 'Configured VMA backup directory does not exist on this host yet.',
      });
      return;
    }
    try {
      const realTarget = fs.realpathSync(targetDir);
      const realBase = fs.realpathSync(VMA_BASE_DIR);
      if (realTarget !== realBase && !realTarget.startsWith(realBase + path.sep)) {
        res.status(400).json({ error: 'Symlink target escapes VMA backup directory.' });
        return;
      }
      const entries = fs.readdirSync(realTarget, { withFileTypes: true });
      const files = entries
        .filter((e) => e.isFile() && !e.isSymbolicLink() && isSafeVmaFilename(e.name))
        .map((e) => {
          const full = path.join(realTarget, e.name);
          const lstat = fs.lstatSync(full);
          if (lstat.isSymbolicLink() || !lstat.isFile()) return null;
          return {
            name: e.name,
            relativePath: requestedSub ? path.posix.join(requestedSub.replace(/\\/g, '/'), e.name) : e.name,
            sizeBytes: lstat.size,
            modifiedAt: lstat.mtime.toISOString(),
          };
        })
        .filter((item): item is NonNullable<typeof item> => item !== null);
      res.json({
        baseDir: VMA_BASE_DIR,
        scannedDir: targetDir,
        vmaToolAvailable: vmaReady,
        zstdToolAvailable: zstdReady,
        files,
      });
    } catch {
      res.status(500).json({ error: 'Unable to scan VMA backup directory.' });
    }
  });

  app.post('/api/integrations/proxmox/vma/import', requirePermission('vm:create'), (req: AuthenticatedRequest, res) => {
    const vmaPath = String(req.body?.vmaPath ?? '');
    if (!isSafeVmaFilename(vmaPath)) {
      res.status(400).json({ error: 'Provide a valid .vma, .vma.zst, .vma.gz, or .vma.lzo path without traversal segments.' });
      return;
    }
    const discovery = hostCollector.discoverHost();
    const detail = `VMA backup import unavailable: vma CLI=${discovery.subsystems.find((s) => s.id === 'vma')?.available ? 'ok' : 'missing'}, zstd=${discovery.subsystems.find((s) => s.id === 'zstd')?.available ? 'ok' : 'missing'}, hypervisor=${discovery.hypervisorAvailable ? 'ok' : 'missing'}.`;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'proxmox:vma-import', path.basename(vmaPath), discovery.hostname, 'warning', detail);
    res.status(503).json({ error: detail, code: 'VMA_IMPORT_UNAVAILABLE' });
  });

  // =========================================================================
  // Migration Plans Queue (durable plan list; execution returns 503)
  // =========================================================================
  const migrationPlanSchema = z.object({
    sourceType: z.enum(['kvm-live', 'proxmox-vma', 'vmware-v2v']),
    vmName: z
      .string()
      .trim()
      .regex(/^[a-zA-Z0-9][a-zA-Z0-9._-]{1,62}$/)
      .refine((v) => !v.includes('..'), 'Double dots are not allowed'),
    sourceRef: z.string().trim().min(2).max(160),
    targetNode: z.string().trim().min(1).max(64),
    targetStorage: z.string().trim().min(1).max(64),
    mode: z.enum(['live-precopy', 'live-postcopy', 'offline', 'import']).default('import'),
    vcpus: z.number().int().min(1).max(128).default(2),
    memoryMb: z.number().int().min(256).max(1048576).default(4096),
  });

  app.get('/api/migrations', requirePermission('cluster:read'), (_req, res) => {
    res.json({
      metadataOnly: true,
      executionAvailable: hostCollector.discoverHost().hypervisorAvailable,
      plans: store.state.migrationPlans,
    });
  });

  app.post('/api/migrations', requirePermission('vm:migrate'), (req: AuthenticatedRequest, res) => {
    const parsed = migrationPlanSchema.safeParse(req.body);
    if (!parsed.success) {
      res.status(400).json({ error: 'Invalid migration plan payload.' });
      return;
    }
    const plan = {
      id: `mig-${randomUUID().slice(0, 8)}`,
      ...parsed.data,
      status: 'planned' as const,
      metadataOnly: true,
      createdAt: new Date().toISOString(),
    };
    store.state.migrationPlans.unshift(plan);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'migration:plan-create', plan.vmName, host, 'success', `Queued ${plan.sourceType} migration plan (metadata only)`);
    res.status(201).json({ metadataOnly: true, plan, overview: buildClusterOverview() });
  });

  app.delete('/api/migrations/:id', requirePermission('vm:migrate'), (req: AuthenticatedRequest, res) => {
    const id = paramId(req);
    const idx = store.state.migrationPlans.findIndex((m) => m.id === id);
    if (idx === -1) {
      res.status(404).json({ error: 'Migration plan not found.' });
      return;
    }
    const [removed] = store.state.migrationPlans.splice(idx, 1);
    const host = hostCollector.discoverHost().hostname;
    store.appendAudit(req.authUser!.email, req.authUser!.role, 'migration:plan-delete', removed.vmName, host, 'success', 'Removed migration plan');
    res.json({ deletedId: removed.id, overview: buildClusterOverview() });
  });

  // =========================================================================
  // System Updates Status & Safe Allowlisted Read-Only Terminal Diagnostics
  // =========================================================================
  app.get('/api/system/updates', requirePermission('cluster:read'), (_req, res) => {
    const discovery = hostCollector.discoverHost();
    const aptSub = discovery.subsystems.find((s) => s.id === 'apt');
    res.json({
      available: Boolean(aptSub?.available),
      packageManager: aptSub?.available ? 'apt-get' : 'unavailable',
      reason: aptSub?.available
        ? 'apt-get detected. Package index refresh and upgrades are managed via the native host daemon / maintenance window (never run silently by web UI).'
        : 'apt-get not detected on this host.',
      pendingCount: null,
      checkedAt: discovery.sampledAt,
    });
  });

  app.get('/api/terminal/status', requirePermission('cluster:read'), (_req, res) => {
    res.json({
      interactivePtyAvailable: false,
      reason: 'Interactive root PTY terminal requires the native sparkved Go daemon running on a managed Debian hypervisor host.',
      allowlistedDiagnostics: [
        { id: 'uname', label: 'Kernel & Architecture Summary' },
        { id: 'uptime', label: 'Host Uptime & Load Average' },
        { id: 'memory', label: 'Memory Allocation (/proc/meminfo)' },
        { id: 'network', label: 'Network Interfaces & Counters' },
        { id: 'subsystems', label: 'Hypervisor & Runtime Probes' },
      ],
    });
  });

  app.post('/api/terminal/run-diagnostic', requirePermission('cluster:read'), (req: AuthenticatedRequest, res) => {
    const commandId = String(req.body?.commandId ?? '').trim();
    const discovery = hostCollector.discoverHost();
    const checkedAt = new Date().toISOString();
    let label = '';
    let output = '';

    switch (commandId) {
      case 'uname':
        label = 'Kernel & Architecture Summary';
        output = `${os.type()} ${discovery.hostname} ${discovery.kernel} ${discovery.arch}\nOS: ${discovery.osName}\nCPU: ${discovery.cpuModel} (${discovery.cpuCores} cores, virt=${discovery.virtExtension})`;
        break;
      case 'uptime':
        label = 'Host Uptime & Load Average';
        output = `Uptime: ${discovery.uptimeSeconds}s\nLoad Average (1m / 5m / 15m): ${discovery.loadAverage.join(' / ')}`;
        break;
      case 'memory': {
        label = 'Memory Allocation (/proc/meminfo)';
        const totalGiB = (discovery.memoryTotalBytes / 1024 ** 3).toFixed(2);
        const availGiB = (discovery.memoryAvailableBytes / 1024 ** 3).toFixed(2);
        const usedGiB = (Math.max(0, discovery.memoryTotalBytes - discovery.memoryAvailableBytes) / 1024 ** 3).toFixed(2);
        output = `Total: ${totalGiB} GiB\nUsed:  ${usedGiB} GiB\nAvail: ${availGiB} GiB`;
        break;
      }
      case 'network':
        label = 'Network Interfaces & Counters';
        output = discovery.interfaces
          .map((i) => `${i.name} (${i.internal ? 'loopback' : 'external'}) MAC=${i.mac}\n  Addrs: ${i.addresses.join(', ')}\n  RX=${i.rxBytes} bytes (${i.rxErrors} err) · TX=${i.txBytes} bytes (${i.txErrors} err)`)
          .join('\n');
        break;
      case 'subsystems':
        label = 'Hypervisor & Runtime Probes';
        output = discovery.subsystems
          .map((s) => `[${s.available ? 'OK  ' : 'MISS'}] ${s.id.padEnd(11)} ${s.reason}`)
          .join('\n');
        break;
      default:
        res.status(400).json({ error: 'Command not in allowlisted read-only diagnostics. Arbitrary shell execution is disabled.' });
        return;
    }

    store.appendAudit(req.authUser!.email, req.authUser!.role, 'terminal:diagnostic', commandId, discovery.hostname, 'success', `Executed allowlisted read-only probe '${commandId}'`);
    res.json({ commandId, label, output, checkedAt, readOnly: true });
  });

  app.use('/api', (_req, res) => {
    res.status(404).json({ error: 'API endpoint not found.' });
  });

  // JSON error handler prevents Express from returning HTML stack traces for malformed JSON bodies
  app.use((err: unknown, req: Request, res: Response, next: NextFunction) => {
    if (res.headersSent) {
      next(err);
      return;
    }
    if (err && typeof err === 'object' && 'type' in err && (err as { type?: string }).type === 'entity.parse.failed') {
      res.status(400).json({ error: 'Invalid JSON payload.' });
      return;
    }
    if (err && typeof err === 'object' && 'status' in err && (err as { status?: number }).status === 413) {
      res.status(413).json({ error: 'Request payload exceeds limit.' });
      return;
    }
    if (req.path.startsWith('/api')) {
      res.status(500).json({ error: 'Internal control-plane error.' });
      return;
    }
    next(err);
  });

  return app;
}

async function seedDevDefaultAdminIfNeeded(): Promise<void> {
  if (
    (isProduction && process.env.SPARKVE_DEV_DEFAULT_LOGIN !== '1') ||
    process.env.SPARKVE_DEV_DEFAULT_LOGIN === '0' ||
    envAdminPassword() ||
    store.state.users.length > 0 ||
    store.integrityError !== null
  ) {
    return;
  }
  const hashed = await hashPassword('sparkve-admin');
  store.state.users.push({
    id: 'default-superadmin',
    name: 'SuperAdmin',
    email: 'admin@sparkve.local',
    role: 'SuperAdmin',
    realm: 'sparkve-local',
    mfaEnabled: false,
    lastActive: null,
    status: 'active',
    passwordSaltHex: hashed.saltHex,
    passwordHashHex: hashed.hashHex,
  });
  store.persist();
  console.log('WARNING: default SuperAdmin seeded on fresh install: admin@sparkve.local / sparkve-admin (change after login; set SPARKVE_DEV_DEFAULT_LOGIN=0 to disable)');
}

async function createServer() {
  const app = createApp();
  const listenHost = process.env.SPARKVE_LISTEN_HOST?.trim() || '127.0.0.1';
  await seedDevDefaultAdminIfNeeded();

  if (!isProduction) {
    const { createServer: createViteServer } = await import('vite');
    const vite = await createViteServer({
      server: { middlewareMode: true },
      appType: 'spa',
    });
    app.use(vite.middlewares);
  } else {
    const distDir = path.resolve(process.cwd(), 'dist');
    const staticLimiter = rateLimit({
      windowMs: 60_000,
      limit: 300,
      standardHeaders: 'draft-8',
      legacyHeaders: false,
    });
    app.use(express.static(distDir));
    app.get('/{*splat}', staticLimiter, (_req, res) => {
      res.sendFile(path.join(distDir, 'index.html'));
    });
  }

  const server = app.listen(PORT, listenHost, () => {
    console.log(`SparkVE-HyperVisor v${SPARKVE_VERSION} listening on http://${listenHost}:${PORT}`);
  });

  const shutdown = () => {
    clearInterval(telemetryTimer);
    server.close(() => process.exit(0));
  };
  process.once('SIGINT', shutdown);
  process.once('SIGTERM', shutdown);
}

const isDirectEntry =
  typeof process.argv[1] === 'string' && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href;

if (isDirectEntry) {
  createServer().catch((err) => {
    console.error('Failed to start SparkVE-HyperVisor server:', err);
    process.exit(1);
  });
}
