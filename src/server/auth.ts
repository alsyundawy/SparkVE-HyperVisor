import { createHash, randomBytes, scrypt, timingSafeEqual } from 'node:crypto';
import { promisify } from 'node:util';

const scryptAsync = promisify(scrypt);
const SCRYPT_KEY_LEN = 64;

export interface PasswordHash {
  saltHex: string;
  hashHex: string;
}

export function validatePasswordStrength(password: string): string | null {
  if (typeof password !== 'string' || password.length < 10) {
    return 'Password must be at least 10 characters long.';
  }
  if (password.length > 256) {
    return 'Password exceeds maximum length of 256 characters.';
  }
  return null;
}

export async function hashPassword(password: string): Promise<PasswordHash> {
  const salt = randomBytes(16);
  const derived = (await scryptAsync(password, salt, SCRYPT_KEY_LEN)) as Buffer;
  return {
    saltHex: salt.toString('hex'),
    hashHex: derived.toString('hex'),
  };
}

export async function verifyPassword(
  password: string,
  saltHex: string,
  expectedHashHex: string,
): Promise<boolean> {
  if (!password || !saltHex || !expectedHashHex) return false;
  try {
    const salt = Buffer.from(saltHex, 'hex');
    const expected = Buffer.from(expectedHashHex, 'hex');
    if (salt.length < 8 || expected.length !== SCRYPT_KEY_LEN) return false;
    const derived = (await scryptAsync(password, salt, SCRYPT_KEY_LEN)) as Buffer;
    return timingSafeEqual(derived, expected);
  } catch {
    return false;
  }
}

export function generateOpaqueToken(prefix = 'svk'): { raw: string; hash: string; displayPrefix: string } {
  const secret = randomBytes(32).toString('base64url');
  const raw = `${prefix}_${secret}`;
  return {
    raw,
    hash: hashToken(raw),
    displayPrefix: `${prefix}_${secret.slice(0, 6)}…`,
  };
}

export function hashToken(rawToken: string): string {
  return createHash('sha256').update(rawToken, 'utf8').digest('hex');
}

export function extractBearerToken(authorizationHeader: string | undefined): string | null {
  if (!authorizationHeader) return null;
  const parts = authorizationHeader.trim().split(/\s+/);
  if (parts.length !== 2 || parts[0].toLowerCase() !== 'bearer') return null;
  const token = parts[1].trim();
  if (token.length < 16 || token.length > 512) return null;
  return token;
}

export function safeCompareStrings(a: string, b: string): boolean {
  const bufA = Buffer.from(a, 'utf8');
  const bufB = Buffer.from(b, 'utf8');
  const len = Math.max(bufA.length, bufB.length, 1);
  const padA = Buffer.alloc(len);
  const padB = Buffer.alloc(len);
  bufA.copy(padA);
  bufB.copy(padB);
  const equalBytes = timingSafeEqual(padA, padB);
  const equalLen = bufA.length === bufB.length;
  return equalBytes && equalLen;
}

/**
 * Sliding-window in-memory rate limiter to deter credential stuffing on login/setup endpoints.
 */
export class LoginRateLimiter {
  private readonly attempts = new Map<string, number[]>();
  private readonly maxAttempts: number;
  private readonly windowMs: number;
  private readonly maxKeys: number;

  constructor(maxAttempts = 10, windowMs = 60_000, maxKeys = 10_000) {
    this.maxAttempts = maxAttempts;
    this.windowMs = windowMs;
    this.maxKeys = maxKeys;
  }

  private pruneExpired(nowMs: number): void {
    const cutoff = nowMs - this.windowMs;
    for (const [k, list] of this.attempts.entries()) {
      const kept = list.filter((ts) => ts > cutoff);
      if (kept.length === 0) {
        this.attempts.delete(k);
      } else if (kept.length !== list.length) {
        this.attempts.set(k, kept);
      }
    }
    while (this.attempts.size > this.maxKeys) {
      // Prefer evicting the least-severe key so churn cannot displace active lockouts.
      let evictKey: string | undefined;
      let evictScore = Number.POSITIVE_INFINITY;
      for (const [k, list] of this.attempts.entries()) {
        const isLocked = list.length >= this.maxAttempts ? 1 : 0;
        const score = isLocked * 1_000_000 + list.length;
        if (score < evictScore) {
          evictScore = score;
          evictKey = k;
          if (evictScore === 1) break;
        }
      }
      if (evictKey === undefined) break;
      this.attempts.delete(evictKey);
    }
  }

  public check(key: string, nowMs = Date.now()): { allowed: boolean; retryAfterSec: number } {
    this.pruneExpired(nowMs);
    const cutoff = nowMs - this.windowMs;
    const recent = (this.attempts.get(key) ?? []).filter((ts) => ts > cutoff);
    if (recent.length >= this.maxAttempts) {
      const oldest = recent[0];
      const retryAfterSec = Math.max(1, Math.ceil((oldest + this.windowMs - nowMs) / 1000));
      this.attempts.set(key, recent);
      return { allowed: false, retryAfterSec };
    }
    if (recent.length > 0) {
      this.attempts.set(key, recent);
    }
    return { allowed: true, retryAfterSec: 0 };
  }

  public recordFailure(key: string, nowMs = Date.now()): void {
    this.pruneExpired(nowMs);
    const cutoff = nowMs - this.windowMs;
    const recent = (this.attempts.get(key) ?? []).filter((ts) => ts > cutoff);
    recent.push(nowMs);
    this.attempts.set(key, recent);
    if (this.attempts.size > this.maxKeys) {
      this.pruneExpired(nowMs);
    }
  }

  public remainingAttempts(key: string, nowMs = Date.now()): number {
    this.pruneExpired(nowMs);
    const cutoff = nowMs - this.windowMs;
    const recent = (this.attempts.get(key) ?? []).filter((ts) => ts > cutoff);
    return Math.max(0, this.maxAttempts - recent.length);
  }

  public clear(key: string): void {
    this.attempts.delete(key);
  }
}
