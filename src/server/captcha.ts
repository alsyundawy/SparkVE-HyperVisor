import { randomBytes, randomInt, timingSafeEqual } from 'node:crypto';

// 23 unambiguous glyphs: zero lookalikes (0/O/o, 1/I/i/l/L, 2/Z/z, 5/S/s, 8/B, g/q/9)
// and distinct uppercase vs lowercase vector stroke silhouettes.
export const CAPTCHA_UPPER = 'ADEFHMNRT';
export const CAPTCHA_LOWER = 'adefhmnrt';
export const CAPTCHA_DIGITS = '34679';
export const CAPTCHA_ALPHABET = `${CAPTCHA_UPPER}${CAPTCHA_LOWER}${CAPTCHA_DIGITS}`;
export const CAPTCHA_CODE_LENGTH = 6;
const DEFAULT_TTL_MS = 5 * 60 * 1000;
const DEFAULT_MAX_ENTRIES = 4096;

const GLYPH_COLORS = ['#38bdf8', '#34d399', '#fbbf24', '#f472b6', '#a78bfa', '#fb7185', '#60a5fa', '#4ade80'];

// Vector stroke paths in a 10x16 coordinate box for all 23 unambiguous glyphs.
// Uppercase occupies full cap height (y=1..15); lowercase uses distinct shapes and x-height (y=6..15).
const GLYPH_VECTOR_PATHS: Record<string, string> = {
  // Uppercase (9)
  A: 'M1 15 L5 1 L9 15 M2.6 10.5 L7.4 10.5',
  D: 'M1.5 1 L1.5 15 L5 15 C9 15 9.5 11.5 9.5 8 C9.5 4.5 9 1 5 1 Z',
  E: 'M9 1 L1.5 1 L1.5 15 L9 15 M1.5 8 L7.2 8',
  F: 'M9 1 L1.5 1 L1.5 15 M1.5 8 L7.2 8',
  H: 'M1.5 1 L1.5 15 M8.5 1 L8.5 15 M1.5 8 L8.5 8',
  M: 'M1 15 L1 1 L5 9.5 L9 1 L9 15',
  N: 'M1.5 15 L1.5 1 L8.5 15 L8.5 1',
  R: 'M1.5 15 L1.5 1 L6 1 C9 1 9 8 6 8 L1.5 8 M5.2 8 L9 15',
  T: 'M0.8 1 L9.2 1 M5 1 L5 15',
  // Lowercase (9)
  a: 'M2 7.5 C3.5 5.5 8 5.5 8 8.5 L8 15 M8 10.2 C4.5 10 1.5 10.5 1.5 12.8 C1.5 15 4.5 15.6 8 13.5',
  d: 'M8.5 1 L8.5 15 M8.5 9 C6.5 5.5 1.5 6 1.5 10.5 C1.5 15 6.5 15.5 8.5 12',
  e: 'M1.8 10.2 L8.5 10.2 C8.5 6.2 2 5.5 1.8 10.2 C1.8 15 6.5 15.8 8.4 13.2',
  f: 'M8.2 2.2 C6.5 0.5 4.5 1.2 4.5 4 L4.5 15 M1.8 7.5 L7.4 7.5',
  h: 'M1.8 1 L1.8 15 M1.8 9.2 C3.5 5.8 8.2 6 8.2 9.5 L8.2 15',
  m: 'M1 15 L1 6.5 M1 9.2 C2 5.8 5 5.8 5 9 L5 15 M5 9.2 C6 5.8 9 5.8 9 9 L9 15',
  n: 'M1.8 15 L1.8 6.5 M1.8 9.5 C3.5 5.8 8.2 6 8.2 9.5 L8.2 15',
  r: 'M2.2 15 L2.2 6.5 M2.2 9.8 C3.6 6.2 6.5 5.8 8.4 7.2',
  t: 'M4.6 2.5 L4.6 12.8 C4.6 15 6.5 15.6 8.2 14.4 M1.8 6.8 L7.8 6.8',
  // Digits (5)
  '3': 'M1.5 3 C2.5 0.5 8.5 0.5 8.5 4.2 C8.5 7 6 7.8 4.2 7.8 C6.8 7.8 9 9.2 9 12 C9 15.8 2.5 16 1.2 13',
  '4': 'M7.2 15 L7.2 1 L1 10.5 L9.4 10.5',
  '6': 'M8.2 2.2 C6 0.2 1.5 1.5 1.5 8.5 C1.5 14 3.5 15.5 5.5 15.5 C8.5 15.5 9.2 12.5 9 10.2 C8.8 7.5 3.5 6.8 1.5 9',
  '7': 'M1.2 1.2 L9 1.2 L3.8 15',
  '9': 'M8.5 6.5 C8.5 10 2 10 1.5 5.5 C1 1.5 4 0.8 5.5 1 C8.5 1.3 8.8 5 8.5 9 C8.2 13.8 5.5 15.8 2 14.5',
};

interface CaptchaEntry {
  answer: string;
  expiresAtMs: number;
}

export interface CaptchaChallenge {
  captchaId: string;
  svg: string;
  length: number;
  expiresAt: string;
}

/**
 * Generates a 6-character challenge containing exactly 2 uppercase, 2 lowercase,
 * and 2 digit characters shuffled using CSPRNG Fisher-Yates.
 */
