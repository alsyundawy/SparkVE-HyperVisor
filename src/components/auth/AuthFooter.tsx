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
    label: 'LinkedIn (@alsyundawy)',
    href: 'https://linkedin.com/in/alsyundawy',
    icon: 'fa-brands fa-linkedin-in',
    title: 'LinkedIn @alsyundawy',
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
  return (
    <footer className="relative z-10 w-full mt-auto border-t border-indigo-300/15 bg-[#060a14]/72 backdrop-blur-md">
      <div className="max-w-6xl mx-auto px-4 sm:px-6 lg:px-10 py-4 flex flex-col md:flex-row items-center justify-between gap-4">
        {/* Maintainer Identity & Copyright */}
        <div className="text-center md:text-left space-y-1 min-w-0">
          <p className="text-xs text-slate-200/95 leading-snug break-words">
            &copy; {new Date().getFullYear()}{' '}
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
          <div className="flex flex-wrap items-center justify-center md:justify-start gap-x-2.5 gap-y-0.5 text-[11px] font-mono text-slate-400">
            <span>SparkVE-HyperVisor {APP_VERSION_LABEL}</span>
            <span aria-hidden="true" className="text-slate-600">&middot;</span>
            <a
              href="https://github.com/alsyundawy/SparkVE-HyperVisor"
              target="_blank"
              rel="noopener noreferrer"
              className="hover:text-slate-200 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/60 rounded"
            >
              Source
            </a>
            <span aria-hidden="true" className="text-slate-600">&middot;</span>
            <a
              href="https://github.com/alsyundawy/SparkVE-HyperVisor/releases"
              target="_blank"
              rel="noopener noreferrer"
              className="hover:text-slate-200 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/60 rounded"
            >
              Releases
            </a>
          </div>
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
