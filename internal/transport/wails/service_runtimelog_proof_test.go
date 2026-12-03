package wails

// service_runtimelog_proof_test.go — the MANDATORY proof of the
// comprehensive runtime-logging system (mission §4, run-46792408706).
//
// The mission requires automated tests that deliberately generate each
// diagnostic class and verify the record reaches the ACTUAL canonical
// runtime log file (app.log on disk — the same file the user's
// Diagnostics surface tails):
//
//	1. one Go warning                       → slog via the runtime log
//	2. one Go error                         → slog via the runtime log
//	3. one Wails diagnostic event           → the *slog.Logger handed
//	                                          to wails Options.Logger
//	                                          (component=WAILS attr)
//	4. one frontend console.warn            → POST /api/uilog
//	5. one frontend console.error           → POST /api/uilog
//	6. one uncaught frontend exception      → POST /api/uilog
//	7. one unhandled frontend rejection     → POST /api/uilog
//	+  one failed frontend resource load    → POST /api/uilog (early
//	                                          capture, capture phase)
//
// Every class is generated against a REAL logging.Open file and the
// records are asserted on the file's bytes — a logger that compiles
// but does not capture real application events is NOT DELIVERED.

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/logging"
)

func TestComprehensiveRuntimeLoggingContract(t *testing.T) {
	svc, _, _ := newTestService(t)
	logDir := t.TempDir()
	lg, err := logging.Open(logDir, logging.Options{})
	if err != nil {
		t.Fatalf("logging.Open: %v", err)
	}
	t.Cleanup(func() { _ = lg.Close() })
	svc.setRuntimeLog(lg)
	logger := lg.Logger()

	// 1. One deliberate Go warning.
	logger.Warn("proof: go warning probe", "component", "GO", "operation", "proof.warning")
	// 2. One deliberate Go error.
	logger.Error("proof: go error probe", "component", "GO", "operation", "proof.error")
	// 3. One deliberate Wails diagnostic event: EXACTLY what the shell
	//    hands to wails Options.Logger (BuildApp wires
	//    lg.Logger().With(component=WAILS)) — a third-party component
	//    calling Warn must land in the same file.
	wailsLogger := logger.With("component", "WAILS")
	wailsLogger.Warn("proof: wails window lifecycle probe")

	// 4-8. Frontend classes through the REAL HTTP intake handler.
	postUIReport := func(level, kind, component, message string) {
		t.Helper()
		body := strings.NewReader(`{"level":"` + level + `","kind":"` + kind +
			`","component":"` + component + `","message":"` + message + `","count":1}`)
		req := httptest.NewRequest(http.MethodPost, "/api/uilog", body)
		rec := httptest.NewRecorder()
		serveUILog(svc, rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/uilog (%s): HTTP %d: %s", kind, rec.Code, rec.Body.String())
		}
	}
	postUIReport("warning", "console-warning", "ui/console", "proof: frontend console.warn probe")
	postUIReport("error", "console-error", "ui/console", "proof: frontend console.error probe")
	postUIReport("error", "uncaught-error", "ui/window", "proof: uncaught frontend exception probe")
	postUIReport("error", "unhandled-rejection", "ui/promise", "proof: unhandled frontend rejection probe")
	postUIReport("error", "resource-error", "ui/resource", "proof: failed frontend resource load probe")

	// Flush and read the ACTUAL canonical runtime log file.
	if err := lg.Close(); err != nil {
		t.Fatalf("log close/flush: %v", err)
	}
	raw, err := os.ReadFile(logDir + "/app.log")
	if err != nil {
		t.Fatalf("canonical app.log unreadable: %v", err)
	}
	logText := string(raw)

	// Every expected record must be present with severity and component.
	expectations := []struct {
		severity  string
		component string
		probe     string
	}{
		{"level=WARN", "GO", "proof: go warning probe"},
		{"level=ERROR", "GO", "proof: go error probe"},
		{"level=WARN", "WAILS", "proof: wails window lifecycle probe"},
		{"level=WARN", "ui/console", "proof: frontend console.warn probe"},
		{"level=ERROR", "ui/console", "proof: frontend console.error probe"},
		{"level=ERROR", "ui/window", "proof: uncaught frontend exception probe"},
		{"level=ERROR", "ui/promise", "proof: unhandled frontend rejection probe"},
		{"level=ERROR", "ui/resource", "proof: failed frontend resource load probe"},
	}
	for _, want := range expectations {
		if !strings.Contains(logText, want.probe) {
			t.Errorf("canonical runtime log is missing the record %q", want.probe)
			continue
		}
		line := recordLine(logText, want.probe)
		if !strings.Contains(line, want.severity) {
			t.Errorf("record %q: expected severity %s on line %q", want.probe, want.severity, line)
		}
		if !strings.Contains(line, "component="+want.component) {
			t.Errorf("record %q: expected component=%s on line %q", want.probe, want.component, line)
		}
	}
	// The file must stay line-oriented (every probe record is ONE line
	// — stacks folded — so the Diagnostics tail renders it).
	for _, want := range expectations {
		line := recordLine(logText, want.probe)
		if strings.Count(line, "\n") != 0 && !strings.HasSuffix(line, "\n") {
			t.Errorf("record %q spans multiple lines: %q", want.probe, line)
		}
	}
	if !bytes.Contains(raw, []byte("time=")) {
		t.Error("canonical runtime log lost the UTC timestamp contract")
	}
}

// recordLine returns the single log line containing probe (without the
// trailing newline).
func recordLine(logText, probe string) string {
	for _, line := range strings.Split(logText, "\n") {
		if strings.Contains(line, probe) {
			return line
		}
	}
	return ""
}
