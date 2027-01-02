import { APP_VERSION } from '../utils/version';

export function DashboardFooter() {
  const currentYear = new Date().getFullYear();
  const yearLabel = currentYear > 2026 ? `2026-${currentYear}` : '2026';

  return (
    <footer
      aria-label="SparkVE-HyperVisor footprint"
      className="mt-8 pt-3.5 pb-2 border-t border-slate-200/80 dark:border-slate-800/80 text-center select-none"
    >
      <p className="text-[10px] font-semibold uppercase tracking-[0.1em] text-slate-600 dark:text-slate-400 leading-relaxed text-center">
        SPARKVE-HYPERVISOR - ENTERPRISE VIRTUALIZATION CONTROL PLANE VERSION {APP_VERSION}
      </p>
      <p className="mt-0.5 text-[10px] font-mono uppercase tracking-[0.05em] text-slate-500 dark:text-slate-400 leading-relaxed text-center">
        HARRY DERTIN SUTISNA ALSYUNDAWY | ALSYUNDAWY IT SOLUTION | COPYLEFT {yearLabel}. ALL LEFTS RESERVED.
      </p>
    </footer>
  );
}
