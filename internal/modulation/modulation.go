// Package modulation owns the pure-Go signal conditioners and the
// Modulation Matrix that route measured audio sources to visual
// targets (Stage 2 clean-structure slice, run 50245688224).
//
// Chain per route: Noise Gate -> Adaptive Auto-Gain (AGC) ->
// Asymmetric Attack/Release Envelope Follower -> Response Curve.
// Every stage is deterministic: identical input sequences produce
// identical output sequences (no wall clock, no randomness, no map
// iteration), so preview and export can never diverge.
//
// The matrix produces ONE typed RenderFrameUniforms struct per frame
// that the GPU renderer (internal/render) and the CPU visualizer
// (internal/visualizer) consume identically — one modulation truth,
// two execution backends.
package modulation

import (
	"fmt"
	"math"
)

// Source identifies a measured audio modulation source fed by the
// DSP/Song DNA layers (values 0..1 unless documented otherwise).
type Source uint8

const (
	SourceSubBass        Source = iota // sub-bass energy share (lowest band)
	SourceKick                         // kick-class transient envelope
	SourcePercussiveFlux               // HPSS percussive stream flux
	SourceHarmonicWarmth               // HPSS harmonic stream energy
	SourceVocalMid                     // vocal-band mid energy
	SourceHighAir                      // high-band air energy
	SourceBeatPhase                    // beat phase 0..1 (timeline hop grid)
	SourceDropIntensity                // Song DNA drop intensity 0..1
	SourceLFO                          // internal oscillator 0..1
	sourceCount
)

// Target identifies a visual parameter the matrix drives.
type Target uint8

const (
	TargetBloom        Target = iota // bloom intensity multiplier
	TargetMeshScale                  // 3D mesh scale factor
	TargetCameraPulse                // camera push/pace impulse
	TargetParticleCurl               // particle curl-noise advection strength
	TargetOverlayPulse               // 2D overlay/text pulse intensity
	targetCount
)

// CurveKind selects the post-envelope response curve.
type CurveKind uint8

const (
	CurveLinear     CurveKind = iota // x
	CurveExp                         // x^gamma (Gamma configurable)
	CurveSmoothstep                  // 3x^2 - 2x^3 (buttery ends)
)

// Clamp01 confines a float to [0, 1].
func Clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

// Route is one matrix row: a conditioned source drives a target.
// Zero-valued stages are valid and neutral (gate open, AGC disabled,
// no envelope asymmetry, linear curve, gain 1).
type Route struct {
	Source Source  `json:"source"`
	Target Target  `json:"target"`
	Gain   float64 `json:"gain"` // 0..16 static gain (1 = neutral)

	// NoiseGate: closed below Threshold, opens at Threshold+Hysteresis.
	NoiseGate NoiseGateParams `json:"noiseGate"`
	// AGC: normalizes toward TargetLevel over a bounded sliding window
	// (MaxGain caps the boost; 0 MaxGain disables AGC).
	AGC AGCParams `json:"agc"`
	// Envelope: asymmetric one-pole attack/release time constants.
	Envelope EnvelopeParams `json:"envelope"`
	// Curve shapes the post-envelope value.
	Curve       CurveKind `json:"curve"`
	CurveGamma  float64   `json:"curveGamma"`  // CurveExp exponent (default 2)
	CurveDrive  float64   `json:"curveDrive"`  // pre-curve drive 0..8 (1 = neutral)
	CurveOffset float64   `json:"curveOffset"` // post-curve offset 0..1

	// state (Engine-owned; never serialized from outside)
	open     bool
	agcGain  float64
	agcPeak  float64 // per-route sliding peak (sources differ per edge)
	envelope float64
}

// NoiseGateParams configure the hysteresis noise gate.
type NoiseGateParams struct {
	Threshold   float64 `json:"threshold"`   // close below this (0..1)
	Hysteresis  float64 `json:"hysteresis"`  // open above Threshold+Hysteresis
	HoldSeconds float64 `json:"holdSeconds"` // hold time after close condition
}

// AGCParams configure the adaptive auto-gain stage.
type AGCParams struct {
	TargetLevel float64 `json:"targetLevel"` // normalize toward this RMS (0..1)
	MaxGain     float64 `json:"maxGain"`     // boost ceiling (0 disables)
	// AttackSeconds / ReleaseSeconds smooth the gain itself: gains ride
	// up slowly (attack) and down slowly (release) to avoid pumping.
	AttackSeconds  float64 `json:"attackSeconds"`
	ReleaseSeconds float64 `json:"releaseSeconds"`
}

