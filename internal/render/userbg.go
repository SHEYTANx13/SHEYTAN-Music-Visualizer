package render

// userbg.go — the user background image overlay (run 46188188887 task:
// users add their own graphic assets to their music videos).
//
// Contract:
//   - The image is resolved through BackgroundImageLookup, a function
//     the application shell binds ONCE at startup to the user-asset
//     store (internal/userassets). The render package never touches the
//     filesystem itself: tests run without the binding, the shell binds
//     the real store, and a missing/failed lookup degrades to "no user
//     image this frame" — never to an error, never to a fake frame.
//   - The decoded source is cover-scaled to the frame size ONCE per
//     (id, width, height) and cached on the renderer (same single-
//     goroutine ownership as powScratch and faces: RenderFrame is
//     called from the render-loop goroutine that owns the renderer).
//   - The composite is the standard over-operator on premultiplied
//     RGBA with a deterministic dimming factor that pulses subtly with
//     the measured bass — media-time and frame-input driven, never
//     wall-clock, so preview and export render the identical image for
//     identical frame inputs.
//   - This is a CPU-renderer feature exactly like the mode background
//     layer (the GPU shader path covers the primary radial mode only);
//     the docs state that honestly.

import (
	"image"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/visualizer"
	xdraw "golang.org/x/image/draw"
)

// BackgroundImageLookup resolves a user-asset ID to a decoded image.
// The application shell binds it to internal/userassets at startup.
// Nil (tests, shells without a store) disables the feature.
var BackgroundImageLookup func(id string) (image.Image, bool)

// bgImageCache holds one renderer's frame-sized background image.
type bgImageCache struct {
	id  string
	w   int
	h   int
	img *image.RGBA
}

// userBGDim is the base dimming of the user image (the reactive modes
// must stay readable on top of it).
const userBGDim = 0.34

// userBGPulse is how far the measured bass may brighten the image.
const userBGPulse = 0.18

// drawUserBackground composites the configured user image behind the
// reactive layers. Everything that can fail degrades to "not drawn".
func (r *CPURenderer) drawUserBackground(c *canvas, in visualizer.FrameInput) {
	id := in.Config.BackgroundImageID
	if id == "" || BackgroundImageLookup == nil {
		return
	}
	src, ok := BackgroundImageLookup(id)
	if !ok || src == nil {
		return
	}
	if r.bgCache == nil || r.bgCache.id != id || r.bgCache.w != in.Width || r.bgCache.h != in.Height {
		r.bgCache = &bgImageCache{
			id:  id,
			w:   in.Width,
			h:   in.Height,
			img: coverScaleRGBA(src, in.Width, in.Height),
		}
	}
	if r.bgCache.img == nil {
		return
	}
	dim := userBGDim + userBGPulse*clamp01(in.Audio.Bass)
	alphaOver(c.img, r.bgCache.img, dim)
}

// coverScaleRGBA scales src to completely cover w x h (aspect ratio
// preserved, center crop) — the music-video convention for backgrounds.
func coverScaleRGBA(src image.Image, w, h int) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	// Scale so BOTH axes cover the frame, then center-crop.
	scale := maxFloat(float64(w)/float64(sw), float64(h)/float64(sh))
	cw, ch := int(float64(sw)*scale+0.5), int(float64(sh)*scale+0.5)
	if cw < w {
		cw = w
	}
	if ch < h {
		ch = h
	}
	scaled := image.NewRGBA(image.Rect(0, 0, cw, ch))
	xdraw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), src, sb, xdraw.Over, nil)
	offX := (cw - w) / 2
	offY := (ch - h) / 2
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy := y + offY
		if sy < 0 || sy >= ch {
			continue
		}
		srow := scaled.Pix[sy*scaled.Stride:]
		drow := out.Pix[y*out.Stride:]
		for x := 0; x < w; x++ {
			sx := x + offX
			if sx < 0 || sx >= cw {
				continue
			}
			drow[x*4+0] = srow[sx*4+0]
			drow[x*4+1] = srow[sx*4+1]
			drow[x*4+2] = srow[sx*4+2]
			drow[x*4+3] = srow[sx*4+3]
		}
	}
	return out
}

// alphaOver blends the premultiplied src over the premultiplied dst
// with a global alpha multiplier a (0..1):
//
//	sa' = srcA * a;  out = src*sa' + dst*(1-sa')  (per channel,
//	premultiplied values — no un-premultiply, no allocations).
func alphaOver(dst, src *image.RGBA, a float64) {
	if dst == nil || src == nil || a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	ai := int(a*256 + 0.5)
	w := dst.Bounds().Dx()
	if src.Bounds().Dx() < w {
		w = src.Bounds().Dx()
	}
	h := dst.Bounds().Dy()
	if src.Bounds().Dy() < h {
		h = src.Bounds().Dy()
	}
	for y := 0; y < h; y++ {
		drow := dst.Pix[y*dst.Stride:]
		srow := src.Pix[y*src.Stride:]
		for x := 0; x < w; x++ {
			o := x * 4
			sa := int(srow[o+3]) * ai / 256
			inv := 256 - sa
			drow[o+0] = uint8((int(srow[o+0])*ai + int(drow[o+0])*inv) / 256)
			drow[o+1] = uint8((int(srow[o+1])*ai + int(drow[o+1])*inv) / 256)
			drow[o+2] = uint8((int(srow[o+2])*ai + int(drow[o+2])*inv) / 256)
			drow[o+3] = uint8(sa + int(drow[o+3])*inv/256)
		}
	}
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
