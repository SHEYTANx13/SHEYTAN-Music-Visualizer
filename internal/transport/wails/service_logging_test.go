package wails

// service_logging_test.go — run 46691002667 comprehensive runtime
// logging regressions: command outcomes land in the LIVE application
// log with the right severity, and contained panics are recorded
// instead of vanishing. These tests fail for the pre-fix state, where
// app.log carried nothing beyond the startup banner.

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/presentation"
)

// newTestRuntimeLog opens a real log file in a temp dir and returns a
// read-back helper. Same contract as the product shell (logging.Init).
func newTestRuntimeLog(t *testing.T) (*logging.Log, func() string) {
	t.Helper()
	dir := t.TempDir()
	lg, err := logging.Open(dir, logging.Options{Level: slog.LevelDebug})
	if err != nil {
		t.Fatalf("logging.Open: %v", err)
	}
	t.Cleanup(func() { _ = lg.Close() })
	read := func() string {
		raw, rerr := os.ReadFile(filepath.Join(dir, logging.FileName))
		if rerr != nil {
			t.Fatalf("read log: %v", rerr)
		}
		return string(raw)
	}
	return lg, read
}

// TestCommandFailuresAreLoggedBySeverity: an unknown command is a WARN
// input-class record; a refused export.start (no native dialog host in
// a headless context) is an ERROR record. Both must carry the command
// id and the reason. Before this fix neither existed anywhere.
func TestCommandFailuresAreLoggedBySeverity(t *testing.T) {
	svc, _, _ := newTestService(t)
	lg, read := newTestRuntimeLog(t)
	svc.setRuntimeLog(lg)

	err := svc.RunCommand("definitely-not-a-command", "")
	if err == nil {
		t.Fatal("unknown command must fail")
	}
	err = svc.RunCommand(string(presentation.CmdExportStart), "")
	if err == nil {
		t.Fatal("export.start without a dialog host must fail in a headless context")
	}

	out := read()
	if !strings.Contains(out, "level=WARN") || !strings.Contains(out, "operation=command.invalid") {
		t.Fatalf("unknown command must log a WARN command.invalid record, got:\n%s", out)
	}
	if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "operation=command.rejected") {
		t.Fatalf("refused export.start must log an ERROR command.rejected record, got:\n%s", out)
	}
	if !strings.Contains(out, "command=definitely-not-a-command") || !strings.Contains(out, "command=export.start") {
		t.Fatalf("records must carry the command id, got:\n%s", out)
	}
	if !strings.Contains(out, "msg=\"command failed\"") {
		t.Fatalf("records must use the categorized message, got:\n%s", out)
	}
}

// TestConsequentialCommandSuccessLogged: a mutating command that
// succeeds is part of the runtime story and logs an INFO record.
func TestConsequentialCommandSuccessLogged(t *testing.T) {
	svc, _, _ := newTestService(t)
	lg, read := newTestRuntimeLog(t)
	svc.setRuntimeLog(lg)

	if err := svc.RunCommand(string(presentation.CmdExportSubtitleClear), ""); err != nil {
		t.Fatalf("export.subtitle.clear must succeed: %v", err)
	}
	out := read()
	if !strings.Contains(out, "level=INFO") || !strings.Contains(out, "msg=\"command ok\"") {
		t.Fatalf("consequential success must log INFO command ok, got:\n%s", out)
	}
}

// TestConsequentialSuccessIsNotLoggedWithoutRuntimeLog: a headless
// service (no live log) must behave identically to before — nil log
// means no records and no panic.
func TestConsequentialSuccessIsNotLoggedWithoutRuntimeLog(t *testing.T) {
	svc, _, _ := newTestService(t)
	if err := svc.RunCommand(string(presentation.CmdExportSubtitleClear), ""); err != nil {
		t.Fatalf("command must succeed without a runtime log: %v", err)
	}
}

// TestLogPanicWritesContainedPanicRecord: the containment writer used
// by the /api/command handler and the mediatools installer records the
// panic value, the operation and a stack — never silent containment.
func TestLogPanicWritesContainedPanicRecord(t *testing.T) {
	svc, _, _ := newTestService(t)
	lg, read := newTestRuntimeLog(t)
	svc.setRuntimeLog(lg)

	svc.logPanic("test.op", "boom")
	out := read()
	for _, want := range []string{"level=ERROR", "msg=\"contained panic\"", "operation=test.op", "panic=boom", "stack="} {
		if !strings.Contains(out, want) {
			t.Fatalf("contained-panic record missing %q, got:\n%s", want, out)
		}
	}
}
