package perfmon

import (
	"testing"
	"time"
)

// TestMonitorDelta uses the injected CPU-time hook so the delta math is
// proven without any platform dependency: the first sample is the
// honest baseline (nil percent + reason), the second sample reports the
// real percentage over the elapsed window.
//
// Run 46404135604 repair: the wall clock is now INJECTED too. The
// former real-clock form raced the hosted Windows monotonic tick — the
// second sample could land inside the same coarse tick as the first,
// and the read-bounded advance wait could not cross the boundary on a
// runner where reads are cheap, so the honest "window too small" path
// failed this test as a coin flip (run 46334120368 green, run
// 46404135604 red, identical code). The delta MATH is pinned here with
// two distinct deterministic instants; the coarse-tick MECHANISM of
// waitRealWindow is pinned by TestMonitorDeltaCoarseClock; the bounded
// real-sleep fallback is pinned by TestMonitorSleepFallback; the
// frozen-clock honest boundary is pinned by TestMonitorFrozenClock.
func TestMonitorDelta(t *testing.T) {
	m := NewMonitor()
	cpuCalls := 0
	cpu := 0.0
	m.nowCPUFn = func() (float64, string, bool) {
		cpuCalls++
		return cpu, "test-clock", true
	}
	// The base anchors at the real present so the TRUE process-start
	// uptime assertion stays meaningful; the delta math depends only on
	// the deterministic 500µs offset between the two injected reads.
	t0 := time.Now()
	wallCalls := 0
	m.nowFn = func() time.Time {
		wallCalls++
		if wallCalls <= 1 {
			return t0
		}
		return t0.Add(500 * time.Microsecond)
	}
	m.sleepFn = func(time.Duration) {} // deterministic: no real waits

	s1 := m.Sample()
	if s1.CPUPercent != nil {
		t.Fatalf("first sample must be the baseline (nil CPUPercent): %v", *s1.CPUPercent)
	}
	if s1.CPUNote == "" {
		t.Fatalf("baseline sample must carry its reason")
	}
	if s1.Goroutines < 1 || s1.GOMAXPROCS < 1 {
		t.Fatalf("runtime counters must be present: goro=%d gomax=%d", s1.Goroutines, s1.GOMAXPROCS)
	}
	if s1.UptimeSeconds < 0 || s1.UptimeSource == "" {
		t.Fatalf("uptime must carry its anchor source: %v %q", s1.UptimeSeconds, s1.UptimeSource)
	}

	cpu = 750 // 750 ms CPU consumed since process start
	s2 := m.Sample()
	if s2.CPUPercent == nil {
		t.Fatalf("second sample must carry a real delta: %s", s2.CPUNote)
	}
	// 750ms CPU over the injected 500µs window: the value must be the
	// exact measured ratio (positive, finite), and the recorded window
	// must be the injected one — nothing estimated.
	want := (750.0 - 0.0) / 1000.0 / (500.0 * 1e-6) * 100.0
	if *s2.CPUPercent <= 0 || isInfOrNaN(*s2.CPUPercent) {
		t.Fatalf("CPU delta not a positive finite number: %v", *s2.CPUPercent)
	}
	if diff := *s2.CPUPercent - want; diff < -1e-6 || diff > 1e-6 {
		t.Fatalf("CPU delta %v differs from the injected-window value %v", *s2.CPUPercent, want)
	}
	if s2.SampleEvery != 500*time.Microsecond.Seconds() {
		t.Fatalf("delta sample must record its measured window, got %v", s2.SampleEvery)
	}
}

// TestMonitorUnavailable proves the honest unavailable path: a platform
// without a CPU-time source reports the reason, never a fake zero.
func TestMonitorUnavailable(t *testing.T) {
	m := NewMonitor()
	m.nowCPUFn = func() (float64, string, bool) {
		return 0, "no source on this platform", false
	}
	s1 := m.Sample()
	if s1.CPUPercent != nil || s1.CPUNote == "" {
		t.Fatalf("unavailable CPU time must be nil percent with the exact reason")
	}
	s2 := m.Sample()
	if s2.CPUPercent != nil {
		t.Fatalf("still unavailable on the second sample")
	}
}

// TestMonitorSourceChange restarts the baseline when the CPU-time
// source changes mid-flight (a reading that switches provenance can
// never produce a delta against a different anchor).
func TestMonitorSourceChange(t *testing.T) {
	m := NewMonitor()
	src := "source-a"
	m.nowCPUFn = func() (float64, string, bool) {
		return 10, src, true
	}
	if s := m.Sample(); s.CPUPercent != nil {
		t.Fatalf("first sample must be baseline")
	}
	src = "source-b"
	if s := m.Sample(); s.CPUPercent != nil {
		t.Fatalf("a provenance change must restart the baseline, not fake a delta")
	}
	src = "source-b"
	if s := m.Sample(); s.CPUPercent == nil {
		t.Fatalf("same provenance on the next sample must produce the delta")
	}
}

