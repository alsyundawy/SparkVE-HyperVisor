import test from 'node:test';
import assert from 'node:assert/strict';
import {
  AnalyticsFindingSchema,
  AvailabilityStateSchema,
  OPS_ANALYTICS_SCHEMA_VERSION,
  OpsAnalyticsResponseSchema,
  OpsDomainSchema,
  OpsSummaryItemSchema,
  OpsSummaryResponseSchema,
  OpsTelemetryResponseSchema,
  OpsWindowSchema,
  SeriesPointSchema,
  fetchOpsAnalytics,
  fetchOpsTelemetry,
} from './contract';

test('enums enforce kebab-case ops domains, availability states, and windows', () => {
  assert.equal(AvailabilityStateSchema.safeParse('available').success, true);
  assert.equal(AvailabilityStateSchema.safeParse('degraded').success, true);
  assert.equal(AvailabilityStateSchema.safeParse('unavailable').success, true);
  assert.equal(AvailabilityStateSchema.safeParse('standalone_na').success, true);
  assert.equal(AvailabilityStateSchema.safeParse('offline').success, false);

  for (const domain of [
    'cluster',
    'cluster-ops',
    'docker',
    'podman',
    'vagrant',
    'kubernetes',
    'migration',
    'vmware',
    'proxmox',
  ]) {
    assert.equal(OpsDomainSchema.safeParse(domain).success, true, `Expected ${domain} to pass`);
  }
  assert.equal(OpsDomainSchema.safeParse('cluster_ops').success, false);
  assert.equal(OpsDomainSchema.safeParse('unknown').success, false);

  for (const win of ['1h', '24h', '7d', '30d', '90d', '365d']) {
    assert.equal(OpsWindowSchema.safeParse(win).success, true, `Expected ${win} to pass`);
  }
  assert.equal(OpsWindowSchema.safeParse('5m').success, false);
});

test('SeriesPoint, Telemetry, Analytics, and Summary schemas match Go opsanalytics JSON contract', () => {
  assert.equal(
    SeriesPointSchema.safeParse({
      timestamp: '2027-01-01T12:00:00Z',
      metric: 'cpu_pct',
      value: 42.5,
      unit: '%',
      labels: { node: 'sve-n01' },
    }).success,
    true,
  );
  // Missing observations serialize as null instead of synthetic zero.
  assert.equal(
    SeriesPointSchema.safeParse({
      timestamp: '2027-01-01T12:00:00Z',
      metric: 'disk_iops',
      value: null,
    }).success,
    true,
  );
  assert.equal(
    SeriesPointSchema.safeParse({
      timestamp: '2027-01-01T12:00:00Z',
      metric: 'cpu_pct',
      value: Number.NaN,
    }).success,
    false,
  );
  assert.equal(
    SeriesPointSchema.safeParse({
      timestamp: 'not-a-timestamp',
      metric: 'cpu_pct',
      value: 1,
    }).success,
    false,
  );

  const telemetryPayload = {
    domain: 'cluster-ops',
    nodeId: 'sve-n01',
    window: '24h',
    schemaVersion: OPS_ANALYTICS_SCHEMA_VERSION,
    availability: 'available',
    collectedAt: '2027-01-01T12:00:00Z',
    series: [
      {
        timestamp: '2027-01-01T12:00:00Z',
        metric: 'quorum_votes',
        value: 3,
        unit: 'votes',
      },
    ],
    summary: { nodeCount: 3, quorumHealthy: true, note: null },
  };
  assert.equal(OpsTelemetryResponseSchema.safeParse(telemetryPayload).success, true);

  const finding = {
    id: 'f-1',
    severity: 'warning',
    code: 'MEM_HEADROOM_LOW',
    title: 'Memory headroom shrinking',
    detail: 'Node memory usage exceeded 80% threshold.',
    metric: 'memory_pct',
    observed: 84.2,
    threshold: 80,
    recommendation: 'Rebalance guest memory.',
  };
  assert.equal(AnalyticsFindingSchema.safeParse(finding).success, true);

  const analyticsPayload = {
    domain: 'kubernetes',
    nodeId: 'local',
    window: '7d',
    schemaVersion: OPS_ANALYTICS_SCHEMA_VERSION,
    availability: 'degraded',
    reason: 'Metrics server unreachable on 1 node',
    generatedAt: '2027-01-01T12:00:00+07:00',
    findings: [finding],
    summary: { healthyNodes: 2 },
  };
  assert.equal(OpsAnalyticsResponseSchema.safeParse(analyticsPayload).success, true);

  const summaryItem = {
    domain: 'docker',
    availability: 'standalone_na',
    reason: 'Docker CLI not installed on host',
    findingCount: 0,
  };
  assert.equal(OpsSummaryItemSchema.safeParse(summaryItem).success, true);
  assert.equal(
    OpsSummaryResponseSchema.safeParse({
      window: '30d',
      schemaVersion: OPS_ANALYTICS_SCHEMA_VERSION,
      availability: 'available',
      items: [summaryItem],
    }).success,
    true,
  );
});

