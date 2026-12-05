package songdna

// confidence_test.go — run 47455975180 (task §5): the per-attribute
// evidence confidence must (a) stay deterministic, (b) track the real
// strength of the measured evidence — strong rhythm/key evidence must
// score higher than weak evidence, silence/clipping must degrade the
// signal floor, and a missing key must never score like a confident
// one.

import (
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/dsp"
)

func fullWith(rhythm *dsp.Rhythm, harmony *dsp.Harmony, dyn *dsp.LoudnessSummary, dur float64, frames int) *dsp.Analysis {
	return &dsp.Analysis{
		Duration:   dur,
		HopSeconds: 0.0107,
		FrameCount: frames,
		Rhythm:     rhythm,
		Harmony:    harmony,
		Dynamics:   dyn,
	}
}

func TestConfidenceDeterministic(t *testing.T) {
	full := fullWith(&dsp.Rhythm{TempoConfidence: 0.8, TempoReliable: true,
		BPM: 120, Beats: make([]dsp.BeatEvent, 200),
		Candidates: []dsp.TempoCandidate{{BPM: 120, Confidence: 0.8}, {BPM: 60, Confidence: 0.4}}},
		&dsp.Harmony{Key: "A minor", KeyConfidence: 0.7, TuningConfidence: 0.8, KeyCandidates: make([]dsp.KeyCandidate, 3)},
		&dsp.LoudnessSummary{IntegratedLUFS: -14, ClippingRatio: 0.0},
		120, 11000)
	c1 := computeConfidence(full, &dsp.Result{TempoConfidence: 0.8, OnsetCount: 300})
	c2 := computeConfidence(full, &dsp.Result{TempoConfidence: 0.8, OnsetCount: 300})
	if c1 != c2 {
		t.Fatalf("confidence must be deterministic: %+v vs %+v", c1, c2)
	}
}

func TestConfidenceTracksEvidenceStrength(t *testing.T) {
	strongRhythm := &dsp.Rhythm{TempoConfidence: 0.85, TempoReliable: true, BPM: 120,
		Beats:      make([]dsp.BeatEvent, 240),
		Candidates: []dsp.TempoCandidate{{BPM: 120, Confidence: 0.85}}}
	weakRhythm := &dsp.Rhythm{TempoConfidence: 0.1, TempoReliable: false}
	strongHarmony := &dsp.Harmony{Key: "A minor", KeyConfidence: 0.85, TuningConfidence: 0.9,
		KeyCandidates: []dsp.KeyCandidate{{}, {}, {}}}
	noKey := &dsp.Harmony{Key: ""}

	strong := computeConfidence(fullWith(strongRhythm, strongHarmony, nil, 120, 11000), nil)
	weak := computeConfidence(fullWith(weakRhythm, noKey, nil, 120, 11000), nil)

	if strong.Tempo <= weak.Tempo {
		t.Fatalf("strong rhythm evidence must out-score weak: %.2f vs %.2f", strong.Tempo, weak.Tempo)
	}
	if strong.Key <= weak.Key {
		t.Fatalf("strong key evidence must out-score no-key: %.2f vs %.2f", strong.Key, weak.Key)
	}
	if strong.Tempo < 0.5 || strong.Key < 0.5 {
		t.Fatalf("strong evidence must be confident: tempo=%.2f key=%.2f", strong.Tempo, strong.Key)
	}
	if weak.Key > 0.2 {
		t.Fatalf("no-key must stay weak: %.2f", weak.Key)
	}
}

func TestConfidenceSilenceAndClippingDegradeSignal(t *testing.T) {
	clean := &dsp.LoudnessSummary{IntegratedLUFS: -14, ClippingRatio: 0.0,
		SilenceIntervals: nil}
	clipped := &dsp.LoudnessSummary{IntegratedLUFS: -14, ClippingRatio: 0.3,
		SilenceIntervals: []dsp.SilenceInterval{{Start: 0, End: 60}}}

	c1 := computeConfidence(fullWith(nil, nil, clean, 120, 11000), nil)
	c2 := computeConfidence(fullWith(nil, nil, clipped, 120, 11000), nil)
	if c2.Signal >= c1.Signal {
		t.Fatalf("silence+clipping must degrade the signal floor: %.2f vs %.2f", c2.Signal, c1.Signal)
	}
	if c1.Signal <= 0.5 {
		t.Fatalf("clean long track must have a solid signal floor: %.2f", c1.Signal)
	}
}

func TestConfidenceUnreliableTempoIsWeak(t *testing.T) {
	unreliable := &dsp.Rhythm{TempoConfidence: 0.5, TempoReliable: false}
	c := computeConfidence(fullWith(unreliable, nil, nil, 60, 5600), nil)
	if c.Tempo > 0.3 {
		t.Fatalf("unreliable tempo must be weak evidence, got %.2f", c.Tempo)
	}
}

func TestConfidenceHalfDoubleAmbiguityLowersTempo(t *testing.T) {
	clear := &dsp.Rhythm{TempoConfidence: 0.8, TempoReliable: true, BPM: 120,
		Beats:      make([]dsp.BeatEvent, 240),
		Candidates: []dsp.TempoCandidate{{BPM: 120, Confidence: 0.8}}}
	ambiguous := &dsp.Rhythm{TempoConfidence: 0.8, TempoReliable: true, BPM: 120,
		Beats:               make([]dsp.BeatEvent, 240),
		Candidates:          []dsp.TempoCandidate{{BPM: 120, Confidence: 0.8}, {BPM: 60, Confidence: 0.78}},
		HalfDoubleAmbiguous: true}
	c1 := computeConfidence(fullWith(clear, nil, nil, 120, 11000), nil)
	c2 := computeConfidence(fullWith(ambiguous, nil, nil, 120, 11000), nil)
	if c2.Tempo >= c1.Tempo {
		t.Fatalf("half/double ambiguity must lower tempo confidence: %.2f vs %.2f", c2.Tempo, c1.Tempo)
	}
}

func TestDNACarriesConfidence(t *testing.T) {
	d := DeriveFromAnalysis("fp", nil, 0) // legacy fallback path
	if d.Confidence.Signal <= 0 || d.Confidence.Signal > 1 {
		t.Fatalf("fallback DNA must carry a bounded confidence, got %+v", d.Confidence)
	}
	full := fullWith(nil, nil, nil, 60, 5600)
	full.Legacy = &dsp.Result{}
	d2 := DeriveFromAnalysis("fp", full, 0)
	if d2.Confidence == (Confidence{}) {
		t.Fatal("full-analysis DNA must carry non-zero confidence")
	}
}

func TestConfidenceVerdictWords(t *testing.T) {
	if confidenceVerdict(0.8) != "strong evidence" ||
		confidenceVerdict(0.5) != "moderate evidence" ||
		confidenceVerdict(0.2) != "weak evidence" {
		t.Fatal("verdict wording mismatch")
	}
	var c Confidence
	if !c.Weak(0.2) || c.Weak(0.5) {
		t.Fatal("weak threshold must match the floor")
	}
}