export function generateCaptchaCode(): string {
  const chars: string[] = [
    CAPTCHA_UPPER[randomInt(0, CAPTCHA_UPPER.length)],
    CAPTCHA_UPPER[randomInt(0, CAPTCHA_UPPER.length)],
    CAPTCHA_LOWER[randomInt(0, CAPTCHA_LOWER.length)],
    CAPTCHA_LOWER[randomInt(0, CAPTCHA_LOWER.length)],
    CAPTCHA_DIGITS[randomInt(0, CAPTCHA_DIGITS.length)],
    CAPTCHA_DIGITS[randomInt(0, CAPTCHA_DIGITS.length)],
  ];
  for (let i = chars.length - 1; i > 0; i--) {
    const j = randomInt(0, i + 1);
    const tmp = chars[i];
    chars[i] = chars[j];
    chars[j] = tmp;
  }
  return chars.join('');
}

export class CaptchaStore {
  private readonly entries = new Map<string, CaptchaEntry>();
  private readonly ttlMs: number;
  private readonly maxEntries: number;

  constructor(ttlMs = DEFAULT_TTL_MS, maxEntries = DEFAULT_MAX_ENTRIES) {
    this.ttlMs = ttlMs;
    this.maxEntries = maxEntries;
  }

  public generate(nowMs = Date.now()): CaptchaChallenge {
    this.prune(nowMs);
    if (this.entries.size >= this.maxEntries) {
      const oldest = this.entries.keys().next().value;
      if (oldest !== undefined) this.entries.delete(oldest);
    }

    const code = generateCaptchaCode();
    const id = randomBytes(16).toString('hex');
    const expiresAtMs = nowMs + this.ttlMs;
    this.entries.set(id, { answer: code, expiresAtMs });

    return {
      captchaId: id,
      svg: renderSvg(code),
      length: CAPTCHA_CODE_LENGTH,
      expiresAt: new Date(expiresAtMs).toISOString(),
    };
  }

  /**
   * Case-sensitive, constant-time, single-use verification.
   * Always consumes the challenge entry regardless of outcome.
   */
  public verify(captchaId: string, candidate: string, nowMs = Date.now()): boolean {
    const id = captchaId.trim();
    const guess = candidate.trim();
    if (!id || guess.length !== CAPTCHA_CODE_LENGTH) {
      if (id) this.entries.delete(id);
      return false;
    }
    const entry = this.entries.get(id);
    // Single-use: always consume the challenge regardless of outcome.
    this.entries.delete(id);
    if (!entry || nowMs > entry.expiresAtMs) return false;
    const a = Buffer.from(entry.answer, 'utf8');
    const b = Buffer.from(guess, 'utf8');
    return a.length === b.length && timingSafeEqual(a, b);
  }

  private prune(nowMs: number): void {
    for (const [k, v] of this.entries.entries()) {
      if (nowMs > v.expiresAtMs) {
        this.entries.delete(k);
      }
    }
  }
}

function renderSvg(code: string): string {
  const curves: string[] = [];
  for (let i = 0; i < 4; i++) {
    const color = GLYPH_COLORS[randomInt(0, GLYPH_COLORS.length)];
    const y0 = randomInt(10, 54);
    const y1 = randomInt(8, 56);
    const y2 = randomInt(8, 56);
    const y3 = randomInt(10, 54);
    curves.push(
      `<path d="M 8 ${y0} C ${randomInt(40, 90)} ${y1} ${randomInt(140, 190)} ${y2} 232 ${y3}" fill="none" stroke="${color}" stroke-width="1.4" stroke-opacity="0.34"/>`,
    );
  }
  const dots: string[] = [];
  for (let i = 0; i < 14; i++) {
    const color = GLYPH_COLORS[randomInt(0, GLYPH_COLORS.length)];
    dots.push(
      `<circle cx="${randomInt(10, 230)}" cy="${randomInt(8, 56)}" r="${randomInt(1, 3)}" fill="${color}" fill-opacity="0.22"/>`,
    );
  }
  const startX = 35;
  const step = 34;
  const chars: string[] = [];
  for (let i = 0; i < code.length; i++) {
    const ch = code[i];
    const d = GLYPH_VECTOR_PATHS[ch];
    if (!d) continue;
    const jitteredD = d.replace(/-?\d+(?:\.\d+)?/g, (tok) =>
      (Number(tok) + randomInt(-3, 4) / 10).toFixed(1),
    );
    const gx = startX + i * step + randomInt(-2, 3);
    const gy = 32 + randomInt(-3, 4);
    const rot = randomInt(-15, 16);
    const scale = (randomInt(145, 169) / 100).toFixed(2);
    const sw = (randomInt(15, 20) / 10).toFixed(1);
    const color = GLYPH_COLORS[randomInt(0, GLYPH_COLORS.length)];
    chars.push(
      `<g transform="translate(${gx} ${gy}) rotate(${rot}) scale(${scale}) translate(-5 -8)"><path d="${jitteredD}" fill="none" stroke="${color}" stroke-width="${sw}" stroke-linecap="round" stroke-linejoin="round"/></g>`,
    );
  }
  return (
    '<svg xmlns="http://www.w3.org/2000/svg" width="240" height="64" viewBox="0 0 240 64" role="img" aria-label="CAPTCHA image">' +
    '<defs><linearGradient id="sparkve-cap-bg" x1="0" y1="0" x2="1" y2="1">' +
    '<stop offset="0%" stop-color="#0b1220"/><stop offset="55%" stop-color="#142338"/><stop offset="100%" stop-color="#1e293b"/>' +
    '</linearGradient></defs>' +
    '<rect x="1" y="1" width="238" height="62" rx="8" fill="url(#sparkve-cap-bg)" stroke="#334155" stroke-width="1.5"/>' +
    curves.join('') +
    dots.join('') +
    chars.join('') +
    '</svg>'
  );
}
