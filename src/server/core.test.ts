import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {
  extractBearerToken,
  generateOpaqueToken,
  hashPassword,
  hashToken,
  LoginRateLimiter,
  verifyPassword,
} from './auth';
import {
  parseCpuInfoFlags,
  parseMeminfo,
  parseOsRelease,
  parseProcNetDev,
  parseProcStatCpu,
  probeSubsystems,
  type SubsystemTier,
} from './hostCollector';
import { DurableStore, verifyAuditChain } from './store';
import {
  CAPTCHA_ALPHABET,
  CAPTCHA_CODE_LENGTH,
  CAPTCHA_DIGITS,
  CAPTCHA_LOWER,
  CAPTCHA_UPPER,
  CaptchaStore,
  generateCaptchaCode,
} from './captcha';
import {
  WINDOWS_COMPATIBILITY_MATRIX,
  WINDOWS_HARDWARE_PROFILES,
} from '../data/windowsProfiles';

test('scrypt password hashing verifies matching password and rejects wrong password', async () => {
  const { saltHex, hashHex } = await hashPassword('CorrectHorseBattery99!');
  assert.equal(await verifyPassword('CorrectHorseBattery99!', saltHex, hashHex), true);
  assert.equal(await verifyPassword('WrongPassword99!', saltHex, hashHex), false);
  assert.equal(await verifyPassword('', saltHex, hashHex), false);
});

test('opaque token generation, hashing, and bearer extraction', () => {
  const tok = generateOpaqueToken('svk');
  assert.ok(tok.raw.startsWith('svk_'));
  assert.equal(tok.hash, hashToken(tok.raw));
  assert.notEqual(tok.hash, tok.raw);
  assert.equal(extractBearerToken(`Bearer ${tok.raw}`), tok.raw);
  assert.equal(extractBearerToken('Basic dXNlcjpwYXNz'), null);
  assert.equal(extractBearerToken('Bearer short'), null);
});

test('LoginRateLimiter blocks excessive failed attempts inside window', () => {
  const limiter = new LoginRateLimiter(3, 60_000);
  const t0 = 1_000_000;
  limiter.recordFailure('ip:1', t0);
  limiter.recordFailure('ip:1', t0 + 100);
  assert.equal(limiter.check('ip:1', t0 + 200).allowed, true);
  limiter.recordFailure('ip:1', t0 + 300);
  const blocked = limiter.check('ip:1', t0 + 400);
  assert.equal(blocked.allowed, false);
  assert.ok(blocked.retryAfterSec >= 1);
  // Window expiry restores access
  assert.equal(limiter.check('ip:1', t0 + 61_000).allowed, true);
});

