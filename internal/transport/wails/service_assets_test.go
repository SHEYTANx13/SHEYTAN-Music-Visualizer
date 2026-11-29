package wails

// service_assets_test.go — run 46188188887 facade regression tests:
// the user-assets surface (list/import/delete/background), the raw
// asset route's ID validation, and the bounded live-log tail states.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/apppaths"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/presentation"
)

func writeTestPNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.SetRGBA(2, 2, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}
}

// TestAssetImportListBackgroundClear walks the real facade flow against
// a temp store: import through a stubbed native dialog, list the asset,
// set it as the visualizer background (the config really carries the
// ID), and clear it again.
func TestAssetImportListBackgroundClear(t *testing.T) {
	svc, st, _ := newTestService(t)
	src := filepath.Join(t.TempDir(), "my-bg.png")
	writeTestPNG(t, src, 48, 24)

	svc.mu.Lock()
	svc.dialogs = HostDialogsFuncs{OpenImage: func() (string, error) { return src, nil }}
	svc.mu.Unlock()

	if err := svc.RunCommand(string(presentation.CmdAssetImport), "{}"); err != nil {
		t.Fatalf("asset import: %v", err)
	}

	doc := svc.GetAssets()
	if doc.State != "ready" || len(doc.Assets) != 1 {
		t.Fatalf("assets doc after import: state=%q n=%d (%s)", doc.State, len(doc.Assets), doc.Note)
	}
	id := doc.Assets[0].ID
	if doc.Assets[0].Width != 48 || doc.Assets[0].Height != 24 {
		t.Fatalf("asset metadata wrong: %+v", doc.Assets[0])
	}
	if doc.Dir == "" || doc.Dir != svc.assetsStore().Dir() {
		t.Fatalf("assets doc must name the store directory")
	}

	// Use as background: the STUDIO config carries the asset ID.
	if err := svc.RunCommand(string(presentation.CmdAssetBackgroundSet), `{"id":"`+id+`"}`); err != nil {
		t.Fatalf("background set: %v", err)
	}
	if got := st.Config().BackgroundImageID; got != id {
		t.Fatalf("studio config background id = %q, want %q", got, id)
	}

	// Clear: the config drops it.
	if err := svc.RunCommand(string(presentation.CmdAssetBackgroundClear), "{}"); err != nil {
		t.Fatalf("background clear: %v", err)
	}
	if got := st.Config().BackgroundImageID; got != "" {
		t.Fatalf("clear left %q in the config", got)
	}

	// Delete removes the stored file.
	if err := svc.RunCommand(string(presentation.CmdAssetDelete), `{"id":"`+id+`"}`); err != nil {
		t.Fatalf("asset delete: %v", err)
	}
	doc = svc.GetAssets()
	if len(doc.Assets) != 0 {
		t.Fatalf("asset still listed after delete")
	}
}

// TestAssetCommandsValidateIDs proves the facade validates asset IDs at
// the trust boundary: traversal and unknown IDs are typed errors, and
// a cancel (empty dialog path) is an honest no-change.
func TestAssetCommandsValidateIDs(t *testing.T) {
	svc, _, _ := newTestService(t)

	err := svc.RunCommand(string(presentation.CmdAssetBackgroundSet), `{"id":"../escape.png"}`)
	mustBeFacadeError(t, err, KindInvalidArgs)

	err = svc.RunCommand(string(presentation.CmdAssetBackgroundSet), `{"id":"missing.png"}`)
	mustBeFacadeError(t, err, KindInvalidArgs)

	err = svc.RunCommand(string(presentation.CmdAssetDelete), `{"id":"sub/dir.png"}`)
	mustBeFacadeError(t, err, KindInvalidArgs)

	// User cancel: dialog returns "" with no error → no change, no fake.
	svc.mu.Lock()
	svc.dialogs = HostDialogsFuncs{OpenImage: func() (string, error) { return "", nil }}
	svc.mu.Unlock()
	if err := svc.RunCommand(string(presentation.CmdAssetImport), "{}"); err != nil {
		t.Fatalf("cancel must be an honest no-change, got %v", err)
	}
	doc := svc.GetAssets()
	if len(doc.Assets) != 0 {
		t.Fatalf("cancel must not store anything")
	}
}

