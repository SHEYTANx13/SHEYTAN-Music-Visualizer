package userassets

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 4), G: 40, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func TestValidIDGrammar(t *testing.T) {
	valid := []string{"song-bg-1f3a.png", "asset.jpg", "a.webp", "x.y.z.gif"}
	invalid := []string{"", ".hidden", "/etc/passwd", "..", "UPPER.PNG",
		"with space.png", "traversal/../x.png", strings.Repeat("a", 200)}
	for _, id := range valid {
		if !ValidID(id) {
			t.Errorf("ValidID(%q) = false, want true", id)
		}
	}
	for _, id := range invalid {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true, want false", id)
		}
	}
}

func TestImportValidateStoreDelete(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	src := filepath.Join(t.TempDir(), "My BG!.png")
	if err := os.WriteFile(src, testPNG(t, 64, 32), 0o600); err != nil {
		t.Fatal(err)
	}

	a, err := s.ImportFrom(src)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if !ValidID(a.ID) {
		t.Fatalf("stored id %q breaks the grammar", a.ID)
	}
	if a.Width != 64 || a.Height != 32 || a.Format != "png" {
		t.Fatalf("asset metadata wrong: %+v", a)
	}
	// Content-addressed dedup: importing the same bytes again must not
	// duplicate the file.
	a2, err := s.ImportFrom(src)
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if a2.ID != a.ID {
		t.Fatalf("identical bytes produced two assets: %q vs %q", a.ID, a2.ID)
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("store holds %d assets after a dedup re-import, want 1", len(list))
	}
	// Open returns a decoded image.
	img, err := s.Open(a.ID)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 32 {
		t.Fatalf("decoded bounds %v, want 64x32", b)
	}
	// Delete removes exactly it; second delete is ErrNotFound.
	if err := s.Delete(a.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := s.Delete(a.ID); err != ErrNotFound {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}

func TestImportRejectsHostileInput(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	tmp := t.TempDir()

	// Wrong extension.
	bad := filepath.Join(tmp, "note.txt")
	os.WriteFile(bad, testPNG(t, 8, 8), 0o600)
	if _, err := s.ImportFrom(bad); err == nil || !strings.Contains(err.Error(), "PNG, JPEG, GIF or WebP") {
		t.Fatalf("non-image extension accepted: %v", err)
	}

	// Corrupt bytes with a valid extension.
	corrupt := filepath.Join(tmp, "corrupt.png")
	os.WriteFile(corrupt, []byte("not an image at all"), 0o600)
	if _, err := s.ImportFrom(corrupt); err == nil || !strings.Contains(err.Error(), "not a decodable image") {
		t.Fatalf("corrupt image accepted: %v", err)
	}

	// Empty file.
	empty := filepath.Join(tmp, "empty.png")
	os.WriteFile(empty, nil, 0o600)
	if _, err := s.ImportFrom(empty); err == nil {
		t.Fatalf("empty file accepted")
	}

	// A path outside the grammar is never resolved.
	if _, ok := s.Path("../../etc/passwd"); ok {
		t.Fatalf("traversal ID resolved")
	}
	if _, ok := s.Path("sub/dir/x.png"); ok {
		t.Fatalf("separator ID resolved")
	}
	// Delete refuses grammar-invalid IDs.
	if err := s.Delete("../escape.png"); err == nil {
		t.Fatalf("traversal delete accepted")
	}
}

func TestImportSizeBounds(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	tmp := t.TempDir()
	// Oversized dimensions are refused before a full decode.
	big := filepath.Join(tmp, "big.png")
	os.WriteFile(big, testPNG(t, MaxDimension+1, 4), 0o600)
	if _, err := s.ImportFrom(big); err == nil || !strings.Contains(err.Error(), "either axis") {
		t.Fatalf("oversized image accepted: %v", err)
	}
}
