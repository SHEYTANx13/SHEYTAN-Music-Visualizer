package wails

// service_maintenance.go — the in-app storage cleaner facade surface
// (run 46255704023 task: "inside app cache and temp files cleaner
// functionality").
//
// Boundary rules (doc.go) are preserved:
//   - the cleaner ONLY ever targets app-owned directories from the
//     resolved apppaths.Layout (cache, temp, rotated-log archive,
//     crash reports). Projects and Exports — the user's own music
//     videos and projects — are structurally outside the target set;
//   - both surfaces are USER-TRIGGERED only: GET /api/maintenance
//     scans (read-only measurement) and POST /api/maintenance/clean
//     removes, each on an explicit user action; nothing here scans or
//     deletes on a timer, on page load, or in the background;
//   - every crossing to the web layer is a JSON-ready report with
//     honest unavailable states and per-entry failure reasons; the
//     absolute layout paths are included so the user can see exactly
//     what is governed (transparency, not path exposure of user files).

import (
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/apppaths"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/maintenance"
)

// maintenanceCleaner returns the instance cleaner (lazily built on the
// resolved apppaths layout — the same resolution every other surface
// uses). nil never escapes; instance state, never a package global.
func (s *SheytanService) maintenanceCleaner() *maintenance.Cleaner {
	s.maintOnce.Do(func() {
		lay := apppaths.Resolve(apppaths.OSEnv())
		s.maintCleaner = maintenance.NewCleaner(
			lay.Cache, lay.Temp, lay.LogsArch, lay.Crashes,
		)
	})
	return s.maintCleaner
}

// GetMaintenanceReport scans the cleanable app-owned directories
// (read-only). It is only called from GET /api/maintenance (user
// action in the Diagnostics pane); nothing polls it.
func (s *SheytanService) GetMaintenanceReport() maintenance.Report {
	return s.maintenanceCleaner().Scan()
}

// CleanMaintenance removes the contents of the cleanable app-owned
// directories. It is only called from POST /api/maintenance/clean
// (explicit user confirmation); projects and exports are never
// touched. Concurrent requests are serialized by the cleaner's own
// per-instance state at the facade level below.
func (s *SheytanService) CleanMaintenance() maintenance.Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maintenanceCleaner().Clean()
}
