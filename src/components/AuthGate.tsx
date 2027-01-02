import { useCallback, useEffect, useId, useState, type FormEvent } from 'react';
import {
  ArrowRight,
  Box,
  Check,
  Clock,
  Cpu,
  Eye,
  EyeOff,
  Lock,
  Mail,
  Monitor,
  RefreshCw,
  ShieldCheck,
  Terminal,
  User,
  X,
} from 'lucide-react';
import authHeroIllustration from '../assets/sparkve-auth-hero.webp';
import { APP_VERSION_LABEL } from '../utils/version';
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

const REMEMBER_EMAIL_KEY = 'sparkve.auth.rememberEmail';

function readRememberedEmail(): string {
  try {
    const saved = window.localStorage.getItem(REMEMBER_EMAIL_KEY);
    return typeof saved === 'string' ? saved.slice(0, 128) : '';
  } catch {
    return '';
  }
}

function saveRememberedEmail(value: string, remember: boolean): void {
  try {
    if (remember && value.trim()) {
      window.localStorage.setItem(REMEMBER_EMAIL_KEY, value.trim().slice(0, 128));
    } else {
      window.localStorage.removeItem(REMEMBER_EMAIL_KEY);
    }
  } catch {
    // Ignore storage quota or privacy-mode restrictions
  }
}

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

function SparkVELogo({ compact = false }: { compact?: boolean }) {
  const rawId = useId();
  const gradId = `sparkve-bolt-${rawId.replaceAll(':', '')}`;
  const iconSize = compact ? 'w-10 h-10' : 'w-14 h-14 sm:w-16 sm:h-16';
  const titleSize = compact ? 'text-2xl' : 'text-4xl sm:text-5xl';
  const subSize = compact ? 'text-[10px] tracking-[0.28em]' : 'text-xs sm:text-sm tracking-[0.34em]';

  return (
    <div className={`inline-flex items-center ${compact ? 'gap-3' : 'gap-4'} min-w-0`}>
      <span
        aria-hidden="true"
        className={`${iconSize} shrink-0 inline-flex items-center justify-center`}
      >
        <svg viewBox="0 0 64 64" className="w-full h-full drop-shadow-[0_0_24px_rgba(56,189,248,0.52)]" fill="none">
          <defs>
            <linearGradient id={gradId} x1="12" y1="4" x2="52" y2="60" gradientUnits="userSpaceOnUse">
              <stop offset="0%" stopColor="#22d3ee" />
              <stop offset="50%" stopColor="#3b82f6" />
              <stop offset="100%" stopColor="#6366f1" />
            </linearGradient>
          </defs>
          <path
            d="M36.5 4L10 35.5h17.5L22 60l32-34H36L36.5 4Z"
            fill={`url(#${gradId})`}
          />
          <path
            d="M35.2 9.5L15.4 33h14.4l-4.2 19.6L48.6 28.4H33.5L35.2 9.5Z"
            stroke="#e0f2fe"
            strokeOpacity="0.45"
            strokeWidth="1.2"
          />
        </svg>
      </span>
      <div className="min-w-0 leading-none">
        <div className={`font-display font-bold tracking-tight ${titleSize} flex items-baseline`}>
          <span className="text-white">Spark</span>
          <span className="bg-gradient-to-r from-cyan-400 via-blue-400 to-indigo-400 bg-clip-text text-transparent">
            VE
          </span>
        </div>
        <div className={`mt-1.5 font-sans font-semibold uppercase text-slate-300/90 ${subSize}`}>
          HyperVisor
        </div>
      </div>
    </div>
  );
}

