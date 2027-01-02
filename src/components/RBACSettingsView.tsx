import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Calculator, Check, CheckCircle2, Download, KeyRound, Minus, ShieldCheck, UserPlus, XCircle } from 'lucide-react';
import type { AuditVerifyResult, ClusterOverview, RBACAction, Role } from '../types/sparkve';
import { hasPermission, ROLE_PERMISSIONS } from '../utils/sparkve';
import { StatusText } from './StatusText';
import { ConfirmButton } from './ConfirmButton';

const ROLES: Role[] = ['SuperAdmin', 'ClusterAdmin', 'VMOperator', 'Auditor'];
const ACTIONS: { id: RBACAction; label: string }[] = [
  { id: 'cluster:read', label: 'View host & cluster telemetry' },
  { id: 'cluster:manage', label: 'Toggle maintenance / HA' },
  { id: 'vm:create', label: 'Deploy new VMs' },
  { id: 'vm:operate', label: 'Start / stop / snapshot VMs' },
  { id: 'vm:migrate', label: 'Live migrate VMs' },
  { id: 'vm:delete', label: 'Delete VM instances' },
  { id: 'storage:manage', label: 'Manage storage definitions' },
  { id: 'network:manage', label: 'Manage bridges & IPAM' },
  { id: 'backup:manage', label: 'Manage backup schedules' },
  { id: 'rbac:manage', label: 'Administer users & API tokens' },
];

interface RBACViewProps {
  data: ClusterOverview;
  role: Role;
  currentUserId: string;
  apiFetch?: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onCreateUser: (payload: { name: string; email: string; role: Role; password: string }) => Promise<void>;
  onDeleteUser: (id: string) => Promise<void>;
  onCreateToken: (payload: { name: string; role: Role; expiresInDays: number }) => Promise<string>;
  onRevokeToken: (id: string) => Promise<void>;
  onVerifyAudit: () => Promise<AuditVerifyResult>;
  onExportSiem?: () => Promise<string>;
}