test('fetchOpsTelemetry parses valid Go-shaped responses and preserves Bearer token and local=1', async () => {
  let capturedUrl = '';
  let capturedAuth = '';
  const mockFetch: typeof fetch = async (input, init) => {
    capturedUrl = String(input);
    capturedAuth = new Headers(init?.headers).get('Authorization') ?? '';
    return new Response(
      JSON.stringify({
        domain: 'cluster-ops',
        nodeId: 'sve-n01',
        window: '1h',
        schemaVersion: '1.0.0',
        availability: 'available',
        collectedAt: '2027-01-01T12:00:00Z',
        series: [{ timestamp: '2027-01-01T12:00:00Z', metric: 'load_1m', value: 0.7 }],
        summary: { quorumVotes: 3 },
      }),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    );
  };

  const result = await fetchOpsTelemetry('cluster-ops', '1h', {
    token: 'test-token',
    baseUrl: 'https://host.local/',
    localOnly: true,
    fetchImpl: mockFetch,
  });

  assert.equal(capturedUrl, 'https://host.local/api/ops/cluster-ops/telemetry?window=1h&local=1');
  assert.equal(capturedAuth, 'Bearer test-token');
  assert.equal(result.availability, 'available');
  assert.equal(result.nodeId, 'sve-n01');
  assert.equal(result.series[0]?.value, 0.7);
});

test('fetchOpsTelemetry and fetchOpsAnalytics fail closed on HTTP 503 and preserve reason', async () => {
  const unavailableTelemetryFetch: typeof fetch = async () =>
    new Response(
      JSON.stringify({
        domain: 'vmware',
        nodeId: 'local',
        window: '90d',
        schemaVersion: '1.0.0',
        availability: 'available',
        reason: 'vCenter credentials not configured',
        collectedAt: '2027-01-01T12:00:00Z',
        series: [],
        summary: {},
      }),
      { status: 503, headers: { 'Content-Type': 'application/json' } },
    );

  const telRes = await fetchOpsTelemetry('vmware', '90d', { fetchImpl: unavailableTelemetryFetch });
  assert.equal(telRes.availability, 'unavailable');
  assert.equal(telRes.reason, 'vCenter credentials not configured');
  assert.deepEqual(telRes.series, []);

  const problem503Fetch: typeof fetch = async () =>
    new Response(
      JSON.stringify({
        title: 'SERVICE_UNAVAILABLE',
        detail: 'Probe collector offline',
      }),
      { status: 503, headers: { 'Content-Type': 'application/problem+json' } },
    );

  const anaRes = await fetchOpsAnalytics('proxmox', '365d', { fetchImpl: problem503Fetch });
  assert.equal(anaRes.availability, 'unavailable');
  assert.equal(anaRes.reason, 'Probe collector offline');
  assert.deepEqual(anaRes.findings, []);
});

test('fetchOps helpers fail closed on malformed JSON or schema mismatch and rethrow AbortError', async () => {
  const badJsonFetch: typeof fetch = async () =>
    new Response('{not-json', { status: 200, headers: { 'Content-Type': 'application/json' } });
  const badJsonRes = await fetchOpsTelemetry('podman', '1h', { fetchImpl: badJsonFetch });
  assert.equal(badJsonRes.availability, 'unavailable');
  assert.ok(badJsonRes.reason?.includes('invalid JSON'));

  const badSchemaFetch: typeof fetch = async () =>
    new Response(
      JSON.stringify({
        domain: 'podman',
        nodeId: 'local',
        window: '1h',
        schemaVersion: '1.0.0',
        availability: 'bogus',
        generatedAt: '2027-01-01T12:00:00Z',
        findings: [],
        summary: {},
      }),
      {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      },
    );
  const badSchemaRes = await fetchOpsAnalytics('podman', '1h', { fetchImpl: badSchemaFetch });
  assert.equal(badSchemaRes.availability, 'unavailable');
  assert.ok(badSchemaRes.reason?.includes('schema validation'));

  const controller = new AbortController();
  controller.abort();
  const abortFetch: typeof fetch = async () => {
    const err = new Error('The operation was aborted');
    err.name = 'AbortError';
    throw err;
  };
  await assert.rejects(
    () => fetchOpsTelemetry('cluster', '1h', { signal: controller.signal, fetchImpl: abortFetch }),
    (err: unknown) => err instanceof Error && err.name === 'AbortError',
  );
});
