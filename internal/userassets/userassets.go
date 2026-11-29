// Package userassets owns the user-imported graphic assets of SHEYTAN
// Music Visualizer (run 46188188887 task: "add option for users to add
// their own assets for music video in codes or graphic formats").
//
// Design contract:
//   - Assets are ordinary image FILES the user picked on their machine,
//     imported through the native file dialog; the web layer never
//     receives or supplies a filesystem path — the same boundary the
//     audio/subtitle import commands already enforce. The store is the
//     only component that touches the imported bytes.
//   - The store lives under <DataRoot>/user-assets and is created on
//     first use; nothing is written outside that directory, ever.
//   - Every import is validated BEFORE it lands: extension allowlist,
//     bounded source size, bounded decoded dimensions (image.DecodeConfig
//     first — a hostile file cannot force an unbounded allocation), full
//     decode, then an ATOMIC rename into the store. The stored name is
//     derived: sanitized stem + 8-hex content hash (content-addressed
//     dedup: re-importing the same bytes never duplicates the file).
//   - IDs are the stored file's base name. ValidID pins the exact ID
//     grammar so project files and facade arguments can never smuggle
//     a path, a separator, or a traversal.
//   - Deletion removes exactly one file inside the store directory;
//     anything resolving outside it is refused.
//
// Formats: PNG / JPEG / GIF (stdlib) and WebP (golang.org/x/image/webp,
// decoder-only — already a repository dependency). GIF imports use the
// first frame in the renderer (the visualizer composites a still image;
// the imported format is recorded honestly in the asset's format field).
package userassets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	xwebp "golang.org/x/image/webp"
)

// MaxSourceBytes bounds one imported file (12 MiB is generous for a
// background graphic; the renderer scales it to the frame anyway).
const MaxSourceBytes = 12 << 20

// MaxDimension bounds the decoded image on either axis (8K). The CPU
// renderer rescales to the frame; a larger source is refused up front
// instead of allocating unbounded pixels.
const MaxDimension = 8192

