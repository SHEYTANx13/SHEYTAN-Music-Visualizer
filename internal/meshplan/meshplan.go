// Package meshplan computes the deterministic mesh/geometry budget of
// the visualizer's render modes (run 46404135604 task: "add ui for
// Mesh computing").
//
// What it is: for the CURRENT visualizer configuration and a target
// resolution, Plan() derives the exact vertex/triangle/index budget a
// mesh-based renderer consumes to draw the same geometry the native
// renderers draw today. Every number is grounded in the REAL renderer
// geometry — the same constants internal/render and internal/visualizer
// actually draw with (the integrity test pins them 1:1):
//
//	visualizer.NumVizBins = 64   (bars, bloom columns, spectrogram columns)
//	radial segments       = 96   (internal/render cpu.go drawRadial)
//	particle cap          = 512  (internal/render scene.go MaxParticles)
//	spectrogram history   = 96   (internal/render scene.go SpecHistoryFrames)
//	tunnel rings          = 9    (internal/render modes_extra.go drawTunnel)
//	tunnel ring polygon   = 72 segments
//	waveform window       = 4 s × 60 pts/s = 240 samples
//	                              (internal/studio WaveformWindow ×
//	                               internal/dsp WaveformPointsPerSecond)
//
// What it is NOT: it is not a claim that any renderer draws meshes
// today. The native CPU renderer draws primitives directly and the
// GPU path draws a fullscreen triangle; the mesh budget is the scene
// runtime contract the blueprint (UI-MV-01 §05) consumes when the
// WebGL2 scene workstream is authorized. The plan states this itself —
// the UI renders it verbatim instead of implying mesh hardware work.
//
// The computation is deterministic: same config, same resolution,
// same plan — no clock, no randomness, no I/O.
package meshplan

import (
	"fmt"
	"math"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/visualizer"
)

// SchemaVersion is the mesh-plan contract version; consumers reject
// unknown versions instead of guessing field semantics.
const SchemaVersion = 1

// Renderer geometry constants (see the package comment for the exact
// provenance). They are pinned against the renderer packages by the
// integrity test; a renderer change that alters geometry must update
// both in the same change.
const (
	BinsPerFrame           = visualizer.NumVizBins // 64
	RadialSegments         = 96
	ParticleCap            = 512
	SpectrogramHistoryRows = 96
	TunnelRings            = 9
	TunnelRingSegments     = 72
	WaveformWindowSamples  = 240 // 4 s × dsp.WaveformPointsPerSecond (60)
)

// Byte model of the plan's vertex/index accounting. The web scene
// runtime contract (blueprint UI-MV-01 §05) sends interleaved
// position+color vertices; the budget uses that documented layout.
const (
	VertexBytesEach = 12 // 2 × float32 position + 4 × uint8 color
	IndexBytesEach  = 4  // uint32
)

// Budget is the mesh budget of ONE render layer (primary or
// background).
type Budget struct {
	Topology    string `json:"topology"`
	Vertices    int    `json:"vertices"`
	Triangles   int    `json:"triangles"`
	Indices     int    `json:"indices"`
	VertexBytes int    `json:"vertexBytes"`
	IndexBytes  int    `json:"indexBytes"`
	DrawCells   int    `json:"drawCells"` // renderer-native primitive count (bars, particles, line segments)
	Source      string `json:"source"`    // the grounded renderer fact this budget derives from
}

