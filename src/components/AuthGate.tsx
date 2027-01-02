import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { APP_VERSION_LABEL } from '../utils/version';
import { Eye, EyeOff, Lock, ShieldCheck } from 'lucide-react';
import type { AuthStatus, AuthUser } from '../types/sparkve';

interface AuthGateProps {
  status: AuthStatus;
  onAuthenticated: (token: string, user: AuthUser) => void;
}

interface CaptchaChallenge {
  captchaId: string;
  svg: string;
  length: number;
  expiresAt: string;
}

const CAPABILITIES = [
  {
    title: 'Docker Orchestrator',
    desc: 'Swarm & standalone container fleet planning with resource templates.',
    faIcon: 'fa-solid fa-cube',
    iconTone: 'from-cyan-500/20 to-sky-500/20 text-cyan-700 dark:text-cyan-300 ring-cyan-500/25',
    borderTone: 'hover:border-cyan-400/60',
  },
  {
    title: 'Kubernetes Engine',
    desc: 'Control-plane and worker node profiles with kubeconfig workflow.',
    faIcon: 'fa-solid fa-microchip',
    iconTone: 'from-violet-500/20 to-indigo-500/20 text-violet-700 dark:text-violet-300 ring-violet-500/25',
    borderTone: 'hover:border-violet-400/60',
  },
  {
    title: 'Ceph Distributed Storage',
    desc: 'OSD, monitor, and RBD pool telemetry & bootstrap configuration.',
    faIcon: 'fa-solid fa-database',
    iconTone: 'from-emerald-500/20 to-teal-500/20 text-emerald-700 dark:text-emerald-300 ring-emerald-500/25',
    borderTone: 'hover:border-emerald-400/60',
  },
  {
    title: 'KVM & Live Migration',
    desc: 'QEMU/KVM q35 virtualization, VMware v2v, and Proxmox VMA import.',
    faIcon: 'fa-solid fa-server',
    iconTone: 'from-indigo-500/20 to-blue-500/20 text-indigo-700 dark:text-indigo-300 ring-indigo-500/25',
    borderTone: 'hover:border-indigo-400/60',
  },
];

function parseCaptchaPayload(raw: unknown): CaptchaChallenge | null {
  if (typeof raw !== 'object' || raw === null) return null;
  const obj = raw as Record<string, unknown>;
  const captchaId = typeof obj.captchaId === 'string' ? obj.captchaId : '';
  const svg = typeof obj.svg === 'string' ? obj.svg : '';
  const length = typeof obj.length === 'number' && Number.isFinite(obj.length) ? obj.length : 6;
  const expiresAt = typeof obj.expiresAt === 'string' ? obj.expiresAt : '';
  if (!captchaId || !svg) return null;
  return { captchaId, svg, length, expiresAt };
}

