import { useEffect, useState } from 'react';
import { Clock } from 'lucide-react';

export function LiveClock() {
  const [clockLabel, setClockLabel] = useState(() =>
    new Date().toLocaleTimeString([], { hour12: false }),
  );

  useEffect(() => {
    const id = window.setInterval(() => {
      setClockLabel(new Date().toLocaleTimeString([], { hour12: false }));
    }, 1000);
    return () => window.clearInterval(id);
  }, []);

  return (
    <span className="hidden xl:inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-mono tabular-nums rounded-md border border-slate-200 dark:border-slate-700 bg-slate-100 dark:bg-[#121922] text-slate-700 dark:text-slate-300">
      <Clock className="w-3 h-3 text-blue-500" aria-hidden="true" />
      {clockLabel}
    </span>
  );
}
