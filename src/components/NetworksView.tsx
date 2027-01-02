import { useState, useEffect, type FormEvent } from 'react';
import { Plus, X, Edit3, FileCode, Activity, GitCompare, Network } from 'lucide-react';
import type { ClusterOverview, IPPool, NetworkBridge, NetworkType, Role } from '../types/sparkve';
import { generateInterfacesConfig, hasPermission, ipPoolUtilization } from '../utils/sparkve';
import { StatusText } from './StatusText';
import { ConfirmButton } from './ConfirmButton';

interface NetworksViewProps {
  data: ClusterOverview;
  role: Role;
  apiFetch?: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onAddNetwork: (payload: {
    name: string;
    type: NetworkType;
    nodeId: string;
    slaves: string[];
    cidr: string;
    gateway: string;
    vlanId?: number;
    mtu: number;
    comment: string;
  }) => Promise<void>;
  onUpdateNetwork: (id: string, payload: Partial<NetworkBridge>) => Promise<void>;
  onDeleteNetwork: (id: string) => Promise<void>;
  onCreateIpPool: (payload: {
    name: string;
    interfaceName: string;
    network: string;
    gateway: string;
    dns1: string;
    dns2: string;
    startIp: string;
    endIp: string;
    totalIps: number;
    enabled: boolean;
  }) => Promise<void>;
  onUpdateIpPool: (id: string, payload: {
    name: string;
    interfaceName: string;
    network: string;
    gateway: string;
    dns1: string;
    dns2: string;
    startIp: string;
    endIp: string;
    totalIps: number;
    enabled: boolean;
  }) => Promise<void>;
  onDeleteIpPool: (id: string) => Promise<void>;
  onAssignIp: (poolId: string, ip: string, vmName: string) => Promise<void>;
  onReleaseIp: (poolId: string, ip: string) => Promise<void>;
}

