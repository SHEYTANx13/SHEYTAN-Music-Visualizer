package timeline

// timeline_test.go — determinism, seek correctness, clip slicing,
// cue/section resolution and fail-closed Build validation for the
// immutable render timeline. All fixtures are synthetic and labeled
// as such (the repo's honesty contract: synthetic signals only for
// labeled tests).

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/dsp"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/songdna"
)

// synthFrames builds a deterministic synthetic frame series: one frame
// per second with RMS ramping 0..1 and a known onset at 3s.
func synthFrames(n int) []dsp.Frame {
	frames := make([]dsp.Frame, n)
	for i := range frames {
		frames[i] = dsp.Frame{
			Time: float64(i),
			RMS:  float64(i) / float64(n-1),
			Bass: 0.1 * float64(i+1),
			Mid:  0.2,
		}
	}
	return frames
}

func TestBuildValidationFailsClosed(t *testing.T) {
	frames := synthFrames(4)
	cases := []struct {
		name string
		opts BuildOptions
	}{
		{"zero duration", BuildOptions{Duration: 0, SampleRate: 48000, Frames: frames}},
		{"negative duration", BuildOptions{Duration: -time.Second, SampleRate: 48000, Frames: frames}},
		{"zero sample rate", BuildOptions{Duration: time.Second, SampleRate: 0, Frames: frames}},
		{"unsorted frames", BuildOptions{
			Duration: 10 * time.Second, SampleRate: 48000,
			Frames: []dsp.Frame{{Time: 2}, {Time: 1}},
		}},
		{"beat phase length mismatch", BuildOptions{
			Duration: 10 * time.Second, SampleRate: 48000,
			Frames: frames, BeatPhase: []float32{0.1, 0.2},
		}},
		{"inverted section", BuildOptions{
			Duration: 10 * time.Second, SampleRate: 48000,
			Frames:   frames,
			Sections: []Section{{Start: 2 * time.Second, End: time.Second, Label: "bad"}},
		}},
		{"inverted cue", BuildOptions{
			Duration: 10 * time.Second, SampleRate: 48000,
			Frames: frames,
			Cues:   []Cue{{Start: 2 * time.Second, End: time.Second, Text: "bad"}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Build(tc.opts); err == nil {
				t.Fatalf("%s: expected an error, got nil", tc.name)
			}
		})
	}
}

func TestSampleAtIsDeterministicAndInterpolates(t *testing.T) {
	frames := synthFrames(11) // RMS 0..1 across 0..10 s
	tt, err := Build(BuildOptions{
		Duration:    10 * time.Second,
		SampleRate:  48000,
		Frames:      frames,
		Fingerprint: "synthetic-abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if tt.Duration() != 10*time.Second || tt.SampleRate() != 48000 {
		t.Fatalf("identity accessors wrong: %v %d", tt.Duration(), tt.SampleRate())
	}
	if tt.Fingerprint() != "synthetic-abc" {
		t.Fatalf("fingerprint wrong: %q", tt.Fingerprint())
	}
	if tt.FrameCount() != 11 || tt.Hop() != time.Second {
		t.Fatalf("frame grid wrong: n=%d hop=%v", tt.FrameCount(), tt.Hop())
	}
	// Exact frame time: at the grid edge the value IS the frame value.
	if got := tt.SampleAt(3 * time.Second); math.Abs(got.RMS-0.3) > 1e-9 || got.Interp != 0 {
		t.Fatalf("exact frame sample wrong: %+v", got)
	}
	// Midpoint between 3 s and 4 s interpolates to the average.
	got := tt.SampleAt(3500 * time.Millisecond)
	if math.Abs(got.RMS-0.35) > 1e-9 || math.Abs(got.Interp-0.5) > 1e-9 {
		t.Fatalf("midpoint interpolation wrong: rms=%v interp=%v", got.RMS, got.Interp)
	}
	// Clamping: beyond the end pins to the duration and the last frame.
	end := tt.SampleAt(99 * time.Second)
	if end.Time != 10*time.Second || math.Abs(end.RMS-1) > 1e-9 {
		t.Fatalf("end clamp wrong: %+v", end)
	}
	if start := tt.SampleAt(-5 * time.Second); start.Time != 0 || math.Abs(start.RMS) > 1e-9 {
		t.Fatalf("start clamp wrong: %+v", start)
	}
	// Determinism: the identical call returns the identical snapshot.
	a := tt.SampleAt(3250 * time.Millisecond)
	b := tt.SampleAt(3250 * time.Millisecond)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("SampleAt is not deterministic:\n%+v\n%+v", a, b)
	}
}

func TestSampleAtBeatPhaseHandling(t *testing.T) {
	n := 4
	frames := synthFrames(n)
	phase := []float32{0.0, 0.5, -1, 0.25}
	tt, err := Build(BuildOptions{
		Duration: 4 * time.Second, SampleRate: 48000, Frames: frames, BeatPhase: phase,
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		at   time.Duration
		want float32
	}{
		{0 * time.Second, 0.0},
		{500 * time.Millisecond, 0.25},  // 0.0 -> 0.5 interp
		{1500 * time.Millisecond, -1},   // usable -> -1 gap: honest no-context
		{2500 * time.Millisecond, -1},   // -1 -> usable stays -1
		{3750 * time.Millisecond, 0.25}, // last frame holds
	}
	for _, tc := range cases {
		if got := tt.SampleAt(tc.at).BeatPhase; got != tc.want {
			t.Errorf("beat phase at %v = %v, want %v", tc.at, got, tc.want)
		}
	}
}

func TestSampleAtSectionAndLyrics(t *testing.T) {
	frames := synthFrames(10)
	tt, err := Build(BuildOptions{
		Duration: 10 * time.Second, SampleRate: 48000, Frames: frames,
		Sections: []Section{
			{Start: 0, End: 4 * time.Second, Label: "Intro"},
			{Start: 4 * time.Second, End: 10 * time.Second, Label: "Drop"},
		},
		Cues: []Cue{
			{Start: 1 * time.Second, Text: "first line", Kind: CueLyric},                   // open-ended
			{Start: 3 * time.Second, End: 5 * time.Second, Text: "ranged", Kind: CueLyric}, // explicit range
			{Start: 6 * time.Second, End: 8 * time.Second, Text: "second", Kind: CueLyric}, // explicit range
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		at      time.Duration
		section string
		lyric   string
	}{
		{500 * time.Millisecond, "Intro", ""},
		{1500 * time.Millisecond, "Intro", "first line"}, // open cue active
		{2500 * time.Millisecond, "Intro", "first line"}, // still open (next starts at 3 s)
		{3500 * time.Millisecond, "Intro", "ranged"},     // explicit range overrides
		{4500 * time.Millisecond, "Drop", "ranged"},      // range continues across section boundary
		{5500 * time.Millisecond, "Drop", ""},            // range elapsed
		{6500 * time.Millisecond, "Drop", "second"},
		{8500 * time.Millisecond, "Drop", ""}, // elapsed
	}
	for _, tc := range cases {
		s := tt.SampleAt(tc.at)
		if s.Section != tc.section || s.Lyric != tc.lyric {
			t.Errorf("at %v: section=%q lyric=%q, want %q/%q", tc.at, s.Section, s.Lyric, tc.section, tc.lyric)
		}
	}
}

func TestFramesInClipSlicing(t *testing.T) {
	frames := synthFrames(20) // 0..19 s
	tt, err := Build(BuildOptions{Duration: 19 * time.Second, SampleRate: 48000, Frames: frames})
	if err != nil {
		t.Fatal(err)
	}
	got := tt.FramesIn(Clip{In: 3 * time.Second, Out: 7 * time.Second})
	if len(got) != 5 || got[0].Time != 3 || got[4].Time != 7 {
		t.Fatalf("clip slice wrong: n=%d first=%v last=%v", len(got), got[0].Time, got[len(got)-1].Time)
	}
	// Full-track clip and zero-Out clip both cover everything.
	if all := tt.FramesIn(Clip{}); len(all) != 20 {
		t.Fatalf("zero clip should cover the track, got %d", len(all))
	}
	// Out-of-range clip clamps to the timeline.
	if over := tt.FramesIn(Clip{In: 18 * time.Second, Out: 99 * time.Second}); len(over) != 2 {
		t.Fatalf("over-range clip wrong: n=%d", len(over))
	}
	// Inverted clip normalizes to the single point at In (Clamp's
	// documented behavior), not a panic.
	if inv := tt.FramesIn(Clip{In: 9 * time.Second, Out: 2 * time.Second}); len(inv) != 1 || inv[0].Time != 9 {
		t.Fatalf("inverted clip should normalize to the In point, got n=%d", len(inv))
	}
}

func TestBuildSortsSectionsAndCues(t *testing.T) {
	frames := synthFrames(5)
	tt, err := Build(BuildOptions{
		Duration: 5 * time.Second, SampleRate: 48000, Frames: frames,
		Sections: []Section{
			{Start: 3 * time.Second, End: 5 * time.Second, Label: "late"},
			{Start: 0, End: 3 * time.Second, Label: "early"},
		},
		Cues: []Cue{
			{Start: 2 * time.Second, Text: "b", Kind: CueLyric},
			{Start: 1 * time.Second, Text: "a", Kind: CueLyric},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if tt.Sections()[0].Label != "early" || tt.Cues()[0].Text != "a" {
		t.Fatalf("Build did not sort: %v %v", tt.Sections(), tt.Cues())
	}
}

func TestDNAAssociation(t *testing.T) {
	frames := synthFrames(3)
	dna := songdna.DeriveFromAnalysis("synthetic", nil, 7)
	tt, err := Build(BuildOptions{
		Duration: 3 * time.Second, SampleRate: 48000, Frames: frames, DNA: dna,
	})
	if err != nil {
		t.Fatal(err)
	}
	if tt.DNA() == nil {
		t.Fatal("DNA not associated")
	}
}

func TestConcurrentSampling(t *testing.T) {
	frames := synthFrames(64)
	tt, err := Build(BuildOptions{
		Duration: 64 * time.Second, SampleRate: 48000, Frames: frames,
		BeatPhase: make([]float32, 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := tt.SampleAt(17 * time.Second)
	done := make(chan struct{})
	for g := 0; g < 8; g++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for i := 0; i < 200; i++ {
				got := tt.SampleAt(17 * time.Second)
				if !reflect.DeepEqual(got, want) {
					panic("concurrent SampleAt diverged")
				}
			}
		}()
	}
	for g := 0; g < 8; g++ {
		<-done
	}
}
