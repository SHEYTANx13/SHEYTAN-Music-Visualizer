package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeZip builds a zip archive with the given entries and returns its
// path.
func makeZip(t *testing.T, dir string, entries map[string]string) string {
	t.Helper()
	p := filepath.Join(dir, "a.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	for name, content := range entries {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		fw, err := w.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestListAndExtractRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := makeZip(t, dir, map[string]string{
		"app/sheytan-music-visualizer": "BINARYDATA",
		"app/tools/readme.txt":         "hello",
		"app/empty-dir/":               "",
	})
	var out bytes.Buffer
	if rc := run([]string{"list", p}, &out); rc != 0 {
		t.Fatalf("list rc=%d", rc)
	}
	got := map[string]bool{}
	for _, line := range strings.Split(strings.TrimRight(out.String(), "\n"), "\n") {
		got[line] = true
	}
	for _, want := range []string{"app/sheytan-music-visualizer", "app/tools/readme.txt", "app/empty-dir/"} {
		if !got[want] {
			t.Errorf("entry %q missing from list: %v", want, got)
		}
	}

	dest := filepath.Join(dir, "extracted")
	if rc := run([]string{"extract", p, dest}, &out); rc != 0 {
		t.Fatalf("extract rc=%d out=%s", rc, out.String())
	}
	data, err := os.ReadFile(filepath.Join(dest, "app/tools/readme.txt"))
	if err != nil || string(data) != "hello" {
		t.Errorf("extracted file wrong: %v %q", err, data)
	}
}

func TestExtractRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	p := makeZip(t, dir, map[string]string{
		"../evil.txt": "bad",
	})
	dest := filepath.Join(dir, "out")
	var out bytes.Buffer
	if rc := run([]string{"extract", p, dest}, &out); rc != 2 {
		t.Errorf("traversal extract rc=%d, want 2 (fail closed)", rc)
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.txt")); err == nil {
		t.Error("traversal entry was written outside dest")
	}
}

func TestExtractRejectsAbsoluteAndBackslash(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"/abs.txt", `dir\file.txt`, "CON.txt"} {
		p := makeZip(t, dir, map[string]string{name: "x"})
		var out bytes.Buffer
		if rc := run([]string{"extract", p, filepath.Join(dir, "o2")}, &out); rc != 2 {
			t.Errorf("unsafe entry %q rc=%d, want 2", name, rc)
		}
	}
}

func TestSafeEntry(t *testing.T) {
	good := []string{"a/b.txt", "a", "a/./b.txt", "sheytan-music-visualizer.exe"}
	for _, g := range good {
		if _, err := safeEntry(g); err != nil {
			t.Errorf("safeEntry(%q) = %v, want nil", g, err)
		}
	}
	// RUN 50245688224 vectors (CodeQL CWE-22 zip-slip regression set):
	// traversal, Windows traversal, absolute paths, drive prefixes and
	// nested escapes must all be rejected before any path join.
	bad := []string{
		"", "../x", "a/../../x", "/abs", `a\b`, "CON", "NUL.exe",
		"../sneaky-file", `..\sneaky-file`, "/etc/passwd", `C:\evil`,
		"C:evil", "dir/../../escape", "a/..", "..", "a\x00b", "stream:name",
	}
	for _, b := range bad {
		if _, err := safeEntry(b); err == nil {
			t.Errorf("safeEntry(%q) = nil, want error", b)
		}
	}
}

func TestRunListMissingArchive(t *testing.T) {
	var out bytes.Buffer
	if rc := run([]string{"list", filepath.Join(t.TempDir(), "nope.zip")}, &out); rc != 2 {
		t.Errorf("missing archive rc=%d, want 2", rc)
	}
}

// TestExtractRejectsRunVectors is the run-50245688224 end-to-end
// regression set: every name CodeQL flagged as a CWE-22 zip-slip
// vector must fail the extract with exit 2 and write NOTHING outside
// the destination directory.
func TestExtractRejectsRunVectors(t *testing.T) {
	for _, name := range []string{
		"../sneaky-file",
		`..\sneaky-file`,
		"/etc/passwd",
		`C:\evil`,
		"dir/../../escape",
		"dir/../../../outside.txt",
	} {
		dir := t.TempDir()
		zipDir := filepath.Join(dir, "zipdir")
		if err := os.MkdirAll(zipDir, 0o755); err != nil {
			t.Fatal(err)
		}
		p := makeZip(t, zipDir, map[string]string{name: "malicious"})
		dest := filepath.Join(dir, "out")
		var out bytes.Buffer
		if rc := run([]string{"extract", p, dest}, &out); rc != 2 {
			t.Errorf("zip-slip vector %q: rc=%d, want 2 (fail closed)", name, rc)
		}
		// Nothing may appear in the PARENT of dest either: the traversal
		// target would have landed there on an unguarded extract.
		sentinel := filepath.Dir(dest)
		entries, err := os.ReadDir(sentinel)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() == "out" || e.Name() == "zipdir" {
				continue // dest itself and the archive's own subdirectory
			}
			t.Errorf("zip-slip vector %q materialized %q outside dest", name, e.Name())
		}
	}
}

// TestExtractContainmentRoundTrip proves the containment guard accepts
// the legitimate deep-nested layout the packaging gates rely on.
func TestExtractContainmentRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := makeZip(t, dir, map[string]string{
		"SHEYTAN-Music-Visualizer-windows-x64/SHEYTAN-MV.exe":  "MVDATA",
		"SHEYTAN-Music-Visualizer-windows-x64/docs/readme.txt": "hello",
		"a/./b/deep.txt": "deep",
	})
	dest := filepath.Join(dir, "pkg")
	var out bytes.Buffer
	if rc := run([]string{"extract", p, dest}, &out); rc != 0 {
		t.Fatalf("legitimate extract rc=%d out=%s", rc, out.String())
	}
	data, err := os.ReadFile(filepath.Join(dest, "SHEYTAN-Music-Visualizer-windows-x64/docs/readme.txt"))
	if err != nil || string(data) != "hello" {
		t.Errorf("deep entry wrong: %v %q", err, data)
	}
}
