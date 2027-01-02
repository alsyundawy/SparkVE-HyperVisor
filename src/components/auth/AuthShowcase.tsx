import { useId } from 'react';
import { Boxes, Cpu, Database, Hexagon, ShieldCheck } from 'lucide-react';
import { APP_VERSION_LABEL } from '../../utils/version';

interface FeatureItem {
  title: string;
  desc: string;
  icon: typeof Boxes;
  iconBg: string;
  iconColor: string;
  hoverBorder: string;
}

const FEATURES: FeatureItem[] = [
  {
    title: 'Docker Orchestrator',
    desc: 'Container lifecycle templates, Swarm planning, and service inspection.',
    icon: Boxes,
    iconBg: 'bg-sky-500/12 ring-sky-400/30',
    iconColor: 'text-sky-400',
    hoverBorder: 'hover:border-sky-400/45',
  },
  {
    title: 'Kubernetes Engine',
    desc: 'Control-plane and worker profiles with kubeconfig generation.',
    icon: Hexagon,
    iconBg: 'bg-blue-500/14 ring-blue-400/35',
    iconColor: 'text-blue-400',
    hoverBorder: 'hover:border-blue-400/45',
  },
  {
    title: 'Ceph Distributed Storage',
    desc: 'Monitor, OSD, and RBD pool telemetry with replica controls.',
    icon: Database,
    iconBg: 'bg-indigo-500/14 ring-indigo-400/35',
    iconColor: 'text-indigo-300',
    hoverBorder: 'hover:border-indigo-400/45',
  },
  {
    title: 'KVM & Live Migration',
    desc: 'QEMU/KVM q35 virtualization, VMware v2v, and Proxmox VMA import.',
    icon: Cpu,
    iconBg: 'bg-cyan-500/12 ring-cyan-400/30',
    iconColor: 'text-cyan-300',
    hoverBorder: 'hover:border-cyan-400/45',
  },
];

export function SparkVEWaveBackdrop() {
  return (
    <svg
      data-sparkve-waves="true"
      aria-hidden="true"
      viewBox="0 0 1440 900"
      preserveAspectRatio="xMidYMid slice"
      className="pointer-events-none fixed inset-0 w-full h-full opacity-55"
      fill="none"
    >
      <defs>
        <linearGradient id="sv-wave-a" x1="0" y1="0" x2="1440" y2="900" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#3b82f6" stopOpacity="0.45" />
          <stop offset="50%" stopColor="#6366f1" stopOpacity="0.28" />
          <stop offset="100%" stopColor="#06b6d4" stopOpacity="0.35" />
        </linearGradient>
        <linearGradient id="sv-wave-b" x1="1440" y1="0" x2="0" y2="900" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#4f46e5" stopOpacity="0.35" />
          <stop offset="55%" stopColor="#2563eb" stopOpacity="0.22" />
          <stop offset="100%" stopColor="#10b981" stopOpacity="0.18" />
        </linearGradient>
      </defs>
      {/* Subtle dotted wave contours inspired by enterprise telemetry surfaces */}
      <g stroke="url(#sv-wave-a)" strokeWidth="1" strokeDasharray="2 9" strokeLinecap="round">
        <path d="M-60 760 C220 640, 480 860, 790 730 C1080 610, 1260 660, 1500 540" />
        <path d="M-60 792 C230 672, 490 892, 800 762 C1090 642, 1270 692, 1500 572" />
        <path d="M-60 824 C240 704, 500 924, 810 794 C1100 674, 1280 724, 1500 604" />
        <path d="M-60 856 C250 736, 510 956, 820 826 C1110 706, 1290 756, 1500 636" />
        <path d="M-60 888 C260 768, 520 988, 830 858 C1120 738, 1300 788, 1500 668" />
      </g>
      <g stroke="url(#sv-wave-b)" strokeWidth="1" strokeDasharray="1.5 11" strokeLinecap="round">
        <path d="M900 -40 C980 180, 1180 160, 1260 360 C1330 530, 1400 560, 1520 640" />
        <path d="M945 -40 C1025 180, 1225 160, 1305 360 C1375 530, 1445 560, 1565 640" />
        <path d="M990 -40 C1070 180, 1270 160, 1350 360 C1420 530, 1490 560, 1610 640" />
        <path d="M1035 -40 C1115 180, 1315 160, 1395 360 C1465 530, 1535 560, 1655 640" />
        <path d="M1080 -40 C1160 180, 1360 160, 1440 360 C1510 530, 1580 560, 1700 640" />
      </g>
    </svg>
  );
}

