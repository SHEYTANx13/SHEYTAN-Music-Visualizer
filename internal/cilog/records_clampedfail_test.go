package cilog

import "testing"

// Run 46404135604 repair: the capture-time ASCII contract clamps runs
// of three or more dashes to two, so go test's per-test failure lines
// arrive in captured logs as "-- FAIL: TestName (0.42s)". The collector
// previously matched only the raw "--- FAIL: " form (dead code for
// captured output), so a hosted go-test failure carried ONLY the
// package-level FAIL record — the failing test's name was structurally
// invisible in every record and finding. This pins the clamped-form
// record, the raw form, and the empty-name rejection.
func TestClampedGoTestFailRecord(t *testing.T) {
	r, ok := extractDiag("-- FAIL: TestMonitorDelta (0.00s)")
	if !ok {
		t.Fatalf("clamped -- FAIL line must parse as a record")
	}
	if r.Tool != "go-test" || r.Message != "test failure: TestMonitorDelta" {
		t.Fatalf("unexpected record: %+v", r)
	}
	if r.Severity != SevError {
		t.Fatalf("severity must be error")
	}
	if _, ok := extractDiag("--- FAIL: TestX (1.20s)"); !ok {
		t.Fatalf("raw --- FAIL form must still parse")
	}
	if _, ok := extractDiag("-- FAIL: "); ok {
		t.Fatalf("empty test name must not parse")
	}
}
