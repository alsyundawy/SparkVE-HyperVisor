import { useState, useEffect, type FormEvent } from 'react';
import { ArrowRightLeft, HardDrive, X } from 'lucide-react';
import type { ClusterNode, StoragePool, VMInstance } from '../types/sparkve';

interface MigrateVMModalProps {
  vm: VMInstance | null;
  nodes: ClusterNode[];
  storages: StoragePool[];
  onClose: () => void;
  onMigrate: (vmId: string, targetNodeId: string, mode: 'live-precopy' | 'live-postcopy' | 'offline') => Promise<void>;
  onMigrateRbd: (vmId: string, storagePool: string) => Promise<void>;
}

export function MigrateVMModal({ vm, nodes, storages, onClose, onMigrate, onMigrateRbd }: MigrateVMModalProps) {
  const candidates = nodes.filter((n) => vm && n.id !== vm.nodeId && n.status === 'online');
  const rbdPools = storages.filter((s) => s.type === 'Ceph-RBD');
  const [kind, setKind] = useState<'compute' | 'rbd'>('compute');
  const [targetNodeId, setTargetNodeId] = useState(candidates[0]?.id ?? '');
  const [targetPool, setTargetPool] = useState(rbdPools[0]?.name ?? '');
  const [mode, setMode] = useState<'live-precopy' | 'live-postcopy' | 'offline'>('live-precopy');
  const [running, setRunning] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (vm) {
      const next = nodes.find((n) => n.id !== vm.nodeId && n.status === 'online');
      const nextRbd = storages.find((s) => s.type === 'Ceph-RBD');
      setTargetNodeId(next?.id ?? '');
      setTargetPool(nextRbd?.name ?? '');
      setKind('compute');
      setError('');
      setRunning(false);
    }
  }, [vm, nodes, storages]);

  useEffect(() => {
    if (!vm || running) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [vm, running, onClose]);

  if (!vm) return null;

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    if (kind === 'compute') {
      if (!targetNodeId) {
        setError('Select an online target node.');
        return;
      }
    } else {
      if (!targetPool) {
        setError('Select a Ceph-RBD storage pool.');
        return;
      }
      if (vm.status === 'running') {
        setError('Stop the VM before migrating its disk image to Ceph-RBD.');
        return;
      }
    }

    setRunning(true);
    try {
      if (kind === 'compute') {
        await onMigrate(vm.id, targetNodeId, mode);
      } else {
        await onMigrateRbd(vm.id, targetPool);
      }
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Migration failed.');
      setRunning(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="migrate-vm-title"
      onClick={() => {
        if (!running) onClose();
      }}
    >
      <div
        className="w-full max-w-lg max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
          <div className="flex items-center gap-2 min-w-0">
            {kind === 'compute' ? (
              <ArrowRightLeft className="w-4 h-4 text-blue-600 dark:text-blue-400 shrink-0" aria-hidden="true" />
            ) : (
              <HardDrive className="w-4 h-4 text-blue-600 dark:text-blue-400 shrink-0" aria-hidden="true" />
            )}
            <h2 id="migrate-vm-title" className="text-base font-semibold text-slate-900 dark:text-slate-100 truncate">
              Migrate {vm.name}
            </h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            disabled={running}
            aria-label="Close migration dialog"
            className="p-1.5 rounded text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800 disabled:opacity-40"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="px-6 pt-3 border-b border-slate-200 dark:border-slate-800 flex gap-4 text-xs">
          <button
            type="button"
            disabled={running}
            onClick={() => { setKind('compute'); setError(''); }}
            className={`pb-2.5 font-medium border-b-2 ${kind === 'compute' ? 'border-blue-600 text-blue-600 dark:text-blue-400' : 'border-transparent text-slate-500'}`}
          >
            Node Live Migration
          </button>
          <button
            type="button"
            disabled={running}
            onClick={() => { setKind('rbd'); setError(''); }}
            className={`pb-2.5 font-medium border-b-2 ${kind === 'rbd' ? 'border-blue-600 text-blue-600 dark:text-blue-400' : 'border-transparent text-slate-500'}`}
          >
            Storage → Ceph-RBD
          </button>
        </div>

        <form onSubmit={handleSubmit} className="p-6 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-600 dark:text-slate-400 font-mono">
            <span>Source: {vm.nodeId}</span>
            <span>RAM: {vm.memoryGb} GB</span>
            <span>Disk: {vm.storagePool} ({vm.diskFormat.toUpperCase()})</span>
          </div>

          {error && (
            <div className="p-3 rounded-md bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-xs text-rose-700 dark:text-rose-300">
              {error}
            </div>
          )}

          {kind === 'compute' ? (
            <>
              <div>
                <label htmlFor="migrate-target" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
                  Target Cluster Node
                </label>
                <select
                  id="migrate-target"
                  value={targetNodeId}
                  onChange={(e) => setTargetNodeId(e.target.value)}
                  disabled={running || candidates.length === 0}
                  className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                >
                  {candidates.length === 0 ? (
                    <option value="">No eligible online nodes</option>
                  ) : (
                    candidates.map((n) => (
                      <option key={n.id} value={n.id}>
                        {n.id} — CPU {n.cpuUsagePct}% · Free RAM {(n.memoryTotalGb - n.memoryUsedGb).toFixed(0)} GB
                      </option>
                    ))
                  )}
                </select>
              </div>

              <div>
                <label htmlFor="migrate-mode" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
                  Migration Strategy
                </label>
                <select
                  id="migrate-mode"
                  value={mode}
                  onChange={(e) => setMode(e.target.value as 'live-precopy' | 'live-postcopy' | 'offline')}
                  disabled={running}
                  className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                >
                  <option value="live-precopy">Live Pre-Copy (Zero noticeable downtime)</option>
                  <option value="live-postcopy">Live Post-Copy (High dirty-page workloads)</option>
                  <option value="offline">Offline Cold Relocation</option>
                </select>
              </div>
            </>
          ) : (
            <div className="space-y-3">
              <div>
                <label htmlFor="migrate-rbd-pool" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
                  Target Ceph-RBD Pool
                </label>
                <select
                  id="migrate-rbd-pool"
                  value={targetPool}
                  onChange={(e) => setTargetPool(e.target.value)}
                  disabled={running || rbdPools.length === 0}
                  className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                >
                  {rbdPools.length === 0 ? (
                    <option value="">No Ceph-RBD pools configured</option>
                  ) : (
                    rbdPools.map((p) => (
                      <option key={p.id} value={p.name}>
                        {p.name} — {p.path}
                      </option>
                    ))
                  )}
                </select>
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Converts QCOW2/RAW image to raw format and imports into RBD format v2. Requires the VM to be stopped (current status: <span className="font-mono">{vm.status}</span>).
              </p>
            </div>
          )}

          {running && (
            <div className="px-3 py-2 rounded-lg border border-blue-200 dark:border-blue-800/60 bg-blue-50/70 dark:bg-blue-950/30 text-xs font-mono text-blue-800 dark:text-blue-200">
              {kind === 'compute'
                ? 'Submitting migration request to control plane…'
                : 'Submitting Ceph-RBD disk migration request to control plane…'}
            </div>
          )}

          <div className="pt-4 border-t border-slate-200 dark:border-slate-800 flex items-center justify-end gap-3">
            <button
              type="button"
              onClick={onClose}
              disabled={running}
              className="px-4 py-2 text-sm font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={running || (kind === 'compute' ? candidates.length === 0 : rbdPools.length === 0)}
              className="px-4 py-2 text-sm font-medium rounded-md bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-50"
            >
              {running ? 'Migrating…' : kind === 'compute' ? 'Start Migration' : 'Convert & Move to RBD'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
