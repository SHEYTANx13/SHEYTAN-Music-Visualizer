// Package timeline owns the immutable, seek-friendly render timeline
// of an imported audio track (Stage 2 clean-structure slice, run
// 50245688224).
//
// A TrackTimeline is built ONCE per imported file and stores the
// pre-computed DSP frame series (the display hop grid), the optional
// hop-aligned beat-phase grid, the structural section markers, the
// parsed .lrc/.srt cues and the per-track Song DNA profile. Every
// later consumer — instant seeking, preview scrubbing, In/Out clip
// rendering and multi-aspect batch exports — samples this immutable
// snapshot through the deterministic SampleAt / FramesIn APIs without
// ever re-decoding the audio.
//
// Determinism rules (mirroring internal/dsp): SampleAt depends only on
// the stored content and the requested time — no wall clock, no map
// iteration, no randomness. Float math is plain float64 interpolation
// between hop-grid neighbors; event flags (onset) and spectrum bins
// come from the nearest frame and are never invented between frames.
//
// Immutability: Build transfers ownership of the caller's frame slice
// into the timeline (documented contract: the caller must not retain
// or mutate it afterwards); the timeline exposes read-only views and
// never mutates its own state after construction.
package timeline

import (
	"fmt"
	"sort"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/dsp"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/songdna"
)

// Section is a structural marker over media time (from the analysis
// layer's candidate structure: Intro, Verse, Drop, Breakdown, ...).
type Section struct {
	Start      time.Duration `json:"start"`
	End        time.Duration `json:"end"`
	Label      string        `json:"label"`
	Confidence float64       `json:"confidence"` // 0..1 evidence strength
}

// CueKind discriminates lyric cues from section-like text cues.
type CueKind uint8

const (
	// CueLyric is a sung/spoken lyric line (parsed .lrc/.srt).
	CueLyric CueKind = iota
	// CueSection is a structural text marker carried as a cue.
	CueSection
)

// Cue is a timed text event. End == 0 marks an OPEN cue: it stays
// active from Start until the next cue of the same kind begins (the
// .lrc convention); explicit ranges (the .srt convention) are honored
// as [Start, End).
type Cue struct {
	Start time.Duration `json:"start"`
	End   time.Duration `json:"end"` // 0 = open until the next cue
	Text  string        `json:"text"`
	Kind  CueKind       `json:"kind"`
}

// Clip is an inclusive In/Out render range over media time. Zero In
// and zero Out mean the full track (Out == 0 is interpreted as the
// timeline duration by the slicing APIs).
type Clip struct {
	In  time.Duration `json:"in"`
	Out time.Duration `json:"out"`
}

// Duration returns the clip length (Out-In).
func (c Clip) Duration() time.Duration { return c.Out - c.In }

// IsValid reports whether the clip's range is ordered and non-negative.
func (c Clip) IsValid() bool { return c.In >= 0 && c.Out >= c.In }

// Clamp confines the clip to [0, max] and returns the normalized copy.
func (c Clip) Clamp(max time.Duration) Clip {
	if c.In < 0 {
		c.In = 0
	}
	if max > 0 {
		if c.In > max {
			c.In = max
		}
		if c.Out > max || c.Out == 0 {
			c.Out = max
		}
	}
	if c.Out < c.In {
		c.Out = c.In
	}
	return c
}

// BuildOptions carries the pre-computed per-track evidence into Build.
//
// Frames OWNERSHIP: the slice is moved into the immutable timeline;
// the caller must not retain or mutate it after Build returns.
type BuildOptions struct {
	// Duration is the decoded audio duration (positive).
	Duration time.Duration
	// SampleRate is the decoded PCM sample rate (positive).
	SampleRate int
	// Frames are the pre-computed DSP display frames on a uniform hop
	// grid, sorted by non-decreasing Frame.Time. Owned after Build.
	Frames []dsp.Frame
	// BeatPhase is the optional hop-grid beat-phase series (0..1, or -1
	// when no usable beat context) aligned index-for-index with Frames
	// (the dsp.Analysis.Rhythm.BeatPhase layout). Nil disables it.
	BeatPhase []float32
	// Sections are structural markers; Build sorts them by Start.
	Sections []Section
	// Cues are lyric/section text events; Build sorts them by Start
	// (stable) so open-ended cues resolve deterministically.
	Cues []Cue
	// DNA is the optional per-track Song DNA profile.
	DNA *songdna.DNA
	// Fingerprint is the source audio fingerprint (identity evidence).
	Fingerprint string
}

// TrackTimeline is the immutable per-track render timeline. All
// methods are safe for concurrent use: the state is fixed after Build
// and every accessor returns views over constant data.
type TrackTimeline struct {
	duration    time.Duration
	sampleRate  int
	frames      []dsp.Frame
	beatPhase   []float32 // nil when unavailable
	sections    []Section // sorted by Start
	cues        []Cue     // sorted by Start (stable)
	dna         *songdna.DNA
	fingerprint string
}

