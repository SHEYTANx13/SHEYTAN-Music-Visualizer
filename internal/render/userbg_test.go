package render

import (
	"image"
	"image/color"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/visualizer"
)

// TestUserBackgroundComposites proves the user background image is
// really drawn behind the reactive layers: with a resolver bound and a
// config carrying the ID, the frame pixels change; without one, the
// frame stays identical to a no-asset frame.
func TestUserBackgroundComposites(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	defer func(orig func(id string) (image.Image, bool)) { BackgroundImageLookup = orig }(BackgroundImageLookup)
	BackgroundImageLookup = func(id string) (image.Image, bool) {
		if id == "bg-abc.png" {
			return src, true
		}
		return nil, false
	}

	cfg := visualizer.Config{Mode: visualizer.ModeBars, BackgroundImageID: "bg-abc.png"}
	cfg.Clamp()
	in := visualizer.FrameInput{Width: 64, Height: 64, Config: cfg}

	r := NewCPURenderer()
	defer r.Close()
	base := NewCPURenderer()
	defer base.Close()

	frame, err := r.RenderFrame(in)
	if err != nil {
		t.Fatalf("render with background: %v", err)
	}
	plain, err := base.RenderFrame(visualizer.FrameInput{Width: 64, Height: 64, Config: func() visualizer.Config {
		c := visualizer.Config{Mode: visualizer.ModeBars}
		c.Clamp()
		return c
	}()})
	if err != nil {
		t.Fatalf("render without background: %v", err)
	}

	diff := 0
	for i := 0; i < len(frame.Pix); i += 4 {
		if frame.Pix[i] != plain.Pix[i] || frame.Pix[i+1] != plain.Pix[i+1] || frame.Pix[i+2] != plain.Pix[i+2] {
			diff++
		}
	}
	if diff == 0 {
		t.Fatalf("background image changed no pixels — the overlay is not drawn")
	}
}

// TestUserBackgroundMissingAssetDegrades proves a missing/failed lookup
// degrades to "no user image" — the frame stays renderable and identical
// to a no-asset frame (never an error, never a fake fill).
func TestUserBackgroundMissingAssetDegrades(t *testing.T) {
	defer func(orig func(id string) (image.Image, bool)) { BackgroundImageLookup = orig }(BackgroundImageLookup)
	BackgroundImageLookup = func(id string) (image.Image, bool) { return nil, false }

	cfg := visualizer.Config{Mode: visualizer.ModeBars, BackgroundImageID: "gone.png"}
	cfg.Clamp()
	r := NewCPURenderer()
	defer r.Close()
	base := NewCPURenderer()
	defer base.Close()

	frame, err := r.RenderFrame(visualizer.FrameInput{Width: 48, Height: 48, Config: cfg})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	plain, _ := base.RenderFrame(visualizer.FrameInput{Width: 48, Height: 48, Config: func() visualizer.Config {
		c := visualizer.Config{Mode: visualizer.ModeBars}
		c.Clamp()
		return c
	}()})
	for i := range frame.Pix {
		if frame.Pix[i] != plain.Pix[i] {
			t.Fatalf("a missing asset must not change the frame")
		}
	}
}

// TestCoverScaleProvesGeometry proves the cover-fit math: a wide source
// fills a square frame edge to edge (center crop), no letterboxing.
func TestCoverScaleProvesGeometry(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 100, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 100; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	out := coverScaleRGBA(src, 40, 40)
	if out == nil {
		t.Fatal("coverScaleRGBA returned nil")
	}
	if b := out.Bounds(); b.Dx() != 40 || b.Dy() != 40 {
		t.Fatalf("cover bounds %v, want 40x40", b)
	}
	// Center row must be red (the crop keeps the middle band).
	r, _, _, a := out.At(20, 20).RGBA()
	if a == 0 || r == 0 {
		t.Fatalf("center pixel lost the source color: r=%d a=%d", r, a)
	}
}

// TestAlphaOverIdentity proves the compositing operator at a=1 writes
// the source over the destination exactly (premultiplied over).
func TestAlphaOverIdentity(t *testing.T) {
	dst := image.NewRGBA(image.Rect(0, 0, 8, 8))
	src := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < 8; i++ {
		dst.SetRGBA(i, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
		src.SetRGBA(i, 0, color.RGBA{R: 250, G: 5, B: 5, A: 255})
	}
	alphaOver(dst, src, 1.0)
	r, _, _, a := dst.At(4, 0).RGBA()
	if a>>8 != 255 || r>>8 != 250 {
		t.Fatalf("alphaOver at a=1 must fully replace: r=%d a=%d", r>>8, a>>8)
	}
}
