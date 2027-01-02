import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { AddressInfo } from 'node:net';
import { createApp } from '../../server.ts';

async function withServer(
  fn: (baseUrl: string, stateDir: string) => Promise<void>,
  setupCorrupt = false,
): Promise<void> {
  const stateDir = fs.mkdtempSync(path.join(os.tmpdir(), 'sparkve-http-test-'));
  if (setupCorrupt) {
    fs.writeFileSync(path.join(stateDir, 'state.json'), '{corrupted json', 'utf8');
  }
  const app = createApp({ stateDir });
  const server = await new Promise<ReturnType<typeof app.listen>>((resolve) => {
    const s = app.listen(0, '127.0.0.1', () => resolve(s));
  });
  const port = (server.address() as AddressInfo).port;
  try {
    await fn(`http://127.0.0.1:${port}`, stateDir);
  } finally {
    await new Promise<void>((resolve, reject) => server.close((err) => (err ? reject(err) : resolve())));
    fs.rmSync(stateDir, { recursive: true, force: true });
  }
}

test('HTTP security: headers, 401 without Bearer, spoofed role rejected, setup lock & JSON error handler', async () => {
  await withServer(async (baseUrl) => {
    const health = await fetch(`${baseUrl}/api/health`);
    assert.equal(health.status, 200);
    assert.equal(health.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(health.headers.get('x-frame-options'), 'DENY');
    const csp = health.headers.get('content-security-policy') ?? '';
    assert.ok(csp.includes("default-src 'self'"));
    assert.ok(csp.includes("connect-src 'self';"));
    assert.equal(csp.includes('ws: wss:'), false);

    // Spoofed X-SparkVE-Role MUST return 401
    const unauth = await fetch(`${baseUrl}/api/storages`, {
      headers: { 'X-SparkVE-Role': 'SuperAdmin' },
    });
    assert.equal(unauth.status, 401);

    // Malformed JSON returns JSON 400 (no HTML stack trace)
    const badJson = await fetch(`${baseUrl}/api/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{invalid',
    });
    assert.equal(badJson.status, 400);
    const badJsonBody = (await badJson.json()) as { error?: string };
    assert.ok(badJsonBody.error);

    // One-time SuperAdmin setup succeeds, second attempt returns 409
    const setupRes = await fetch(`${baseUrl}/api/auth/setup`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: 'Root Admin',
        email: 'admin@sparkve.test',
        password: 'StrongPassword2027!',
      }),
    });
    assert.equal(setupRes.status, 201);
    const setupData = (await setupRes.json()) as { token: string };
    assert.ok(setupData.token);

    const relockRes = await fetch(`${baseUrl}/api/auth/setup`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: 'Attacker',
        email: 'evil@sparkve.test',
        password: 'StrongPassword2027!',
      }),
    });
    assert.equal(relockRes.status, 409);

    const authHeaders = {
      Authorization: `Bearer ${setupData.token}`,
      'Content-Type': 'application/json',
    };

    // CRLF injection in network gateway rejected 400
    const crlfRes = await fetch(`${baseUrl}/api/networks`, {
      method: 'POST',
      headers: authHeaders,
      body: JSON.stringify({
        name: 'vmbr0',
        type: 'bridge',
        nodeId: 'node1',
        slaves: ['ens192'],
        cidr: '10.200.0.96/28',
        gateway: '10.200.0.97\n\tpost-up id',
        mtu: 1500,
      }),
    });
    assert.equal(crlfRes.status, 400);

    // Scoped nftables preview never emits global flush ruleset
    const nftRes = await fetch(`${baseUrl}/api/firewall/nftables-config`, { headers: authHeaders });
    assert.equal(nftRes.status, 200);
    const nftData = (await nftRes.json()) as { content: string };
    assert.equal(nftData.content.includes('flush ruleset'), false);
    assert.ok(nftData.content.includes('flush table inet sparkve_firewall'));

    // Plaintext and empty/newline secretRef values rejected on integration create
    for (const secretRef of ['plain-password', 'env:', 'vault:   ', 'env:FOO\nBAR']) {
      const badSecret = await fetch(`${baseUrl}/api/integrations/vmware`, {
        method: 'POST',
        headers: authHeaders,
        body: JSON.stringify({
          name: 'vc-bad',
          endpointUrl: 'https://[::ffff:127.0.0.1]/sdk',
          username: 'ro',
          secretRef,
        }),
      });
      assert.equal(badSecret.status, 400, `expected 400 for secretRef ${JSON.stringify(secretRef)}`);
    }

    // IPv4-mapped IPv6 loopback SSRF blocked on /test
    const goodInt = await fetch(`${baseUrl}/api/integrations/vmware`, {
      method: 'POST',
      headers: authHeaders,
      body: JSON.stringify({
        name: 'vc-ssrf',
        endpointUrl: 'https://[::ffff:127.0.0.1]/sdk',
        username: 'ro',
        secretRef: 'env:VC_PASS',
      }),
    });
    assert.equal(goodInt.status, 201);
    const intData = (await goodInt.json()) as { connection: { id: string } };
    const testRes = await fetch(`${baseUrl}/api/integrations/vmware/${intData.connection.id}/test`, {
      method: 'POST',
      headers: authHeaders,
    });
    assert.equal(testRes.status, 503);
    const testData = (await testRes.json()) as { code: string };
    assert.equal(testData.code, 'INTEGRATION_PROBE_BLOCKED');

    // Backslash VMA scan rejected 400
    const vmaRes = await fetch(`${baseUrl}/api/integrations/proxmox/vma/scan`, {
      method: 'POST',
      headers: authHeaders,
      body: JSON.stringify({ subDir: 'foo\\..\\bar' }),
    });
    assert.equal(vmaRes.status, 400);

    // Non-allowlisted terminal diagnostic rejected 400
    const diagRes = await fetch(`${baseUrl}/api/terminal/run-diagnostic`, {
      method: 'POST',
      headers: authHeaders,
      body: JSON.stringify({ commandId: 'cat /etc/shadow' }),
    });
    assert.equal(diagRes.status, 400);

    // Self-hosted 6-char mixed-case/digit SVG CAPTCHA returns no-store challenge without leaking answer
    const capRes = await fetch(`${baseUrl}/api/auth/captcha`);
    assert.equal(capRes.status, 200);
    assert.ok(capRes.headers.get('cache-control')?.includes('no-store'));
    const capData = (await capRes.json()) as { captchaId: string; svg: string; length: number };
    assert.equal(capData.length, 6);
    assert.ok(capData.svg.includes('<svg'));
    assert.ok(capData.captchaId.length >= 16);
    assert.ok(!capData.svg.includes('<text'), 'CAPTCHA SVG must not embed plaintext <text> elements');

    // Login missing/wrong CAPTCHA rejected with RFC 9457 Problem Details (400)
    const badCapLogin = await fetch(`${baseUrl}/api/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        email: 'admin@sparkve.test',
        password: 'StrongPassword2027!',
        captchaId: capData.captchaId,
        captchaAnswer: 'ZZZZZZ',
      }),
    });
    assert.equal(badCapLogin.status, 400);
    assert.ok(badCapLogin.headers.get('content-type')?.includes('application/problem+json'));
    const badCapBody = (await badCapLogin.json()) as { code?: string; attemptsRemaining?: number };
    assert.equal(badCapBody.code, 'INVALID_CAPTCHA');
    assert.equal(badCapBody.attemptsRemaining, 9);

    // virt-viewer descriptor fails closed 503 when SPICE/VNC env vars are unset and 400 on invalid kind
    const vvRes = await fetch(`${baseUrl}/api/instances/vm-101/console/virt-viewer?kind=spice`, {
      headers: authHeaders,
    });
    assert.equal(vvRes.status, 503);
    const vvBody = (await vvRes.json()) as { code?: string };
    assert.equal(vvBody.code, 'CONSOLE_UNAVAILABLE');
    const vvBadRes = await fetch(`${baseUrl}/api/instances/vm-101/console/virt-viewer?kind=rdp`, {
      headers: authHeaders,
    });
    assert.equal(vvBadRes.status, 400);
    const vvBadIdRes = await fetch(`${baseUrl}/api/instances/vm..1/console/virt-viewer?kind=spice`, {
      headers: authHeaders,
    });
    assert.equal(vvBadIdRes.status, 400);
    const vvBadIdBody = (await vvBadIdRes.json()) as { code?: string };
    assert.equal(vvBadIdBody.code, 'INVALID_VM_ID');

    // Audit chain intact
    const auditRes = await fetch(`${baseUrl}/api/audit/verify`, { headers: authHeaders });
    assert.equal(auditRes.status, 200);
    const auditData = (await auditRes.json()) as { valid: boolean };
    assert.equal(auditData.valid, true);
  });
});

