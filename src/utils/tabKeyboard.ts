import type { KeyboardEvent } from 'react';

/**
 * Handles ArrowLeft, ArrowRight, Home, and End navigation on an ARIA tablist.
 * Updates the active tab and moves keyboard focus to the corresponding tab button.
 */
export function handleTabListKeyDown<T extends string>(
  event: KeyboardEvent<HTMLElement>,
  tabs: readonly T[],
  activeTab: T,
  onSelect: (tab: T) => void,
): void {
  if (tabs.length === 0) return;

  const currentIndex = tabs.indexOf(activeTab);
  const startIndex = currentIndex === -1 ? 0 : currentIndex;
  let nextIndex: number | null = null;

  switch (event.key) {
    case 'ArrowRight':
      nextIndex = (startIndex + 1) % tabs.length;
      break;
    case 'ArrowLeft':
      nextIndex = (startIndex - 1 + tabs.length) % tabs.length;
      break;
    case 'Home':
      nextIndex = 0;
      break;
    case 'End':
      nextIndex = tabs.length - 1;
      break;
    default:
      return;
  }

  event.preventDefault();
  const nextTab = tabs[nextIndex];
  if (nextTab === undefined) return;
  onSelect(nextTab);

  const tabElements = event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]');
  tabElements[nextIndex]?.focus();
}
