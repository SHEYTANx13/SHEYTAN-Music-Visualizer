package wails

// service_maintenance_test.go — run-46255704023 fixtures for the
// in-app storage cleaner facade surface.
//
// Contract pins:
//   - GET /api/maintenance is a READ-ONLY scan with honest per-target
//     states (a missing app directory is unavailable-with-reason, never
//     a fake zero);
//   - POST /api/maintenance/clean removes app-owned cache/temp/rotated
//     log/crash contents and KEEPS the directories themselves;
//   - user data is structurally untouchable: files placed in the
//     layout's projects and exports directories survive every clean;
//   - both surfaces are user-triggered reads/writes — nothing here
//     polls or sweeps.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMaintenanceScanReadonly(t *testing.T) {
	svc, root := newMaintenanceTestService(t)
	cache := filepath.Join(root, "cache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cache, "frame.bin"), []byte("0123456789"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	rep := svc.GetMaintenanceReport()
	if rep.CollectedAt.IsZero() {
		t.Fatal("report must carry its collection instant")
	}
	found := false
	for _, tgt := range rep.Targets {
		if tgt.ID == "cache" {
			found = true
			// The app bootstrap may seed its own cache content; the
			// facade-level contract is "real measured content present"
			// (the exact-count contract is pinned in the maintenance
			// package tests over isolated directories).
			if !tgt.Available || tgt.Entries < 1 || tgt.TotalBytes < 10 {
				t.Fatalf("cache target must measure its real content: %+v", tgt)
			}
		}
	}
	if !found {
		t.Fatal("the cache target must be part of the report")
	}
	// The scan is read-only: the file must still exist afterwards.
	if _, err := os.Stat(filepath.Join(cache, "frame.bin")); err != nil {
		t.Fatalf("scan must never delete anything: %v", err)
	}
}

func TestMaintenanceCleanRemovesAndKeeps(t *testing.T) {
	svc, root := newMaintenanceTestService(t)
	cache := filepath.Join(root, "cache")
	temp := filepath.Join(root, "temp")
	for _, d := range []string{cache, temp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(cache, "junk.bin"), []byte("junk"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(temp, "part.tmp"), []byte("junk"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	rep := svc.CleanMaintenance()
	// Facade-level contract: the seeded entries are gone and the
	// directories themselves survive (the app bootstrap may add its own
	// content, so exact totals are pinned only in the maintenance
	// package tests over isolated directories).
	if rep.Removed < 2 {
		t.Fatalf("clean must remove at least the seeded entries: %+v", rep.Targets)
	}
	for _, f := range []string{filepath.Join(cache, "junk.bin"), filepath.Join(temp, "part.tmp")} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("clean must remove the seeded entry %s", f)
		}
	}
	for _, d := range []string{cache, temp} {
		info, err := os.Stat(d)
		if err != nil || !info.IsDir() {
			t.Fatalf("clean must keep the directory itself: %s (%v)", d, err)
		}
	}
}

func TestMaintenanceCleanNeverTouchesUserData(t *testing.T) {
	svc, root := newMaintenanceTestService(t)
	cache := filepath.Join(root, "cache")
	projects := filepath.Join(root, "projects")
	exports := filepath.Join(root, "exports")
	for _, d := range []string{cache, projects, exports} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(cache, "x.bin"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projects, "song.syp"), []byte("user data"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(exports, "video.mp4"), []byte("user data"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	rep := svc.CleanMaintenance()
	if rep.Note == "" {
		t.Fatal("the report must state the protected-user-data boundary")
	}
	if _, err := os.Stat(filepath.Join(projects, "song.syp")); err != nil {
		t.Fatalf("user projects must survive any clean: %v", err)
	}
	if _, err := os.Stat(filepath.Join(exports, "video.mp4")); err != nil {
		t.Fatalf("user exports must survive any clean: %v", err)
	}
}

func TestMaintenanceRoutesContract(t *testing.T) {
	svc, root := newMaintenanceTestService(t)
	cache := filepath.Join(root, "cache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cache, "f.bin"), []byte("data"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	handler := NewAssetHandler(svc)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/maintenance", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/maintenance must be 200, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/maintenance/clean", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/maintenance/clean must be 200, got %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(cache, "f.bin")); !os.IsNotExist(err) {
		t.Fatalf("clean route must have removed the seeded cache entry")
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/maintenance/clean", nil))
	if rec.Code == http.StatusOK {
		t.Fatalf("a GET on the clean route must never run a clean, got %d", rec.Code)
	}
}

// newMaintenanceTestService builds a facade over a temp data root:
// newTestService pins SHEYTAN_DATA_DIR, so the cleaner resolves into
// the test tree and tests can seed real files under it.
func newMaintenanceTestService(t *testing.T) (*SheytanService, string) {
	t.Helper()
	svc, _, dataDir := newTestService(t)
	return svc, dataDir
}
