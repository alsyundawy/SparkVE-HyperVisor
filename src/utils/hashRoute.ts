import type { NavSection } from '../types/sparkve';

/** Parses a window.location.hash string into a validated NavSection, falling back to 'overview'. */
export function parseHashSection(hash: string, validSections: readonly NavSection[]): NavSection {
  const cleaned = hash.replace(/^#\/?/, '').trim().toLowerCase() as NavSection;
  return validSections.includes(cleaned) ? cleaned : 'overview';
}

/** Updates the browser URL hash without triggering a full page reload. */
export function writeHashSection(section: NavSection): void {
  const next = `#${section}`;
  if (window.location.hash !== next) {
    window.history.replaceState(null, '', next);
  }
}
