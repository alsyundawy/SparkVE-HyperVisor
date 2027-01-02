// Package captcha implements a pure-Go, single-use, offline CSPRNG PNG CAPTCHA store
// using the embedded Go Bold sans-serif typeface (Bigelow & Holmes) rendered to 2x Retina
// raster PNG images (zero XML <text> or extractable vector paths), with an 18-character
// disjoint mixed-case + digits alphabet, zero duplicate characters, subtle randomized
// positioning and tilt, rich dark telemetry background, and constant-time verification.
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
	"math"
	"math/big"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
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

	// 2x Retina raster canvas dimensions (5.56:1 ratio fills both mobile 360px and desktop 424px h-12 boxes cleanly).
	canvasWidth  = 600
	canvasHeight = 108
)

var (
	// Vibrant, high-contrast 6-color palette (red, pink, blue, yellow, purple, cyan)
	// shuffled per challenge so every CAPTCHA pops brightly without leaking character class.
	brightGlyphPalette = [CodeLength]color.NRGBA{
		{R: 0xff, G: 0x55, B: 0x70, A: 0xff}, // bright red
		{R: 0xff, G: 0x66, B: 0xd9, A: 0xff}, // bright pink
		{R: 0x4d, G: 0xa3, B: 0xff, A: 0xff}, // bright blue
		{R: 0xff, G: 0xe6, B: 0x3b, A: 0xff}, // bright yellow
		{R: 0xc4, G: 0x7d, B: 0xff, A: 0xff}, // bright purple
		{R: 0x33, G: 0xf0, B: 0xff, A: 0xff}, // bright cyan
	}

	fontOnce   sync.Once
	parsedFont *opentype.Font
	fontErr    error
	// ErrBusy is returned when all concurrent PNG render slots remain occupied past RenderWaitTimeout.
	ErrBusy   = errors.New("captcha renderer busy")
	renderSem = make(chan struct{}, 8)
)