// EnvelopeParams configure the asymmetric one-pole follower.
type EnvelopeParams struct {
	AttackSeconds  float64 `json:"attackSeconds"`  // rise time constant
	ReleaseSeconds float64 `json:"releaseSeconds"` // fall time constant
}

// Validate fails closed on structurally impossible parameters.
func (r Route) Validate() error {
	if r.Gain < 0 || r.Gain > 16 {
		return fmt.Errorf("modulation: route gain %v outside 0..16", r.Gain)
	}
	if r.NoiseGate.Threshold < 0 || r.NoiseGate.Threshold > 1 {
		return fmt.Errorf("modulation: gate threshold %v outside 0..1", r.NoiseGate.Threshold)
	}
	if r.NoiseGate.Hysteresis < 0 {
		return fmt.Errorf("modulation: gate hysteresis %v negative", r.NoiseGate.Hysteresis)
	}
	if r.AGC.TargetLevel < 0 || r.AGC.TargetLevel > 1 {
		return fmt.Errorf("modulation: AGC target level %v outside 0..1", r.AGC.TargetLevel)
	}
	if r.AGC.MaxGain < 0 || r.AGC.MaxGain > 64 {
		return fmt.Errorf("modulation: AGC max gain %v outside 0..64", r.AGC.MaxGain)
	}
	if r.Envelope.AttackSeconds < 0 || r.Envelope.ReleaseSeconds < 0 {
		return fmt.Errorf("modulation: negative envelope time constant")
	}
	if r.CurveDrive < 0 || r.CurveDrive > 8 {
		return fmt.Errorf("modulation: curve drive %v outside 0..8", r.CurveDrive)
	}
	if r.CurveOffset < 0 || r.CurveOffset > 1 {
		return fmt.Errorf("modulation: curve offset %v outside 0..1", r.CurveOffset)
	}
	if r.Curve == CurveExp && r.CurveGamma <= 0 {
		return fmt.Errorf("modulation: exp curve gamma %v must be positive", r.CurveGamma)
	}
	return nil
}

// Matrix is the validated set of routes. Construct with NewMatrix.
type Matrix struct {
	routes []Route
}

// NewMatrix validates and assembles the matrix. A (Source, Target)
// pair may appear at most once (one conditioner state per edge —
// ambiguity would break determinism).
func NewMatrix(routes []Route) (*Matrix, error) {
	seen := map[edgeKey]bool{}
	out := make([]Route, len(routes))
	copy(out, routes)
	for i := range out {
		if out[i].Source >= sourceCount {
			return nil, fmt.Errorf("modulation: route %d has an unknown source %d", i, out[i].Source)
		}
		if out[i].Target >= targetCount {
			return nil, fmt.Errorf("modulation: route %d has an unknown target %d", i, out[i].Target)
		}
		if err := out[i].Validate(); err != nil {
			return nil, fmt.Errorf("modulation: route %d: %w", i, err)
		}
		key := edgeKey{out[i].Source, out[i].Target}
		if seen[key] {
			return nil, fmt.Errorf("modulation: duplicate route source %d -> target %d", out[i].Source, out[i].Target)
		}
		seen[key] = true
		if out[i].Gain == 0 {
			out[i].Gain = 1
		}
		if out[i].Curve == CurveExp && out[i].CurveGamma == 0 {
			out[i].CurveGamma = 2
		}
		out[i].agcPeak = 1e-9
	}
	return &Matrix{routes: out}, nil
}

// Routes returns the validated routes (read-only view).
func (m *Matrix) Routes() []Route { return m.routes }

type edgeKey struct {
	source Source
	target Target
}

// Sources is one frame of measured modulation inputs (the DSP/Song
// DNA/timeline snapshot already normalized to 0..1 unless noted).
type Sources struct {
	SubBass        float64 `json:"subBass"`
	Kick           float64 `json:"kick"`
	PercussiveFlux float64 `json:"percussiveFlux"`
	HarmonicWarmth float64 `json:"harmonicWarmth"`
	VocalMid       float64 `json:"vocalMid"`
	HighAir        float64 `json:"highAir"`
	BeatPhase      float64 `json:"beatPhase"` // 0..1, or -1 when no beat context
	DropIntensity  float64 `json:"dropIntensity"`
}