function formatLockCountdown(totalSeconds: number): string {
  const clamped = Math.max(0, Math.floor(totalSeconds));
  const mins = Math.floor(clamped / 60);
  const secs = clamped % 60;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

export function AuthGate({ status, onAuthenticated }: AuthGateProps) {
  const isSetup = status.needsSetup;
  const [name, setName] = useState('');
  const [email, setEmail] = useState(status.envPasswordConfigured ? 'admin@sparkve.local' : '');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  const [captcha, setCaptcha] = useState<CaptchaChallenge | null>(null);
  const [captchaAnswer, setCaptchaAnswer] = useState('');
  const [captchaLoading, setCaptchaLoading] = useState(false);
  const [captchaError, setCaptchaError] = useState('');
  const [lockoutUntilMs, setLockoutUntilMs] = useState<number | null>(null);
  const [lockoutRemainingSec, setLockoutRemainingSec] = useState(0);

  const loadCaptcha = useCallback(async (signal?: AbortSignal) => {
    setCaptchaLoading(true);
    setCaptchaError('');
    setCaptchaAnswer('');
    try {
      const res = await fetch('/api/auth/captcha', {
        method: 'GET',
        cache: 'no-store',
        signal,
      });
      const body: unknown = await res.json().catch(() => null);
      if (!res.ok) {
        const errObj =
          typeof body === 'object' && body !== null ? (body as Record<string, unknown>) : null;
        const msg =
          (errObj && typeof errObj.error === 'string' && errObj.error) ||
          (errObj && typeof errObj.detail === 'string' && errObj.detail) ||
          (errObj && typeof errObj.title === 'string' && errObj.title) ||
          `Unable to load CAPTCHA (${res.status})`;
        throw new Error(msg);
      }
      const parsed = parseCaptchaPayload(body);
      if (!parsed) {
        throw new Error('Server returned an invalid CAPTCHA challenge.');
      }
      setCaptcha(parsed);
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return;
      setCaptcha(null);
      setCaptchaError(err instanceof Error ? err.message : 'Unable to load verification code.');
    } finally {
      if (!signal?.aborted) {
        setCaptchaLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    if (isSetup) return;
    const controller = new AbortController();
    void loadCaptcha(controller.signal);
    return () => controller.abort();
  }, [isSetup, loadCaptcha]);

  useEffect(() => {
    if (lockoutUntilMs === null) {
      setLockoutRemainingSec(0);
      return;
    }
    const tick = () => {
      const rem = Math.max(0, Math.ceil((lockoutUntilMs - Date.now()) / 1000));
      setLockoutRemainingSec(rem);
      if (rem <= 0) {
        setLockoutUntilMs(null);
      }
    };
    tick();
    const timer = window.setInterval(tick, 1000);
    return () => window.clearInterval(timer);
  }, [lockoutUntilMs]);

  const isLockedOut = !isSetup && lockoutRemainingSec > 0;
  const expectedLength = captcha?.length ?? 6;
  const captchaDataUri = captcha
    ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(captcha.svg)}`
    : '';

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    if (isLockedOut) {
      setError(`Locked: ${formatLockCountdown(lockoutRemainingSec)} remaining after 10 invalid attempts.`);
      return;
    }
    if (isSetup) {
      if (name.trim().length < 2) {
        setError('Enter your display name.');
        return;
      }
      if (password.length < 10) {
        setError('Password must be at least 10 characters long.');
        return;
      }
      if (password !== confirmPassword) {
        setError('Passwords do not match.');
        return;
      }
    } else {
      if (!email.trim() || !password) {
        setError('Email/username and password are required.');
        return;
      }
      if (!captcha) {
        setError(`Refresh and load the ${expectedLength}-character verification code first.`);
        return;
      }
      if (captchaAnswer.trim().length !== expectedLength) {
        setError(`Enter the full ${expectedLength}-char case-sensitive code (A-Z, a-z, 0-9).`);
        return;
      }
    }

    setSubmitting(true);
    try {
      const endpoint = isSetup ? '/api/auth/setup' : '/api/auth/login';
      const payload = isSetup
        ? { name: name.trim(), email: email.trim(), password }
        : {
            email: email.trim(),
            password,
            captchaId: captcha?.captchaId ?? '',
            captchaAnswer: captchaAnswer.trim(),
          };
      const res = await fetch(endpoint, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      const body = (await res.json().catch(() => ({}))) as {
        error?: unknown;
        detail?: unknown;
        title?: unknown;
        code?: unknown;
        retryAfterSeconds?: unknown;
        retryAfterSec?: unknown;
        attemptsRemaining?: unknown;
        token?: unknown;
        user?: unknown;
      };
      if (!res.ok) {
        if (!isSetup && res.status === 429) {
          const headerRetry = Number.parseInt(res.headers.get('Retry-After') ?? '', 10);
          const rawRetry =
            typeof body.retryAfterSeconds === 'number' && Number.isFinite(body.retryAfterSeconds)
              ? body.retryAfterSeconds
              : body.retryAfterSec;
          const bodyRetry =
            typeof rawRetry === 'number' && Number.isFinite(rawRetry)
              ? Math.ceil(rawRetry)
              : NaN;
          const retrySec = Number.isFinite(bodyRetry) && bodyRetry > 0
            ? bodyRetry
            : Number.isFinite(headerRetry) && headerRetry > 0
              ? headerRetry
              : body.code === 'CAPTCHA_LOCKED'
                ? 900
                : 60;
          setLockoutUntilMs(Date.now() + retrySec * 1000);
          setLockoutRemainingSec(retrySec);
        }
        const baseMsg =
          (typeof body.error === 'string' && body.error) ||
          (typeof body.detail === 'string' && body.detail) ||
          (typeof body.title === 'string' && body.title) ||
          `Authentication failed (${res.status})`;
        const errMsg =
          res.status === 400 &&
          typeof body.attemptsRemaining === 'number' &&
          Number.isFinite(body.attemptsRemaining) &&
          body.attemptsRemaining >= 0
            ? `${baseMsg} (${body.attemptsRemaining} attempt${body.attemptsRemaining === 1 ? '' : 's'} remaining before 15m lock.)`
            : baseMsg;
        throw new Error(errMsg);
      }
      if (typeof body.token !== 'string' || typeof body.user !== 'object' || body.user === null) {
        throw new Error('Authentication response is missing session details.');
      }
      setLockoutUntilMs(null);
      setLockoutRemainingSec(0);
      onAuthenticated(body.token, body.user as AuthUser);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to authenticate.');
      if (!isSetup) {
        setCaptchaAnswer('');
        void loadCaptcha();
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-dvh sparkve-mesh-bg bg-slate-50 dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 flex items-center justify-center px-3 sm:px-6 py-8 overflow-x-hidden">
      <div className="w-full max-w-5xl grid grid-cols-1 lg:grid-cols-12 gap-6 lg:gap-12 items-center min-w-0">
        {/* Left Capability Showcase */}
        <div className="lg:col-span-7 space-y-6 min-w-0">
          <div className="flex flex-wrap items-center gap-3">
            <span
              className="w-10 h-10 rounded-xl bg-gradient-to-br from-indigo-600 via-blue-600 to-cyan-500 flex items-center justify-center text-white shadow-md shrink-0"
              aria-hidden="true"
            >
              <i className="fa-solid fa-bolt text-lg" />
            </span>
            <div className="min-w-0">
              <div className="font-display font-bold text-2xl tracking-tight bg-gradient-to-r from-indigo-700 via-blue-700 to-cyan-600 dark:from-white dark:via-sky-200 dark:to-cyan-300 bg-clip-text text-transparent break-words">
                SparkVE-HyperVisor
              </div>
              <span className="inline-block mt-0.5 px-2 py-0.5 rounded-full text-[10px] font-mono font-bold bg-gradient-to-r from-indigo-600 to-cyan-600 text-white">
                {APP_VERSION_LABEL} · Debian 13/14
              </span>
            </div>
          </div>

          <div className="space-y-3">
            <h1 className="text-2xl sm:text-4xl font-bold tracking-tight leading-tight text-slate-900 dark:text-white break-words">
              Enterprise Virtualization Control Plane
            </h1>
            <p className="text-sm sm:text-base text-slate-600 dark:text-slate-400 max-w-xl leading-relaxed break-words">
              Unified hypervisor operations built for Debian 13/14 hosts with QEMU/KVM, Ceph-RBD, container orchestrators, firewall policy modeling, and VMware/Proxmox migration workflows.
            </p>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            {CAPABILITIES.map((cap) => (
              <div
                key={cap.title}
                className={`rounded-xl border border-slate-200 dark:border-slate-800 bg-white/90 dark:bg-[#121922]/90 p-4 flex items-start gap-3 transition-colors min-w-0 shadow-xs ${cap.borderTone}`}
              >
                <div
                  className={`w-9 h-9 rounded-xl bg-gradient-to-br ring-1 flex items-center justify-center shrink-0 ${cap.iconTone}`}
                  aria-hidden="true"
                >
                  <i className={`${cap.faIcon} text-sm`} />
                </div>
                <div className="min-w-0">
                  <div className="text-sm font-semibold text-slate-900 dark:text-slate-100 break-words">{cap.title}</div>
                  <p className="text-xs text-slate-600 dark:text-slate-400 mt-1 leading-relaxed break-words">{cap.desc}</p>
                </div>
              </div>
            ))}
          </div>

          <div className="flex flex-wrap items-center gap-2 text-[11px] font-mono">
            {[
              { label: 'Debian 13/14', cls: 'bg-indigo-500/10 text-indigo-700 dark:text-indigo-300 border-indigo-500/20' },
              { label: 'QEMU/KVM', cls: 'bg-blue-500/10 text-blue-700 dark:text-blue-300 border-blue-500/20' },
              { label: 'Ceph RBD', cls: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20' },
              { label: 'Docker & Podman', cls: 'bg-cyan-500/10 text-cyan-700 dark:text-cyan-300 border-cyan-500/20' },
              { label: 'Kubernetes', cls: 'bg-violet-500/10 text-violet-700 dark:text-violet-300 border-violet-500/20' },
              { label: 'nftables', cls: 'bg-amber-500/10 text-amber-800 dark:text-amber-300 border-amber-500/25' },
            ].map((chip) => (
              <span key={chip.label} className={`px-2 py-0.5 rounded-full border ${chip.cls}`}>
                {chip.label}
              </span>
            ))}
          </div>
        </div>

        {/* Right Authentication Card */}
        <div className="lg:col-span-5 min-w-0">
          <div className="relative overflow-hidden w-full max-w-md mx-auto rounded-2xl border border-indigo-200/80 dark:border-indigo-500/30 bg-white/95 dark:bg-[#121922]/95 shadow-xl sparkve-glow-blue">
            <div aria-hidden="true" className="h-[3px] w-full sparkve-accent-stripe" />

            <div className="px-4 sm:px-6 pt-5 pb-4 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between gap-3 min-w-0">
              <div className="flex items-center gap-3 min-w-0">
                <div className="w-10 h-10 rounded-xl bg-gradient-to-br from-indigo-600 via-blue-600 to-cyan-500 flex items-center justify-center text-white shrink-0 shadow-sm">
                  {isSetup ? <ShieldCheck className="w-5 h-5" aria-hidden="true" /> : <Lock className="w-5 h-5" aria-hidden="true" />}
                </div>
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2 min-w-0">
                    <h2 className="text-base font-bold text-slate-900 dark:text-slate-100 break-words">
                      {isSetup ? 'Initial Admin Setup' : 'Sign In to SparkVE-HyperVisor'}
                    </h2>
                    <span
                      className={`inline-flex items-center shrink-0 rounded-md border px-1.5 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide whitespace-nowrap ${
                        isSetup
                          ? 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/60 dark:text-emerald-200 dark:border-emerald-500/35'
                          : 'bg-indigo-50 text-indigo-700 border-indigo-200 dark:bg-indigo-950/60 dark:text-indigo-200 dark:border-indigo-500/35'
                      }`}
                    >
                      {isSetup ? 'Setup' : 'Sign In'}
                    </span>
                  </div>
                  <p className="text-xs text-slate-600 dark:text-slate-400 break-words">
                    {isSetup
                      ? 'One-time SuperAdmin claim (locks once created)'
                      : 'Server-verified Bearer authentication + 6-char CAPTCHA'}
                  </p>
                </div>
              </div>
            </div>

            <form onSubmit={handleSubmit} className="p-4 sm:p-6 space-y-4">
              {isLockedOut && (
                <div
                  role="alert"
                  aria-live="polite"
                  className="px-3 py-2.5 rounded-lg border border-amber-400/80 dark:border-amber-600/60 bg-amber-50 dark:bg-amber-950/45 text-xs font-mono text-amber-900 dark:text-amber-200 flex items-center gap-2 break-words"
                >
                  <i className="fa-solid fa-clock text-amber-600 dark:text-amber-400 shrink-0" aria-hidden="true" />
                  <span className="tabular-nums">
                    Locked: {formatLockCountdown(lockoutRemainingSec)} remaining after 10 invalid attempts
                  </span>
                </div>
              )}

              {error && (
                <div role="alert" className="px-3 py-2 rounded-lg border border-rose-300 dark:border-rose-800 bg-rose-50 dark:bg-rose-950/40 text-xs text-rose-700 dark:text-rose-300 break-words">
                  {error}
                </div>
              )}

              {isSetup && (
                <div className="px-3 py-2 rounded-lg border border-emerald-200 dark:border-emerald-800 bg-emerald-50/80 dark:bg-emerald-950/35 text-xs text-emerald-800 dark:text-emerald-200 break-words">
                  First-run production mode disables default <span className="font-mono">sparkve-admin</span> credentials. Create your initial <span className="font-semibold">SuperAdmin</span> account below (or set <span className="font-mono">SPARKVE_ADMIN_PASSWORD</span> in <span className="font-mono">/etc/sparkve/sparkved.env</span>).
                </div>
              )}

              {status.envPasswordConfigured && !isSetup && (
                <div className="px-3 py-2 rounded-lg border border-indigo-200 dark:border-indigo-800 bg-indigo-50/80 dark:bg-indigo-950/35 text-xs text-indigo-800 dark:text-indigo-200 break-words">
                  <span className="font-mono">SPARKVE_ADMIN_PASSWORD</span> is configured on the host (<span className="font-mono">/etc/sparkve/sparkved.env</span>). Sign in as <span className="font-mono">admin@sparkve.local</span>, then create persistent local accounts under <span className="font-semibold">RBAC &amp; Audit</span>.
                </div>
              )}

              {isSetup && (
                <div>
                  <label htmlFor="auth-name" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                    Administrator Name
                  </label>
                  <input
                    id="auth-name"
                    type="text"
                    autoComplete="name"
                    required
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="Cluster Operator"
                    className="w-full min-w-0 px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                  />
                </div>
              )}

              <div>
                <label htmlFor="auth-email" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                  {isSetup ? 'Administrator Email' : 'Email or Username'}
                </label>
                <input
                  id="auth-email"
                  type={isSetup ? 'email' : 'text'}
                  autoComplete="username"
                  required
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="admin@sparkve.local"
                  className="w-full min-w-0 px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>

              <div>
                <label htmlFor="auth-password" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                  Password {isSetup && <span className="text-slate-400">(min 10 chars)</span>}
                </label>
                <div className="relative">
                  <input
                    id="auth-password"
                    type={showPassword ? 'text' : 'password'}
                    autoComplete={isSetup ? 'new-password' : 'current-password'}
                    required
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={isSetup ? 'Choose a strong password' : 'Enter your password'}
                    className="w-full min-w-0 pl-3 pr-10 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword((prev) => !prev)}
                    aria-label={showPassword ? 'Hide password' : 'Show password'}
                    className="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
                  >
                    {showPassword ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                  </button>
                </div>
              </div>

              {isSetup && (
                <div>
                  <label htmlFor="auth-confirm" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                    Confirm Password
                  </label>
                  <input
                    id="auth-confirm"
                    type={showPassword ? 'text' : 'password'}
                    autoComplete="new-password"
                    required
                    value={confirmPassword}
                    onChange={(e) => setConfirmPassword(e.target.value)}
                    placeholder="Re-enter password"
                    className="w-full min-w-0 px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                  />
                </div>
              )}

              {!isSetup && (
                <div className="space-y-2 rounded-xl border border-indigo-200/80 dark:border-indigo-500/25 bg-indigo-50/40 dark:bg-[#0B1016]/80 p-3 min-w-0">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <label htmlFor="auth-captcha" className="text-xs font-semibold text-slate-700 dark:text-slate-200 flex items-center gap-1.5">
                      <i className="fa-solid fa-shield-halved text-indigo-500" aria-hidden="true" />
                      {expectedLength}-char case-sensitive code (A-Z, a-z, 0-9)
                    </label>
                    <button
                      type="button"
                      onClick={() => void loadCaptcha()}
                      disabled={captchaLoading}
                      aria-label="Refresh captcha code"
                      className="inline-flex items-center gap-1.5 px-2.5 py-1 text-[11px] font-medium rounded-lg border border-indigo-300 dark:border-indigo-700 bg-white dark:bg-[#121922] text-indigo-700 dark:text-indigo-300 hover:bg-indigo-50 dark:hover:bg-indigo-950/40 disabled:opacity-50 cursor-pointer shrink-0"
                    >
                      <i
                        className={`fa-solid fa-rotate-right text-[11px] ${captchaLoading ? 'motion-safe:animate-spin' : ''}`}
                        aria-hidden="true"
                      />
                      Refresh
                    </button>
                  </div>

                  <div className="w-full rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 overflow-hidden flex items-center justify-center min-h-[60px] p-1">
                    {captchaDataUri ? (
                      <img
                        src={captchaDataUri}
                        alt="6-char case-sensitive code (A-Z, a-z, 0-9)"
                        width={240}
                        height={64}
                        className="max-w-full h-auto max-h-[72px] object-contain select-none"
                        draggable={false}
                      />
                    ) : (
                      <span className="text-[11px] font-mono text-slate-500 dark:text-slate-400 px-2 py-3 text-center break-words">
                        {captchaLoading ? 'Generating SVG challenge…' : captchaError || 'Challenge unavailable'}
                      </span>
                    )}
                  </div>

                  <input
                    id="auth-captcha"
                    type="text"
                    maxLength={expectedLength}
                    autoComplete="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    required
                    disabled={isLockedOut}
                    aria-label="6-char case-sensitive code (A-Z, a-z, 0-9)"
                    value={captchaAnswer}
                    onChange={(e) => setCaptchaAnswer(e.target.value.replaceAll(/[^A-Za-z0-9]/g, '').slice(0, expectedLength))}
                    placeholder="6-char case-sensitive code (A-Z, a-z, 0-9)"
                    className="w-full min-w-0 px-3 py-2 text-sm font-mono tracking-[0.22em] text-center rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100 placeholder:tracking-normal placeholder:text-xs disabled:opacity-50"
                  />

                  {captchaError && (
                    <p role="alert" className="text-[11px] text-rose-600 dark:text-rose-400 break-words">
                      {captchaError}
                    </p>
                  )}
                  {captcha?.expiresAt && !captchaError && (
                    <p className="text-[10px] font-mono text-slate-500 dark:text-slate-400 truncate">
                      Expires {new Date(captcha.expiresAt).toLocaleTimeString()} · case-sensitive · 10x fail = 15m lock
                    </p>
                  )}
                </div>
              )}

              <button
                type="submit"
                disabled={submitting || isLockedOut || (!isSetup && (captchaLoading || !captcha))}
                className="w-full py-2.5 px-4 text-sm font-semibold rounded-lg bg-gradient-to-r from-indigo-600 via-blue-600 to-cyan-600 hover:from-indigo-700 hover:via-blue-700 hover:to-cyan-700 text-white disabled:opacity-50 transition-all shadow-sm cursor-pointer"
              >
                {isLockedOut
                  ? `Locked (${formatLockCountdown(lockoutRemainingSec)})`
                  : submitting
                    ? isSetup
                      ? 'Creating Admin Account…'
                      : 'Signing In…'
                    : isSetup
                      ? 'Claim SuperAdmin Account'
                      : 'Sign In'}
              </button>

              <p className="text-[11px] text-slate-600 dark:text-slate-400 leading-relaxed break-words">
                Session tokens stay in memory only (never localStorage). Passwords are hashed server-side with <span className="font-mono">PBKDF2-HMAC-SHA256</span> (<span className="font-mono">sparkved</span>) or <span className="font-mono">scrypt</span> (dev harness) with random salts.
              </p>
            </form>
          </div>
        </div>
      </div>
    </div>
  );
}
