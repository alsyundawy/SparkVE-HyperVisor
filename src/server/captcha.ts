import { randomBytes, randomInt, timingSafeEqual } from 'node:crypto';

// 18 disjoint, non-similar characters:
// - Upper (7) and Lower (6) share zero base letters (eliminating A/a, D/d, E/e, H/h, M/m, R/r, T/t confusion).
// - Digits (5) omit 0/O, 1/I/l, 5/S, 6/b/G, 9/g/q.
// - Zero duplicate characters are permitted within any generated challenge.
export const CAPTCHA_UPPER = 'ADEHMRT';
export const CAPTCHA_LOWER = 'bfgnpy';
export const CAPTCHA_DIGITS = '23478';
export const CAPTCHA_ALPHABET = `${CAPTCHA_UPPER}${CAPTCHA_LOWER}${CAPTCHA_DIGITS}`;
export const CAPTCHA_CODE_LENGTH = 6;
const DEFAULT_TTL_MS = 5 * 60 * 1000;
const DEFAULT_MAX_ENTRIES = 4096;

const BRIGHT_GLYPH_PALETTE = [
  '#ff5570', // bright red
  '#ff66d9', // bright pink
  '#4da3ff', // bright blue
  '#ffe63b', // bright yellow
  '#c47dff', // bright purple
  '#33f0ff', // bright cyan
];