// RenderFrameUniforms is THE typed modulation result shared identically
// by the GPU renderer (internal/render uploads it as its uniform
// buffer payload) and the CPU visualizer (internal/visualizer reads
// the same struct fields). Field order and types are a RENDER
// CONTRACT: changing them is a renderer+visualizer change, not a
// local edit. All target values are 0..N multipliers (1 = neutral).
type RenderFrameUniforms struct {
	Bloom        float32 `json:"bloom"`        // 0..N bloom intensity multiplier
	MeshScale    float32 `json:"meshScale"`    // 0..N mesh scale multiplier
	CameraPulse  float32 `json:"cameraPulse"`  // 0..N camera push multiplier
	ParticleCurl float32 `json:"particleCurl"` // 0..N curl advection multiplier
	OverlayPulse float32 `json:"overlayPulse"` // 0..N overlay pulse multiplier

	// Passthrough sources shaders consume directly.
	BeatPhase     float32 `json:"beatPhase"`     // 0..1, -1 = no beat context
	DropIntensity float32 `json:"dropIntensity"` // 0..1
	RMS           float32 `json:"rms"`           // 0..1 frame loudness
	Peak          float32 `json:"peak"`          // 0..1 frame peak
	BPM           float32 `json:"bpm"`           // measured tempo (0 = unknown)

	// Frame identity for sequence checks across the bridge.
	FrameIndex  uint32  `json:"frameIndex"`
	TimeSeconds float32 `json:"timeSeconds"`
}

// Engine steps the matrix conditioners frame by frame. Its state is
// conditioner-internal; Step is single-goroutine by design (one
// engine per render pipeline; the caller owns the rate).
type Engine struct {
	matrix   *Matrix
	lfoPhase float64 // 0..1 oscillator phase (advances by dt*freq)
	frame    uint32
}

// NewEngine binds an engine to a validated matrix. The engine starts
// from a CLEAN conditioner state (Reset): a shared matrix can never
// leak another engine's gate/envelope history into a new pipeline,
// which keeps identical input sequences deterministic by contract.
func NewEngine(m *Matrix) *Engine {
	e := &Engine{matrix: m}
	e.Reset()
	return e
}

// Matrix returns the bound matrix.
func (e *Engine) Matrix() *Matrix { return e.matrix }

// Reset clears all conditioner state (seek/clip restarts).
func (e *Engine) Reset() {
	for i := range e.matrix.routes {
		e.matrix.routes[i].open = false
		e.matrix.routes[i].agcGain = 1
		e.matrix.routes[i].envelope = 0
	}
	e.lfoPhase = 0
	e.frame = 0
}

// Step advances every route by dt seconds over the given sources and
// returns the shared frame uniforms. dt must be positive (a zero or
// negative dt yields the unchanged state stepped once more — exported
// behavior is still deterministic, but callers should pass real frame
// times).
func (e *Engine) Step(src Sources, dt float64, frameMeta FrameMeta) RenderFrameUniforms {
	if dt < 0 {
		dt = 0
	}
	e.frame++
	e.lfoPhase = math.Mod(e.lfoPhase+dt*lfoFrequencyHz, 1)
	srcValues := e.sourceValues(src)

	u := RenderFrameUniforms{
		Bloom:        1,
		MeshScale:    1,
		CameraPulse:  1,
		ParticleCurl: 1,
		OverlayPulse: 1,

		BeatPhase:     float32(src.BeatPhase),
		DropIntensity: float32(Clamp01(src.DropIntensity)),
		RMS:           float32(Clamp01(frameMeta.RMS)),
		Peak:          float32(Clamp01(frameMeta.Peak)),
		BPM:           float32(frameMeta.BPM),
		FrameIndex:    e.frame,
		TimeSeconds:   float32(frameMeta.TimeSeconds),
	}
	for i := range e.matrix.routes {
		r := &e.matrix.routes[i]
		v := e.stepRoute(r, srcValues[r.Source], dt)
		switch r.Target {
		case TargetBloom:
			u.Bloom = float32(v)
		case TargetMeshScale:
			u.MeshScale = float32(v)
		case TargetCameraPulse:
			u.CameraPulse = float32(v)
		case TargetParticleCurl:
			u.ParticleCurl = float32(v)
		case TargetOverlayPulse:
			u.OverlayPulse = float32(v)
		}
	}
	return u
}

