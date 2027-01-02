import { useEffect, useState, type FormEvent } from 'react';
import { Monitor, ShieldAlert, CheckCircle2, Info, Copy, Check, FileCode } from 'lucide-react';
import {
  VIRTIO_DRIVER_FAMILIES,
  VIRTIO_WIN_CATALOG_SOURCE,
  VIRTIO_WIN_CATALOG_VERSION,
  WINDOWS_COMPATIBILITY_MATRIX,
  WINDOWS_HARDWARE_PROFILES,
} from '../data/windowsProfiles';

interface WindowsProfilesViewProps {
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
}

const DOMAIN_OS_IDS = [
  { id: 'win11-26h2', label: 'Windows 11 26H2 (Profile A · SB + vTPM)' },
  { id: 'win11-24h2', label: 'Windows 11 24H2 (Profile A · SB + vTPM)' },
  { id: 'win10-22h2', label: 'Windows 10 22H2 (Profile B · EOL/VLAN)' },
  { id: 'win2025', label: 'Windows Server 2025 (Profile C · SB + vTPM)' },
  { id: 'win2022', label: 'Windows Server 2022 (Profile D · SB)' },
  { id: 'win2019', label: 'Windows Server 2019 (Profile E · SB)' },
  { id: 'win2016', label: 'Windows Server 2016 (Profile F · Extended)' },
  { id: 'win2012r2-legacy', label: 'Windows Server 2012 R2 (Profile G · Legacy)' },
  { id: 'win7-legacy', label: 'Windows 7 SP1 (Profile H · Legacy)' },
] as const;

