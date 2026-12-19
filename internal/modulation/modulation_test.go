package modulation

// modulation_test.go — conditioner-chain semantics, matrix validation,
// uniform contract and determinism proofs for the modulation engine.
// Synthetic values only (labeled tests, per the repo honesty contract).

import (
	"math"
	"reflect"
	"testing"
)

func TestRouteValidationFailsClosed(t *testing.T) {
	bad := []Route{
		{Gain: -1}, // negative gain
		{Gain: 32}, // gain above 16
		{NoiseGate: NoiseGateParams{Threshold: 2}},    // threshold outside 0..1
		{NoiseGate: NoiseGateParams{Hysteresis: -1}},  // negative hysteresis
		{AGC: AGCParams{TargetLevel: 2}},              // target level outside 0..1
		{AGC: AGCParams{MaxGain: -1}},                 // negative max gain
		{Envelope: EnvelopeParams{AttackSeconds: -1}}, // negative tau
		{CurveDrive: 99},                              // drive above 8
		{CurveOffset: 2},                              // offset above 1
		{Curve: CurveExp, CurveGamma: -1},             // non-positive gamma
	}
	for i, r := range bad {
		if err := r.Validate(); err == nil {
			t.Errorf("route %d: expected a validation error, got nil", i)
		}
	}
	good := Route{Curve: CurveExp, CurveGamma: 2, CurveDrive: 1.5, CurveOffset: 0.1,
		NoiseGate: NoiseGateParams{Threshold: 0.1, Hysteresis: 0.05},
		AGC:       AGCParams{TargetLevel: 0.6, MaxGain: 4},
		Envelope:  EnvelopeParams{AttackSeconds: 0.02, ReleaseSeconds: 0.2},
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("valid route rejected: %v", err)
	}
}

func TestNewMatrixRejectsDuplicatesAndUnknownEdges(t *testing.T) {
	_, err := NewMatrix([]Route{
		{Source: SourceKick, Target: TargetBloom, Gain: 1},
		{Source: SourceKick, Target: TargetBloom, Gain: 2},
	})
	if err == nil {
		t.Fatal("duplicate (source, target) route must be rejected")
	}
	_, err = NewMatrix([]Route{{Source: sourceCount, Target: TargetBloom}})
	if err == nil {
		t.Fatal("unknown source must be rejected")
	}
	_, err = NewMatrix([]Route{{Source: SourceKick, Target: targetCount}})
	if err == nil {
		t.Fatal("unknown target must be rejected")
	}
}