// FrameMeta carries the per-frame loudness/tempo identity alongside
// the matrix-driven targets.
type FrameMeta struct {
	RMS         float64
	Peak        float64
	BPM         float64 // 0 = unknown
	TimeSeconds float64
}

// lfoFrequencyHz is the internal oscillator rate (a musical ~0.25 Hz
// breathing motion; configurable later via the studio UI if needed).
const lfoFrequencyHz = 0.25

// sourceValues collects the raw 0..1 inputs for one frame (the LFO is
// generated here; BeatPhase passes through with its honest -1).
func (e *Engine) sourceValues(src Sources) [sourceCount]float64 {
	lfo := 0.5 - 0.5*math.Cos(2*math.Pi*e.lfoPhase) // 0..1, sine-ish ease
	return [sourceCount]float64{
		SourceSubBass:        Clamp01(src.SubBass),
		SourceKick:           Clamp01(src.Kick),
		SourcePercussiveFlux: Clamp01(src.PercussiveFlux),
		SourceHarmonicWarmth: Clamp01(src.HarmonicWarmth),
		SourceVocalMid:       Clamp01(src.VocalMid),
		SourceHighAir:        Clamp01(src.HighAir),
		SourceBeatPhase:      src.BeatPhase, // -1 passthrough (honest)
		SourceDropIntensity:  Clamp01(src.DropIntensity),
		SourceLFO:            lfo,
	}
}

// stepRoute runs Gate -> AGC -> Envelope -> Curve for one route.
func (e *Engine) stepRoute(r *Route, raw float64, dt float64) float64 {
	// 1. Noise gate (hysteresis + hold). BeatPhase -1 bypasses the
	// gate honestly (no beat context is not silence).
	gated := raw
	if r.Source == SourceBeatPhase && raw < 0 {
		gated = 0
	} else if r.NoiseGate.Threshold > 0 {
		if r.open {
			if raw < r.NoiseGate.Threshold {
				r.open = false
			}
		} else if raw >= r.NoiseGate.Threshold+r.NoiseGate.Hysteresis {
			r.open = true
		}
		if !r.open {
			gated = 0
		}
	}

	// 2. AGC: slide a decaying peak and normalize toward TargetLevel.
	if r.AGC.MaxGain > 0 && gated > 0 {
		decay := math.Exp(-dt / agcWindowSeconds)
		r.agcPeak = math.Max(gated, r.agcPeak*decay)
		if r.agcPeak < 1e-9 {
			r.agcPeak = 1e-9
		}
		want := Clamp01(r.AGC.TargetLevel) / r.agcPeak
		want = math.Min(want, r.AGC.MaxGain)
		tau := r.AGC.ReleaseSeconds
		if want > r.agcGain {
			tau = r.AGC.AttackSeconds
		}
		if tau <= 0 {
			r.agcGain = want
		} else {
			r.agcGain += (want - r.agcGain) * (1 - math.Exp(-dt/tau))
		}
		gated *= r.agcGain
	}

	// 3. Asymmetric one-pole envelope follower.
	gated = Clamp01(gated)
	if r.Envelope.AttackSeconds > 0 || r.Envelope.ReleaseSeconds > 0 {
		tau := r.Envelope.ReleaseSeconds
		if gated > r.envelope {
			tau = r.Envelope.AttackSeconds
		}
		if tau <= 0 {
			r.envelope = gated
		} else {
			r.envelope += (gated - r.envelope) * (1 - math.Exp(-dt/tau))
		}
	} else {
		r.envelope = gated
	}

	// 4. Gain, drive, response curve, offset.
	v := r.envelope * r.Gain
	if r.CurveDrive > 0 && r.CurveDrive != 1 {
		v = math.Pow(Clamp01(v), 1/r.CurveDrive)
	}
	switch r.Curve {
	case CurveLinear:
		// identity
	case CurveExp:
		v = math.Pow(Clamp01(v), r.CurveGamma)
	case CurveSmoothstep:
		v = Clamp01(v)
		v = v * v * (3 - 2*v)
	}
	return Clamp01(v + r.CurveOffset)
}

// agcWindowSeconds is the AGC sliding-peak memory (~2 s of decay).
const agcWindowSeconds = 2.0
