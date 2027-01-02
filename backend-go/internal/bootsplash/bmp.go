// Package bootsplash renders a pure-Go 640x480 24-bit uncompressed Windows BMP splash
// image for QEMU/SeaBIOS and produces validated -fw_cfg command-line arguments.
package bootsplash

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed sparkve-emblem.png
var embeddedEmblemPNG []byte

const (
	// Width is the SeaBIOS bootsplash BMP width in pixels.
	Width = 640

	// Height is the SeaBIOS bootsplash BMP height in pixels.
	Height = 480

	// BitsPerPixel is the uncompressed RGB depth expected by SeaBIOS.
	BitsPerPixel = 24

	// SplashFilename is the canonical generated BMP filename.
	SplashFilename = "sparkve-bootsplash.bmp"

	// DefaultWaitMs is the default SeaBIOS boot menu pause in milliseconds.
	DefaultWaitMs = 3000

	// MaxWaitMs caps the SeaBIOS boot menu pause in milliseconds.
	MaxWaitMs = 30000

	// MenuMessage is displayed in the SeaBIOS boot menu prompt.
	MenuMessage = "SparkVE-HyperVisor — Press F12 for Boot Menu"

	// ASCIIBanner is the framed terminal banner for SparkVE-HyperVisor.
	ASCIIBanner = `╔════════════════════════════════════════════════════════════════════╗
║   ____                   _   __     _______                        ║
║  / ___| _ __   __ _ _ __| | _\ \   / / ____|                       ║
║  \___ \| '_ \ / _' | '__| |/ /\ \ / /|  _|     SparkVE-HyperVisor  ║
║   ___) | |_) | (_| | |  |   <  \ V / | |___    Enterprise KVM/LXC  ║
║  |____/| .__/ \__,_|_|  |_|\_\  \_/  |_____|                       ║
║        |_|                                                         ║
╚════════════════════════════════════════════════════════════════════╝`
)

// rgb represents a 24-bit true-color pixel.
type rgb struct {
	r, g, b uint8
}