test('DurableStore persists atomically and audit SHA-256 chain detects tampering', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'sparkve-store-test-'));
  try {
    const store = new DurableStore(tmpDir);
    store.appendAudit('admin@local', 'SuperAdmin', 'auth:setup', 'usr-1', 'host-1', 'success', 'claimed');
    store.appendAudit('admin@local', 'SuperAdmin', 'storage:create', 'zfs-01', 'host-1', 'success', 'created');
    assert.equal(verifyAuditChain(store.state.auditLog).valid, true);

    // Reload from disk verifies SHA-256 envelope integrity
    const reloaded = new DurableStore(tmpDir);
    assert.equal(reloaded.loadedFromDisk, true);
    assert.equal(reloaded.integrityError, null);
    assert.equal(reloaded.state.auditLog.length, 2);
    assert.equal(verifyAuditChain(reloaded.state.auditLog).valid, true);

    // Tampering with audit detail breaks chain verification
    reloaded.state.auditLog[0].detail = 'tampered';
    const tampered = verifyAuditChain(reloaded.state.auditLog);
    assert.equal(tampered.valid, false);
    assert.ok(tampered.brokenAtId);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('hostCollector parsers handle real Linux /proc and /etc formats', () => {
  const mem = parseMeminfo('MemTotal:        4194304 kB\nMemAvailable:    3145728 kB\n');
  assert.equal(mem.totalBytes, 4194304 * 1024);
  assert.equal(mem.availableBytes, 3145728 * 1024);

  const cpu = parseProcStatCpu('cpu  100 10 40 800 50 0 0 0\ncpu0 50 5 20 400 25 0 0 0\n');
  assert.ok(cpu);
  assert.equal(cpu.idle, 850);
  assert.equal(cpu.total, 1000);

  const net = parseProcNetDev('Inter-|\n face | bytes\n  eth0: 1024 1 2 0 0 0 0 0 2048 3 4 0 0 0 0 0\n');
  const eth0 = net.get('eth0');
  assert.ok(eth0);
  assert.equal(eth0.rxBytes, 1024);
  assert.equal(eth0.txBytes, 2048);
  assert.equal(eth0.rxErrors, 2);
  assert.equal(eth0.txErrors, 4);

  const osRel = parseOsRelease('PRETTY_NAME="Debian GNU/Linux 13 (trixie)"\nID=debian\nVERSION_ID="13"\n');
  assert.equal(osRel.id, 'debian');
  assert.equal(osRel.version, '13');

  const cpuInfo = parseCpuInfoFlags('model name\t: AMD EPYC 9554\nflags\t\t: fpu svm sse4_2\n');
  assert.equal(cpuInfo.model, 'AMD EPYC 9554');
  assert.ok(cpuInfo.flags.includes('svm'));
});

test('Windows reference catalog includes all 12 profiles (A-L) and marks legacy OS eol-legacy', () => {
  assert.equal(WINDOWS_HARDWARE_PROFILES.length, 12);
  const codes = WINDOWS_HARDWARE_PROFILES.map((p) => p.code).join('');
  assert.equal(codes, 'ABCDEFGHIJKL');

  const win7 = WINDOWS_COMPATIBILITY_MATRIX.find((e) => e.id === 'win-7');
  assert.ok(win7);
  assert.equal(win7.vendorSupport, 'eol-legacy');
  assert.equal(win7.recommendedProfile, 'L');

  const sql = WINDOWS_HARDWARE_PROFILES.find((p) => p.code === 'I');
  assert.ok(sql);
  assert.equal(sql.ballooning, 'disabled');
});

test('DurableStore hydrates legacy v1 state.json missing new collections after SHA-256 verification', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'sparkve-legacy-test-'));
  try {
    const legacyPayload = {
      schemaVersion: 1,
      updatedAt: '2026-12-30T00:00:00.000Z',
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
      auditLog: [],
    };
    const checksumSha256 = createHash('sha256').update(JSON.stringify(legacyPayload), 'utf8').digest('hex');
    fs.writeFileSync(
      path.join(tmpDir, 'state.json'),
      JSON.stringify({ checksumSha256, payload: legacyPayload }, null, 2),
      'utf8',
    );

    const store = new DurableStore(tmpDir);
    assert.equal(store.loadedFromDisk, true);
    assert.equal(store.integrityError, null);
    assert.deepEqual(store.state.orchestrators, []);
    assert.deepEqual(store.state.cephPlans, []);
    assert.deepEqual(store.state.firewallRules, []);
    assert.deepEqual(store.state.snapshotPolicies, []);
    assert.deepEqual(store.state.integrations, []);
    assert.deepEqual(store.state.migrationPlans, []);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('DurableStore fails closed on corrupt state.json and detects deleted leading audit entries', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'sparkve-corrupt-test-'));
  try {
    const stateFile = path.join(tmpDir, 'state.json');
    fs.writeFileSync(stateFile, '{not-valid-json', 'utf8');
    const corruptStore = new DurableStore(tmpDir);
    assert.ok(corruptStore.integrityError);
    assert.ok(corruptStore.lockedReason);
    assert.throws(() => corruptStore.persist());
    assert.equal(fs.readFileSync(stateFile, 'utf8'), '{not-valid-json');
    assert.ok(fs.readdirSync(tmpDir).some((f) => f.startsWith('state.json.corrupt.')));
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }

  const cleanDir = fs.mkdtempSync(path.join(os.tmpdir(), 'sparkve-trunc-test-'));
  try {
    const store = new DurableStore(cleanDir);
    store.appendAudit('a@b', 'SuperAdmin', 'one', 'r1', 'h', 'success', 'd1');
    store.appendAudit('a@b', 'SuperAdmin', 'two', 'r2', 'h', 'success', 'd2');
    // Delete oldest entry manually -> verifyAudit() MUST fail
    store.state.auditLog.pop();
    assert.equal(store.verifyAudit().valid, false);
  } finally {
    fs.rmSync(cleanDir, { recursive: true, force: true });
  }
});