export function AuthGate({ status, onAuthenticated }: AuthGateProps) {
  const isSetup = status.needsSetup;
  const [name, setName] = useState('');
  const [email, setEmail] = useState(() => {
    if (isSetup) return '';
    const remembered = readRememberedEmail();
    if (remembered) return remembered;
    return status.envPasswordConfigured ? 'admin@sparkve.local' : '';
  });
  const [rememberEmail, setRememberEmail] = useState(() => !isSetup && Boolean(readRememberedEmail()));
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [showRecoveryHelp, setShowRecoveryHelp] = useState(false);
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
      if (!isSetup) {
        saveRememberedEmail(email, rememberEmail);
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
    <div className="relative min-h-dvh sparkve-auth-stage text-slate-100 flex items-center justify-center px-4 sm:px-6 lg:px-10 py-6 sm:py-10 overflow-x-hidden">
      {/* Subtle architectural dot texture */}
      <div
        aria-hidden="true"
        className="pointer-events-none fixed inset-0 sparkve-auth-dots opacity-40"
      />
      <div
        aria-hidden="true"
        className="pointer-events-none fixed inset-0 bg-gradient-to-b from-transparent via-transparent to-[#040812]/80"
      />

      <main className="relative z-10 w-full max-w-6xl grid grid-cols-1 lg:grid-cols-12 gap-6 lg:gap-10 items-center min-w-0">
        {/* Mobile Compact Brand Header (< lg) */}
        <header className="lg:hidden flex flex-col items-center text-center gap-2.5 pt-1">
          <SparkVELogo compact />
          <div className="flex flex-wrap items-center justify-center gap-2">
            <span className="px-2.5 py-0.5 rounded-full text-[10px] font-mono font-semibold bg-indigo-500/15 border border-indigo-400/30 text-cyan-200">
              {APP_VERSION_LABEL} · Debian 13/14
            </span>
          </div>
          <p className="text-xs sm:text-sm text-slate-300/85 tracking-wide">
            Virtualization. Performance. Control.
          </p>
        </header>

        {/* Desktop Hero Showcase (lg+) */}
        <section
          aria-label="SparkVE HyperVisor platform overview"
          className="hidden lg:flex lg:col-span-7 flex-col items-center text-center lg:items-start lg:text-left min-w-0"
        >
          <div className="w-full max-w-lg">
            <div className="flex items-center justify-between gap-4">
              <SparkVELogo />
              <span className="px-2.5 py-1 rounded-full text-[11px] font-mono font-semibold bg-gradient-to-r from-indigo-500/20 to-cyan-500/20 border border-cyan-400/30 text-cyan-200 whitespace-nowrap shrink-0">
                {APP_VERSION_LABEL} · Debian 13/14
              </span>
            </div>

            <div className="mt-5 h-px w-full bg-gradient-to-r from-indigo-500/50 via-cyan-400/40 to-transparent" />

            <p className="mt-4 text-base sm:text-lg font-medium tracking-wide text-slate-200/95">
              Virtualization. Performance. Control.
            </p>
          </div>

          {/* Isometric Cluster & Cloud Illustration + Orbital Glass Nodes */}
          <div className="relative mt-4 w-full max-w-[560px] aspect-[4/3] select-none">
            <img
              src={authHeroIllustration}
              alt="Three-node hypervisor cluster beneath a distributed virtualization cloud"
              width={1024}
              height={768}
              decoding="async"
              fetchPriority="high"
              className="w-full h-full object-contain sparkve-auth-hero-mask pointer-events-none"
            />

            {/* Delicate dashed data connectors linking floating icon badges to cloud */}
            <svg
              aria-hidden="true"
              viewBox="0 0 560 420"
              className="pointer-events-none absolute inset-0 w-full h-full"
              fill="none"
            >
              <path
                d="M108 188 Q145 142 192 136"
                stroke="#38bdf8"
                strokeOpacity="0.45"
                strokeWidth="1.25"
                strokeDasharray="3 5"
              />
              <path
                d="M452 132 Q410 112 368 118"
                stroke="#60a5fa"
                strokeOpacity="0.45"
                strokeWidth="1.25"
                strokeDasharray="3 5"
              />
              <path
                d="M446 266 Q418 232 372 204"
                stroke="#818cf8"
                strokeOpacity="0.45"
                strokeWidth="1.25"
                strokeDasharray="3 5"
              />
            </svg>

            {/* Left orbital node: Containers & Storage */}
            <div
              title="Containers, Ceph-RBD & OpenZFS"
              className="sparkve-float-a absolute left-[6%] top-[38%] w-14 h-14 rounded-2xl border border-cyan-400/40 bg-[#0B1528]/75 backdrop-blur-md shadow-[0_0_28px_-6px_rgba(6,182,212,0.45)] flex items-center justify-center text-cyan-300"
              aria-hidden="true"
            >
              <Box className="w-6 h-6" strokeWidth={1.7} />
            </div>

            {/* Top-right orbital node: VM Consoles (Serial / VNC / SPICE) */}
            <div
              title="Serial, VNC & SPICE Guest Consoles"
              className="sparkve-float-b absolute right-[7%] top-[23%] w-14 h-14 rounded-2xl border border-blue-400/40 bg-[#0B1528]/75 backdrop-blur-md shadow-[0_0_28px_-6px_rgba(37,99,235,0.5)] flex items-center justify-center text-blue-300"
              aria-hidden="true"
            >
              <Monitor className="w-6 h-6" strokeWidth={1.7} />
            </div>

            {/* Bottom-right orbital node: KVM / QEMU Compute */}
            <div
              title="KVM/QEMU q35 & Custom 7.3 LTS Kernel"
              className="sparkve-float-c absolute right-[9%] top-[58%] w-14 h-14 rounded-2xl border border-indigo-400/40 bg-[#0B1528]/75 backdrop-blur-md shadow-[0_0_28px_-6px_rgba(99,102,241,0.5)] flex items-center justify-center text-indigo-300"
              aria-hidden="true"
            >
              <Cpu className="w-6 h-6" strokeWidth={1.7} />
            </div>
          </div>

          <div className="mt-2 flex flex-wrap items-center gap-2 text-[11px] font-mono">
            {[
              { label: 'QEMU / KVM', cls: 'border-blue-400/25 bg-blue-500/10 text-blue-200' },
              { label: 'OpenZFS 2.4', cls: 'border-cyan-400/25 bg-cyan-500/10 text-cyan-200' },
              { label: 'Ceph RBD', cls: 'border-emerald-400/25 bg-emerald-500/10 text-emerald-200' },
              { label: 'Corosync HA', cls: 'border-indigo-400/25 bg-indigo-500/10 text-indigo-200' },
              { label: 'nftables', cls: 'border-slate-400/25 bg-slate-500/10 text-slate-200' },
            ].map((chip) => (
              <span key={chip.label} className={`px-2.5 py-0.5 rounded-full border ${chip.cls}`}>
                {chip.label}
              </span>
            ))}
          </div>
        </section>

        {/* Right Glassmorphic Authentication Card */}
        <section className="lg:col-span-5 min-w-0">
          <div className="relative overflow-hidden w-full max-w-[432px] mx-auto rounded-2xl border border-blue-400/25 sparkve-auth-card backdrop-blur-xl">
            <div aria-hidden="true" className="h-[2px] w-full sparkve-accent-stripe" />

            <div className="px-5 sm:px-8 pt-6 sm:pt-7 pb-6 sm:pb-7">
              {/* Centered Card Title */}
              <div className="text-center">
                <h1 className="font-display text-2xl sm:text-[28px] font-bold tracking-tight text-white">
                  {isSetup ? 'Initial Admin Setup' : 'Welcome Back'}
                </h1>
                <p className="mt-1.5 text-xs sm:text-[13px] text-slate-300/80">
                  {isSetup
                    ? 'Create the one-time SuperAdmin account for this host.'
                    : 'Sign in to your SparkVE HyperVisor admin console.'}
                </p>

                {/* Signature center-dot divider matching reference */}
                <div aria-hidden="true" className="mt-4 flex items-center justify-center gap-2">
                  <span className="h-px w-16 bg-gradient-to-r from-transparent to-blue-400/55" />
                  <span className="w-1.5 h-1.5 rounded-full bg-cyan-400 shadow-[0_0_10px_rgba(34,211,238,0.9)]" />
                  <span className="h-px w-16 bg-gradient-to-l from-transparent to-blue-400/55" />
                </div>
              </div>

              <form onSubmit={handleSubmit} className="mt-5 space-y-4">
                {isLockedOut && (
                  <div
                    role="alert"
                    aria-live="polite"
                    className="px-3 py-2.5 rounded-lg border border-amber-400/50 bg-amber-950/50 text-xs font-mono text-amber-200 flex items-center gap-2 break-words"
                  >
                    <Clock className="w-4 h-4 text-amber-400 shrink-0" aria-hidden="true" />
                    <span className="tabular-nums">
                      Locked: {formatLockCountdown(lockoutRemainingSec)} remaining after 10 invalid attempts
                    </span>
                  </div>
                )}

                {error && (
                  <div
                    role="alert"
                    className="px-3 py-2.5 rounded-lg border border-rose-500/45 bg-rose-950/45 text-xs text-rose-200 break-words"
                  >
                    {error}
                  </div>
                )}

                {isSetup && (
                  <div className="px-3 py-2 rounded-lg border border-emerald-400/30 bg-emerald-950/35 text-[11px] text-emerald-200 leading-relaxed break-words">
                    Production mode disables <span className="font-mono">sparkve-admin</span>. Claim your initial <span className="font-semibold">SuperAdmin</span> account below (or configure <span className="font-mono">SPARKVE_ADMIN_PASSWORD</span> on the host).
                  </div>
                )}

                {status.envPasswordConfigured && !isSetup && (
                  <div className="px-3 py-2 rounded-lg border border-indigo-400/30 bg-indigo-950/35 text-[11px] text-indigo-200 leading-relaxed break-words">
                    Host credential active (<span className="font-mono">SPARKVE_ADMIN_PASSWORD</span> in <span className="font-mono">/etc/sparkve/sparkved.env</span>). Sign in as <span className="font-mono">admin@sparkve.local</span>.
                  </div>
                )}

                {isSetup && (
                  <div>
                    <label htmlFor="auth-name" className="block text-xs font-medium text-slate-200 mb-1.5">
                      Administrator Name
                    </label>
                    <div className="relative">
                      <User className="pointer-events-none w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" aria-hidden="true" />
                      <input
                        id="auth-name"
                        type="text"
                        autoComplete="name"
                        required
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        placeholder="Cluster Operator"
                        className="w-full min-w-0 pl-9 pr-3 py-2.5 text-sm rounded-lg border border-slate-600/60 bg-[#080F1E]/85 text-white placeholder:text-slate-400/75 focus:outline-none focus:border-cyan-400/75 focus:ring-2 focus:ring-blue-500/25 transition-colors"
                      />
                    </div>
                  </div>
                )}

                <div>
                  <label htmlFor="auth-email" className="block text-xs font-medium text-slate-200 mb-1.5">
                    {isSetup ? 'Administrator Email' : 'Email Address'}
                  </label>
                  <div className="relative">
                    <Mail className="pointer-events-none w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" aria-hidden="true" />
                    <input
                      id="auth-email"
                      type={isSetup ? 'email' : 'text'}
                      autoComplete="username"
                      required
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      placeholder="admin@sparkve.local"
                      className="w-full min-w-0 pl-9 pr-3 py-2.5 text-sm rounded-lg border border-slate-600/60 bg-[#080F1E]/85 text-white placeholder:text-slate-400/75 focus:outline-none focus:border-cyan-400/75 focus:ring-2 focus:ring-blue-500/25 transition-colors"
                    />
                  </div>
                </div>

                <div>
                  <label htmlFor="auth-password" className="block text-xs font-medium text-slate-200 mb-1.5">
                    Password {isSetup && <span className="text-slate-400">(min 10 chars)</span>}
                  </label>
                  <div className="relative">
                    <Lock className="pointer-events-none w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" aria-hidden="true" />
                    <input
                      id="auth-password"
                      type={showPassword ? 'text' : 'password'}
                      autoComplete={isSetup ? 'new-password' : 'current-password'}
                      required
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      placeholder={isSetup ? 'Choose a strong password' : 'Enter your password'}
                      className="w-full min-w-0 pl-9 pr-10 py-2.5 text-sm rounded-lg border border-slate-600/60 bg-[#080F1E]/85 text-white placeholder:text-slate-400/75 focus:outline-none focus:border-cyan-400/75 focus:ring-2 focus:ring-blue-500/25 transition-colors"
                    />
                    <button
                      type="button"
                      onClick={() => setShowPassword((prev) => !prev)}
                      aria-label={showPassword ? 'Hide password' : 'Show password'}
                      className="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 text-slate-400 hover:text-cyan-300 transition-colors cursor-pointer"
                    >
                      {showPassword ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                    </button>
                  </div>
                </div>

                {isSetup && (
                  <div>
                    <label htmlFor="auth-confirm" className="block text-xs font-medium text-slate-200 mb-1.5">
                      Confirm Password
                    </label>
                    <div className="relative">
                      <ShieldCheck className="pointer-events-none w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" aria-hidden="true" />
                      <input
                        id="auth-confirm"
                        type={showPassword ? 'text' : 'password'}
                        autoComplete="new-password"
                        required
                        value={confirmPassword}
                        onChange={(e) => setConfirmPassword(e.target.value)}
                        placeholder="Re-enter password"
                        className="w-full min-w-0 pl-9 pr-3 py-2.5 text-sm rounded-lg border border-slate-600/60 bg-[#080F1E]/85 text-white placeholder:text-slate-400/75 focus:outline-none focus:border-cyan-400/75 focus:ring-2 focus:ring-blue-500/25 transition-colors"
                      />
                    </div>
                  </div>
                )}

                {!isSetup && (
                  <div className="flex items-center justify-between gap-2 text-xs">
                    <label
                      title="Stores only your email/username locally. Session tokens remain in memory only."
                      className="inline-flex items-center gap-2 text-slate-300 cursor-pointer select-none"
                    >
                      <span className="relative inline-flex items-center justify-center w-4 h-4">
                        <input
                          type="checkbox"
                          checked={rememberEmail}
                          onChange={(e) => {
                            const checked = e.target.checked;
                            setRememberEmail(checked);
                            if (!checked) saveRememberedEmail('', false);
                          }}
                          className="peer appearance-none w-4 h-4 rounded border border-slate-500/80 bg-[#080F1E] checked:bg-gradient-to-br checked:from-blue-500 checked:to-indigo-500 checked:border-blue-400 focus:outline-none focus:ring-2 focus:ring-cyan-400/40 cursor-pointer"
                        />
                        <Check
                          className="pointer-events-none w-3 h-3 text-white absolute opacity-0 peer-checked:opacity-100"
                          strokeWidth={3}
                          aria-hidden="true"
                        />
                      </span>
                      <span>Remember email</span>
                    </label>
                    <button
                      type="button"
                      onClick={() => setShowRecoveryHelp((prev) => !prev)}
                      aria-expanded={showRecoveryHelp}
                      className="text-sky-300 hover:text-cyan-200 font-medium transition-colors cursor-pointer"
                    >
                      Forgot password?
                    </button>
                  </div>
                )}

                {!isSetup && showRecoveryHelp && (
                  <div className="rounded-xl border border-blue-400/25 bg-[#081020]/90 p-3 text-[11px] text-slate-300 space-y-2">
                    <div className="flex items-center justify-between gap-2">
                      <span className="inline-flex items-center gap-1.5 font-semibold text-cyan-200">
                        <Terminal className="w-3.5 h-3.5" aria-hidden="true" />
                        Host Recovery Guide
                      </span>
                      <button
                        type="button"
                        onClick={() => setShowRecoveryHelp(false)}
                        aria-label="Close recovery guide"
                        className="text-slate-400 hover:text-white cursor-pointer"
                      >
                        <X className="w-3.5 h-3.5" />
                      </button>
                    </div>
                    <p className="leading-relaxed">
                      SparkVE disables default <span className="font-mono text-slate-200">sparkve-admin</span> in production. Read the host bootstrap password over SSH:
                    </p>
                    <pre className="rounded-lg bg-[#040812] border border-slate-700/70 px-2.5 py-2 font-mono text-[10px] text-cyan-200 whitespace-pre-wrap break-all select-all">
                      sudo grep &apos;^SPARKVE_ADMIN_PASSWORD=&apos; /etc/sparkve/sparkved.env
                    </pre>
                    <p className="text-slate-400 leading-relaxed">
                      Or create persistent accounts under <span className="text-slate-200">RBAC &amp; Audit</span> after signing in.
                    </p>
                  </div>
                )}

                {!isSetup && (
                  <div className="rounded-xl border border-slate-600/50 bg-[#080F1E]/70 p-3 space-y-2.5 min-w-0">
                    <div className="flex flex-wrap items-center justify-between gap-1.5">
                      <label htmlFor="auth-captcha" className="text-xs font-medium text-slate-200">
                        Verify you are human
                      </label>
                      <span className="text-[10px] font-mono text-cyan-300/90">
                        {expectedLength}-char · case-sensitive
                      </span>
                    </div>

                    <div className="flex items-center gap-2 min-w-0">
                      <div className="flex-1 min-w-0 rounded-lg border border-slate-600/55 bg-[#0f172a] overflow-hidden flex items-center justify-center h-[58px]">
                        {captchaDataUri ? (
                          <img
                            src={captchaDataUri}
                            alt="6-char case-sensitive code (A-Z, a-z, 0-9)"
                            width={240}
                            height={64}
                            className="w-full h-full object-contain select-none"
                            draggable={false}
                          />
                        ) : (
                          <span className="text-[11px] font-mono text-slate-400 px-2 py-2 text-center break-words">
                            {captchaLoading ? 'Generating…' : captchaError || 'Unavailable'}
                          </span>
                        )}
                      </div>
                      <button
                        type="button"
                        onClick={() => void loadCaptcha()}
                        disabled={captchaLoading}
                        aria-label="Refresh captcha code"
                        className="shrink-0 inline-flex items-center gap-1.5 px-2.5 py-2 text-[11px] font-medium rounded-lg border border-slate-600/60 bg-[#0C1528] text-slate-200 hover:text-cyan-200 hover:border-cyan-400/50 disabled:opacity-50 transition-colors cursor-pointer whitespace-nowrap"
                      >
                        <RefreshCw
                          className={`w-3.5 h-3.5 ${captchaLoading ? 'motion-safe:animate-spin' : ''}`}
                          aria-hidden="true"
                        />
                        Reload
                      </button>
                    </div>

                    <div className="relative">
                      <ShieldCheck
                        className="pointer-events-none w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2"
                        aria-hidden="true"
                      />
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
                        placeholder="Enter 6-char CAPTCHA code"
                        className="w-full min-w-0 pl-9 pr-3 py-2 text-sm font-mono tracking-[0.2em] rounded-lg border border-slate-600/60 bg-[#070D1A]/90 text-white placeholder:tracking-normal placeholder:font-sans placeholder:text-xs placeholder:text-slate-400/75 focus:outline-none focus:border-cyan-400/75 focus:ring-2 focus:ring-blue-500/25 disabled:opacity-50 transition-colors"
                      />
                    </div>

                    {captchaError && (
                      <p role="alert" className="text-[11px] text-rose-300 break-words">
                        {captchaError}
                      </p>
                    )}
                    {captcha?.expiresAt && !captchaError && (
                      <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-0.5 text-[10px] font-mono text-slate-400">
                        <span>Expires {new Date(captcha.expiresAt).toLocaleTimeString()}</span>
                        <span>10x fail = 15m lock</span>
                      </div>
                    )}
                  </div>
                )}

                <button
                  type="submit"
                  disabled={submitting || isLockedOut || (!isSetup && (captchaLoading || !captcha))}
                  className="w-full py-2.5 px-4 text-sm font-semibold rounded-lg bg-gradient-to-r from-blue-600 via-indigo-600 to-cyan-500 hover:from-blue-500 hover:via-indigo-500 hover:to-cyan-400 text-white shadow-[0_10px_28px_-10px_rgba(37,99,235,0.85)] disabled:opacity-50 transition-all inline-flex items-center justify-center gap-2 cursor-pointer"
                >
                  <span>
                    {isLockedOut
                      ? `Locked (${formatLockCountdown(lockoutRemainingSec)})`
                      : submitting
                        ? isSetup
                          ? 'Creating Admin Account…'
                          : 'Signing In…'
                        : isSetup
                          ? 'Claim SuperAdmin Account'
                          : 'Sign In'}
                  </span>
                  {!isLockedOut && !submitting && <ArrowRight className="w-4 h-4" aria-hidden="true" />}
                </button>
              </form>

              <footer className="mt-5 pt-4 border-t border-slate-700/45 text-center space-y-1">
                <p className="text-[11px] text-slate-300/80">
                  © 2027 SparkVE HyperVisor. All rights reserved.
                </p>
                <p className="text-[10px] text-slate-400/85">
                  Memory-only session tokens · PBKDF2-HMAC-SHA256 / scrypt
                </p>
              </footer>
            </div>
          </div>
        </section>
      </main>
    </div>
  );
}