const GLYPH_VECTOR_PATHS: Record<string, string> = {
  // Uppercase (7) — full cap-height y=1..13
  A: 'M1 13 L5 1 L9 13 M2.6 9.2 L7.4 9.2',
  D: 'M1.5 1 L1.5 13 L4.8 13 C8.8 13 9.2 10 9.2 7 C9.2 4 8.8 1 4.8 1 Z',
  E: 'M8.8 1 L1.5 1 L1.5 13 L8.8 13 M1.5 7 L7.2 7',
  H: 'M1.5 1 L1.5 13 M8.5 1 L8.5 13 M1.5 7 L8.5 7',
  M: 'M1 13 L1 1 L5 8.5 L9 1 L9 13',
  R: 'M1.5 13 L1.5 1 L5.8 1 C8.8 1 8.8 7 5.8 7 L1.5 7 M5.2 7 L9 13',
  T: 'M0.8 1 L9.2 1 M5 1 L5 13',
  // Lowercase (6) — disjoint base letters, clear x-height / ascender / descender
  b: 'M2 1 L2 13 M2 8 C3.6 5.2 8.4 5.5 8.4 9.2 C8.4 12.8 3.6 13.6 2 11.4',
  f: 'M7.8 2.2 C6.2 0.4 4.2 1.2 4.2 4.2 L4.2 13 M1.8 6.4 L7.2 6.4',
  g: 'M8 6.2 L8 12.8 C8 16.4 3.4 17 1.8 15.2 M8 7.8 C6.4 5.2 1.8 5.6 1.8 9 C1.8 12.2 6.4 12.6 8 10.6',
  n: 'M1.8 13 L1.8 5.8 M1.8 8.4 C3.4 5.2 8.2 5.4 8.2 8.6 L8.2 13',
  p: 'M2 5.8 L2 16.5 M2 7.8 C3.6 5.2 8.4 5.6 8.4 9 C8.4 12.4 3.6 12.8 2 10.6',
  y: 'M1.8 5.8 L5 12 M8.4 5.8 L3.2 16.5',
  // Digits (5) — unmistakable shapes (zero 0/1/5/6/9; crossed '7')
  '2': 'M1.6 3.8 C2.4 0.8 8.4 0.8 8.4 4 C8.4 7 1.6 10.2 1.4 13 L9 13',
  '3': 'M1.8 2.8 C2.8 0.6 8.2 0.6 8.2 3.8 C8.2 6 6.2 6.8 4.4 6.8 C6.8 6.8 8.6 8 8.6 10.4 C8.6 13.6 2.6 13.8 1.5 11.4',
  '4': 'M7.2 13 L7.2 1 L1.2 9.4 L9.2 9.4',
  '7': 'M1.4 1.2 L9 1.2 L3.8 13 M3.2 7.2 L7.6 7.2',
  '8': 'M5 6.6 C2.2 6.4 2.2 1 5 1 C7.8 1 7.8 6.4 5 6.6 C1.6 6.8 1.6 13 5 13 C8.4 13 8.4 6.8 5 6.6 Z',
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

function pickUniqueFrom(alphabet: string, used: Set<string>, count: number): string[] {
  const pool = [...alphabet].filter((ch) => !used.has(ch) && !used.has(ch.toLowerCase()));
  if (pool.length < count) {
    throw new Error(`Insufficient unique characters in CAPTCHA pool (need ${count}, have ${pool.length})`);
  }
  const picked: string[] = [];
  for (let i = 0; i < count; i++) {
    const pos = randomInt(0, pool.length);
    const ch = pool[pos];
    used.add(ch);
    used.add(ch.toLowerCase());
    picked.push(ch);
    pool[pos] = pool[pool.length - 1];
    pool.pop();
  }
  return picked;
}

/**
 * Generates a 6-character challenge containing 2 unique uppercase, 2 unique lowercase,
 * and 2 unique digit characters (zero duplicates, zero case-pair collisions) shuffled via CSPRNG Fisher-Yates.
 */
export function generateCaptchaCode(): string {
  const used = new Set<string>();
  const chars: string[] = [
    ...pickUniqueFrom(CAPTCHA_UPPER, used, 2),
    ...pickUniqueFrom(CAPTCHA_LOWER, used, 2),
    ...pickUniqueFrom(CAPTCHA_DIGITS, used, 2),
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

function shuffledGlyphPalette(): string[] {
  const palette = [...BRIGHT_GLYPH_PALETTE];
  for (let i = palette.length - 1; i > 0; i--) {
    const j = randomInt(0, i + 1);
    const tmp = palette[i];
    palette[i] = palette[j];
    palette[j] = tmp;
  }
  return palette;
}

function renderSvg(code: string): string {
  const width = 300;
  const height = 54;
  const colors = shuffledGlyphPalette();
  const orb1X = randomInt(44, 130);
  const orb2X = randomInt(170, 260);
  const wavePhase = randomInt(0, 18);
  const grid: string[] = [];
  for (let x = 14; x < width; x += 20) {
    for (let y = 10; y < height; y += 18) {
      grid.push(`<circle cx="${x}" cy="${y}" r="0.8" fill="#93c5fd" fill-opacity="0.18"/>`);
    }
  }
  const waves =
    `<path d="M0 ${23 + (wavePhase % 6)} Q75 ${9 + (wavePhase % 8)} 150 27 T300 ${21 + (wavePhase % 7)}" fill="none" stroke="#60a5fa" stroke-width="1.2" stroke-opacity="0.24"/>` +
    `<path d="M0 ${35 - (wavePhase % 5)} Q85 ${45 - (wavePhase % 7)} 170 31 T300 ${37 - (wavePhase % 6)}" fill="none" stroke="#22d3ee" stroke-width="1.1" stroke-opacity="0.22"/>`;

  const dots: string[] = [];
  for (let i = 0; i < 16; i++) {
    dots.push(
      `<circle cx="${randomInt(10, width - 9)}" cy="${randomInt(8, height - 7)}" r="${randomInt(1, 3) * 0.7}" fill="#bae6fd" fill-opacity="0.22"/>`,
    );
  }
  const startX = 48;
  const step = 41;
  const chars: string[] = [];
  for (let i = 0; i < code.length; i++) {
    const ch = code[i];
    const d = GLYPH_VECTOR_PATHS[ch];
    if (!d) continue;
    const gx = startX + i * step + randomInt(-3, 4);
    const maxY = ch === 'g' || ch === 'p' || ch === 'y' ? 1 : 4;
    const gy = 27 + randomInt(-4, maxY);
    const tilt = randomInt(-10, 11);
    const fg = colors[i % colors.length];
    chars.push(
      `<g transform="translate(${gx} ${gy}) rotate(${tilt}) scale(1.9) translate(-5 -8.5)">` +
        `<path d="${d}" fill="none" stroke="#020617" stroke-opacity="0.58" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round" transform="translate(0.5 0.7)"/>` +
        `<path d="${d}" fill="none" stroke="${fg}" stroke-width="3.0" stroke-linecap="round" stroke-linejoin="round"/>` +
        `</g>`,
    );
  }
  return (
    '<svg xmlns="http://www.w3.org/2000/svg" width="300" height="54" viewBox="0 0 300 54" role="img" aria-label="CAPTCHA image">' +
    '<defs>' +
    '<linearGradient id="sparkve-cap-bg" x1="0" y1="0" x2="1" y2="1">' +
    '<stop offset="0%" stop-color="#070f23"/><stop offset="100%" stop-color="#162446"/>' +
    '</linearGradient>' +
    `<radialGradient id="sparkve-cap-o1" cx="${orb1X}" cy="24" r="95" gradientUnits="userSpaceOnUse"><stop offset="0%" stop-color="#3b82f6" stop-opacity="0.30"/><stop offset="100%" stop-color="#3b82f6" stop-opacity="0"/></radialGradient>` +
    `<radialGradient id="sparkve-cap-o2" cx="${orb2X}" cy="32" r="90" gradientUnits="userSpaceOnUse"><stop offset="0%" stop-color="#ec4899" stop-opacity="0.18"/><stop offset="100%" stop-color="#ec4899" stop-opacity="0"/></radialGradient>` +
    '</defs>' +
    '<rect x="0" y="0" width="300" height="54" fill="url(#sparkve-cap-bg)"/>' +
    '<rect x="0" y="0" width="300" height="54" fill="url(#sparkve-cap-o1)"/>' +
    '<rect x="0" y="0" width="300" height="54" fill="url(#sparkve-cap-o2)"/>' +
    grid.join('') +
    waves +
    dots.join('') +
    chars.join('') +
    '</svg>'
  );
}
