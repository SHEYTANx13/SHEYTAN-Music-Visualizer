// Command gen_icon — deterministic brand icon generator for SHEYTAN
// Music Visualizer (run-50138503001 pure-Go CI migration; replaces
// scripts/assets/gen_icon.py).
//
// Draws the canonical application icon from the design token palette
// (design/tokens.json) and writes:
//
//	assets/icon/icon.png        512x512 RGBA (window icon, macOS iconset
//	                            source, gomobile assets/icon.png source)
//	assets/icon/icon.ico        multi-size ICO (16/24/32/48/64/128/256)
//	                            for the Windows executable resource
//	assets/icon/iconset/*.png   macOS iconset for iconutil (icns) —
//	                            EXACTLY the documented Apple iconset
//	                            table; every canonical name present and
//	                            every file's pixel dimensions equal to
//	                            the size its name declares (@2x entries
//	                            are 2x the base size). iconutil refuses
//	                            a set whose dimensions contradict the
//	                            names (run 45347124889).
//
// The mark: a black obsidian rounded square, a red INVERTED pentagram
// (the Luciferian brand mark, matching internal/worldassets sigil
// geometry) and an ember ring. Deterministic: same inputs, same bytes
// on every platform and run (no timestamps, no randomness, stable
// PNG/ICO encoding).
//
// Rendering is a pure-Go distance-field rasterizer over image/png (the
// python original used Pillow). The committed tracked assets remain
// authoritative; this tool REGENERATES them on demand.
//
// Usage: gen_icon [--out DIR]  (default out: <repo>/assets/icon)
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// palette holds the brand colors parsed from design/tokens.json.
type palette struct {
	obsidian    color.RGBA
	volcanic    color.RGBA
	infernalRed color.RGBA
	darkBlood   color.RGBA
	ember       color.RGBA
	gold        color.RGBA
}

func hx(s string) color.RGBA {
	s = stringsTrimLeftHash(s)
	return color.RGBA{
		R: parseHexByte(s[0:2]),
		G: parseHexByte(s[2:4]),
		B: parseHexByte(s[4:6]),
		A: 255,
	}
}

func stringsTrimLeftHash(s string) string {
	for len(s) > 0 && s[0] == '#' {
		s = s[1:]
	}
	return s
}

func parseHexByte(s string) uint8 {
	var v uint8
	for i := 0; i < 2; i++ {
		c := s[i]
		var d uint8
		switch {
		case c >= '0' && c <= '9':
			d = c - '0'
		case c >= 'a' && c <= 'f':
			d = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			d = c - 'A' + 10
		default:
			return 0
		}
		v = v*16 + d
	}
	return v
}

