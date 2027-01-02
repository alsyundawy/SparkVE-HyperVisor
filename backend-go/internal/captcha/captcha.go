// Package captcha implements a pure-Go, single-use, offline CSPRNG SVG CAPTCHA store
// with an 18-character disjoint, non-similar mixed-case + digits alphabet, zero duplicate
// characters per challenge, crisp high-contrast vector glyphs, and constant-time verification.
package captcha

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"
)

const (
	// UpperAlphabet contains 7 bold, unambiguous uppercase letters (zero shared base letters with LowerAlphabet).
	UpperAlphabet = "ADEHMRT"

	// LowerAlphabet contains 6 distinct lowercase letters (zero shared base letters with UpperAlphabet).
	LowerAlphabet = "bfgnpy"

	// DigitAlphabet contains 5 unmistakable digits (zero 0/O, 1/I/l, 5/S, 6/b/G, 9/g/q confusion).
	DigitAlphabet = "23478"

	// Alphabet combines all 18 disjoint, non-similar characters.
	Alphabet = UpperAlphabet + LowerAlphabet + DigitAlphabet

	// CodeLength is the number of unique characters generated for each CAPTCHA challenge.
	CodeLength = 6

	// DefaultTTL is the default lifetime of a generated challenge.
	DefaultTTL = 5 * time.Minute

	// DefaultMaxEntries caps the number of active challenges held in memory.
	DefaultMaxEntries = 4096

	// High-contrast, class-distinct colors (WCAG AAA on #0b1324 dark plate).
	colorUpper = "#f1f5f9" // crisp white-ice for uppercase
	colorLower = "#67e8f9" // crisp sky-cyan for lowercase
	colorDigit = "#fcd34d" // crisp warm amber for digits
)

var (
	// Vector stroke paths in a 10x17 coordinate box for all 18 disjoint Alphabet glyphs.
	// Rendering vector <path> strokes eliminates plaintext <text> extraction from SVG XML.
	// Crossed '7' prevents confusion with 'T' or '1'; descenders (g, p, y) extend cleanly below baseline y=13.
	glyphVectorPaths = map[byte]string{
		// Uppercase (7) — full cap-height y=1..13
		'A': "M1 13 L5 1 L9 13 M2.6 9.2 L7.4 9.2",
		'D': "M1.5 1 L1.5 13 L4.8 13 C8.8 13 9.2 10 9.2 7 C9.2 4 8.8 1 4.8 1 Z",
		'E': "M8.8 1 L1.5 1 L1.5 13 L8.8 13 M1.5 7 L7.2 7",
		'H': "M1.5 1 L1.5 13 M8.5 1 L8.5 13 M1.5 7 L8.5 7",
		'M': "M1 13 L1 1 L5 8.5 L9 1 L9 13",
		'R': "M1.5 13 L1.5 1 L5.8 1 C8.8 1 8.8 7 5.8 7 L1.5 7 M5.2 7 L9 13",
		'T': "M0.8 1 L9.2 1 M5 1 L5 13",
		// Lowercase (6) — disjoint base letters, clear x-height / ascender / descender
		'b': "M2 1 L2 13 M2 8 C3.6 5.2 8.4 5.5 8.4 9.2 C8.4 12.8 3.6 13.6 2 11.4",
		'f': "M7.8 2.2 C6.2 0.4 4.2 1.2 4.2 4.2 L4.2 13 M1.8 6.4 L7.2 6.4",
		'g': "M8 6.2 L8 12.8 C8 16.4 3.4 17 1.8 15.2 M8 7.8 C6.4 5.2 1.8 5.6 1.8 9 C1.8 12.2 6.4 12.6 8 10.6",
		'n': "M1.8 13 L1.8 5.8 M1.8 8.4 C3.4 5.2 8.2 5.4 8.2 8.6 L8.2 13",
		'p': "M2 5.8 L2 16.5 M2 7.8 C3.6 5.2 8.4 5.6 8.4 9 C8.4 12.4 3.6 12.8 2 10.6",
		'y': "M1.8 5.8 L5 12 M8.4 5.8 L3.2 16.5",
		// Digits (5) — unmistakable shapes (zero 0/1/5/6/9)
		'2': "M1.6 3.8 C2.4 0.8 8.4 0.8 8.4 4 C8.4 7 1.6 10.2 1.4 13 L9 13",
		'3': "M1.8 2.8 C2.8 0.6 8.2 0.6 8.2 3.8 C8.2 6 6.2 6.8 4.4 6.8 C6.8 6.8 8.6 8 8.6 10.4 C8.6 13.6 2.6 13.8 1.5 11.4",
		'4': "M7.2 13 L7.2 1 L1.2 9.4 L9.2 9.4",
		'7': "M1.4 1.2 L9 1.2 L3.8 13 M3.2 7.2 L7.6 7.2",
		'8': "M5 6.6 C2.2 6.4 2.2 1 5 1 C7.8 1 7.8 6.4 5 6.6 C1.6 6.8 1.6 13 5 13 C8.4 13 8.4 6.8 5 6.6 Z",
	}
)

