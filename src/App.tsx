import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Bell, Menu, Moon, Plus, Search, Settings, Sun, X } from 'lucide-react';
import type {
  AuditVerifyResult,
  AuthStatus,
  AuthUser,
  ClusterOverview,
  NavSection,
  RBDImage,
  Role,
  VMInstance,
  WidgetConfig,
} from './types/sparkve';
import { DEFAULT_WIDGETS, hasPermission } from './utils/sparkve';
import { AuthGate } from './components/AuthGate';
import { ErrorBoundary } from './components/ErrorBoundary';
import { LiveClock } from './components/LiveClock';
import { Sidebar } from './components/Sidebar';
import { DashboardFooter } from './components/DashboardFooter';
import { useEventStream } from './hooks/useEventStream';
import { parseHashSection, writeHashSection } from './utils/hashRoute';
import type { DeployVMPayload } from './components/DeployVMModal';
const OverviewView = lazy(() => import('./components/OverviewView').then((m) => ({ default: m.OverviewView })));
const ClusterHAView = lazy(() => import('./components/ClusterHAView').then((m) => ({ default: m.ClusterHAView })));
const InstancesView = lazy(() => import('./components/InstancesView').then((m) => ({ default: m.InstancesView })));
const WindowsProfilesView = lazy(() => import('./components/WindowsProfilesView').then((m) => ({ default: m.WindowsProfilesView })));
const StorageView = lazy(() => import('./components/StorageImagesView').then((m) => ({ default: m.StorageView })));
const ImagesCloudInitView = lazy(() => import('./components/StorageImagesView').then((m) => ({ default: m.ImagesCloudInitView })));
const NetworksView = lazy(() => import('./components/NetworksView').then((m) => ({ default: m.NetworksView })));
const FirewallView = lazy(() => import('./components/FirewallView').then((m) => ({ default: m.FirewallView })));
const TopologyView = lazy(() => import('./components/TopologyView').then((m) => ({ default: m.TopologyView })));
const SnapshotsView = lazy(() => import('./components/SnapshotsView').then((m) => ({ default: m.SnapshotsView })));
const BackupsView = lazy(() => import('./components/BackupsView').then((m) => ({ default: m.BackupsView })));
const ReportsView = lazy(() => import('./components/ReportsView').then((m) => ({ default: m.ReportsView })));
const CephMonitorView = lazy(() => import('./components/CephMonitorView').then((m) => ({ default: m.CephMonitorView })));
const CephManagementView = lazy(() => import('./components/CephManagementView').then((m) => ({ default: m.CephManagementView })));
const TerminalView = lazy(() => import('./components/TerminalView').then((m) => ({ default: m.TerminalView })));
const ClusterOpsView = lazy(() => import('./components/ClusterOpsView').then((m) => ({ default: m.ClusterOpsView })));
const OrchestratorView = lazy(() => import('./components/OrchestratorView').then((m) => ({ default: m.OrchestratorView })));
const MigrationView = lazy(() => import('./components/MigrationView').then((m) => ({ default: m.MigrationView })));
const VMwareView = lazy(() => import('./components/VMwareView').then((m) => ({ default: m.VMwareView })));
const ProxmoxView = lazy(() => import('./components/ProxmoxView').then((m) => ({ default: m.ProxmoxView })));
const RBACView = lazy(() => import('./components/RBACSettingsView').then((m) => ({ default: m.RBACView })));
const SettingsView = lazy(() => import('./components/RBACSettingsView').then((m) => ({ default: m.SettingsView })));
const DeployVMModal = lazy(() => import('./components/DeployVMModal').then((m) => ({ default: m.DeployVMModal })));
const MigrateVMModal = lazy(() => import('./components/MigrateVMModal').then((m) => ({ default: m.MigrateVMModal })));

const SECTION_LABELS: Record<NavSection, string> = {
  overview: 'Overview',
  instances: 'Instances',
  storage: 'Storages',
  images: 'Images & Cloud-Init',
  networks: 'Networks & IPAM',
  firewall: 'Firewall',
  topology: 'Topology',
  snapshots: 'Snapshots',
  backups: 'Backups & DR',
  reports: 'Reports & Charts',
  'ceph-monitor': 'Ceph Monitor',
  'ceph-management': 'Ceph Management',
  terminal: 'Terminal',
  cluster: 'Cluster & HA',
  'cluster-ops': 'Cluster Ops',
  docker: 'Docker Orchestrator',
  podman: 'Podman Orchestrator',
  vagrant: 'Vagrant Orchestrator',
  kubernetes: 'Kubernetes',
  migration: 'Migration Center',
  vmware: 'VMware Integration',
  proxmox: 'Proxmox Integration',
  windows: 'Windows Profiles',
  rbac: 'RBAC & Audit',
  settings: 'System & Daemon',
};

const ALL_SECTIONS = Object.keys(SECTION_LABELS) as NavSection[];

const WIDGETS_KEY = 'sparkve_widgets_v1';
const THEME_KEY = 'sparkve_theme_v1';
const DEFAULT_WIDGET_IDS = new Set(DEFAULT_WIDGETS.map((w) => w.id));