// Build validates and assembles the immutable timeline. It fails
// closed on structurally invalid evidence (non-positive duration or
// sample rate, unsorted frames, mismatched beat-phase length, or an
// inverted cue/section range) so consumers never sample a corrupt
// snapshot.
func Build(opts BuildOptions) (*TrackTimeline, error) {
	if opts.Duration <= 0 {
		return nil, fmt.Errorf("timeline: duration must be positive, got %v", opts.Duration)
	}
	if opts.SampleRate <= 0 {
		return nil, fmt.Errorf("timeline: sample rate must be positive, got %d", opts.SampleRate)
	}
	for i := 1; i < len(opts.Frames); i++ {
		prev, cur := opts.Frames[i-1].Time, opts.Frames[i].Time
		if cur < prev {
			return nil, fmt.Errorf("timeline: frame %d time %v precedes frame %d time %v (unsorted)",
				i, time.Duration(cur*float64(time.Second)), i-1, time.Duration(prev*float64(time.Second)))
		}
	}
	if opts.BeatPhase != nil && len(opts.BeatPhase) != len(opts.Frames) {
		return nil, fmt.Errorf("timeline: beat phase length %d does not match frame count %d",
			len(opts.BeatPhase), len(opts.Frames))
	}
	for i, s := range opts.Sections {
		if s.End < s.Start {
			return nil, fmt.Errorf("timeline: section %d (%q) ends before it starts", i, s.Label)
		}
		if s.Start < 0 {
			return nil, fmt.Errorf("timeline: section %d (%q) starts before zero", i, s.Label)
		}
	}
	for i, c := range opts.Cues {
		if c.Start < 0 {
			return nil, fmt.Errorf("timeline: cue %d starts before zero", i)
		}
		if c.End != 0 && c.End < c.Start {
			return nil, fmt.Errorf("timeline: cue %d (%q) ends before it starts", i, c.Text)
		}
	}
	sections := append([]Section(nil), opts.Sections...)
	sort.SliceStable(sections, func(i, j int) bool { return sections[i].Start < sections[j].Start })
	cues := append([]Cue(nil), opts.Cues...)
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].Start < cues[j].Start })
	return &TrackTimeline{
		duration:    opts.Duration,
		sampleRate:  opts.SampleRate,
		frames:      opts.Frames,
		beatPhase:   opts.BeatPhase,
		sections:    sections,
		cues:        cues,
		dna:         opts.DNA,
		fingerprint: opts.Fingerprint,
	}, nil
}

// Duration is the decoded audio duration.
func (tt *TrackTimeline) Duration() time.Duration { return tt.duration }

// SampleRate is the decoded PCM sample rate.
func (tt *TrackTimeline) SampleRate() int { return tt.sampleRate }

// Fingerprint is the source audio fingerprint.
func (tt *TrackTimeline) Fingerprint() string { return tt.fingerprint }

// DNA returns the stored Song DNA profile (nil when unavailable).
func (tt *TrackTimeline) DNA() *songdna.DNA { return tt.dna }

// FrameCount is the stored hop-grid frame count.
func (tt *TrackTimeline) FrameCount() int { return len(tt.frames) }

// Hop is the uniform frame-grid step (0 when fewer than two frames).
func (tt *TrackTimeline) Hop() time.Duration {
	if len(tt.frames) < 2 {
		return 0
	}
	return time.Duration(tt.frames[1].Time*float64(time.Second)) -
		time.Duration(tt.frames[0].Time*float64(time.Second))
}

// Sections returns the sorted section markers (read-only view).
func (tt *TrackTimeline) Sections() []Section { return tt.sections }

// Cues returns the sorted cues (read-only view).
func (tt *TrackTimeline) Cues() []Cue { return tt.cues }

// Snapshot is the deterministic SampleAt result: interpolated scalar
// band values, the nearest frame (the authority for spectrum bins and
// the onset event flag), the interpolated beat phase and the active
// section/lyric text.
type Snapshot struct {
	Time      time.Duration `json:"time"`
	Frame     dsp.Frame     `json:"frame"`  // nearest hop-grid frame (bins/onset authority)
	Interp    float64       `json:"interp"` // 0..1 position toward the next frame (0 at the grid edge)
	RMS       float64       `json:"rms"`    // interpolated 0..1 band scalars
	Bass      float64       `json:"bass"`
	Mid       float64       `json:"mid"`
	Treble    float64       `json:"treble"`
	Centroid  float64       `json:"centroid"` // Hz
	Rolloff   float64       `json:"rolloff"`  // Hz
	Flux      float64       `json:"flux"`
	Onset     bool          `json:"onset"`     // nearest frame's event flag (never interpolated)
	BeatPhase float32       `json:"beatPhase"` // 0..1, or -1 when no usable beat context
	Section   string        `json:"section"`   // active structural section label ("" when none)
	Lyric     string        `json:"lyric"`     // active lyric cue text ("" when none)
}

