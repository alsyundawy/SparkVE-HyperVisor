// Package captcha implements a pure-Go, single-use, offline CSPRNG SVG CAPTCHA store
// with an unambiguous 23-character mixed-case + digits alphabet and constant-time verification.
package captcha

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// UpperAlphabet contains 9 unambiguous uppercase letters whose glyphs differ distinctly from lowercase.
	UpperAlphabet = "ADEFHMNRT"

	// LowerAlphabet contains 9 unambiguous lowercase letters whose glyphs differ distinctly from uppercase.
	LowerAlphabet = "adefhmnrt"

	// DigitAlphabet contains 5 unambiguous digits.
	DigitAlphabet = "34679"

	// Alphabet combines all 23 unambiguous characters (zero 0/O/o, 1/I/i/l/L, 2/Z/z, 5/S/s, 8/B, g/q confusion).
	Alphabet = UpperAlphabet + LowerAlphabet + DigitAlphabet

	// CodeLength is the number of characters generated for each CAPTCHA challenge.
	CodeLength = 6

	// DefaultTTL is the default lifetime of a generated challenge.
	DefaultTTL = 5 * time.Minute

	// DefaultMaxEntries caps the number of active challenges held in memory.
	DefaultMaxEntries = 4096
)

var (
	glyphCoordRe = regexp.MustCompile(`-?[0-9]+(?:\.[0-9]+)?`)
	alphabetLen  = big.NewInt(int64(len(Alphabet)))
	glyphColors  = []string{
		"#38bdf8",
		"#34d399",
		"#fbbf24",
		"#f472b6",
		"#a78bfa",
		"#fb7185",
		"#60a5fa",
		"#4ade80",
	}
	curveColors = []string{
		"#38bdf8",
		"#a78bfa",
		"#34d399",
		"#fbbf24",
	}
	// Vector stroke paths in a 10x16 coordinate box for all 23 unambiguous Alphabet glyphs.
	// Rendering vector <path> strokes eliminates plaintext <text> extraction from SVG XML.
	glyphVectorPaths = map[byte]string{
		'A': "M1 15 L5 1 L9 15 M2.6 10.5 L7.4 10.5",
		'D': "M1.5 1 L1.5 15 L5 15 C9 15 9.5 11.5 9.5 8 C9.5 4.5 9 1 5 1 Z",
		'E': "M9 1 L1.5 1 L1.5 15 L9 15 M1.5 8 L7.2 8",
		'F': "M9 1 L1.5 1 L1.5 15 M1.5 8 L7.2 8",
		'H': "M1.5 1 L1.5 15 M8.5 1 L8.5 15 M1.5 8 L8.5 8",
		'M': "M1 15 L1 1 L5 9.5 L9 1 L9 15",
		'N': "M1.5 15 L1.5 1 L8.5 15 L8.5 1",
		'R': "M1.5 15 L1.5 1 L6 1 C9 1 9 8 6 8 L1.5 8 M5.2 8 L9 15",
		'T': "M0.8 1 L9.2 1 M5 1 L5 15",
		'a': "M2.2 7.5 C3.5 5.6 8 5.6 8 8.2 L8 15 M8 10 C4.5 9.5 1.5 10.5 1.8 12.8 C2 15.2 6.5 15.4 8 13.4",
		'd': "M8.5 1 L8.5 15 M8.5 9 C7.2 6 2 6.2 1.8 10.5 C1.8 14.8 7 15.5 8.5 12.8",
		'e': "M1.8 10.5 L8.6 10.5 C8.6 6.2 2 6 1.8 10.5 C1.8 15 6.8 15.5 8.4 13.5",
		'f': "M8.2 2.4 C6.8 0.5 4.2 1.2 4.2 4.5 L4.2 15 M1.8 7.5 L7.2 7.5",
		'h': "M2 1 L2 15 M2 9.5 C3.2 6.2 8 6.2 8.2 9.8 L8.2 15",
		'm': "M1 15 L1 7 M1 9.5 C2 6.4 4.8 6.4 5 9.6 L5 15 M5 9.5 C6 6.4 8.8 6.4 9 9.6 L9 15",
		'n': "M2 15 L2 7 M2 9.6 C3.2 6.4 8 6.4 8.2 9.8 L8.2 15",
		'r': "M2.4 15 L2.4 7 M2.4 10 C3.6 7 6.2 6.2 8.2 7.2",
		't': "M4.5 2.5 L4.5 12.6 C4.5 15.2 6.8 15.5 8.6 14 M1.8 6.8 L7.6 6.8",
		'3': "M1.5 3 C2.5 0.5 8.5 0.5 8.5 4.2 C8.5 7 6 7.8 4.2 7.8 C6.8 7.8 9 9.2 9 12 C9 15.8 2.5 16 1.2 13",
		'4': "M7.2 15 L7.2 1 L1 10.5 L9.4 10.5",
		'6': "M8.2 2.2 C6 0.2 1.5 1.5 1.5 8.5 C1.5 14 3.5 15.5 5.5 15.5 C8.5 15.5 9.2 12.5 9 10.2 C8.8 7.5 3.5 6.8 1.5 9",
		'7': "M1.2 1.2 L9 1.2 L3.8 15",
		'9': "M8.5 6.5 C8.5 10 2 10 1.5 5.5 C1 1.5 4 0.8 5.5 1 C8.5 1.3 8.8 5 8.5 9 C8.2 13.8 5.5 15.8 2 14.5",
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

// Create generates a new 6-character case-sensitive CSPRNG challenge with a colorful inline SVG image.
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

func pickFrom(alphabet string) (byte, error) {
	idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
	if err != nil {
		return 0, err
	}
	return alphabet[idx.Int64()], nil
}

func randomCode(length int) (string, error) {
	buf := make([]byte, 0, length)
	classSets := []string{UpperAlphabet, LowerAlphabet, DigitAlphabet}
	for _, set := range classSets {
		for range 2 {
			if len(buf) >= length {
				break
			}
			ch, err := pickFrom(set)
			if err != nil {
				return "", err
			}
			buf = append(buf, ch)
		}
	}
	for len(buf) < length {
		idx, err := rand.Int(rand.Reader, alphabetLen)
		if err != nil {
			return "", err
		}
		buf = append(buf, Alphabet[idx.Int64()])
	}
	// CSPRNG Fisher-Yates shuffle so all character classes appear at unpredictable positions.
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

func jitterPathCoords(d string) (string, error) {
	var jitterErr error
	out := glyphCoordRe.ReplaceAllStringFunc(d, func(tok string) string {
		if jitterErr != nil {
			return tok
		}
		val, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return tok
		}
		deltaTenths, rErr := randomRange(-3, 3)
		if rErr != nil {
			jitterErr = rErr
			return tok
		}
		return strconv.FormatFloat(val+float64(deltaTenths)/10.0, 'f', 1, 64)
	})
	return out, jitterErr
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
	b.WriteString(`<stop offset="0%" stop-color="#0b1220"/>`)
	b.WriteString(`<stop offset="55%" stop-color="#142338"/>`)
	b.WriteString(`<stop offset="100%" stop-color="#1e293b"/>`)
	b.WriteString(`</linearGradient></defs>`)
	b.WriteString(`<rect x="1" y="1" width="238" height="62" rx="8" fill="url(#sparkve-cap-bg)" stroke="#334155" stroke-width="1.5"/>`)

	// Subtle interference curves to hamper basic OCR without hurting human legibility.
	for i := range 4 {
		y1, err := randomRange(10, height-10)
		if err != nil {
			return "", err
		}
		cy1, err := randomRange(6, height-6)
		if err != nil {
			return "", err
		}
		cy2, err := randomRange(6, height-6)
		if err != nil {
			return "", err
		}
		y2, err := randomRange(10, height-10)
		if err != nil {
			return "", err
		}
		cx1, err := randomRange(50, 110)
		if err != nil {
			return "", err
		}
		cx2, err := randomRange(130, 195)
		if err != nil {
			return "", err
		}
		color := curveColors[i%len(curveColors)]
		fmt.Fprintf(
			&b,
			`<path d="M 8 %d C %d %d %d %d 232 %d" fill="none" stroke="%s" stroke-width="1.4" stroke-opacity="0.32"/>`,
			y1, cx1, cy1, cx2, cy2, y2, color,
		)
	}

	// Sparse subtle dots for texture contrast.
	for i := range 16 {
		dx, err := randomRange(10, width-10)
		if err != nil {
			return "", err
		}
		dy, err := randomRange(8, height-8)
		if err != nil {
			return "", err
		}
		r, err := randomRange(1, 2)
		if err != nil {
			return "", err
		}
		color := glyphColors[i%len(glyphColors)]
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="%d" fill="%s" fill-opacity="0.22"/>`, dx, dy, r, color)
	}

	// Crisp rotated vector stroke glyphs (zero plaintext <text> elements in SVG XML).
	step := 34
	startX := 35
	for i := range len(code) {
		ch := code[i]
		d, ok := glyphVectorPaths[ch]
		if !ok {
			return "", fmt.Errorf("missing vector glyph for %q", ch)
		}
		jitteredD, err := jitterPathCoords(d)
		if err != nil {
			return "", err
		}
		x := startX + i*step
		jitterX, err := randomRange(-2, 2)
		if err != nil {
			return "", err
		}
		jitterY, err := randomRange(-3, 3)
		if err != nil {
			return "", err
		}
		rot, err := randomRange(-15, 15)
		if err != nil {
			return "", err
		}
		scalePct, err := randomRange(145, 168)
		if err != nil {
			return "", err
		}
		swTenths, err := randomRange(15, 19)
		if err != nil {
			return "", err
		}
		colorIdx, err := randomRange(0, len(glyphColors)-1)
		if err != nil {
			return "", err
		}
		scale := float64(scalePct) / 100.0
		sw := float64(swTenths) / 10.0
		gx := x + jitterX
		gy := 32 + jitterY
		fmt.Fprintf(
			&b,
			`<g transform="translate(%d %d) rotate(%d) scale(%.2f) translate(-5 -8)"><path d="%s" fill="none" stroke="%s" stroke-width="%.1f" stroke-linecap="round" stroke-linejoin="round"/></g>`,
			gx, gy, rot, scale, jitteredD, glyphColors[colorIdx], sw,
		)
	}

	b.WriteString(`</svg>`)
	return b.String(), nil
}
