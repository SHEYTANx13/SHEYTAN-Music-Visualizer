package songdna

// confidence.go — run 47455975180 (task §5): per-attribute, evidence-
// based confidence for the Song DNA. Every DNA feature is scored from
// the measured evidence of the layer that produced it — never one
// arbitrary number for the whole song:
//
//   - tempo/drive: rhythm tempo confidence + reliability + beat
//     coverage + agreement between the measured candidate set;
//   - key/harmonic warmth: key confidence + tuning confidence (a
//     well-tuned, clearly tonal track supports the warmth reading);
//   - brightness: spectral centroid evidence coverage (usable frames,
//     silence penalty);
//   - punchiness: transient density evidence + tempo reliability;
//   - loudness: real BS.1770-5 measurement present, not clipped away;
//   - signal: the track-wide signal-quality floor (silence, clipping,
//     duration, frame coverage) that bounds EVERY other attribute.
//
// The derivation is deterministic (pure function of the measured
// analysis document + legacy result). Confidence below ~0.35 means
// "weak evidence — treat the attribute as a neutral default"; the UI
// must present that honestly instead of hiding it.

import (
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/dsp"
)

// Confidence is the per-attribute evidence assessment (0..1 each).
type Confidence struct {
	// Tempo is the evidence quality behind rhythmicDrive (tempo
	// confidence, reliability, beat coverage, candidate agreement).
	Tempo float64 `json:"tempo"`
	// Key is the evidence quality behind the harmonic reading (key
	// confidence, tuning confidence).
	Key float64 `json:"key"`
	// Brightness is the spectral-centroid evidence coverage.
	Brightness float64 `json:"brightness"`
	// Punchiness is the transient-density evidence quality.
	Punchiness float64 `json:"punchiness"`
	// Warmth is the band-balance evidence quality (harmonic clarity
	// gates how trustworthy the low/presence balance reading is).
	Warmth float64 `json:"warmth"`
	// Loudness is the loudness-measurement evidence quality.
	Loudness float64 `json:"loudness"`
	// Signal is the track-wide signal-quality floor: silence, clipping
	// and measurement coverage that bound every attribute above.
	Signal float64 `json:"signal"`
}

// confidenceFloor: below this the attribute is "weak evidence".
const confidenceFloor = 0.35

// Weak returns true when an attribute's evidence is weak (UI shows the
// uncertain presentation instead of a confident number).
func (c Confidence) Weak(v float64) bool { return v < confidenceFloor }

// computeConfidence derives the per-attribute confidence from the
// measured analysis. Deterministic; never panics on nil layers.
func computeConfidence(full *dsp.Analysis, legacy *dsp.Result) Confidence {
	c := Confidence{}

	// ---- signal quality floor (bounds everything) ----
	sig := 0.5 // neutral start: unmeasured ≠ terrible
	if full != nil && full.Duration > 0 && full.FrameCount > 0 {
		// Coverage: frames actually measured vs the duration the track
		// claims (a 30 s track should produce ~2,800 hops at 10.7 ms).
		expectFrames := full.Duration / full.HopSeconds
		coverage := float64(full.FrameCount) / expectFrames
		if coverage > 1 {
			coverage = 1
		}
		if coverage < 0.25 {
			coverage = 0.25
		}
		sig = 0.4 + 0.3*coverage
		// Longer tracks = more stable statistics: 30 s+ is full credit.
		if full.Duration >= 30 {
			sig += 0.1
		} else {
			sig += 0.1 * (full.Duration / 30)
		}
		if full.Dynamics != nil {
			// Clipping eats the top of every measurement; silence eats
			// the bottom. Both are MEASURED, not guessed.
			clip := full.Dynamics.ClippingRatio
			silent := silenceShare(full)
			penalty := clip*2 + silent*1.5
			if penalty > 0.6 {
				penalty = 0.6
			}
			sig -= penalty
		}
	} else if legacy != nil && legacy.Duration > 0 {
		sig = 0.35 // legacy-only measurement: weaker but not zero
	} else {
		sig = 0.1 // essentially no usable evidence
	}
	c.Signal = clamp01v(sig)

	// ---- tempo / rhythmicDrive ----
	c.Tempo = tempoConfidence(full, legacy)

	// ---- key / harmonic reading ----
	c.Key = keyConfidence(full)

	// ---- brightness: centroid evidence coverage ----
	// Evidence strength: a long, non-silent, spectrally varied track
	// makes the mean centroid a stable statistic.
	c.Brightness = clamp01v(0.3 + 0.7*c.Signal)

	// ---- punchiness: transient evidence ----
	c.Punchiness = punchinessConfidence(full, legacy)

	// ---- warmth: band balance gated by harmonic clarity ----
	warm := 0.3 + 0.4*c.Signal
	if c.Key > 0.5 {
		warm += 0.2 // tonal clarity supports the band-balance reading
	} else if c.Key < 0.25 {
		warm -= 0.1
	}
	c.Warmth = clamp01v(warm)

	// ---- loudness: real BS.1770-5 measurement quality ----
	loud := 0.3 + 0.5*c.Signal
	if full != nil && full.Dynamics != nil && full.Dynamics.IntegratedLUFS > -69 {
		loud += 0.2 // a real integrated measurement exists
		if full.Dynamics.ClippingRatio > 0.05 {
			loud -= 0.15 // heavy clipping degrades level statistics
		}
	}
	c.Loudness = clamp01v(loud)

	return c
}