func TestNoiseGateHysteresis(t *testing.T) {
	m, err := NewMatrix([]Route{{
		Source: SourceKick, Target: TargetBloom,
		NoiseGate: NoiseGateParams{Threshold: 0.2, Hysteresis: 0.1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(m)
	step := func(v float64) float32 {
		return e.Step(Sources{Kick: v}, 1.0/60, FrameMeta{}).Bloom
	}
	if got := step(0.05); got != 0 { // below threshold: closed
		t.Fatalf("gate must be closed below threshold, got %v", got)
	}
	if got := step(0.25); got != 0 { // inside the hysteresis band: still closed
		t.Fatalf("gate must stay closed inside the hysteresis band, got %v", got)
	}
	if got := step(0.35); got == 0 { // above threshold+hysteresis (0.3): opens
		t.Fatalf("gate must open above threshold+hysteresis, got %v", got)
	}
	if got := step(0.25); got == 0 { // within the band, already open: stays open
		t.Fatalf("gate must stay open inside the hysteresis band, got %v", got)
	}
	if got := step(0.05); got != 0 { // below threshold: closes again
		t.Fatalf("gate must close below threshold, got %v", got)
	}
}

func TestAGCNormalizesQuietPassage(t *testing.T) {
	m, err := NewMatrix([]Route{{
		Source: SourceVocalMid, Target: TargetOverlayPulse,
		AGC: AGCParams{TargetLevel: 0.8, MaxGain: 8},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(m)
	var last float32
	for i := 0; i < 600; i++ { // 10 s of a steady quiet 0.1 signal
		last = e.Step(Sources{VocalMid: 0.1}, 1.0/60, FrameMeta{}).OverlayPulse
	}
	if last < 0.6 { // AGC should have lifted the steady quiet signal
		t.Fatalf("AGC failed to normalize the quiet passage: last=%v", last)
	}
}

func TestEnvelopeAsymmetry(t *testing.T) {
	m, err := NewMatrix([]Route{{
		Source: SourcePercussiveFlux, Target: TargetParticleCurl,
		Envelope: EnvelopeParams{AttackSeconds: 0.001, ReleaseSeconds: 1.0},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(m)
	rise := e.Step(Sources{PercussiveFlux: 1}, 1.0/60, FrameMeta{}).ParticleCurl
	fall := e.Step(Sources{PercussiveFlux: 0}, 1.0/60, FrameMeta{}).ParticleCurl
	if rise < 0.5 {
		t.Fatalf("fast attack should track up almost instantly: %v", rise)
	}
	if fall < 0.95 {
		t.Fatalf("slow release should barely decay in one frame: %v", fall)
	}
}

func TestResponseCurves(t *testing.T) {
	// Linear: endpoint identity. Exp with gamma 2: 0.5 -> 0.25.
	// Smoothstep: S-shape, midpoint stays 0.5.
	lin, _ := NewMatrix([]Route{{Source: SourceLFO, Target: TargetBloom, Curve: CurveLinear}})
	eLin := NewEngine(lin)
	if got := eLin.Step(Sources{}, 1.0/60, FrameMeta{}).Bloom; got <= 0 || got >= 1 {
		t.Fatalf("linear LFO frame 1 outside (0,1): %v", got)
	}
	exp, _ := NewMatrix([]Route{{Source: SourceKick, Target: TargetBloom, Curve: CurveExp, CurveGamma: 2}})
	eExp := NewEngine(exp)
	if got := eExp.Step(Sources{Kick: 0.5}, 1.0/60, FrameMeta{}).Bloom; math.Abs(float64(got)-0.25) > 1e-6 {
		t.Fatalf("exp gamma 2 of 0.5 = %v, want 0.25", got)
	}
	sm, _ := NewMatrix([]Route{{Source: SourceKick, Target: TargetBloom, Curve: CurveSmoothstep}})
	eSm := NewEngine(sm)
	if got := eSm.Step(Sources{Kick: 0.5}, 1.0/60, FrameMeta{}).Bloom; math.Abs(float64(got)-0.5) > 1e-6 {
		t.Fatalf("smoothstep of 0.5 = %v, want 0.5", got)
	}
}

func TestMatrixTargetsAreIndependent(t *testing.T) {
	m, err := NewMatrix([]Route{
		{Source: SourceKick, Target: TargetBloom, Gain: 1},
		{Source: SourceSubBass, Target: TargetMeshScale, Gain: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(m)
	u := e.Step(Sources{Kick: 1, SubBass: 0}, 1.0/60, FrameMeta{})
	if u.Bloom <= u.MeshScale {
		t.Fatalf("kick-driven bloom must exceed the idle mesh scale: bloom=%v mesh=%v", u.Bloom, u.MeshScale)
	}
	if u.CameraPulse != 1 || u.ParticleCurl != 1 || u.OverlayPulse != 1 {
		t.Fatalf("unrouted targets must stay neutral at 1: %+v", u)
	}
}

func TestEngineDeterminism(t *testing.T) {
	run := func() []RenderFrameUniforms {
		m, err := NewMatrix([]Route{
			{Source: SourceKick, Target: TargetBloom, NoiseGate: NoiseGateParams{Threshold: 0.1, Hysteresis: 0.05},
				AGC: AGCParams{TargetLevel: 0.7, MaxGain: 4}, Envelope: EnvelopeParams{AttackSeconds: 0.01, ReleaseSeconds: 0.15}},
			{Source: SourceLFO, Target: TargetCameraPulse, Curve: CurveSmoothstep},
			{Source: SourceBeatPhase, Target: TargetOverlayPulse, Gain: 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		e := NewEngine(m)
		var out []RenderFrameUniforms
		for i := 0; i < 120; i++ {
			src := Sources{
				Kick:      math.Abs(math.Sin(float64(i) / 7)),
				SubBass:   0.3,
				BeatPhase: float64(i%30) / 30,
			}
			out = append(out, e.Step(src, 1.0/60, FrameMeta{RMS: 0.4, Peak: 0.7, BPM: 128, TimeSeconds: float64(i) / 60}))
		}
		return out
	}
	a, b := run(), run()
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("two identical runs diverged (stateful nondeterminism)")
	}
	// Sequence values: the kick transient sequence must produce a real
	// conditioned response (a routed target is a 0..1 conditioned
	// value, not the 1-neutral passthrough).
	maxBloom := float32(0)
	for _, u := range a {
		if u.Bloom > maxBloom {
			maxBloom = u.Bloom
		}
	}
	if maxBloom < 0.5 {
		t.Fatalf("no bloom response to the synthetic kick sequence (max bloom %v)", maxBloom)
	}
}

func TestUniformContractFields(t *testing.T) {
	m, _ := NewMatrix(nil) // empty matrix: all targets neutral
	e := NewEngine(m)
	u := e.Step(Sources{BeatPhase: -1, DropIntensity: 0.9}, 1.0/60,
		FrameMeta{RMS: 0.25, Peak: 0.8, BPM: 140, TimeSeconds: 3.5})
	if u.Bloom != 1 || u.MeshScale != 1 || u.CameraPulse != 1 || u.ParticleCurl != 1 || u.OverlayPulse != 1 {
		t.Fatalf("empty matrix must keep every target neutral: %+v", u)
	}
	if u.BeatPhase != -1 {
		t.Fatalf("honest no-beat passthrough broken: %v", u.BeatPhase)
	}
	if u.DropIntensity != 0.9 || u.RMS != 0.25 || u.Peak != 0.8 || u.BPM != 140 || u.TimeSeconds != 3.5 {
		t.Fatalf("frame meta passthrough broken: %+v", u)
	}
	if u.FrameIndex != 1 {
		t.Fatalf("frame index must start at 1: %d", u.FrameIndex)
	}
}

func TestEngineResetRestoresNeutral(t *testing.T) {
	m, _ := NewMatrix([]Route{{
		Source: SourceKick, Target: TargetBloom,
		Envelope: EnvelopeParams{AttackSeconds: 0.001, ReleaseSeconds: 5},
	}})
	e := NewEngine(m)
	e.Step(Sources{Kick: 1}, 1.0/60, FrameMeta{})
	e.Reset()
	u := e.Step(Sources{}, 1.0/60, FrameMeta{})
	if u.Bloom != 0 {
		t.Fatalf("reset must clear the envelope (silence -> no bloom), got %v", u.Bloom)
	}
	if e.frame != 1 {
		t.Fatalf("reset must restart the frame counter, got %d", e.frame)
	}
}
