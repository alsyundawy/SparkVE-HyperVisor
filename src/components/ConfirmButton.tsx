import { useEffect, useState } from 'react';
import { Trash2 } from 'lucide-react';

interface ConfirmButtonProps {
  onConfirm: () => void;
  ariaLabel: string;
  title?: string;
  disabled?: boolean;
  confirmLabel?: string;
  className?: string;
}

/**
 * Accessible two-step inline confirmation button for destructive actions.
 * First click arms confirmation for 4 seconds; second click executes onConfirm.
 */
export function ConfirmButton({
  onConfirm,
  ariaLabel,
  title = 'Delete',
  disabled = false,
  confirmLabel = 'Confirm?',
  className = 'p-1.5 rounded hover:bg-rose-100 dark:hover:bg-rose-950/60 text-rose-600 dark:text-rose-400 disabled:opacity-35 cursor-pointer',
}: ConfirmButtonProps) {
  const [armed, setArmed] = useState(false);

  useEffect(() => {
    if (!armed) return;
    const timer = window.setTimeout(() => setArmed(false), 4000);
    return () => window.clearTimeout(timer);
  }, [armed]);

  if (armed) {
    return (
      <button
        type="button"
        disabled={disabled}
        aria-label={`Confirm ${ariaLabel}`}
        onBlur={() => setArmed(false)}
        onKeyDown={(e) => {
          if (e.key === 'Escape') setArmed(false);
        }}
        onClick={() => {
          setArmed(false);
          onConfirm();
        }}
        className="px-2 py-1 text-[10px] font-semibold rounded bg-rose-600 hover:bg-rose-700 text-white whitespace-nowrap cursor-pointer disabled:opacity-35"
      >
        {confirmLabel}
      </button>
    );
  }

  return (
    <button
      type="button"
      disabled={disabled}
      aria-label={ariaLabel}
      title={title}
      onClick={() => setArmed(true)}
      className={className}
    >
      <Trash2 className="w-3.5 h-3.5" aria-hidden="true" />
    </button>
  );
}
