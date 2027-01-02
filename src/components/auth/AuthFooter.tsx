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
  const yearLabel = currentYear > 2026 ? `2026-${currentYear}` : '2026';

  return (
    <footer className="relative z-10 w-full mt-auto border-t border-indigo-300/15 bg-[#060a14]/75 backdrop-blur-md">
      <div className="w-full px-4 sm:px-6 py-3.5 sm:py-4 flex flex-col lg:flex-row items-center justify-between gap-4">
        {/* Two-line structured brand & copyleft notice */}
        <div className="w-full lg:w-auto text-center lg:text-left space-y-1.5 min-w-0">
          <div className="flex flex-wrap items-center justify-center lg:justify-start gap-2">
            <p className="font-display text-[11px] sm:text-xs font-semibold uppercase tracking-[0.14em] text-slate-100 leading-snug">
              SPARKVE-HYPERVISOR - ENTERPRISE VIRTUALIZATION CONTROL PLANE
            </p>
            <span className="px-1.5 py-0.5 rounded text-[10px] font-mono font-semibold bg-indigo-500/15 border border-indigo-400/25 text-cyan-200 whitespace-nowrap">
              {APP_VERSION_LABEL}
            </span>
          </div>

          <p className="text-[10px] xl:text-[11px] font-mono uppercase tracking-[0.06em] text-slate-400 leading-relaxed flex flex-wrap items-center justify-center lg:justify-start gap-x-2 gap-y-0.5">
            <a
              href="https://github.com/alsyundawy"
              target="_blank"
              rel="noopener noreferrer"
              className="text-slate-200 hover:text-cyan-300 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/60 rounded"
            >
              HARRY DERTIN SUTISNA ALSYUNDAWY
            </a>
            <span aria-hidden="true" className="text-slate-600">|</span>
            <a
              href="https://alsyundawy.com"
              target="_blank"
              rel="noopener noreferrer"
              className="text-cyan-300/90 hover:text-cyan-200 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/60 rounded"
            >
              ALSYUNDAWY IT SOLUTION
            </a>
            <span aria-hidden="true" className="text-slate-600">|</span>
            <span className="inline-flex items-center gap-1 text-slate-300">
              <span>COPYLEFT</span>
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
              <span>{yearLabel}. ALL LEFTS RESERVED.</span>
            </span>
          </p>
        </div>

        {/* Social Media Links (@alsyundawy) */}
        <nav aria-label="Maintainer social links" className="flex flex-wrap lg:flex-nowrap items-center justify-center lg:justify-end lg:ml-auto gap-1.5 shrink-0">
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
