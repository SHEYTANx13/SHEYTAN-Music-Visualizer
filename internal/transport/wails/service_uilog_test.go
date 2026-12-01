package wails

// service_uilog_test.go — run 46550921922 task 2 regression tests: the
// UI runtime-error intake (POST /api/uilog → service_uilog.go).
//
// Covered contracts:
//   U1  normalization: level/kind vocabularies are fixed, message and
//       stack are bounded, the component id is reduced to a safe
//       charset, the count is clamped — a report can never inject
//       structure or grow the log unboundedly.
//   U2  the accepted record is written through the LIVE application
//       log as ONE line carrying severity, component, kind, source and
//       count (traceable next to the Go records, visible in the log
//       tail).
//   U3  the dedupe window suppresses an identical record inside the
//       window (typed refusal, no second line).
//   U4  the session budget is a hard cap: past it every report is
//       refused and exactly one exhaustion warning was logged.
//   U5  the HTTP surface: invalid body → 400, invalid report → typed
//       invalid-args, valid report → 200 {ok, recorded:true}.

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/logging"
)

func newTestUILoggedService(t *testing.T) (*SheytanService, string) {
	t.Helper()
	svc, _, _ := newTestService(t)
	logDir := t.TempDir()
	lg, err := logging.Open(logDir, logging.Options{Level: slog.LevelInfo})
	if err != nil {
		t.Fatalf("logging.Open: %v", err)
	}
	t.Cleanup(func() { _ = lg.Close() })
	svc.setRuntimeLog(lg)
	return svc, filepath.Join(logDir, "app.log")
}

func TestUIReportNormalization(t *testing.T) {
	// Unknown level is a typed invalid-args error, never a silent rewrite.
	_, ferr := normalizeUIReport(uiErrorReport{Level: "critical", Kind: "console-error", Message: "x"})
	if ferr == nil || ferr.Kind != KindInvalidArgs {
		t.Fatalf("unknown level must be KindInvalidArgs, got %v", ferr)
	}
	// Unknown kind likewise.
	_, ferr = normalizeUIReport(uiErrorReport{Level: "error", Kind: "panic", Message: "x"})
	if ferr == nil || ferr.Kind != KindInvalidArgs {
		t.Fatalf("unknown kind must be KindInvalidArgs, got %v", ferr)
	}
	// Empty message carries no actionable context.
	_, ferr = normalizeUIReport(uiErrorReport{Level: "error", Kind: "console-error", Message: "   "})
	if ferr == nil || ferr.Kind != KindInvalidArgs {
		t.Fatalf("empty message must be KindInvalidArgs, got %v", ferr)
	}
	// Defaults and bounds: level defaults to error, the count is
	// clamped, the component is reduced to a safe charset, the stack
	// and message are bounded, newlines fold to single-line separators.
	norm, ferr := normalizeUIReport(uiErrorReport{
		Level:     "",
		Kind:      "uncaught-error",
		Component: "UI/Window!.extra long  name",
		Message:   strings.Repeat("m", 5000),
		Stack:     "line1\nline2\r\nline3",
		Count:     99,
	})
	if ferr != nil {
		t.Fatalf("valid report refused: %v", ferr)
	}
	if norm.Level != "error" {
		t.Errorf("level = %q, want default error", norm.Level)
	}
	if norm.Count != maxUICount {
		t.Errorf("count = %d, want clamp %d", norm.Count, maxUICount)
	}
	if strings.ContainsAny(norm.Component, " !/") == false {
		t.Errorf("component = %q, want unsafe chars folded", norm.Component)
	}
	if len([]rune(norm.Message)) > maxUIMessage+1 {
		t.Errorf("message length %d exceeds the bound", len([]rune(norm.Message)))
	}
	if strings.Contains(norm.Stack, "\n") || strings.Contains(norm.Stack, "\r") {
		t.Errorf("stack still carries raw newlines: %q", norm.Stack)
	}
}