// Plan is the full mesh plan for one configuration and resolution.
type Plan struct {
	Schema     int      `json:"schema"`
	Mode       string   `json:"mode"`
	ModeLabel  string   `json:"modeLabel"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	ResClass   string   `json:"resClass"`
	Primary    Budget   `json:"primary"`
	Background *Budget  `json:"background,omitempty"`
	TotalVerts int      `json:"totalVertices"`
	TotalTris  int      `json:"totalTriangles"`
	TotalIndex int      `json:"totalIndices"`
	TotalBytes int      `json:"totalBytes"`
	Notes      []string `json:"notes"`
}

// Compute derives the deterministic mesh plan for cfg at width×height.
// The mode must be valid and the resolution bounded; callers surface
// errors verbatim (the service wraps them as typed FacadeError).
func Compute(cfg visualizer.Config, width, height int) (Plan, error) {
	if !visualizer.ValidMode(cfg.Mode) {
		return Plan{}, fmt.Errorf("meshplan: unknown mode %q", cfg.Mode)
	}
	if err := validResolution(width, height); err != nil {
		return Plan{}, err
	}
	primary := budgetFor(cfg.Mode, cfg.ParticleDensity)
	p := Plan{
		Schema:    SchemaVersion,
		Mode:      string(cfg.Mode),
		ModeLabel: cfg.Mode.DisplayName(),
		Width:     width,
		Height:    height,
		ResClass:  resolutionClass(width, height),
		Primary:   primary,
		Notes: []string{
			"the native renderers draw primitives directly; this plan is the mesh budget the blueprint UI-MV-01 scene runtime consumes — measured here, not yet rendered as meshes",
			fmt.Sprintf("geometry source: %s", primary.Source),
			fmt.Sprintf("vertex layout: %d B/vertex (2×float32 position + 4×uint8 color), %d B/index (uint32)", VertexBytesEach, IndexBytesEach),
		},
	}
	if visualizer.ValidMode(cfg.BackgroundLayer) && cfg.BackgroundLayer != visualizer.ModeNone {
		bg := budgetFor(cfg.BackgroundLayer, cfg.ParticleDensity)
		p.Background = &bg
		p.Notes = append(p.Notes, fmt.Sprintf("background layer %q (%s) adds its own budget; totals include both layers", string(cfg.BackgroundLayer), bg.Topology))
	}
	p.TotalVerts = p.Primary.Vertices
	p.TotalTris = p.Primary.Triangles
	p.TotalIndex = p.Primary.Indices
	p.TotalBytes = p.Primary.VertexBytes + p.Primary.IndexBytes
	if p.Background != nil {
		p.TotalVerts += p.Background.Vertices
		p.TotalTris += p.Background.Triangles
		p.TotalIndex += p.Background.Indices
		p.TotalBytes += p.Background.VertexBytes + p.Background.IndexBytes
	}
	return p, nil
}

func validResolution(w, h int) error {
	const (
		minDim = 64
		maxDim = 7680
	)
	if w < minDim || w > maxDim || h < minDim || h > maxDim {
		return fmt.Errorf("meshplan: resolution %dx%d out of bounds (each dimension %d..%d)", w, h, minDim, maxDim)
	}
	return nil
}

// resolutionClass names the export tier the resolution belongs to (the
// exact tiers the export pane offers); anything else is honest custom.
func resolutionClass(w, h int) string {
	switch {
	case w == 1280 && h == 720:
		return "hd"
	case w == 1920 && h == 1080:
		return "full-hd"
	case w == 2560 && h == 1440:
		return "qhd"
	case w == 3840 && h == 2160:
		return "uhd"
	default:
		return "custom"
	}
}

// budgetFor derives one layer's budget from the REAL renderer geometry.
// Quad-based modes are modeled as triangle lists (4 verts, 2 tris,
// 6 indices per quad); line/particle modes carry vertices without
// triangles.
func budgetFor(m visualizer.Mode, particleDensity float64) Budget {
	quad := func(n int, source string) Budget {
		return Budget{
			Topology:    "triangle-list",
			Vertices:    n * 4,
			Triangles:   n * 2,
			Indices:     n * 6,
			VertexBytes: n * 4 * VertexBytesEach,
			IndexBytes:  n * 6 * IndexBytesEach,
			DrawCells:   n,
			Source:      source,
		}
	}
	lines := func(strips int, source string) Budget {
		return Budget{
			Topology:    "line-strip",
			Vertices:    strips * WaveformWindowSamples,
			Triangles:   0,
			Indices:     0,
			VertexBytes: strips * WaveformWindowSamples * VertexBytesEach,
			IndexBytes:  0,
			DrawCells:   strips * (WaveformWindowSamples - 1),
			Source:      source,
		}
	}
	switch m {
	case visualizer.ModeBars:
		return quad(BinsPerFrame, fmt.Sprintf("spectrum bars: visualizer.NumVizBins=%d quads (one vertical gradient bar per perceptual bin)", BinsPerFrame))
	case visualizer.ModeRadial:
		return quad(RadialSegments, fmt.Sprintf("radial spectrum: %d ring segments (internal/render drawRadial)", RadialSegments))
	case visualizer.ModeWaveform:
		return lines(2, fmt.Sprintf("waveform: 2 strips (main + mirror ghost) × %d samples (4 s × dsp.WaveformPointsPerSecond)", WaveformWindowSamples))
	case visualizer.ModeParticles:
		target := int(math.Round(clamp01(particleDensity) * float64(ParticleCap)))
		return Budget{
			Topology:    "points",
			Vertices:    target,
			Triangles:   0,
			Indices:     0,
			VertexBytes: target * VertexBytesEach,
			IndexBytes:  0,
			DrawCells:   target,
			Source:      fmt.Sprintf("particle field: density %.2f × MaxParticles %d = %d points (internal/render UpdateParticles target)", particleDensity, ParticleCap, target),
		}
	case visualizer.ModeSpectrogram:
		return quad(SpectrogramHistoryRows*BinsPerFrame, fmt.Sprintf("spectrogram: %d rows × %d columns cells (SpecHistoryFrames × NumVizBins)", SpectrogramHistoryRows, BinsPerFrame))
	case visualizer.ModeTunnel:
		n := TunnelRings * TunnelRingSegments
		return Budget{
			Topology:    "line-loop",
			Vertices:    n,
			Triangles:   0,
			Indices:     0,
			VertexBytes: n * VertexBytesEach,
			IndexBytes:  0,
			DrawCells:   n,
			Source:      fmt.Sprintf("pulse tunnel: %d rings × %d segments closed loops (internal/render drawTunnel)", TunnelRings, TunnelRingSegments),
		}
	case visualizer.ModeRibbons:
		return lines(2, fmt.Sprintf("stereo wave ribbons: 2 stereo strips × %d samples", WaveformWindowSamples))
	case visualizer.ModeBloom:
		return quad(BinsPerFrame, fmt.Sprintf("frequency bloom: %d aurora column strips (NumVizBins)", BinsPerFrame))
	default:
		// Unreachable behind ValidMode; kept total so the switch can
		// never fall through silently.
		return quad(0, "unknown mode")
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
