export interface TimeSeriesDatum {
  ts: number;
  value: number;
}

export interface MrtgStats {
  current: number | null;
  avg: number | null;
  p95: number | null;
  max: number | null;
  min: number | null;
}

/**
 * Distinct SVG stroke-dasharray patterns to differentiate chart series without
 * relying on color alone (WCAG 1.4.1).
 */
export const WCAG_SERIES_DASH_PATTERNS: readonly string[] = [
  '',
  '8 4',
  '2 3',
  '10 3 2 3',
  '6 2 2 2 2 2',
] as const;

/**
 * Largest-Triangle-Three-Buckets (LTTB) downsampling that preserves first/last
 * points and visual spikes without mutating the input array.
 */
export function downsampleLttb<T extends TimeSeriesDatum>(
  points: readonly T[],
  threshold: number,
): T[] {
  if (!Number.isFinite(threshold)) return [];
  const limit = Math.floor(threshold);
  if (limit <= 0) return [];

  const clean = points.filter((p) => Number.isFinite(p.ts) && Number.isFinite(p.value));
  const length = clean.length;
  if (length <= limit) return clean.slice();
  if (limit === 1) return [clean[0]];
  if (limit === 2) return [clean[0], clean[length - 1]];

  const sampled: T[] = [clean[0]];
  const bucketSize = (length - 2) / (limit - 2);
  let anchorIndex = 0;

  for (let i = 0; i < limit - 2; i += 1) {
    // Centroid of the next bucket acts as the triangle apex.
    const nextStart = Math.floor((i + 1) * bucketSize) + 1;
    const nextEnd = Math.min(Math.floor((i + 2) * bucketSize) + 1, length);
    let avgX = 0;
    let avgY = 0;
    const nextCount = nextEnd - nextStart;
    if (nextCount > 0) {
      for (let j = nextStart; j < nextEnd; j += 1) {
        avgX += clean[j].ts;
        avgY += clean[j].value;
      }
      avgX /= nextCount;
      avgY /= nextCount;
    } else {
      avgX = clean[length - 1].ts;
      avgY = clean[length - 1].value;
    }

    const rangeStart = Math.floor(i * bucketSize) + 1;
    const rangeEnd = Math.min(Math.floor((i + 1) * bucketSize) + 1, length - 1);
    const pointA = clean[anchorIndex];

    let maxArea = -1;
    let selectedIndex = rangeStart;
    for (let j = rangeStart; j < rangeEnd; j += 1) {
      const candidate = clean[j];
      const area =
        Math.abs(
          (pointA.ts - avgX) * (candidate.value - pointA.value) -
            (pointA.ts - candidate.ts) * (avgY - pointA.value),
        ) * 0.5;
      if (area > maxArea) {
        maxArea = area;
        selectedIndex = j;
      }
    }

    sampled.push(clean[selectedIndex]);
    anchorIndex = selectedIndex;
  }

  sampled.push(clean[length - 1]);
  return sampled;
}

/**
 * Computes MRTG summary statistics (Current, Avg, nearest-rank P95, Max, Min).
 * Returns null fields when no finite observations are provided instead of fake zeros.
 */
export function computeMrtgStats(values: readonly number[]): MrtgStats {
  const finite: number[] = [];
  let sum = 0;
  let min = Number.POSITIVE_INFINITY;
  let max = Number.NEGATIVE_INFINITY;

  for (const v of values) {
    if (typeof v !== 'number' || !Number.isFinite(v)) continue;
    finite.push(v);
    sum += v;
    if (v < min) min = v;
    if (v > max) max = v;
  }

  if (finite.length === 0) {
    return {
      current: null,
      avg: null,
      p95: null,
      max: null,
      min: null,
    };
  }

  const sorted = finite.slice().sort((a, b) => a - b);
  const p95Index = Math.min(sorted.length - 1, Math.max(0, Math.ceil(0.95 * sorted.length) - 1));

  return {
    current: finite[finite.length - 1],
    avg: sum / finite.length,
    p95: sorted[p95Index],
    max,
    min,
  };
}