// SampleAt returns the deterministic render snapshot at media time t.
// t is clamped to [0, Duration]; the result is a pure function of the
// timeline content and t (identical calls return identical values).
func (tt *TrackTimeline) SampleAt(t time.Duration) Snapshot {
	if t < 0 {
		t = 0
	}
	if t > tt.duration {
		t = tt.duration
	}
	snap := Snapshot{Time: t, BeatPhase: -1}
	if len(tt.frames) == 0 {
		return snap
	}
	// Binary search: last frame whose window start is <= t.
	i := sort.Search(len(tt.frames), func(k int) bool {
		return time.Duration(tt.frames[k].Time*float64(time.Second)) > t
	}) - 1
	if i < 0 {
		i = 0
	}
	snap.Frame = tt.frames[i]
	snap.Interp = 0
	scalars := func(a, b *dsp.Frame, frac float64) {
		snap.RMS = lerp(a.RMS, b.RMS, frac)
		snap.Bass = lerp(a.Bass, b.Bass, frac)
		snap.Mid = lerp(a.Mid, b.Mid, frac)
		snap.Treble = lerp(a.Treble, b.Treble, frac)
		snap.Centroid = lerp(a.Centroid, b.Centroid, frac)
		snap.Rolloff = lerp(a.Rolloff, b.Rolloff, frac)
		snap.Flux = lerp(a.Flux, b.Flux, frac)
	}
	if next := i + 1; next < len(tt.frames) {
		cur := tt.frames[i].Time
		nextT := tt.frames[next].Time
		if span := nextT - cur; span > 0 {
			frac := (t.Seconds() - cur) / span
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			snap.Interp = frac
			scalars(&tt.frames[i], &tt.frames[next], frac)
		} else {
			scalars(&tt.frames[i], &tt.frames[i], 0)
		}
	} else {
		scalars(&tt.frames[i], &tt.frames[i], 0)
	}
	snap.Onset = tt.frames[i].Onset
	// Beat phase: the hop grid is quantized 0..1 (-1 = no context).
	// Between two usable neighbors the phase interpolates linearly (it
	// is continuous); a -1 neighbor keeps the honest "no beat context".
	if tt.beatPhase != nil {
		ph := tt.beatPhase[i]
		if next := i + 1; next < len(tt.beatPhase) && snap.Interp > 0 {
			nph := tt.beatPhase[next]
			if ph < 0 || nph < 0 {
				ph = -1 // a no-context neighbor keeps the honest gap
			} else {
				ph = float32(lerp(float64(ph), float64(nph), snap.Interp))
			}
		}
		if ph < 0 {
			ph = -1
		}
		snap.BeatPhase = ph
	}
	snap.Section = tt.activeSection(t)
	snap.Lyric = tt.activeLyric(t)
	return snap
}

// FramesIn returns the read-only subslice of hop-grid frames covering
// [in, out] (clamped to the timeline). The returned slice aliases the
// timeline's internal storage and must be treated as read-only; batch
// exports sample it without re-decoding the audio.
func (tt *TrackTimeline) FramesIn(clip Clip) []dsp.Frame {
	if len(tt.frames) == 0 {
		return nil
	}
	clip = clip.Clamp(tt.duration)
	in, out := clip.In, clip.Out
	if out < in {
		out = in
	}
	lo := sort.Search(len(tt.frames), func(k int) bool {
		return time.Duration(tt.frames[k].Time*float64(time.Second)) >= in
	})
	hi := sort.Search(len(tt.frames), func(k int) bool {
		return time.Duration(tt.frames[k].Time*float64(time.Second)) > out
	})
	if hi < lo {
		hi = lo
	}
	return tt.frames[lo:hi:hi]
}

// activeSection returns the label of the section containing t (the
// last section with Start <= t whose End > t; the latest such section
// wins when markers overlap). "" when none applies.
func (tt *TrackTimeline) activeSection(t time.Duration) string {
	label := ""
	for _, s := range tt.sections {
		if s.Start > t {
			break
		}
		if s.End > t {
			label = s.Label
		}
	}
	return label
}

// activeLyric returns the text of the active lyric cue at t: the
// latest lyric with Start <= t whose range covers it — an explicit
// [Start, End) when End > 0, otherwise open-ended until the next
// lyric's Start (or the timeline end for the final cue). "" when none.
func (tt *TrackTimeline) activeLyric(t time.Duration) string {
	text := ""
	for i, c := range tt.cues {
		if c.Kind != CueLyric || c.Start > t {
			break
		}
		if c.End > 0 {
			if t < c.End {
				text = c.Text
			} else {
				text = "" // explicit range elapsed
			}
			continue
		}
		// Open-ended lyric: active until the next lyric cue starts.
		nextStart := time.Duration(1<<62 - 1)
		for _, n := range tt.cues[i+1:] {
			if n.Kind == CueLyric {
				nextStart = n.Start
				break
			}
		}
		if t < nextStart {
			text = c.Text
		}
	}
	return text
}

func lerp(a, b, frac float64) float64 { return a + (b-a)*frac }