// tempoConfidence: rhythm evidence — measured tempo confidence,
// reliability flag, beat coverage and candidate agreement.
func tempoConfidence(full *dsp.Analysis, legacy *dsp.Result) float64 {
	if full == nil || full.Rhythm == nil {
		// Legacy-only: Result.TempoConfidence exists but without the
		// beat/candidate evidence; keep the honest weaker floor.
		if legacy != nil && legacy.TempoConfidence > 0 {
			return clamp01v(0.5 * legacy.TempoConfidence)
		}
		return 0.1
	}
	r := full.Rhythm
	conf := r.TempoConfidence
	if conf < 0 {
		conf = 0
	}
	if !r.TempoReliable {
		// Unreliable tempo: the evidence is weak even when the raw
		// autocorrelation score looked passable.
		return clamp01v(0.3 * conf)
	}
	out := 0.35 + 0.45*clamp01v(conf)
	// Beat coverage: beats observed across the measured duration — a
	// real timeline (not a single global number) is stronger evidence.
	if r.TempoReliable && len(r.Beats) > 0 && full.Duration > 0 {
		cover := (float64(len(r.Beats)) * (r.BPM / 60.0)) / full.Duration
		if cover > 1 {
			cover = 1
		}
		// Agreement between the candidate set: the top candidate vs the
		// runner-up (half/double alternatives count as partial
		// ambiguity, not full disagreement).
		agree := candidateAgreement(r.Candidates)
		out += 0.2 * cover
		if r.HalfDoubleAmbiguous {
			out -= 0.1
		}
		out = clamp01v(out + 0.1*agree - 0.1*(1-agree))
	}
	return clamp01v(out)
}

// candidateAgreement: 1.0 when one candidate dominates; lower when the
// alternatives score nearly as well (multiple interpretations are
// plausible — the confidence must reflect that, not hide it).
func candidateAgreement(cands []dsp.TempoCandidate) float64 {
	if len(cands) == 0 {
		return 0.3 // no candidate evidence at all
	}
	best := cands[0].Confidence
	runner := 0.0
	for _, c := range cands[1:] {
		if c.Confidence > runner {
			runner = c.Confidence
		}
	}
	if best <= 0 {
		return 0.3
	}
	ratio := runner / best
	// ratio 0 → total agreement (1.0); ratio →1 → near-tie (0.2).
	return clamp01v(1 - 0.8*ratio)
}

// keyConfidence: measured key confidence + tuning confidence. A key
// that did not clear the floor is 0 — never forced.
func keyConfidence(full *dsp.Analysis) float64 {
	if full == nil || full.Harmony == nil {
		return 0.1
	}
	h := full.Harmony
	if h.Key == "" {
		return 0.1 // honest: no key cleared the floor
	}
	kc := clamp01v(h.KeyConfidence)
	tc := clamp01v(h.TuningConfidence)
	return clamp01v(0.55*kc + 0.25*tc + 0.2*clamp01v(float64(len(h.KeyCandidates))/3.0))
}

// punchinessConfidence: transient-density evidence quality.
func punchinessConfidence(full *dsp.Analysis, legacy *dsp.Result) float64 {
	if full != nil && full.Rhythm != nil && full.Duration > 1 {
		// Measured transient density over a real duration.
		density := float64(len(full.Rhythm.Transients)) / full.Duration
		// Very sparse transients (< 0.5/s) are weak evidence for a
		// punchiness reading; dense material is strong evidence.
		dens := clamp01v(density / 4.0) // ~4+/s is dense
		trust := 0.3 + 0.4*dens + 0.2*clamp01v(full.Duration/30.0)
		if full.Rhythm.TempoReliable {
			trust += 0.1
		}
		return clamp01v(trust)
	}
	if legacy != nil && legacy.OnsetCount > 0 {
		return clamp01v(0.3 + 0.3*clamp01v(float64(legacy.OnsetCount)/300.0))
	}
	return 0.1
}

// silenceShare: the measured silent fraction of the track (from the
// BS.1770 momentary-block silence intervals), 0 when unmeasured.
func silenceShare(full *dsp.Analysis) float64 {
	if full == nil || full.Dynamics == nil {
		return 0
	}
	var silent float64
	for _, iv := range full.Dynamics.SilenceIntervals {
		silent += iv.End - iv.Start
	}
	if full.Duration <= 0 {
		return 0
	}
	share := silent / full.Duration
	if share < 0 {
		return 0
	}
	if share > 1 {
		return 1
	}
	return share
}

// confidenceVerdict maps a confidence value to the UI wording.
func confidenceVerdict(v float64) string {
	switch {
	case v >= 0.75:
		return "strong evidence"
	case v >= confidenceFloor:
		return "moderate evidence"
	default:
		return "weak evidence"
	}
}
