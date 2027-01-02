import { useEffect, useState, type FormEvent } from 'react';
import { Check, Code2, Copy, Download, Edit3, Plus, Shield, ShieldCheck, ShieldOff } from 'lucide-react';
import type { ClusterOverview, FirewallRule, Role } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { exportTableToPdf } from '../utils/pdfExport';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';
import { ConfirmButton } from './ConfirmButton';

interface FirewallViewProps {
  data: ClusterOverview;
  role: Role;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onUpdateOverview: (overview: ClusterOverview) => void;
  onNotify: (message: string, kind?: 'ok' | 'err') => void;
}

export function FirewallView({ data, role, apiFetch, onUpdateOverview, onNotify }: FirewallViewProps) {
  const canManage = hasPermission(role, 'network:manage');
  const nftSub = data.host.subsystems.find((s) => s.id === 'nftables');

  const [editingRule, setEditingRule] = useState<FirewallRule | null>(null);
  const [name, setName] = useState('');
  const [direction, setDirection] = useState<'in' | 'out' | 'forward'>('in');
  const [protocol, setProtocol] = useState<'tcp' | 'udp' | 'icmp' | 'all'>('tcp');
  const [port, setPort] = useState('443');
  const [sourceCidr, setSourceCidr] = useState('any');
  const [destCidr, setDestCidr] = useState('any');
  const [action, setAction] = useState<'accept' | 'drop' | 'reject'>('accept');
  const [comment, setComment] = useState('');
  const [formError, setFormError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const [previewOpen, setPreviewOpen] = useState(false);
  const [nftConfig, setNftConfig] = useState('');
  const [loadingPreview, setLoadingPreview] = useState(false);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!previewOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setPreviewOpen(false);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [previewOpen]);

  const resetForm = () => {
    setEditingRule(null);
    setName('');
    setDirection('in');
    setProtocol('tcp');
    setPort('443');
    setSourceCidr('any');
    setDestCidr('any');
    setAction('accept');
    setComment('');
    setFormError('');
  };

  const startEditRule = (rule: FirewallRule) => {
    setEditingRule(rule);
    setName(rule.name);
    setDirection(rule.direction);
    setProtocol(rule.protocol);
    setPort(rule.port);
    setSourceCidr(rule.sourceCidr);
    setDestCidr(rule.destCidr);
    setAction(rule.action);
    setComment(rule.comment ?? '');
    setFormError('');
  };

  const enabledRules = data.firewallRules.filter((r) => r.enabled).length;
  const acceptRules = data.firewallRules.filter((r) => r.action === 'accept').length;
  const blockRules = data.firewallRules.filter((r) => r.action !== 'accept').length;

  const handleSaveRule = async (e: FormEvent) => {
    e.preventDefault();
    setFormError('');
    setSubmitting(true);
    const payload = {
      name: name.trim(),
      direction,
      protocol,
      port: protocol === 'icmp' || protocol === 'all' ? 'any' : port.trim(),
      sourceCidr: sourceCidr.trim() || 'any',
      destCidr: destCidr.trim() || 'any',
      action,
      enabled: editingRule ? editingRule.enabled : true,
      comment: comment.trim(),
    };
    try {
      const url = editingRule
        ? `/api/firewall/rules/${encodeURIComponent(editingRule.id)}`
        : '/api/firewall/rules';
      const method = editingRule ? 'PUT' : 'POST';
      const res = await apiFetch<{ rule: FirewallRule; overview: ClusterOverview }>(url, {
        method,
        body: JSON.stringify(payload),
      });
      onUpdateOverview(res.overview);
      onNotify(`${editingRule ? 'Updated' : 'Saved'} firewall rule "${res.rule.name}" (preview only)`);
      resetForm();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Unable to save firewall rule.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleToggleRule = async (rule: FirewallRule) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(
        `/api/firewall/rules/${encodeURIComponent(rule.id)}`,
        {
          method: 'PUT',
          body: JSON.stringify({
            name: rule.name,
            direction: rule.direction,
            protocol: rule.protocol,
            port: rule.port,
            sourceCidr: rule.sourceCidr,
            destCidr: rule.destCidr,
            action: rule.action,
            enabled: !rule.enabled,
            comment: rule.comment ?? '',
          }),
        },
      );
      onUpdateOverview(res.overview);
      onNotify(`${rule.enabled ? 'Disabled' : 'Enabled'} rule "${rule.name}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Update failed', 'err');
    }
  };

  const handleDeleteRule = async (rule: FirewallRule) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(
        `/api/firewall/rules/${encodeURIComponent(rule.id)}`,
        { method: 'DELETE' },
      );
      onUpdateOverview(res.overview);
      if (editingRule?.id === rule.id) resetForm();
      onNotify(`Deleted rule "${rule.name}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleOpenPreview = async () => {
    setCopied(false);
    setPreviewOpen(true);
    setLoadingPreview(true);
    try {
      const res = await apiFetch<{ content: string }>('/api/firewall/nftables-config');
      setNftConfig(res.content);
    } catch (err) {
      setNftConfig(`# Error generating config: ${err instanceof Error ? err.message : 'unknown'}`);
    } finally {
      setLoadingPreview(false);
    }
  };

  const handleCopyConfig = async () => {
    if (!nftConfig || loadingPreview) return;
    try {
      await navigator.clipboard.writeText(nftConfig);
      setCopied(true);
      onNotify('Copied nftables.conf preview to clipboard');
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      onNotify('Clipboard copy unavailable in this browser context', 'err');
    }
  };

  const handleExportPdf = () => {
    void exportTableToPdf({
      title: 'Firewall Ruleset',
      subtitle: `${data.firewallRules.length} nftables rule(s) · Preview only (appliedToHost: false)`,
      filename: 'sparkve-firewall-rules.pdf',
      columns: ['Name', 'Direction', 'Protocol', 'Port', 'Source CIDR', 'Dest CIDR', 'Action', 'Enabled'],
      rows: data.firewallRules.map((r) => [r.name, r.direction, r.protocol, r.port, r.sourceCidr, r.destCidr, r.action, r.enabled ? 'yes' : 'no']),
    });
  };

  const inputClass =
    'w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40';
  const labelClass = 'block text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 mb-1';

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Firewall & nftables"
        subtitle="Manage cluster-level ingress, egress, and forward rules and preview Debian /etc/nftables.conf output."
        ribbon="NFTABLES"
        tone="rose"
        icon={<Shield className="w-5 h-5" />}
        actions={
          <>
            <button
              type="button"
              onClick={() => void handleOpenPreview()}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <Code2 className="w-3.5 h-3.5" aria-hidden="true" />
              Preview nftables.conf
            </button>
            <button
              type="button"
              onClick={handleExportPdf}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <Download className="w-3.5 h-3.5" aria-hidden="true" />
              Export PDF
            </button>
          </>
        }
      />

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard label="TOTAL RULES" value={data.firewallRules.length} subtext="Persisted policy definitions" ribbon="RULES" tone="blue" icon={<Shield className="w-4 h-4" />} />
        <RibbonKpiCard label="ENABLED" value={enabledRules} subtext="Included in nftables preview" ribbon="ACTIVE" tone="emerald" icon={<ShieldCheck className="w-4 h-4" />} />
        <RibbonKpiCard label="ALLOW / BLOCK" value={`${acceptRules} / ${blockRules}`} subtext="Accept vs drop/reject" ribbon="POLICY" tone="rose" icon={<ShieldOff className="w-4 h-4" />} />
        <RibbonKpiCard
          label="HOST NFTABLES"
          value={nftSub?.available ? 'Detected' : 'Missing'}
          subtext="Not applied automatically (safe preview)"
          ribbon="HOST"
          tone={nftSub?.available ? 'emerald' : 'amber'}
          icon={<Code2 className="w-4 h-4" />}
        />
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-12 gap-5">
        <section className="xl:col-span-4 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
              {editingRule ? `Edit Rule — ${editingRule.name}` : 'Add Firewall Rule'}
            </h2>
            {editingRule && (
              <button type="button" onClick={resetForm} className="text-xs text-slate-500 hover:text-slate-900 dark:hover:text-slate-100 cursor-pointer">
                Cancel
              </button>
            )}
          </div>
          <form onSubmit={handleSaveRule} className="space-y-3">
            <div>
              <label className={labelClass} htmlFor="fw-name">Rule Name</label>
              <input id="fw-name" required value={name} onChange={(e) => setName(e.target.value)} placeholder="Allow HTTPS Mgmt" className={inputClass} />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div>
                <label className={labelClass} htmlFor="fw-dir">Direction</label>
                <select id="fw-dir" value={direction} onChange={(e) => setDirection(e.target.value as 'in' | 'out' | 'forward')} className={inputClass}>
                  <option value="in">Inbound (in)</option>
                  <option value="out">Outbound (out)</option>
                  <option value="forward">Forward</option>
                </select>
              </div>
              <div>
                <label className={labelClass} htmlFor="fw-action">Action</label>
                <select id="fw-action" value={action} onChange={(e) => setAction(e.target.value as 'accept' | 'drop' | 'reject')} className={inputClass}>
                  <option value="accept">Accept</option>
                  <option value="drop">Drop</option>
                  <option value="reject">Reject</option>
                </select>
              </div>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div>
                <label className={labelClass} htmlFor="fw-proto">Protocol</label>
                <select id="fw-proto" value={protocol} onChange={(e) => setProtocol(e.target.value as 'tcp' | 'udp' | 'icmp' | 'all')} className={inputClass}>
                  <option value="tcp">TCP</option>
                  <option value="udp">UDP</option>
                  <option value="icmp">ICMP</option>
                  <option value="all">All</option>
                </select>
              </div>
              <div>
                <label className={labelClass} htmlFor="fw-port">Port / Range</label>
                <input
                  id="fw-port"
                  disabled={protocol === 'icmp' || protocol === 'all'}
                  value={protocol === 'icmp' || protocol === 'all' ? 'any' : port}
                  onChange={(e) => setPort(e.target.value)}
                  placeholder="443 or 8000-8080"
                  className={inputClass}
                />
              </div>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div>
                <label className={labelClass} htmlFor="fw-src">Source CIDR</label>
                <input id="fw-src" value={sourceCidr} onChange={(e) => setSourceCidr(e.target.value)} placeholder="any or 10.0.0.0/8" className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor="fw-dst">Dest CIDR</label>
                <input id="fw-dst" value={destCidr} onChange={(e) => setDestCidr(e.target.value)} placeholder="any" className={inputClass} />
              </div>
            </div>
            <div>
              <label className={labelClass} htmlFor="fw-comment">Comment</label>
              <input id="fw-comment" value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Optional operator note" className={inputClass} />
            </div>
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
              {submitting ? 'Saving…' : editingRule ? 'Update Rule' : 'Save Rule'}
            </button>
          </form>
        </section>

        <section className="xl:col-span-8 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 min-w-0">
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Configured Rules</h2>
            <span className="text-[11px] font-mono text-slate-500 dark:text-slate-400">appliedToHost: false</span>
          </div>
          {data.firewallRules.length === 0 ? (
            <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-6 py-12 text-center">
              <Shield className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
              <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No firewall rules defined</div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
                Add rules to build a validated Debian <span className="font-mono">nftables</span> configuration preview.
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[600px] text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] uppercase tracking-wide text-slate-500 dark:text-slate-400">
                    <th scope="col" className="py-2 pr-3">Rule</th>
                    <th scope="col" className="py-2 px-3">Dir</th>
                    <th scope="col" className="py-2 px-3">Match</th>
                    <th scope="col" className="py-2 px-3">Action</th>
                    <th scope="col" className="py-2 px-3">State</th>
                    <th scope="col" className="py-2 pl-3 text-right">Ops</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                  {data.firewallRules.map((r) => (
                    <tr key={r.id}>
                      <td className="py-2.5 pr-3">
                        <div className="font-semibold text-slate-900 dark:text-slate-100">{r.name}</div>
                        {r.comment && <div className="text-[11px] text-slate-500 dark:text-slate-400">{r.comment}</div>}
                      </td>
                      <td className="py-2.5 px-3 font-mono uppercase text-[11px]">{r.direction}</td>
                      <td className="py-2.5 px-3 font-mono text-[11px] text-slate-600 dark:text-slate-400">
                        <div>{r.protocol.toUpperCase()} / {r.port}</div>
                        <div>{r.sourceCidr} → {r.destCidr}</div>
                      </td>
                      <td className="py-2.5 px-3">
                        <span className={`px-2 py-0.5 rounded font-mono text-[10px] uppercase ${r.action === 'accept' ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300' : 'bg-rose-100 text-rose-800 dark:bg-rose-500/15 dark:text-rose-300'}`}>
                          {r.action}
                        </span>
                      </td>
                      <td className="py-2.5 px-3">
                        <button
                          type="button"
                          disabled={!canManage}
                          onClick={() => void handleToggleRule(r)}
                          className="text-[11px] font-mono underline text-blue-600 dark:text-blue-400 disabled:opacity-40 cursor-pointer"
                        >
                          {r.enabled ? 'enabled' : 'disabled'}
                        </button>
                      </td>
                      <td className="py-2.5 pl-3 text-right">
                        <div className="inline-flex items-center gap-1">
                          <button
                            type="button"
                            disabled={!canManage}
                            onClick={() => startEditRule(r)}
                            aria-label={`Edit ${r.name}`}
                            className="p-1.5 rounded border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
                          >
                            <Edit3 className="w-3.5 h-3.5" aria-hidden="true" />
                          </button>
                          <ConfirmButton
                            disabled={!canManage}
                            onConfirm={() => void handleDeleteRule(r)}
                            ariaLabel={`Delete ${r.name}`}
                            title={`Delete ${r.name}`}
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

      {previewOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-xs"
          role="dialog"
          aria-modal="true"
          aria-labelledby="nft-preview-title"
          onClick={() => setPreviewOpen(false)}
        >
          <div
            className="w-full max-w-2xl max-h-[90dvh] overflow-y-auto rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 shadow-xl space-y-3"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <div>
                <h2 id="nft-preview-title" className="text-sm font-semibold text-slate-900 dark:text-slate-100">/etc/nftables.conf Preview</h2>
                <p className="text-[11px] text-slate-500 dark:text-slate-400">Read-only generated output — not applied to host kernel.</p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  disabled={loadingPreview || !nftConfig}
                  onClick={() => void handleCopyConfig()}
                  className="inline-flex items-center gap-1 px-2.5 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
                >
                  {copied ? <Check className="w-3.5 h-3.5 text-emerald-500" aria-hidden="true" /> : <Copy className="w-3.5 h-3.5" aria-hidden="true" />}
                  {copied ? 'Copied' : 'Copy'}
                </button>
                <button type="button" onClick={() => setPreviewOpen(false)} className="text-xs text-slate-500 hover:text-slate-900 dark:hover:text-slate-100 cursor-pointer">
                  Close
                </button>
              </div>
            </div>
            <pre className="p-4 rounded-lg bg-slate-950 text-slate-100 text-[11px] font-mono overflow-x-auto max-h-96">
              {loadingPreview ? 'Generating nftables preview…' : nftConfig}
            </pre>
          </div>
        </div>
      )}
    </div>
  );
}