// 5x7 crisp bitmap font covering SparkVE-HyperVisor, subtitle text, digits, and punctuation.
var font5x7 = map[rune][7]uint8{
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	'/': {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x10, 0x1E, 0x01, 0x01, 0x1E},
	'6': {0x0E, 0x10, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x01, 0x0E},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'a': {0x00, 0x00, 0x0E, 0x01, 0x0F, 0x11, 0x0F},
	'b': {0x10, 0x10, 0x1E, 0x11, 0x11, 0x11, 0x1E},
	'd': {0x01, 0x01, 0x0F, 0x11, 0x11, 0x11, 0x0F},
	'e': {0x00, 0x00, 0x0E, 0x11, 0x1F, 0x10, 0x0E},
	'i': {0x04, 0x00, 0x0C, 0x04, 0x04, 0x04, 0x0E},
	'k': {0x10, 0x10, 0x12, 0x14, 0x18, 0x14, 0x12},
	'l': {0x0C, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'm': {0x00, 0x00, 0x1A, 0x15, 0x15, 0x11, 0x11},
	'n': {0x00, 0x00, 0x16, 0x19, 0x11, 0x11, 0x11},
	'o': {0x00, 0x00, 0x0E, 0x11, 0x11, 0x11, 0x0E},
	'p': {0x00, 0x00, 0x1E, 0x11, 0x1E, 0x10, 0x10},
	'r': {0x00, 0x00, 0x16, 0x19, 0x10, 0x10, 0x10},
	's': {0x00, 0x00, 0x0F, 0x10, 0x0E, 0x01, 0x1E},
	't': {0x08, 0x08, 0x1E, 0x08, 0x08, 0x09, 0x06},
	'u': {0x00, 0x00, 0x11, 0x11, 0x11, 0x13, 0x0D},
	'y': {0x00, 0x00, 0x11, 0x11, 0x0F, 0x01, 0x0E},
}

// GenerateBMP renders a crisp, uncompressed 24-bit 640x480 Windows BMP boot splash image.
func GenerateBMP() []byte {
	const (
		headerSize    = 54
		rowStride     = ((Width*3 + 3) / 4) * 4
		pixelDataSize = rowStride * Height
		fileSize      = headerSize + pixelDataSize
	)

	buf := make([]byte, fileSize)
	// BITMAPFILEHEADER (14 bytes)
	buf[0] = 'B'
	buf[1] = 'M'
	binary.LittleEndian.PutUint32(buf[2:6], uint32(fileSize))
	binary.LittleEndian.PutUint32(buf[10:14], uint32(headerSize))

	// BITMAPINFOHEADER (40 bytes)
	binary.LittleEndian.PutUint32(buf[14:18], 40)
	binary.LittleEndian.PutUint32(buf[18:22], uint32(Width))
	binary.LittleEndian.PutUint32(buf[22:26], uint32(Height))
	binary.LittleEndian.PutUint16(buf[26:28], 1)
	binary.LittleEndian.PutUint16(buf[28:30], BitsPerPixel)
	binary.LittleEndian.PutUint32(buf[34:38], uint32(pixelDataSize))
	binary.LittleEndian.PutUint32(buf[38:42], 2835)
	binary.LittleEndian.PutUint32(buf[42:46], 2835)

	pixels := buf[headerSize:]
	setPixel := func(x, y int, c rgb) {
		if x < 0 || x >= Width || y < 0 || y >= Height {
			return
		}
		bmpRow := Height - 1 - y
		off := bmpRow*rowStride + x*3
		pixels[off] = c.b
		pixels[off+1] = c.g
		pixels[off+2] = c.r
	}

	topCol := rgb{r: 0x0B, g: 0x10, b: 0x16}
	botCol := rgb{r: 0x16, g: 0x24, b: 0x3A}
	for y := range Height {
		t := float64(y) / float64(Height-1)
		baseR := lerpU8(topCol.r, botCol.r, t)
		baseG := lerpU8(topCol.g, botCol.g, t)
		baseB := lerpU8(topCol.b, botCol.b, t)
		for x := range Width {
			// Subtle horizontal radial lift near center emblem.
			dx := float64(x - Width/2)
			dy := float64(y - 165)
			distSq := dx*dx + dy*dy
			glow := 0.0
			if distSq < 26000 {
				glow = (1.0 - distSq/26000.0) * 0.22
			}
			r := clampAdd(baseR, int(glow*14))
			g := clampAdd(baseG, int(glow*110))
			b := clampAdd(baseB, int(glow*160))
			setPixel(x, y, rgb{r: r, g: g, b: b})
		}
	}

	// Outer subtle slate border.
	frameCol := rgb{r: 0x1E, g: 0x3A, b: 0x5F}
	drawRectOutline(setPixel, 18, 18, Width-36, Height-36, frameCol)

	// Top cyan-to-blue gradient accent bar.
	barLeft := rgb{r: 0x06, g: 0xB6, b: 0xD4}
	barMid := rgb{r: 0x38, g: 0xBD, b: 0xF8}
	barRight := rgb{r: 0x25, g: 0x63, b: 0xEB}
	for y := 18; y < 24; y++ {
		for x := 18; x < Width-18; x++ {
			t := float64(x-18) / float64(Width-36)
			if t < 0.5 {
				u := t * 2
				setPixel(x, y, rgb{
					r: lerpU8(barLeft.r, barMid.r, u),
					g: lerpU8(barLeft.g, barMid.g, u),
					b: lerpU8(barLeft.b, barMid.b, u),
				})
			} else {
				u := (t - 0.5) * 2
				setPixel(x, y, rgb{
					r: lerpU8(barMid.r, barRight.r, u),
					g: lerpU8(barMid.g, barRight.g, u),
					b: lerpU8(barMid.b, barRight.b, u),
				})
			}
		}
	}

	getPixel := func(x, y int) rgb {
		if x < 0 || x >= Width || y < 0 || y >= Height {
			return rgb{}
		}
		bmpRow := Height - 1 - y
		off := bmpRow*rowStride + x*3
		return rgb{r: pixels[off+2], g: pixels[off+1], b: pixels[off]}
	}

	// Brand emblem centered above title (decoded from transparent PNG).
	drawEmbeddedEmblem(getPixel, setPixel, Width/2, 152)

	// Main title: SparkVE-HyperVisor (scale 5 -> 535px wide, centered).
	const title = "SparkVE-HyperVisor"
	const titleScale = 5
	titleW := textPixelWidth(title, titleScale)
	titleX := (Width - titleW) / 2
	drawText(setPixel, titleX+2, 248+2, title, titleScale, rgb{r: 0x05, g: 0x09, b: 0x10})
	drawText(setPixel, titleX, 248, title, titleScale, rgb{r: 0xE2, g: 0xF4, b: 0xFF})

	// Highlight "SparkVE" prefix with crisp cyan tone.
	drawText(setPixel, titleX, 248, "SparkVE", titleScale, rgb{r: 0x38, g: 0xBD, b: 0xF8})

	// Thin divider bar under title.
	for x := Width/2 - 180; x < Width/2+180; x++ {
		t := float64(x-(Width/2-180)) / 360.0
		setPixel(x, 304, rgb{
			r: lerpU8(0x0E, 0x38, t),
			g: lerpU8(0x4F, 0xBD, t),
			b: lerpU8(0x7A, 0xF8, t),
		})
		setPixel(x, 305, rgb{r: 0x17, g: 0x3B, b: 0x5E})
	}

	// Subtitle and boot key hint.
	const sub = "KVM / QEMU / LXC"
	drawText(setPixel, (Width-textPixelWidth(sub, 2))/2, 324, sub, 2, rgb{r: 0x7D, g: 0xD3, b: 0xFC})

	const hint = "F12 Boot Menu"
	drawText(setPixel, (Width-textPixelWidth(hint, 2))/2, 412, hint, 2, rgb{r: 0x94, g: 0xA3, b: 0xB8})

	return buf
}

// EnsureSplashFile atomically writes sparkve-bootsplash.bmp inside dir using os.OpenRoot.
func EnsureSplashFile(dir string) (string, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return "", errors.New("splash directory is empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") || strings.Contains(trimmed, "..") {
		return "", errors.New("splash directory contains forbidden path sequence")
	}
	absDir, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return "", fmt.Errorf("resolve splash directory: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o750); err != nil {
		return "", fmt.Errorf("create splash directory: %w", err)
	}
	root, err := os.OpenRoot(absDir)
	if err != nil {
		return "", fmt.Errorf("open splash root: %w", err)
	}
	defer func() { _ = root.Close() }()

	tmpName := fmt.Sprintf(".%s.tmp.%d", SplashFilename, os.Getpid())
	data := GenerateBMP()

	f, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("create temporary splash file: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpName)
		return "", fmt.Errorf("write splash bitmap: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpName)
		return "", fmt.Errorf("sync splash bitmap: %w", err)
	}
	// #nosec G302 -- SeaBIOS BMP asset must be readable by unprivileged libvirt-qemu processes.
	if err := f.Chmod(0o644); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpName)
		return "", fmt.Errorf("chmod splash bitmap: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpName)
		return "", fmt.Errorf("close splash bitmap: %w", err)
	}
	if err := root.Rename(tmpName, SplashFilename); err != nil {
		_ = root.Remove(tmpName)
		return "", fmt.Errorf("rename splash bitmap: %w", err)
	}
	return filepath.Join(absDir, SplashFilename), nil
}

// FWCfgArgs returns validated QEMU -fw_cfg arguments configuring the SeaBIOS boot logo and menu.
func FWCfgArgs(bmpPath string, waitMs int) ([]string, error) {
	trimmed := strings.TrimSpace(bmpPath)
	if trimmed == "" {
		return nil, errors.New("bootsplash path is empty")
	}
	if strings.ContainsAny(trimmed, ",\r\n\x00\\") || strings.Contains(trimmed, "..") {
		return nil, errors.New("bootsplash path contains forbidden characters")
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		return nil, errors.New("bootsplash path must be absolute")
	}
	if strings.ToLower(filepath.Ext(clean)) != ".bmp" {
		return nil, errors.New("bootsplash path must end with .bmp")
	}
	if waitMs < 0 {
		return nil, errors.New("boot menu wait time must be non-negative")
	}
	if waitMs == 0 {
		waitMs = DefaultWaitMs
	}
	if waitMs > MaxWaitMs {
		waitMs = MaxWaitMs
	}
	return []string{
		"-fw_cfg", "name=opt/bootsplash.bmp,file=" + clean,
		"-fw_cfg", "name=etc/boot-menu-wait,string=" + strconv.Itoa(waitMs),
		"-fw_cfg", "name=etc/boot-menu-message,string=SparkVE-HyperVisor",
	}, nil
}

func drawRectOutline(set func(int, int, rgb), x, y, w, h int, c rgb) {
	for i := range w {
		set(x+i, y, c)
		set(x+i, y+h-1, c)
	}
	for j := range h {
		set(x, y+j, c)
		set(x+w-1, y+j, c)
	}
}

func drawEmbeddedEmblem(get func(int, int) rgb, set func(int, int, rgb), cx, cy int) {
	img, err := png.Decode(bytes.NewReader(embeddedEmblemPNG))
	if err != nil {
		drawLightningEmblem(set, cx, cy)
		return
	}
	b := img.Bounds()
	iw, ih := b.Dx(), b.Dy()
	startX := cx - iw/2
	startY := cy - ih/2
	for y := range ih {
		for x := range iw {
			pr, pg, pb, pa := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			a := uint32(pa >> 8)
			if a == 0 {
				continue
			}
			dst := get(startX+x, startY+y)
			inv := 255 - a
			sr := uint32(pr >> 8)
			sg := uint32(pg >> 8)
			sb := uint32(pb >> 8)
			nr := min(255, sr+(uint32(dst.r)*inv)/255)
			ng := min(255, sg+(uint32(dst.g)*inv)/255)
			nb := min(255, sb+(uint32(dst.b)*inv)/255)
			set(startX+x, startY+y, rgb{r: uint8(nr), g: uint8(ng), b: uint8(nb)})
		}
	}
}

func drawLightningEmblem(set func(int, int, rgb), cx, cy int) {
	// Hexagon-like dark badge background with cyan ring.
	const radius = 50
	ringCol := rgb{r: 0x38, g: 0xBD, b: 0xF8}
	innerCol := rgb{r: 0x0F, g: 0x1D, b: 0x30}
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			d2 := dx*dx + dy*dy
			if d2 <= radius*radius {
				if d2 >= (radius-3)*(radius-3) {
					set(cx+dx, cy+dy, ringCol)
				} else {
					set(cx+dx, cy+dy, innerCol)
				}
			}
		}
	}

	// Crisp stylized bolt centered in the emblem.
	boltOuter := rgb{r: 0x38, g: 0xBD, b: 0xF8}
	boltCore := rgb{r: 0xE0, g: 0xF2, b: 0xFE}
	for dy := -32; dy <= 32; dy++ {
		var left, right int
		switch {
		case dy < 2:
			t := float64(dy+32) / 34.0
			left = int(-4 - t*16)
			right = int(16 - t*12)
		default:
			t := float64(dy-2) / 30.0
			left = int(-8 + t*2)
			right = int(20 - t*26)
		}
		if right < left {
			left, right = right, left
		}
		for dx := left; dx <= right; dx++ {
			col := boltOuter
			if dx > left+2 && dx < right-2 {
				col = boltCore
			}
			set(cx+dx, cy+dy, col)
		}
	}
}

func textPixelWidth(s string, scale int) int {
	n := len([]rune(s))
	if n == 0 {
		return 0
	}
	return (n*6 - 1) * scale
}

func drawText(set func(int, int, rgb), x, y int, s string, scale int, c rgb) {
	cursor := x
	for _, r := range s {
		glyph, ok := font5x7[r]
		if !ok {
			glyph = font5x7[' ']
		}
		for row, bits := range glyph {
			for col := range 5 {
				if bits&(1<<(4-col)) == 0 {
					continue
				}
				for sy := range scale {
					for sx := range scale {
						set(cursor+col*scale+sx, y+row*scale+sy, c)
					}
				}
			}
		}
		cursor += 6 * scale
	}
}

func lerpU8(a, b uint8, t float64) uint8 {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	v := float64(a) + (float64(b)-float64(a))*t
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func clampAdd(base uint8, delta int) uint8 {
	v := int(base) + delta
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
