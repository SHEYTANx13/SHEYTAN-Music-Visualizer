//go:build purego && sheytan_nogpu

package wails

// app.go — the Wails v3 application wiring for the web shell.
//
// This file requires the purego build tag because the Wails v3
// application package compiles on linux/darwin only with either cgo or
// -tags purego (upstream internal/buildguard). The facade and the
// /api mux (service.go) stay toolkit-free and headless-testable; only
// the window lifecycle lives here. See doc.go for the boundary rules.

import (
	"fmt"
	"image"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/appicon"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/brand"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/jobs"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/playback"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/render"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/studio"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// BuildApp creates the single-window Wails application for the web
// shell: one SheytanService instance (registered as a Wails Service so
// the runtime binding path stays available to future slices) and one
// asset handler serving the embedded frontend plus the /api/* facade
// endpoints. It does NOT call app.Run; the caller owns the blocking
// run and the studio teardown.
func BuildApp(st *studio.Studio, lg *logging.Log) *application.App {
	svc := NewService(st)
	// Run 46168717789 log catcher: the shell owns the LIVE application
	// log; the diagnostics surface reports its real writer state and
	// diagnostics.export bundles the file. Nil (headless/tests) keeps
	// the honest resolution-based states.
	svc.setRuntimeLog(lg)

	// Run 46691002667 comprehensive runtime logging: the studio
	// mirrors its consequential lifecycle events into the SAME live
	// log (backend story), and contained playback-sink panics are
	// reported instead of swallowed. nil-safe: headless shells keep
	// the previous behavior (containment only).
	if lg != nil {
		st.SetRuntimeLog(lg)
		if logger := lg.Logger(); logger != nil {
			playback.PanicHook = func(op string, r any) {
				func() {
					defer func() { _ = recover() }()
					logger.Error("contained panic in playback delivery",
						slog.String("component", "playback"),
						slog.String("operation", op),
						slog.String("panic", fmt.Sprintf("%v", r)))
				}()
			}
			// Run-46792408706 comprehensive logging: contained panics
			// in job OnDone completion callbacks (internal/jobs) are
			// reported with the same discipline — the scheduler keeps
			// the job outcome; only the callback panic was silent.
			jobs.PanicHook = func(op string, r any) {
				func() {
					defer func() { _ = recover() }()
					logger.Error("contained panic in a job completion callback",
						slog.String("component", "jobs"),
						slog.String("operation", op),
						slog.String("panic", fmt.Sprintf("%v", r)))
				}()
			}
		}
	}

	appOpts := application.Options{
		Name:        brand.ProductName,
		Description: "SHEYTAN Music Visualizer BETA — web-technology shell (control/status surface; the web shell does not render the visualizer)",
		// Brand icon on the runtime surface (run 46121470729
		// icon task): Wails hands options.Icon to the platform
		// shell (Linux application_linux[_purego].go setIcon;
		// the about box and dialogs elsewhere). The
		// EXECUTION-FILE icon contract itself is carried by the
		// build lanes: Windows resource.syso (windres,
		// build-shell-resource gate), macOS AppIcon.icns
		// (iconutil, package-macos gate), Linux freedesktop
		// hicolor PNG in the portable package.
		Icon: appicon.PNG(),
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: NewAssetHandler(svc),
		},
	}
	// Run-46792408706 comprehensive logging: Wails' own diagnostics
	// (window/webview lifecycle, service registration, asset server,
	// transport errors) previously went to the library default — a text
	// handler discarding EVERYTHING (v3.1.0 application.Options.Logger
	// default). Routing the pinned library's logger into the canonical
	// runtime log makes Wails-side failures traceable in the same
	// timestamped file as Go/frontend records. Nil-safe: headless/test
	// builds keep the discard default.
	if lg != nil {
		// Every record the pinned Wails library writes carries the
		// WAILS component id, so its window/transport/service
		// diagnostics are classifiable next to GO and FRONTEND records.
		appOpts.Logger = lg.Logger().With(slog.String("component", "WAILS"))
	}
	app := application.New(appOpts)

	// app.quit leaves the web layer with an explicit, window-owned
	// action instead of process-level privileges.
	svc.setQuitHandler(func() {
		if a := application.Get(); a != nil {
			a.Quit()
		}
	})

	// Native dialog host (host.go): import.audio and export.start ask
	// the OS for a user-selected path. The path is consumed inside Go
	// (studio.ImportFile / export.Request); it NEVER crosses into the
	// web layer. A user cancel arrives as ("", nil) and is reported as
	// no-change, never as a fake error. Audio filters mirror the real
	// import surface (WAV/MP3/FLAC/Ogg containers, see internal/audio).
	// User background image lookup (run 46188188887): the CPU renderer
	// resolves the configured asset ID through the SAME store the
	// facade serves. Bound once per process; nil-safe in headless
	// contexts because the store resolves on first use.
	assetsStore := svc.assetsStore()
	render.BackgroundImageLookup = func(id string) (image.Image, bool) {
		img, err := assetsStore.Open(id)
		if err != nil {
			return nil, false
		}
		return img, true
	}

	svc.setDialogs(HostDialogsFuncs{
		OpenAudio: func() (string, error) {
			a := application.Get()
			if a == nil {
				return "", fmt.Errorf("application is not running")
			}
			return a.Dialog.OpenFile().
				SetTitle("Import music (WAV / MP3 / FLAC / Ogg)").
				CanChooseFiles(true).
				AddFilter("Audio files", "*.wav;*.mp3;*.flac;*.ogg;*.oga").
				AddFilter("WAV", "*.wav").
				AddFilter("MP3", "*.mp3").
				AddFilter("FLAC", "*.flac").
				AddFilter("Ogg Vorbis", "*.ogg;*.oga").
				PromptForSingleSelection()
		},
		SaveExport: func(defaultName string) (string, error) {
			a := application.Get()
			if a == nil {
				return "", fmt.Errorf("application is not running")
			}
			return a.Dialog.SaveFile().
				SetMessage("Save music video (MP4)").
				SetFilename(defaultName).
				CanCreateDirectories(true).
				AddFilter("MP4 video", "*.mp4").
				PromptForSingleSelection()
		},
		OpenSubtitle: func() (string, error) {
			a := application.Get()
			if a == nil {
				return "", fmt.Errorf("application is not running")
			}
			// Every format the FFmpeg libass bridge reads is offered:
			// the format support belongs to the filter bridge.
			return a.Dialog.OpenFile().
				SetTitle("Attach subtitles (SRT / ASS / SSA / VTT / ...)").
				CanChooseFiles(true).
				AddFilter("Subtitle files", "*.srt;*.ass;*.ssa;*.vtt;*.sub;*.sami;*.smi;*.txt").
				AddFilter("SubRip / WebVTT", "*.srt;*.vtt").
				AddFilter("ASS / SSA", "*.ass;*.ssa").
				PromptForSingleSelection()
		},
		SaveBundle: func(defaultName string) (string, error) {
			a := application.Get()
			if a == nil {
				return "", fmt.Errorf("application is not running")
			}
			return a.Dialog.SaveFile().
				SetMessage("Export diagnostics bundle (app log + crash reports)").
				SetFilename(defaultName).
				CanCreateDirectories(true).
				AddFilter("ZIP archive", "*.zip").
				PromptForSingleSelection()
		},
		OpenImage: func() (string, error) {
			a := application.Get()
			if a == nil {
				return "", fmt.Errorf("application is not running")
			}
			// The store validates the extension again; the dialog only
			// narrows the picker's default view.
			return a.Dialog.OpenFile().
				SetTitle("Add your own graphic asset (PNG / JPEG / GIF / WebP)").
				CanChooseFiles(true).
				AddFilter("Image files", "*.png;*.jpg;*.jpeg;*.gif;*.webp").
				AddFilter("PNG", "*.png").
				AddFilter("JPEG", "*.jpg;*.jpeg").
				AddFilter("GIF", "*.gif").
				AddFilter("WebP", "*.webp").
				PromptForSingleSelection()
		},
	})

	// Exactly ONE top-level window. The title comes from the brand
	// authority; the obsidian background avoids a white flash before
	// the first webview paint.
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            brand.WindowTitle(),
		Width:            1280,
		Height:           800,
		MinWidth:         960,
		MinHeight:        600,
		BackgroundColour: application.NewRGBA(0x08, 0x08, 0x08, 0xFF),
		// Run-46792408706 unified workflow (mission §9A): drag-and-drop
		// import. The NATIVE window receives the drop (the dropped file
		// path never crosses into the web layer); the same bounded
		// import lane (studio.ImportFile) runs exactly as the dialog
		// path does.
		EnableFileDrop: true,
	})
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(ev *application.WindowEvent) {
		svc.handleDroppedFiles(ev.Context().DroppedFiles())
	})

	// Roadmap fullscreen contract (run-48156893106 slice): attach the
	// single fullscreen authority — persisted intent restored at
	// startup, F11 toggles, Escape exits observed fullscreen only.
	WireFullscreen(win, win, lg.Logger())

	return app
}

