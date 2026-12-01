package cilog

// collect_killclass_test.go — RUN 46433482212 repair fixtures.
//
// Three consecutive hosted macOS lanes (46334120368-era verify rewrite,
// 46404135604, 46433482212) died with a STARTed lane journal, no gate
// records and no step records — the exact signature of a lane killed
// mid-gates (job timeout / runner force-kill), whose only log evidence
// is the runner's own kill message. Those messages were invisible to
// errorPatterns, so the extract carried nothing nameable. These
// fixtures pin the kill-class grammar as error findings, and pin that
// ordinary build-tool output never trips it.

import (
	"strings"
	"testing"
)

func TestScanLogTextRunnerKillClassesAreErrorFindings(t *testing.T) {
	lines := []string{
		"The job running on runner mac-26 has exceeded the maximum execution time of 60 minutes.",
		"The runner has received a shutdown signal. This can happen when the runner service is stopped or a manually started run is canceled through the user interface.",
	}
	errs, warns := scanLogText(strings.Join(lines, "\n"), "build-macos", "kill-class", nil, nil)
	if len(errs) != 2 {
		t.Fatalf("expected 2 error findings for the two runner kill-class messages, got %d (%+v)", len(errs), errs)
	}
	if !strings.Contains(errs[0].line, "exceeded the maximum execution time") {
		t.Fatalf("first finding is not the timeout kill message: %q", errs[0].line)
	}
	if !strings.Contains(errs[1].line, "received a shutdown signal") {
		t.Fatalf("second finding is not the shutdown-signal message: %q", errs[1].line)
	}
	if len(warns) != 0 {
		t.Fatalf("kill-class messages must be errors, never warnings: %+v", warns)
	}
}

func TestScanLogTextBuildToolingDoesNotTripKillClasses(t *testing.T) {
	lines := []string{
		"go test -timeout 8m ./internal/cilog/",
		"echo the maximum execution time of the render loop is measured in frames",
		"NOTE: shutdown signal handling is exercised by internal/studio tests",
	}
	_, warns := scanLogText(strings.Join(lines, "\n"), "build-macos", "negative", nil, nil)
	// None of these lines may match: the runner phrases are unique, and
	// near-miss build-tool text must stay invisible to the kill class.
	if len(warns) != 0 {
		t.Fatalf("near-miss build-tool lines must not become warnings: %+v", warns)
	}
}

func TestScanLogTextWitnessJournalRecordsAreErrorFindings(t *testing.T) {
	// The verify step re-emits the durable lane journal with an "ERROR: "
	// prefix so the surviving witness segment carries the death location
	// even when the build step's own console segment is lost runner-side.
	lines := []string{
		"ERROR: lane journal: 2026-11-30T14:02:11Z START go-test",
		"ERROR: macOS lane died at or below gate 'go-test' (last journal START without a DONE/FAILRC/SKIP)",
	}
	errs, _ := scanLogText(strings.Join(lines, "\n"), "build-macos", "witness", nil, nil)
	if len(errs) != 2 {
		t.Fatalf("witness re-emit lines must be error findings, got %d", len(errs))
	}
}
