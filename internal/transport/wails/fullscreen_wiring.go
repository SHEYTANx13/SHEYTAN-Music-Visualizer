package wails

// fullscreen_wiring.go — attaches internal/fullscreen (the SINGLE
// fullscreen/window-state authority) to the Wails v3 shell window
// (roadmap fullscreen contract; run-48156893106 build-note slice).
//
// Contract:
//   - F11 toggles fullscreen through the controller (request ≠ fact:
//     the controller re-reads the OBSERVED state after every apply and
//     records requested-vs-observed with a reason).
//   - Escape exits fullscreen ONLY when the window is actually
//     fullscreen (observed), so the key never hijacks normal webview
//     UX; the user's explicit exit clears the persisted intent.
//   - The persisted intent (config/window-state.json) is re-applied at
//     startup via ApplyPersistedAtStartup.
//   - The controller is framework-agnostic; this file provides the
//     narrow platform adapter and the key bindings, nothing else.

import (
	"log/slog"
	"path/filepath"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/apppaths"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/fullscreen"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// fullscreenWindowSurface is the narrow Wails window surface the
// adapter needs. *application.WebviewWindow satisfies it; tests use
// fakes.
type fullscreenWindowSurface interface {
	IsFullscreen() bool
	Fullscreen() application.Window
	UnFullscreen()
	Size() (int, int)
	SetSize(width, height int) application.Window
}

// fullscreenKeyBinder registers window key bindings. *application.
// WebviewWindow satisfies it (RegisterKeyBinding); tests record the
// bindings with a fake.
type fullscreenKeyBinder interface {
	RegisterKeyBinding(binding string, callback func(window application.Window)) *application.WebviewWindow
}

// wailsFullscreenWindow adapts the Wails window to the framework-
// agnostic fullscreen.Window contract.
type wailsFullscreenWindow struct {
	win fullscreenWindowSurface
}

func (a *wailsFullscreenWindow) FullScreen() bool { return a.win.IsFullscreen() }

func (a *wailsFullscreenWindow) SetFullScreen(on bool) {
	if on {
		a.win.Fullscreen()
		return
	}
	a.win.UnFullscreen()
}

func (a *wailsFullscreenWindow) ContentSize() fullscreen.Size {
	w, h := a.win.Size()
	return fullscreen.Size{Width: float32(w), Height: float32(h)}
}

func (a *wailsFullscreenWindow) Resize(s fullscreen.Size) {
	a.win.SetSize(int(s.Width), int(s.Height))
}

// WireFullscreen attaches the fullscreen controller to the shell's
// main window: persisted intent restored at startup, F11 toggles,
// Escape exits (observed-fullscreen only). The store lives beside the
// other configuration files (config/window-state.json). Nil-safe for
// headless tests: a nil window returns a nil controller without any
// side effect.
func WireFullscreen(win fullscreenWindowSurface, binder fullscreenKeyBinder, lg *slog.Logger) *fullscreen.Controller {
	if win == nil || binder == nil {
		return nil
	}
	lay := apppaths.Resolve(apppaths.OSEnv())
	store := fullscreen.NewFileStore(filepath.Join(lay.Config, "window-state.json"))
	ctrl := fullscreen.New(&wailsFullscreenWindow{win: win}, store, lg)
	// F11: toggle (request recorded, observed state re-read by the
	// controller).
	binder.RegisterKeyBinding("F11", func(application.Window) {
		ctrl.Toggle("key:F11")
	})
	// Escape: user exit wins — but ONLY from actual fullscreen, so the
	// key stays inert in windowed mode.
	binder.RegisterKeyBinding("Escape", func(application.Window) {
		if ctrl.Observed() {
			ctrl.Exit("key:Escape")
		}
	})
	ctrl.ApplyPersistedAtStartup("startup")
	return ctrl
}
