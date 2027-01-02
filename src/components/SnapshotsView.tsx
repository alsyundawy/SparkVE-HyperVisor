import { useState, type FormEvent } from 'react';
import { Camera, Clock, Edit3, Play, Plus, ShieldCheck } from 'lucide-react';
import type { ClusterOverview, Role, SnapshotPolicy } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';
import { ConfirmButton } from './ConfirmButton';

interface SnapshotsViewProps {
  data: ClusterOverview;
  role: Role;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onUpdateOverview: (overview: ClusterOverview) => void;
  onNotify: (message: string, kind?: 'ok' | 'err') => void;
}

export function SnapshotsView({ data, role, apiFetch, onUpdateOverview, onNotify }: SnapshotsViewProps) {
  const canManage = hasPermission(role, 'backup:manage');

  const [editingPolicy, setEditingPolicy] = useState<SnapshotPolicy | null>(null);
  const [name, setName] = useState('');
  const [targetScope, setTargetScope] = useState('');
  const [schedule, setSchedule] = useState('0 */6 * * *');
  const [retentionCount, setRetentionCount] = useState(7);
  const [includeRam, setIncludeRam] = useState(false);
  const [formError, setFormError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const vmSnapshotsCount = data.instances.reduce((sum, vm) => sum + (vm.snapshots?.length ?? 0), 0);

  const resetForm = () => {
    setEditingPolicy(null);
    setName('');
    setTargetScope('');
    setSchedule('0 */6 * * *');
    setRetentionCount(7);
    setIncludeRam(false);
    setFormError('');
  };

  const startEditPolicy = (policy: SnapshotPolicy) => {
    setEditingPolicy(policy);
    setName(policy.name);
    setTargetScope(policy.targetScope);
    setSchedule(policy.schedule);
    setRetentionCount(policy.retentionCount);
    setIncludeRam(policy.includeRam);
    setFormError('');
  };

  const handleSavePolicy = async (e: FormEvent) => {
    e.preventDefault();
    setFormError('');
    setSubmitting(true);
    try {
      const url = editingPolicy
        ? `/api/snapshots/policies/${encodeURIComponent(editingPolicy.id)}`
        : '/api/snapshots/policies';
      const method = editingPolicy ? 'PUT' : 'POST';
      const res = await apiFetch<{ policy: SnapshotPolicy; overview: ClusterOverview }>(url, {
        method,
        body: JSON.stringify({
          name: name.trim(),
          targetScope: targetScope.trim(),
          schedule: schedule.trim(),
          retentionCount: Number(retentionCount),
          includeRam,
          enabled: editingPolicy ? editingPolicy.enabled : true,
        }),
      });
      onUpdateOverview(res.overview);
      onNotify(`${editingPolicy ? 'Updated' : 'Saved'} snapshot policy "${res.policy.name}"`);
      resetForm();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Unable to save snapshot policy.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleTogglePolicy = async (policy: SnapshotPolicy) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(
        `/api/snapshots/policies/${encodeURIComponent(policy.id)}`,
        {
          method: 'PUT',
          body: JSON.stringify({
            name: policy.name,
            targetScope: policy.targetScope,
            schedule: policy.schedule,
            retentionCount: policy.retentionCount,
            includeRam: policy.includeRam,
            enabled: !policy.enabled,
          }),
        },
      );
      onUpdateOverview(res.overview);
      onNotify(`${policy.enabled ? 'Disabled' : 'Enabled'} snapshot policy "${policy.name}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Update failed', 'err');
    }
  };

  const handleDeletePolicy = async (policy: SnapshotPolicy) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(
        `/api/snapshots/policies/${encodeURIComponent(policy.id)}`,
        { method: 'DELETE' },
      );
      onUpdateOverview(res.overview);
      if (editingPolicy?.id === policy.id) resetForm();
      onNotify(`Removed snapshot policy "${policy.name}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleRunNow = async (scope: string) => {
    try {
      const res = await apiFetch<{ created?: unknown[]; errors?: Array<{ vm?: string; error?: string }> }>('/api/snapshots/run', {
        method: 'POST',
        body: JSON.stringify({ targetScope: scope }),
      });
      const errCount = res.errors?.length ?? 0;
      const okCount = res.created?.length ?? 0;
      if (errCount > 0) {
        onNotify(`Snapshot finished with ${errCount} error(s) (${okCount} created) for ${scope}`, 'err');
      } else {
        onNotify(`Snapshot completed (${okCount} created) for ${scope}`);
      }
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Snapshot execution unavailable', 'err');
    }
  };

  const inputClass =
    'w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40';
  const labelClass = 'block text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 mb-1';

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Snapshot Policies"
        subtitle="Schedule automated VM disk/RAM snapshot retention policies. Execution requires live libvirt/QEMU runtime."
        ribbon="SNAPSHOT"
        tone="violet"
        icon={<Camera className="w-5 h-5" />}
      />

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard label="POLICIES" value={data.snapshotPolicies.length} subtext="Saved schedules" ribbon="POLICY" tone="violet" icon={<Clock className="w-4 h-4" />} />
        <RibbonKpiCard label="VM SNAPSHOTS" value={vmSnapshotsCount} subtext="Recorded on instances" ribbon="SNAPS" tone="blue" icon={<Camera className="w-4 h-4" />} />
        <RibbonKpiCard label="ENABLED" value={data.snapshotPolicies.filter((p) => p.enabled).length} subtext="Active policy rules" ribbon="ACTIVE" tone="emerald" icon={<ShieldCheck className="w-4 h-4" />} />
        <RibbonKpiCard
          label="EXECUTION"
          value={data.hypervisorAvailable ? 'Ready' : 'Offline'}
          subtext={data.hypervisorAvailable ? 'Libvirt available' : 'Returns HTTP 503'}
          ribbon={data.hypervisorAvailable ? 'OK' : '503'}
          tone={data.hypervisorAvailable ? 'emerald' : 'amber'}
          icon={<Play className="w-4 h-4" />}
        />
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-12 gap-5">
        <section className="xl:col-span-4 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
              {editingPolicy ? `Edit Policy — ${editingPolicy.name}` : 'Create Snapshot Policy'}
            </h2>
            {editingPolicy && (
              <button type="button" onClick={resetForm} className="text-xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer">
                Cancel
              </button>
            )}
          </div>
          <form onSubmit={handleSavePolicy} className="space-y-3">
            <div>
              <label className={labelClass} htmlFor="snap-name">Policy Name</label>
              <input id="snap-name" required value={name} onChange={(e) => setName(e.target.value)} placeholder="hourly-db-tier" className={inputClass} />
            </div>
            <div>
              <label className={labelClass} htmlFor="snap-scope">Target Scope</label>
              <input id="snap-scope" required value={targetScope} onChange={(e) => setTargetScope(e.target.value)} placeholder="all-running-vms or tag:production" className={inputClass} />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div>
                <label className={labelClass} htmlFor="snap-sched">Cron Schedule</label>
                <input id="snap-sched" required value={schedule} onChange={(e) => setSchedule(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor="snap-ret">Retention Count</label>
                <input id="snap-ret" type="number" min={1} max={365} value={retentionCount} onChange={(e) => setRetentionCount(Number(e.target.value))} className={inputClass} />
              </div>
            </div>
            <label className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
              <input type="checkbox" checked={includeRam} onChange={(e) => setIncludeRam(e.target.checked)} />
              Include guest RAM state
            </label>
            {formError && (
              <div className="text-xs text-rose-600 dark:text-rose-400 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2">
                {formError}
              </div>
            )}
            <button
              type="submit"
              disabled={!canManage || submitting}
              className="w-full inline-flex items-center justify-center gap-1.5 px-4 py-2 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" aria-hidden="true" />
              {submitting ? 'Saving…' : editingPolicy ? 'Update Snapshot Policy' : 'Save Snapshot Policy'}
            </button>
          </form>
        </section>

        <section className="xl:col-span-8 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 min-w-0">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Saved Snapshot Policies</h2>
          {data.snapshotPolicies.length === 0 ? (
            <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-6 py-12 text-center">
              <Camera className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
              <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No snapshot policies yet</div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">Define a retention schedule for automated VM snapshots.</p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[600px] text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] uppercase tracking-wide text-slate-500 dark:text-slate-400">
                    <th scope="col" className="py-2 pr-3">Policy</th>
                    <th scope="col" className="py-2 px-3">Scope</th>
                    <th scope="col" className="py-2 px-3">Schedule</th>
                    <th scope="col" className="py-2 px-3">Keep</th>
                    <th scope="col" className="py-2 px-3">State</th>
                    <th scope="col" className="py-2 pl-3 text-right">Actions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                  {data.snapshotPolicies.map((p) => (
                    <tr key={p.id}>
                      <td className="py-2.5 pr-3 font-semibold text-slate-900 dark:text-slate-100">
                        <div>{p.name}</div>
                        <div className="text-[11px] font-normal text-slate-500 dark:text-slate-400">
                          {p.includeRam ? 'Disk + RAM' : 'Disk only'}
                        </div>
                      </td>
                      <td className="py-2.5 px-3 font-mono text-[11px] text-slate-600 dark:text-slate-400">{p.targetScope}</td>
                      <td className="py-2.5 px-3 font-mono text-[11px]">{p.schedule}</td>
                      <td className="py-2.5 px-3 font-mono tabular-nums">{p.retentionCount}</td>
                      <td className="py-2.5 px-3">
                        <button
                          type="button"
                          disabled={!canManage}
                          onClick={() => void handleTogglePolicy(p)}
                          className="text-[11px] font-mono underline text-blue-600 dark:text-blue-400 disabled:opacity-40 cursor-pointer"
                        >
                          {p.enabled ? 'enabled' : 'disabled'}
                        </button>
                      </td>
                      <td className="py-2.5 pl-3">
                        <div className="flex items-center justify-end gap-1.5">
                          <button
                            type="button"
                            disabled={!canManage}
                            onClick={() => void handleRunNow(p.targetScope)}
                            className="inline-flex items-center gap-1 px-2 py-1 rounded border border-blue-300 dark:border-blue-700 text-blue-700 dark:text-blue-300 text-[11px] disabled:opacity-40 cursor-pointer"
                          >
                            <Play className="w-3 h-3" aria-hidden="true" />
                            Run Now
                          </button>
                          <button
                            type="button"
                            disabled={!canManage}
                            onClick={() => startEditPolicy(p)}
                            aria-label={`Edit ${p.name}`}
                            className="p-1.5 rounded border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
                          >
                            <Edit3 className="w-3.5 h-3.5" aria-hidden="true" />
                          </button>
                          <ConfirmButton
                            disabled={!canManage}
                            onConfirm={() => void handleDeletePolicy(p)}
                            ariaLabel={`Delete ${p.name}`}
                            title={`Delete ${p.name}`}
                            className="p-1.5 rounded border border-rose-200 dark:border-rose-900 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-40 cursor-pointer"
                          />
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
