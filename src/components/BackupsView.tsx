import { useMemo, useState, useEffect, type FormEvent } from 'react';
import { Archive, CalendarClock, Lock, Play, Plus, RotateCcw, Scissors, X } from 'lucide-react';
import type { BackupArchive, ClusterOverview, Role } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import { StatusText } from './StatusText';
import { ConfirmButton } from './ConfirmButton';
import { SectionHeader } from './ui/SectionHeader';

interface BackupsViewProps {
  data: ClusterOverview;
  role: Role;
  onRunJob: (jobId: string) => Promise<void>;
  onDeleteJob: (jobId: string) => Promise<void>;
  onRestoreArchive: (archiveId: string) => Promise<void>;
  onDeleteArchive: (archiveId: string) => Promise<void>;
  onCreateJob: (payload: {
    name: string;
    targetStorage: string;
    scope: string;
    schedule: string;
    retentionGfs: string;
    mode: 'snapshot' | 'suspend' | 'stop';
    compression: 'zstd' | 'lz4' | 'gzip';
    encryption: boolean;
  }) => Promise<void>;
}

type BackupTab = 'jobs' | 'archives' | 'prune';

interface PrunePolicy {
  keepLast: number;
  keepHourly: number;
  keepDaily: number;
  keepWeekly: number;
  keepMonthly: number;
  keepYearly: number;
}

interface PruneDecision {
  archive: BackupArchive;
  action: 'keep' | 'prune';
  reasons: string[];
  hypothetical: boolean;
}

const DEFAULT_PRUNE_POLICY: PrunePolicy = {
  keepLast: 2,
  keepHourly: 0,
  keepDaily: 7,
  keepWeekly: 4,
  keepMonthly: 3,
  keepYearly: 1,
};

function parseRetentionGfs(input: string): Partial<PrunePolicy> {
  const result: Partial<PrunePolicy> = {};
  const matches = input.toLowerCase().matchAll(/(\d+)\s*([hdwmy])/g);
  for (const match of matches) {
    const count = Number.parseInt(match[1], 10);
    if (!Number.isFinite(count) || count < 0) continue;
    const unit = match[2];
    if (unit === 'h') result.keepHourly = count;
    else if (unit === 'd') result.keepDaily = count;
    else if (unit === 'w') result.keepWeekly = count;
    else if (unit === 'm') result.keepMonthly = count;
    else if (unit === 'y') result.keepYearly = count;
  }
  return result;
}

function isoWeekKey(date: Date): string {
  const copy = new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate()));
  const dayNum = copy.getUTCDay() || 7;
  copy.setUTCDate(copy.getUTCDate() + 4 - dayNum);
  const yearStart = new Date(Date.UTC(copy.getUTCFullYear(), 0, 1));
  const weekNo = Math.ceil((((copy.getTime() - yearStart.getTime()) / 86_400_000) + 1) / 7);
  return `${copy.getUTCFullYear()}-W${String(weekNo).padStart(2, '0')}`;
}

function evaluatePruneGroup(
  archives: readonly BackupArchive[],
  policy: PrunePolicy,
  hypothetical: boolean,
): PruneDecision[] {
  const sorted = [...archives].sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
  const reasonsMap = new Map<string, string[]>();
  const addReason = (id: string, reason: string) => {
    const existing = reasonsMap.get(id);
    if (existing) existing.push(reason);
    else reasonsMap.set(id, [reason]);
  };

  let keptLast = 0;
  for (const arc of sorted) {
    if (keptLast < policy.keepLast) {
      addReason(arc.id, `keep-last (${keptLast + 1}/${policy.keepLast})`);
      keptLast += 1;
    }
  }

  const buckets: ReadonlyArray<{
    limit: number;
    label: string;
    keyFn: (d: Date) => string;
  }> = [
    {
      limit: policy.keepHourly,
      label: 'keep-hourly',
      keyFn: (d) => `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}-${String(d.getUTCDate()).padStart(2, '0')}T${String(d.getUTCHours()).padStart(2, '0')}`,
    },
    {
      limit: policy.keepDaily,
      label: 'keep-daily',
      keyFn: (d) => `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}-${String(d.getUTCDate()).padStart(2, '0')}`,
    },
    {
      limit: policy.keepWeekly,
      label: 'keep-weekly',
      keyFn: isoWeekKey,
    },
    {
      limit: policy.keepMonthly,
      label: 'keep-monthly',
      keyFn: (d) => `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`,
    },
    {
      limit: policy.keepYearly,
      label: 'keep-yearly',
      keyFn: (d) => String(d.getUTCFullYear()),
    },
  ];

  for (const tier of buckets) {
    if (tier.limit <= 0) continue;
    const seen = new Set<string>();
    for (const arc of sorted) {
      if (reasonsMap.has(arc.id)) continue;
      const ms = Date.parse(arc.createdAt);
      if (!Number.isFinite(ms)) continue;
      const key = tier.keyFn(new Date(ms));
      if (seen.has(key)) continue;
      if (seen.size >= tier.limit) break;
      seen.add(key);
      addReason(arc.id, `${tier.label} (${key})`);
    }
  }

  return sorted.map((archive) => {
    const reasons = reasonsMap.get(archive.id) ?? [];
    return {
      archive,
      action: reasons.length > 0 ? 'keep' : 'prune',
      reasons,
      hypothetical,
    };
  });
}

