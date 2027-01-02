import { z } from 'zod';

/**
 * Matches backend-go/internal/opsanalytics/contract.go SchemaVersionV1.
 */
export const OPS_ANALYTICS_SCHEMA_VERSION = '1.0.0' as const;

export const AVAILABILITY_STATES = ['available', 'degraded', 'unavailable', 'standalone_na'] as const;
export const AvailabilityStateSchema = z.enum(AVAILABILITY_STATES);
export type AvailabilityState = z.infer<typeof AvailabilityStateSchema>;

export const OPS_DOMAINS = [
  'cluster',
  'cluster-ops',
  'docker',
  'podman',
  'vagrant',
  'kubernetes',
  'migration',
  'vmware',
  'proxmox',
] as const;
export const OpsDomainSchema = z.enum(OPS_DOMAINS);
export type OpsDomain = z.infer<typeof OpsDomainSchema>;

export const OPS_WINDOWS = ['1h', '24h', '7d', '30d', '90d', '365d'] as const;
export const OpsWindowSchema = z.enum(OPS_WINDOWS);
export type OpsWindow = z.infer<typeof OpsWindowSchema>;

/**
 * Mirrors Go opsanalytics.SeriesPoint. `value` is nullable so missing observations
 * serialize as null rather than synthetic zeros.
 */
export const SeriesPointSchema = z.object({
  timestamp: z.iso.datetime({ offset: true }),
  metric: z.string().min(1),
  value: z.number().finite().nullable(),
  unit: z.string().optional(),
  labels: z.record(z.string(), z.string()).optional(),
});
export type SeriesPoint = z.infer<typeof SeriesPointSchema>;

/**
 * Mirrors Go opsanalytics.TelemetrySnapshot.
 */
export const OpsTelemetryResponseSchema = z.object({
  domain: OpsDomainSchema,
  nodeId: z.string().min(1),
  window: OpsWindowSchema,
  schemaVersion: z.string().min(1),
  availability: AvailabilityStateSchema,
  reason: z.string().optional(),
  collectedAt: z.iso.datetime({ offset: true }),
  series: z.array(SeriesPointSchema),
  summary: z.record(z.string(), z.unknown()),
});
export type OpsTelemetryResponse = z.infer<typeof OpsTelemetryResponseSchema>;

export const AnalyticsSeveritySchema = z.enum(['info', 'warning', 'critical']);
export type AnalyticsSeverity = z.infer<typeof AnalyticsSeveritySchema>;

/**
 * Mirrors Go opsanalytics.AnalyticsFinding.
 */
export const AnalyticsFindingSchema = z.object({
  id: z.string().min(1),
  severity: AnalyticsSeveritySchema,
  code: z.string().min(1),
  title: z.string().min(1),
  detail: z.string(),
  metric: z.string().optional(),
  observed: z.number().finite().nullable().optional(),
  threshold: z.number().finite().nullable().optional(),
  recommendation: z.string().optional(),
});
export type AnalyticsFinding = z.infer<typeof AnalyticsFindingSchema>;

/**
 * Mirrors Go opsanalytics.AnalyticsReport.
 */
export const OpsAnalyticsResponseSchema = z.object({
  domain: OpsDomainSchema,
  nodeId: z.string().min(1),
  window: OpsWindowSchema,
  schemaVersion: z.string().min(1),
  availability: AvailabilityStateSchema,
  reason: z.string().optional(),
  generatedAt: z.iso.datetime({ offset: true }),
  findings: z.array(AnalyticsFindingSchema),
  summary: z.record(z.string(), z.unknown()),
});
export type OpsAnalyticsResponse = z.infer<typeof OpsAnalyticsResponseSchema>;

export const OpsSummaryItemSchema = z.object({
  domain: OpsDomainSchema,
  availability: AvailabilityStateSchema,
  reason: z.string().optional(),
  findingCount: z.number().int().nonnegative(),
  criticalCount: z.number().int().nonnegative().optional(),
  warningCount: z.number().int().nonnegative().optional(),
  collectedAt: z.iso.datetime({ offset: true }).optional(),
  summary: z.record(z.string(), z.unknown()).optional(),
});
export type OpsSummaryItem = z.infer<typeof OpsSummaryItemSchema>;

export const OpsSummaryResponseSchema = z.object({
  window: OpsWindowSchema,
  schemaVersion: z.string().min(1).optional(),
  availability: AvailabilityStateSchema,
  reason: z.string().optional(),
  collectedAt: z.iso.datetime({ offset: true }).optional(),
  items: z.array(OpsSummaryItemSchema),
});
export type OpsSummaryResponse = z.infer<typeof OpsSummaryResponseSchema>;

export interface OpsFetchOptions {
  signal?: AbortSignal;
  headers?: HeadersInit;
  token?: string | null;
  baseUrl?: string;
  localOnly?: boolean;
  fetchImpl?: typeof fetch;
}

function isAbortError(err: unknown, signal?: AbortSignal): boolean {
  if (signal?.aborted) return true;
  return err instanceof Error && err.name === 'AbortError';
}

function extractReason(payload: unknown, fallback: string): string {
  if (payload && typeof payload === 'object') {
    const rec = payload as Record<string, unknown>;
    for (const key of ['reason', 'detail', 'error', 'title'] as const) {
      const value = rec[key];
      if (typeof value === 'string' && value.trim().length > 0) {
        return value.trim();
      }
    }
  }
  return fallback;
}

