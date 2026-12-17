package wails

// fullscreen_wiring_test.go — fixtures for the Wails fullscreen wiring:
// the adapter's honest observed/requested mapping, the F11/Escape key
// bindings against a recording binder, the Escape-in-windowed-mode
// inertness rule and the startup persistence restore.

import (
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/fullscreen"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// apppathsSetConfigForTest redirects the apppaths resolver's config
// directory to the test temp dir for the duration of the test.
func apppathsSetConfigForTest(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("SHEYTAN_DATA_DIR", dir)
}

type fakeFullscreenWindow struct {
	full      bool
	w, h      int
	resized   []fullscreen.Size
	fullCalls []bool
}

func (f *fakeFullscreenWindow) IsFullscreen() bool { return f.full }
func (f *fakeFullscreenWindow) Fullscreen() application.Window {
	f.fullCalls = append(f.fullCalls, true)
	f.full = true
	return nil
}
func (f *fakeFullscreenWindow) UnFullscreen() {
	f.fullCalls = append(f.fullCalls, false)
	f.full = false
}
func (f *fakeFullscreenWindow) Size() (int, int) { return f.w, f.h }
func (f *fakeFullscreenWindow) SetSize(w, h int) application.Window {
	f.resized = append(f.resized, fullscreen.Size{Width: float32(w), Height: float32(h)})
	f.w, f.h = w, h
	return nil
}

type recordedBinding struct {
	binding  string
	callback func(w application.Window)
}

type fakeKeyBinder struct {
	bindings []recordedBinding
}

func (f *fakeKeyBinder) RegisterKeyBinding(binding string, cb func(window application.Window)) *application.WebviewWindow {
	f.bindings = append(f.bindings, recordedBinding{binding, cb})
	return nil
}

func TestAdapterMapsObservedAndGeometry(t *testing.T) {
	fw := &fakeFullscreenWindow{full: true, w: 1280, h: 800}
	ad := &wailsFullscreenWindow{win: fw}
	if !ad.FullScreen() {
		t.Fatal("FullScreen must report the OBSERVED platform state")
	}
	if s := ad.ContentSize(); s.Width != 1280 || s.Height != 800 {
		t.Fatalf("ContentSize = %+v", s)
	}
	ad.Resize(fullscreen.Size{Width: 960, Height: 600})
	if len(fw.resized) != 1 || fw.resized[0].Width != 960 || fw.resized[0].Height != 600 {
		t.Fatalf("Resize drift: %+v", fw.resized)
	}
	ad.SetFullScreen(false)
	if fw.full || len(fw.fullCalls) != 1 || fw.fullCalls[0] {
		t.Fatalf("SetFullScreen(false) must call UnFullscreen: %+v", fw)
	}
}

func TestF11TogglesAndEscapeExitsOnlyFullscreen(t *testing.T) {
	dir := t.TempDir()
	apppathsSetConfigForTest(t, dir)
	fw := &fakeFullscreenWindow{w: 800, h: 600}
	binder := &fakeKeyBinder{}
	ctrl := WireFullscreen(fw, binder, slog.Default())
	if ctrl == nil {
		t.Fatal("controller must be wired")
	}
	var f11, esc func(w application.Window)
	for _, b := range binder.bindings {
		switch b.binding {
		case "F11":
			f11 = b.callback
		case "Escape":
			esc = b.callback
		}
	}
	if f11 == nil || esc == nil {
		t.Fatalf("F11/Escape bindings missing: %+v", binder.bindings)
	}
	// Escape in windowed mode must be inert.
	esc(nil)
	if fw.full || ctrl.Desired() {
		t.Fatal("Escape in windowed mode must not change state")
	}
	// F11 enters fullscreen (persisted).
	f11(nil)
	if !fw.full {
		t.Fatalf("F11 must request fullscreen; observed=%v desired=%v", fw.full, ctrl.Desired())
	}
	// Escape exits and clears the persisted intent.
	esc(nil)
	if fw.full {
		t.Fatal("Escape must exit fullscreen")
	}
	// The cleared intent must persist: a fresh store (the SAME resolved
	// config path the wiring uses) must not restore fullscreen.
	store := fullscreen.NewFileStore(filepath.Join(dir, "config", "window-state.json"))
	if on, found, _ := store.LoadFullscreen(); found && on {
		t.Fatal("explicit exit must clear the persisted intent")
	}
}

func TestStartupRestoresPersistedIntent(t *testing.T) {
	dir := t.TempDir()
	apppathsSetConfigForTest(t, dir)
	store := fullscreen.NewFileStore(filepath.Join(dir, "config", "window-state.json"))
	if err := store.SaveFullscreen(true); err != nil {
		t.Fatal(err)
	}
	fw := &fakeFullscreenWindow{w: 800, h: 600}
	binder := &fakeKeyBinder{}
	if ctrl := WireFullscreen(fw, binder, slog.Default()); ctrl == nil {
		t.Fatal("controller must be wired")
	}
	if !fw.full {
		t.Fatal("persisted fullscreen intent must be re-applied at startup")
	}
}

func TestWireFullscreenNilSafe(t *testing.T) {
	if ctrl := WireFullscreen(nil, &fakeKeyBinder{}, slog.Default()); ctrl != nil {
		t.Fatal("nil window must yield a nil controller without side effects")
	}
	if ctrl := WireFullscreen(&fakeFullscreenWindow{}, nil, slog.Default()); ctrl != nil {
		t.Fatal("nil binder must yield a nil controller without side effects")
	}
}