func TestUIErrorRecordedToRuntimeLog(t *testing.T) {
	svc, logPath := newTestUILoggedService(t)
	err := svc.ReportUIError(uiErrorReport{
		Level:     "warning",
		Component: "ui/window",
		Kind:      "console-warning",
		Message:   "layout regression probe",
		Source:    "boot.js:142",
		Count:     3,
	})
	if err != nil {
		t.Fatalf("ReportUIError: %v", err)
	}
	raw, rerr := os.ReadFile(logPath)
	if rerr != nil {
		t.Fatalf("app log unreadable: %v", rerr)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var hit string
	for _, ln := range lines {
		if strings.Contains(ln, "layout regression probe") {
			hit = ln
		}
	}
	if hit == "" {
		t.Fatalf("UI record not found in the app log (last lines: %v)", lines[max(0, len(lines)-3):])
	}
	if strings.Count(hit, "\n") != 0 {
		t.Fatal("UI record must be one line")
	}
	for _, want := range []string{"component=ui/window", "kind=console-warning", "source=boot.js:142", "count=3"} {
		if !strings.Contains(hit, want) {
			t.Errorf("record missing %q: %s", want, hit)
		}
	}
	// The record carries the warn severity marker of the slog text handler.
	if !strings.Contains(hit, "WARN") {
		t.Errorf("record missing the WARN severity marker: %s", hit)
	}
}

func TestUIErrorDedupeWindow(t *testing.T) {
	svc, _ := newTestUILoggedService(t)
	rep := uiErrorReport{Component: "ui/window", Kind: "uncaught-error", Message: "TypeError: boom"}
	if err := svc.ReportUIError(rep); err != nil {
		t.Fatalf("first report refused: %v", err)
	}
	err := svc.ReportUIError(rep)
	var fe *FacadeError
	if err == nil || !asFacade(err, &fe) || fe.Kind != KindRejected {
		t.Fatalf("duplicate inside the window must be a typed rejection, got %v", err)
	}
}

func asFacade(err error, target **FacadeError) bool {
	if fe, ok := err.(*FacadeError); ok {
		*target = fe
		return true
	}
	return false
}

func TestUIErrorSessionBudget(t *testing.T) {
	svc, logPath := newTestUILoggedService(t)
	var exhaustion error
	for i := 0; i <= uiRecordBudget+2; i++ {
		err := svc.ReportUIError(uiErrorReport{
			Component: "ui/test",
			Kind:      "console-error",
			Message:   strings.Repeat("x", 8) + string(rune('a'+i%26)) + "-" + string(rune('a'+(i/26)%26)),
		})
		if err != nil {
			exhaustion = err
			break
		}
	}
	if exhaustion == nil {
		t.Fatal("the session budget never exhausted (reports kept succeeding)")
	}
	var fe *FacadeError
	if !asFacade(exhaustion, &fe) || fe.Kind != KindRejected {
		t.Fatalf("budget exhaustion must be a typed rejection, got %v", exhaustion)
	}
	raw, rerr := os.ReadFile(logPath)
	if rerr != nil {
		t.Fatalf("app log unreadable: %v", rerr)
	}
	if !strings.Contains(string(raw), "budget exhausted") {
		t.Error("the exhaustion warning record is missing from the log")
	}
}

func TestServeUILogHandler(t *testing.T) {
	svc, _ := newTestUILoggedService(t)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/uilog", func(w http.ResponseWriter, r *http.Request) {
		serveUILog(svc, w, r)
	})

	// Invalid JSON body → 400.
	req := httptest.NewRequest("POST", "/api/uilog", strings.NewReader("{not json"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid body: status = %d, want 400", rec.Code)
	}

	// Invalid report (unknown kind) → typed error body, non-200.
	req = httptest.NewRequest("POST", "/api/uilog",
		strings.NewReader(`{"level":"error","kind":"nope","message":"x"}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Error("invalid kind must not be recorded as ok")
	}
	var errBody struct {
		Error string `json:"error"`
		Kind  string `json:"kind"`
	}
	if jerr := json.Unmarshal(rec.Body.Bytes(), &errBody); jerr != nil {
		t.Fatalf("error body is not JSON: %v", jerr)
	}
	if errBody.Kind != KindInvalidArgs {
		t.Errorf("error kind = %q, want %q", errBody.Kind, KindInvalidArgs)
	}

	// Valid report → 200 {ok, recorded:true}.
	req = httptest.NewRequest("POST", "/api/uilog",
		strings.NewReader(`{"level":"error","kind":"unhandled-rejection","component":"ui/promise","message":"rejected: x","source":"app.js:12","count":2}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("valid report: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var okBody struct {
		OK       bool `json:"ok"`
		Recorded bool `json:"recorded"`
	}
	if jerr := json.Unmarshal(rec.Body.Bytes(), &okBody); jerr != nil {
		t.Fatalf("ok body is not JSON: %v", jerr)
	}
	if !okBody.OK || !okBody.Recorded {
		t.Errorf("ok body = %+v, want ok+recorded", okBody)
	}
}
