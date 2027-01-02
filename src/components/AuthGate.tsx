import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import {
  ArrowRight,
  Check,
  Clock,
  Eye,
  EyeOff,
  HelpCircle,
  Lock,
  Mail,
  RefreshCw,
  ShieldCheck,
  Terminal,
  User,
  X,
} from 'lucide-react';
import { AuthFooter } from './auth/AuthFooter';
import { AuthShowcase, SparkVEBrandMark, SparkVEWaveBackdrop } from './auth/AuthShowcase';
import { APP_VERSION_LABEL } from '../utils/version';
import type { AuthStatus, AuthUser } from '../types/sparkve';

interface AuthGateProps {
  status: AuthStatus;
  onAuthenticated: (token: string, user: AuthUser) => void;
}

interface CaptchaChallenge {
  captchaId: string;
  image?: string;
  svg?: string;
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
  const image = typeof obj.image === 'string' && obj.image.startsWith('data:image/png;base64,') ? obj.image : '';
  const svg = typeof obj.svg === 'string' ? obj.svg : '';
  const length = typeof obj.length === 'number' && Number.isFinite(obj.length) ? obj.length : 6;
  const expiresAt = typeof obj.expiresAt === 'string' ? obj.expiresAt : '';
  if (!captchaId || (!image && !svg)) return null;
  return { captchaId, image: image || undefined, svg: svg || undefined, length, expiresAt };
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
  const [email, setEmail] = useState(() => {
    if (isSetup) return '';
    const remembered = readRememberedEmail();
    if (remembered) return remembered;
    return 'admin@sparkve.local';
  });
  const [rememberEmail, setRememberEmail] = useState(() => !isSetup && Boolean(readRememberedEmail()));
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [helpPanel, setHelpPanel] = useState<'none' | 'forgot' | 'support'>('none');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  const [captcha, setCaptcha] = useState<CaptchaChallenge | null>(null);
  const [captchaAnswer, setCaptchaAnswer] = useState('');
  const [captchaLoading, setCaptchaLoading] = useState(false);
  const [captchaError, setCaptchaError] = useState('');
  const [lockoutUntilMs, setLockoutUntilMs] = useState<number | null>(null);
  const [lockoutRemainingSec, setLockoutRemainingSec] = useState(0);
  const [lockoutReason, setLockoutReason] = useState<'captcha' | 'rate-limit'>('captcha');
  const [mfaChallengeToken, setMfaChallengeToken] = useState('');
  const [mfaCode, setMfaCode] = useState('');
  const [mfaExpiresInSec, setMfaExpiresInSec] = useState(90);
  const captchaSeqRef = useRef(0);
  const captchaAbortRef = useRef<AbortController | null>(null);

  const loadCaptcha = useCallback(async (signal?: AbortSignal) => {
    const seq = ++captchaSeqRef.current;
    captchaAbortRef.current?.abort();
    const controller = new AbortController();
    captchaAbortRef.current = controller;
    if (signal) {
      if (signal.aborted) {
        controller.abort();
        return;
      }
      signal.addEventListener('abort', () => controller.abort(), { once: true });
    }
    setCaptchaLoading(true);
    setCaptchaError('');
    setCaptchaAnswer('');
    try {
      const res = await fetch('/api/auth/captcha', { method: 'GET', cache: 'no-store', signal: controller.signal });
      if (captchaSeqRef.current !== seq) return;
      const body: unknown = await res.json().catch(() => null);
      if (captchaSeqRef.current !== seq) return;
      if (!res.ok) {
        const errObj = typeof body === 'object' && body !== null ? (body as Record<string, unknown>) : null;
        if (res.status === 429) {
          const retryHdr = Number.parseInt(res.headers.get('Retry-After') ?? '', 10);
          const rawRetry =
            errObj && typeof errObj.retryAfterSeconds === 'number' && Number.isFinite(errObj.retryAfterSeconds)
              ? Math.ceil(errObj.retryAfterSeconds)
              : NaN;
          const waitSec = Number.isFinite(rawRetry) && rawRetry > 0
            ? rawRetry
            : Number.isFinite(retryHdr) && retryHdr > 0
              ? retryHdr
              : 0;
          throw new Error(waitSec > 0 ? `Too many refreshes · wait ${waitSec}s` : 'Too many refreshes · retry in a moment');
        }
        const msg =
          (errObj && typeof errObj.error === 'string' && errObj.error) ||
          (errObj && typeof errObj.detail === 'string' && errObj.detail) ||
          (errObj && typeof errObj.title === 'string' && errObj.title) ||
          `Unable to load CAPTCHA (${res.status})`;
        throw new Error(msg);
      }
      const parsed = parseCaptchaPayload(body);
      if (!parsed) throw new Error('Server returned an invalid CAPTCHA challenge.');
      setCaptcha(parsed);
    } catch (err) {
      if (captchaSeqRef.current !== seq || (err instanceof DOMException && err.name === 'AbortError')) return;
      setCaptcha(null);
      setCaptchaError(err instanceof Error ? err.message : 'Unable to load verification code.');
    } finally {
      if (captchaSeqRef.current === seq && !controller.signal.aborted) setCaptchaLoading(false);
    }
  }, []);