function buildOpsEndpoint(
  domain: OpsDomain,
  kind: 'telemetry' | 'analytics',
  window: OpsWindow,
  options?: Pick<OpsFetchOptions, 'baseUrl' | 'localOnly'>,
): string {
  const safeDomain = OpsDomainSchema.parse(domain);
  const safeWindow = OpsWindowSchema.parse(window);
  const prefix = options?.baseUrl ? options.baseUrl.replace(/\/+$/, '') : '';
  const query = new URLSearchParams({ window: safeWindow });
  if (options?.localOnly) {
    query.set('local', '1');
  }
  return `${prefix}/api/ops/${encodeURIComponent(safeDomain)}/${kind}?${query.toString()}`;
}

function buildRequestHeaders(options?: OpsFetchOptions): Headers {
  const headers = new Headers(options?.headers);
  if (!headers.has('Accept')) {
    headers.set('Accept', 'application/json');
  }
  if (options?.token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${options.token}`);
  }
  return headers;
}

async function readJsonSafely(res: Response): Promise<{ ok: true; value: unknown } | { ok: false }> {
  try {
    const value: unknown = await res.json();
    return { ok: true, value };
  } catch {
    return { ok: false };
  }
}

function unavailableTelemetry(domain: OpsDomain, window: OpsWindow, reason: string): OpsTelemetryResponse {
  return {
    domain,
    nodeId: 'local',
    window,
    schemaVersion: OPS_ANALYTICS_SCHEMA_VERSION,
    availability: 'unavailable',
    reason,
    collectedAt: new Date().toISOString(),
    series: [],
    summary: {},
  };
}

function unavailableAnalytics(domain: OpsDomain, window: OpsWindow, reason: string): OpsAnalyticsResponse {
  return {
    domain,
    nodeId: 'local',
    window,
    schemaVersion: OPS_ANALYTICS_SCHEMA_VERSION,
    availability: 'unavailable',
    reason,
    generatedAt: new Date().toISOString(),
    findings: [],
    summary: {},
  };
}

export async function fetchOpsTelemetry(
  domain: OpsDomain,
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  const url = buildOpsEndpoint(domain, 'telemetry', window, options);
  const fetcher = options?.fetchImpl ?? fetch;

  try {
    const res = await fetcher(url, {
      method: 'GET',
      headers: buildRequestHeaders(options),
      signal: options?.signal,
    });
    const json = await readJsonSafely(res);

    if (res.status === 503) {
      const reason = json.ok
        ? extractReason(json.value, 'Telemetry unavailable (HTTP 503)')
        : 'Telemetry unavailable (HTTP 503)';
      if (json.ok) {
        const parsed = OpsTelemetryResponseSchema.safeParse(json.value);
        if (parsed.success) {
          return {
            ...parsed.data,
            availability: 'unavailable',
            reason: parsed.data.reason ?? reason,
          };
        }
      }
      return unavailableTelemetry(domain, window, reason);
    }

    if (!res.ok) {
      const fallback = `Telemetry request failed (HTTP ${res.status})`;
      const reason = json.ok ? extractReason(json.value, fallback) : fallback;
      return unavailableTelemetry(domain, window, reason);
    }

    if (!json.ok) {
      return unavailableTelemetry(domain, window, 'Malformed telemetry response payload (invalid JSON).');
    }

    const parsed = OpsTelemetryResponseSchema.safeParse(json.value);
    if (!parsed.success) {
      return unavailableTelemetry(domain, window, 'Telemetry response failed schema validation.');
    }

    return parsed.data;
  } catch (err) {
    if (isAbortError(err, options?.signal)) {
      throw err;
    }
    return unavailableTelemetry(
      domain,
      window,
      err instanceof Error ? err.message : 'Network error fetching telemetry.',
    );
  }
}

export async function fetchOpsAnalytics(
  domain: OpsDomain,
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  const url = buildOpsEndpoint(domain, 'analytics', window, options);
  const fetcher = options?.fetchImpl ?? fetch;

  try {
    const res = await fetcher(url, {
      method: 'GET',
      headers: buildRequestHeaders(options),
      signal: options?.signal,
    });
    const json = await readJsonSafely(res);

    if (res.status === 503) {
      const reason = json.ok
        ? extractReason(json.value, 'Analytics unavailable (HTTP 503)')
        : 'Analytics unavailable (HTTP 503)';
      if (json.ok) {
        const parsed = OpsAnalyticsResponseSchema.safeParse(json.value);
        if (parsed.success) {
          return {
            ...parsed.data,
            availability: 'unavailable',
            reason: parsed.data.reason ?? reason,
          };
        }
      }
      return unavailableAnalytics(domain, window, reason);
    }

    if (!res.ok) {
      const fallback = `Analytics request failed (HTTP ${res.status})`;
      const reason = json.ok ? extractReason(json.value, fallback) : fallback;
      return unavailableAnalytics(domain, window, reason);
    }

    if (!json.ok) {
      return unavailableAnalytics(domain, window, 'Malformed analytics response payload (invalid JSON).');
    }

    const parsed = OpsAnalyticsResponseSchema.safeParse(json.value);
    if (!parsed.success) {
      return unavailableAnalytics(domain, window, 'Analytics response failed schema validation.');
    }

    return parsed.data;
  } catch (err) {
    if (isAbortError(err, options?.signal)) {
      throw err;
    }
    return unavailableAnalytics(
      domain,
      window,
      err instanceof Error ? err.message : 'Network error fetching analytics.',
    );
  }
}
