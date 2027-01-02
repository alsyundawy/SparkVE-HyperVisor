import type { ReactNode } from 'react';

export type MetricTone = 'neutral' | 'info' | 'success' | 'warning' | 'danger' | 'accent';

const BORDER_CLASSES: Record<MetricTone, string> = {
  neutral: 'border-slate-200 dark:border-slate-800',
  info: 'border-cyan-200 dark:border-cyan-500/30',
  success: 'border-emerald-200 dark:border-emerald-500/30',
  warning: 'border-amber-200 dark:border-amber-500/35',
  danger: 'border-rose-200 dark:border-rose-500/35',
  accent: 'border-indigo-200 dark:border-indigo-500/30',
};

const ICON_CLASSES: Record<MetricTone, string> = {
  neutral: 'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-800 dark:text-slate-200 dark:border-slate-700',
  info: 'bg-cyan-50 text-cyan-800 border-cyan-200 dark:bg-cyan-950/50 dark:text-cyan-200 dark:border-cyan-500/30',
  success: 'bg-emerald-50 text-emerald-800 border-emerald-200 dark:bg-emerald-950/50 dark:text-emerald-200 dark:border-emerald-500/30',
  warning: 'bg-amber-50 text-amber-800 border-amber-200 dark:bg-amber-950/50 dark:text-amber-200 dark:border-amber-500/35',
  danger: 'bg-rose-50 text-rose-800 border-rose-200 dark:bg-rose-950/50 dark:text-rose-200 dark:border-rose-500/35',
  accent: 'bg-indigo-50 text-indigo-800 border-indigo-200 dark:bg-indigo-950/50 dark:text-indigo-200 dark:border-indigo-500/30',
};

const BADGE_CLASSES: Record<MetricTone, string> = {
  neutral: 'bg-slate-100 text-slate-700 border-slate-300 dark:bg-slate-800/80 dark:text-slate-200 dark:border-slate-600',
  info: 'bg-cyan-50 text-cyan-800 border-cyan-300 dark:bg-cyan-950/60 dark:text-cyan-200 dark:border-cyan-500/40',
  success: 'bg-emerald-50 text-emerald-800 border-emerald-300 dark:bg-emerald-950/60 dark:text-emerald-200 dark:border-emerald-500/40',
  warning: 'bg-amber-50 text-amber-800 border-amber-300 dark:bg-amber-950/60 dark:text-amber-200 dark:border-amber-500/40',
  danger: 'bg-rose-50 text-rose-800 border-rose-300 dark:bg-rose-950/60 dark:text-rose-200 dark:border-rose-500/40',
  accent: 'bg-indigo-50 text-indigo-800 border-indigo-300 dark:bg-indigo-950/60 dark:text-indigo-200 dark:border-indigo-500/40',
};

export interface MetricCardProps {
  label: string;
  value: string | number | null;
  emptyText?: string;
  subtext?: string;
  tone?: MetricTone;
  badge?: string;
  icon?: ReactNode;
  actions?: ReactNode;
  onClick?: () => void;
  className?: string;
}

export function MetricCard({
  label,
  value,
  emptyText = '—',
  subtext,
  tone = 'neutral',
  badge,
  icon,
  actions,
  onClick,
  className = '',
}: MetricCardProps) {
  const isEmpty = value === null || value === '';
  const displayValue = isEmpty ? emptyText : value;

  const baseClass = [
    'rounded-xl border bg-white dark:bg-[#121922] px-4 py-3.5 text-left min-w-0 transition-colors',
    BORDER_CLASSES[tone],
    className,
  ]
    .filter(Boolean)
    .join(' ');

  const content = (
    <div className="flex flex-col gap-2 min-w-0">
      <div className="flex items-start justify-between gap-2.5 min-w-0">
        <div className="flex items-center gap-2 min-w-0">
          {icon && (
            <span
              className={`w-7 h-7 rounded-lg border flex items-center justify-center shrink-0 ${ICON_CLASSES[tone]}`}
              aria-hidden="true"
            >
              {icon}
            </span>
          )}
          <span className="text-[11px] font-semibold tracking-wide text-slate-600 dark:text-slate-300 uppercase truncate">
            {label}
          </span>
        </div>
        {(badge || actions) && (
          <div className="flex flex-wrap items-center justify-end gap-1.5 shrink-0">
            {badge && (
              <span
                className={`inline-flex items-center rounded-md border px-1.5 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide whitespace-nowrap ${BADGE_CLASSES[tone]}`}
              >
                {badge}
              </span>
            )}
            {actions}
          </div>
        )}
      </div>

      <div
        className={`font-mono text-xl sm:text-2xl font-bold tracking-tight tabular-nums truncate ${
          isEmpty ? 'text-slate-500 dark:text-slate-400' : 'text-slate-900 dark:text-slate-50'
        }`}
      >
        {displayValue}
      </div>

      {subtext && (
        <p className="text-xs text-slate-600 dark:text-slate-400 leading-snug break-words tabular-nums">
          {subtext}
        </p>
      )}
    </div>
  );

  // Avoid nesting interactive action controls inside a button element.
  if (onClick && !actions) {
    return (
      <button
        type="button"
        onClick={onClick}
        className={`${baseClass} w-full hover:bg-slate-50 dark:hover:bg-[#17202c] focus-visible:outline-2 focus-visible:outline-indigo-600 cursor-pointer`}
      >
        {content}
      </button>
    );
  }

  return <div className={baseClass}>{content}</div>;
}