function isWidgetConfigArray(value: unknown): value is WidgetConfig[] {
  if (!Array.isArray(value) || value.length !== DEFAULT_WIDGETS.length) return false;
  const seen = new Set<string>();
  return value.every((item: unknown) => {
    if (!item || typeof item !== 'object') return false;
    const w = item as Record<string, unknown>;
    if (typeof w.id !== 'string' || !DEFAULT_WIDGET_IDS.has(w.id) || seen.has(w.id)) return false;
    if (typeof w.label !== 'string' || typeof w.visible !== 'boolean') return false;
    if (typeof w.order !== 'number' || !Number.isFinite(w.order)) return false;
    seen.add(w.id);
    return true;
  });
}

export default function App() {
  const [section, setSectionState] = useState<NavSection>(() => parseHashSection(window.location.hash, ALL_SECTIONS));
  const setSection = useCallback((next: NavSection) => {
    setSectionState(next);
    writeHashSection(next);
  }, []);
  const [mobileOpen, setMobileOpen] = useState(false);
  // Bearer token lives strictly in React memory (never persisted to localStorage/sessionStorage)
  const [token, setToken] = useState<string | null>(null);
  const [authUser, setAuthUser] = useState<AuthUser | null>(null);
  const [authStatus, setAuthStatus] = useState<AuthStatus | null>(null);
  const [authChecked, setAuthChecked] = useState(false);

  const [data, setData] = useState<ClusterOverview | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [toast, setToast] = useState<{ message: string; kind: 'ok' | 'err' } | null>(null);
  const [deployOpen, setDeployOpen] = useState(false);
  const [migrateVm, setMigrateVm] = useState<VMInstance | null>(null);
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [bellOpen, setBellOpen] = useState(false);
  const toastTimerRef = useRef<number | null>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const bellRef = useRef<HTMLDivElement | null>(null);
  const sessionGenRef = useRef(0);

  const [dark, setDark] = useState<boolean>(() => {
    try {
      const saved = window.localStorage.getItem(THEME_KEY);
      if (saved === 'light') return false;
      if (saved === 'dark') return true;
    } catch {
      // Ignore storage access errors
    }
    return true;
  });

  const [widgets, setWidgets] = useState<WidgetConfig[]>(() => {
    try {
      const raw = window.localStorage.getItem(WIDGETS_KEY);
      if (raw) {
        const parsed: unknown = JSON.parse(raw);
        if (isWidgetConfigArray(parsed)) {
          return parsed;
        }
      }
    } catch {
      // Ignore malformed state
    }
    return DEFAULT_WIDGETS;
  });

  useEffect(() => {
    const root = document.documentElement;
    if (dark) root.classList.add('dark');
    else root.classList.remove('dark');
    try {
      window.localStorage.setItem(THEME_KEY, dark ? 'dark' : 'light');
    } catch {
      // Ignore storage access errors
    }
  }, [dark]);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    };
  }, []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const inEditable =
        target &&
        (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable);
      if (e.key === '/' && !inEditable && !searchOpen && token) {
        e.preventDefault();
        setSearchOpen(true);
        setSearchQuery('');
      } else if (e.key === 'Escape') {
        setSearchOpen(false);
        setBellOpen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [searchOpen, token]);

  useEffect(() => {
    if (!searchOpen) return;
    const timer = window.setTimeout(() => searchInputRef.current?.focus(), 20);
    return () => window.clearTimeout(timer);
  }, [searchOpen]);

  const filteredSections = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return ALL_SECTIONS;
    return ALL_SECTIONS.filter((key) => SECTION_LABELS[key].toLowerCase().includes(q) || key.includes(q));
  }, [searchQuery]);

  const checkAuthStatus = useCallback(async () => {
    try {
      const res = await fetch('/api/auth/status');
      const body = (await res.json()) as AuthStatus;
      setAuthStatus(body);
    } catch {
      setError('Unable to reach SparkVE-HyperVisor authentication endpoint.');
    } finally {
      setAuthChecked(true);
    }
  }, []);

  useEffect(() => {
    void checkAuthStatus();
  }, [checkAuthStatus]);

  const handleChangeWidgets = (next: WidgetConfig[]) => {
    setWidgets(next);
    try {
      window.localStorage.setItem(WIDGETS_KEY, JSON.stringify(next));
    } catch {
      // Ignore storage access errors
    }
  };

  const notify = useCallback((message: string, kind: 'ok' | 'err' = 'ok') => {
    if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    setToast({ message, kind });
    toastTimerRef.current = window.setTimeout(() => {
      setToast((prev) => (prev?.message === message ? null : prev));
      toastTimerRef.current = null;
    }, 4000);
  }, []);

  useEffect(() => {
    if (!bellOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (bellRef.current && !bellRef.current.contains(e.target as Node)) {
        setBellOpen(false);
      }
    };
    document.addEventListener('mousedown', onPointerDown);
    return () => document.removeEventListener('mousedown', onPointerDown);
  }, [bellOpen]);

  const eventStream = useEventStream(token, Boolean(token && authUser));
  const prevEventSeqRef = useRef(0);
  const sseRefreshTimerRef = useRef<number | null>(null);

  const handleForceExpire = useCallback(() => {
    sessionGenRef.current += 1;
    prevEventSeqRef.current = 0;
    if (sseRefreshTimerRef.current !== null) {
      window.clearTimeout(sseRefreshTimerRef.current);
      sseRefreshTimerRef.current = null;
    }
    setToken(null);
    setAuthUser(null);
    setData(null);
    void checkAuthStatus();
  }, [checkAuthStatus]);

  const handleLogout = useCallback(async () => {
    const prevToken = token;
    sessionGenRef.current += 1;
    prevEventSeqRef.current = 0;
    if (sseRefreshTimerRef.current !== null) {
      window.clearTimeout(sseRefreshTimerRef.current);
      sseRefreshTimerRef.current = null;
    }
    setToken(null);
    setAuthUser(null);
    setData(null);
    setError('');
    if (prevToken) {
      void fetch('/api/auth/logout', {
        method: 'POST',
        headers: { Authorization: `Bearer ${prevToken}` },
      }).catch(() => undefined);
    }
    await checkAuthStatus();
  }, [token, checkAuthStatus]);

  const apiFetch = useCallback(
    async <T,>(url: string, options: RequestInit = {}): Promise<T> => {
      const headers = new Headers(options.headers);
      if (token) headers.set('Authorization', `Bearer ${token}`);
      if (options.body && !(options.body instanceof FormData) && !headers.has('Content-Type')) {
        headers.set('Content-Type', 'application/json');
      }
      const res = await fetch(url, { ...options, headers });
      const body = await res.json().catch(() => ({}));
      const errCode = typeof body.code === 'string' ? body.code : '';
      // MFA step-up/disable verification returns 401 for wrong codes without invalidating the session.
      if (res.status === 401 && errCode !== 'CURRENT_MFA_REQUIRED' && errCode !== 'INVALID_TOTP_CODE') {
        handleForceExpire();
        throw new Error('Session expired. Please sign in again.');
      }
      if (!res.ok) {
        const errMsg =
          (typeof body.error === 'string' && body.error) ||
          (typeof body.detail === 'string' && body.detail) ||
          (typeof body.title === 'string' && body.title) ||
          `Request failed (${res.status})`;
        throw new Error(errMsg);
      }
      return body as T;
    },
    [token, handleForceExpire],
  );

  const loadCluster = useCallback(async () => {
    if (!token) return;
    const gen = sessionGenRef.current;
    setLoading(true);
    try {
      const overview = await apiFetch<ClusterOverview>('/api/cluster/overview');
      if (sessionGenRef.current !== gen) return;
      setData(overview);
      setError('');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      setError(err instanceof Error ? err.message : 'Unable to reach SparkVE-HyperVisor API.');
    } finally {
      if (sessionGenRef.current === gen) setLoading(false);
    }
  }, [token, apiFetch]);

  useEffect(() => {
    if (token) void loadCluster();
  }, [token, loadCluster]);

  useEffect(() => {
    if (!token || eventStream.lastSeq <= prevEventSeqRef.current) return;
    prevEventSeqRef.current = eventStream.lastSeq;
    if (eventStream.lastEvent?.type && eventStream.lastEvent.type !== 'heartbeat') {
      if (sseRefreshTimerRef.current !== null) return;
      sseRefreshTimerRef.current = window.setTimeout(() => {
        sseRefreshTimerRef.current = null;
        void loadCluster();
      }, 300);
    }
  }, [token, eventStream.lastSeq, eventStream.lastEvent, loadCluster]);

  useEffect(() => () => {
    if (sseRefreshTimerRef.current !== null) {
      window.clearTimeout(sseRefreshTimerRef.current);
      sseRefreshTimerRef.current = null;
    }
  }, []);

  useEffect(() => {
    const onHashChange = () => setSectionState(parseHashSection(window.location.hash, ALL_SECTIONS));
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  // Real host telemetry polling (5s delta samples from /proc/*; paused while tab is hidden)
  useEffect(() => {
    if (!token) return;
    let activeController: AbortController | null = null;
    const id = window.setInterval(async () => {
      if (document.visibilityState === 'hidden') return;
      activeController?.abort();
      const controller = new AbortController();
      activeController = controller;
      const gen = sessionGenRef.current;
      try {
        const update = await apiFetch<{
          telemetry: ClusterOverview['telemetry'];
          nodes: ClusterOverview['nodes'];
          host: ClusterOverview['host'];
          quorumHealthy?: ClusterOverview['quorumHealthy'];
          quorumVotes?: number;
          quorumTotal?: number;
        }>('/api/telemetry', { signal: controller.signal });
        if (sessionGenRef.current !== gen) return;
        setData((prev) =>
          prev
            ? {
                ...prev,
                telemetry: update.telemetry,
                nodes: Array.isArray(update.nodes) && update.nodes.length > 0 ? update.nodes : prev.nodes,
                host: update.host,
                hypervisorAvailable: update.host.hypervisorAvailable,
                ...(typeof update.quorumHealthy === 'boolean' ? { quorumHealthy: update.quorumHealthy } : {}),
                ...(typeof update.quorumVotes === 'number' ? { quorumVotes: update.quorumVotes } : {}),
                ...(typeof update.quorumTotal === 'number' ? { quorumTotal: update.quorumTotal } : {}),
              }
            : prev,
        );
      } catch {
        // Skip aborted or transient background poll failure
      }
    }, 5000);
    return () => {
      window.clearInterval(id);
      activeController?.abort();
    };
  }, [token, apiFetch]);

  if (!authChecked) {
    return (
      <div className="min-h-dvh flex items-center justify-center bg-slate-50 dark:bg-[#0B1016] text-xs font-mono text-slate-500">
        Checking SparkVE-HyperVisor session…
      </div>
    );
  }

  if (!token || !authUser) {
    return (
      <AuthGate
        status={authStatus ?? { needsSetup: false, envPasswordConfigured: false, authenticated: false, user: null }}
        onAuthenticated={(newToken, user) => {
          setToken(newToken);
          setAuthUser(user);
          setAuthStatus((prev) => (prev ? { ...prev, needsSetup: false, authenticated: true, user } : prev));
        }}
      />
    );
  }

  const role: Role = authUser.role;
  const canCreateVm = hasPermission(role, 'vm:create');

  const handleDeploy = async (payload: DeployVMPayload) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ vm?: VMInstance; name?: string; id?: string; overview: ClusterOverview }>('/api/instances', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify(`Deployed ${res.vm?.name ?? res.name ?? payload.name}`);
  };

  const handleVMAction = async (vmId: string, action: 'start' | 'stop' | 'reboot' | 'pause' | 'snapshot') => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ vm?: VMInstance; id?: string; action?: string; overview: ClusterOverview }>(`/api/instances/${encodeURIComponent(vmId)}/action`, {
        method: 'POST',
        body: JSON.stringify({ action }),
      });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify(`${action} executed on ${res.vm?.name ?? res.id ?? vmId}`);
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Action failed', 'err');
    }
  };

  const handleMigrate = async (vmId: string, targetNodeId: string, mode: 'live-precopy' | 'live-postcopy' | 'offline') => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ vm?: VMInstance; id?: string; overview: ClusterOverview }>(`/api/instances/${encodeURIComponent(vmId)}/migrate`, {
      method: 'POST',
      body: JSON.stringify({ targetNodeId, mode }),
    });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify(`Migrated ${res.vm?.name ?? res.id ?? vmId} to ${targetNodeId}`);
  };

  const handleDeleteVM = async (vmId: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/instances/${encodeURIComponent(vmId)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('Virtual machine deleted');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleToggleMaintenance = async (nodeId: string) => {
    const gen = sessionGenRef.current;
    try {
      await apiFetch(`/api/nodes/${encodeURIComponent(nodeId)}/maintenance`, { method: 'POST' });
      if (sessionGenRef.current !== gen) return;
      await loadCluster();
      if (sessionGenRef.current !== gen) return;
      notify(`Updated maintenance state for ${nodeId}`);
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Unable to enter maintenance mode', 'err');
      await loadCluster();
    }
  };

  const handleAddStorage = async (payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>('/api/storages', { method: 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify('Storage definition saved (unverified)');
  };

  const handleUpdateStorage = async (id: string, payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>(`/api/storages/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify('Storage definition updated');
  };

  const handleDeleteStorage = async (id: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/storages/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('Storage definition removed');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleListRbd = async (poolId: string): Promise<RBDImage[]> => {
    const res = await apiFetch<{ images: RBDImage[] }>(`/api/storages/${encodeURIComponent(poolId)}/rbd-images`);
    return res.images ?? [];
  };

  const handleCreateRbd = async (poolId: string, name: string, sizeGb: number) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview?: ClusterOverview }>(
      `/api/storages/${encodeURIComponent(poolId)}/rbd-images`,
      {
        method: 'POST',
        body: JSON.stringify({ name, sizeGb }),
      },
    );
    if (sessionGenRef.current !== gen) return;
    if (res.overview) {
      setData(res.overview);
    } else {
      await loadCluster();
    }
    if (sessionGenRef.current !== gen) return;
    notify(`Created RBD volume ${name} (${sizeGb} GiB)`);
  };

  const handleDeleteRbd = async (poolId: string, imageName: string) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview?: ClusterOverview }>(
      `/api/storages/${encodeURIComponent(poolId)}/rbd-images/${encodeURIComponent(imageName)}`,
      { method: 'DELETE' },
    );
    if (sessionGenRef.current !== gen) return;
    if (res.overview) {
      setData(res.overview);
    } else {
      await loadCluster();
    }
    if (sessionGenRef.current !== gen) return;
    notify(`Deleted RBD image ${imageName}`);
  };

  const handleAddNetwork = async (payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>('/api/networks', { method: 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify('Network definition saved (not applied to host)');
  };

  const handleUpdateNetwork = async (id: string, payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>(`/api/networks/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify('Network definition updated');
  };

  const handleDeleteNetwork = async (id: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/networks/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('Network definition removed');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleCreateIpPool = async (payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>('/api/ip-pools', { method: 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify('IP pool created');
  };

  const handleUpdateIpPool = async (id: string, payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>(`/api/ip-pools/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify('IP pool updated');
  };

  const handleDeleteIpPool = async (id: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/ip-pools/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('IP pool deleted');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleAssignIp = async (poolId: string, ip: string, vmName: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/ip-pools/${encodeURIComponent(poolId)}/assign`, { method: 'POST', body: JSON.stringify({ ip, vmName }) });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify(`Assigned ${ip} to ${vmName}`);
    } catch (err) {
      if (sessionGenRef.current === gen) {
        notify(err instanceof Error ? err.message : 'Assign failed', 'err');
      }
      throw err;
    }
  };

  const handleReleaseIp = async (poolId: string, ip: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/ip-pools/${encodeURIComponent(poolId)}/release`, { method: 'POST', body: JSON.stringify({ ip }) });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify(`Released ${ip}`);
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Release failed', 'err');
    }
  };

  const handleRunBackup = async (jobId: string) => {
    const gen = sessionGenRef.current;
    try {
      await apiFetch(`/api/backups/${encodeURIComponent(jobId)}/run`, { method: 'POST' });
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Backup unavailable', 'err');
      await loadCluster();
    }
  };

  const handleCreateBackup = async (payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>('/api/backups', { method: 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify('Backup schedule saved');
  };

  const handleDeleteBackup = async (jobId: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/backups/${encodeURIComponent(jobId)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('Backup schedule deleted');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleRestoreArchive = async (archiveId: string) => {
    const gen = sessionGenRef.current;
    try {
      await apiFetch(`/api/backups/archives/${encodeURIComponent(archiveId)}/restore`, { method: 'POST' });
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Restore unavailable', 'err');
      await loadCluster();
    }
  };

  const handleDeleteArchive = async (archiveId: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/backups/archives/${encodeURIComponent(archiveId)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('Backup archive removed');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleUpdateVM = async (vmId: string, payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ vm: VMInstance; overview: ClusterOverview }>(`/api/instances/${encodeURIComponent(vmId)}`, { method: 'PUT', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify(`Updated ${res.vm.name}`);
  };

  const handleRollbackSnapshot = async (vmId: string, snapId: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview?: ClusterOverview }>(`/api/instances/${encodeURIComponent(vmId)}/snapshots/${encodeURIComponent(snapId)}/rollback`, { method: 'POST' });
      if (sessionGenRef.current !== gen) return;
      if (res.overview) {
        setData(res.overview);
      }
      notify(`Rolled back ${vmId} to snapshot ${snapId}`);
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Rollback unavailable', 'err');
    }
  };

  const handleMigrateRbd = async (vmId: string, storagePool: string) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ vm?: VMInstance; id?: string; overview: ClusterOverview }>(`/api/instances/${encodeURIComponent(vmId)}/migrate-rbd`, { method: 'POST', body: JSON.stringify({ storagePool }) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify(`Migrated ${res.vm?.name ?? res.id ?? vmId} disk`);
  };

  const handleAddImage = async (payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>('/api/images', { method: 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify('Image metadata registered');
  };

  const handleUploadImage = async (formData: FormData): Promise<string> => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ image: { filename: string; checksumSha256: string }; overview?: ClusterOverview }>('/api/images/upload', {
      method: 'POST',
      body: formData,
    });
    if (sessionGenRef.current !== gen) return res.image.checksumSha256;
    if (res.overview) {
      setData(res.overview);
    } else {
      await loadCluster();
    }
    if (sessionGenRef.current !== gen) return res.image.checksumSha256;
    notify(`Uploaded ${res.image.filename} (SHA-256 ${res.image.checksumSha256.slice(0, 12)}…)`);
    return res.image.checksumSha256;
  };

  const handleDeleteImage = async (id: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/images/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('Image metadata removed');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleSaveTemplate = async (id: string | null, payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const url = id ? `/api/cloudinit-templates/${encodeURIComponent(id)}` : '/api/cloudinit-templates';
    const res = await apiFetch<{ overview: ClusterOverview }>(url, { method: id ? 'PUT' : 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify(id ? 'Cloud-Init profile updated' : 'Cloud-Init profile created');
  };

  const handleDeleteTemplate = async (id: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/cloudinit-templates/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('Cloud-Init profile deleted');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleDeployFromTemplate = async (payload: Record<string, unknown>) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ vm: VMInstance; overview: ClusterOverview }>('/api/instances/cloudinit', { method: 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify(`Provisioned ${res.vm.name}`);
  };

  const handleCreateUser = async (payload: { name: string; email: string; role: Role; password: string }) => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ overview: ClusterOverview }>('/api/auth/users', { method: 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return;
    setData(res.overview);
    notify(`Created ${payload.role} account ${payload.email}`);
  };

  const handleDeleteUser = async (id: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/auth/users/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('User account deleted');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Failed to delete user', 'err');
    }
  };

  const handleCreateToken = async (payload: { name: string; role: Role; expiresInDays: number }): Promise<string> => {
    const gen = sessionGenRef.current;
    const res = await apiFetch<{ token: string; overview: ClusterOverview }>('/api/auth/tokens', { method: 'POST', body: JSON.stringify(payload) });
    if (sessionGenRef.current !== gen) return res.token;
    setData(res.overview);
    notify(`Issued API token "${payload.name}"`);
    return res.token;
  };

  const handleRevokeToken = async (id: string) => {
    const gen = sessionGenRef.current;
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/auth/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (sessionGenRef.current !== gen) return;
      setData(res.overview);
      notify('API token revoked');
    } catch (err) {
      if (sessionGenRef.current !== gen) return;
      notify(err instanceof Error ? err.message : 'Failed to revoke token', 'err');
    }
  };

  const handleVerifyAudit = async (): Promise<AuditVerifyResult> => {
    return apiFetch<AuditVerifyResult>('/api/audit/verify');
  };

  const handleExportSiem = async (): Promise<string> => {
    const headers = new Headers();
    if (token) headers.set('Authorization', `Bearer ${token}`);
    const res = await fetch('/api/audit/siem-export', { headers });
    if (res.status === 401) {
      handleForceExpire();
      throw new Error('Session expired. Please sign in again.');
    }
    if (!res.ok) {
      const errBody = await res.json().catch(() => ({} as { error?: string }));
      throw new Error(typeof errBody.error === 'string' ? errBody.error : `SIEM export failed (${res.status})`);
    }
    return res.text();
  };

  return (
    <div className="min-h-dvh flex bg-slate-50 text-slate-900 dark:bg-[#0B1016] dark:text-slate-100">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:px-3 focus:py-2 focus:rounded-md focus:bg-blue-600 focus:text-white focus:text-xs focus:font-semibold"
      >
        Skip to main content
      </a>
      <Sidebar
        active={section}
        onSelect={setSection}
        mobileOpen={mobileOpen}
        onCloseMobile={() => setMobileOpen(false)}
        vmCount={data?.instances.length ?? 0}
        nodeCount={data?.nodes.length ?? 0}
        orchestratorCount={data?.orchestrators.filter((p) => p.kind === 'docker').length ?? 0}
        user={authUser}
        hostLabel={data?.host.hostname ?? 'local'}
        kernelLabel={data?.host.kernel ?? 'probing…'}
        hypervisorAvailable={data?.hypervisorAvailable ?? false}
        onLogout={() => void handleLogout()}
      />

      <div className="flex-1 flex flex-col min-w-0">
        <header className="h-14 sticky top-0 z-20 pl-[max(1rem,env(safe-area-inset-left))] pr-[max(1rem,env(safe-area-inset-right))] sm:pl-[max(1.5rem,env(safe-area-inset-left))] sm:pr-[max(1.5rem,env(safe-area-inset-right))] flex items-center justify-between gap-3 bg-white/95 dark:bg-[#0F1620]/95 backdrop-blur border-b border-slate-200 dark:border-slate-800/90 shrink-0">
          <div className="flex items-center gap-3 min-w-0">
            <button
              type="button"
              onClick={() => setMobileOpen(true)}
              aria-label="Open navigation menu"
              className="p-2 -ml-2 rounded text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800 lg:hidden cursor-pointer"
            >
              <Menu className="w-4 h-4" />
            </button>
            <div className="text-sm truncate whitespace-nowrap">
              <span className="hidden md:inline text-slate-500 dark:text-slate-400">SparkVE-HyperVisor</span>
              <span className="hidden md:inline mx-2 text-slate-400 dark:text-slate-600">/</span>
              <span className="font-semibold text-slate-900 dark:text-slate-100">{SECTION_LABELS[section]}</span>
            </div>
          </div>

          <div className="flex items-center gap-2 shrink-0">
            <LiveClock />

            <button
              type="button"
              onClick={() => {
                setSearchOpen(true);
                setSearchQuery('');
              }}
              aria-label="Search modules"
              className="inline-flex items-center gap-2 px-2.5 py-1.5 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-slate-50 dark:bg-[#121922] text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-100 cursor-pointer"
            >
              <Search className="w-3.5 h-3.5" aria-hidden="true" />
              <span className="hidden md:inline">Search…</span>
              <kbd className="hidden md:inline px-1.5 py-0.5 text-[10px] font-mono rounded border border-slate-300 dark:border-slate-600 bg-white dark:bg-[#0B1016]">
                /
              </kbd>
            </button>

            <div className="relative" ref={bellRef}>
              <button
                type="button"
                onClick={() => setBellOpen((o) => !o)}
                aria-label="Recent audit notifications"
                aria-expanded={bellOpen}
                aria-haspopup="true"
                className="p-2 rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
              >
                <Bell className="w-4 h-4" />
              </button>
              {bellOpen && (
                <div
                  role="region"
                  aria-label="Recent audit events"
                  className="fixed sm:absolute right-4 sm:right-0 top-14 sm:top-auto sm:mt-2 w-[calc(100vw-2rem)] sm:w-80 rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-[#121922] shadow-xl p-3 z-40"
                >
                  <div className="flex items-center justify-between mb-2">
                    <span className="text-xs font-semibold text-slate-900 dark:text-slate-100">Recent Audit Events</span>
                    <button
                      type="button"
                      onClick={() => {
                        setBellOpen(false);
                        setSection('rbac');
                      }}
                      className="text-[11px] text-blue-600 dark:text-blue-400 hover:underline cursor-pointer"
                    >
                      View all
                    </button>
                  </div>
                  <div className="space-y-1.5 max-h-64 overflow-y-auto" role="list" aria-label="Audit log entries">
                    {(data?.auditLog ?? []).slice(0, 6).map((entry) => (
                      <div key={entry.id} role="listitem" className="text-[11px] rounded-lg border border-slate-100 dark:border-slate-800 p-2">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-mono font-semibold text-slate-800 dark:text-slate-200 truncate">{entry.action}</span>
                          <span className="text-[10px] text-slate-500 dark:text-slate-400 shrink-0 tabular-nums">
                            {new Date(entry.timestamp).toLocaleTimeString([], { hour12: false })}
                          </span>
                        </div>
                        <div className="text-slate-500 dark:text-slate-400 truncate mt-0.5">{entry.detail}</div>
                      </div>
                    ))}
                    {(data?.auditLog?.length ?? 0) === 0 && (
                      <div className="text-[11px] text-slate-500 dark:text-slate-400 py-3 text-center">No events recorded yet.</div>
                    )}
                  </div>
                </div>
              )}
            </div>

            <button
              type="button"
              onClick={() => setDark((prev) => !prev)}
              aria-label={dark ? 'Switch to light theme' : 'Switch to dark theme'}
              className="p-2 rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
            >
              {dark ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
            </button>

            <button
              type="button"
              onClick={() => setSection('settings')}
              aria-label="System settings"
              className="hidden sm:inline-flex p-2 rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
            >
              <Settings className="w-4 h-4" />
            </button>

            <button
              type="button"
              disabled={!canCreateVm}
              title={canCreateVm ? 'Deploy a new virtual machine' : 'Requires vm:create permission'}
              onClick={() => setDeployOpen(true)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" aria-hidden="true" />
              <span className="hidden sm:inline">Deploy VM</span>
            </button>
          </div>
        </header>

        <main id="main-content" className="flex-1 flex flex-col py-4 sm:py-6 pl-[max(1rem,env(safe-area-inset-left))] pr-[max(1rem,env(safe-area-inset-right))] sm:pl-[max(1.5rem,env(safe-area-inset-left))] sm:pr-[max(1.5rem,env(safe-area-inset-right))] max-w-[1920px] w-full mx-auto">
          {loading && !data ? (
            <div className="space-y-4 animate-pulse">
              <div className="h-8 w-56 rounded bg-slate-200 dark:bg-slate-800" />
              <div className="grid grid-cols-1 sm:grid-cols-4 gap-4">
                {[0, 1, 2, 3].map((i) => <div key={i} className="h-24 rounded-lg bg-slate-200 dark:bg-slate-800" />)}
              </div>
              <div className="h-72 rounded-lg bg-slate-200 dark:bg-slate-800" />
            </div>
          ) : error && !data ? (
            <div className="p-6 rounded-lg bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
              {error}
            </div>
          ) : data ? (
            <ErrorBoundary key={section} inline sectionLabel={SECTION_LABELS[section]}>
            <Suspense
              fallback={
                <div className="space-y-4 animate-pulse" aria-busy="true" aria-label="Loading module">
                  <div className="h-7 w-48 rounded bg-slate-200 dark:bg-slate-800" />
                  <div className="h-56 rounded-lg bg-slate-200 dark:bg-slate-800" />
                </div>
              }
            >
              {section === 'overview' && (
                <OverviewView data={data} widgets={widgets} onChangeWidgets={handleChangeWidgets} onNavigate={setSection} dark={dark} />
              )}
              {section === 'cluster' && (
                <ClusterHAView data={data} role={role} token={token} dark={dark} onToggleMaintenance={handleToggleMaintenance} apiFetch={apiFetch} />
              )}
              {section === 'cluster-ops' && (
                <ClusterOpsView data={data} role={role} token={token} dark={dark} apiFetch={apiFetch} onToggleMaintenance={handleToggleMaintenance} />
              )}
              {section === 'instances' && (
                <InstancesView
                  instances={data.instances}
                  nodes={data.nodes}
                  networks={data.networks}
                  role={role}
                  authToken={token}
                  apiFetch={apiFetch}
                  onUnauthorized={handleForceExpire}
                  onAction={handleVMAction}
                  onUpdateVM={handleUpdateVM}
                  onRollbackSnapshot={handleRollbackSnapshot}
                  onOpenMigrate={(vm) => setMigrateVm(vm)}
                  onDelete={handleDeleteVM}
                />
              )}
              {section === 'windows' && <WindowsProfilesView apiFetch={apiFetch} />}
              {section === 'storage' && (
                <StorageView
                  data={data}
                  role={role}
                  apiFetch={apiFetch}
                  onAddStorage={handleAddStorage}
                  onUpdateStorage={handleUpdateStorage}
                  onDeleteStorage={handleDeleteStorage}
                  onListRbd={handleListRbd}
                  onCreateRbd={handleCreateRbd}
                  onDeleteRbd={handleDeleteRbd}
                />
              )}
              {section === 'images' && (
                <ImagesCloudInitView
                  data={data}
                  role={role}
                  apiFetch={apiFetch}
                  onAddImage={handleAddImage}
                  onUploadImage={handleUploadImage}
                  onDeleteImage={handleDeleteImage}
                  onSaveTemplate={handleSaveTemplate}
                  onDeleteTemplate={handleDeleteTemplate}
                  onDeployFromTemplate={handleDeployFromTemplate}
                />
              )}
              {section === 'networks' && (
                <NetworksView
                  data={data}
                  role={role}
                  apiFetch={apiFetch}
                  onAddNetwork={handleAddNetwork}
                  onUpdateNetwork={handleUpdateNetwork}
                  onDeleteNetwork={handleDeleteNetwork}
                  onCreateIpPool={handleCreateIpPool}
                  onUpdateIpPool={handleUpdateIpPool}
                  onDeleteIpPool={handleDeleteIpPool}
                  onAssignIp={handleAssignIp}
                  onReleaseIp={handleReleaseIp}
                />
              )}
              {section === 'firewall' && (
                <FirewallView data={data} role={role} apiFetch={apiFetch} onUpdateOverview={setData} onNotify={notify} />
              )}
              {section === 'topology' && <TopologyView data={data} />}
              {section === 'snapshots' && (
                <SnapshotsView data={data} role={role} apiFetch={apiFetch} onUpdateOverview={setData} onNotify={notify} />
              )}
              {section === 'backups' && (
                <BackupsView
                  data={data}
                  role={role}
                  onRunJob={handleRunBackup}
                  onDeleteJob={handleDeleteBackup}
                  onRestoreArchive={handleRestoreArchive}
                  onDeleteArchive={handleDeleteArchive}
                  onCreateJob={handleCreateBackup}
                />
              )}
              {section === 'reports' && <ReportsView data={data} dark={dark} apiFetch={apiFetch} />}
              {section === 'ceph-monitor' && <CephMonitorView data={data} apiFetch={apiFetch} />}
              {section === 'ceph-management' && (
                <CephManagementView data={data} role={role} apiFetch={apiFetch} onUpdateOverview={setData} onNotify={notify} />
              )}
              {section === 'terminal' && <TerminalView apiFetch={apiFetch} />}
              {(section === 'docker' || section === 'podman' || section === 'vagrant' || section === 'kubernetes') && (
                <OrchestratorView
                  key={section}
                  kind={section}
                  data={data}
                  role={role}
                  token={token}
                  dark={dark}
                  apiFetch={apiFetch}
                  onUpdateOverview={setData}
                  onNotify={notify}
                />
              )}
              {section === 'migration' && (
                <MigrationView data={data} role={role} token={token} dark={dark} apiFetch={apiFetch} onUpdateOverview={setData} onNotify={notify} />
              )}
              {section === 'vmware' && (
                <VMwareView data={data} role={role} token={token} dark={dark} apiFetch={apiFetch} onUpdateOverview={setData} onNotify={notify} />
              )}
              {section === 'proxmox' && (
                <ProxmoxView
                  data={data}
                  role={role}
                  token={token}
                  dark={dark}
                  apiFetch={apiFetch}
                  onUpdateOverview={setData}
                  onNotify={notify}
                  onNavigate={setSection}
                />
              )}
              {section === 'rbac' && (
                <RBACView
                  data={data}
                  role={role}
                  currentUserId={authUser.id}
                  apiFetch={apiFetch}
                  onCreateUser={handleCreateUser}
                  onDeleteUser={handleDeleteUser}
                  onCreateToken={handleCreateToken}
                  onRevokeToken={handleRevokeToken}
                  onVerifyAudit={handleVerifyAudit}
                  onExportSiem={handleExportSiem}
                />
              )}
              {section === 'settings' && <SettingsView data={data} apiFetch={apiFetch} />}
            </Suspense>
            </ErrorBoundary>
          ) : null}
          <div className="mt-auto">
            <DashboardFooter />
          </div>
        </main>
      </div>

      {data && deployOpen && (
        <Suspense fallback={null}>
          <DeployVMModal
            open={deployOpen}
            onClose={() => setDeployOpen(false)}
            nodes={data.nodes}
            storages={data.storages}
            networks={data.networks}
            images={data.images}
            apiFetch={apiFetch}
            onDeploy={handleDeploy}
          />
        </Suspense>
      )}

      {data && migrateVm && (
        <Suspense fallback={null}>
          <MigrateVMModal
            vm={migrateVm}
            nodes={data.nodes}
            storages={data.storages}
            onClose={() => setMigrateVm(null)}
            onMigrate={handleMigrate}
            onMigrateRbd={handleMigrateRbd}
          />
        </Suspense>
      )}

      {searchOpen && (
        <div
          className="fixed inset-0 z-50 flex items-start justify-center pt-8 sm:pt-20 p-4 bg-slate-950/60 backdrop-blur-xs"
          role="dialog"
          aria-modal="true"
          aria-label="Quick module search"
          onClick={() => setSearchOpen(false)}
        >
          <div
            className="w-full max-w-md rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-[#121922] shadow-2xl overflow-hidden"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center gap-2 px-4 py-3 border-b border-slate-200 dark:border-slate-800">
              <Search className="w-4 h-4 text-slate-500 dark:text-slate-400 shrink-0" aria-hidden="true" />
              <input
                ref={searchInputRef}
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                aria-label="Quick search modules"
                placeholder="Jump to module (e.g. Ceph, Docker, VMware, Firewall)…"
                className="flex-1 bg-transparent text-xs text-slate-900 dark:text-slate-100 rounded-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-blue-500"
              />
              <button
                type="button"
                onClick={() => setSearchOpen(false)}
                aria-label="Close search"
                className="min-w-6 min-h-6 inline-flex items-center justify-center p-1.5 text-slate-500 dark:text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>
            <div className="max-h-[min(18rem,calc(100dvh-7rem))] overflow-y-auto p-1.5">
              {filteredSections.length === 0 ? (
                <div className="px-3 py-6 text-center text-xs text-slate-500 dark:text-slate-400">No matching modules.</div>
              ) : (
                filteredSections.map((key) => (
                  <button
                    key={key}
                    type="button"
                    onClick={() => {
                      setSection(key);
                      setSearchOpen(false);
                    }}
                    className={`w-full flex items-center justify-between px-3 py-2 text-xs rounded-lg text-left cursor-pointer ${
                      section === key
                        ? 'bg-blue-50 text-blue-700 dark:bg-blue-500/15 dark:text-blue-300'
                        : 'text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800'
                    }`}
                  >
                    <span className="font-medium">{SECTION_LABELS[key]}</span>
                    <span className="font-mono text-[10px] text-slate-500 dark:text-slate-400">{key}</span>
                  </button>
                ))
              )}
            </div>
          </div>
        </div>
      )}

      {toast && (
        <div
          role="status"
          aria-live="polite"
          className={`fixed bottom-[max(1rem,env(safe-area-inset-bottom))] right-[max(1rem,env(safe-area-inset-right))] left-4 sm:left-auto z-50 px-4 py-2.5 rounded-md shadow-lg text-xs font-medium border ${
            toast.kind === 'ok'
              ? 'bg-slate-900 text-white border-slate-700 dark:bg-slate-100 dark:text-slate-900 dark:border-slate-300'
              : 'bg-rose-600 text-white border-rose-500'
          }`}
        >
          {toast.message}
        </div>
      )}
    </div>
  );
}
