package studio

// variation_test.go — studio-level fixtures for the per-generation
// variation seed policy and the regenerate action (run-47677074549
// mission section 4). Proven here:
//
//   - a NEW generation (no persisted plan, no lock) draws a fresh
//     non-zero crypto/rand seed with a "fresh generation" note;
//   - a rebuild of the SAME generation reuses the persisted plan's
//     seed (never a silent re-roll) and says so in the note;
//   - a user-locked seed overrides everything and is named as locked;
//   - RegenerateWorldPlan produces a DIFFERENT plan (new seed) for the
//     same analysis, persists it under the same path, and refuses
//     while the seed is locked or no analysis exists.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/dsp"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/mvplan"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/songdna"
)

func variationTestStudio(t *testing.T) *Studio {
	t.Helper()
	s, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func variationTestDNA() *songdna.DNA {
	return &songdna.DNA{
		Version:         2,
		Fingerprint:     "fp-studio-variation",
		Seed:            77,
		Brightness:      0.5,
		Punchiness:      0.6,
		Warmth:          0.4,
		RhythmicDrive:   0.7,
		Loudness:        0.5,
		DefaultMode:     "spectrum-ritual",
		PaletteIndex:    1,
		MotionStyle:     1,
		PulseResponse:   1.0,
		Smoothing:       0.3,
		ParticleDensity: 0.5,
		GlowIntensity:   1.0,
		SpectrumTilt:    0,
		Descriptor:      "studio variation probe",
	}
}

func variationTestAnalysis() *dsp.Analysis {
	return &dsp.Analysis{
		SchemaVersion:     3,
		SourceFingerprint: "fp-studio-variation",
		Duration:          90,
		SampleRate:        48000,
		Channels:          2,
		AnalyzerID:        dsp.AnalyzerIDV3,
		HopSeconds:        0.01,
		Rhythm:            &dsp.Rhythm{BPM: 124, TempoConfidence: 0.8, TempoReliable: true},
	}
}

// TestResolveVariationSeedFreshDrawsCryptoSeed: a new generation gets a
// fresh non-zero seed and an honest note.
func TestResolveVariationSeedFreshDrawsCryptoSeed(t *testing.T) {
	s := variationTestStudio(t)
	seed, reason := s.resolveVariationSeed("fp-studio-variation")
	if seed == 0 {
		t.Fatal("fresh generation resolved to the reserved zero seed")
	}
	if !strings.Contains(reason, "fresh generation") {
		t.Fatalf("fresh-generation note missing: %q", reason)
	}
	seed2, _ := s.resolveVariationSeed("fp-studio-variation-2")
	if seed2 == 0 || seed2 == seed {
		t.Fatalf("second fresh draw must differ: %d vs %d", seed, seed2)
	}
}

// TestResolveVariationSeedReusesPersistedGeneration: the repeatability
// contract — the persisted plan document's seed is reused verbatim.
func TestResolveVariationSeedReusesPersistedGeneration(t *testing.T) {
	s := variationTestStudio(t)
	dir := s.worldPlanDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("world-plan dir: %v", err)
	}
	doc := map[string]any{"trackFingerprint": "fp-studio-variation", "variationSeed": 424242}
	raw, _ := json.Marshal(doc)
	path := filepath.Join(dir, "fp-studio-variation.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("write persisted plan: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	seed, reason := s.resolveVariationSeed("fp-studio-variation")
	if seed != 424242 {
		t.Fatalf("persisted generation seed not reused: got %d want 424242", seed)
	}
	if !strings.Contains(reason, "persisted generation reused") {
		t.Fatalf("reuse note missing: %q", reason)
	}
	// A mismatched fingerprint is never trusted.
	other := map[string]any{"trackFingerprint": "someone-else", "variationSeed": 99}
	raw2, _ := json.Marshal(other)
	if err := os.WriteFile(filepath.Join(dir, "fp-studio-variation.json"), raw2, 0o644); err != nil {
		t.Fatalf("rewrite persisted plan: %v", err)
	}
	if seed3, _ := s.resolveVariationSeed("fp-studio-variation"); seed3 == 99 {
		t.Fatal("a foreign fingerprint's seed must never be adopted")
	}
}

// TestResolveVariationSeedLockedWins: the user-locked seed overrides
// both the fresh draw and the persisted document.
func TestResolveVariationSeedLockedWins(t *testing.T) {
	s := variationTestStudio(t)
	s.mu.Lock()
	s.creation.VariationSeed = 12345
	s.mu.Unlock()
	seed, reason := s.resolveVariationSeed("fp-studio-variation")
	if seed != 12345 {
		t.Fatalf("locked seed not honored: got %d want 12345", seed)
	}
	if !strings.Contains(reason, "user-locked") {
		t.Fatalf("locked note missing: %q", reason)
	}
}

// TestRegenerateWorldPlanNewVariation: the explicit variation action
// produces a different plan for the same analysis and persists it.
func TestRegenerateWorldPlanNewVariation(t *testing.T) {
	s := variationTestStudio(t)
	dna := variationTestDNA()
	full := variationTestAnalysis()
	s.mu.Lock()
	s.dna = dna
	s.fullAnalysis = full
	s.mu.Unlock()

	plan0, err := mvplan.Build(dna, full)
	if err != nil {
		t.Fatalf("baseline build: %v", err)
	}
	s.mu.Lock()
	s.worldPlan = plan0
	s.mu.Unlock()
	path0, err := s.persistWorldPlan(plan0)
	if err != nil {
		t.Fatalf("persist baseline: %v", err)
	}

	path1, err := s.RegenerateWorldPlan()
	if err != nil {
		t.Fatalf("regenerate: %v", err)
	}
	if path1 != path0 {
		t.Fatalf("regenerated plan changed the canonical path: %s vs %s", path1, path0)
	}
	p1 := s.WorldPlan()
	if p1 == nil || p1.VariationSeed == 0 || p1.Seed == plan0.Seed {
		t.Fatalf("regenerated plan is not a new variation: seed %d variation %d", p1.Seed, p1.VariationSeed)
	}
	if p1.Duration != plan0.Duration || p1.TempoBPM != plan0.TempoBPM {
		t.Fatal("measured DSP facts changed on regenerate")
	}
	raw, err := os.ReadFile(path1)
	if err != nil {
		t.Fatalf("read persisted regenerated plan: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("persisted plan is not valid JSON: %v", err)
	}
	if doc["variationSeed"].(float64) != float64(p1.VariationSeed) {
		t.Fatal("persisted plan does not carry the regenerated variation seed")
	}
}

// TestRegenerateWorldPlanRefusals: honest rejections for the no-analysis
// and locked-seed states (user-locked settings are never overridden).
func TestRegenerateWorldPlanRefusals(t *testing.T) {
	s := variationTestStudio(t)
	if _, err := s.RegenerateWorldPlan(); err == nil || !strings.Contains(err.Error(), "no measured v3 analysis") {
		t.Fatalf("no-analysis refusal missing, got: %v", err)
	}
	s.mu.Lock()
	s.dna = variationTestDNA()
	s.fullAnalysis = variationTestAnalysis()
	s.creation.VariationSeed = 555
	s.mu.Unlock()
	if _, err := s.RegenerateWorldPlan(); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("locked-seed refusal missing, got: %v", err)
	}
}
