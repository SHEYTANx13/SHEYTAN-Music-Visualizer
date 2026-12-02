package studio

// studio_logging_test.go — run 46691002667 comprehensive runtime
// logging regressions on the studio side: consequential lifecycle
// events are mirrored into the live application log with severity and
// operation categories, progress-class events stay out of the log,
// and contained play-sink panics are recorded (never silent).

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/playback"
)

func newTestStudioLog(t *testing.T) (*logging.Log, func() string) {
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

// TestEmitMirrorsConsequentialEventsIntoRuntimeLog: failures log as
// ERROR with the operation name, completions as INFO, and progress
// events never reach the log (high frequency, no new information).
func TestEmitMirrorsConsequentialEventsIntoRuntimeLog(t *testing.T) {
	s := &Studio{}
	lg, read := newTestStudioLog(t)
	s.SetRuntimeLog(lg)

	s.emit(Event{Kind: EventImportFailed, Message: "decode boom"})
	s.emit(Event{Kind: EventImportDone, Message: "track.wav imported"})
	s.emit(Event{Kind: EventImportProgress, Message: "chatty progress"})
	s.emit(Event{Kind: EventExportFailed, Message: "encoder died"})

	out := read()
	if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "operation=import.failed") {
		t.Fatalf("import failure must log ERROR import.failed, got:\n%s", out)
	}
	if !strings.Contains(out, "operation=export.failed") || !strings.Contains(out, "encoder died") {
		t.Fatalf("export failure must log ERROR export.failed with the reason, got:\n%s", out)
	}
	if !strings.Contains(out, "level=INFO") || !strings.Contains(out, "operation=import.done") {
		t.Fatalf("import completion must log INFO import.done, got:\n%s", out)
	}
	if strings.Contains(out, "import.progress") || strings.Contains(out, "chatty progress") {
		t.Fatalf("progress events must never reach the log, got:\n%s", out)
	}
	if !strings.Contains(out, "component=studio") {
		t.Fatalf("records must carry the studio component, got:\n%s", out)
	}
}

// TestEmitWithoutRuntimeLogIsNoop: headless studios (tests, fallback
// shells) behave exactly as before — no log, no panic.
func TestEmitWithoutRuntimeLogIsNoop(t *testing.T) {
	s := &Studio{}
	s.emit(Event{Kind: EventImportFailed, Message: "no log attached"})
}

// TestDeliverPlayEventLogsFailureAndSurvivesPanic: a failing play
// outcome lands in the log, a panicking sink is contained WITH a
// record, and delivery continues afterwards.
func TestDeliverPlayEventLogsFailureAndSurvivesPanic(t *testing.T) {
	s := &Studio{}
	lg, read := newTestStudioLog(t)
	s.SetRuntimeLog(lg)

	s.mu.Lock()
	s.playSink = func(playback.PlayEvent) { panic("sink exploded") }
	s.mu.Unlock()

	s.deliverPlayEvent(playback.PlayEvent{Kind: playback.EvFailed, Err: errString("device gone"), Detail: "stage=play"})
	out := read()
	if !strings.Contains(out, "operation=play.failed") || !strings.Contains(out, "device gone") {
		t.Fatalf("play failure must log ERROR play.failed with the reason, got:\n%s", out)
	}
	if !strings.Contains(out, "operation=play.sink.panic") || !strings.Contains(out, "sink exploded") {
		t.Fatalf("contained sink panic must be recorded, got:\n%s", out)
	}

	// The dispatcher must survive: a sane sink still receives events.
	var got int
	s.mu.Lock()
	s.playSink = func(playback.PlayEvent) { got++ }
	s.mu.Unlock()
	s.deliverPlayEvent(playback.PlayEvent{Kind: playback.EvDeviceSelected, Detail: "backend=silent"})
	if got != 1 {
		t.Fatalf("sink must still receive events after a contained panic (got=%d)", got)
	}
	if !strings.Contains(read(), "operation=play.device") {
		t.Fatal("device selection must be logged (INFO)")
	}
}

// errString is a tiny error implementation for the fixture above.
type errString string

func (e errString) Error() string { return string(e) }