test('LoginRateLimiter enforces maxKeys bound and prunes expired entries', () => {
  const limiter = new LoginRateLimiter(3, 1_000, 5);
  for (let i = 0; i < 12; i++) {
    limiter.recordFailure(`ip:${i}`, 10_000);
  }
  // Oldest keys evicted so ip:0 is allowed again immediately
  assert.equal(limiter.check('ip:0', 10_100).allowed, true);
});

test('probeSubsystems exposes all 26 probes with Go discovery tier parity', () => {
  const wantTier: Record<string, SubsystemTier> = {
    kvm: 'core',
    qemu: 'core',
    libvirt: 'core',
    ovmf: 'core',
    zfs: 'core',
    lvm: 'core',
    postgresql: 'core',
    zstd: 'core',
    nftables: 'core',
    apt: 'core',
    corosync: 'cluster',
    ipmi: 'hardware',
    etcd: 'cluster',
    ceph: 'cluster',
    ceph_cli: 'cluster',
    swtpm: 'optional',
    tpm: 'hardware',
    uefi: 'hardware',
    iommu: 'hardware',
    docker: 'optional',
    podman: 'optional',
    vagrant: 'optional',
    kubernetes: 'optional',
    vma: 'integration',
    govc: 'integration',
    virt_v2v: 'integration',
  };

  const prevPg = process.env.SPARKVE_DATABASE_URL;
  const prevEtcd = process.env.SPARKVE_ETCD_ENDPOINTS;
  try {
    process.env.SPARKVE_DATABASE_URL = 'postgres://user:pass@127.0.0.1:5432/sparkve';
    delete process.env.SPARKVE_ETCD_ENDPOINTS;

    const subs = probeSubsystems('2026-01-01T00:00:00.000Z');
    assert.equal(subs.length, 26);

    const seen = new Set<string>();
    for (const s of subs) {
      assert.ok(s.id.length > 0);
      assert.equal(seen.has(s.id), false, `duplicate subsystem ID: ${s.id}`);
      seen.add(s.id);
      assert.equal(s.tier, wantTier[s.id], `tier mismatch for ${s.id}`);
    }

    const pg = subs.find((s) => s.id === 'postgresql');
    assert.ok(pg);
    assert.equal(pg.available, true);
    assert.equal(pg.reason, 'SPARKVE_DATABASE_URL configured (pgx/v5 driver wired)');

    const etcd = subs.find((s) => s.id === 'etcd');
    assert.ok(etcd);
    assert.equal(etcd.available, false);
    assert.equal(etcd.reason, 'SPARKVE_ETCD_ENDPOINTS not configured — standalone single-host control plane');

    const vma = subs.find((s) => s.id === 'vma');
    assert.ok(vma);
    assert.equal(vma.path === 'builtin:internal/vma', false);
    assert.equal(vma.available, Boolean(vma.path && vma.path.endsWith('vma')));
  } finally {
    if (prevPg === undefined) delete process.env.SPARKVE_DATABASE_URL;
    else process.env.SPARKVE_DATABASE_URL = prevPg;
    if (prevEtcd === undefined) delete process.env.SPARKVE_ETCD_ENDPOINTS;
    else process.env.SPARKVE_ETCD_ENDPOINTS = prevEtcd;
  }
});