// Challenge represents a rendered CAPTCHA challenge returned to clients.
// The expected answer is intentionally excluded from this type and never serialized.
type Challenge struct {
	ID        string    `json:"id"`
	SVG       string    `json:"svg"`
	Length    int       `json:"length"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type entry struct {
	answer    string
	createdAt time.Time
	expiresAt time.Time
}

// Store manages expiring, single-use CAPTCHA challenges in a concurrency-safe map.
type Store struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	entries    map[string]entry
}

// NewStore creates a CAPTCHA store with safe defaults when ttl or maxEntries are <= 0.
func NewStore(ttl time.Duration, maxEntries int) *Store {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	if maxEntries <= 0 {
		maxEntries = DefaultMaxEntries
	}
	return &Store{
		ttl:        ttl,
		maxEntries: maxEntries,
		now:        time.Now,
		entries:    make(map[string]entry),
	}
}

// Create generates a new 6-character case-sensitive CSPRNG challenge with unique,
// non-similar characters rendered as crisp, high-contrast vector glyphs.
func (s *Store) Create() (Challenge, error) {
	id, err := randomHex(16)
	if err != nil {
		return Challenge{}, fmt.Errorf("generate captcha id: %w", err)
	}
	code, err := randomCode(CodeLength)
	if err != nil {
		return Challenge{}, fmt.Errorf("generate captcha code: %w", err)
	}
	svg, err := renderSVG(code)
	if err != nil {
		return Challenge{}, fmt.Errorf("render captcha svg: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	s.evictExpiredLocked(now)
	for len(s.entries) >= s.maxEntries {
		s.evictOldestLocked()
	}

	exp := now.Add(s.ttl)
	s.entries[id] = entry{
		answer:    code,
		createdAt: now,
		expiresAt: exp,
	}

	return Challenge{
		ID:        id,
		SVG:       svg,
		Length:    CodeLength,
		ExpiresAt: exp,
	}, nil
}

// Verify consumes a challenge ID and compares the trimmed answer in constant time (case-sensitive).
// Every lookup deletes the challenge entry so replay attempts always fail.
func (s *Store) Verify(id, answer string) bool {
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return false
	}

	s.mu.Lock()
	item, exists := s.entries[trimmedID]
	if exists {
		delete(s.entries, trimmedID)
	}
	now := s.now().UTC()
	s.mu.Unlock()

	if !exists || now.After(item.expiresAt) {
		return false
	}
	trimmed := strings.TrimSpace(answer)
	if trimmed == "" || len(trimmed) != len(item.answer) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(trimmed), []byte(item.answer)) == 1
}

func (s *Store) evictExpiredLocked(now time.Time) {
	for id, item := range s.entries {
		if now.After(item.expiresAt) {
			delete(s.entries, id)
		}
	}
}

func (s *Store) evictOldestLocked() {
	var oldestID string
	var oldest entry
	first := true
	for id, item := range s.entries {
		if first ||
			item.createdAt.Before(oldest.createdAt) ||
			(item.createdAt.Equal(oldest.createdAt) && item.expiresAt.Before(oldest.expiresAt)) {
			oldestID = id
			oldest = item
			first = false
		}
	}
	if oldestID != "" {
		delete(s.entries, oldestID)
	}
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func pickUniqueFrom(alphabet string, used map[byte]bool, count int) ([]byte, error) {
	pool := make([]byte, 0, len(alphabet))
	for i := range len(alphabet) {
		ch := alphabet[i]
		lower := ch
		if ch >= 'A' && ch <= 'Z' {
			lower = ch + ('a' - 'A')
		}
		if !used[lower] && !used[ch] {
			pool = append(pool, ch)
		}
	}
	if len(pool) < count {
		return nil, fmt.Errorf("insufficient unique characters in pool (need %d, have %d)", count, len(pool))
	}
	picked := make([]byte, 0, count)
	for range count {
		idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(pool))))
		if err != nil {
			return nil, err
		}
		pos := int(idx.Int64())
		ch := pool[pos]
		lower := ch
		if ch >= 'A' && ch <= 'Z' {
			lower = ch + ('a' - 'A')
		}
		used[ch] = true
		used[lower] = true
		picked = append(picked, ch)
		pool[pos] = pool[len(pool)-1]
		pool = pool[:len(pool)-1]
	}
	return picked, nil
}

func randomCode(length int) (string, error) {
	if length != CodeLength {
		return "", fmt.Errorf("unsupported captcha code length %d", length)
	}
	used := make(map[byte]bool, length*2)
	buf := make([]byte, 0, length)
	for _, set := range []string{UpperAlphabet, LowerAlphabet, DigitAlphabet} {
		chars, err := pickUniqueFrom(set, used, 2)
		if err != nil {
			return "", err
		}
		buf = append(buf, chars...)
	}
	// CSPRNG Fisher-Yates shuffle so character classes appear at unpredictable positions.
	for i := len(buf) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		j := int(jBig.Int64())
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf), nil
}

func randomRange(lo, hi int) (int, error) {
	span := hi - lo + 1
	if span <= 1 {
		return lo, nil
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(span)))
	if err != nil {
		return 0, err
	}
	return lo + int(v.Int64()), nil
}

func glyphColor(ch byte) string {
	switch {
	case strings.IndexByte(UpperAlphabet, ch) >= 0:
		return colorUpper
	case strings.IndexByte(LowerAlphabet, ch) >= 0:
		return colorLower
	default:
		return colorDigit
	}
}

func renderSVG(code string) (string, error) {
	const (
		width  = 240
		height = 64
	)
	var b strings.Builder
	b.Grow(1800)

	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="240" height="64" viewBox="0 0 240 64" role="img" aria-label="CAPTCHA image">`)
	b.WriteString(`<defs><linearGradient id="sparkve-cap-bg" x1="0" y1="0" x2="1" y2="1">`)
	b.WriteString(`<stop offset="0%" stop-color="#0b1324"/>`)
	b.WriteString(`<stop offset="100%" stop-color="#111d35"/>`)
	b.WriteString(`</linearGradient></defs>`)
	b.WriteString(`<rect x="1" y="1" width="238" height="62" rx="8" fill="url(#sparkve-cap-bg)" stroke="#334155" stroke-width="1"/>`)

	// Faint muted gridlines & 2 delicate slate curves behind glyphs for texture without blurring letters.
	for x := 30; x < width; x += 30 {
		fmt.Fprintf(&b, `<line x1="%d" y1="4" x2="%d" y2="60" stroke="#475569" stroke-width="0.6" stroke-opacity="0.16"/>`, x, x)
	}
	fmt.Fprintf(&b, `<line x1="6" y1="32" x2="234" y2="32" stroke="#475569" stroke-width="0.6" stroke-opacity="0.16"/>`)
	for range 2 {
		y1, err := randomRange(16, height-16)
		if err != nil {
			return "", err
		}
		cy1, err := randomRange(10, height-10)
		if err != nil {
			return "", err
		}
		cy2, err := randomRange(10, height-10)
		if err != nil {
			return "", err
		}
		y2, err := randomRange(16, height-16)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(
			&b,
			`<path d="M 10 %d C 80 %d 160 %d 230 %d" fill="none" stroke="#64748b" stroke-width="1.0" stroke-opacity="0.28"/>`,
			y1, cy1, cy2, y2,
		)
	}
	for range 8 {
		dx, err := randomRange(14, width-14)
		if err != nil {
			return "", err
		}
		dy, err := randomRange(10, height-10)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="1.1" fill="#94a3b8" fill-opacity="0.22"/>`, dx, dy)
	}

	// Crisp, un-jittered geometric vector glyphs (zero <text> elements, subtle tilt <= 6 deg).
	const (
		startX = 27
		step   = 37
	)
	for i := range len(code) {
		ch := code[i]
		d, ok := glyphVectorPaths[ch]
		if !ok {
			return "", fmt.Errorf("missing vector glyph for %q", ch)
		}
		jitterY, err := randomRange(-2, 2)
		if err != nil {
			return "", err
		}
		rot, err := randomRange(-6, 6)
		if err != nil {
			return "", err
		}
		gx := startX + i*step
		gy := 31 + jitterY
		fmt.Fprintf(
			&b,
			`<g transform="translate(%d %d) rotate(%d) scale(1.80) translate(-5 -8.5)"><path d="%s" fill="none" stroke="%s" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"/></g>`,
			gx, gy, rot, d, glyphColor(ch),
		)
	}

	b.WriteString(`</svg>`)
	return b.String(), nil
}