export function NetworksView({
  data,
  role,
  apiFetch,
  onAddNetwork,
  onUpdateNetwork,
  onDeleteNetwork,
  onCreateIpPool,
  onUpdateIpPool,
  onDeleteIpPool,
  onAssignIp,
  onReleaseIp,
}: NetworksViewProps) {
  const canManage = hasPermission(role, 'network:manage');
  const [open, setOpen] = useState(false);
  const [editingNet, setEditingNet] = useState<NetworkBridge | null>(null);
  const [name, setName] = useState('');
  const [type, setType] = useState<NetworkType>('bridge');
  const [nodeId, setNodeId] = useState(data.nodes[0]?.id ?? 'local');
  const [slaves, setSlaves] = useState('');
  const [cidr, setCidr] = useState('');
  const [gateway, setGateway] = useState('');
  const [vlanId, setVlanId] = useState(0);
  const [mtu, setMtu] = useState(1500);
  const [comment, setComment] = useState('');
  const [err, setErr] = useState('');

  const [configOpen, setConfigOpen] = useState(false);
  const [configNode, setConfigNode] = useState('all');

  const [poolOpen, setPoolOpen] = useState(false);
  const [editingPool, setEditingPool] = useState<IPPool | null>(null);
  const [poolName, setPoolName] = useState('');
  const [poolIface, setPoolIface] = useState(data.networks[0]?.name ?? '');
  const [poolNet, setPoolNet] = useState('');
  const [poolGw, setPoolGw] = useState('');
  const [poolStart, setPoolStart] = useState('');
  const [poolEnd, setPoolEnd] = useState('');
  const [poolTotal, setPoolTotal] = useState(241);
  const [poolErr, setPoolErr] = useState('');

  const openCreatePool = () => {
    setEditingPool(null);
    setPoolName('');
    setPoolIface(data.networks[0]?.name ?? '');
    setPoolNet('');
    setPoolGw('');
    setPoolStart('');
    setPoolEnd('');
    setPoolTotal(241);
    setPoolErr('');
    setPoolOpen(true);
  };

  const openEditPool = (pool: IPPool) => {
    setEditingPool(pool);
    setPoolName(pool.name);
    setPoolIface(pool.interfaceName);
    setPoolNet(pool.network);
    setPoolGw(pool.gateway);
    setPoolStart(pool.startIp);
    setPoolEnd(pool.endIp);
    setPoolTotal(pool.totalIps);
    setPoolErr('');
    setPoolOpen(true);
  };

  const [ipDraft, setIpDraft] = useState<Record<string, { ip: string; vm: string }>>({});

  const [netRuntime, setNetRuntime] = useState<{
    nftAvailable: boolean;
    sparkveTableOutput?: string;
    ovsAvailable: boolean;
    ovsBridges?: string;
    wireguardAvailable: boolean;
    wireguardInterfaces?: string;
    frrAvailable: boolean;
  } | null>(null);
  const [netRuntimeError, setNetRuntimeError] = useState('');
  const [netRuntimeLoading, setNetRuntimeLoading] = useState(false);

  const [dryCurrent, setDryCurrent] = useState('');
  const [dryProposed, setDryProposed] = useState('');
  const [dryResult, setDryResult] = useState<{
    appliedToHost: boolean;
    diff: { changed: boolean; added: string[]; removed: string[] };
  } | null>(null);
  const [dryError, setDryError] = useState('');
  const [dryLoading, setDryLoading] = useState(false);

  const loadNetRuntime = async () => {
    if (!apiFetch) return;
    setNetRuntimeLoading(true);
    setNetRuntimeError('');
    try {
      const res = await apiFetch<{
        nftAvailable: boolean;
        sparkveTableOutput?: string;
        ovsAvailable: boolean;
        ovsBridges?: string;
        wireguardAvailable: boolean;
        wireguardInterfaces?: string;
        frrAvailable: boolean;
      }>('/api/network/runtime');
      setNetRuntime(res);
    } catch (err) {
      setNetRuntime(null);
      setNetRuntimeError(err instanceof Error ? err.message : 'Network runtime probe failed.');
    } finally {
      setNetRuntimeLoading(false);
    }
  };

  const handleDryRunDiff = async (e: FormEvent) => {
    e.preventDefault();
    if (!apiFetch) return;
    setDryError('');
    setDryLoading(true);
    try {
      const payload: { current?: string; proposed: string } = { proposed: dryProposed };
      if (dryCurrent.trim()) payload.current = dryCurrent;
      const res = await apiFetch<{
        appliedToHost: boolean;
        diff: { changed: boolean; added: string[]; removed: string[] };
      }>('/api/network/dry-run', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setDryResult(res);
    } catch (err) {
      setDryResult(null);
      setDryError(err instanceof Error ? err.message : 'Network dry-run diff failed.');
    } finally {
      setDryLoading(false);
    }
  };

  useEffect(() => {
    if (!open && !configOpen && !poolOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
        setConfigOpen(false);
        setPoolOpen(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, configOpen, poolOpen]);

  const openCreateNet = () => {
    setEditingNet(null);
    setName('');
    setType('bridge');
    setNodeId(data.nodes[0]?.id ?? 'local');
    setSlaves('');
    setCidr('');
    setGateway('');
    setVlanId(0);
    setMtu(1500);
    setComment('');
    setErr('');
    setOpen(true);
  };

  const openEditNet = (net: NetworkBridge) => {
    setEditingNet(net);
    setName(net.name);
    setType(net.type);
    setNodeId(net.nodeId);
    setSlaves(net.slaves.join(', '));
    setCidr(net.cidr);
    setGateway(net.gateway);
    setVlanId(net.vlanId ?? 0);
    setMtu(net.mtu);
    setComment(net.comment);
    setErr('');
    setOpen(true);
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setErr('');
    if (!editingNet && !/^(vmbr|bond|vlan)[0-9]{1,4}(\.[0-9]{1,4})?$/.test(name.trim())) {
      setErr('Name must follow vmbrN, bondN, or vlanN convention.');
      return;
    }
    try {
      const payload = {
        name: name.trim(),
        type,
        nodeId,
        slaves: slaves.split(',').map((s) => s.trim()).filter(Boolean),
        cidr: cidr.trim(),
        gateway: gateway.trim() || '-',
        vlanId,
        mtu,
        comment: comment.trim(),
      };
      if (editingNet) {
        await onUpdateNetwork(editingNet.id, payload);
      } else {
        await onAddNetwork(payload);
      }
      setOpen(false);
    } catch (error) {
      setErr(error instanceof Error ? error.message : 'Failed to save interface.');
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-slate-900 dark:text-slate-100">
            Networks & IPAM Pools
          </h1>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            Linux bridges, LACP 802.3ad bonding, VLAN trunks, /etc/network/interfaces persistence, and IPAM pools
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => setConfigOpen(true)}
            className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 whitespace-nowrap"
          >
            <FileCode className="w-3.5 h-3.5" aria-hidden="true" />
            interfaces config
          </button>
          <button
            type="button"
            disabled={!canManage}
            onClick={openCreatePool}
            className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-45 whitespace-nowrap"
          >
            <Plus className="w-3.5 h-3.5" aria-hidden="true" />
            New IP Pool
          </button>
          <button
            type="button"
            disabled={!canManage}
            onClick={openCreateNet}
            className="inline-flex items-center gap-2 px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap"
          >
            <Plus className="w-3.5 h-3.5" aria-hidden="true" />
            Add Bridge / VLAN
          </button>
        </div>
      </div>

      {data.host.interfaces.length > 0 && (
        <section className="bg-white dark:bg-[#121922] border border-emerald-200 dark:border-emerald-900/60 rounded-lg overflow-hidden">
          <div className="px-5 py-3 border-b border-emerald-100 dark:border-emerald-900/40 bg-emerald-50/50 dark:bg-emerald-950/20 flex items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                Live Host Network Interfaces
              </h2>
              <p className="text-[11px] text-slate-500 dark:text-slate-400">
                Observed directly from kernel <code className="font-mono">/proc/net/dev</code> &amp; interface table (read-only)
              </p>
            </div>
            <span className="text-[11px] font-mono font-semibold text-emerald-700 dark:text-emerald-400">
              {data.host.interfaces.length} LIVE
            </span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[540px] text-sm">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                  <th scope="col" className="text-left font-medium px-5 py-2">Interface</th>
                  <th scope="col" className="text-left font-medium px-4 py-2">MAC</th>
                  <th scope="col" className="text-left font-medium px-4 py-2">Address</th>
                  <th scope="col" className="text-right font-medium px-4 py-2">RX MiB</th>
                  <th scope="col" className="text-right font-medium px-5 py-2">TX MiB</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {data.host.interfaces.map((iface) => (
                  <tr key={iface.name} className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
                    <td className="px-5 py-2.5 font-mono text-xs font-semibold text-slate-900 dark:text-slate-100">{iface.name}</td>
                    <td className="px-4 py-2.5 font-mono text-xs text-slate-500">{iface.mac}</td>
                    <td className="px-4 py-2.5 font-mono text-xs text-slate-700 dark:text-slate-300">
                      {iface.addresses.length > 0 ? iface.addresses.join(', ') : '—'}
                    </td>
                    <td className="px-4 py-2.5 text-right font-mono text-xs tabular-nums">{(iface.rxBytes / (1024 * 1024)).toFixed(2)}</td>
                    <td className="px-5 py-2.5 text-right font-mono text-xs tabular-nums">{(iface.txBytes / (1024 * 1024)).toFixed(2)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[760px] text-sm">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                <th scope="col" className="text-left font-medium px-5 py-2.5">Interface</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Type / Node</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Slaves</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Subnet / Gateway</th>
                <th scope="col" className="text-right font-medium px-4 py-2.5 whitespace-nowrap">MTU</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Status</th>
                <th scope="col" className="text-right font-medium px-5 py-2.5 whitespace-nowrap">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {data.networks.length === 0 ? (
                <tr>
                  <td colSpan={7} className="px-5 py-8 text-center text-xs text-slate-500 dark:text-slate-400">
                    No network bridges, bonds, or VLANs configured yet. Add a definition to generate <code className="font-mono">/etc/network/interfaces</code> output.
                  </td>
                </tr>
              ) : data.networks.map((net) => (
                <tr key={net.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                  <td className="px-5 py-3">
                    <div className="font-mono font-medium text-slate-900 dark:text-slate-100 whitespace-nowrap">{net.name}</div>
                    <div className="text-xs text-slate-500 dark:text-slate-400">{net.comment || 'Persistent interface'}</div>
                  </td>
                  <td className="px-4 py-3 font-mono text-xs text-slate-700 dark:text-slate-300 whitespace-nowrap">
                    {net.type} · {net.nodeId}{net.vlanId ? ` · VLAN ${net.vlanId}` : ''}
                  </td>
                  <td className="px-4 py-3 font-mono text-xs text-slate-600 dark:text-slate-400 whitespace-nowrap">{net.slaves.join(', ')}</td>
                  <td className="px-4 py-3 font-mono text-xs text-slate-700 dark:text-slate-300 whitespace-nowrap">{net.cidr} · gw {net.gateway}</td>
                  <td className="px-4 py-3 text-right font-mono tabular-nums text-xs text-slate-700 dark:text-slate-300 whitespace-nowrap">{net.mtu}</td>
                  <td className="px-4 py-3 whitespace-nowrap"><StatusText status={net.status} /></td>
                  <td className="px-5 py-3 text-right whitespace-nowrap">
                    <div className="inline-flex items-center gap-1">
                      <button
                        type="button"
                        disabled={!canManage}
                        onClick={() => openEditNet(net)}
                        aria-label={`Edit ${net.name}`}
                        className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 disabled:opacity-35"
                      >
                        <Edit3 className="w-3.5 h-3.5" />
                      </button>
                      <ConfirmButton
                        disabled={!canManage}
                        onConfirm={() => void onDeleteNetwork(net.id)}
                        ariaLabel={`Delete ${net.name}`}
                        title={`Delete ${net.name}`}
                      />
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        {data.ipPools.length === 0 ? (
          <div className="lg:col-span-2 rounded-lg border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-6 py-12 text-center">
            <Network className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
            <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No IPAM pools configured</div>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
              Create an IP address pool to track static allocations across your bridges and VLANs.
            </p>
            {canManage && (
              <button
                type="button"
                onClick={openCreatePool}
                className="mt-3 inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                New IP Pool
              </button>
            )}
          </div>
        ) : data.ipPools.map((pool) => {
          const util = ipPoolUtilization(pool);
          const draft = ipDraft[pool.id] ?? { ip: '', vm: '' };
          return (
            <div key={pool.id} className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-4">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <h2 className="font-mono text-sm font-semibold text-slate-900 dark:text-slate-100">{pool.name}</h2>
                  <p className="text-xs font-mono text-slate-500 dark:text-slate-400 mt-0.5">
                    {pool.network} · {pool.interfaceName} · gw {pool.gateway}
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <span className="font-mono text-xs tabular-nums text-slate-700 dark:text-slate-300">
                    {util.assigned} / {pool.totalIps} ({util.pct}%)
                  </span>
                  <button
                    type="button"
                    disabled={!canManage}
                    onClick={() => openEditPool(pool)}
                    aria-label={`Edit IP pool ${pool.name}`}
                    className="p-1 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 disabled:opacity-35 cursor-pointer"
                  >
                    <Edit3 className="w-3.5 h-3.5" aria-hidden="true" />
                  </button>
                  <ConfirmButton
                    disabled={!canManage}
                    onConfirm={() => void onDeleteIpPool(pool.id)}
                    ariaLabel={`Delete IP pool ${pool.name}`}
                    title={`Delete IP pool ${pool.name}`}
                    className="p-1 rounded hover:bg-rose-100 dark:hover:bg-rose-950/60 text-rose-600 dark:text-rose-400 disabled:opacity-35 cursor-pointer"
                  />
                </div>
              </div>
              <div className="h-1.5 w-full rounded bg-slate-200 dark:bg-slate-800 overflow-hidden">
                <div className="h-full bg-blue-600" style={{ width: `${Math.max(2, util.pct)}%` }} />
              </div>
              <div className="space-y-1.5 max-h-40 overflow-y-auto">
                {Object.entries(pool.assignedIps).map(([ip, vmName]) => (
                  <div key={ip} className="flex items-center justify-between text-xs py-1 border-b border-slate-100 dark:border-slate-800/60">
                    <span className="font-mono text-slate-800 dark:text-slate-200">{ip} <span className="text-slate-500 dark:text-slate-400">→ {vmName}</span></span>
                    <button
                      type="button"
                      disabled={!canManage}
                      onClick={() => onReleaseIp(pool.id, ip)}
                      className="text-xs text-rose-600 dark:text-rose-400 hover:underline disabled:opacity-40"
                    >
                      Release
                    </button>
                  </div>
                ))}
              </div>
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (!draft.ip.trim() || !draft.vm.trim()) return;
                  try {
                    await onAssignIp(pool.id, draft.ip.trim(), draft.vm.trim());
                    setIpDraft((prev) => ({ ...prev, [pool.id]: { ip: '', vm: '' } }));
                  } catch {
                    // Preserve user input in ipDraft so failed assignment can be corrected
                  }
                }}
                className="flex flex-wrap gap-2 pt-1"
              >
                <input
                  type="text"
                  aria-label={`IP address for ${pool.name}`}
                  placeholder="IP (e.g. 10.20.20.55)"
                  value={draft.ip}
                  onChange={(e) => setIpDraft((prev) => ({ ...prev, [pool.id]: { ...draft, ip: e.target.value } }))}
                  className="flex-1 min-w-[130px] px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]"
                />
                <input
                  type="text"
                  aria-label={`VM hostname for ${pool.name}`}
                  placeholder="VM hostname"
                  value={draft.vm}
                  onChange={(e) => setIpDraft((prev) => ({ ...prev, [pool.id]: { ...draft, vm: e.target.value } }))}
                  className="flex-1 min-w-[120px] px-2.5 py-1.5 text-xs rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]"
                />
                <button type="submit" disabled={!canManage} className="px-3 py-1.5 text-xs font-medium rounded bg-slate-900 dark:bg-slate-700 text-white disabled:opacity-40">Assign IP</button>
              </form>
            </div>
          );
        })}
      </section>

      {apiFetch && (
        <div className="grid grid-cols-1 xl:grid-cols-2 gap-5">
          <section className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
                  <Activity className="w-4 h-4 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
                  Live SDN &amp; Firewall Runtime Probe
                </h2>
                <p className="text-xs text-slate-600 dark:text-slate-400">Read-only probe across <span className="font-mono">nft</span>, <span className="font-mono">ovs-vsctl</span>, <span className="font-mono">wg</span>, and <span className="font-mono">vtysh</span> (FRR).</p>
              </div>
              <button
                type="button"
                onClick={() => void loadNetRuntime()}
                disabled={netRuntimeLoading}
                className="px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 cursor-pointer"
              >
                {netRuntimeLoading ? 'Probing…' : 'Probe Runtime'}
              </button>
            </div>
            {netRuntimeError && (
              <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
                {netRuntimeError}
              </p>
            )}
            {netRuntime && (
              <div className="space-y-2.5 text-xs font-mono">
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
                  <div className="rounded border border-slate-200 dark:border-slate-800 px-2.5 py-2">
                    nft: <strong className={netRuntime.nftAvailable ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'}>{netRuntime.nftAvailable ? 'OK' : 'MISS'}</strong>
                  </div>
                  <div className="rounded border border-slate-200 dark:border-slate-800 px-2.5 py-2">
                    OVS: <strong className={netRuntime.ovsAvailable ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'}>{netRuntime.ovsAvailable ? 'OK' : 'MISS'}</strong>
                  </div>
                  <div className="rounded border border-slate-200 dark:border-slate-800 px-2.5 py-2">
                    WireGuard: <strong className={netRuntime.wireguardAvailable ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'}>{netRuntime.wireguardAvailable ? 'OK' : 'MISS'}</strong>
                  </div>
                  <div className="rounded border border-slate-200 dark:border-slate-800 px-2.5 py-2">
                    FRR: <strong className={netRuntime.frrAvailable ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'}>{netRuntime.frrAvailable ? 'OK' : 'MISS'}</strong>
                  </div>
                </div>
                {netRuntime.sparkveTableOutput && (
                  <pre className="p-2.5 rounded bg-slate-950 text-slate-100 overflow-x-auto max-h-28">{netRuntime.sparkveTableOutput}</pre>
                )}
                {netRuntime.ovsBridges && (
                  <div className="text-slate-700 dark:text-slate-300">OVS bridges: {netRuntime.ovsBridges}</div>
                )}
                {netRuntime.wireguardInterfaces && (
                  <div className="text-slate-700 dark:text-slate-300">WireGuard interfaces: {netRuntime.wireguardInterfaces}</div>
                )}
              </div>
            )}
          </section>

          <section className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
                  <GitCompare className="w-4 h-4 text-blue-600 dark:text-blue-400" aria-hidden="true" />
                  Interfaces Dry-Run Diff Preview
                </h2>
                <p className="text-xs text-slate-600 dark:text-slate-400">Read-only line diff against <span className="font-mono">/etc/network/interfaces</span> (or optional custom current text).</p>
              </div>
              <button
                type="button"
                onClick={() => setDryProposed(generateInterfacesConfig(data.networks))}
                className="px-2.5 py-1 text-xs rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
              >
                Load Generated
              </button>
            </div>
            <form onSubmit={handleDryRunDiff} className="space-y-2.5">
              <div>
                <label htmlFor="net-dry-current" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Current Config (optional; blank reads host file)</label>
                <textarea
                  id="net-dry-current"
                  rows={2}
                  value={dryCurrent}
                  onChange={(e) => setDryCurrent(e.target.value)}
                  placeholder="Leave blank to compare against /etc/network/interfaces on host"
                  className="w-full px-3 py-1.5 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <div>
                <label htmlFor="net-dry-proposed" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Proposed Config</label>
                <textarea
                  id="net-dry-proposed"
                  required
                  rows={3}
                  value={dryProposed}
                  onChange={(e) => setDryProposed(e.target.value)}
                  placeholder="auto vmbr0"
                  className="w-full px-3 py-1.5 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <button
                type="submit"
                disabled={!canManage || dryLoading}
                className="px-3.5 py-1.5 text-xs font-semibold rounded-md bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
              >
                {dryLoading ? 'Computing Diff…' : 'Preview Dry-Run Diff'}
              </button>
            </form>
            {dryError && (
              <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
                {dryError}
              </p>
            )}
            {dryResult && (
              <div className="space-y-1.5 text-xs font-mono">
                <div className="text-[11px] text-slate-600 dark:text-slate-400">
                  appliedToHost: {String(dryResult.appliedToHost)} · {dryResult.diff.changed ? `${dryResult.diff.added.length} added, ${dryResult.diff.removed.length} removed` : 'No changes detected'}
                </div>
                {dryResult.diff.changed && (
                  <pre className="p-2.5 rounded bg-slate-950 overflow-x-auto max-h-40 space-y-0.5">
                    {dryResult.diff.removed.map((line, i) => (
                      <div key={`r-${i}`} className="text-rose-400">- {line}</div>
                    ))}
                    {dryResult.diff.added.map((line, i) => (
                      <div key={`a-${i}`} className="text-emerald-400">+ {line}</div>
                    ))}
                  </pre>
                )}
              </div>
            )}
          </section>
        </div>
      )}

      {configOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="ifcfg-title"
          onClick={() => setConfigOpen(false)}
        >
          <div
            className="w-full max-w-2xl max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <div className="flex items-center gap-3">
                <h2 id="ifcfg-title" className="text-base font-semibold font-mono">/etc/network/interfaces</h2>
                <select value={configNode} onChange={(e) => setConfigNode(e.target.value)} aria-label="Filter node config" className="px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                  <option value="all">All nodes</option>
                  {data.nodes.map((n) => <option key={n.id} value={n.id}>{n.id}</option>)}
                </select>
              </div>
              <button type="button" onClick={() => setConfigOpen(false)} aria-label="Close preview" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <div className="p-5">
              <pre className="p-4 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto max-h-96 leading-relaxed">
                {generateInterfacesConfig(data.networks, configNode === 'all' ? undefined : configNode)}
              </pre>
            </div>
          </div>
        </div>
      )}

      {poolOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="new-pool-title"
          onClick={() => setPoolOpen(false)}
        >
          <div
            className="w-full max-w-lg max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <h2 id="new-pool-title" className="text-base font-semibold">
                {editingPool ? `Edit IPAM Pool — ${editingPool.name}` : 'Create IPAM Pool'}
              </h2>
              <button type="button" onClick={() => setPoolOpen(false)} aria-label="Close modal" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                setPoolErr('');
                const payload = {
                  name: poolName.trim(),
                  interfaceName: poolIface,
                  network: poolNet.trim(),
                  gateway: poolGw.trim(),
                  dns1: editingPool?.dns1 ?? '1.1.1.1',
                  dns2: editingPool?.dns2 ?? '9.9.9.9',
                  startIp: poolStart.trim(),
                  endIp: poolEnd.trim(),
                  totalIps: poolTotal,
                  enabled: editingPool ? editingPool.enabled : true,
                };
                try {
                  if (editingPool) {
                    await onUpdateIpPool(editingPool.id, payload);
                  } else {
                    await onCreateIpPool(payload);
                  }
                  setEditingPool(null);
                  setPoolName('');
                  setPoolOpen(false);
                } catch (error) {
                  setPoolErr(error instanceof Error ? error.message : 'Failed to save IP pool.');
                }
              }}
              className="p-6 space-y-4"
            >
              {poolErr && <p className="text-xs text-rose-600 dark:text-rose-400">{poolErr}</p>}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="ippool-name" className="block text-xs font-medium mb-1">Pool Name</label>
                  <input id="ippool-name" required value={poolName} onChange={(e) => setPoolName(e.target.value)} placeholder="vlan50-app-pool" className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="ippool-iface" className="block text-xs font-medium mb-1">Interface</label>
                  <select id="ippool-iface" value={poolIface} onChange={(e) => setPoolIface(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    {data.networks.length === 0 ? (
                      <option value="">No network interfaces configured</option>
                    ) : (
                      data.networks.map((n) => <option key={n.id} value={n.name}>{n.name}</option>)
                    )}
                  </select>
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="ippool-cidr" className="block text-xs font-medium mb-1">Network CIDR</label>
                  <input id="ippool-cidr" required value={poolNet} onChange={(e) => setPoolNet(e.target.value)} placeholder="10.20.50.0/24" className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="ippool-gw" className="block text-xs font-medium mb-1">Gateway</label>
                  <input id="ippool-gw" required value={poolGw} onChange={(e) => setPoolGw(e.target.value)} placeholder="10.20.50.1" className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                <div>
                  <label htmlFor="ippool-start" className="block text-xs font-medium mb-1">Start IP</label>
                  <input id="ippool-start" required value={poolStart} onChange={(e) => setPoolStart(e.target.value)} placeholder="10.20.50.10" className="w-full px-2.5 py-2 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="ippool-end" className="block text-xs font-medium mb-1">End IP</label>
                  <input id="ippool-end" required value={poolEnd} onChange={(e) => setPoolEnd(e.target.value)} placeholder="10.20.50.250" className="w-full px-2.5 py-2 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="ippool-total" className="block text-xs font-medium mb-1">Total IPs</label>
                  <input id="ippool-total" type="number" min={1} max={65534} value={poolTotal} onChange={(e) => setPoolTotal(Number(e.target.value))} className="w-full px-2.5 py-2 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex justify-end gap-2">
                <button type="button" onClick={() => setPoolOpen(false)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700">Cancel</button>
                <button type="submit" className="px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white">
                  {editingPool ? 'Update Pool' : 'Create Pool'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {open && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="add-net-title"
          onClick={() => setOpen(false)}
        >
          <div
            className="w-full max-w-lg max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <h2 id="add-net-title" className="text-base font-semibold text-slate-900 dark:text-slate-100">
                {editingNet ? `Edit Interface — ${editingNet.name}` : 'Configure Network Interface'}
              </h2>
              <button type="button" onClick={() => setOpen(false)} aria-label="Close modal" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <form onSubmit={handleSubmit} className="p-6 space-y-4">
              {err && <p className="text-xs text-rose-600 dark:text-rose-400">{err}</p>}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="net-name" className="block text-xs font-medium mb-1">Interface Name</label>
                  <input id="net-name" disabled={Boolean(editingNet)} type="text" value={name} onChange={(e) => setName(e.target.value)} placeholder="vmbr3" className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] disabled:opacity-50" />
                </div>
                <div>
                  <label htmlFor="net-type" className="block text-xs font-medium mb-1">Type</label>
                  <select id="net-type" disabled={Boolean(editingNet)} value={type} onChange={(e) => setType(e.target.value as NetworkType)} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] disabled:opacity-50">
                    <option value="bridge">Bridge</option>
                    <option value="bond">Bond (LACP)</option>
                    <option value="vlan">VLAN</option>
                  </select>
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="net-node" className="block text-xs font-medium mb-1">Node</label>
                  <select id="net-node" disabled={Boolean(editingNet)} value={nodeId} onChange={(e) => setNodeId(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] disabled:opacity-50">
                    {data.nodes.length === 0 ? (
                      <option value="">No nodes available</option>
                    ) : (
                      data.nodes.map((n) => <option key={n.id} value={n.id}>{n.id}</option>)
                    )}
                  </select>
                </div>
                <div>
                  <label htmlFor="net-slaves" className="block text-xs font-medium mb-1">Slaves / Ports</label>
                  <input id="net-slaves" type="text" value={slaves} onChange={(e) => setSlaves(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                <div>
                  <label htmlFor="net-cidr" className="block text-xs font-medium mb-1">CIDR</label>
                  <input id="net-cidr" type="text" value={cidr} onChange={(e) => setCidr(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="net-gw" className="block text-xs font-medium mb-1">Gateway</label>
                  <input id="net-gw" type="text" value={gateway} onChange={(e) => setGateway(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="net-mtu" className="block text-xs font-medium mb-1">MTU</label>
                  <input id="net-mtu" type="number" value={mtu} onChange={(e) => setMtu(Number(e.target.value))} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="net-vlan" className="block text-xs font-medium mb-1">VLAN ID</label>
                  <input id="net-vlan" type="number" min={0} max={4094} value={vlanId} onChange={(e) => setVlanId(Number(e.target.value))} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="net-comment" className="block text-xs font-medium mb-1">Comment</label>
                  <input id="net-comment" type="text" value={comment} onChange={(e) => setComment(e.target.value)} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex justify-end gap-2">
                <button type="button" onClick={() => setOpen(false)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700">Cancel</button>
                <button type="submit" className="px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white hover:bg-blue-700">Apply Config</button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