func loadPalette(tokensPath string) (palette, error) {
	data, err := os.ReadFile(tokensPath)
	if err != nil {
		return palette{}, err
	}
	var doc struct {
		Color struct {
			Surface map[string]string `json:"surface"`
			Accent  map[string]string `json:"accent"`
		} `json:"color"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return palette{}, err
	}
	return palette{
		obsidian:    hx(doc.Color.Surface["obsidian"]),
		volcanic:    hx(doc.Color.Surface["volcanic"]),
		infernalRed: hx(doc.Color.Accent["infernalRed"]),
		darkBlood:   hx(doc.Color.Accent["darkBlood"]),
		ember:       hx(doc.Color.Accent["emberHighlight"]),
		gold:        color.RGBA{R: 0xC9, G: 0xA2, B: 0x27, A: 255},
	}, nil
}

// signed distance helpers (y-down canvas, pixel centers sampled).

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// roundedRectSD returns the signed distance from (x, y) to a rounded
// rectangle (positive outside).
func roundedRectSD(x, y, x0, y0, x1, y1, radius float64) float64 {
	cx := (x0 + x1) / 2
	cy := (y0 + y1) / 2
	halfW := (x1 - x0) / 2
	halfH := (y1 - y0) / 2
	// Keep the corner radius valid.
	r := radius
	if r > halfW {
		r = halfW
	}
	if r > halfH {
		r = halfH
	}
	dx := math.Abs(x-cx) - (halfW - r)
	dy := math.Abs(y-cy) - (halfH - r)
	ox := math.Max(dx, 0)
	oy := math.Max(dy, 0)
	outside := math.Sqrt(ox*ox+oy*oy) - r
	inside := math.Min(math.Max(dx, dy), 0)
	return outside + inside
}

// segmentSD returns the distance from (x, y) to the segment
// (ax, ay)-(bx, by).
func segmentSD(x, y, ax, ay, bx, by float64) float64 {
	abx := bx - ax
	aby := by - ay
	apx := x - ax
	apy := y - ay
	denom := abx*abx + aby*aby
	t := 0.0
	if denom > 0 {
		t = clamp((apx*abx+apy*aby)/denom, 0, 1)
	}
	dx := apx - t*abx
	dy := apy - t*aby
	return math.Sqrt(dx*dx + dy*dy)
}

func pentagramPoints(size float64) [][2]float64 {
	cx, cy := size/2.0, size/2.0
	r := size * 0.34
	pts := make([][2]float64, 5)
	for i := 0; i < 5; i++ {
		// 306deg start places two vertices up and one down on a y-down
		// canvas (the inverted orientation).
		a := (306 + float64(i)*72) * math.Pi / 180
		pts[i] = [2]float64{cx + r*math.Cos(a), cy + r*math.Sin(a)}
	}
	return pts
}

var pentagramOrder = [6]int{0, 2, 4, 1, 3, 0}

func drawIcon(size int, pal palette) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	s := float64(size)

	// Obsidian rounded-square plate with a dark-blood inner border.
	m := math.Max(1, float64(size)/32)
	radius := float64(size) / 5
	inset := float64(size) / 14
	border := math.Max(1, float64(size)/64)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			x := float64(px) + 0.5
			y := float64(py) + 0.5
			var col color.RGBA

			if roundedRectSD(x, y, m, m, s-1-m, s-1-m, radius) <= 0.5 {
				col = pal.obsidian
			}
			if math.Abs(roundedRectSD(x, y, inset, inset, s-1-inset, s-1-inset, radius*3/4)) <= border/2 {
				col = pal.darkBlood
			}

			// Inverted pentagram: two points up, one down. Dark-blood
			// under-stroke for depth, infernal red core on top.
			pts := pentagramPoints(s)
			lineW := math.Max(2, s/42)
			for i := 0; i+1 < len(pentagramOrder); i++ {
				a := pts[pentagramOrder[i]]
				b := pts[pentagramOrder[i+1]]
				if segmentSD(x, y, a[0], a[1], b[0], b[1]) <= lineW {
					col = pal.darkBlood
				}
			}
			for i := 0; i+1 < len(pentagramOrder); i++ {
				a := pts[pentagramOrder[i]]
				b := pts[pentagramOrder[i+1]]
				if segmentSD(x, y, a[0], a[1], b[0], b[1]) <= lineW/2 {
					col = pal.infernalRed
				}
			}

			// Ember ring around the sigil.
			cx, cy := s/2.0, s/2.0
			ringR := s * 0.34 * 1.22
			dx, dy := x-cx, y-cy
			if math.Abs(math.Sqrt(dx*dx+dy*dy)-ringR) <= math.Max(1, s/96)/2 {
				col = pal.ember
			}

			// Gold caps on the two upturned horns (vertices 0 and 4).
			for _, idx := range []int{0, 4} {
				vx, vy := pts[idx][0], pts[idx][1]
				rr := math.Max(1, s/60)
				ddx, ddy := x-vx, y-vy
				if math.Sqrt(ddx*ddx+ddy*ddy) <= rr {
					col = pal.gold
				}
			}

			if col.A != 0 {
				img.SetRGBA(px, py, col)
			}
		}
	}
	return img
}

// pngBytes encodes img deterministically (Go's PNG encoder is
// deterministic for identical pixels).
func pngBytes(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// makeICO builds a multi-size ICO whose entries are PNG-encoded images
// (valid per the Vista+ ICO specification; modern Windows Explorer,
// shortcuts and the taskbar render PNG entries directly).
func makeICO(sizes []int, render func(int) *image.RGBA) ([]byte, error) {
	type entry struct {
		data []byte
	}
	entries := make([]entry, 0, len(sizes))
	for _, s := range sizes {
		data, err := pngBytes(render(s))
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry{data: data})
	}
	var header bytes.Buffer
	var tmp [8]byte
	binary.LittleEndian.PutUint16(tmp[0:2], 0) // reserved
	binary.LittleEndian.PutUint16(tmp[2:4], 1) // type icon
	binary.LittleEndian.PutUint16(tmp[4:6], uint16(len(entries)))
	header.Write(tmp[0:6])
	offset := 6 + 16*len(entries)
	for i, e := range entries {
		s := sizes[i]
		w := byte(s)
		h := byte(s)
		if s >= 256 {
			w = 0
			h = 0
		}
		header.WriteByte(w)
		header.WriteByte(h)
		header.WriteByte(0) // color palette
		header.WriteByte(0) // reserved
		header.WriteByte(1) // planes
		header.WriteByte(0)
		var le [4]byte
		binary.LittleEndian.PutUint16(le[0:2], 32) // bit depth
		header.Write(le[0:2])
		binary.LittleEndian.PutUint32(le[0:4], uint32(len(e.data)))
		header.Write(le[0:4])
		binary.LittleEndian.PutUint32(le[0:4], uint32(offset))
		header.Write(le[0:4])
		offset += len(e.data)
	}
	for _, e := range entries {
		header.Write(e.data)
	}
	return header.Bytes(), nil
}

// iconsetTable is the documented Apple iconset table (man iconutil,
// Apple TN): name -> required pixel dimensions. iconutil validates both
// directions — a missing canonical name and a file whose dimensions
// contradict its name both fail the icns conversion.
var iconsetTable = []struct {
	Name string
	PX   int
}{
	{"icon_16x16.png", 16},
	{"icon_16x16@2x.png", 32},
	{"icon_32x32.png", 32},
	{"icon_32x32@2x.png", 64},
	{"icon_128x128.png", 128},
	{"icon_128x128@2x.png", 256},
	{"icon_256x256.png", 256},
	{"icon_256x256@2x.png", 512},
	{"icon_512x512.png", 512},
	{"icon_512x512@2x.png", 1024},
}

func run(outDir, tokensPath string, stdout io.Writer) error {
	pal, err := loadPalette(tokensPath)
	if err != nil {
		return fmt.Errorf("palette: %w", err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}

	if err := writePNG(filepath.Join(outDir, "icon.png"), drawIcon(512, pal)); err != nil {
		return err
	}

	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	ico, err := makeICO(sizes, func(s int) *image.RGBA { return drawIcon(s, pal) })
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "icon.ico"), ico, 0o644); err != nil {
		return err
	}

	iconsetDir := filepath.Join(outDir, "iconset")
	if err := os.MkdirAll(iconsetDir, 0o755); err != nil {
		return err
	}
	canonical := map[string]bool{}
	for _, e := range iconsetTable {
		canonical[e.Name] = true
	}
	// Remove any stale non-canonical entry (e.g. the retired
	// icon_64x64.png) so the tracked set stays exactly the table.
	if stale, err := os.ReadDir(iconsetDir); err == nil {
		for _, de := range stale {
			if strings.HasSuffix(de.Name(), ".png") && !canonical[de.Name()] {
				_ = os.Remove(filepath.Join(iconsetDir, de.Name()))
			}
		}
	}
	for _, e := range iconsetTable {
		if err := writePNG(filepath.Join(iconsetDir, e.Name), drawIcon(e.PX, pal)); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "icon assets regenerated: %s\n", outDir)
	return nil
}

func writePNG(path string, img *image.RGBA) error {
	data, err := pngBytes(img)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func main() {
	out := flag.String("out", "", "output directory (default <repo>/assets/icon)")
	tokens := flag.String("tokens", "", "design tokens path (default <repo>/design/tokens.json)")
	flag.Parse()
	root := repoRoot()
	outDir := *out
	if outDir == "" {
		outDir = filepath.Join(root, "assets", "icon")
	}
	tokensPath := *tokens
	if tokensPath == "" {
		tokensPath = filepath.Join(root, "design", "tokens.json")
	}
	if err := run(outDir, tokensPath, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "gen_icon: %v\n", err)
		os.Exit(1)
	}
}

func repoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	for {
		if _, e := os.Stat(filepath.Join(dir, "go.mod")); e == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "."
		}
		dir = parent
	}
}