test('CAPTCHA enforces 6-char disjoint unambiguous alphabet, no duplicates, zero <text>, case-sensitive verify, and single-use replay protection', () => {
  assert.equal(CAPTCHA_UPPER, 'ADEHMRT');
  assert.equal(CAPTCHA_LOWER, 'bfgnpy');
  assert.equal(CAPTCHA_DIGITS, '23478');
  assert.equal(CAPTCHA_ALPHABET.length, 18);
  assert.equal(CAPTCHA_CODE_LENGTH, 6);

  const lookalikes = ['0', 'O', 'o', '1', 'I', 'i', 'l', 'L', '5', 'S', 's', '6', '9', 'B', 'C', 'c', 'G', 'Q', 'q', 'Z', 'z', 'u', 'v', 'w', 'm'];
  for (const ch of lookalikes) {
    assert.equal(CAPTCHA_ALPHABET.includes(ch), false, `lookalike char present: ${ch}`);
  }
  for (const u of CAPTCHA_UPPER) {
    assert.equal(CAPTCHA_LOWER.includes(u.toLowerCase()), false, `case-pair collision: ${u}`);
  }

  const firstPosClasses = new Set<string>();
  for (let i = 0; i < 200; i++) {
    const code = generateCaptchaCode();
    assert.equal(code.length, 6);
    let upper = 0;
    let lower = 0;
    let digit = 0;
    const seen = new Set<string>();
    for (const ch of code) {
      const norm = ch.toLowerCase();
      assert.equal(seen.has(norm), false, `duplicate or same-letter char ${ch} in ${code}`);
      seen.add(norm);
      if (CAPTCHA_UPPER.includes(ch)) upper++;
      else if (CAPTCHA_LOWER.includes(ch)) lower++;
      else if (CAPTCHA_DIGITS.includes(ch)) digit++;
      else assert.fail(`unexpected char in generated CAPTCHA: ${ch}`);
    }
    assert.equal(upper, 2);
    assert.equal(lower, 2);
    assert.equal(digit, 2);
    if (CAPTCHA_UPPER.includes(code[0])) firstPosClasses.add('upper');
    else if (CAPTCHA_LOWER.includes(code[0])) firstPosClasses.add('lower');
    else firstPosClasses.add('digit');
  }
  assert.equal(firstPosClasses.size, 3, 'Fisher-Yates shuffle should place all character classes at index 0');

  const cap = new CaptchaStore(5 * 60 * 1000, 128);
  const peekAnswer = (id: string): string => {
    const internal = cap as unknown as { entries: Map<string, { answer: string; expiresAtMs: number }> };
    const found = internal.entries.get(id)?.answer;
    assert.ok(found, 'expected stored challenge answer');
    return found;
  };

  const t0 = 5_000_000;
  const ch1 = cap.generate(t0);
  assert.equal(ch1.length, 6);
  assert.equal(ch1.svg.includes('<text'), false);
  const glyphCount = (ch1.svg.match(/<g transform=/g) ?? []).length;
  assert.equal(glyphCount, 6);
  const ans1 = peekAnswer(ch1.captchaId);
  assert.equal(cap.verify(ch1.captchaId, ans1, t0 + 1000), true);
  // Single-use replay MUST fail
  assert.equal(cap.verify(ch1.captchaId, ans1, t0 + 1001), false);

  // Case-sensitive rejection: flipping ASCII letter case MUST fail and consume challenge
  const ch2 = cap.generate(t0);
  const ans2 = peekAnswer(ch2.captchaId);
  const flipped = ans2
    .split('')
    .map((c) => {
      if (CAPTCHA_UPPER.includes(c)) return c.toLowerCase();
      if (CAPTCHA_LOWER.includes(c)) return c.toUpperCase();
      return c;
    })
    .join('');
  assert.notEqual(flipped, ans2);
  assert.equal(cap.verify(ch2.captchaId, flipped, t0 + 1000), false);
  assert.equal(cap.verify(ch2.captchaId, ans2, t0 + 1001), false);

  // Expiry rejection
  const ch3 = cap.generate(t0);
  const ans3 = peekAnswer(ch3.captchaId);
  assert.equal(cap.verify(ch3.captchaId, ans3, t0 + 5 * 60 * 1000 + 1), false);
});

test('CAPTCHA lockout limiter locks for 15 minutes after 10 invalid attempts', () => {
  const windowMs = 15 * 60 * 1000;
  const limiter = new LoginRateLimiter(10, windowMs, 10_000);
  const key = 'captcha:198.51.100.10';
  const t0 = 10_000_000;

  for (let i = 0; i < 9; i++) {
    limiter.recordFailure(key, t0 + i * 10);
    assert.equal(limiter.check(key, t0 + i * 10).allowed, true);
  }
  limiter.recordFailure(key, t0 + 90);
  const locked = limiter.check(key, t0 + 90);
  assert.equal(locked.allowed, false);
  assert.equal(locked.retryAfterSec, 900);

  // Still locked mid-window
  assert.equal(limiter.check(key, t0 + 60_000).allowed, false);
  // Unlocked after full 15-minute window elapses
  assert.equal(limiter.check(key, t0 + windowMs + 100).allowed, true);

  // Clear resets immediately
  for (let i = 0; i < 10; i++) {
    limiter.recordFailure(key, t0 + windowMs + 200);
  }
  assert.equal(limiter.check(key, t0 + windowMs + 200).allowed, false);
  limiter.clear(key);
  assert.equal(limiter.check(key, t0 + windowMs + 200).allowed, true);
});
