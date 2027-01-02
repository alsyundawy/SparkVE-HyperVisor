import { APP_VERSION_LABEL } from '../../utils/version';

interface SocialLink {
  label: string;
  href: string;
  icon: string;
  title: string;
}

const SOCIAL_LINKS: SocialLink[] = [
  {
    label: 'ALSYUNDAWY IT SOLUTION Website',
    href: 'https://alsyundawy.com',
    icon: 'fa-solid fa-globe',
    title: 'alsyundawy.com',
  },
  {
    label: 'GitHub (@alsyundawy)',
    href: 'https://github.com/alsyundawy',
    icon: 'fa-brands fa-github',
    title: 'GitHub @alsyundawy',
  },
  {
    label: 'WhatsApp (@alsyundawy)',
    href: 'https://wa.me/alsyundawy',
    icon: 'fa-brands fa-whatsapp',
    title: 'WhatsApp @alsyundawy',
  },
  {
    label: 'X / Twitter (@alsyundawy)',
    href: 'https://x.com/alsyundawy',
    icon: 'fa-brands fa-x-twitter',
    title: 'X @alsyundawy',
  },
  {
    label: 'Instagram (@alsyundawy)',
    href: 'https://instagram.com/alsyundawy',
    icon: 'fa-brands fa-instagram',
    title: 'Instagram @alsyundawy',
  },
  {
    label: 'YouTube (@alsyundawy)',
    href: 'https://youtube.com/@alsyundawy',
    icon: 'fa-brands fa-youtube',
    title: 'YouTube @alsyundawy',
  },
  {
    label: 'Telegram (@alsyundawy)',
    href: 'https://t.me/alsyundawy',
    icon: 'fa-brands fa-telegram',
    title: 'Telegram @alsyundawy',
  },
  {
    label: 'Facebook (@alsyundawy)',
    href: 'https://facebook.com/alsyundawy',
    icon: 'fa-brands fa-facebook-f',
    title: 'Facebook @alsyundawy',
  },
];

export function AuthFooter() {
  const currentYear = new Date().getFullYear();
  const yearLabel = currentYear > 2026 ? `2026 - ${currentYear}` : '2026';

  return (
    <footer className="relative z-10 w-full mt-auto border-t border-indigo-300/15 bg-[#060a14]/72 backdrop-blur-md">
      <div className="max-w-6xl mx-auto px-4 sm:px-6 lg:px-10 py-4 flex flex-col md:flex-row items-center justify-between gap-4">
        {/* Maintainer Identity & Copyleft */}
        <div className="text-center md:text-left space-y-1 min-w-0">
          <p className="text-xs text-slate-200/95 leading-snug break-words">
            <span className="inline-flex items-center gap-1 align-middle" title="Copyleft">
              <svg
                viewBox="0 0 16 16"
                className="w-3.5 h-3.5 inline-block text-slate-300 shrink-0"
                role="img"
                aria-label="Copyleft"
                fill="none"
              >
                <circle cx="8" cy="8" r="6.75" stroke="currentColor" strokeWidth="1.25" />
                <path
                  d="M6.1 5.75A3.25 3.25 0 1 1 6.1 10.25"
                  stroke="currentColor"
                  strokeWidth="1.3"
                  strokeLinecap="round"
                />
              </svg>
              <span>Copyleft {yearLabel}</span>
            </span>{' '}
            <a
              href="https://github.com/alsyundawy"
              target="_blank"
              rel="noopener noreferrer"
              className="font-semibold text-white hover:text-cyan-300 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/60 rounded"
            >
              HARRY DERTIN SUTISNA ALSYUNDAWY
            </a>{' '}
            <span className="text-slate-400">(@alsyundawy)</span>
            <span className="mx-1.5 text-slate-600" aria-hidden="true">&middot;</span>
            <a
              href="https://alsyundawy.com"
              target="_blank"
              rel="noopener noreferrer"
              className="text-cyan-300/90 hover:text-cyan-200 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/60 rounded"
            >
              ALSYUNDAWY IT SOLUTION
            </a>
          </p>
          <p className="text-[11px] font-mono text-slate-400">
            SparkVE-HyperVisor {APP_VERSION_LABEL}
          </p>
        </div>

        {/* Social Media Links (@alsyundawy) */}
        <nav aria-label="Maintainer social links" className="flex flex-wrap items-center justify-center gap-1.5">
          {SOCIAL_LINKS.map((item) => (
            <a
              key={item.href}
              href={item.href}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={item.label}
              title={item.title}
              className="w-8 h-8 rounded-lg border border-indigo-300/20 bg-[#0d1426]/80 text-slate-300 hover:text-cyan-200 hover:border-cyan-400/50 hover:bg-indigo-500/15 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/60 flex items-center justify-center transition-colors"
            >
              <i className={`${item.icon} text-xs`} aria-hidden="true" />
            </a>
          ))}
        </nav>
      </div>
    </footer>
  );
}
