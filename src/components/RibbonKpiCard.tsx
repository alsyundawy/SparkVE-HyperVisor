import type { ReactNode } from 'react';

export type RibbonTone = 'blue' | 'emerald' | 'amber' | 'violet' | 'cyan' | 'rose' | 'slate';

const BADGE_CLASSES: Record<RibbonTone, string> = {
  blue: 'bg-indigo-50 text-indigo-700 border-indigo-200 dark:bg-indigo-950/60 dark:text-indigo-200 dark:border-indigo-500/35',
  emerald: 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/60 dark:text-emerald-200 dark:border-emerald-500/35',
  amber: 'bg-amber-50 text-amber-800 border-amber-200 dark:bg-amber-950/60 dark:text-amber-200 dark:border-amber-500/35',
  violet: 'bg-violet-50 text-violet-700 border-violet-200 dark:bg-violet-950/60 dark:text-violet-200 dark:border-violet-500/35',
  cyan: 'bg-cyan-50 text-cyan-800 border-cyan-200 dark:bg-cyan-950/60 dark:text-cyan-200 dark:border-cyan-500/35',
  rose: 'bg-rose-50 text-rose-700 border-rose-200 dark:bg-rose-950/60 dark:text-rose-200 dark:border-rose-500/35',
  slate: 'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-800/80 dark:text-slate-200 dark:border-slate-600/60',
};

const TOP_ACCENT_CLASSES: Record<RibbonTone, string> = {
  blue: 'bg-indigo-600 dark:bg-indigo-500',
  emerald: 'bg-emerald-600 dark:bg-emerald-500',
  amber: 'bg-amber-500 dark:bg-amber-400',
  violet: 'bg-violet-600 dark:bg-violet-500',
  cyan: 'bg-cyan-600 dark:bg-cyan-500',
  rose: 'bg-rose-600 dark:bg-rose-500',
  slate: 'bg-slate-400 dark:bg-slate-500',
};

const CARD_BORDER_CLASSES: Record<RibbonTone, string> = {
  blue: 'border-slate-200/90 dark:border-slate-800 hover:border-indigo-300 dark:hover:border-indigo-500/45',
  emerald: 'border-slate-200/90 dark:border-slate-800 hover:border-emerald-300 dark:hover:border-emerald-500/45',
  amber: 'border-slate-200/90 dark:border-slate-800 hover:border-amber-300 dark:hover:border-amber-500/45',
  violet: 'border-slate-200/90 dark:border-slate-800 hover:border-violet-300 dark:hover:border-violet-500/45',
  cyan: 'border-slate-200/90 dark:border-slate-800 hover:border-cyan-300 dark:hover:border-cyan-500/45',
  rose: 'border-slate-200/90 dark:border-slate-800 hover:border-rose-300 dark:hover:border-rose-500/45',
  slate: 'border-slate-200/90 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-600',
};

const ICON_BG_CLASSES: Record<RibbonTone, string> = {
  blue: 'bg-indigo-50 text-indigo-700 border-indigo-200/80 dark:bg-indigo-950/50 dark:text-indigo-200 dark:border-indigo-500/30',
  emerald: 'bg-emerald-50 text-emerald-700 border-emerald-200/80 dark:bg-emerald-950/50 dark:text-emerald-200 dark:border-emerald-500/30',
  amber: 'bg-amber-50 text-amber-800 border-amber-200/80 dark:bg-amber-950/50 dark:text-amber-200 dark:border-amber-500/30',
  violet: 'bg-violet-50 text-violet-700 border-violet-200/80 dark:bg-violet-950/50 dark:text-violet-200 dark:border-violet-500/30',
  cyan: 'bg-cyan-50 text-cyan-800 border-cyan-200/80 dark:bg-cyan-950/50 dark:text-cyan-200 dark:border-cyan-500/30',
  rose: 'bg-rose-50 text-rose-700 border-rose-200/80 dark:bg-rose-950/50 dark:text-rose-200 dark:border-rose-500/30',
  slate: 'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-800 dark:text-slate-200 dark:border-slate-700',
};

