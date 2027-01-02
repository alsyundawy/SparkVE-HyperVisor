import { useEffect, useState, type FormEvent } from 'react';
import {
  Activity,
  ArrowLeftRight,
  CheckCircle2,
  Cloud,
  Edit3,
  Monitor,
  Play,
  Plus,
  RefreshCw,
  Search,
  Server,
  Settings2,
  TrendingUp,
  Zap,
} from 'lucide-react';
import type { ClusterOverview, IntegrationConnection, Role } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import { getSubsystemBadge } from '../utils/subsystemTier';
import { VMwareAnalyticsTab } from './ops-analytics/vmware/VMwareAnalyticsTab';
import { VMwareTelemetryTab } from './ops-analytics/vmware/VMwareTelemetryTab';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';
import { ConfirmButton } from './ConfirmButton';

interface VMwareViewProps {
  data: ClusterOverview;
  role: Role;
  token?: string | null;
  dark?: boolean;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onUpdateOverview: (overview: ClusterOverview) => void;
  onNotify: (message: string, kind?: 'ok' | 'err') => void;
}

type VMwareSectionTab = 'overview' | 'telemetry' | 'analytics';
type VMwareTab = 'vms' | 'infrastructure' | 'conversions';

export function VMwareView({ data, role, token, dark, apiFetch, onUpdateOverview, onNotify }: VMwareViewProps) {
  const canManage = hasPermission(role, 'cluster:manage');
  const connections = data.integrations.filter((c) => c.provider === 'vmware');
  const conversions = data.migrationPlans.filter((m) => m.sourceType === 'vmware-v2v');
  const toolProbes = data.host.subsystems.filter((s) => s.id === 'govc' || s.id === 'virt_v2v');

  const [sectionTab, setSectionTab] = useState<VMwareSectionTab>('overview');
  const [domDark, setDomDark] = useState<boolean>(
    () => typeof document !== 'undefined' && document.documentElement.classList.contains('dark'),
  );

  useEffect(() => {
    if (dark !== undefined || typeof document === 'undefined') return;
    const root = document.documentElement;
    const observer = new MutationObserver(() => {
      setDomDark(root.classList.contains('dark'));
    });
    observer.observe(root, { attributes: true, attributeFilter: ['class'] });
    return () => observer.disconnect();
  }, [dark]);

  const resolvedDark = dark ?? domDark;
  const [tab, setTab] = useState<VMwareTab>('vms');
  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const normalizedSearch = search.trim().toLowerCase();
  const filteredConversions = conversions.filter((m) => {
    const matchesQuery =
      normalizedSearch === '' ||
      m.vmName.toLowerCase().includes(normalizedSearch) ||
      m.sourceRef.toLowerCase().includes(normalizedSearch) ||
      m.targetNode.toLowerCase().includes(normalizedSearch);
    const matchesStatus =
      statusFilter === 'all' ||
      (statusFilter === 'running' && m.status === 'planned') ||
      (statusFilter === 'stopped' && m.status === 'unavailable');
    return matchesQuery && matchesStatus;
  });
  const [modalOpen, setModalOpen] = useState(false);
  const [editingConn, setEditingConn] = useState<IntegrationConnection | null>(null);

  const [connName, setConnName] = useState('');
  const [endpointUrl, setEndpointUrl] = useState('');
  const [username, setUsername] = useState('');
  const [datacenter, setDatacenter] = useState('');
  const [secretRef, setSecretRef] = useState('');
  const [verifyTls, setVerifyTls] = useState(true);
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);

  const primaryConn = connections[0] ?? null;

  useEffect(() => {
    if (!modalOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setModalOpen(false);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [modalOpen]);

  const openCreateModal = () => {
    setEditingConn(null);
    setConnName('');
    setEndpointUrl('');
    setUsername('');
    setDatacenter('');
    setSecretRef('');
    setVerifyTls(true);
    setFormError('');
    setModalOpen(true);
  };

  const openEditModal = (conn: IntegrationConnection) => {
    setEditingConn(conn);
    setConnName(conn.name);
    setEndpointUrl(conn.endpointUrl);
    setUsername(conn.username);
    setDatacenter(conn.datacenter ?? '');
    setSecretRef(conn.secretRef ?? '');
    setVerifyTls(conn.verifyTls);
    setFormError('');
    setModalOpen(true);
  };

  const handleSaveConnection = async (e: FormEvent) => {
    e.preventDefault();
    setFormError('');
    setSaving(true);
    try {
      const url = editingConn
        ? `/api/integrations/vmware/${encodeURIComponent(editingConn.id)}`
        : '/api/integrations/vmware';
      const method = editingConn ? 'PUT' : 'POST';
      const res = await apiFetch<{ connection: IntegrationConnection; overview: ClusterOverview }>(
        url,
        {
          method,
          body: JSON.stringify({
            name: connName.trim(),
            endpointUrl: endpointUrl.trim(),
            username: username.trim(),
            datacenter: datacenter.trim(),
            secretRef: secretRef.trim(),
            verifyTls,
          }),
        },
      );
      onUpdateOverview(res.overview);
      setModalOpen(false);
      setEditingConn(null);
      setEndpointUrl('');
      onNotify(`${editingConn ? 'Updated' : 'Saved'} vCenter connection "${res.connection.name}" (no plaintext secret stored)`);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Unable to save vCenter connection.');
    } finally {
      setSaving(false);
    }
  };

  const handleTest = async (conn: IntegrationConnection) => {
    try {
      await apiFetch(`/api/integrations/vmware/${encodeURIComponent(conn.id)}/test`, { method: 'POST' });
      onNotify(`Connection "${conn.name}" verified`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'vCenter probe unavailable', 'err');
    }
  };

  const handleDeleteConn = async (conn: IntegrationConnection) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(
        `/api/integrations/vmware/${encodeURIComponent(conn.id)}`,
        { method: 'DELETE' },
      );
      onUpdateOverview(res.overview);
      onNotify(`Removed vCenter connection "${conn.name}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const inputClass =
    'w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40';

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="VMware Integration"
        subtitle="Discover, manage, and plan conversions of VMware vSphere virtual machines and ESXi infrastructure to SparkVE-HyperVisor."
        ribbon="VMWARE"
        tone="blue"
        icon={<Cloud className="w-5 h-5" />}
        actions={
          <>
            <button
              type="button"
              onClick={() => primaryConn && void handleTest(primaryConn)}
              disabled={!primaryConn || !canManage}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <RefreshCw className="w-3.5 h-3.5" aria-hidden="true" />
              Refresh
            </button>
            <button
              type="button"
              disabled={!canManage}
              onClick={openCreateModal}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <Settings2 className="w-3.5 h-3.5" aria-hidden="true" />
              Configure vCenter
            </button>
          </>
        }
      />

      <div
        role="tablist"
        aria-label="VMware Integration sections"
        onKeyDown={(e) => handleTabListKeyDown(e, ['overview', 'telemetry', 'analytics'] as const, sectionTab, setSectionTab)}
        className="flex flex-wrap items-center gap-1.5"
      >
        {(
          [
            { id: 'overview', label: 'Overview / Plans', icon: Cloud },
            { id: 'telemetry', label: 'Telemetry', icon: Activity },
            { id: 'analytics', label: 'Analytics', icon: TrendingUp },
          ] as const
        ).map(({ id, label, icon: TabIcon }) => {
          const active = sectionTab === id;
          return (
            <button
              key={id}
              type="button"
              role="tab"
              id={`vmware-tab-${id}`}
              aria-selected={active}
              aria-controls={`vmware-panel-${id}`}
              tabIndex={active ? 0 : -1}
              onClick={() => setSectionTab(id)}
              className={`inline-flex items-center gap-2 px-3 py-1.5 text-xs font-semibold rounded-lg border transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
                active
                  ? 'bg-indigo-600 text-white border-indigo-600'
                  : 'bg-slate-50 dark:bg-[#0B1016] text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
            >
              <TabIcon className="w-3.5 h-3.5" aria-hidden="true" />
              {label}
            </button>
          );
        })}
      </div>

      {sectionTab === 'overview' && (
        <div
          role="tabpanel"
          id="vmware-panel-overview"
          aria-labelledby="vmware-tab-overview"
          className="space-y-5"
        >
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] px-5 py-4">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3 min-w-0">
            <div className="w-9 h-9 rounded-lg bg-emerald-50 dark:bg-emerald-500/15 flex items-center justify-center shrink-0">
              <Server className="w-4 h-4 text-emerald-600 dark:text-emerald-300" aria-hidden="true" />
            </div>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <div className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                  vCenter Connection Endpoint
                </div>
                <span className="inline-flex items-center rounded-md border border-amber-200 dark:border-amber-500/35 bg-amber-50 dark:bg-amber-950/50 px-1.5 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide text-amber-800 dark:text-amber-200">
                  Endpoint
                </span>
              </div>
              <div className="text-xs text-slate-500 dark:text-slate-400 font-mono truncate">
                {primaryConn
                  ? `${primaryConn.name} · ${primaryConn.endpointUrl} (${primaryConn.secretRef || 'no secretRef'})`
                  : 'No vCenter endpoint configured yet — click Configure vCenter to save metadata.'}
              </div>
            </div>
          </div>
          <button
            type="button"
            disabled={!primaryConn || !canManage}
            onClick={() => primaryConn && void handleTest(primaryConn)}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-amber-300 dark:border-amber-700 text-amber-800 dark:text-amber-300 hover:bg-amber-50 dark:hover:bg-amber-950/30 disabled:opacity-45 whitespace-nowrap shrink-0 cursor-pointer"
          >
            <Zap className="w-3.5 h-3.5" aria-hidden="true" />
            Test Connection
          </button>
        </div>
      </section>

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard
          label="TOTAL VMS"
          value="—"
          subtext={primaryConn ? 'Not connected · govc required' : 'Not connected'}
          ribbon="VMS"
          tone="blue"
          icon={<Monitor className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="RUNNING VMS"
          value="—"
          subtext={primaryConn ? 'Not connected · govc required' : 'Not connected'}
          ribbon="RUNNING"
          tone="emerald"
          icon={<Play className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="ACTIVE JOBS"
          value={conversions.length}
          subtext="Queued virt-v2v plans"
          ribbon="JOBS"
          tone="amber"
          icon={<ArrowLeftRight className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="COMPLETED"
          value="—"
          subtext="Not connected · no live vCenter runs"
          ribbon="DONE"
          tone="violet"
          icon={<CheckCircle2 className="w-4 h-4" />}
        />
      </div>

      <div
        role="tablist"
        aria-label="VMware inventory views"
        onKeyDown={(e) => handleTabListKeyDown(e, ['vms', 'infrastructure', 'conversions'] as const, tab, setTab)}
        className="inline-flex flex-wrap items-center gap-1 p-1 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922]"
      >
        {(
          [
            { id: 'vms', label: 'Virtual Machines', icon: Monitor },
            { id: 'infrastructure', label: 'Infrastructure', icon: Server },
            { id: 'conversions', label: 'Conversions', icon: ArrowLeftRight },
          ] as const
        ).map(({ id, label, icon: TabIcon }) => (
          <button
            key={id}
            type="button"
            role="tab"
            id={`vmware-subtab-${id}`}
            aria-selected={tab === id}
            aria-controls={`vmware-subpanel-${id}`}
            tabIndex={tab === id ? 0 : -1}
            onClick={() => setTab(id)}
            className={`inline-flex items-center gap-1.5 px-3.5 py-1.5 text-xs font-medium rounded-lg transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
              tab === id
                ? 'bg-blue-600 text-white'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <TabIcon className="w-3.5 h-3.5" aria-hidden="true" />
            {label}
          </button>
        ))}
      </div>

      {tab === 'vms' && (
        <section role="tabpanel" id="vmware-subpanel-vms" aria-labelledby="vmware-subtab-vms" className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-4 min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Discovered Virtual Machines</h2>
            <div className="flex flex-wrap items-center gap-2 w-full sm:w-auto">
              <div className="relative flex-1 min-w-[140px] sm:flex-none">
                <Search className="w-3.5 h-3.5 absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400" aria-hidden="true" />
                <input
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  aria-label="Search VMware virtual machines"
                  placeholder="Search VMs…"
                  className="w-full sm:w-44 pl-8 pr-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <select
                value={statusFilter}
                onChange={(e) => setStatusFilter(e.target.value)}
                aria-label="Filter VM status"
                className="px-2.5 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              >
                <option value="all">All VMs</option>
                <option value="running">Powered On</option>
                <option value="stopped">Powered Off</option>
              </select>
            </div>
          </div>

          <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-6 py-12 text-center space-y-2">
            <Cloud className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600" aria-hidden="true" />
            <div className="text-sm font-medium text-slate-700 dark:text-slate-300">
              {primaryConn ? 'vCenter inventory not connected' : 'No vCenter inventory discovered'}
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-400">
              Real discovery requires <span className="font-mono">govc</span> / <span className="font-mono">virt-v2v</span> installed on the management host and a reachable vCenter endpoint.
            </p>
            {(normalizedSearch !== '' || statusFilter !== 'all') && (
              <div className="pt-1 flex items-center justify-center gap-2 text-xs text-slate-600 dark:text-slate-400">
                <span>
                  Active filter: {normalizedSearch ? `"${search.trim()}"` : 'any name'} · {statusFilter} ({filteredConversions.length} matching conversion plan(s))
                </span>
                <button
                  type="button"
                  onClick={() => { setSearch(''); setStatusFilter('all'); }}
                  className="text-blue-600 dark:text-blue-400 hover:underline cursor-pointer"
                >
                  Clear filters
                </button>
              </div>
            )}
          </div>
        </section>
      )}

      {tab === 'infrastructure' && (
        <div role="tabpanel" id="vmware-subpanel-infrastructure" aria-labelledby="vmware-subtab-infrastructure" className="grid grid-cols-1 lg:grid-cols-2 gap-5">
          <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Saved vCenter Profiles</h2>
            {connections.length === 0 ? (
              <div className="text-xs text-slate-500 dark:text-slate-400 py-4">No connections configured yet.</div>
            ) : (
              <div className="space-y-2">
                {connections.map((c) => (
                  <div key={c.id} className="flex items-center justify-between gap-3 rounded-lg border border-slate-200 dark:border-slate-800 p-3">
                    <div className="min-w-0">
                      <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{c.name}</div>
                      <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 truncate">{c.endpointUrl}</div>
                      <div className="text-[11px] text-slate-500 dark:text-slate-400">
                        {c.username} · DC: {c.datacenter || '—'} · TLS Verify: {c.verifyTls ? 'On' : 'Off'}
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      <button
                        type="button"
                        disabled={!canManage}
                        onClick={() => void handleTest(c)}
                        className="px-2.5 py-1 rounded border border-slate-300 dark:border-slate-700 text-[11px] hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
                      >
                        Test
                      </button>
                      <button
                        type="button"
                        disabled={!canManage}
                        onClick={() => openEditModal(c)}
                        aria-label={`Edit ${c.name}`}
                        className="p-1.5 rounded border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
                      >
                        <Edit3 className="w-3.5 h-3.5" aria-hidden="true" />
                      </button>
                      <ConfirmButton
                        disabled={!canManage}
                        onConfirm={() => void handleDeleteConn(c)}
                        ariaLabel={`Delete ${c.name}`}
                        title={`Delete ${c.name}`}
                        className="p-1.5 rounded border border-rose-200 dark:border-rose-900 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-40 cursor-pointer"
                      />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>

          <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Host Conversion Tool Probes</h2>
            <div className="space-y-2">
              {toolProbes.map((t) => {
                const badge = getSubsystemBadge(t);
                return (
                  <div key={t.id} className="flex items-start justify-between gap-3 rounded-lg border border-slate-200 dark:border-slate-800 p-3">
                    <div>
                      <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{t.name}</div>
                      <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">{t.reason}</div>
                    </div>
                    <span className={`px-2 py-0.5 rounded-md border font-mono text-[10px] uppercase shrink-0 ${badge.pillCls}`}>
                      {badge.shortLabel}
                    </span>
                  </div>
                );
              })}
            </div>
          </section>
        </div>
      )}

      {tab === 'conversions' && (
        <section role="tabpanel" id="vmware-subpanel-conversions" aria-labelledby="vmware-subtab-conversions" className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
          <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">virt-v2v Conversion Queue</h2>
            {(normalizedSearch !== '' || statusFilter !== 'all') && (
              <button
                type="button"
                onClick={() => { setSearch(''); setStatusFilter('all'); }}
                className="text-xs text-blue-600 dark:text-blue-400 hover:underline cursor-pointer"
              >
                Clear filters ({filteredConversions.length}/{conversions.length})
              </button>
            )}
          </div>
          {filteredConversions.length === 0 ? (
            <div className="text-xs text-slate-600 dark:text-slate-400 py-6">
              {conversions.length === 0
                ? <>No VMware conversion plans queued. Use Migration Center to stage a <span className="font-mono">vmware-v2v</span> job plan.</>
                : 'No conversion plans match the active search/status filter.'}
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[600px] text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] uppercase tracking-wide text-slate-600 dark:text-slate-400">
                    <th scope="col" className="py-2 pr-3">VM</th>
                    <th scope="col" className="py-2 px-3">Source</th>
                    <th scope="col" className="py-2 px-3">Target</th>
                    <th scope="col" className="py-2 pl-3">Status</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                  {filteredConversions.map((m) => (
                    <tr key={m.id}>
                      <td className="py-2.5 pr-3 font-semibold">{m.vmName}</td>
                      <td className="py-2.5 px-3 font-mono text-[11px] text-slate-500 dark:text-slate-400">{m.sourceRef}</td>
                      <td className="py-2.5 px-3 font-mono text-[11px]">{m.targetNode} / {m.targetStorage}</td>
                      <td className="py-2.5 pl-3 font-mono uppercase text-[10px]">{m.status}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}
        </div>
      )}

      {sectionTab === 'telemetry' && (
        <div
          role="tabpanel"
          id="vmware-panel-telemetry"
          aria-labelledby="vmware-tab-telemetry"
        >
          <VMwareTelemetryTab token={token ?? null} dark={resolvedDark} />
        </div>
      )}

      {sectionTab === 'analytics' && (
        <div
          role="tabpanel"
          id="vmware-panel-analytics"
          aria-labelledby="vmware-tab-analytics"
        >
          <VMwareAnalyticsTab token={token ?? null} dark={resolvedDark} />
        </div>
      )}

      {modalOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-xs"
          role="dialog"
          aria-modal="true"
          aria-labelledby="vmware-conn-title"
          onClick={() => setModalOpen(false)}
        >
          <div
            className="w-full max-w-md max-h-[90dvh] overflow-y-auto rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 shadow-xl space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <h2 id="vmware-conn-title" className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                {editingConn ? `Edit vCenter — ${editingConn.name}` : 'Configure vCenter Connection'}
              </h2>
              <button type="button" onClick={() => setModalOpen(false)} className="text-xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer">
                Close
              </button>
            </div>
            <p className="text-[11px] text-slate-500 dark:text-slate-400">
              Plaintext passwords are never stored. Provide an environment or vault secret reference (e.g. <span className="font-mono">env:VCENTER_PASSWORD</span>).
            </p>
            <form onSubmit={handleSaveConnection} className="space-y-3">
              <div>
                <label htmlFor="vmware-conn-name" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Profile Name</label>
                <input id="vmware-conn-name" required value={connName} onChange={(e) => setConnName(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label htmlFor="vmware-conn-url" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">vCenter URL</label>
                <input id="vmware-conn-url" required type="url" value={endpointUrl} onChange={(e) => setEndpointUrl(e.target.value)} placeholder="https://vcenter.example.com" className={inputClass} />
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <div>
                  <label htmlFor="vmware-conn-user" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Username</label>
                  <input id="vmware-conn-user" required value={username} onChange={(e) => setUsername(e.target.value)} className={inputClass} />
                </div>
                <div>
                  <label htmlFor="vmware-conn-dc" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Datacenter</label>
                  <input id="vmware-conn-dc" value={datacenter} onChange={(e) => setDatacenter(e.target.value)} className={inputClass} />
                </div>
              </div>
              <div>
                <label htmlFor="vmware-conn-secret" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Secret Reference</label>
                <input id="vmware-conn-secret" value={secretRef} onChange={(e) => setSecretRef(e.target.value)} placeholder="env:VCENTER_PASSWORD" className={inputClass} />
              </div>
              <label className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                <input type="checkbox" checked={verifyTls} onChange={(e) => setVerifyTls(e.target.checked)} />
                Verify TLS certificate
              </label>
              {formError && (
                <div className="text-xs text-rose-600 dark:text-rose-400 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2">
                  {formError}
                </div>
              )}
              <div className="flex justify-end gap-2 pt-1">
                <button type="button" onClick={() => setModalOpen(false)} className="px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 cursor-pointer">
                  Cancel
                </button>
                <button type="submit" disabled={saving} className="inline-flex items-center gap-1 px-3 py-1.5 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer">
                  <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                  {saving ? 'Saving…' : editingConn ? 'Update Profile' : 'Save Profile'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