// TestGCStatsShape proves the GC fields are populated from the runtime
// without asserting on exact runtime behavior.
func TestGCStatsShape(t *testing.T) {
	m := NewMonitor()
	s := m.Sample()
	if s.NumGC == 0 && s.GCPauseNsAvg != 0 {
		t.Fatalf("no GC cycles recorded but an average pause exists")
	}
	if s.CollectedAt.IsZero() {
		t.Fatalf("snapshot must carry its collection instant")
	}
	if s.CollectedAt.Location() != time.UTC {
		t.Fatalf("snapshot instant must be UTC")
	}
}

// TestMonitorDeltaCoarseClock pins the run-46255704023 repair: on a
// coarse OS clock (Windows ~0.5 ms monotonic resolution per the
// official time package documentation), the second sample's wall read
// can land on the SAME tick as the previous sample. Sample must wait a
// bounded number of reads for the clock to advance so the delta is
// computed from a REAL window — never skipped, never faked.
func TestMonitorDeltaCoarseClock(t *testing.T) {
	m := NewMonitor()
	calls := 0
	m.nowCPUFn = func() (float64, string, bool) { return 0, "test-clock", true }
	m.nowFn = func() time.Time {
		calls++
		// Windows-like coarse tick: the first three reads return the
		// SAME instant, then the clock advances by one tick (0.5 ms).
		if calls <= 3 {
			return time.Unix(0, 0)
		}
		return time.Unix(0, 0).Add(time.Duration(calls-3) * 500 * time.Microsecond)
	}
	// Stub clock: the advance must come from the READS alone (no real
	// sleep) — this test pins the read-loop half of waitRealWindow.
	m.sleepFn = func(time.Duration) {}

	if s := m.Sample(); s.CPUPercent != nil {
		t.Fatalf("first sample must be the baseline")
	}
	// The second sample's first wall reads land on the stale tick, then
	// the tick advances — exactly the hosted-Windows signature.
	s2 := m.Sample()
	if s2.CPUPercent == nil {
		t.Fatalf("a coarse clock must not break the second sample: %s", s2.CPUNote)
	}
	if s2.SampleEvery <= 0 {
		t.Fatalf("the measured window must be recorded, got %v", s2.SampleEvery)
	}
}

// TestMonitorFrozenClock proves the honest boundary of the advance
// wait: a clock that NEVER advances (stub/frozen) must terminate
// (bounded reads, no-op sleep — never a real wait), report no
// fabricated delta, and carry the exact too-small-window reason.
func TestMonitorFrozenClock(t *testing.T) {
	m := NewMonitor()
	frozen := time.Unix(0, 0)
	m.nowCPUFn = func() (float64, string, bool) { return 0, "test-clock", true }
	m.nowFn = func() time.Time { return frozen }
	m.sleepFn = func(time.Duration) {}

	if s := m.Sample(); s.CPUPercent != nil {
		t.Fatalf("first sample must be the baseline")
	}
	s2 := m.Sample()
	if s2.CPUPercent != nil {
		t.Fatalf("a frozen clock must never produce a fabricated delta")
	}
	if s2.CPUNote == "" {
		t.Fatalf("the honest too-small-window reason must be present")
	}
}

// TestMonitorSleepFallback pins the run-46404135604 production repair:
// when the read budget alone cannot cross a coarse tick (cheap reads on
// a coarse-tick host — the exact hosted-Windows signature), the wait
// falls back to a bounded REAL sleep between read rounds, and the clock
// that advances across that sleep yields a REAL measured window. The
// sleep hook is injected, so the proof is deterministic: the clock
// advances exactly when the first sleep is recorded, and the recorded
// window is the slept duration — never estimated.
func TestMonitorSleepFallback(t *testing.T) {
	m := NewMonitor()
	m.nowCPUFn = func() (float64, string, bool) { return 0, "test-clock", true }
	base := time.Unix(100, 0)
	sleeps := 0
	slept := time.Duration(0)
	reads := 0
	m.nowFn = func() time.Time {
		reads++
		return base.Add(slept)
	}
	m.sleepFn = func(d time.Duration) {
		sleeps++
		if sleeps == 1 {
			// A real clock advances across the real wait; the stub
			// mirrors that deterministically (the reads alone never
			// advance it).
			slept = d
		}
	}

	if s := m.Sample(); s.CPUPercent != nil {
		t.Fatalf("first sample must be the baseline")
	}
	s2 := m.Sample()
	if sleeps == 0 {
		t.Fatalf("the read-budget miss must fall back to the bounded sleep")
	}
	if s2.CPUPercent == nil {
		t.Fatalf("a clock that advances across the sleep must yield a real delta: %s", s2.CPUNote)
	}
	if s2.SampleEvery != clockAdvanceSleep.Seconds() {
		t.Fatalf("the measured window must be the slept duration %v, got %v", clockAdvanceSleep.Seconds(), s2.SampleEvery)
	}
	if reads < 4097 {
		t.Fatalf("the fallback must exhaust the read budget first, reads=%d", reads)
	}
}

func isInfOrNaN(f float64) bool {
	return f != f || f > 1e308 || f < -1e308
}