function buildHypotheticalArchives(): BackupArchive[] {
  const now = Date.now();
  const offsetsHours = [0, 2, 12, 24, 48, 72, 96, 120, 168, 240, 336, 504, 720, 1440, 2160, 4320, 8760];
  return offsetsHours.map((hrs, idx) => {
    const ts = new Date(now - hrs * 3_600_000).toISOString();
    return {
      id: `sim-preview-${idx + 1}`,
      jobId: 'simulation',
      vmName: 'preview-workload',
      vmid: 900,
      storage: 'dry-run-preview',
      createdAt: ts,
      sizeGb: 24.5,
      durationS: 0,
      checksumSha256: 'simulation-only-no-archive',
      verified: false,
      encrypted: true,
    };
  });
}

export function BackupsView({ data, role, onRunJob, onDeleteJob, onRestoreArchive, onDeleteArchive, onCreateJob }: BackupsViewProps) {
  const canManage = hasPermission(role, 'backup:manage');
  const [activeTab, setActiveTab] = useState<BackupTab>('jobs');
  const [open, setOpen] = useState(false);
  const [name, setName] = useState('');
  const [targetStorage, setTargetStorage] = useState(data.storages[0]?.name ?? '');
  const [scope, setScope] = useState('All running VMs');
  const [schedule, setSchedule] = useState('0 3 * * *');
  const [retentionGfs, setRetentionGfs] = useState('7d / 4w / 3m');
  const [mode, setMode] = useState<'snapshot' | 'suspend' | 'stop'>('snapshot');
  const [compression, setCompression] = useState<'zstd' | 'lz4' | 'gzip'>('zstd');
  const [encryption, setEncryption] = useState(true);
  const [err, setErr] = useState('');

  const [prunePolicy, setPrunePolicy] = useState<PrunePolicy>(DEFAULT_PRUNE_POLICY);
  const [vmFilter, setVmFilter] = useState<string>('all');
  const [useHypotheticalPreview, setUseHypotheticalPreview] = useState(false);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    if (name.trim().length < 3) {
      setErr('Schedule name must be at least 3 characters.');
      return;
    }
    try {
      await onCreateJob({
        name: name.trim(),
        targetStorage,
        scope: scope.trim(),
        schedule: schedule.trim(),
        retentionGfs: retentionGfs.trim(),
        mode,
        compression,
        encryption,
      });
      setName('');
      setOpen(false);
    } catch (error) {
      setErr(error instanceof Error ? error.message : 'Failed to create schedule.');
    }
  };

  const vmGroups = useMemo(() => {
    const names = new Set<string>();
    for (const arc of data.backupArchives) {
      names.add(`${arc.vmid}:${arc.vmName}`);
    }
    return [...names].sort();
  }, [data.backupArchives]);

  const pruneDecisions = useMemo<PruneDecision[]>(() => {
    if (data.backupArchives.length === 0) {
      if (!useHypotheticalPreview) return [];
      return evaluatePruneGroup(buildHypotheticalArchives(), prunePolicy, true);
    }
    const grouped = new Map<string, BackupArchive[]>();
    for (const arc of data.backupArchives) {
      const key = `${arc.vmid}:${arc.vmName}`;
      if (vmFilter !== 'all' && key !== vmFilter) continue;
      const list = grouped.get(key);
      if (list) list.push(arc);
      else grouped.set(key, [arc]);
    }
    const all: PruneDecision[] = [];
    for (const [, list] of [...grouped.entries()].sort((a, b) => a[0].localeCompare(b[0]))) {
      all.push(...evaluatePruneGroup(list, prunePolicy, false));
    }
    return all;
  }, [data.backupArchives, prunePolicy, useHypotheticalPreview, vmFilter]);

  const keepCount = pruneDecisions.filter((d) => d.action === 'keep').length;
  const pruneCount = pruneDecisions.filter((d) => d.action === 'prune').length;
  const reclaimableGb = pruneDecisions
    .filter((d) => d.action === 'prune')
    .reduce((sum, d) => sum + d.archive.sizeGb, 0);

  const tabs: ReadonlyArray<{ id: BackupTab; label: string; count?: number; icon: typeof CalendarClock }> = [
    { id: 'jobs', label: 'Backup Jobs', count: data.backupJobs.length, icon: CalendarClock },
    { id: 'archives', label: 'Archives', count: data.backupArchives.length, icon: Archive },
    { id: 'prune', label: 'Prune Simulator', icon: Scissors },
  ];

  const updatePolicyField = (key: keyof PrunePolicy, raw: string) => {
    const parsed = Number.parseInt(raw, 10);
    setPrunePolicy((prev) => ({
      ...prev,
      [key]: Number.isFinite(parsed) && parsed >= 0 ? Math.min(parsed, 365) : 0,
    }));
  };

  return (
    <div className="space-y-5 min-w-0">
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0">
        <SectionHeader
          as="h1"
          title="Automated Backups & Disaster Recovery"
          subtitle="QEMU dirty-bitmap incremental snapshots, GFS retention policies, Zstd/LZ4 compression, and AES-256-GCM encryption"
          badge={data.hypervisorAvailable ? 'Live' : 'Planning'}
          tone={data.hypervisorAvailable ? 'success' : 'warning'}
          icon={<Archive className="w-4 h-4" aria-hidden="true" />}
          actions={
            <button
              type="button"
              disabled={!canManage}
              onClick={() => setOpen(true)}
              className="inline-flex items-center gap-2 px-3.5 py-2 text-xs font-medium rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" aria-hidden="true" />
              New Schedule
            </button>
          }
        />

        <div
          role="tablist"
          aria-label="Backup sections"
          onKeyDown={(e) => handleTabListKeyDown(e, tabs.map((t) => t.id), activeTab, setActiveTab)}
          className="mt-4 flex flex-wrap gap-1.5 border-t border-slate-200 dark:border-slate-800 pt-3.5"
        >
          {tabs.map((tab) => {
            const Icon = tab.icon;
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                id={`backups-tab-${tab.id}`}
                aria-selected={active}
                aria-controls={`backups-panel-${tab.id}`}
                tabIndex={active ? 0 : -1}
                onClick={() => setActiveTab(tab.id)}
                className={`inline-flex items-center gap-2 px-3 py-1.5 text-xs font-semibold rounded-lg border transition-colors whitespace-nowrap cursor-pointer ${
                  active
                    ? 'bg-indigo-600 text-white border-indigo-600'
                    : 'bg-slate-50 dark:bg-[#0B1016] text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800'
                }`}
              >
                <Icon className="w-3.5 h-3.5" aria-hidden="true" />
                {tab.label}
                {typeof tab.count === 'number' && (
                  <span
                    className={`rounded px-1.5 py-0.5 font-mono text-[10px] tabular-nums ${
                      active
                        ? 'bg-white/20 text-white'
                        : 'bg-slate-200/80 dark:bg-slate-800 text-slate-700 dark:text-slate-300'
                    }`}
                  >
                    {tab.count}
                  </span>
                )}
              </button>
            );
          })}
        </div>
      </section>

      {activeTab === 'jobs' && (
        <section
          role="tabpanel"
          id="backups-panel-jobs"
          aria-labelledby="backups-tab-jobs"
          className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden"
        >
          <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Backup Schedules</h2>
            <span className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
              {data.backupJobs.length} configured
            </span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[740px] text-sm">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                  <th scope="col" className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Schedule</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Target / Mode</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Cron / Retention</th>
                  <th scope="col" className="text-right font-medium px-4 py-2.5 whitespace-nowrap">Dedupe</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Status</th>
                  <th scope="col" className="text-right font-medium px-5 py-2.5 whitespace-nowrap">Run</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {data.backupJobs.length === 0 ? (
                  <tr>
                    <td colSpan={6} className="px-5 py-7 text-center text-xs text-slate-500 dark:text-slate-400">
                      No backup schedules configured yet. Saved schedules are persisted as metadata; live execution requires KVM/QEMU and returns HTTP 503.
                    </td>
                  </tr>
                ) : data.backupJobs.map((job) => (
                  <tr key={job.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                    <td className="px-5 py-3">
                      <div className="font-medium text-slate-900 dark:text-slate-100 flex items-center gap-1.5">
                        {job.name}
                        {job.encryption && <Lock className="w-3 h-3 text-slate-400" aria-label="Encrypted" />}
                      </div>
                      <div className="text-xs text-slate-500 dark:text-slate-400">{job.scope}</div>
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-slate-700 dark:text-slate-300">
                      {job.targetStorage} · {job.mode} ({job.compression})
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-slate-600 dark:text-slate-400">
                      {job.schedule} · {job.retentionGfs}
                    </td>
                    <td className="px-4 py-3 text-right font-mono tabular-nums text-xs text-slate-800 dark:text-slate-200">
                      {job.dedupeRatio !== null ? `${job.dedupeRatio.toFixed(1)}×` : '—'}
                    </td>
                    <td className="px-4 py-3"><StatusText status={job.status} /></td>
                    <td className="px-5 py-3 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          type="button"
                          disabled={!canManage}
                          onClick={() => onRunJob(job.id)}
                          className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 whitespace-nowrap cursor-pointer"
                        >
                          <Play className="w-3 h-3" aria-hidden="true" />
                          Run Now
                        </button>
                        <ConfirmButton
                          disabled={!canManage}
                          ariaLabel={`Delete schedule ${job.name}`}
                          title="Delete schedule"
                          onConfirm={() => onDeleteJob(job.id)}
                        />
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {activeTab === 'archives' && (
        <section
          role="tabpanel"
          id="backups-panel-archives"
          aria-labelledby="backups-tab-archives"
          className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden"
        >
          <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Verified Snapshot Archives</h2>
            <span className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
              {data.backupArchives.length} archive{data.backupArchives.length === 1 ? '' : 's'}
            </span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[680px] text-sm">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                  <th scope="col" className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Archive</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Storage</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Timestamp (UTC)</th>
                  <th scope="col" className="text-right font-medium px-4 py-2.5 whitespace-nowrap">Size / Time</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Integrity</th>
                  <th scope="col" className="text-right font-medium px-5 py-2.5 whitespace-nowrap">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {data.backupArchives.length === 0 ? (
                  <tr>
                    <td colSpan={6} className="px-5 py-7 text-center text-xs text-slate-500 dark:text-slate-400">
                      No verified backup archives recorded.
                    </td>
                  </tr>
                ) : data.backupArchives.map((arc) => (
                  <tr key={arc.id}>
                    <td className="px-5 py-2.5">
                      <span className="font-medium text-slate-900 dark:text-slate-100">{arc.vmName}</span>
                      <span className="ml-2 font-mono text-xs text-slate-500 dark:text-slate-400">{arc.vmid}</span>
                    </td>
                    <td className="px-4 py-2.5 font-mono text-xs text-slate-700 dark:text-slate-300">{arc.storage}</td>
                    <td className="px-4 py-2.5 font-mono text-xs text-slate-600 dark:text-slate-400 tabular-nums">{arc.createdAt.replace('T', ' ').slice(0, 19)}</td>
                    <td className="px-4 py-2.5 text-right font-mono text-xs tabular-nums text-slate-700 dark:text-slate-300">{arc.sizeGb.toFixed(1)} GB · {arc.durationS}s</td>
                    <td className="px-4 py-2.5"><StatusText status={arc.verified ? 'verified' : 'warning'} label={arc.verified ? 'Verified' : 'Unchecked'} /></td>
                    <td className="px-5 py-2.5 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          type="button"
                          disabled={!canManage}
                          onClick={() => onRestoreArchive(arc.id)}
                          className="inline-flex items-center gap-1 px-2.5 py-1 text-xs font-medium rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 whitespace-nowrap cursor-pointer"
                        >
                          <RotateCcw className="w-3 h-3" aria-hidden="true" />
                          Restore
                        </button>
                        <ConfirmButton
                          disabled={!canManage}
                          ariaLabel={`Delete archive ${arc.id}`}
                          title="Delete archive"
                          onConfirm={() => onDeleteArchive(arc.id)}
                        />
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {activeTab === 'prune' && (
        <section
          role="tabpanel"
          id="backups-panel-prune"
          aria-labelledby="backups-tab-prune"
          className="space-y-4 min-w-0"
        >
          <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div>
                <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">GFS Retention Prune Simulator</h2>
                <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                  Dry-run only — zero archives are deleted. Evaluates newest-first <span className="font-mono">keep-last</span>, then fills unique UTC hourly, daily, ISO-weekly, monthly, and yearly buckets per VM.
                </p>
              </div>
              <span className="inline-flex items-center rounded-md border border-amber-200 bg-amber-50 px-2 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide text-amber-800 dark:border-amber-500/35 dark:bg-amber-950/50 dark:text-amber-200">
                Dry-Run Only
              </span>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-3">
              {(
                [
                  ['keepLast', 'keep-last'],
                  ['keepHourly', 'keep-hourly'],
                  ['keepDaily', 'keep-daily'],
                  ['keepWeekly', 'keep-weekly'],
                  ['keepMonthly', 'keep-monthly'],
                  ['keepYearly', 'keep-yearly'],
                ] as const
              ).map(([field, label]) => (
                <div key={field}>
                  <label htmlFor={`prune-${field}`} className="block text-[11px] font-mono font-medium text-slate-600 dark:text-slate-400 mb-1">
                    {label}
                  </label>
                  <input
                    id={`prune-${field}`}
                    type="number"
                    min={0}
                    max={365}
                    value={prunePolicy[field]}
                    onChange={(e) => updatePolicyField(field, e.target.value)}
                    className="w-full px-2.5 py-1.5 text-sm font-mono tabular-nums rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                  />
                </div>
              ))}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 pt-2 border-t border-slate-200 dark:border-slate-800">
              <div className="flex flex-wrap items-center gap-2 text-xs">
                {data.backupJobs.length > 0 && (
                  <>
                    <span className="text-slate-500 dark:text-slate-400">Load from job:</span>
                    {data.backupJobs.slice(0, 4).map((job) => (
                      <button
                        key={job.id}
                        type="button"
                        onClick={() => {
                          const parsed = parseRetentionGfs(job.retentionGfs);
                          setPrunePolicy((prev) => ({ ...prev, ...parsed }));
                        }}
                        className="px-2 py-1 rounded border border-slate-300 dark:border-slate-700 bg-slate-50 dark:bg-[#0B1016] hover:bg-slate-100 dark:hover:bg-slate-800 font-mono text-[11px] cursor-pointer"
                      >
                        {job.name} ({job.retentionGfs})
                      </button>
                    ))}
                  </>
                )}
                {data.backupArchives.length > 0 && vmGroups.length > 1 && (
                  <label className="inline-flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
                    <span>VM:</span>
                    <select
                      value={vmFilter}
                      onChange={(e) => setVmFilter(e.target.value)}
                      className="px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]"
                    >
                      <option value="all">All VMs</option>
                      {vmGroups.map((g) => (
                        <option key={g} value={g}>{g}</option>
                      ))}
                    </select>
                  </label>
                )}
                {data.backupArchives.length === 0 && (
                  <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={useHypotheticalPreview}
                      onChange={(e) => setUseHypotheticalPreview(e.target.checked)}
                    />
                    Preview with hypothetical timestamp ladder (simulation only)
                  </label>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-3 font-mono text-xs tabular-nums">
                <span className="text-emerald-700 dark:text-emerald-400 font-semibold">Keep: {keepCount}</span>
                <span className="text-amber-700 dark:text-amber-400 font-semibold">Prune: {pruneCount}</span>
                <span className="text-slate-600 dark:text-slate-400">
                  Est. Reclaim: {pruneDecisions.length > 0 ? `${reclaimableGb.toFixed(1)} GB` : '—'}
                </span>
              </div>
            </div>
          </div>

          <div className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden">
            <div className="overflow-x-auto">
              <table className="w-full min-w-[680px] text-xs">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                    <th scope="col" className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Snapshot / Source</th>
                    <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Timestamp (UTC)</th>
                    <th scope="col" className="text-right font-medium px-4 py-2.5 whitespace-nowrap">Size</th>
                    <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Decision</th>
                    <th scope="col" className="text-left font-medium px-5 py-2.5">Matched Bucket Rule</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                  {pruneDecisions.length === 0 ? (
                    <tr>
                      <td colSpan={5} className="px-5 py-7 text-center text-xs text-slate-500 dark:text-slate-400">
                        No backup archives exist to simulate. Enable the hypothetical timestamp ladder checkbox above to test retention bucket rules.
                      </td>
                    </tr>
                  ) : pruneDecisions.map((decision) => (
                    <tr key={decision.archive.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                      <td className="px-5 py-2.5 font-mono text-slate-900 dark:text-slate-100 whitespace-nowrap">
                        {decision.archive.vmName} ({decision.archive.vmid})
                        {decision.hypothetical && (
                          <span className="ml-2 rounded border border-slate-300 dark:border-slate-700 bg-slate-100 dark:bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-600 dark:text-slate-300">
                            Hypothetical
                          </span>
                        )}
                      </td>
                      <td className="px-4 py-2.5 font-mono tabular-nums text-slate-600 dark:text-slate-400 whitespace-nowrap">
                        {decision.archive.createdAt.replace('T', ' ').slice(0, 19)}Z
                      </td>
                      <td className="px-4 py-2.5 text-right font-mono tabular-nums text-slate-700 dark:text-slate-300 whitespace-nowrap">
                        {decision.archive.sizeGb.toFixed(1)} GB
                      </td>
                      <td className="px-4 py-2.5 whitespace-nowrap">
                        <span
                          className={`inline-flex items-center rounded-md border px-2 py-0.5 text-[10px] font-mono font-semibold uppercase ${
                            decision.action === 'keep'
                              ? 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-500/35 dark:bg-emerald-950/50 dark:text-emerald-300'
                              : 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-500/35 dark:bg-amber-950/50 dark:text-amber-200'
                          }`}
                        >
                          {decision.action === 'keep' ? 'Keep' : 'Would Prune'}
                        </span>
                      </td>
                      <td className="px-5 py-2.5 font-mono text-slate-600 dark:text-slate-400">
                        {decision.reasons.length > 0 ? decision.reasons.join(', ') : 'Outside retention limits'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        </section>
      )}

      {open && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="new-bkp-title"
          onClick={() => setOpen(false)}
        >
          <div
            className="w-full max-w-lg max-h-[90dvh] overflow-y-auto rounded-xl bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <h2 id="new-bkp-title" className="text-base font-semibold text-slate-900 dark:text-slate-100">Create Backup Schedule</h2>
              <button type="button" onClick={() => setOpen(false)} aria-label="Close modal" className="p-1 text-slate-500 cursor-pointer"><X className="w-4 h-4" /></button>
            </div>
            <form onSubmit={handleSubmit} className="p-6 space-y-4">
              {err && <p className="text-xs text-rose-600 dark:text-rose-400">{err}</p>}
              <div>
                <label htmlFor="bkp-name" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Schedule Name</label>
                <input id="bkp-name" type="text" value={name} onChange={(e) => setName(e.target.value)} placeholder="Daily Staging Snapshots" className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="bkp-storage" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Target Storage</label>
                  <select id="bkp-storage" value={targetStorage} onChange={(e) => setTargetStorage(e.target.value)} required className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    {data.storages.length === 0 && <option value="">No storage pools defined</option>}
                    {data.storages.map((s) => <option key={s.id} value={s.name}>{s.name}</option>)}
                  </select>
                </div>
                <div>
                  <label htmlFor="bkp-scope" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">VM Scope</label>
                  <input id="bkp-scope" type="text" value={scope} onChange={(e) => setScope(e.target.value)} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="bkp-cron" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Cron Schedule</label>
                  <input id="bkp-cron" type="text" value={schedule} onChange={(e) => setSchedule(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="bkp-gfs" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">GFS Retention</label>
                  <input id="bkp-gfs" type="text" value={retentionGfs} onChange={(e) => setRetentionGfs(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="bkp-mode" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Backup Mode</label>
                  <select id="bkp-mode" value={mode} onChange={(e) => setMode(e.target.value as 'snapshot' | 'suspend' | 'stop')} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    <option value="snapshot">Snapshot (live)</option>
                    <option value="suspend">Suspend</option>
                    <option value="stop">Stop (cold)</option>
                  </select>
                </div>
                <div>
                  <label htmlFor="bkp-comp" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Compression</label>
                  <select id="bkp-comp" value={compression} onChange={(e) => setCompression(e.target.value as 'zstd' | 'lz4' | 'gzip')} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    <option value="zstd">ZSTD</option>
                    <option value="lz4">LZ4</option>
                    <option value="gzip">GZIP</option>
                  </select>
                </div>
              </div>
              <label className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                <input type="checkbox" checked={encryption} onChange={(e) => setEncryption(e.target.checked)} />
                Encrypt archives with AES-256-GCM
              </label>
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex justify-end gap-2">
                <button type="button" onClick={() => setOpen(false)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 cursor-pointer">Cancel</button>
                <button type="submit" className="px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white hover:bg-blue-700 cursor-pointer">Save Schedule</button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
