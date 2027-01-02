import { CheckCircle2, AlertTriangle, XCircle, PauseCircle, ArrowRightLeft } from 'lucide-react';

interface StatusTextProps {
  status: string;
  label?: string;
}

export function StatusText({ status, label }: StatusTextProps) {
  const s = status.toLowerCase();
  const display = label ?? status.charAt(0).toUpperCase() + status.slice(1);

  if (['running', 'online', 'up', 'verified', 'success', 'active', 'started'].includes(s)) {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs font-medium text-emerald-700 dark:text-emerald-400 whitespace-nowrap">
        <CheckCircle2 className="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
        {display}
      </span>
    );
  }
  if (['maintenance', 'warning', 'standby', 'pending'].includes(s)) {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs font-medium text-amber-700 dark:text-amber-400 whitespace-nowrap">
        <AlertTriangle className="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
        {display}
      </span>
    );
  }
  if (['paused', 'ignored', 'configured', 'scheduled'].includes(s)) {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-600 dark:text-slate-400 whitespace-nowrap">
        <PauseCircle className="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
        {display}
      </span>
    );
  }
  if (['migrating', 'in-progress'].includes(s)) {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs font-medium text-blue-700 dark:text-blue-400 whitespace-nowrap">
        <ArrowRightLeft className="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
        {display}
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1.5 text-xs font-medium text-rose-700 dark:text-rose-400 whitespace-nowrap">
      <XCircle className="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
      {display}
    </span>
  );
}