func loadBoldSansFont() (*opentype.Font, error) {
	fontOnce.Do(func() {
		parsedFont, fontErr = opentype.Parse(gobold.TTF)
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
// non-similar characters rendered as bold, crisp 2x Retina Go Bold PNG typography.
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

func shuffledGlyphPalette() ([CodeLength]color.NRGBA, error) {
	palette := brightGlyphPalette
	for i := len(palette) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return palette, err
		}
		j := int(jBig.Int64())
		palette[i], palette[j] = palette[j], palette[i]
	}
	return palette, nil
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

func drawRadialGlow(img *image.NRGBA, cx, cy, radius float64, c color.NRGBA, maxAlpha float64) {
	r2 := radius * radius
	x0 := max(0, int(cx-radius))
	x1 := min(canvasWidth-1, int(cx+radius))
	y0 := max(0, int(cy-radius))
	y1 := min(canvasHeight-1, int(cy+radius))
	for y := y0; y <= y1; y++ {
		dy := float64(y) - cy
		for x := x0; x <= x1; x++ {
			dx := float64(x) - cx
			d2 := dx*dx + dy*dy
			if d2 >= r2 {
				continue
			}
			falloff := 1.0 - math.Sqrt(d2)/radius
			falloff *= falloff
			a := uint8(maxAlpha * falloff * 255.0)
			if a == 0 {
				continue
			}
			blendPixel(img, x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: a})
		}
	}
}

// blitRotatedBilinear composites a rasterized glyph mask onto dst rotated around its center
// using bilinear sampling for razor-sharp edges, with optional soft drop shadow.
func blitRotatedBilinear(dst *image.NRGBA, mask *image.Alpha, cx, cy int, deg float64, fg color.NRGBA) {
	rad := deg * math.Pi / 180.0
	cosA := math.Cos(-rad)
	sinA := math.Sin(-rad)
	b := mask.Bounds()
	mw := float64(b.Dx())
	mh := float64(b.Dy())
	mcx := mw * 0.5
	mcy := mh * 0.5
	// Bounding box half-extent after rotation
	halfW := int(math.Ceil((math.Abs(mw*cosA)+math.Abs(mh*sinA))*0.5)) + 2
	halfH := int(math.Ceil((math.Abs(mw*sinA)+math.Abs(mh*cosA))*0.5)) + 2

	sampleAlpha := func(sx, sy float64) float64 {
		if sx < 0 || sy < 0 || sx >= mw-1 || sy >= mh-1 {
			if sx >= -0.5 && sy >= -0.5 && sx < mw && sy < mh {
				ix := min(b.Dx()-1, max(0, int(math.Round(sx))))
				iy := min(b.Dy()-1, max(0, int(math.Round(sy))))
				return float64(mask.AlphaAt(b.Min.X+ix, b.Min.Y+iy).A) / 255.0
			}
			return 0
		}
		x0 := int(sx)
		y0 := int(sy)
		fx := sx - float64(x0)
		fy := sy - float64(y0)
		a00 := float64(mask.AlphaAt(b.Min.X+x0, b.Min.Y+y0).A)
		a10 := float64(mask.AlphaAt(b.Min.X+x0+1, b.Min.Y+y0).A)
		a01 := float64(mask.AlphaAt(b.Min.X+x0, b.Min.Y+y0+1).A)
		a11 := float64(mask.AlphaAt(b.Min.X+x0+1, b.Min.Y+y0+1).A)
		top := a00*(1-fx) + a10*fx
		bot := a01*(1-fx) + a11*fx
		return (top*(1-fy) + bot*fy) / 255.0
	}

	// Pass 1: subtle dark shadow (+2, +3) for depth and legibility over waves/orbs.
	for dy := -halfH; dy <= halfH; dy++ {
		for dx := -halfW; dx <= halfW; dx++ {
			sx := mcx + float64(dx)*cosA - float64(dy)*sinA
			sy := mcy + float64(dx)*sinA + float64(dy)*cosA
			a := sampleAlpha(sx, sy)
			if a <= 0.04 {
				continue
			}
			blendPixel(dst, cx+dx+2, cy+dy+3, color.NRGBA{R: 0x02, G: 0x06, B: 0x17, A: uint8(min(255.0, a*140.0))})
		}
	}
	// Pass 2: crisp bold glyph foreground with slight stroke thickness reinforcement.
	for dy := -halfH; dy <= halfH; dy++ {
		for dx := -halfW; dx <= halfW; dx++ {
			sx := mcx + float64(dx)*cosA - float64(dy)*sinA
			sy := mcy + float64(dx)*sinA + float64(dy)*cosA
			a := sampleAlpha(sx, sy)
			if a <= 0.03 {
				continue
			}
			// Boost mid-coverage slightly so anti-aliased strokes read fuller and bolder.
			boosted := math.Pow(a, 0.80)
			blendPixel(dst, cx+dx, cy+dy, color.NRGBA{R: fg.R, G: fg.G, B: fg.B, A: uint8(min(255.0, boosted*255.0))})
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

	ft, err := loadBoldSansFont()
	if err != nil {
		return "", fmt.Errorf("parse Go Bold font: %w", err)
	}
	face, err := opentype.NewFace(ft, &opentype.FaceOptions{
		Size:    64,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return "", fmt.Errorf("create font face: %w", err)
	}
	defer func() { _ = face.Close() }()

	img := image.NewNRGBA(image.Rect(0, 0, canvasWidth, canvasHeight))

	// Rich deep indigo-to-slate diagonal gradient matching the AuthGate visual system.
	for y := range canvasHeight {
		fy := float64(y) / float64(canvasHeight-1)
		for x := range canvasWidth {
			fx := float64(x) / float64(canvasWidth-1)
			t := fx*0.62 + fy*0.38
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(0x07 + t*float64(0x16-0x07)),
				G: uint8(0x0f + t*float64(0x24-0x0f)),
				B: uint8(0x23 + t*float64(0x46-0x23)),
				A: 0xff,
			})
		}
	}

	// Soft ambient indigo/cyan glow orbs behind glyphs (randomized positions per challenge).
	orb1X, err := randomRange(70, 210)
	if err != nil {
		return "", err
	}
	orb2X, err := randomRange(340, 490)
	if err != nil {
		return "", err
	}
	orb1Y, err := randomRange(22, 90)
	if err != nil {
		return "", err
	}
	orb2Y, err := randomRange(22, 90)
	if err != nil {
		return "", err
	}
	drawRadialGlow(img, float64(orb1X), float64(orb1Y), 155, color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6}, 0.25)
	drawRadialGlow(img, float64(orb2X), float64(orb2Y), 145, color.NRGBA{R: 0x06, G: 0xb6, B: 0xd4}, 0.22)
	drawRadialGlow(img, float64(canvasWidth)*0.5, float64(canvasHeight)*0.82, 200, color.NRGBA{R: 0x8b, G: 0x5c, B: 0xf6}, 0.16)
	drawRadialGlow(img, float64(canvasWidth)*0.78, float64(canvasHeight)*0.22, 130, color.NRGBA{R: 0xec, G: 0x48, B: 0x99}, 0.12)

	// Fine dotted telemetry grid behind typography.
	dotGrid := color.NRGBA{R: 0x93, G: 0xc5, B: 0xfd, A: 0x26}
	for gx := 20; gx < canvasWidth; gx += 28 {
		for gy := 14; gy < canvasHeight; gy += 28 {
			blendPixel(img, gx, gy, dotGrid)
			blendPixel(img, gx+1, gy, dotGrid)
		}
	}

	// Subtle smooth translucent sine wave contours across the card (kept delicate so glyphs dominate).
	for wIdx := range 3 {
		phaseInt, pErr := randomRange(0, 628)
		if pErr != nil {
			return "", pErr
		}
		baseY := 34.0 + float64(wIdx)*22.0
		amp := 9.0 + float64(wIdx)*3.0
		freq := 0.011 + float64(wIdx)*0.0025
		phase := float64(phaseInt) / 100.0
		var waveCol color.NRGBA
		switch wIdx {
		case 1:
			waveCol = color.NRGBA{R: 0x22, G: 0xd3, B: 0xee, A: 0x28}
		case 2:
			waveCol = color.NRGBA{R: 0x81, G: 0x8c, B: 0xf8, A: 0x24}
		default:
			waveCol = color.NRGBA{R: 0x60, G: 0xa5, B: 0xfa, A: 0x2c}
		}
		for x := range canvasWidth {
			wy := baseY + math.Sin(float64(x)*freq+phase)*amp
			iy := int(math.Round(wy))
			blendPixel(img, x, iy, waveCol)
			blendPixel(img, x, iy+1, color.NRGBA{R: waveCol.R, G: waveCol.G, B: waveCol.B, A: waveCol.A / 2})
		}
	}

	// Soft scattered ambient bokeh dots behind glyphs.
	for range 28 {
		dx, dErr := randomRange(10, canvasWidth-10)
		if dErr != nil {
			return "", dErr
		}
		dy, dErr := randomRange(8, canvasHeight-8)
		if dErr != nil {
			return "", dErr
		}
		rad, dErr := randomRange(1, 3)
		if dErr != nil {
			return "", dErr
		}
		dotCol := color.NRGBA{R: 0xba, G: 0xe6, B: 0xfd, A: 0x2a}
		if rad >= 3 {
			dotCol = color.NRGBA{R: 0x81, G: 0x8c, B: 0xf8, A: 0x1e}
		}
		drawSoftDot(img, dx, dy, rad, dotCol)
	}

	// Render each unique character in Go Bold with generous safe margins, randomized vertical position,
	// slight horizontal offset, bright shuffled colors (red/pink/blue/yellow/purple/cyan), and subtle
	// rotation (-10..+10 deg) so descenders (g, p, y) never clip on mobile 360px or desktop 424px boxes.
	colors, cErr := shuffledGlyphPalette()
	if cErr != nil {
		return "", cErr
	}
	const (
		marginX   = 56
		slotWidth = (canvasWidth - marginX*2) / CodeLength
		maskW     = 96
		maskH     = 100
		maskBaseY = 69
	)
	for i := range len(code) {
		ch := string(code[i])
		jitterY, rErr := randomRange(-6, 5)
		if rErr != nil {
			return "", rErr
		}
		if ch == "g" || ch == "p" || ch == "y" {
			jitterY = min(jitterY, 0) // preserve clear bottom margin for descenders
		}
		jitterX, rErr := randomRange(-5, 5)
		if rErr != nil {
			return "", rErr
		}
		tiltDeg, rErr := randomRange(-10, 10)
		if rErr != nil {
			return "", rErr
		}

		// Rasterize glyph into an isolated alpha mask at bold 64pt.
		mask := image.NewAlpha(image.Rect(0, 0, maskW, maskH))
		adv := font.MeasureString(face, ch).Round()
		drawDotX := (maskW - adv) / 2
		// Slight 1px bold dilation via two passes at (0,0) and (1,0) makes strokes crisper and heavier.
		for _, ox := range []int{0, 1} {
			d := &font.Drawer{
				Dst:  mask,
				Src:  image.NewUniform(color.Alpha{A: 0xff}),
				Face: face,
				Dot:  fixed.P(drawDotX+ox, maskBaseY),
			}
			d.DrawString(ch)
		}

		slotCenterX := marginX + i*slotWidth + slotWidth/2 + jitterX
		centerY := canvasHeight/2 + 1 + jitterY
		blitRotatedBilinear(img, mask, slotCenterX, centerY, float64(tiltDeg), colors[i])
	}

	var buf bytes.Buffer
	buf.Grow(16384)
	if err := png.Encode(&buf, img); err != nil {
		return "", fmt.Errorf("encode png: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