  useEffect(() => {
    if (isSetup) return;
    const controller = new AbortController();
    void loadCaptcha(controller.signal);
    return () => {
      controller.abort();
      captchaAbortRef.current?.abort();
    };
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
        setLockoutReason('captcha');
      }
    };
    tick();
    const timer = window.setInterval(tick, 1000);
    return () => window.clearInterval(timer);
  }, [lockoutUntilMs]);

  const isLockedOut = !isSetup && lockoutRemainingSec > 0;
  const isMfaStep = !isSetup && mfaChallengeToken.length > 0;

  useEffect(() => {
    if (!isMfaStep) return;
    const timer = window.setInterval(() => {
      setMfaExpiresInSec((prev) => (prev > 0 ? prev - 1 : 0));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [isMfaStep]);
  const expectedLength = captcha?.length ?? 6;
  const captchaDataUri = captcha
    ? captcha.image ?? (captcha.svg ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(captcha.svg)}` : '')
    : '';

  const resetMfaStep = () => {
    setMfaChallengeToken('');
    setMfaCode('');
    setError('');
    setCaptchaAnswer('');
    void loadCaptcha();
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    if (isMfaStep) {
      const trimmedCode = mfaCode.trim();
      if (!trimmedCode) {
        setError('Enter your 6-digit TOTP code or one-time recovery code.');
        return;
      }
      setSubmitting(true);
      try {
        const res = await fetch('/api/auth/login/mfa', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ challengeToken: mfaChallengeToken, code: trimmedCode }),
        });
        const body = (await res.json().catch(() => ({}))) as {
          error?: unknown;
          detail?: unknown;
          title?: unknown;
          code?: unknown;
          retryAfterSeconds?: unknown;
          retryAfterSec?: unknown;
          token?: unknown;
          user?: unknown;
        };
        if (!res.ok) {
          if (res.status === 429) {
            const headerRetry = Number.parseInt(res.headers.get('Retry-After') ?? '', 10);
            const rawRetry =
              typeof body.retryAfterSeconds === 'number' && Number.isFinite(body.retryAfterSeconds)
                ? body.retryAfterSeconds
                : body.retryAfterSec;
            const bodyRetry = typeof rawRetry === 'number' && Number.isFinite(rawRetry) ? Math.ceil(rawRetry) : NaN;
            const retrySec = Number.isFinite(bodyRetry) && bodyRetry > 0
              ? bodyRetry
              : Number.isFinite(headerRetry) && headerRetry > 0
                ? headerRetry
                : 60;
            setLockoutReason('rate-limit');
            setLockoutUntilMs(Date.now() + retrySec * 1000);
            setLockoutRemainingSec(retrySec);
          }
          const msg =
            (typeof body.error === 'string' && body.error) ||
            (typeof body.detail === 'string' && body.detail) ||
            (typeof body.title === 'string' && body.title) ||
            `MFA verification failed (${res.status})`;
          if (body.code === 'INVALID_MFA_CHALLENGE') {
            setMfaChallengeToken('');
            setMfaCode('');
            void loadCaptcha();
          }
          throw new Error(msg);
        }
        if (typeof body.token !== 'string' || typeof body.user !== 'object' || body.user === null) {
          throw new Error('Authentication response is missing session details.');
        }
        saveRememberedEmail(email, rememberEmail);
        setMfaChallengeToken('');
        setMfaCode('');
        onAuthenticated(body.token, body.user as AuthUser);
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Unable to verify MFA code.');
      } finally {
        setSubmitting(false);
      }
      return;
    }
    if (isLockedOut) {
      setError(
        lockoutReason === 'captcha'
          ? `Locked: ${formatLockCountdown(lockoutRemainingSec)} remaining after 10 invalid attempts.`
          : `Rate limited: ${formatLockCountdown(lockoutRemainingSec)} remaining. Please wait before retrying.`,
      );
      return;
    }
    if (isSetup) {
      if (name.trim().length < 2) return setError('Enter your display name.');
      if (password.length < 10) return setError('Password must be at least 10 characters long.');
      if (password !== confirmPassword) return setError('Passwords do not match.');
    } else {
      if (!email.trim() || !password) return setError('Email/username and password are required.');
      if (!captcha) return setError(`Refresh and load the ${expectedLength}-character verification code first.`);
      if (captchaAnswer.trim().length !== expectedLength) {
        return setError(`Enter the full ${expectedLength}-char case-sensitive code (ADEHMRT, bfgnpy, 23478).`);
      }
    }

    setSubmitting(true);
    let skipAutoReload = false;
    try {
      const endpoint = isSetup ? '/api/auth/setup' : '/api/auth/login';
      const payload = isSetup
        ? { name: name.trim(), email: email.trim(), password }
        : { email: email.trim(), password, captchaId: captcha?.captchaId ?? '', captchaAnswer: captchaAnswer.trim() };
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
        mfaRequired?: unknown;
        challengeToken?: unknown;
        expiresInSec?: unknown;
        token?: unknown;
        user?: unknown;
      };
      if (!res.ok) {
        if (!isSetup && res.status === 429) {
          skipAutoReload = true;
          const headerRetry = Number.parseInt(res.headers.get('Retry-After') ?? '', 10);
          const rawRetry =
            typeof body.retryAfterSeconds === 'number' && Number.isFinite(body.retryAfterSeconds)
              ? body.retryAfterSeconds
              : body.retryAfterSec;
          const bodyRetry = typeof rawRetry === 'number' && Number.isFinite(rawRetry) ? Math.ceil(rawRetry) : NaN;
          const retrySec = Number.isFinite(bodyRetry) && bodyRetry > 0
            ? bodyRetry
            : Number.isFinite(headerRetry) && headerRetry > 0
              ? headerRetry
              : body.code === 'CAPTCHA_LOCKED'
                ? 900
                : 60;
          setLockoutReason(body.code === 'CAPTCHA_LOCKED' ? 'captcha' : 'rate-limit');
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
          !/attempts?\s+remaining/i.test(baseMsg) &&
          typeof body.attemptsRemaining === 'number' &&
          Number.isFinite(body.attemptsRemaining) &&
          body.attemptsRemaining >= 0
            ? `${baseMsg} (${body.attemptsRemaining} attempt${body.attemptsRemaining === 1 ? '' : 's'} remaining before 15m lock.)`
            : baseMsg;
        throw new Error(errMsg);
      }
      if (!isSetup && body.mfaRequired === true && typeof body.challengeToken === 'string' && body.challengeToken.length > 0) {
        setMfaChallengeToken(body.challengeToken);
        setMfaExpiresInSec(typeof body.expiresInSec === 'number' && Number.isFinite(body.expiresInSec) ? Math.max(15, Math.floor(body.expiresInSec)) : 90);
        setMfaCode('');
        setPassword('');
        setError('');
        return;
      }
      if (typeof body.token !== 'string' || typeof body.user !== 'object' || body.user === null) {
        throw new Error('Authentication response is missing session details.');
      }
      if (!isSetup) saveRememberedEmail(email, rememberEmail);
      setLockoutUntilMs(null);
      setLockoutRemainingSec(0);
      setLockoutReason('captcha');
      onAuthenticated(body.token, body.user as AuthUser);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to authenticate.');
      if (!isSetup && !skipAutoReload) {
        setCaptchaAnswer('');
        void loadCaptcha();
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="relative min-h-dvh sparkve-auth-stage text-slate-100 flex flex-col overflow-x-hidden">
      <SparkVEWaveBackdrop />

      <div className="flex-1 flex items-center justify-center px-4 sm:px-6 lg:px-10 py-5 sm:py-6 lg:py-[clamp(12px,2.2dvh,28px)]">
      <main className="relative z-10 w-full max-w-6xl grid grid-cols-1 lg:grid-cols-12 gap-6 lg:gap-10 xl:gap-12 items-center min-w-0">
        {/* Compact mobile header (< lg) */}
        <header className="lg:hidden flex flex-col items-center text-center gap-2">
          <SparkVEBrandMark compact />
          <span className="px-2.5 py-0.5 rounded-full text-[10px] font-mono font-semibold bg-indigo-500/15 border border-indigo-400/30 text-cyan-200">
            {APP_VERSION_LABEL} · Debian 13/14
          </span>
        </header>

        <AuthShowcase />

        {/* Right glassmorphic sign-in card */}
        <section className="lg:col-span-5 min-w-0">
          <div className="w-full max-w-106 mx-auto rounded-2xl border border-indigo-300/22 sparkve-auth-card backdrop-blur-xl px-5 sm:px-7 py-5 sm:py-6 lg:py-[clamp(16px,2.4dvh,24px)]">
            {/* Circular icon crest matching reference */}
            <div className="flex flex-col items-center text-center">
              <div
                aria-hidden="true"
                className="w-11 h-11 xl:w-12 xl:h-12 rounded-full border border-indigo-300/35 bg-linear-to-b from-indigo-500/18 to-blue-500/10 shadow-[0_0_24px_-8px_rgba(99,102,241,0.65)] flex items-center justify-center text-white"
              >
                {isSetup ? <ShieldCheck className="w-5 h-5 xl:w-6 xl:h-6" strokeWidth={1.7} /> : <Lock className="w-5 h-5 xl:w-6 xl:h-6" strokeWidth={1.7} />}
              </div>
              <h2 className="mt-2.5 font-display text-2xl sm:text-[26px] font-bold tracking-tight leading-tight text-white">
                {isSetup ? 'Initial Admin Setup' : isMfaStep ? 'Two-Factor Verification' : 'Welcome Back'}
              </h2>
              <p className="mt-0.5 text-xs text-slate-300/80 leading-snug">
                {isSetup
                  ? 'Create the one-time SuperAdmin account for this host.'
                  : isMfaStep
                    ? mfaExpiresInSec > 0
                      ? `Enter your 6-digit TOTP or recovery code (expires in ~${mfaExpiresInSec}s).`
                      : 'Verification code expired — return to sign-in.'
                    : 'Sign in to access your virtualization control plane.'}
              </p>
              <span aria-hidden="true" className="mt-2.5 w-1.5 h-1.5 rounded-full bg-indigo-300/70" />
            </div>

            <form onSubmit={handleSubmit} className="mt-3 space-y-2.5">
              {isLockedOut && (
                <div
                  role="status"
                  aria-live="polite"
                  className="px-3 py-2 rounded-lg border border-amber-400/50 bg-amber-950/50 text-xs font-mono text-amber-200 flex items-center gap-2 wrap-break-word"
                >
                  <Clock className="w-4 h-4 text-amber-400 shrink-0" aria-hidden="true" />
                  <span className="tabular-nums">
                    {lockoutReason === 'captcha'
                      ? `Locked: ${formatLockCountdown(lockoutRemainingSec)} remaining after 10 invalid attempts`
                      : `Rate limited: ${formatLockCountdown(lockoutRemainingSec)} remaining before next attempt`}
                  </span>
                </div>
              )}

              {error && (
                <div role="alert" className="px-3 py-1.5 rounded-lg border border-rose-500/45 bg-rose-950/45 text-xs text-rose-200 wrap-break-word">
                  {error}
                </div>
              )}

              {isSetup && (
                <div className="px-3 py-1.5 rounded-lg border border-emerald-400/30 bg-emerald-950/35 text-[11px] text-emerald-200 leading-snug wrap-break-word">
                  First-run setup is open because default seeding is disabled (<span className="font-mono">SPARKVE_DEV_DEFAULT_LOGIN=0</span>). Claim your <span className="font-semibold">SuperAdmin</span> account below.
                </div>
              )}

              {status.envPasswordConfigured && !isSetup && (
                <div className="px-3 py-1.5 rounded-lg border border-indigo-400/28 bg-indigo-950/35 text-[10.5px] text-indigo-200 leading-snug wrap-break-word">
                  Host credential active in <span className="font-mono">/etc/sparkve/sparkved.env</span>. Sign in as <span className="font-mono">admin@sparkve.local</span>.
                </div>
              )}

              {isMfaStep ? (
                <div className="space-y-3">
                  <div>
                    <label htmlFor="auth-mfa-code" className="block text-xs font-medium text-slate-200 mb-1">
                      Authenticator or Recovery Code
                    </label>
                    <div className="relative">
                      <ShieldCheck className="pointer-events-none w-4 h-4 text-cyan-400 absolute left-3 top-1/2 -translate-y-1/2" aria-hidden="true" />
                      <input
                        id="auth-mfa-code"
                        type="text"
                        inputMode="text"
                        autoComplete="one-time-code"
                        autoFocus
                        required
                        maxLength={32}
                        value={mfaCode}
                        onChange={(e) => setMfaCode(e.target.value.replaceAll(/\s+/g, '').slice(0, 32))}
                        placeholder="123456 or recovery code"
                        className="w-full min-w-0 pl-9 pr-3 py-2 text-sm font-mono tracking-[0.2em] rounded-lg border border-slate-600/60 bg-[#080e1d]/90 text-white placeholder:tracking-normal placeholder:font-sans placeholder:text-xs placeholder:text-slate-400 focus:outline-none focus-visible:border-cyan-400/80 focus-visible:ring-2 focus-visible:ring-blue-500/30"
                      />
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={resetMfaStep}
                    className="w-full py-1.5 text-xs text-slate-300 hover:text-cyan-200 transition-colors cursor-pointer"
                  >
                    Back to password sign-in
                  </button>
                </div>
              ) : null}

              {!isMfaStep && isSetup && (
                <div>
                  <label htmlFor="auth-name" className="block text-xs font-medium text-slate-200 mb-1">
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
                      className="w-full min-w-0 pl-9 pr-3 py-2 text-sm rounded-lg border border-slate-600/60 bg-[#080e1d]/90 text-white placeholder:text-slate-400 focus:outline-none focus-visible:border-cyan-400/80 focus-visible:ring-2 focus-visible:ring-blue-500/30"
                    />
                  </div>
                </div>
              )}

              {!isMfaStep && (
              <div>
                <label htmlFor="auth-email" className="block text-xs font-medium text-slate-200 mb-1">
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
                    className="w-full min-w-0 pl-9 pr-3 py-2 text-sm rounded-lg border border-slate-600/60 bg-[#080e1d]/90 text-white placeholder:text-slate-400 focus:outline-none focus-visible:border-cyan-400/80 focus-visible:ring-2 focus-visible:ring-blue-500/30"
                  />
                </div>
              </div>
              )}

              {!isMfaStep && (
              <div>
                <label htmlFor="auth-password" className="block text-xs font-medium text-slate-200 mb-1">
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
                    className="w-full min-w-0 pl-9 pr-11 py-2 text-sm rounded-lg border border-slate-600/60 bg-[#080e1d]/90 text-white placeholder:text-slate-400 focus:outline-none focus-visible:border-cyan-400/80 focus-visible:ring-2 focus-visible:ring-blue-500/30"
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword((prev) => !prev)}
                    aria-label={showPassword ? 'Hide password' : 'Show password'}
                    className="absolute right-1.5 top-1/2 -translate-y-1/2 w-8 h-8 rounded-md flex items-center justify-center text-slate-400 hover:text-cyan-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/50 cursor-pointer"
                  >
                    {showPassword ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                  </button>
                </div>
              </div>
              )}

              {!isMfaStep && isSetup && (
                <div>
                  <label htmlFor="auth-confirm" className="block text-xs font-medium text-slate-200 mb-1">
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
                      className="w-full min-w-0 pl-9 pr-3 py-2 text-sm rounded-lg border border-slate-600/60 bg-[#080e1d]/90 text-white placeholder:text-slate-400 focus:outline-none focus-visible:border-cyan-400/80 focus-visible:ring-2 focus-visible:ring-blue-500/30"
                    />
                  </div>
                </div>
              )}

              {!isMfaStep && !isSetup && (
                <div className="space-y-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <div className="flex-1 min-w-0 h-12 rounded-lg border border-slate-600/60 bg-linear-to-br from-[#070f23] to-[#162446] overflow-hidden flex items-center justify-center">
                      {captchaDataUri ? (
                        <img
                          src={captchaDataUri}
                          alt="6-char case-sensitive code (ADEHMRT, bfgnpy, 23478)"
                          width={300}
                          height={54}
                          className="w-full h-full object-cover object-center select-none"
                          draggable={false}
                        />
                      ) : (
                        <span className={`text-[11px] font-mono px-3 text-center leading-tight wrap-break-word ${captchaError ? 'text-amber-300' : 'text-slate-400'}`}>
                          {captchaLoading ? 'Generating…' : captchaError || 'Challenge unavailable'}
                        </span>
                      )}
                    </div>
                    <button
                      type="button"
                      onClick={() => void loadCaptcha()}
                      disabled={captchaLoading}
                      aria-label="Refresh captcha code"
                      title="Reload 6-char CAPTCHA"
                      className="w-12 h-12 shrink-0 rounded-lg border border-slate-600/60 bg-[#0b1224] text-slate-200 hover:text-cyan-200 hover:border-cyan-400/55 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/50 disabled:opacity-50 flex items-center justify-center transition-colors cursor-pointer"
                    >
                      <RefreshCw className={`w-4 h-4 ${captchaLoading ? 'motion-safe:animate-spin' : ''}`} aria-hidden="true" />
                    </button>
                  </div>

                  <div className="relative">
                    <ShieldCheck className="pointer-events-none w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" aria-hidden="true" />
                    <input
                      id="auth-captcha"
                      type="text"
                      maxLength={expectedLength}
                      autoComplete="off"
                      autoCapitalize="none"
                      spellCheck={false}
                      required
                      disabled={isLockedOut}
                      aria-label="6-char case-sensitive code (ADEHMRT, bfgnpy, 23478)"
                      value={captchaAnswer}
                      onChange={(e) => setCaptchaAnswer(e.target.value.replaceAll(/[^A-Za-z0-9]/g, '').slice(0, expectedLength))}
                      placeholder="Enter 6-char code (case-sensitive)"
                      className="w-full min-w-0 pl-9 pr-3 py-1.5 text-sm font-mono tracking-[0.18em] rounded-lg border border-slate-600/60 bg-[#080e1d]/90 text-white placeholder:tracking-normal placeholder:font-sans placeholder:text-xs placeholder:text-slate-400 focus:outline-none focus-visible:border-cyan-400/80 focus-visible:ring-2 focus-visible:ring-blue-500/30 disabled:opacity-50"
                    />
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <label
                      title="Saves only your email/username locally. Session tokens stay in memory only."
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
                          className="peer appearance-none w-4 h-4 rounded border border-slate-500/80 bg-[#080e1d] checked:bg-linear-to-br checked:from-blue-500 checked:to-indigo-500 checked:border-blue-400 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/50 cursor-pointer"
                        />
                        <Check className="pointer-events-none w-3 h-3 text-white absolute opacity-0 peer-checked:opacity-100" strokeWidth={3} aria-hidden="true" />
                      </span>
                      <span>Remember email</span>
                    </label>
                    <span className="text-[10px] font-mono text-slate-400">
                      {captcha?.expiresAt && !captchaError
                        ? `Exp ${new Date(captcha.expiresAt).toLocaleTimeString()} · 10x = 15m lock`
                        : '6 unique chars · 10x = 15m lock'}
                    </span>
                  </div>
                  <p className="text-[10px] font-mono text-slate-300 text-center flex flex-wrap items-center justify-center gap-x-2 gap-y-0.5 leading-tight">
                    <span>Case-sensitive</span>
                    <span className="text-slate-400" aria-hidden="true">·</span>
                    <span>2 CAPS · 2 lower · 2 digit</span>
                    <span className="text-slate-400" aria-hidden="true">·</span>
                    <span className="text-slate-400">ADEHMRT · bfgnpy · 23478</span>
                  </p>
                </div>
              )}

              <button
                type="submit"
                disabled={submitting || isLockedOut || (isMfaStep && mfaExpiresInSec <= 0) || (!isSetup && !isMfaStep && (captchaLoading || !captcha))}
                className="w-full h-10 px-4 text-sm font-semibold rounded-lg bg-linear-to-r from-blue-600 via-indigo-600 to-cyan-500 hover:from-blue-500 hover:via-indigo-500 hover:to-cyan-400 text-white shadow-[0_10px_28px_-12px_rgba(37,99,235,0.9)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-300 disabled:opacity-50 transition-all inline-flex items-center justify-center gap-2 cursor-pointer"
              >
                <span>
                  {isLockedOut
                    ? `Locked (${formatLockCountdown(lockoutRemainingSec)})`
                    : submitting
                      ? isSetup
                        ? 'Creating Admin Account…'
                        : isMfaStep
                          ? 'Verifying Code…'
                          : 'Signing In…'
                      : isSetup
                        ? 'Claim SuperAdmin Account'
                        : isMfaStep
                          ? 'Verify & Sign In'
                          : 'Sign In'}
                </span>
                {!isLockedOut && !submitting && <ArrowRight className="w-4 h-4" aria-hidden="true" />}
              </button>
            </form>

            {helpPanel !== 'none' && (
              <div id="auth-help-panel" className="mt-4 rounded-xl border border-indigo-400/25 bg-[#080f1f]/95 p-3 text-[11px] text-slate-300 space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 font-semibold text-cyan-200">
                    {helpPanel === 'forgot' ? <Terminal className="w-3.5 h-3.5" aria-hidden="true" /> : <HelpCircle className="w-3.5 h-3.5" aria-hidden="true" />}
                    {helpPanel === 'forgot' ? 'Host Recovery Guide' : 'Operator Support'}
                  </span>
                  <button
                    type="button"
                    onClick={() => setHelpPanel('none')}
                    aria-label="Close recovery guide"
                    className="min-w-6 min-h-6 p-1.5 inline-flex items-center justify-center rounded text-slate-400 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-400/50 cursor-pointer"
                  >
                    <X className="w-3.5 h-3.5" />
                  </button>
                </div>
                {helpPanel === 'forgot' ? (
                  <>
                    <p className="leading-relaxed">
                      Default fresh-install login is <span className="font-mono text-slate-200">admin@sparkve.local</span> / <span className="font-mono text-cyan-200">sparkve-admin</span>. Rotate it after sign-in, or inspect an explicit override over SSH:
                    </p>
                    <pre className="rounded-lg bg-[#040812] border border-slate-700/70 px-2.5 py-2 font-mono text-[10px] text-cyan-200 whitespace-pre-wrap break-all select-all">
                      sudo grep &apos;^SPARKVE_ADMIN_PASSWORD=&apos; /etc/sparkve/sparkved.env
                    </pre>
                  </>
                ) : (
                  <p className="leading-relaxed">
                    Check daemon health via <span className="font-mono text-cyan-200">journalctl -u sparkved</span> or consult <span className="font-mono text-slate-200">docs/manual/03-first-login-iam-and-mfa.md</span> for IAM, TOTP MFA, and SSO configuration.
                  </p>
                )}
              </div>
            )}

            <div className="mt-3 pt-2.5 border-t border-slate-700/50 grid grid-cols-2 items-center text-xs text-slate-300/85">
              <button
                type="button"
                aria-expanded={helpPanel === 'forgot'}
                aria-controls={helpPanel === 'forgot' ? 'auth-help-panel' : undefined}
                onClick={() => setHelpPanel((p) => (p === 'forgot' ? 'none' : 'forgot'))}
                className="py-1 text-center border-r border-slate-700/60 hover:text-cyan-200 transition-colors cursor-pointer"
              >
                Forgot Password?
              </button>
              <button
                type="button"
                aria-expanded={helpPanel === 'support'}
                aria-controls={helpPanel === 'support' ? 'auth-help-panel' : undefined}
                onClick={() => setHelpPanel((p) => (p === 'support' ? 'none' : 'support'))}
                className="py-1 text-center hover:text-cyan-200 transition-colors cursor-pointer"
              >
                Contact IT Support
              </button>
            </div>
          </div>
        </section>
      </main>
      </div>

      <AuthFooter />
    </div>
  );
}
