package perfmon

import (
	"testing"
	"time"
)

// TestMonitorDelta uses the injected CPU-time hook so the delta math is
// proven without any platform dependency: the first sample is the
// honest baseline (nil percent + reason), the second sample reports the
// real percentage over the elapsed window.
func TestMonitorDelta(t *testing.T) {
	m := NewMonitor()
	calls := 0
	cpu := 0.0
	m.nowCPUFn = func() (float64, string, bool) {
		calls++
		return cpu, "test-clock", true
	}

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
		t.Fatalf("second sample must carry a real delta")
	}
	// 750ms CPU over the wall window between the two samples: the value
	// must be positive and finite (the window here is microseconds, so
	// the ratio itself is huge — that is physically consistent, the
	// injected jump includes CPU accumulated since process start).
	if *s2.CPUPercent <= 0 || isInfOrNaN(*s2.CPUPercent) {
		t.Fatalf("CPU delta not a positive finite number: %v", *s2.CPUPercent)
	}
	if s2.SampleEvery <= 0 {
		t.Fatalf("delta sample must record its window")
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
// (bounded reads), report no fabricated delta, and carry the exact
// too-small-window reason.
func TestMonitorFrozenClock(t *testing.T) {
	m := NewMonitor()
	frozen := time.Unix(0, 0)
	m.nowCPUFn = func() (float64, string, bool) { return 0, "test-clock", true }
	m.nowFn = func() time.Time { return frozen }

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

func isInfOrNaN(f float64) bool {
	return f != f || f > 1e308 || f < -1e308
}