export function SparkVEBrandMark({ compact = false }: { compact?: boolean }) {
  const rawId = useId();
  const gradId = `sv-bolt-${rawId.replaceAll(':', '')}`;
  return (
    <div className={`inline-flex items-center ${compact ? 'gap-2.5' : 'gap-3'} min-w-0`}>
      <span
        aria-hidden="true"
        className={`${compact ? 'w-8 h-8' : 'w-9 h-9'} shrink-0 inline-flex items-center justify-center`}
      >
        <svg viewBox="0 0 64 64" className="w-full h-full drop-shadow-[0_0_18px_rgba(37,99,235,0.55)]" fill="none">
          <defs>
            <linearGradient id={gradId} x1="12" y1="4" x2="52" y2="60" gradientUnits="userSpaceOnUse">
              <stop offset="0%" stopColor="#22d3ee" />
              <stop offset="52%" stopColor="#3b82f6" />
              <stop offset="100%" stopColor="#6366f1" />
            </linearGradient>
          </defs>
          <path d="M36.5 4L10 35.5h17.5L22 60l32-34H36L36.5 4Z" fill={`url(#${gradId})`} />
        </svg>
      </span>
      <span className={`font-display font-bold tracking-tight text-white ${compact ? 'text-xl' : 'text-2xl'}`}>
        SparkVE-HyperVisor
      </span>
    </div>
  );
}

export function AuthShowcase() {
  return (
    <section
      aria-label="SparkVE-HyperVisor platform overview"
      className="hidden lg:flex lg:col-span-7 flex-col justify-center min-w-0"
    >
      <div className="flex flex-wrap items-center gap-3">
        <SparkVEBrandMark />
        <span className="px-2.5 py-0.5 rounded-full text-[11px] font-mono font-semibold bg-indigo-500/15 border border-indigo-400/30 text-cyan-200 whitespace-nowrap">
          {APP_VERSION_LABEL} · Debian 13/14
        </span>
      </div>

      <h1 className="mt-4 xl:mt-5 font-display text-4xl xl:text-[48px] font-bold tracking-tight leading-[1.06] text-white">
        Enterprise Virtualization
        <br />
        Control Plane
      </h1>

      <p className="mt-3 text-[15px] text-slate-300/85 max-w-xl leading-relaxed">
        Bare-metal host orchestration for Debian 13/14 with QEMU/KVM, OpenZFS 2.4, Ceph-RBD, and multi-node quorum HA.
      </p>

      <div aria-hidden="true" className="mt-4 xl:mt-5 h-px w-full max-w-[610px] bg-gradient-to-r from-indigo-400/35 via-blue-400/20 to-transparent" />

      <div className="mt-4 xl:mt-5 grid grid-cols-2 gap-3.5 max-w-[610px]">
        {FEATURES.map((feat) => {
          const Icon = feat.icon;
          return (
            <div
              key={feat.title}
              className={`sparkve-auth-feature rounded-xl border border-indigo-300/18 p-4 flex items-start gap-3 transition-colors min-w-0 ${feat.hoverBorder}`}
            >
              <div
                aria-hidden="true"
                className={`w-10 h-10 rounded-xl ring-1 flex items-center justify-center shrink-0 ${feat.iconBg} ${feat.iconColor}`}
              >
                <Icon className="w-5 h-5" strokeWidth={1.85} />
              </div>
              <div className="min-w-0">
                <h2 className="text-[14px] xl:text-[15px] font-semibold text-white leading-snug">{feat.title}</h2>
                <p className="mt-1 text-xs text-slate-300/80 leading-relaxed">{feat.desc}</p>
              </div>
            </div>
          );
        })}
      </div>

      <div className="mt-5 flex items-center gap-2.5 text-xs text-slate-300/80">
        <ShieldCheck className="w-4 h-4 text-cyan-300 shrink-0" aria-hidden="true" />
        <span>Fail-closed Bearer RBAC · Memory-only session tokens · Hash-chained audit log</span>
      </div>
    </section>
  );
}
