import { useEffect } from 'react';
import type { AuthUser, NavSection } from '../types/sparkve';
import { APP_VERSION_LABEL } from '../utils/version';

interface SidebarProps {
  active: NavSection;
  onSelect: (section: NavSection) => void;
  mobileOpen: boolean;
  onCloseMobile: () => void;
  vmCount: number;
  nodeCount: number;
  orchestratorCount: number;
  user: AuthUser;
  hostLabel: string;
  kernelLabel: string;
  hypervisorAvailable: boolean;
  onLogout: () => void;
}

interface NavItemDef {
  id: NavSection;
  label: string;
  faIcon: string;
  accent: string;
  count?: number;
}

interface NavGroup {
  title: string;
  dotClass: string;
  items: NavItemDef[];
}

export function Sidebar({
  active,
  onSelect,
  mobileOpen,
  onCloseMobile,
  vmCount,
  nodeCount,
  orchestratorCount,
  user,
  hostLabel,
  kernelLabel,
  hypervisorAvailable,
  onLogout,
}: SidebarProps) {
  const groups: NavGroup[] = [
    {
      title: 'MAIN MENU',
      dotClass: 'bg-indigo-500',
      items: [
        { id: 'overview', label: 'Overview', faIcon: 'fa-solid fa-gauge-high', accent: 'text-indigo-500 dark:text-indigo-400' },
        { id: 'instances', label: 'Instances', faIcon: 'fa-solid fa-server', accent: 'text-blue-500 dark:text-blue-400', count: vmCount },
        { id: 'storage', label: 'Storages', faIcon: 'fa-solid fa-hard-drive', accent: 'text-emerald-500 dark:text-emerald-400' },
        { id: 'images', label: 'Images', faIcon: 'fa-solid fa-compact-disc', accent: 'text-cyan-500 dark:text-cyan-400' },
        { id: 'networks', label: 'Networks', faIcon: 'fa-solid fa-network-wired', accent: 'text-sky-500 dark:text-sky-400' },
        { id: 'firewall', label: 'Firewall', faIcon: 'fa-solid fa-shield-halved', accent: 'text-rose-500 dark:text-rose-400' },
        { id: 'topology', label: 'Topology', faIcon: 'fa-solid fa-diagram-project', accent: 'text-violet-500 dark:text-violet-400' },
        { id: 'snapshots', label: 'Snapshots', faIcon: 'fa-solid fa-camera', accent: 'text-amber-500 dark:text-amber-400' },
        { id: 'backups', label: 'Backups & DR', faIcon: 'fa-solid fa-box-archive', accent: 'text-teal-500 dark:text-teal-400' },
        { id: 'reports', label: 'Monitoring', faIcon: 'fa-solid fa-chart-area', accent: 'text-indigo-500 dark:text-indigo-400' },
        { id: 'ceph-monitor', label: 'Ceph Monitor', faIcon: 'fa-solid fa-heart-pulse', accent: 'text-rose-500 dark:text-rose-400' },
        { id: 'ceph-management', label: 'Ceph Management', faIcon: 'fa-solid fa-database', accent: 'text-emerald-500 dark:text-emerald-400' },
        { id: 'terminal', label: 'Terminal', faIcon: 'fa-solid fa-terminal', accent: 'text-cyan-500 dark:text-cyan-400' },
      ],
    },
    {
      title: 'OPERATIONS',
      dotClass: 'bg-cyan-500',
      items: [
        { id: 'cluster', label: 'Cluster', faIcon: 'fa-solid fa-cubes', accent: 'text-blue-500 dark:text-blue-400', count: nodeCount },
        { id: 'cluster-ops', label: 'Cluster Ops', faIcon: 'fa-solid fa-wrench', accent: 'text-amber-500 dark:text-amber-400' },
        { id: 'docker', label: 'Docker Orchestrator', faIcon: 'fa-solid fa-cube', accent: 'text-cyan-500 dark:text-cyan-400', count: orchestratorCount || undefined },
        { id: 'podman', label: 'Podman Orchestrator', faIcon: 'fa-solid fa-box-open', accent: 'text-violet-500 dark:text-violet-400' },
        { id: 'vagrant', label: 'Vagrant Orchestrator', faIcon: 'fa-solid fa-layer-group', accent: 'text-emerald-500 dark:text-emerald-400' },
        { id: 'kubernetes', label: 'Kubernetes', faIcon: 'fa-solid fa-microchip', accent: 'text-indigo-500 dark:text-indigo-400' },
        { id: 'migration', label: 'Migration', faIcon: 'fa-solid fa-right-left', accent: 'text-amber-500 dark:text-amber-400' },
        { id: 'vmware', label: 'VMware', faIcon: 'fa-solid fa-cloud', accent: 'text-sky-500 dark:text-sky-400' },
        { id: 'proxmox', label: 'Proxmox', faIcon: 'fa-solid fa-fire', accent: 'text-orange-500 dark:text-orange-400' },
      ],
    },
    {
      title: 'GOVERNANCE',
      dotClass: 'bg-emerald-500',
      items: [
        { id: 'windows', label: 'Windows Profiles', faIcon: 'fa-solid fa-desktop', accent: 'text-blue-500 dark:text-blue-400' },
        { id: 'rbac', label: 'RBAC & Audit', faIcon: 'fa-solid fa-shield', accent: 'text-emerald-500 dark:text-emerald-400' },
        { id: 'settings', label: 'System & Daemon', faIcon: 'fa-solid fa-gear', accent: 'text-slate-500 dark:text-slate-400' },
      ],
    },
  ];

  useEffect(() => {
    if (!mobileOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onCloseMobile();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [mobileOpen, onCloseMobile]);

  const handleNav = (id: NavSection) => {
    onSelect(id);
    onCloseMobile();
  };

  return (
    <>
      {mobileOpen && (
        <div
          className="fixed inset-0 z-30 bg-slate-950/60 backdrop-blur-[1px] lg:hidden"
          onClick={onCloseMobile}
          aria-hidden="true"
        />
      )}
      <aside
        className={`fixed inset-y-0 left-0 z-40 w-[256px] max-w-[85vw] flex flex-col bg-white dark:bg-[#0D131C] border-r border-slate-200 dark:border-slate-800/90 transition-transform duration-200 lg:static lg:translate-x-0 shrink-0 ${
          mobileOpen ? 'translate-x-0' : '-translate-x-full max-lg:invisible'
        }`}
        aria-label="Primary navigation"
      >
        <div aria-hidden="true" className="h-[3px] w-full sparkve-accent-stripe shrink-0" />
        <div className="px-4 py-3.5 border-b border-slate-200 dark:border-slate-800/90 shrink-0 space-y-2.5 bg-gradient-to-br from-indigo-50/50 via-white to-cyan-50/40 dark:from-indigo-950/25 dark:via-[#0D131C] dark:to-cyan-950/20">
          <div className="flex items-center justify-between gap-2 min-w-0">
            <button
              type="button"
              onClick={() => handleNav('overview')}
              className="flex items-center gap-2.5 text-left focus-visible:outline-2 focus-visible:outline-indigo-600 rounded min-w-0 cursor-pointer"
            >
              <img
                src="/sparkve-emblem.png"
                alt=""
                width={512}
                height={220}
                draggable={false}
                className="h-7 w-auto shrink-0 object-contain select-none dark:hidden"
              />
              <img
                src="/sparkve-emblem-dark.png"
                alt=""
                width={512}
                height={220}
                draggable={false}
                className="hidden h-7 w-auto shrink-0 object-contain select-none dark:block"
              />
              <span className="font-display font-bold text-[14px] leading-tight tracking-tight bg-linear-to-r from-indigo-700 via-blue-700 to-cyan-600 dark:from-indigo-200 dark:via-sky-200 dark:to-cyan-300 bg-clip-text text-transparent truncate">
                SparkVE-HyperVisor
              </span>
            </button>
            <button
              type="button"
              onClick={onCloseMobile}
              aria-label="Close navigation"
              className="p-1.5 rounded text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-100 lg:hidden shrink-0 cursor-pointer"
            >
              <i className="fa-solid fa-xmark text-sm" aria-hidden="true" />
            </button>
          </div>
          <div className="flex items-center justify-between gap-2 text-[11px] font-mono min-w-0">
            <span
              className={`inline-flex items-center gap-1.5 font-semibold truncate ${
                hypervisorAvailable
                  ? 'text-emerald-600 dark:text-emerald-400'
                  : 'text-amber-600 dark:text-amber-400'
              }`}
            >
              <span
                className={`w-2 h-2 rounded-full shrink-0 ${
                  hypervisorAvailable ? 'bg-emerald-500' : 'bg-amber-500'
                }`}
                aria-hidden="true"
              />
              {hypervisorAvailable ? 'KVM ONLINE' : 'DEGRADED MODE'}
            </span>
            <span className="px-1.5 py-0.5 rounded-md text-[10px] font-bold tracking-wide bg-gradient-to-r from-indigo-600 to-cyan-600 text-white shrink-0">
              {APP_VERSION_LABEL}
            </span>
          </div>
        </div>

        <nav className="flex-1 overflow-y-auto px-3 py-3 space-y-5">
          {groups.map((group) => (
            <div key={group.title}>
              <div className="px-2.5 mb-1.5 flex items-center gap-1.5 text-[10px] font-semibold tracking-wider text-slate-500 dark:text-slate-400">
                <span className={`w-1.5 h-1.5 rounded-full ${group.dotClass}`} aria-hidden="true" />
                {group.title}
              </div>
              <ul className="space-y-0.5">
                {group.items.map((item) => {
                  const isActive = active === item.id;
                  return (
                    <li key={item.id}>
                      <button
                        type="button"
                        onClick={() => handleNav(item.id)}
                        aria-current={isActive ? 'page' : undefined}
                        className={`w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg text-[13px] font-medium transition-all whitespace-nowrap focus-visible:outline-2 focus-visible:outline-indigo-600 cursor-pointer min-w-0 ${
                          isActive
                            ? 'bg-gradient-to-r from-indigo-600/15 via-blue-600/10 to-cyan-500/5 text-indigo-800 dark:text-indigo-200 border-l-2 border-indigo-500 shadow-xs'
                            : 'text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800/70 border-l-2 border-transparent'
                        }`}
                      >
                        <span className="flex items-center gap-2.5 min-w-0">
                          <i
                            className={`${item.faIcon} w-4 text-center text-xs shrink-0 ${
                              isActive ? 'text-indigo-600 dark:text-cyan-300' : item.accent
                            }`}
                            aria-hidden="true"
                          />
                          <span className="truncate">{item.label}</span>
                        </span>
                        {typeof item.count === 'number' && (
                          <span
                            className={`px-1.5 py-0.5 rounded font-mono text-[10px] tabular-nums shrink-0 ${
                              isActive
                                ? 'bg-indigo-600/15 text-indigo-700 dark:bg-cyan-500/20 dark:text-cyan-200'
                                : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400'
                            }`}
                          >
                            {item.count}
                          </span>
                        )}
                      </button>
                    </li>
                  );
                })}
              </ul>
            </div>
          ))}
        </nav>

        <div className="px-4 py-3 border-t border-slate-200 dark:border-slate-800/90 text-xs text-slate-600 dark:text-slate-300 shrink-0 space-y-2 bg-slate-50/70 dark:bg-[#0A0F17]">
          <div className="flex items-center justify-between gap-2 min-w-0">
            <div className="flex items-center gap-2.5 min-w-0">
              <div className="w-7 h-7 rounded-full bg-gradient-to-br from-indigo-600 to-cyan-500 flex items-center justify-center font-mono text-[11px] font-bold text-white shrink-0">
                {user.name.slice(0, 2).toUpperCase()}
              </div>
              <div className="min-w-0">
                <div className="font-medium text-slate-800 dark:text-slate-200 truncate">{user.email}</div>
                <div className="font-mono text-[10px] text-indigo-600 dark:text-cyan-400 font-semibold">{user.role}</div>
              </div>
            </div>
            <button
              type="button"
              onClick={onLogout}
              aria-label="Sign out"
              title="Sign out"
              className="p-1.5 rounded border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-rose-50 hover:text-rose-600 hover:border-rose-300 dark:hover:bg-rose-950/40 dark:hover:text-rose-300 dark:hover:border-rose-800 shrink-0 cursor-pointer"
            >
              <i className="fa-solid fa-right-from-bracket text-xs" aria-hidden="true" />
            </button>
          </div>
          <div className="font-mono text-[10px] truncate text-slate-600 dark:text-slate-300">
            {hostLabel} · Kernel {kernelLabel}
          </div>
        </div>
      </aside>
    </>
  );
}
