package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestPaletteFromTokens parses the repository's real design tokens when
// available and asserts the five brand colors resolve.
func TestPaletteFromTokens(t *testing.T) {
	tokens := filepath.Join("..", "..", "..", "design", "tokens.json")
	pal, err := loadPalette(tokens)
	if err != nil {
		t.Skipf("design tokens not reachable from this checkout: %v", err)
	}
	if pal.obsidian.A != 255 || pal.infernalRed.A != 255 {
		t.Error("palette colors must be fully opaque")
	}
	if pal.infernalRed == pal.obsidian || pal.ember == pal.darkBlood {
		t.Error("distinct brand colors collapsed")
	}
}

func TestDrawIconDeterministicAndStructural(t *testing.T) {
	pal := palette{
		obsidian:    colorRGBAOf(0x0D, 0x0B, 0x0F),
		infernalRed: colorRGBAOf(0xC0, 0x1E, 0x2C),
		darkBlood:   colorRGBAOf(0x6B, 0x10, 0x18),
		ember:       colorRGBAOf(0xE8, 0x8A, 0x33),
		gold:        colorRGBAOf(0xC9, 0xA2, 0x27),
	}
	a := drawIcon(64, pal)
	b := drawIcon(64, pal)
	if !samePixels(a, b) {
		t.Fatal("drawIcon must be deterministic (same inputs, same bytes)")
	}
	// Corners are outside the rounded plate: transparent.
	if a.At(0, 0).(colorRGBA).A != 0 {
		t.Error("corner pixel must be transparent")
	}
	// The plate interior is obsidian.
	if center := a.At(4, 32); center.(colorRGBA) != pal.obsidian && center.(colorRGBA) != pal.darkBlood {
		t.Errorf("plate interior pixel = %v, want obsidian/darkBlood", center)
	}
	// The sigil is present: at least one pixel of the infernal red core,
	// the dark-blood under-stroke, the ember ring and the gold horn caps
	// must exist (the pentagram center itself is hollow).
	found := map[colorRGBA]bool{}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			found[a.At(x, y).(colorRGBA)] = true
		}
	}
	for _, want := range []colorRGBA{pal.infernalRed, pal.ember, pal.gold, pal.darkBlood} {
		if !found[want] {
			t.Errorf("expected brand color %v missing from the rendered sigil", want)
		}
	}
}

func TestPNGBytesRoundTrip(t *testing.T) {
	pal := palette{obsidian: colorRGBAOf(1, 2, 3), infernalRed: colorRGBAOf(4, 5, 6), darkBlood: colorRGBAOf(7, 8, 9), ember: colorRGBAOf(10, 11, 12), gold: colorRGBAOf(13, 14, 15)}
	img := drawIcon(32, pal)
	data, err := pngBytes(img)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := png.Decode(bytesReader(data))
	if err != nil {
		t.Fatalf("png decode: %v", err)
	}
	if got := dec.Bounds(); got.Dx() != 32 || got.Dy() != 32 {
		t.Errorf("decoded size %v", got)
	}
	// Determinism: identical pixels encode to identical bytes.
	data2, _ := pngBytes(drawIcon(32, pal))
	if !bytesEqual(data, data2) {
		t.Error("PNG encoding is not deterministic")
	}
}

func TestMakeICOStructure(t *testing.T) {
	pal := palette{obsidian: colorRGBAOf(1, 2, 3), infernalRed: colorRGBAOf(4, 5, 6), darkBlood: colorRGBAOf(7, 8, 9), ember: colorRGBAOf(10, 11, 12), gold: colorRGBAOf(13, 14, 15)}
	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	data, err := makeICO(sizes, func(s int) *image.RGBA { return drawIcon(s, pal) })
	if err != nil {
		t.Fatal(err)
	}
	// ICO header: reserved=0, type=1, count=7; each entry 16 bytes; the
	// 256px entry stores 0 for width/height per the spec.
	if data[0] != 0 || data[1] != 0 {
		t.Errorf("reserved bytes = %x %x", data[0], data[1])
	}
	if data[2] != 1 || data[3] != 0 {
		t.Errorf("type bytes = %x %x, want icon type 1", data[2], data[3])
	}
	if data[4] != 7 || data[5] != 0 {
		t.Errorf("entry count bytes = %x %x, want 7", data[4], data[5])
	}
	if data[6] != 16 || data[7] != 16 {
		t.Errorf("first entry dims = %d %d, want the 16px icon (16/16)", data[6], data[7])
	}
	// The seventh entry (256px) must carry 0/0 dimensions.
	off := 6 + 16*6
	if data[off] != 0 || data[off+1] != 0 {
		t.Errorf("256px entry dims = %d %d, want 0/0 (spec)", data[off], data[off+1])
	}
}

func TestIconsetTableCompleteness(t *testing.T) {
	// Every canonical macOS iconset name must be present with the pixel
	// size its name declares (@2x = 2x the base size).
	if len(iconsetTable) != 10 {
		t.Fatalf("iconset table has %d entries, want the 10 canonical names", len(iconsetTable))
	}
	for _, e := range iconsetTable {
		base := e.PX
		if hasSuffix(e.Name, "@2x.png") {
			base = e.PX / 2
		}
		want := "icon_" + itoa(base) + "x" + itoa(base) + ".png"
		if hasSuffix(e.Name, "@2x.png") {
			want = "icon_" + itoa(base) + "x" + itoa(base) + "@2x.png"
		}
		if e.Name != want {
			t.Errorf("iconset entry %q does not match its declared size (want name %q for %dpx)", e.Name, want, e.PX)
		}
	}
}

func TestRunGeneratesFullAssetSet(t *testing.T) {
	tokens := filepath.Join("..", "..", "..", "design", "tokens.json")
	if _, err := os.Stat(tokens); err != nil {
		t.Skipf("design tokens not reachable: %v", err)
	}
	out := filepath.Join(t.TempDir(), "icon")
	var sink nullWriter
	if err := run(out, tokens, &sink); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, name := range []string{"icon.png", "icon.ico", "iconset/icon_16x16.png", "iconset/icon_512x512@2x.png"} {
		fi, err := os.Stat(filepath.Join(out, name))
		if err != nil {
			t.Errorf("asset %s missing: %v", name, err)
			continue
		}
		if fi.Size() == 0 {
			t.Errorf("asset %s is empty", name)
		}
	}
	// icon_512x512@2x.png decodes at 1024x1024.
	f, err := os.Open(filepath.Join(out, "iconset", "icon_512x512@2x.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dec, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := dec.Bounds(); got.Dx() != 1024 || got.Dy() != 1024 {
		t.Errorf("@2x icon decoded at %v, want 1024x1024", got)
	}
}

// --- tiny helpers ---------------------------------------------------------

type colorRGBA = color.RGBA

func colorRGBAOf(r, g, b byte) color.RGBA { return color.RGBA{R: r, G: g, B: b, A: 255} }

type bytesShim []byte

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }

func bytesEqual(a, b []byte) bool { return bytes.Equal(a, b) }

func samePixels(a, b *image.RGBA) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	for y := 0; y < a.Bounds().Dy(); y++ {
		for x := 0; x < a.Bounds().Dx(); x++ {
			if a.At(x, y) != b.At(x, y) {
				return false
			}
		}
	}
	return true
}

type nullWriter struct{}

func (nullWriter) Write(p []byte) (int, error) { return len(p), nil }

func hasSuffix(s, suf string) bool { return strings.HasSuffix(s, suf) }

func itoa(n int) string { return strconv.Itoa(n) }
