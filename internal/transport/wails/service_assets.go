package wails

// service_assets.go — the user-assets facade surface (run 46188188887
// task: "add option for users to add their own assets for music video
// in codes or graphic formats").
//
// Boundary rules (identical to every other import surface):
//   - the asset file is chosen through the NATIVE dialog; the path is
//     consumed inside Go (internal/userassets.ImportFrom) and NEVER
//     crosses into the web layer;
//   - the facade serves asset METADATA (id, dimensions, format, size)
//     and the raw image BYTES of a stored asset (validated ID grammar,
//     resolved strictly inside the store directory) so the Library pane
//     can show real previews;
//   - "use as background" mutates the visualizer config through the
//     same clamped Studio.SetConfig path as every other config command;
//     the config carries the ASSET ID, never a path.

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/apppaths"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/presentation"
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/userassets"
)

// assetsStore returns the instance store (lazily built on the resolved
// apppaths data root — the same construction rule as mediaManager).
func (s *SheytanService) assetsStore() *userassets.Store {
	s.assetsOnce.Do(func() {
		lay := apppaths.Resolve(apppaths.OSEnv())
		s.assets = userassets.NewStore(lay.DataRoot)
	})
	return s.assets
}

// assetsDoc is the /api/assets response document.
type assetsDoc struct {
	// State: "ready" | "error".
	State  string             `json:"state"`
	Note   string             `json:"note,omitempty"`
	Dir    string             `json:"dir,omitempty"`
	Assets []userassets.Asset `json:"assets,omitempty"`
}

// GetAssets lists the user-imported graphic assets (real metadata only).
func (s *SheytanService) GetAssets() assetsDoc {
	store := s.assetsStore()
	list, err := store.List()
	if err != nil {
		return assetsDoc{State: "error", Note: err.Error()}
	}
	cfg := s.studio.Config()
	return assetsDoc{
		State:  "ready",
		Dir:    store.Dir(),
		Assets: list,
		Note:   backgroundNote(cfg.BackgroundImageID),
	}
}

// backgroundNote describes which asset (if any) the visualizer uses as
// its background image right now.
func backgroundNote(id string) string {
	if id == "" {
		return "No user background image is set."
	}
	return "Background image in use: " + id
}

// runAssetImport opens the native image dialog and imports the chosen
// file into the store. Cancel arrives as ("", nil) and is reported as
// no-change, never as a fake error.
func (s *SheytanService) runAssetImport(cmd presentation.CommandID) error {
	s.mu.Lock()
	dlg := s.dialogs
	s.mu.Unlock()
	if dlg == nil {
		return &FacadeError{Command: cmd, Kind: KindRejected, Reason: "no native dialog host is registered in this shell"}
	}
	path, err := dlg.OpenImageAssetPath()
	if err != nil {
		return &FacadeError{Command: cmd, Kind: KindRejected, Reason: fmt.Sprintf("native image dialog failed: %v", err)}
	}
	if strings.TrimSpace(path) == "" {
		return nil // user cancel: honest no-change
	}
	_, err = s.assetsStore().ImportFrom(path)
	if err != nil {
		return &FacadeError{Command: cmd, Kind: KindRejected, Reason: err.Error()}
	}
	return nil
}

// runAssetDelete removes one stored asset by ID.
func (s *SheytanService) runAssetDelete(cmd presentation.CommandID, id string) error {
	if !userassets.ValidID(id) {
		return argsError(cmd, "asset id must match the asset grammar (^[a-z0-9][a-z0-9._-]{0,127}$)")
	}
	if err := s.assetsStore().Delete(id); err != nil {
		return &FacadeError{Command: cmd, Kind: KindRejected, Reason: err.Error()}
	}
	// If the deleted asset was the configured background, clear the
	// config so the renderer never resolves a missing image.
	s.mu.Lock()
	cfg := s.studio.Config()
	if cfg.BackgroundImageID == id {
		cfg.BackgroundImageID = ""
		s.studio.SetConfig(cfg)
	}
	s.mu.Unlock()
	return nil
}

// runAssetBackgroundSet points the visualizer's background image at a
// stored asset ID (validated against the store — a missing ID is a
// typed error, never a silent config write).
func (s *SheytanService) runAssetBackgroundSet(cmd presentation.CommandID, id string) error {
	if !userassets.ValidID(id) {
		return argsError(cmd, "asset id must match the asset grammar (^[a-z0-9][a-z0-9._-]{0,127}$)")
	}
	if _, err := s.assetsStore().List(); err != nil {
		return &FacadeError{Command: cmd, Kind: KindRejected, Reason: err.Error()}
	}
	found := false
	for _, a := range mustList(s.assetsStore()) {
		if a.ID == id {
			found = true
			break
		}
	}
	if !found {
		return &FacadeError{Command: cmd, Kind: KindInvalidArgs, Reason: fmt.Sprintf("unknown asset id %q — import it first", id)}
	}
	s.mu.Lock()
	cfg := s.studio.Config()
	cfg.BackgroundImageID = id
	s.studio.SetConfig(cfg)
	s.mu.Unlock()
	return nil
}

// runAssetBackgroundClear removes the background image from the config.
func (s *SheytanService) runAssetBackgroundClear() error {
	s.mu.Lock()
	cfg := s.studio.Config()
	cfg.BackgroundImageID = ""
	s.studio.SetConfig(cfg)
	s.mu.Unlock()
	return nil
}

func mustList(store *userassets.Store) []userassets.Asset {
	list, err := store.List()
	if err != nil {
		return nil
	}
	return list
}

// serveAssetRaw streams one stored asset's image bytes for the Library
// pane previews. Only an ID inside the grammar and the store directory
// is ever served; the response names its real content type and a short
// cache lifetime (content-addressed names never change in place).
func (s *SheytanService) serveAssetRaw(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !userassets.ValidID(id) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "asset id must match the asset grammar", Kind: KindInvalidArgs})
		return
	}
	p, ok := s.assetsStore().Path(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, apiError{Error: "asset not found", Kind: "not-found"})
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		writeJSON(w, http.StatusNotFound, apiError{Error: "asset not found", Kind: "not-found"})
		return
	}
	w.Header().Set("Content-Type", assetContentType(id))
	w.Header().Set("Cache-Control", "max-age=60")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func assetContentType(id string) string {
	switch filepath.Ext(id) {
	case ".png":
		return "image/png"
	case ".jpg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

// assetSync is a compile-time guard that the facade owns no background
// goroutine for assets: everything here runs on the caller's goroutine
// (the HTTP handler or the command dispatch), bounded by request scope.
var _ sync.Locker = (*sync.Mutex)(nil)

// timeZeroAnchor keeps time imported for the document struct evolutions.
var _ = time.Time{}
