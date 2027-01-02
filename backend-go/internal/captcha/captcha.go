// Package captcha implements a pure-Go, single-use, offline CSPRNG PNG CAPTCHA store
// using the embedded Go Mono Bold typeface (Bigelow & Holmes) rendered to 2x Retina
// raster PNG images (zero XML <text> or extractable vector paths), with an 18-character
// disjoint mixed-case + digits alphabet, zero duplicate characters, and constant-time verification.
package captcha

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/big"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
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

	// RenderWaitTimeout bounds how long unauthenticated callers wait for a PNG render slot.
	RenderWaitTimeout = 250 * time.Millisecond

	// 2x Retina raster canvas dimensions (displayed cleanly in ~280x56 box).
	canvasWidth  = 560
	canvasHeight = 112
)

var (
	colorUpperRGBA = color.NRGBA{R: 0xf8, G: 0xfa, B: 0xfc, A: 0xff} // crisp white-ice for uppercase
	colorLowerRGBA = color.NRGBA{R: 0x67, G: 0xe8, B: 0xf9, A: 0xff} // crisp sky-cyan for lowercase
	colorDigitRGBA = color.NRGBA{R: 0xfd, G: 0xe0, B: 0x47, A: 0xff} // crisp warm amber for digits

	fontOnce   sync.Once
	parsedFont *opentype.Font
	fontErr    error
	// ErrBusy is returned when all concurrent PNG render slots remain occupied past RenderWaitTimeout.
	ErrBusy   = errors.New("captcha renderer busy")
	renderSem = make(chan struct{}, 8)
)

func loadMonoBoldFont() (*opentype.Font, error) {
	fontOnce.Do(func() {
		parsedFont, fontErr = opentype.Parse(gomonobold.TTF)
	})
	return parsedFont, fontErr
}

// Challenge represents a rendered CAPTCHA challenge returned to clients.
// The expected answer is intentionally excluded from this type and never serialized.
type Challenge struct {
	ID        string    `json:"id"`
	Image     string    `json:"image"`
	MimeType  string    `json:"mimeType"`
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
// non-similar characters rendered as crisp 2x Retina Go Mono Bold PNG typography.
func (s *Store) Create() (Challenge, error) {
	id, err := randomHex(16)
	if err != nil {
		return Challenge{}, fmt.Errorf("generate captcha id: %w", err)
	}
	code, err := randomCode(CodeLength)
	if err != nil {
		return Challenge{}, fmt.Errorf("generate captcha code: %w", err)
	}
	dataURI, err := renderPNGDataURI(code)
	if err != nil {
		return Challenge{}, fmt.Errorf("render captcha png: %w", err)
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
		Image:     dataURI,
		MimeType:  "image/png",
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

func glyphRGBA(ch byte) color.NRGBA {
	switch {
	case strings.IndexByte(UpperAlphabet, ch) >= 0:
		return colorUpperRGBA
	case strings.IndexByte(LowerAlphabet, ch) >= 0:
		return colorLowerRGBA
	default:
		return colorDigitRGBA
	}
}

func blendPixel(img *image.NRGBA, x, y int, c color.NRGBA) {
	if x < 0 || x >= canvasWidth || y < 0 || y >= canvasHeight {
		return
	}
	dst := img.NRGBAAt(x, y)
	alpha := float64(c.A) / 255.0
	inv := 1.0 - alpha
	img.SetNRGBA(x, y, color.NRGBA{
		R: uint8(float64(c.R)*alpha + float64(dst.R)*inv),
		G: uint8(float64(c.G)*alpha + float64(dst.G)*inv),
		B: uint8(float64(c.B)*alpha + float64(dst.B)*inv),
		A: 0xff,
	})
}

func drawSoftDot(img *image.NRGBA, cx, cy, r int, c color.NRGBA) {
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r*r {
				blendPixel(img, cx+dx, cy+dy, c)
			}
		}
	}
}

func renderPNGDataURI(code string) (string, error) {
	timer := time.NewTimer(RenderWaitTimeout)
	defer timer.Stop()
	select {
	case renderSem <- struct{}{}:
		defer func() { <-renderSem }()
	case <-timer.C:
		return "", ErrBusy
	}

	ft, err := loadMonoBoldFont()
	if err != nil {
		return "", fmt.Errorf("parse Go Mono Bold font: %w", err)
	}
	face, err := opentype.NewFace(ft, &opentype.FaceOptions{
		Size:    60,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return "", fmt.Errorf("create font face: %w", err)
	}
	defer func() { _ = face.Close() }()

	img := image.NewNRGBA(image.Rect(0, 0, canvasWidth, canvasHeight))

	// Soft dark slate diagonal gradient matching the AuthGate card surface (#0b1324 -> #111d35).
	for y := range canvasHeight {
		fy := float64(y) / float64(canvasHeight-1)
		for x := range canvasWidth {
			fx := float64(x) / float64(canvasWidth-1)
			t := (fx + fy) * 0.5
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(0x0b + t*float64(0x11-0x0b)),
				G: uint8(0x13 + t*float64(0x1d-0x13)),
				B: uint8(0x24 + t*float64(0x35-0x24)),
				A: 0xff,
			})
		}
	}

	// Ultra-subtle background grid and soft scattered dots behind characters (never obscuring glyphs).
	gridColor := color.NRGBA{R: 0x64, G: 0x74, B: 0x8b, A: 0x1c}
	for x := 48; x < canvasWidth; x += 56 {
		for y := 0; y < canvasHeight; y += 2 {
			blendPixel(img, x, y, gridColor)
		}
	}
	for x := 0; x < canvasWidth; x += 2 {
		blendPixel(img, x, canvasHeight/2, gridColor)
	}
	dotColor := color.NRGBA{R: 0x94, G: 0xa3, B: 0xb8, A: 0x34}
	for range 24 {
		dx, err := randomRange(12, canvasWidth-12)
		if err != nil {
			return "", err
		}
		dy, err := randomRange(10, canvasHeight-10)
		if err != nil {
			return "", err
		}
		drawSoftDot(img, dx, dy, 2, dotColor)
	}

	// Render each unique character upright with Go Mono Bold in its own generous slot.
	// Only minimal +/- 3px vertical variance is applied so automated fixed-row slicing is deterred
	// while human legibility remains crystal clear (including descenders g, p, y).
	const (
		marginX   = 28
		slotWidth = (canvasWidth - marginX*2) / CodeLength
		baselineY = 74
	)
	for i := range len(code) {
		ch := string(code[i])
		jitterY, err := randomRange(-3, 3)
		if err != nil {
			return "", err
		}
		jitterX, err := randomRange(-4, 4)
		if err != nil {
			return "", err
		}
		adv := font.MeasureString(face, ch).Round()
		slotCenter := marginX + i*slotWidth + slotWidth/2
		drawX := slotCenter - adv/2 + jitterX
		drawY := baselineY + jitterY

		d := &font.Drawer{
			Dst:  img,
			Src:  image.NewUniform(glyphRGBA(code[i])),
			Face: face,
			Dot:  fixed.P(drawX, drawY),
		}
		d.DrawString(ch)
	}

	var buf bytes.Buffer
	buf.Grow(8192)
	if err := png.Encode(&buf, img); err != nil {
		return "", fmt.Errorf("encode png: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