export function WindowsProfilesView({ apiFetch }: WindowsProfilesViewProps) {
  const [familyFilter, setFamilyFilter] = useState<'all' | 'client' | 'server'>('all');
  const [apiCatalog, setApiCatalog] = useState<{ version: string; count: number } | null>(null);
  const [catalogError, setCatalogError] = useState('');
  const [guardCheck, setGuardCheck] = useState<{ allowed: boolean; blockers: string[]; warnings: string[]; profile: string } | null>(null);
  const [guardError, setGuardError] = useState('');

  const [xmlOsId, setXmlOsId] = useState<string>('win11-26h2');
  const [xmlName, setXmlName] = useState('win11-workstation-01');
  const [xmlVcpus, setXmlVcpus] = useState(4);
  const [xmlMemoryMb, setXmlMemoryMb] = useState(8192);
  const [xmlDiskPath, setXmlDiskPath] = useState('/var/lib/libvirt/images/win11-workstation-01.qcow2');
  const [xmlVirtioIso, setXmlVirtioIso] = useState('');
  const [xmlBridge, setXmlBridge] = useState('vmbr0');
  const [xmlSecureBoot, setXmlSecureBoot] = useState(true);
  const [xmlVtpm2, setXmlVtpm2] = useState(true);
  const [xmlResult, setXmlResult] = useState<{ appliedToHost: boolean; xml: string } | null>(null);
  const [xmlError, setXmlError] = useState('');
  const [xmlLoading, setXmlLoading] = useState(false);
  const [xmlCopied, setXmlCopied] = useState(false);

  const runGuardCheck = async (osId: string, secureBoot: boolean, vtpm2: boolean) => {
    setGuardError('');
    try {
      const res = await apiFetch<{ allowed: boolean; blockers: string[]; warnings: string[]; requirement: { profile: string } }>(
        '/api/windows/profiles/validate',
        { method: 'POST', body: JSON.stringify({ osId, uefi: true, secureBoot, vtpm2, vlan: 20 }) },
      );
      setGuardCheck({ allowed: res.allowed, blockers: res.blockers, warnings: res.warnings, profile: res.requirement.profile });
    } catch (err) {
      setGuardCheck(null);
      setGuardError(err instanceof Error ? err.message : 'Windows security guard validation failed.');
    }
  };

  const handleGenerateXml = async (e: FormEvent) => {
    e.preventDefault();
    setXmlError('');
    setXmlCopied(false);
    setXmlLoading(true);
    try {
      const payload: {
        name: string;
        osId: string;
        vcpus: number;
        memoryMb: number;
        diskPath: string;
        networkBridge: string;
        secureBoot: boolean;
        vtpm2: boolean;
        virtioWinIso?: string;
      } = {
        name: xmlName.trim(),
        osId: xmlOsId,
        vcpus: Number(xmlVcpus),
        memoryMb: Number(xmlMemoryMb),
        diskPath: xmlDiskPath.trim(),
        networkBridge: xmlBridge.trim(),
        secureBoot: xmlSecureBoot,
        vtpm2: xmlVtpm2,
      };
      if (xmlVirtioIso.trim()) payload.virtioWinIso = xmlVirtioIso.trim();
      const res = await apiFetch<{ appliedToHost: boolean; xml: string }>('/api/windows/domain-xml', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setXmlResult(res);
    } catch (err) {
      setXmlResult(null);
      setXmlError(err instanceof Error ? err.message : 'Failed to generate libvirt Windows domain XML.');
    } finally {
      setXmlLoading(false);
    }
  };

  const handleCopyXml = async () => {
    if (!xmlResult?.xml) return;
    try {
      await navigator.clipboard.writeText(xmlResult.xml);
      setXmlCopied(true);
      window.setTimeout(() => setXmlCopied(false), 2000);
    } catch {
      setXmlError('Clipboard access denied. Select and copy the XML manually.');
    }
  };

  useEffect(() => {
    let active = true;
    apiFetch<{ version: string; families: unknown[] }>('/api/catalog/virtio-win')
      .then((res) => {
        if (active) {
          setCatalogError('');
          setApiCatalog({ version: res.version, count: Array.isArray(res.families) ? res.families.length : 0 });
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setApiCatalog(null);
          setCatalogError(err instanceof Error ? err.message : 'Unable to fetch VirtIO-Win catalog from API.');
        }
      });
    return () => {
      active = false;
    };
  }, [apiFetch]);
  const filteredOs = WINDOWS_COMPATIBILITY_MATRIX.filter(
    (entry) => familyFilter === 'all' || entry.family === familyFilter,
  );

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-xl font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
          <Monitor className="w-5 h-5 text-blue-600 dark:text-blue-400" aria-hidden="true" />
          Windows Virtualization Optimization Engine
        </h1>
        <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
          Reference hardware profiles (A–L), OS compatibility matrix, and Fedora/Red Hat VirtIO-Win catalog ({VIRTIO_WIN_CATALOG_VERSION})
        </p>
      </div>

      <div className="px-4 py-3 rounded-lg border border-amber-300/70 dark:border-amber-600/40 bg-amber-50/80 dark:bg-amber-950/25 text-xs text-amber-900 dark:text-amber-200 flex items-start gap-2.5">
        <Info className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
        <div>
          <span className="font-semibold">Reference Configuration Catalog Only:</span> No live Windows guest boot tests or DiskSpd/SQL benchmarks have been executed because licensed Windows media are absent.
          {apiCatalog ? (
            <span className="ml-1.5 font-mono text-emerald-800 dark:text-emerald-300">
              API verified: VirtIO-Win {apiCatalog.version} ({apiCatalog.count} driver families).
            </span>
          ) : null}
        </div>
      </div>

      {catalogError && (
        <div role="alert" className="px-4 py-2.5 rounded-lg border border-rose-300/70 dark:border-rose-700/60 bg-rose-50 dark:bg-rose-950/30 text-xs text-rose-800 dark:text-rose-200">
          VirtIO-Win catalog API error: {catalogError}
        </div>
      )}

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Live Windows Security Guard</h2>
          <p className="text-xs text-slate-600 dark:text-slate-400">Verifies Secure Boot / vTPM 2.0 downgrade protection and legacy VLAN isolation via Go API.</p>
          {guardError && (
            <p role="alert" className="text-xs font-mono text-rose-600 dark:text-rose-400">{guardError}</p>
          )}
          {guardCheck && (
            <p className={`text-xs font-mono ${guardCheck.allowed ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'}`}>
              Profile {guardCheck.profile}: {guardCheck.allowed ? 'ALLOWED' : 'BLOCKED'}
              {guardCheck.blockers.length > 0 ? ` · ${guardCheck.blockers.join('; ')}` : ''}
              {guardCheck.warnings.length > 0 ? ` · WARN: ${guardCheck.warnings.join('; ')}` : ''}
            </p>
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <button type="button" onClick={() => void runGuardCheck('win11-26h2', true, true)} className="px-2.5 py-1.5 text-xs rounded border border-emerald-600 text-emerald-700 dark:text-emerald-400 cursor-pointer">
            Test Win11 Valid
          </button>
          <button type="button" onClick={() => void runGuardCheck('win11-26h2', false, false)} className="px-2.5 py-1.5 text-xs rounded border border-rose-600 text-rose-700 dark:text-rose-400 cursor-pointer">
            Test Downgrade Block
          </button>
        </div>
      </section>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
              <FileCode className="w-4 h-4 text-blue-600 dark:text-blue-400" aria-hidden="true" />
              Libvirt Windows Domain XML Generator
            </h2>
            <p className="text-xs text-slate-600 dark:text-slate-400 mt-0.5">
              Renders OVMF Secure Boot, <span className="font-mono">swtpm</span> <span className="font-mono">tpm-crb</span> vTPM 2.0, Hyper-V enlightenments, and QEMU Guest Agent channel XML (not applied to host).
            </p>
          </div>
          {xmlResult && (
            <button
              type="button"
              onClick={() => void handleCopyXml()}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
            >
              {xmlCopied ? <Check className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" aria-hidden="true" /> : <Copy className="w-3.5 h-3.5" aria-hidden="true" />}
              {xmlCopied ? 'Copied' : 'Copy XML'}
            </button>
          )}
        </div>
        <form onSubmit={handleGenerateXml} className="space-y-3">
          <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-3">
            <div>
              <label htmlFor="win-xml-os" className="block text-[11px] font-semibold uppercase tracking-wide text-slate-600 dark:text-slate-400 mb-1">OS Profile</label>
              <select
                id="win-xml-os"
                value={xmlOsId}
                onChange={(e) => setXmlOsId(e.target.value)}
                className="w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              >
                {DOMAIN_OS_IDS.map((item) => (
                  <option key={item.id} value={item.id}>{item.label}</option>
                ))}
              </select>
            </div>
            <div>
              <label htmlFor="win-xml-name" className="block text-[11px] font-semibold uppercase tracking-wide text-slate-600 dark:text-slate-400 mb-1">VM Name</label>
              <input
                id="win-xml-name"
                required
                value={xmlName}
                onChange={(e) => setXmlName(e.target.value)}
                placeholder="win11-workstation-01"
                className="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>
            <div>
              <label htmlFor="win-xml-vcpus" className="block text-[11px] font-semibold uppercase tracking-wide text-slate-600 dark:text-slate-400 mb-1">vCPUs</label>
              <input
                id="win-xml-vcpus"
                type="number"
                min={1}
                max={256}
                required
                value={xmlVcpus}
                onChange={(e) => setXmlVcpus(Number(e.target.value))}
                className="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>
            <div>
              <label htmlFor="win-xml-mem" className="block text-[11px] font-semibold uppercase tracking-wide text-slate-600 dark:text-slate-400 mb-1">Memory (MiB)</label>
              <input
                id="win-xml-mem"
                type="number"
                min={1024}
                step={512}
                required
                value={xmlMemoryMb}
                onChange={(e) => setXmlMemoryMb(Number(e.target.value))}
                className="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>
          </div>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <div>
              <label htmlFor="win-xml-disk" className="block text-[11px] font-semibold uppercase tracking-wide text-slate-600 dark:text-slate-400 mb-1">Disk Path (qcow2)</label>
              <input
                id="win-xml-disk"
                required
                value={xmlDiskPath}
                onChange={(e) => setXmlDiskPath(e.target.value)}
                placeholder="/var/lib/libvirt/images/win11.qcow2"
                className="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>
            <div>
              <label htmlFor="win-xml-bridge" className="block text-[11px] font-semibold uppercase tracking-wide text-slate-600 dark:text-slate-400 mb-1">Network Bridge</label>
              <input
                id="win-xml-bridge"
                required
                value={xmlBridge}
                onChange={(e) => setXmlBridge(e.target.value)}
                placeholder="vmbr0"
                className="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>
            <div>
              <label htmlFor="win-xml-iso" className="block text-[11px] font-semibold uppercase tracking-wide text-slate-600 dark:text-slate-400 mb-1">VirtIO-Win ISO (optional)</label>
              <input
                id="win-xml-iso"
                value={xmlVirtioIso}
                onChange={(e) => setXmlVirtioIso(e.target.value)}
                placeholder="/var/lib/libvirt/isos/virtio-win.iso"
                className="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-4 text-xs text-slate-700 dark:text-slate-300">
              <label className="flex items-center gap-2">
                <input type="checkbox" checked={xmlSecureBoot} onChange={(e) => setXmlSecureBoot(e.target.checked)} />
                OVMF Secure Boot
              </label>
              <label className="flex items-center gap-2">
                <input type="checkbox" checked={xmlVtpm2} onChange={(e) => setXmlVtpm2(e.target.checked)} />
                vTPM 2.0 (swtpm / tpm-crb)
              </label>
            </div>
            <button
              type="submit"
              disabled={xmlLoading}
              className="px-3.5 py-2 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
            >
              {xmlLoading ? 'Rendering…' : 'Generate Domain XML'}
            </button>
          </div>
        </form>
        {xmlError && (
          <div role="alert" className="px-3 py-2 rounded-lg border border-rose-300/70 dark:border-rose-700/60 bg-rose-50 dark:bg-rose-950/30 text-xs text-rose-800 dark:text-rose-200">
            {xmlError}
          </div>
        )}
        {xmlResult && (
          <div className="space-y-1.5">
            <div className="text-[11px] font-mono text-slate-600 dark:text-slate-400">
              appliedToHost: {String(xmlResult.appliedToHost)} · Ready for review / <span className="font-semibold">virsh define</span>
            </div>
            <pre className="p-4 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto max-h-80 leading-relaxed">
              {xmlResult.xml}
            </pre>
          </div>
        )}
      </section>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Windows OS Compatibility Matrix</h2>
          <div className="flex items-center gap-1 text-xs" role="group" aria-label="Windows family filter">
            {(['all', 'client', 'server'] as const).map((f) => (
              <button
                key={f}
                type="button"
                onClick={() => setFamilyFilter(f)}
                className={`px-2.5 py-1 rounded border capitalize ${
                  familyFilter === f
                    ? 'border-blue-600 bg-blue-50 text-blue-700 dark:bg-blue-500/15 dark:text-blue-300'
                    : 'border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400'
                }`}
              >
                {f}
              </button>
            ))}
          </div>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[780px] text-xs">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0E141C] text-slate-500 dark:text-slate-400">
                <th className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Guest OS</th>
                <th className="text-left font-medium px-3 py-2.5 whitespace-nowrap">Vendor Support</th>
                <th className="text-left font-medium px-3 py-2.5 whitespace-nowrap">Profile</th>
                <th className="text-left font-medium px-3 py-2.5 whitespace-nowrap">Security (SB / vTPM)</th>
                <th className="text-left font-medium px-3 py-2.5 whitespace-nowrap">VirtIO</th>
                <th className="text-left font-medium px-5 py-2.5">Security & Migration Notes</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {filteredOs.map((row) => (
                <tr key={row.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                  <td className="px-5 py-2.5 font-medium text-slate-900 dark:text-slate-100 whitespace-nowrap">{row.osName}</td>
                  <td className="px-3 py-2.5 whitespace-nowrap">
                    {row.vendorSupport === 'supported' ? (
                      <span className="inline-flex items-center gap-1 text-emerald-700 dark:text-emerald-400 font-medium">
                        <CheckCircle2 className="w-3.5 h-3.5" aria-hidden="true" /> Supported
                      </span>
                    ) : row.vendorSupport === 'extended' ? (
                      <span className="text-amber-700 dark:text-amber-400 font-medium">Extended / ESU</span>
                    ) : (
                      <span className="inline-flex items-center gap-1 text-rose-700 dark:text-rose-400 font-medium">
                        <ShieldAlert className="w-3.5 h-3.5" aria-hidden="true" /> EOL / Legacy
                      </span>
                    )}
                  </td>
                  <td className="px-3 py-2.5 font-mono text-slate-700 dark:text-slate-300 whitespace-nowrap">Profile {row.recommendedProfile}</td>
                  <td className="px-3 py-2.5 font-mono text-slate-700 dark:text-slate-300 whitespace-nowrap">
                    {row.secureBoot ? 'SB' : 'No SB'} / {row.vtpm2 ? 'vTPM 2.0' : 'No TPM'}
                  </td>
                  <td className="px-3 py-2.5 font-mono text-slate-700 dark:text-slate-300 whitespace-nowrap">{row.virtioSupport}</td>
                  <td className="px-5 py-2.5 text-slate-600 dark:text-slate-400">
                    <div>{row.securityNote}</div>
                    <div className="text-[11px] text-slate-500 mt-0.5">{row.migrationNote}</div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Workload Hardware Profiles (A–L)</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[820px] text-xs">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0E141C] text-slate-500 dark:text-slate-400">
                <th className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Profile</th>
                <th className="text-left font-medium px-3 py-2.5 whitespace-nowrap">CPU / Memory</th>
                <th className="text-left font-medium px-3 py-2.5 whitespace-nowrap">Storage Policy</th>
                <th className="text-left font-medium px-3 py-2.5 whitespace-nowrap">Network</th>
                <th className="text-left font-medium px-3 py-2.5 whitespace-nowrap">Live Mig</th>
                <th className="text-left font-medium px-5 py-2.5">Engineering Caveat</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {WINDOWS_HARDWARE_PROFILES.map((p) => (
                <tr key={p.code} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                  <td className="px-5 py-2.5">
                    <div className="font-medium text-slate-900 dark:text-slate-100 whitespace-nowrap">
                      <span className="font-mono text-blue-600 dark:text-blue-400 mr-1.5">{p.code}</span>
                      {p.name}
                    </div>
                    <div className="text-[11px] text-slate-500">{p.workload}</div>
                  </td>
                  <td className="px-3 py-2.5 font-mono text-slate-700 dark:text-slate-300">
                    <div>{p.cpuModel}</div>
                    <div className="text-[11px] text-slate-500">
                      Balloon: {p.ballooning} · Hugepages: {p.hugepages ? 'on' : 'off'}
                    </div>
                  </td>
                  <td className="px-3 py-2.5 font-mono text-slate-700 dark:text-slate-300">
                    <div>{p.diskController}</div>
                    <div className="text-[11px] text-slate-500">cache={p.diskCache}, aio={p.ioMode}</div>
                  </td>
                  <td className="px-3 py-2.5 font-mono text-slate-700 dark:text-slate-300 whitespace-nowrap">{p.networkModel}</td>
                  <td className="px-3 py-2.5 font-mono whitespace-nowrap">
                    <span className={p.migrationCompatible ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'}>
                      {p.migrationCompatible ? 'Compatible' : 'Restricted'}
                    </span>
                  </td>
                  <td className="px-5 py-2.5 text-slate-600 dark:text-slate-400">{p.caveat}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">VirtIO-Win Driver Family Catalog</h2>
          <a
            href={VIRTIO_WIN_CATALOG_SOURCE}
            target="_blank"
            rel="noopener noreferrer"
            className="text-xs font-mono text-blue-600 dark:text-blue-400 hover:underline"
          >
            virtio-win-pkg-scripts ({VIRTIO_WIN_CATALOG_VERSION})
          </a>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[640px] text-xs">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0E141C] text-slate-500 dark:text-slate-400">
                <th className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Driver</th>
                <th className="text-left font-medium px-4 py-2.5">Purpose</th>
                <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Catalog Ver</th>
                <th className="text-left font-medium px-5 py-2.5">Provenance Notes</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {VIRTIO_DRIVER_FAMILIES.map((d) => (
                <tr key={d.driver}>
                  <td className="px-5 py-2.5 font-mono font-medium text-slate-900 dark:text-slate-100 whitespace-nowrap">{d.driver}</td>
                  <td className="px-4 py-2.5 text-slate-700 dark:text-slate-300">{d.purpose}</td>
                  <td className="px-4 py-2.5 font-mono text-slate-600 dark:text-slate-400 whitespace-nowrap">{d.signedCatalogVersion}</td>
                  <td className="px-5 py-2.5 text-slate-500 dark:text-slate-400">{d.notes}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
