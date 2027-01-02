import test from 'node:test';
import assert from 'node:assert/strict';
import { WCAG_SERIES_DASH_PATTERNS, computeMrtgStats, downsampleLttb } from './lttb';

test('downsampleLttb handles boundary thresholds and non-finite entries safely', () => {
  const input = [
    { ts: 0, value: 10 },
    { ts: 1, value: 20 },
    { ts: 2, value: 30 },
  ];

  assert.deepEqual(downsampleLttb([], 10), []);
  assert.deepEqual(downsampleLttb(input, 0), []);
  assert.deepEqual(downsampleLttb(input, -5), []);
  assert.deepEqual(downsampleLttb(input, Number.NaN), []);
  assert.deepEqual(downsampleLttb(input, 1), [{ ts: 0, value: 10 }]);
  assert.deepEqual(downsampleLttb(input, 2), [
    { ts: 0, value: 10 },
    { ts: 2, value: 30 },
  ]);

  const passthrough = downsampleLttb(input, 10);
  assert.deepEqual(passthrough, input);
  assert.notEqual(passthrough, input);

  const withInvalid = [
    { ts: 0, value: 1 },
    { ts: Number.NaN, value: 999 },
    { ts: 1, value: Number.POSITIVE_INFINITY },
    { ts: 2, value: 5 },
  ];
  assert.deepEqual(downsampleLttb(withInvalid, 10), [
    { ts: 0, value: 1 },
    { ts: 2, value: 5 },
  ]);
});

test('downsampleLttb preserves endpoints, sharp spikes, and extra metadata properties', () => {
  const points = Array.from({ length: 100 }, (_, i) => ({
    ts: i * 1000,
    value: i === 42 ? 98 : 10,
    tag: `p-${i}`,
  }));

  const sampled = downsampleLttb(points, 12);
  assert.equal(sampled.length, 12);
  assert.equal(sampled[0]?.ts, 0);
  assert.equal(sampled[sampled.length - 1]?.ts, 99_000);
  assert.ok(sampled.some((p) => p.ts === 42_000 && p.value === 98 && p.tag === 'p-42'));
});

test('computeMrtgStats returns null fields on empty or non-finite input and computes exact stats', () => {
  assert.deepEqual(computeMrtgStats([]), {
    current: null,
    avg: null,
    p95: null,
    max: null,
    min: null,
  });
  assert.deepEqual(computeMrtgStats([Number.NaN, Number.POSITIVE_INFINITY]), {
    current: null,
    avg: null,
    p95: null,
    max: null,
    min: null,
  });

  const values = Array.from({ length: 20 }, (_, i) => i + 1);
  const stats = computeMrtgStats([...values, Number.NaN]);
  assert.equal(stats.current, 20);
  assert.equal(stats.min, 1);
  assert.equal(stats.max, 20);
  assert.equal(stats.avg, 10.5);
  assert.equal(stats.p95, 19);
});

test('WCAG_SERIES_DASH_PATTERNS provides distinct non-color stroke patterns', () => {
  assert.ok(WCAG_SERIES_DASH_PATTERNS.length >= 4);
  assert.equal(WCAG_SERIES_DASH_PATTERNS[0], '');
  assert.equal(new Set(WCAG_SERIES_DASH_PATTERNS).size, WCAG_SERIES_DASH_PATTERNS.length);
});
