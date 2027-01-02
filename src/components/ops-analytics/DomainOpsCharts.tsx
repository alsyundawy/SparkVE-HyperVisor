import { useMemo } from 'react';
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { WCAG_SERIES_DASH_PATTERNS, downsampleLttb } from '../../utils/lttb';
import type { OpsWindow } from '../../utils/ops-analytics/contract';
import type { DomainMetricBundle } from '../../utils/ops-analytics/domain-helpers';

const CHART_LTTB_THRESHOLD = 180;
const SERIES_COLORS = ['#4f46e5', '#0891b2', '#059669', '#7c3aed', '#d97706'] as const;

interface ChartPoint {
  ts: number;
  time: string;
  value: number;
}

function formatBucketTime(ts: number, windowKey: OpsWindow): string {
  const date = new Date(ts);
  if (windowKey === '1h' || windowKey === '24h') {
    return date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  }
  return date.toLocaleDateString([], { month: 'short', day: 'numeric' });
}

function formatStat(val: number | null, unit: string): string {
  if (val === null || !Number.isFinite(val)) return '—';
  const decimals = Math.abs(val) >= 100 ? 1 : 2;
  const formatted = Number.isInteger(val) ? String(val) : val.toFixed(decimals);
  return unit ? `${formatted}${unit === '%' ? '%' : ` ${unit}`}` : formatted;
}

function formatMetricTitle(metric: string): string {
  return metric
    .replace(/[_-]+/g, ' ')
    .replace(/\b\w/g, (char) => char.toUpperCase());
}

export interface DomainSeriesAreaChartProps {
  bundle: DomainMetricBundle;
  index: number;
  windowKey: OpsWindow;
  dark: boolean;
}

export function DomainSeriesAreaChart({
  bundle,
  index,
  windowKey,
  dark,
}: DomainSeriesAreaChartProps) {
  const chartData = useMemo<ChartPoint[]>(() => {
    const finite: ChartPoint[] = [];
    for (const point of bundle.points) {
      if (point.value === null || !Number.isFinite(point.value)) continue;
      finite.push({
        ts: point.ts,
        time: formatBucketTime(point.ts, windowKey),
        value: point.value,
      });
    }
    return downsampleLttb(finite, CHART_LTTB_THRESHOLD);
  }, [bundle.points, windowKey]);

  const color = SERIES_COLORS[index % SERIES_COLORS.length];
  const dashPattern = WCAG_SERIES_DASH_PATTERNS[index % WCAG_SERIES_DASH_PATTERNS.length];
  const isPercent = bundle.unit === '%';
  const gridColor = dark ? '#1e293b' : '#e2e8f0';
  const axisColor = dark ? '#94a3b8' : '#64748b';
  const tooltipBg = dark ? '#0f172a' : '#ffffff';
  const tooltipBorder = dark ? '#334155' : '#cbd5e1';

  return (
    <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0 space-y-3">
      <div className="space-y-1.5 min-w-0">
        <div className="flex flex-wrap items-center justify-between gap-2 min-w-0">
          <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
            {formatMetricTitle(bundle.metric)}
          </h3>
          <span className="text-[10px] font-mono text-slate-500 dark:text-slate-400 whitespace-nowrap">
            LTTB {chartData.length}/{bundle.stats.observedCount} pts
            {bundle.stats.nullCount > 0 ? ` · ${bundle.stats.nullCount} null` : ''}
            {dashPattern ? ` · dash ${dashPattern}` : ' · solid'}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 pt-1 border-t border-slate-100 dark:border-slate-800/80 text-[11px] font-mono tabular-nums text-slate-600 dark:text-slate-300">
          <span>Cur {formatStat(bundle.stats.current, bundle.unit)}</span>
          <span>Avg {formatStat(bundle.stats.avg, bundle.unit)}</span>
          <span>P95 {formatStat(bundle.stats.p95, bundle.unit)}</span>
          <span>Max {formatStat(bundle.stats.max, bundle.unit)}</span>
          <span>Min {formatStat(bundle.stats.min, bundle.unit)}</span>
        </div>
      </div>

      <div className="h-[240px] min-h-[240px] w-full min-w-0">
        {chartData.length === 0 ? (
          <div
            role="status"
            className="h-full flex items-center justify-center rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-4 text-center text-xs text-slate-500 dark:text-slate-400"
          >
            No finite observations recorded for {bundle.metric} ({bundle.stats.nullCount} null samples).
          </div>
        ) : (
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart data={chartData} margin={{ top: 4, right: 28, left: -8, bottom: 0 }}>
              <CartesianGrid strokeDasharray="3 3" stroke={gridColor} vertical={false} />
              <XAxis
                dataKey="time"
                stroke={axisColor}
                minTickGap={24}
                tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }}
              />
              <YAxis
                domain={isPercent ? [0, 100] : ['auto', 'auto']}
                stroke={axisColor}
                tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }}
                unit={isPercent ? '%' : undefined}
              />
              <Tooltip
                contentStyle={{
                  backgroundColor: tooltipBg,
                  borderColor: tooltipBorder,
                  borderRadius: '8px',
                  fontSize: '12px',
                  fontFamily: 'JetBrains Mono',
                }}
              />
              <Area
                type="monotone"
                dataKey="value"
                name={bundle.unit ? `${bundle.metric} (${bundle.unit})` : bundle.metric}
                stroke={color}
                strokeDasharray={dashPattern}
                fill={color}
                fillOpacity={0.14}
                strokeWidth={2}
                connectNulls={false}
                isAnimationActive={false}
              />
            </AreaChart>
          </ResponsiveContainer>
        )}
      </div>
    </section>
  );
}

export interface DomainSeverityBarChartProps {
  critical: number;
  warning: number;
  info: number;
  dark: boolean;
}

export function DomainSeverityBarChart({
  critical,
  warning,
  info,
  dark,
}: DomainSeverityBarChartProps) {
  const data = useMemo(
    () => [
      { severity: 'Critical', count: critical },
      { severity: 'Warning', count: warning },
      { severity: 'Info', count: info },
    ],
    [critical, warning, info],
  );
  const gridColor = dark ? '#1e293b' : '#e2e8f0';
  const axisColor = dark ? '#94a3b8' : '#64748b';
  const tooltipBg = dark ? '#0f172a' : '#ffffff';
  const tooltipBorder = dark ? '#334155' : '#cbd5e1';
  const dashPattern = WCAG_SERIES_DASH_PATTERNS[1];

  return (
    <div className="h-[240px] min-h-[240px] w-full min-w-0">
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} margin={{ top: 8, right: 16, left: -12, bottom: 0 }}>
          <CartesianGrid strokeDasharray="3 3" stroke={gridColor} vertical={false} />
          <XAxis dataKey="severity" stroke={axisColor} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} />
          <YAxis allowDecimals={false} stroke={axisColor} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} />
          <Tooltip
            contentStyle={{
              backgroundColor: tooltipBg,
              borderColor: tooltipBorder,
              borderRadius: '8px',
              fontSize: '12px',
              fontFamily: 'JetBrains Mono',
            }}
          />
          <Bar
            dataKey="count"
            name="Findings"
            fill="#4f46e5"
            stroke="#312e81"
            strokeDasharray={dashPattern}
            radius={[4, 4, 0, 0]}
            isAnimationActive={false}
          />
        </BarChart>
      </ResponsiveContainer>
    </div>
  );
}

export default DomainSeriesAreaChart;