export function RBACView({
  data,
  role,
  currentUserId,
  apiFetch,
  onCreateUser,
  onDeleteUser,
  onCreateToken,
  onRevokeToken,
  onVerifyAudit,
  onExportSiem,
}: RBACViewProps) {
  const canAdmin = hasPermission(role, 'rbac:manage');
  const [verifyResult, setVerifyResult] = useState<AuditVerifyResult | null>(null);
  const [verifying, setVerifying] = useState(false);
  const [siemExporting, setSiemExporting] = useState(false);
  const [siemMessage, setSiemMessage] = useState('');
  const [siemError, setSiemError] = useState('');

  const [tenantId, setTenantId] = useState('tenant-default');
  const [qMaxVcpus, setQMaxVcpus] = useState(64);
  const [qMaxMem, setQMaxMem] = useState(256);
  const [qMaxStorage, setQMaxStorage] = useState(2000);
  const [qMaxVms, setQMaxVms] = useState(20);
  const [qCurVcpus, setQCurVcpus] = useState(8);
  const [qCurMem, setQCurMem] = useState(32);
  const [qCurStorage, setQCurStorage] = useState(200);
  const [qCurVms, setQCurVms] = useState(2);
  const [qReqVcpus, setQReqVcpus] = useState(4);
  const [qReqMem, setQReqMem] = useState(16);
  const [qReqStorage, setQReqStorage] = useState(100);
  const [qReqVms, setQReqVms] = useState(1);
  const [qRateCpu, setQRateCpu] = useState(0.05);
  const [qRateMem, setQRateMem] = useState(0.01);
  const [qRateStore, setQRateStore] = useState(0.1);
  const [qHours, setQHours] = useState(730);
  const [quotaResult, setQuotaResult] = useState<{
    allowed: boolean;
    projectedUsage: { vcpus: number; memoryGb: number; storageGb: number; vms: number };
    monthlyShowback: number;
  } | null>(null);
  const [quotaError, setQuotaError] = useState('');
  const [quotaLoading, setQuotaLoading] = useState(false);

  const [uName, setUName] = useState('');
  const [uEmail, setUEmail] = useState('');
  const [uRole, setURole] = useState<Role>('Auditor');
  const [uPass, setUPass] = useState('');
  const [userErr, setUserErr] = useState('');

  const [tName, setTName] = useState('');
  const [tRole, setTRole] = useState<Role>('Auditor');
  const [tDays, setTDays] = useState(30);
  const [issuedToken, setIssuedToken] = useState('');
  const [tokErr, setTokErr] = useState('');

  const handleVerify = async () => {
    setVerifying(true);
    try {
      const res = await onVerifyAudit();
      setVerifyResult(res);
    } finally {
      setVerifying(false);
    }
  };

  const handleSiemDownload = async () => {
    if (!onExportSiem) return;
    setSiemExporting(true);
    setSiemMessage('');
    setSiemError('');
    try {
      const text = await onExportSiem();
      const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `sparkve-audit-rfc5424-${new Date().toISOString().slice(0, 10)}.log`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      const lineCount = text.trim() === '' ? 0 : text.trim().split('\n').length;
      setSiemMessage(`Exported ${lineCount} RFC 5424 audit line(s).`);
    } catch (err) {
      setSiemError(err instanceof Error ? err.message : 'SIEM RFC 5424 export failed.');
    } finally {
      setSiemExporting(false);
    }
  };

  const handleQuotaCheck = async (e: FormEvent) => {
    e.preventDefault();
    if (!apiFetch) return;
    setQuotaError('');
    setQuotaResult(null);
    setQuotaLoading(true);
    try {
      const res = await apiFetch<{
        allowed: boolean;
        projectedUsage: { vcpus: number; memoryGb: number; storageGb: number; vms: number };
        monthlyShowback: number;
      }>('/api/tenants/quota/check', {
        method: 'POST',
        body: JSON.stringify({
          quota: {
            tenantId: tenantId.trim(),
            maxVcpus: Number(qMaxVcpus),
            maxMemoryGb: Number(qMaxMem),
            maxStorageGb: Number(qMaxStorage),
            maxVms: Number(qMaxVms),
          },
          current: {
            vcpus: Number(qCurVcpus),
            memoryGb: Number(qCurMem),
            storageGb: Number(qCurStorage),
            vms: Number(qCurVms),
          },
          request: {
            vcpus: Number(qReqVcpus),
            memoryGb: Number(qReqMem),
            storageGb: Number(qReqStorage),
            vms: Number(qReqVms),
          },
          rates: {
            perVcpuHour: Number(qRateCpu),
            perGbRamHour: Number(qRateMem),
            perGbStorageMonth: Number(qRateStore),
          },
          hours: Number(qHours),
        }),
      });
      setQuotaResult(res);
    } catch (err) {
      setQuotaError(err instanceof Error ? err.message : 'Tenant quota check failed.');
    } finally {
      setQuotaLoading(false);
    }
  };

  const handleUserSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setUserErr('');
    try {
      await onCreateUser({ name: uName.trim(), email: uEmail.trim(), role: uRole, password: uPass });
      setUName('');
      setUEmail('');
      setUPass('');
    } catch (err) {
      setUserErr(err instanceof Error ? err.message : 'Unable to create user.');
    }
  };

  const handleTokenSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setTokErr('');
    setIssuedToken('');
    try {
      const raw = await onCreateToken({ name: tName.trim(), role: tRole, expiresInDays: tDays });
      setIssuedToken(raw);
      setTName('');
    } catch (err) {
      setTokErr(err instanceof Error ? err.message : 'Unable to issue token.');
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-slate-900 dark:text-slate-100">RBAC, Tokens & Audit Chain</h1>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            Server-authenticated identity (<span className="font-mono">{role}</span>) · SHA-256 hash-chained audit trail
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {onExportSiem && (
            <button
              type="button"
              disabled={siemExporting}
              onClick={() => void handleSiemDownload()}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap disabled:opacity-45 cursor-pointer"
            >
              <Download className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
              {siemExporting ? 'Exporting…' : 'Export SIEM (RFC 5424)'}
            </button>
          )}
          <button
            type="button"
            disabled={verifying}
            onClick={handleVerify}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap cursor-pointer"
          >
            <ShieldCheck className="w-3.5 h-3.5 text-blue-600 dark:text-blue-400" aria-hidden="true" />
            {verifying ? 'Verifying…' : 'Verify Audit Chain'}
          </button>
        </div>
      </div>

      {siemError && (
        <div role="alert" className="px-4 py-2.5 rounded-md border border-rose-300 dark:border-rose-700 bg-rose-50 dark:bg-rose-950/30 text-xs text-rose-800 dark:text-rose-200">
          {siemError}
        </div>
      )}
      {siemMessage && (
        <div role="status" className="px-4 py-2.5 rounded-md border border-emerald-300 dark:border-emerald-700 bg-emerald-50 dark:bg-emerald-950/30 text-xs text-emerald-800 dark:text-emerald-200">
          {siemMessage}
        </div>
      )}

      {verifyResult && (
        <div
          role="status"
          className={`px-4 py-2.5 rounded-md border text-xs flex items-center gap-2 ${
            verifyResult.valid
              ? 'border-emerald-300 dark:border-emerald-700 bg-emerald-50 dark:bg-emerald-950/30 text-emerald-800 dark:text-emerald-200'
              : 'border-rose-300 dark:border-rose-700 bg-rose-50 dark:bg-rose-950/30 text-rose-800 dark:text-rose-200'
          }`}
        >
          {verifyResult.valid ? <CheckCircle2 className="w-4 h-4 shrink-0" /> : <XCircle className="w-4 h-4 shrink-0" />}
          <span>
            {verifyResult.valid
              ? `SHA-256 chain intact across ${verifyResult.entriesChecked} audit entries.`
              : `Chain verification failed: ${verifyResult.reason ?? 'integrity mismatch'}`}
          </span>
        </div>
      )}

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Permission Matrix</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[640px] text-sm">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                <th scope="col" className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Capability</th>
                {ROLES.map((r) => (
                  <th key={r} scope="col" className={`text-center font-medium px-4 py-2.5 font-mono whitespace-nowrap ${r === role ? 'text-blue-600 dark:text-blue-400' : ''}`}>
                    {r}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {ACTIONS.map((act) => (
                <tr key={act.id}>
                  <td className="px-5 py-2.5 text-xs">
                    <span className="font-medium text-slate-900 dark:text-slate-100">{act.label}</span>
                    <span className="ml-2 font-mono text-slate-500 dark:text-slate-400">{act.id}</span>
                  </td>
                  {ROLES.map((r) => {
                    const allowed = ROLE_PERMISSIONS[r].includes(act.id);
                    return (
                      <td key={r} className="px-4 py-2.5 text-center">
                        {allowed ? (
                          <Check className="w-4 h-4 mx-auto text-emerald-600 dark:text-emerald-400" aria-label="Allowed" />
                        ) : (
                          <Minus className="w-4 h-4 mx-auto text-slate-300 dark:text-slate-600" aria-label="Denied" />
                        )}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
          <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Local Accounts ({data.users.length})</h2>
          </div>
          {data.users.length === 0 ? (
            <div className="px-5 py-4 text-xs text-slate-500 dark:text-slate-400">
              Signed in via environment credential (<span className="font-mono">SPARKVE_ADMIN_PASSWORD</span>). No local accounts stored yet.
            </div>
          ) : (
            <ul className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {data.users.map((u) => (
                <li key={u.id} className="px-5 py-3 flex items-center justify-between gap-2 text-xs">
                  <div>
                    <div className="font-medium text-slate-900 dark:text-slate-100">
                      {u.name} · <span className="font-mono text-slate-500 dark:text-slate-400">{u.role}</span>
                    </div>
                    <div className="text-slate-500 dark:text-slate-400 mt-0.5">{u.email} · {u.realm}</div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <StatusText status={u.status} />
                    {canAdmin && u.id !== currentUserId && (
                      <ConfirmButton
                        onConfirm={() => onDeleteUser(u.id)}
                        ariaLabel={`Delete user ${u.email}`}
                        title="Delete user"
                        className="p-1 text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 rounded cursor-pointer"
                      />
                    )}
                  </div>
                </li>
              ))}
            </ul>
          )}
          {canAdmin && (
            <form onSubmit={handleUserSubmit} className="p-4 border-t border-slate-200 dark:border-slate-800 space-y-2.5 bg-slate-50/50 dark:bg-[#0E141C]">
              <div className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center gap-1.5">
                <UserPlus className="w-3.5 h-3.5" aria-hidden="true" /> Create Account
              </div>
              {userErr && <p className="text-xs text-rose-600 dark:text-rose-400">{userErr}</p>}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <input required aria-label="Full name" value={uName} onChange={(e) => setUName(e.target.value)} placeholder="Full name" className="px-2.5 py-1.5 text-xs rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                <input required aria-label="Email address" type="email" value={uEmail} onChange={(e) => setUEmail(e.target.value)} placeholder="operator@domain" className="px-2.5 py-1.5 text-xs rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                <input required aria-label="Account password" type="password" value={uPass} onChange={(e) => setUPass(e.target.value)} placeholder="Password (min 10 chars)" className="px-2.5 py-1.5 text-xs rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                <select aria-label="Account role" value={uRole} onChange={(e) => setURole(e.target.value as Role)} className="px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                  {ROLES.map((r) => <option key={r} value={r}>{r}</option>)}
                </select>
              </div>
              <button type="submit" className="px-3 py-1.5 text-xs font-medium rounded bg-blue-600 text-white hover:bg-blue-700">Add User</button>
            </form>
          )}
        </section>

        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
          <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Scoped API Tokens ({data.apiTokens.length})</h2>
          </div>
          {issuedToken && (
            <div className="m-4 p-3 rounded border border-emerald-300 dark:border-emerald-700 bg-emerald-50 dark:bg-emerald-950/30 text-xs">
              <div className="font-semibold text-emerald-800 dark:text-emerald-200 mb-1">Copy now — shown once (only SHA-256 hash is stored):</div>
              <code className="block break-all font-mono text-[11px] text-slate-900 dark:text-slate-100">{issuedToken}</code>
            </div>
          )}
          <ul className="divide-y divide-slate-200 dark:divide-slate-800/80 max-h-52 overflow-y-auto">
            {data.apiTokens.length === 0 ? (
              <li className="px-5 py-4 text-xs text-slate-500 dark:text-slate-400">No API tokens issued.</li>
            ) : (
              data.apiTokens.map((t) => (
                <li key={t.id} className="px-5 py-2.5 flex items-center justify-between gap-2 text-xs">
                  <div className="min-w-0">
                    <div className="font-medium text-slate-900 dark:text-slate-100">{t.name} · <span className="font-mono text-slate-500">{t.prefix}</span></div>
                    <div className="text-[11px] text-slate-500 font-mono">{t.role} · {t.revoked ? 'revoked' : `exp ${t.expiresAt?.slice(0, 10) ?? 'never'}`}</div>
                  </div>
                  {canAdmin && !t.revoked && (
                    <ConfirmButton
                      onConfirm={() => onRevokeToken(t.id)}
                      ariaLabel={`Revoke token ${t.name}`}
                      title="Revoke token"
                      confirmLabel="Revoke?"
                      className="p-1.5 text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 rounded cursor-pointer"
                    />
                  )}
                </li>
              ))
            )}
          </ul>
          {canAdmin && (
            <form onSubmit={handleTokenSubmit} className="p-4 border-t border-slate-200 dark:border-slate-800 space-y-2.5 bg-slate-50/50 dark:bg-[#0E141C]">
              <div className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center gap-1.5">
                <KeyRound className="w-3.5 h-3.5" aria-hidden="true" /> Issue Scoped Token
              </div>
              {tokErr && <p className="text-xs text-rose-600 dark:text-rose-400">{tokErr}</p>}
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                <input required value={tName} onChange={(e) => setTName(e.target.value)} placeholder="Token label" aria-label="Token label" className="px-2.5 py-1.5 text-xs rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                <select value={tRole} onChange={(e) => setTRole(e.target.value as Role)} aria-label="Token role" className="px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                  {ROLES.map((r) => <option key={r} value={r}>{r}</option>)}
                </select>
                <div className="flex items-center gap-1.5">
                  <input type="number" min={1} max={365} value={tDays} onChange={(e) => setTDays(Number(e.target.value))} aria-label="Token expiry in days" className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                  <span className="text-[11px] text-slate-500 whitespace-nowrap">days</span>
                </div>
              </div>
              <button type="submit" className="px-3 py-1.5 text-xs font-medium rounded bg-blue-600 text-white hover:bg-blue-700">Issue Token</button>
            </form>
          )}
        </section>
      </div>

      {apiFetch && (
        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-3">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
              <Calculator className="w-4 h-4 text-blue-600 dark:text-blue-400" aria-hidden="true" />
              Tenant Quota &amp; Showback Evaluator
            </h2>
            <p className="text-xs text-slate-600 dark:text-slate-400 mt-0.5">
              Validates proposed resource allocations against hard tenant ceilings and calculates monthly showback estimate.
            </p>
          </div>
          <form onSubmit={handleQuotaCheck} className="space-y-3">
            <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">
              <div className="col-span-2 sm:col-span-1">
                <label htmlFor="q-tenant" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Tenant ID</label>
                <input id="q-tenant" required value={tenantId} onChange={(e) => setTenantId(e.target.value)} className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-max-cpu" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Max vCPU</label>
                <input id="q-max-cpu" type="number" min={0} value={qMaxVcpus} onChange={(e) => setQMaxVcpus(Number(e.target.value))} className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-max-mem" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Max RAM GB</label>
                <input id="q-max-mem" type="number" min={0} value={qMaxMem} onChange={(e) => setQMaxMem(Number(e.target.value))} className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-max-store" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Max Disk GB</label>
                <input id="q-max-store" type="number" min={0} value={qMaxStorage} onChange={(e) => setQMaxStorage(Number(e.target.value))} className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-max-vms" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Max VMs</label>
                <input id="q-max-vms" type="number" min={0} value={qMaxVms} onChange={(e) => setQMaxVms(Number(e.target.value))} className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
            </div>
            <div className="grid grid-cols-2 sm:grid-cols-4 lg:grid-cols-8 gap-2">
              <div>
                <label htmlFor="q-cur-cpu" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Cur vCPU</label>
                <input id="q-cur-cpu" type="number" min={0} value={qCurVcpus} onChange={(e) => setQCurVcpus(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-cur-mem" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Cur RAM</label>
                <input id="q-cur-mem" type="number" min={0} value={qCurMem} onChange={(e) => setQCurMem(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-cur-store" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Cur Disk</label>
                <input id="q-cur-store" type="number" min={0} value={qCurStorage} onChange={(e) => setQCurStorage(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-cur-vms" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Cur VMs</label>
                <input id="q-cur-vms" type="number" min={0} value={qCurVms} onChange={(e) => setQCurVms(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-req-cpu" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Req vCPU</label>
                <input id="q-req-cpu" type="number" min={0} value={qReqVcpus} onChange={(e) => setQReqVcpus(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-req-mem" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Req RAM</label>
                <input id="q-req-mem" type="number" min={0} value={qReqMem} onChange={(e) => setQReqMem(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-req-store" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Req Disk</label>
                <input id="q-req-store" type="number" min={0} value={qReqStorage} onChange={(e) => setQReqStorage(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="q-req-vms" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Req VMs</label>
                <input id="q-req-vms" type="number" min={0} value={qReqVms} onChange={(e) => setQReqVms(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
            </div>
            <div className="flex flex-wrap items-end gap-2">
              <div className="w-28">
                <label htmlFor="q-rate-cpu" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">$/vCPU·hr</label>
                <input id="q-rate-cpu" type="number" step="0.001" min={0} value={qRateCpu} onChange={(e) => setQRateCpu(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div className="w-28">
                <label htmlFor="q-rate-mem" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">$/GB·hr</label>
                <input id="q-rate-mem" type="number" step="0.001" min={0} value={qRateMem} onChange={(e) => setQRateMem(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div className="w-28">
                <label htmlFor="q-rate-store" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">$/GB·mo</label>
                <input id="q-rate-store" type="number" step="0.01" min={0} value={qRateStore} onChange={(e) => setQRateStore(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div className="w-24">
                <label htmlFor="q-hours" className="block text-[10px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Hours</label>
                <input id="q-hours" type="number" min={1} max={744} value={qHours} onChange={(e) => setQHours(Number(e.target.value))} className="w-full px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <button
                type="submit"
                disabled={quotaLoading}
                className="px-3.5 py-1.5 text-xs font-semibold rounded bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
              >
                {quotaLoading ? 'Checking…' : 'Check Quota'}
              </button>
            </div>
          </form>
          {quotaError && (
            <p role="alert" className="text-xs font-mono text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
              {quotaError}
            </p>
          )}
          {quotaResult && (
            <p role="status" className="text-xs font-mono text-emerald-800 dark:text-emerald-200 bg-emerald-50 dark:bg-emerald-950/30 border border-emerald-200 dark:border-emerald-800 rounded px-3 py-2">
              ALLOWED · Projected: {quotaResult.projectedUsage.vcpus} vCPU, {quotaResult.projectedUsage.memoryGb} GB RAM, {quotaResult.projectedUsage.storageGb} GB disk, {quotaResult.projectedUsage.vms} VMs · Monthly showback estimate: ${quotaResult.monthlyShowback.toFixed(2)}
            </p>
          )}
        </section>
      )}

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Tamper-Evident Audit Stream</h2>
        </div>
        <ul className="divide-y divide-slate-200 dark:divide-slate-800/80 max-h-80 overflow-y-auto">
          {data.auditLog.length === 0 ? (
            <li className="px-5 py-4 text-xs text-slate-500 dark:text-slate-400">No audit events recorded.</li>
          ) : (
            data.auditLog.map((e) => (
              <li key={e.id} className="px-5 py-3 text-xs flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="font-mono text-slate-900 dark:text-slate-100">{e.action} · {e.resource}</div>
                  <div className="text-slate-500 dark:text-slate-400 mt-0.5">{e.actor} ({e.role}) — {e.detail}</div>
                  <div className="text-[10px] font-mono text-slate-400 mt-0.5">hash {e.hash.slice(0, 16)}… ← {e.prevHash.slice(0, 12)}…</div>
                </div>
                <StatusText status={e.outcome} />
              </li>
            ))
          )}
        </ul>
      </section>
    </div>
  );
}

interface HardwareInventory {
  numaNodes?: number;
  iommuGroups?: number;
  hugepagesTotal?: number;
  tpmPresent?: boolean;
  pciDevices?: { bdf: string; vendor: string; device: string; driver?: string }[];
}

interface MfaStatus {
  actor: string;
  pending: boolean;
  enabled: boolean;
  recoveryCodesRemaining: number;
}

interface DbEntitiesResponse {
  counts: Record<string, number>;
  pgDropped?: number;
  pgErrors?: number;
  checkedAt?: string;
}

export function SettingsView({ data, apiFetch }: { data: ClusterOverview; apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T> }) {
  const host = data.host;
  const [hw, setHw] = useState<HardwareInventory | null>(null);
  const [hwError, setHwError] = useState('');
  const [mfaStatus, setMfaStatus] = useState<MfaStatus | null>(null);
  const [mfaStatusError, setMfaStatusError] = useState('');
  const [totpInfo, setTotpInfo] = useState<{ secret: string; uri: string } | null>(null);
  const [totpCode, setTotpCode] = useState('');
  const [currentMfaCode, setCurrentMfaCode] = useState('');
  const [disableMfaCode, setDisableMfaCode] = useState('');
  const [mfaBusy, setMfaBusy] = useState(false);
  const [mfaMsg, setMfaMsg] = useState('');
  const [mfaIsError, setMfaIsError] = useState(false);
  const mountedRef = useRef(true);
  const [dbMeta, setDbMeta] = useState<DbEntitiesResponse | null>(null);
  const [dbError, setDbError] = useState('');
  const [oidcIssuer, setOidcIssuer] = useState('');
  const [oidcOut, setOidcOut] = useState('');

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    let active = true;
    apiFetch<HardwareInventory>('/api/host/hardware')
      .then((res) => {
        if (active) {
          setHwError('');
          setHw(res);
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setHw(null);
          setHwError(err instanceof Error ? err.message : 'Unable to probe sysfs hardware inventory.');
        }
      });
    apiFetch<DbEntitiesResponse>('/api/system/db-entities')
      .then((res) => {
        if (active) {
          setDbError('');
          setDbMeta(res);
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setDbMeta(null);
          setDbError(err instanceof Error ? err.message : 'Unable to read PostgreSQL entity counts.');
        }
      });
    apiFetch<MfaStatus>('/api/auth/mfa/status')
      .then((res) => {
        if (active) {
          setMfaStatusError('');
          setMfaStatus(res);
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setMfaStatus(null);
          setMfaStatusError(err instanceof Error ? err.message : 'Unable to query MFA enrollment status.');
        }
      });
    return () => {
      active = false;
    };
  }, [apiFetch]);

  const refreshMfaStatus = () => {
    apiFetch<MfaStatus>('/api/auth/mfa/status')
      .then((status) => {
        if (!mountedRef.current) return;
        setMfaStatusError('');
        setMfaStatus(status);
      })
      .catch((err: unknown) => {
        if (!mountedRef.current) return;
        setMfaIsError(true);
        setMfaMsg(err instanceof Error ? err.message : 'Unable to refresh MFA status.');
      });
  };

  const handleTotpSetup = async () => {
    setMfaMsg('');
    setMfaIsError(false);
    const trimmedCurrent = currentMfaCode.trim();
    if (mfaStatus?.enabled && !trimmedCurrent) {
      setMfaIsError(true);
      setMfaMsg('Enter your current TOTP or recovery code to replace active MFA.');
      return;
    }
    setMfaBusy(true);
    try {
      const payload = mfaStatus?.enabled ? { currentCode: trimmedCurrent } : {};
      const res = await apiFetch<{ secret: string; uri: string }>('/api/auth/mfa/totp/enroll', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      if (!mountedRef.current) return;
      setTotpInfo(res);
      setCurrentMfaCode('');
      refreshMfaStatus();
    } catch (err) {
      if (!mountedRef.current) return;
      setTotpInfo(null);
      setMfaIsError(true);
      setMfaMsg(err instanceof Error ? err.message : 'TOTP enrollment failed.');
    } finally {
      if (mountedRef.current) setMfaBusy(false);
    }
  };

  const handleTotpConfirm = async () => {
    setMfaMsg('');
    setMfaIsError(false);
    setMfaBusy(true);
    try {
      const res = await apiFetch<{ enabled: boolean; recoveryCodes: string[] }>('/api/auth/mfa/totp/confirm', {
        method: 'POST',
        body: JSON.stringify({ code: totpCode.trim() }),
      });
      if (!mountedRef.current) return;
      if (res.enabled) {
        setTotpInfo(null);
        setTotpCode('');
        setMfaMsg(`MFA enabled. Save recovery codes: ${res.recoveryCodes.join(', ')}`);
        refreshMfaStatus();
      }
    } catch (err) {
      if (!mountedRef.current) return;
      setMfaIsError(true);
      setMfaMsg(err instanceof Error ? err.message : 'Verification failed.');
    } finally {
      if (mountedRef.current) setMfaBusy(false);
    }
  };

  const handleTotpDisable = async (e: FormEvent) => {
    e.preventDefault();
    setMfaMsg('');
    setMfaIsError(false);
    const trimmed = disableMfaCode.trim();
    if (!trimmed) {
      setMfaIsError(true);
      setMfaMsg('Enter your current TOTP or recovery code to disable MFA.');
      return;
    }
    setMfaBusy(true);
    try {
      const res = await apiFetch<{ enabled: boolean }>('/api/auth/mfa/totp/disable', {
        method: 'POST',
        body: JSON.stringify({ code: trimmed }),
      });
      if (!mountedRef.current) return;
      if (!res.enabled) {
        setTotpInfo(null);
        setTotpCode('');
        setCurrentMfaCode('');
        setDisableMfaCode('');
        setMfaMsg('TOTP MFA disabled.');
        refreshMfaStatus();
      }
    } catch (err) {
      if (!mountedRef.current) return;
      setMfaIsError(true);
      setMfaMsg(err instanceof Error ? err.message : 'Unable to disable MFA.');
    } finally {
      if (mountedRef.current) setMfaBusy(false);
    }
  };

  const handleOidcTest = async () => {
    setOidcOut('');
    try {
      const res = await apiFetch<{ issuer: string; pkce: { method: string; challenge: string } }>('/api/auth/oidc/pkce', {
        method: 'POST',
        body: JSON.stringify({ issuerUrl: oidcIssuer.trim() }),
      });
      setOidcOut(`OK (${res.pkce.method}) · ${res.issuer} · challenge=${res.pkce.challenge.slice(0, 14)}…`);
    } catch (err) {
      setOidcOut(err instanceof Error ? err.message : 'OIDC check failed');
    }
  };
  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-xl font-semibold text-slate-900 dark:text-slate-100">System Discovery &amp; Go Daemon Spec</h1>
        <p className="text-xs text-slate-600 dark:text-slate-400 mt-0.5">
          Live Linux host introspection paired with backend-go/ (Go 1.27.5) and PostgreSQL 17.12+ (19 target) migration schema
        </p>
      </div>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg divide-y divide-slate-200 dark:divide-slate-800">
        {[
          { label: 'Hostname / Arch', value: `${host.hostname} (${host.arch})` },
          { label: 'Detected OS', value: `${host.osName} (id=${host.osId}, version=${host.osVersion})` },
          { label: 'Running Kernel', value: host.kernel },
          { label: 'CPU Model / Cores', value: `${host.cpuModel} · ${host.cpuCores} cores · virt=${host.virtExtension}` },
          { label: 'Hypervisor Execution', value: data.hypervisorAvailable ? 'Available' : 'Unavailable (returns HTTP 503 — no simulation)' },
          { label: 'Go Control Plane Spec', value: 'backend-go/ (sparkved, HypervisorDriver, agent/discovery.go, Go 1.27.5 upstream)' },
          { label: 'Production DB Schema', value: 'backend-go/migrations/0001-0004 (incl. *.down.sql, PostgreSQL 17.12+ (19 target))' },
          { label: 'Authentication Model', value: 'PBKDF2-HMAC-SHA256 600k (sparkved Go) / scrypt (dev TS) + CSPRNG Bearer tokens (in-memory)' },
        ].map((row) => (
          <div key={row.label} className="px-5 py-3.5 grid grid-cols-1 sm:grid-cols-3 gap-2 text-xs">
            <div className="font-medium text-slate-600 dark:text-slate-400">{row.label}</div>
            <div className="sm:col-span-2 font-mono text-slate-900 dark:text-slate-100">{row.value}</div>
          </div>
        ))}
      </section>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Detected Network Interfaces ({host.interfaces.length})</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[600px] text-xs">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                <th scope="col" className="text-left font-medium px-5 py-2">Interface</th>
                <th scope="col" className="text-left font-medium px-4 py-2">Addresses</th>
                <th scope="col" className="text-left font-medium px-4 py-2">MAC</th>
                <th scope="col" className="text-right font-medium px-5 py-2">RX / TX Bytes</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {host.interfaces.map((iface) => (
                <tr key={iface.name}>
                  <td className="px-5 py-2 font-mono font-medium text-slate-900 dark:text-slate-100">{iface.name}</td>
                  <td className="px-4 py-2 font-mono text-slate-600 dark:text-slate-400">{iface.addresses.join(', ')}</td>
                  <td className="px-4 py-2 font-mono text-slate-600 dark:text-slate-400">{iface.mac}</td>
                  <td className="px-5 py-2 text-right font-mono tabular-nums text-slate-600 dark:text-slate-400">
                    {iface.rxBytes.toLocaleString()} / {iface.txBytes.toLocaleString()}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-3">
        <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Extended Sysfs Hardware Inventory</h2>
        {hwError ? (
          <p role="alert" className="text-xs text-amber-800 dark:text-amber-200 bg-amber-50 dark:bg-amber-950/30 border border-amber-200 dark:border-amber-800 rounded px-3 py-2">
            {hwError}
          </p>
        ) : hw ? (
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs font-mono">
            <div className="p-3 rounded bg-slate-50 dark:bg-[#0B1016]">NUMA nodes: <strong>{hw.numaNodes ?? 0}</strong></div>
            <div className="p-3 rounded bg-slate-50 dark:bg-[#0B1016]">IOMMU groups: <strong>{hw.iommuGroups ?? 0}</strong></div>
            <div className="p-3 rounded bg-slate-50 dark:bg-[#0B1016]">Hugepages: <strong>{hw.hugepagesTotal ?? 0}</strong></div>
            <div className="p-3 rounded bg-slate-50 dark:bg-[#0B1016]">TPM: <strong>{hw.tpmPresent ? 'Present' : 'Absent'}</strong></div>
          </div>
        ) : (
          <p className="text-xs text-slate-600 dark:text-slate-400">Loading sysfs inventory…</p>
        )}
      </section>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">RFC 6238 TOTP Generator</h2>
              {mfaStatus && (
                <span className={`font-mono text-[10px] px-2 py-0.5 rounded ${
                  mfaStatus.enabled
                    ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300'
                    : mfaStatus.pending
                      ? 'bg-amber-100 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300'
                      : 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300'
                }`}>
                  {mfaStatus.enabled
                    ? `ENABLED (${mfaStatus.recoveryCodesRemaining} recovery)`
                    : mfaStatus.pending
                      ? 'PENDING'
                      : 'DISABLED'}
                </span>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {mfaStatus?.enabled && (
                <>
                  <label htmlFor="mfa-current-code" className="text-[11px] font-medium text-slate-700 dark:text-slate-300">
                    Current code:
                  </label>
                  <input
                    id="mfa-current-code"
                    type="text"
                    inputMode="text"
                    autoComplete="one-time-code"
                    maxLength={32}
                    disabled={mfaBusy}
                    value={currentMfaCode}
                    onChange={(e) => setCurrentMfaCode(e.target.value)}
                    placeholder="TOTP or recovery"
                    className="w-32 px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 disabled:opacity-45"
                  />
                </>
              )}
              <button
                type="button"
                disabled={mfaBusy || (mfaStatus === null && Boolean(mfaStatusError))}
                onClick={() => void handleTotpSetup()}
                className="px-2.5 py-1 text-xs rounded border border-blue-600 text-blue-600 dark:text-blue-400 hover:bg-blue-50 dark:hover:bg-blue-500/10 disabled:opacity-45 cursor-pointer whitespace-nowrap"
              >
                {mfaStatus?.enabled ? 'Re-enroll Secret' : 'Generate Secret'}
              </button>
            </div>
          </div>
          {mfaStatusError && (
            <p role="alert" className="text-[11px] text-amber-800 dark:text-amber-300">MFA status: {mfaStatusError}</p>
          )}
          {totpInfo ? (
            <div className="text-[11px] font-mono break-all p-3 rounded bg-slate-50 dark:bg-[#0B1016] text-slate-700 dark:text-slate-300 space-y-2">
              <div>Pending Secret: {totpInfo.secret}</div>
              <div>{totpInfo.uri}</div>
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  void handleTotpConfirm();
                }}
                className="flex flex-wrap gap-2 pt-1"
              >
                <input
                  type="text"
                  inputMode="numeric"
                  maxLength={6}
                  disabled={mfaBusy}
                  aria-label="TOTP 6-digit verification code"
                  value={totpCode}
                  onChange={(e) => setTotpCode(e.target.value)}
                  placeholder="6-digit code"
                  className="w-32 px-2 py-1 text-xs rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] disabled:opacity-45"
                />
                <button
                  type="submit"
                  disabled={mfaBusy}
                  className="px-2.5 py-1 text-xs rounded bg-emerald-600 hover:bg-emerald-700 text-white disabled:opacity-45 cursor-pointer"
                >
                  Confirm
                </button>
              </form>
            </div>
          ) : (
            <p className="text-xs text-slate-600 dark:text-slate-400">Enrolls a replay-protected RFC 6238 TOTP secret with 6 SHA-256 recovery codes.</p>
          )}
          {mfaStatus?.enabled && (
            <form onSubmit={(e) => void handleTotpDisable(e)} className="pt-2 border-t border-slate-200 dark:border-slate-800 flex flex-wrap items-center gap-2">
              <label htmlFor="mfa-disable-code" className="text-[11px] font-medium text-slate-700 dark:text-slate-300">
                Disable active MFA:
              </label>
              <input
                id="mfa-disable-code"
                type="text"
                inputMode="text"
                autoComplete="one-time-code"
                maxLength={32}
                disabled={mfaBusy}
                value={disableMfaCode}
                onChange={(e) => setDisableMfaCode(e.target.value)}
                placeholder="TOTP or recovery code"
                className="w-40 px-2 py-1 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 disabled:opacity-45"
              />
              <button
                type="submit"
                disabled={mfaBusy}
                className="px-2.5 py-1 text-xs font-medium rounded bg-rose-600 hover:bg-rose-700 text-white disabled:opacity-45 cursor-pointer whitespace-nowrap"
              >
                Disable MFA
              </button>
            </form>
          )}
          {mfaMsg && (
            <p role={mfaIsError ? 'alert' : 'status'} className={`text-[11px] font-mono break-all ${mfaIsError ? 'text-rose-700 dark:text-rose-300' : 'text-emerald-700 dark:text-emerald-300'}`}>
              {mfaMsg}
            </p>
          )}
        </section>

        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-3">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">OIDC Issuer &amp; PKCE S256 Validator</h2>
          <div className="flex gap-2">
            <input
              type="url"
              aria-label="OIDC issuer URL"
              value={oidcIssuer}
              onChange={(e) => setOidcIssuer(e.target.value)}
              placeholder="https://idp.example.com/realms/sparkve"
              className="flex-1 min-w-0 px-3 py-1.5 text-xs rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
            />
            <button
              type="button"
              onClick={() => void handleOidcTest()}
              className="px-3 py-1.5 text-xs rounded bg-blue-600 hover:bg-blue-700 text-white whitespace-nowrap cursor-pointer"
            >
              Validate
            </button>
          </div>
          {oidcOut && <p className="text-[11px] font-mono text-slate-600 dark:text-slate-300 break-all">{oidcOut}</p>}
        </section>
      </div>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">PostgreSQL Durable Entity Counts</h2>
          {dbMeta && (typeof dbMeta.pgDropped === 'number' || typeof dbMeta.pgErrors === 'number') && (
            <span className={`font-mono text-[11px] px-2 py-0.5 rounded ${
              (dbMeta.pgDropped ?? 0) > 0 || (dbMeta.pgErrors ?? 0) > 0
                ? 'bg-rose-100 text-rose-800 dark:bg-rose-500/15 dark:text-rose-300'
                : 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300'
            }`}>
              {typeof dbMeta.pgDropped === 'number' ? `pgDropped=${dbMeta.pgDropped}` : ''}
              {typeof dbMeta.pgDropped === 'number' && typeof dbMeta.pgErrors === 'number' ? ' · ' : ''}
              {typeof dbMeta.pgErrors === 'number' ? `pgErrors=${dbMeta.pgErrors}` : ''}
            </span>
          )}
        </div>
        {dbError ? (
          <p role="alert" className="text-xs text-amber-800 dark:text-amber-200 bg-amber-50 dark:bg-amber-950/30 border border-amber-200 dark:border-amber-800 rounded px-3 py-2">
            {dbError}
          </p>
        ) : dbMeta ? (
          <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-2 text-xs font-mono">
            {Object.entries(dbMeta.counts).map(([table, count]) => (
              <div key={table} className="rounded border border-slate-200 dark:border-slate-800 px-3 py-2 flex items-center justify-between gap-2">
                <span className="text-slate-600 dark:text-slate-400 truncate">{table}</span>
                <span className="font-semibold text-slate-900 dark:text-slate-100">{count}</span>
              </div>
            ))}
          </div>
        ) : (
          <p className="text-xs text-slate-600 dark:text-slate-400">Querying PostgreSQL entity counts…</p>
        )}
      </section>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-3">
        <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Compiling the Go Daemon on Debian 13</h2>
        <pre className="p-4 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto leading-relaxed">
{`cd backend-go
go test -race ./...
go build -trimpath -ldflags="-s -w" -o /usr/local/bin/sparkved ./cmd/sparkved
SPARKVE_LISTEN_ADDR=:8080 SPARKVE_BOOTSTRAP_TOKEN="<secret>" /usr/local/bin/sparkved`}
        </pre>
      </section>
    </div>
  );
}