// audioDropExts is the honest quick-accept filter of the drop surface:
// exactly the containers the import dialog offers (WAV/MP3/FLAC/Ogg —
// the audio package's registered decoders; deeper validation stays in
// the real decoder, which refuses malformed files with a typed error).
var audioDropExts = map[string]bool{
	".wav": true, ".mp3": true, ".flac": true, ".ogg": true, ".oga": true,
}

// handleDroppedFiles imports the first dropped audio file through the
// SAME bounded import lane the dialog path uses (run-46792408706,
// mission §9A). Dropped paths stay inside Go forever: no path ever
// crosses into the web layer. Unsupported drops are refused with a
// logged, actionable record — never a silent no-op.
func (s *SheytanService) handleDroppedFiles(files []string) {
	lg := s.runtimeLog()
	logf := func(level, msg string) {
		if lg == nil || lg.Logger() == nil {
			return
		}
		defer func() { _ = recover() }()
		if level == "error" {
			lg.Logger().Error(msg, slog.String("component", "facade"),
				slog.String("operation", "import.drop"))
		} else {
			lg.Logger().Warn(msg, slog.String("component", "facade"),
				slog.String("operation", "import.drop"))
		}
	}
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f))
		if audioDropExts[ext] {
			go func(p string) {
				// studio.ImportFile is non-blocking (bounded lane enqueue)
				// and emits the import lifecycle events itself; a refusal
				// (import already running, saturated lane) is surfaced by
				// the studio events + this error record.
				if err := s.studio.ImportFile(p); err != nil && lg != nil && lg.Logger() != nil {
					defer func() { _ = recover() }()
					lg.Logger().Error("dropped-file import refused",
						slog.String("component", "facade"),
						slog.String("operation", "import.drop"),
						slog.String("reason", err.Error()))
				}
			}(f)
			return
		}
	}
	logf("warn", "dropped item is not an importable audio file (WAV / MP3 / FLAC / Ogg)")
}