test('HTTP fail-closed: corrupted state.json locks /api/auth/setup with 503 and preserves file', async () => {
  await withServer(async (baseUrl, stateDir) => {
    const setupRes = await fetch(`${baseUrl}/api/auth/setup`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: 'Takeover',
        email: 'takeover@sparkve.test',
        password: 'StrongPassword2027!',
      }),
    });
    assert.equal(setupRes.status, 503);
    const body = (await setupRes.json()) as { code?: string };
    assert.equal(body.code, 'STATE_STORE_LOCKED');
    assert.equal(fs.readFileSync(path.join(stateDir, 'state.json'), 'utf8'), '{corrupted json');
  }, true);
});

test('HTTP CAPTCHA 10x invalid attempts locks client IP for 15 minutes (429 CAPTCHA_LOCKED)', async () => {
  await withServer(async (baseUrl) => {
    for (let attempt = 1; attempt <= 9; attempt += 1) {
      const res = await fetch(`${baseUrl}/api/auth/login`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          email: 'admin@sparkve.test',
          password: 'WrongPassword2027!',
          captchaId: `missing-cap-${attempt}`,
          captchaAnswer: 'Ab34Cd',
        }),
      });
      assert.equal(res.status, 400, `attempt ${attempt} should return 400`);
      const body = (await res.json()) as { code?: string; attemptsRemaining?: number };
      assert.equal(body.code, 'INVALID_CAPTCHA');
      assert.equal(body.attemptsRemaining, 10 - attempt);
    }
    const lockedRes = await fetch(`${baseUrl}/api/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        email: 'admin@sparkve.test',
        password: 'WrongPassword2027!',
        captchaId: 'missing-cap-10',
        captchaAnswer: 'Ab34Cd',
      }),
    });
    assert.equal(lockedRes.status, 429);
    const retryHeader = Number.parseInt(lockedRes.headers.get('Retry-After') ?? '', 10);
    assert.ok(retryHeader >= 890, `expected Retry-After >= 890, got ${retryHeader}`);
    const lockedBody = (await lockedRes.json()) as { code?: string; retryAfterSeconds?: number };
    assert.equal(lockedBody.code, 'CAPTCHA_LOCKED');
    assert.ok((lockedBody.retryAfterSeconds ?? 0) >= 890);
  });
});