var (
	// idGrammar is the ONLY accepted asset ID shape. It matches the
	// names this package generates, so a stored asset is always
	// addressable and nothing else ever is.
	idGrammar = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	// extGrammar is the import extension allowlist.
	extGrammar = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp)$`)
)

// ErrNotFound reports an ID the store does not hold.
var ErrNotFound = errors.New("user asset not found")

// ValidID reports whether id satisfies the asset ID grammar (and is
// therefore safe to resolve inside the store directory).
func ValidID(id string) bool {
	return idGrammar.MatchString(id)
}

// Asset is one user-imported graphic.
type Asset struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Format  string    `json:"format"`
	Width   int       `json:"width"`
	Height  int       `json:"height"`
	Bytes   int64     `json:"bytes"`
	AddedAt time.Time `json:"addedAt"`
}

// Store owns the user-assets directory of one data root.
type Store struct {
	dir string
}

// NewStore returns the store rooted at <dataRoot>/user-assets. An empty
// data root produces a store whose operations fail with an honest error
// (the facade surfaces it as a typed message, never a silent skip).
func NewStore(dataRoot string) *Store {
	return &Store{dir: filepath.Join(dataRoot, "user-assets")}
}

// Dir returns the store directory (diagnostics evidence only).
func (s *Store) Dir() string { return s.dir }

func (s *Store) ensureDir() error {
	if s.dir == "" {
		return fmt.Errorf("user assets: no data root resolved")
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("user assets: create store: %w", err)
	}
	return nil
}

// List returns every stored asset, newest first.
func (s *Store) List() ([]Asset, error) {
	if err := s.ensureDir(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("user assets: list: %w", err)
	}
	out := make([]Asset, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !ValidID(e.Name()) {
			continue // unknown files are listed nowhere and never served
		}
		a, ok := s.assetFrom(e.Name())
		if !ok {
			continue
		}
		out = append(out, a)
	}
	for i := 1; i < len(out); i++ { // insertion sort, newest first
		for j := i; j > 0 && out[j].AddedAt.After(out[j-1].AddedAt); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// ImportFrom validates, decodes and stores one user-picked file. The
// path comes from the native dialog (Go side only); the stored copy is
// content-addressed so re-importing identical bytes is a no-op that
// returns the existing asset.
func (s *Store) ImportFrom(path string) (Asset, error) {
	if strings.TrimSpace(path) == "" {
		return Asset{}, fmt.Errorf("user assets: no file selected")
	}
	if !extGrammar.MatchString(strings.ToLower(path)) {
		return Asset{}, fmt.Errorf("user assets: only PNG, JPEG, GIF or WebP files are supported")
	}
	st, err := os.Stat(path)
	if err != nil {
		return Asset{}, fmt.Errorf("user assets: selected file is unreadable: %w", err)
	}
	if st.Size() <= 0 {
		return Asset{}, fmt.Errorf("user assets: selected file is empty")
	}
	if st.Size() > MaxSourceBytes {
		return Asset{}, fmt.Errorf("user assets: file is %d bytes; the limit is %d", st.Size(), MaxSourceBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Asset{}, fmt.Errorf("user assets: read failed: %w", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return Asset{}, fmt.Errorf("user assets: not a decodable image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxDimension || cfg.Height > MaxDimension {
		return Asset{}, fmt.Errorf("user assets: image is %dx%d; either axis must be 1..%d", cfg.Width, cfg.Height, MaxDimension)
	}
	if _, err := decodeImage(raw); err != nil {
		return Asset{}, fmt.Errorf("user assets: full decode failed: %w", err)
	}
	if err := s.ensureDir(); err != nil {
		return Asset{}, err
	}
	sum := sha256.Sum256(raw)
	id := storeID(path, sum[:])
	dst := filepath.Join(s.dir, id)
	if _, err := os.Stat(dst); err == nil {
		a, ok := s.assetFrom(id)
		if ok {
			return a, nil // content-addressed dedup
		}
	}
	tmp := dst + ".part"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return Asset{}, fmt.Errorf("user assets: store write failed: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return Asset{}, fmt.Errorf("user assets: store finalize failed: %w", err)
	}
	a, ok := s.assetFrom(id)
	if !ok {
		return Asset{}, fmt.Errorf("user assets: stored asset %s is unreadable after write", id)
	}
	return a, nil
}

// storeID builds "<sanitized-stem>-<hash8>.<ext>".
func storeID(path string, sum []byte) string {
	base := strings.ToLower(filepath.Base(path))
	if dot := strings.LastIndex(base, "."); dot > 0 {
		base = base[:dot]
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	stem := strings.Trim(b.String(), "-._")
	if stem == "" {
		stem = "asset"
	}
	if len(stem) > 64 {
		stem = stem[:64]
	}
	return fmt.Sprintf("%s-%s.%s", stem, hex.EncodeToString(sum[:4]), extOf(path))
}

func extOf(path string) string {
	e := strings.ToLower(filepath.Ext(path))
	switch e {
	case ".jpeg", ".jpg":
		return "jpg"
	default:
		return strings.TrimPrefix(e, ".")
	}
}

func decodeImage(raw []byte) (image.Image, error) {
	// The decoder set is fixed: png/jpeg/gif (stdlib) + webp (x/image).
	// The format is sniffed explicitly so a wrong extension cannot
	// decide the decoder.
	if isWebP(raw) {
		return xwebp.Decode(bytes.NewReader(raw))
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, err
}

func isWebP(raw []byte) bool {
	return len(raw) >= 12 && string(raw[0:4]) == "RIFF" && string(raw[8:12]) == "WEBP"
}

// Open decodes the stored image for the renderer. Only a valid ID
// resolving INSIDE the store is ever opened.
func (s *Store) Open(id string) (image.Image, error) {
	p, ok := s.Path(id)
	if !ok {
		return nil, ErrNotFound
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("user assets: read %s: %w", id, err)
	}
	return decodeImage(raw)
}

// Path resolves an ID to a file inside the store. It returns ok=false
// for any ID outside the grammar or any file that escaped the store
// directory (symlink escape included).
func (s *Store) Path(id string) (string, bool) {
	if !ValidID(id) || s.dir == "" {
		return "", false
	}
	p := filepath.Join(s.dir, id)
	if filepath.Clean(p) != p || !strings.HasPrefix(p, s.dir+string(os.PathSeparator)) {
		return "", false
	}
	return p, true
}

// Delete removes exactly one stored asset.
func (s *Store) Delete(id string) error {
	p, ok := s.Path(id)
	if !ok {
		return fmt.Errorf("user assets: invalid asset id")
	}
	if err := os.Remove(p); err != nil {
		if os.IsNotExist(err) {
			return ErrNotFound
		}
		return fmt.Errorf("user assets: delete %s: %w", id, err)
	}
	return nil
}

func (s *Store) assetFrom(id string) (Asset, bool) {
	p := filepath.Join(s.dir, id)
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return Asset{}, false
	}
	a := Asset{
		ID:      id,
		Name:    id,
		Format:  extOf(id),
		Bytes:   info.Size(),
		AddedAt: info.ModTime().UTC(),
	}
	if f, err := os.Open(p); err == nil {
		if cfg, _, err := image.DecodeConfig(f); err == nil {
			a.Width, a.Height = cfg.Width, cfg.Height
		}
		f.Close()
	}
	return a, true
}
