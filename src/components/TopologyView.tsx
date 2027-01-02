import { GitFork, HardDrive, Monitor, Network, Server } from 'lucide-react';
import type { ClusterOverview } from '../types/sparkve';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';

interface TopologyViewProps {
  data: ClusterOverview;
}

export function TopologyView({ data }: TopologyViewProps) {
  const hostInterfaces = data.host.interfaces.filter((i) => !i.internal);

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Infrastructure Topology"
        subtitle="Live relationship graph built strictly from observed host interfaces, hypervisor nodes, bridges, storage pools, and VM metadata."
        ribbon="GRAPH"
        tone="cyan"
        icon={<GitFork className="w-5 h-5" />}
      />

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard label="CLUSTER NODES" value={data.nodes.length} subtext={data.host.hostname} ribbon="NODES" tone="blue" icon={<Server className="w-4 h-4" />} />
        <RibbonKpiCard label="BRIDGES / NICS" value={data.networks.length + hostInterfaces.length} subtext={`${hostInterfaces.length} observed host NICs`} ribbon="NET" tone="cyan" icon={<Network className="w-4 h-4" />} />
        <RibbonKpiCard label="STORAGE POOLS" value={data.storages.length} subtext="Configured datastores" ribbon="STORE" tone="amber" icon={<HardDrive className="w-4 h-4" />} />
        <RibbonKpiCard label="WORKLOAD VMS" value={data.instances.length} subtext="Metadata-tracked guests" ribbon="VMS" tone="emerald" icon={<Monitor className="w-4 h-4" />} />
      </div>

      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 overflow-x-auto">
        <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-4">Node → Network → Storage → VM Map</h2>

        <div className="min-w-[780px] grid grid-cols-4 gap-5 items-start">
          {/* Column 1: Nodes */}
          <div className="space-y-3">
            <div className="text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
              <Server className="w-3.5 h-3.5 text-blue-500" aria-hidden="true" />
              Hypervisor Nodes
            </div>
            {data.nodes.map((node) => (
              <div key={node.id} className="rounded-lg border border-blue-200 dark:border-blue-800/70 bg-blue-50/50 dark:bg-blue-950/25 p-3">
                <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{node.hostname}</div>
                <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-0.5">{node.ip}</div>
                <div className="text-[11px] text-slate-600 dark:text-slate-300 mt-1 tabular-nums">
                  {node.cpuCores} cores · {node.memoryTotalGb} GiB RAM
                </div>
              </div>
            ))}
          </div>

          {/* Column 2: Networks */}
          <div className="space-y-3">
            <div className="text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
              <Network className="w-3.5 h-3.5 text-cyan-500" aria-hidden="true" />
              Host NICs & Bridges
            </div>
            {hostInterfaces.map((nic) => (
              <div key={nic.name} className="rounded-lg border border-cyan-200 dark:border-cyan-800/70 bg-cyan-50/50 dark:bg-cyan-950/25 p-3">
                <div className="text-xs font-mono font-semibold text-slate-900 dark:text-slate-100">{nic.name}</div>
                <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 truncate mt-0.5">{nic.addresses[0] ?? nic.mac}</div>
                <div className="text-[10px] uppercase text-cyan-700 dark:text-cyan-300 mt-1">Observed Host NIC</div>
              </div>
            ))}
            {data.networks.map((net) => (
              <div key={net.id} className="rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-[#0B1016] p-3">
                <div className="text-xs font-mono font-semibold text-slate-900 dark:text-slate-100">{net.name}</div>
                <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-0.5">{net.cidr || net.type}</div>
                <div className="text-[10px] uppercase text-slate-500 dark:text-slate-400 mt-1">{net.type} · MTU {net.mtu}</div>
              </div>
            ))}
            {hostInterfaces.length === 0 && data.networks.length === 0 && (
              <div className="text-xs text-slate-500 dark:text-slate-400 italic py-2">No non-loopback NICs or bridges configured.</div>
            )}
          </div>

          {/* Column 3: Storage */}
          <div className="space-y-3">
            <div className="text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
              <HardDrive className="w-3.5 h-3.5 text-amber-500" aria-hidden="true" />
              Storage Pools
            </div>
            {data.storages.length === 0 ? (
              <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 p-3 text-xs text-slate-500 dark:text-slate-400">
                No storage pools defined yet.
              </div>
            ) : (
              data.storages.map((s) => (
                <div key={s.id} className="rounded-lg border border-amber-200 dark:border-amber-800/70 bg-amber-50/50 dark:bg-amber-950/25 p-3">
                  <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{s.name}</div>
                  <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-0.5">{s.type} · {s.path}</div>
                  <div className="text-[10px] uppercase text-amber-700 dark:text-amber-300 mt-1">
                    {s.verified ? 'Verified' : 'Unverified'}
                  </div>
                </div>
              ))
            )}
          </div>

          {/* Column 4: VMs */}
          <div className="space-y-3">
            <div className="text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
              <Monitor className="w-3.5 h-3.5 text-emerald-500" aria-hidden="true" />
              Virtual Machines
            </div>
            {data.instances.length === 0 ? (
              <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 p-3 text-xs text-slate-500 dark:text-slate-400">
                No VMs registered yet.
              </div>
            ) : (
              data.instances.map((vm) => (
                <div key={vm.id} className="rounded-lg border border-emerald-200 dark:border-emerald-800/70 bg-emerald-50/50 dark:bg-emerald-950/25 p-3">
                  <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{vm.name}</div>
                  <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-0.5">
                    {vm.networkBridge} · {vm.storagePool}
                  </div>
                  <div className="text-[10px] uppercase text-emerald-700 dark:text-emerald-300 mt-1">
                    {vm.status} · {vm.vcpus} vCPU
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      </section>
    </div>
  );
}