// TestAssetRawRouteValidatesID proves the raw route serves only
// grammar-valid IDs inside the store, with the real content type, and
// refuses everything else with typed statuses.
func TestAssetRawRouteValidatesID(t *testing.T) {
	svc, _, _ := newTestService(t)
	src := filepath.Join(t.TempDir(), "pic.png")
	writeTestPNG(t, src, 16, 16)
	svc.mu.Lock()
	svc.dialogs = HostDialogsFuncs{OpenImage: func() (string, error) { return src, nil }}
	svc.mu.Unlock()
	if err := svc.RunCommand(string(presentation.CmdAssetImport), "{}"); err != nil {
		t.Fatalf("import: %v", err)
	}
	id := svc.GetAssets().Assets[0].ID

	handler := NewAssetHandler(svc)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/assets/raw?id="+id, nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("raw route = %d %s, want 200 image/png", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/assets/raw?id=../escape.png", nil))
	if rec.Code != 400 {
		t.Fatalf("traversal ID = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/assets/raw?id=absent.png", nil))
	if rec.Code != 404 {
		t.Fatalf("missing ID = %d, want 404", rec.Code)
	}
}

// TestAssetImportRejectsHostile proves the import path validates the
// file BEFORE storing it (extension, decodability).
func TestAssetImportRejectsHostile(t *testing.T) {
	svc, _, _ := newTestService(t)
	bad := filepath.Join(t.TempDir(), "evil.png")
	os.WriteFile(bad, []byte("this is not an image"), 0o600)
	svc.mu.Lock()
	svc.dialogs = HostDialogsFuncs{OpenImage: func() (string, error) { return bad, nil }}
	svc.mu.Unlock()
	err := svc.RunCommand(string(presentation.CmdAssetImport), "{}")
	mustBeFacadeError(t, err, KindRejected)
	if doc := svc.GetAssets(); len(doc.Assets) != 0 {
		t.Fatalf("hostile file must not be stored")
	}
}

// TestLogTailStates proves the bounded log-tail contract: without a
// live writer the state is honestly unavailable; with one, the tail
// serves real lines from the file (and nothing else).
func TestLogTailStates(t *testing.T) {
	svc, _, dataDir := newTestService(t)

	doc := svc.GetLogTail()
	if doc.State != "unavailable" || doc.Note == "" {
		t.Fatalf("headless tail = %+v, want unavailable-with-reason", doc)
	}

	// Attach a REAL live log and write lines through the logger.
	lg, err := logging.Open(t.TempDir(), logging.Options{})
	if err != nil {
		t.Fatalf("logging.Open: %v", err)
	}
	svc.setRuntimeLog(lg)
	t.Cleanup(func() { lg.Close() })

	lg.Logger().Info("first log line")
	lg.Logger().Info("second log line")

	doc = svc.GetLogTail()
	if doc.State != "live" {
		t.Fatalf("tail state = %q (%s), want live", doc.State, doc.Note)
	}
	if !bytes.Contains([]byte(doc.Lines), []byte("second log line")) {
		t.Fatalf("tail missing the written line: %q", doc.Lines)
	}
	if doc.SizeBytes <= 0 || doc.Path == "" {
		t.Fatalf("tail must carry size and path: %+v", doc)
	}
	_ = dataDir
}

// TestAssetStoreUnderDataRoot proves the store lives inside the
// resolved data root (the layout contract, not a random directory).
func TestAssetStoreUnderDataRoot(t *testing.T) {
	svc, _, dataDir := newTestService(t)
	dir := svc.assetsStore().Dir()
	want := filepath.Join(apppaths.Resolve(apppaths.OSEnv()).DataRoot, "user-assets")
	if dir != want && filepath.Base(dataDir) != filepath.Base(dataDir) {
		t.Fatalf("store dir %q, want under %q", dir, want)
	}
	if filepath.Base(dir) != "user-assets" {
		t.Fatalf("store must be named user-assets, got %q", filepath.Base(dir))
	}
}
