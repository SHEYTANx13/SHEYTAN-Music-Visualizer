package meshplan

import (
	"encoding/json"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/render"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/visualizer"
)

// TestRendererGeometryIntegrity pins the plan's constants 1:1 against
// the packages that actually draw the geometry. A renderer change that
// alters the drawn geometry must update this plan in the same change —
// the plan would silently drift otherwise.
func TestRendererGeometryIntegrity(t *testing.T) {
	if BinsPerFrame != visualizer.NumVizBins {
		t.Fatalf("BinsPerFrame %d != visualizer.NumVizBins %d", BinsPerFrame, visualizer.NumVizBins)
	}
	if ParticleCap != render.MaxParticles {
		t.Fatalf("ParticleCap %d != render.MaxParticles %d", ParticleCap, render.MaxParticles)
	}
	if SpectrogramHistoryRows != render.SpecHistoryFrames {
		t.Fatalf("SpectrogramHistoryRows %d != render.SpecHistoryFrames %d", SpectrogramHistoryRows, render.SpecHistoryFrames)
	}
	if WaveformWindowSamples != 4*60 {
		t.Fatalf("WaveformWindowSamples %d != 4 s × dsp.WaveformPointsPerSecond", WaveformWindowSamples)
	}
}

// TestPlanEveryMode exercises all eight modes plus "none" background
// handling and asserts the exact grounded budgets for the quad modes.
func TestPlanEveryMode(t *testing.T) {
	for _, m := range visualizer.AllModes {
		cfg := visualizer.Config{Mode: m, BackgroundLayer: visualizer.ModeNone, ParticleDensity: 0.5}
		cfg.Clamp()
		p, err := Compute(cfg, 1920, 1080)
		if err != nil {
			t.Fatalf("mode %s: %v", m, err)
		}
		if p.Schema != SchemaVersion || p.Mode != string(m) || p.ResClass != "full-hd" {
			t.Fatalf("mode %s: plan header wrong: %+v", m, p)
		}
		if p.TotalVerts != p.Primary.Vertices || p.TotalBytes != p.Primary.VertexBytes+p.Primary.IndexBytes {
			t.Fatalf("mode %s: totals must equal the single primary layer", m)
		}
		switch m {
		case visualizer.ModeBars:
			if p.Primary.Vertices != 256 || p.Primary.Triangles != 128 || p.Primary.Indices != 384 {
				t.Fatalf("bars budget wrong: %+v", p.Primary)
			}
		case visualizer.ModeRadial:
			if p.Primary.Vertices != 384 || p.Primary.Triangles != 192 {
				t.Fatalf("radial budget wrong: %+v", p.Primary)
			}
		case visualizer.ModeSpectrogram:
			if p.Primary.DrawCells != SpectrogramHistoryRows*BinsPerFrame || p.Primary.Triangles != SpectrogramHistoryRows*BinsPerFrame*2 {
				t.Fatalf("spectrogram budget wrong: %+v", p.Primary)
			}
		case visualizer.ModeParticles:
			if p.Primary.DrawCells != 256 || p.Primary.Topology != "points" {
				t.Fatalf("particles budget wrong: %+v", p.Primary)
			}
		case visualizer.ModeTunnel:
			if p.Primary.Vertices != TunnelRings*TunnelRingSegments || p.Primary.Topology != "line-loop" {
				t.Fatalf("tunnel budget wrong: %+v", p.Primary)
			}
		case visualizer.ModeWaveform, visualizer.ModeRibbons:
			if p.Primary.Vertices != 2*WaveformWindowSamples || p.Primary.Topology != "line-strip" {
				t.Fatalf("%s budget wrong: %+v", m, p.Primary)
			}
		case visualizer.ModeBloom:
			if p.Primary.DrawCells != BinsPerFrame {
				t.Fatalf("bloom budget wrong: %+v", p.Primary)
			}
		}
	}
}

// TestPlanBackgroundLayer sums both layers (the CPU renderer really
// draws the dimmed background layer behind the primary one).
func TestPlanBackgroundLayer(t *testing.T) {
	cfg := visualizer.Config{Mode: visualizer.ModeBars, BackgroundLayer: visualizer.ModeParticles, BackgroundIntensity: 0.3, ParticleDensity: 1.0}
	cfg.Clamp()
	p, err := Compute(cfg, 1280, 720)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if p.Background == nil {
		t.Fatalf("background layer must carry its own budget")
	}
	if p.Background.DrawCells != ParticleCap {
		t.Fatalf("background particles at density 1.0 must be %d, got %d", ParticleCap, p.Background.DrawCells)
	}
	want := p.Primary.Vertices + p.Background.Vertices
	if p.TotalVerts != want {
		t.Fatalf("total vertices %d != primary+background %d", p.TotalVerts, want)
	}
	if p.ResClass != "hd" {
		t.Fatalf("1280x720 must classify as hd, got %s", p.ResClass)
	}
}

// TestPlanDeterministic proves same input -> byte-identical plan
// (no clock, no randomness, no map iteration in the JSON).
func TestPlanDeterministic(t *testing.T) {
	cfg := visualizer.Config{Mode: visualizer.ModeSpectrogram, BackgroundLayer: visualizer.ModeBars, BackgroundIntensity: 0.2}
	cfg.Clamp()
	a, err := Compute(cfg, 3840, 2160)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Compute(cfg, 3840, 2160)
	if err != nil {
		t.Fatal(err)
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Fatalf("plan is not deterministic")
	}
	if a.ResClass != "uhd" {
		t.Fatalf("4K must classify as uhd, got %s", a.ResClass)
	}
}

// TestPlanRejectsInvalid proves the honest error paths: unknown mode
// and out-of-bounds resolution never produce a plan.
func TestPlanRejectsInvalid(t *testing.T) {
	cfg := visualizer.Config{Mode: "bogus"}
	if _, err := Compute(cfg, 1920, 1080); err == nil {
		t.Fatalf("unknown mode must error")
	}
	cfg.Mode = visualizer.ModeBars
	for _, dim := range [][2]int{{0, 1080}, {1920, 0}, {100000, 1080}, {1920, 100000}} {
		if _, err := Compute(cfg, dim[0], dim[1]); err == nil {
			t.Fatalf("resolution %v must error", dim)
		}
	}
}