interface RibbonKpiCardProps {
  label: string;
  value: string | number;
  subtext: string;
  ribbon: string;
  tone?: RibbonTone;
  icon: ReactNode;
  onClick?: () => void;
}

export function RibbonKpiCard({
  label,
  value,
  subtext,
  ribbon,
  tone = 'blue',
  icon,
  onClick,
}: RibbonKpiCardProps) {
  const inner = (
    <>
      <span
        aria-hidden="true"
        className={`pointer-events-none absolute inset-x-0 top-0 h-[2px] ${TOP_ACCENT_CLASSES[tone]}`}
      />
      <div className="flex items-start justify-between gap-2.5 min-w-0">
        <div className="flex items-center gap-2 min-w-0">
          <div
            className={`w-8 h-8 rounded-lg border flex items-center justify-center shrink-0 ${ICON_BG_CLASSES[tone]}`}
            aria-hidden="true"
          >
            {icon}
          </div>
          <div className="text-[11px] font-semibold tracking-wide text-slate-600 dark:text-slate-400 uppercase truncate">
            {label}
          </div>
        </div>
        <span
          className={`inline-flex items-center shrink-0 rounded-md border px-1.5 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide whitespace-nowrap ${BADGE_CLASSES[tone]}`}
        >
          {ribbon}
        </span>
      </div>
      <div className="mt-3 font-mono text-2xl font-bold tracking-tight tabular-nums text-slate-900 dark:text-slate-50 truncate">
        {value}
      </div>
      <div className="mt-1.5 text-xs text-slate-600 dark:text-slate-400 truncate tabular-nums">
        {subtext}
      </div>
    </>
  );

  const baseClass = `relative overflow-hidden rounded-xl border bg-white dark:bg-[#121922] px-4 py-3.5 text-left transition-colors min-w-0 ${CARD_BORDER_CLASSES[tone]}`;

  if (onClick) {
    return (
      <button
        type="button"
        onClick={onClick}
        className={`${baseClass} w-full hover:bg-slate-50/80 dark:hover:bg-[#17202c] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600 cursor-pointer`}
      >
        {inner}
      </button>
    );
  }

  return <div className={baseClass}>{inner}</div>;
}

interface RibbonBannerProps {
  title: string;
  subtitle: string;
  ribbon: string;
  tone?: RibbonTone;
  icon: ReactNode;
  actions?: ReactNode;
}

export function RibbonBanner({
  title,
  subtitle,
  ribbon,
  tone = 'blue',
  icon,
  actions,
}: RibbonBannerProps) {
  return (
    <section
      className="relative overflow-hidden rounded-xl border border-slate-200/90 dark:border-slate-800 bg-white dark:bg-[#121922] px-4 py-4 sm:px-6 sm:py-4.5 min-w-0"
    >
      <span
        aria-hidden="true"
        className={`pointer-events-none absolute inset-x-0 top-0 h-[2px] ${TOP_ACCENT_CLASSES[tone]}`}
      />
      <div className="flex flex-wrap items-center justify-between gap-4 min-w-0">
        <div className="flex items-start gap-3.5 min-w-0">
          <div
            className={`w-10 h-10 rounded-lg border flex items-center justify-center shrink-0 mt-0.5 ${ICON_BG_CLASSES[tone]}`}
            aria-hidden="true"
          >
            {icon}
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2 min-w-0">
              <h1 className="text-lg sm:text-xl font-bold text-slate-900 dark:text-slate-50 break-words">
                {title}
              </h1>
              <span
                className={`inline-flex items-center rounded-md border px-2 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide whitespace-nowrap ${BADGE_CLASSES[tone]}`}
              >
                {ribbon}
              </span>
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-400 mt-0.5 break-words">
              {subtitle}
            </p>
          </div>
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2 shrink-0 min-w-0">{actions}</div>}
      </div>
    </section>
  );
}
