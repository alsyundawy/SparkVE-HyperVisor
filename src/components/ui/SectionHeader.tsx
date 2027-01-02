import type { ReactNode } from 'react';

export type SectionHeaderTone = 'neutral' | 'info' | 'success' | 'warning' | 'danger' | 'accent';
export type HeadingLevel = 'h1' | 'h2' | 'h3';

const ICON_CLASSES: Record<SectionHeaderTone, string> = {
  neutral: 'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-800 dark:text-slate-200 dark:border-slate-700',
  info: 'bg-cyan-50 text-cyan-800 border-cyan-200 dark:bg-cyan-950/50 dark:text-cyan-200 dark:border-cyan-500/30',
  success: 'bg-emerald-50 text-emerald-800 border-emerald-200 dark:bg-emerald-950/50 dark:text-emerald-200 dark:border-emerald-500/30',
  warning: 'bg-amber-50 text-amber-800 border-amber-200 dark:bg-amber-950/50 dark:text-amber-200 dark:border-amber-500/35',
  danger: 'bg-rose-50 text-rose-800 border-rose-200 dark:bg-rose-950/50 dark:text-rose-200 dark:border-rose-500/35',
  accent: 'bg-indigo-50 text-indigo-800 border-indigo-200 dark:bg-indigo-950/50 dark:text-indigo-200 dark:border-indigo-500/30',
};

const BADGE_CLASSES: Record<SectionHeaderTone, string> = {
  neutral: 'bg-slate-100 text-slate-700 border-slate-300 dark:bg-slate-800/80 dark:text-slate-200 dark:border-slate-600',
  info: 'bg-cyan-50 text-cyan-800 border-cyan-300 dark:bg-cyan-950/60 dark:text-cyan-200 dark:border-cyan-500/40',
  success: 'bg-emerald-50 text-emerald-800 border-emerald-300 dark:bg-emerald-950/60 dark:text-emerald-200 dark:border-emerald-500/40',
  warning: 'bg-amber-50 text-amber-800 border-amber-300 dark:bg-amber-950/60 dark:text-amber-200 dark:border-amber-500/40',
  danger: 'bg-rose-50 text-rose-800 border-rose-300 dark:bg-rose-950/60 dark:text-rose-200 dark:border-rose-500/40',
  accent: 'bg-indigo-50 text-indigo-800 border-indigo-300 dark:bg-indigo-950/60 dark:text-indigo-200 dark:border-indigo-500/40',
};

export interface SectionHeaderProps {
  title: string;
  subtitle?: string;
  badge?: string;
  tone?: SectionHeaderTone;
  icon?: ReactNode;
  actions?: ReactNode;
  as?: HeadingLevel;
  bordered?: boolean;
  className?: string;
}

export function SectionHeader({
  title,
  subtitle,
  badge,
  tone = 'neutral',
  icon,
  actions,
  as = 'h2',
  bordered = false,
  className = '',
}: SectionHeaderProps) {
  const HeadingTag = as;
  const headingSizeClass =
    as === 'h1'
      ? 'text-lg sm:text-xl font-bold text-slate-900 dark:text-slate-50'
      : as === 'h3'
        ? 'text-xs sm:text-sm font-semibold text-slate-900 dark:text-slate-100'
        : 'text-sm sm:text-base font-bold text-slate-900 dark:text-slate-100';

  const wrapperClass = [
    'flex flex-wrap items-start justify-between gap-3 min-w-0',
    bordered ? 'pb-3 border-b border-slate-200 dark:border-slate-800' : '',
    className,
  ]
    .filter(Boolean)
    .join(' ');

  return (
    <div className={wrapperClass}>
      <div className="flex items-start gap-3 min-w-0">
        {icon && (
          <div
            className={`w-9 h-9 rounded-lg border flex items-center justify-center shrink-0 mt-0.5 ${ICON_CLASSES[tone]}`}
            aria-hidden="true"
          >
            {icon}
          </div>
        )}
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2 min-w-0">
            <HeadingTag className={`${headingSizeClass} break-words`}>{title}</HeadingTag>
            {badge && (
              <span
                className={`inline-flex items-center rounded-md border px-2 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide whitespace-nowrap ${BADGE_CLASSES[tone]}`}
              >
                {badge}
              </span>
            )}
          </div>
          {subtitle && (
            <p className="text-xs text-slate-600 dark:text-slate-400 mt-0.5 leading-relaxed break-words">
              {subtitle}
            </p>
          )}
        </div>
      </div>
      {actions && (
        <div className="flex flex-wrap items-center gap-2 shrink-0 min-w-0">{actions}</div>
      )}
    </div>
  );
}
