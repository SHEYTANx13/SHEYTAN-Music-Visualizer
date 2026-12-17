package main

// validate-candidates main_test.go — synthetic candidate fixtures
// proving both policy outcomes: a valid four-candidate set passes and
// every documented refusal reason refuses with exit 1. Size floors are
// exercised via in-archive padding entries (appending bytes AFTER a zip
// corrupts its end-of-central directory, so padding must live inside a
// payload entry).

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// padRand returns 1 MiB of deterministic pseudo-random bytes: zeros
// would DEFLATE-compress to a few hundred bytes and defeat the 1 MiB
// on-disk size floor the validator enforces.
func padRand() []byte {
	rng := rand.New(rand.NewSource(42))
	b := make([]byte, 1024*1024)
	rng.Read(b)
	return b
}

func zipWithPad(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries["payload/resources.bin"] = padRand()
	names := make([]string, 0, len(entries))
	for k := range entries {
		names = append(names, k)
	}
	for i := 1; i < len(names); i++ {
		for j := i; j > 0 && names[j] < names[j-1]; j-- {
			names[j], names[j-1] = names[j-1], names[j]
		}
	}
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entries[n]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tarGzWithPad(t *testing.T, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, n := range names {
		hdr := &tar.Header{Name: n, Mode: 0o755, Size: 4}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("exe!")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.WriteHeader(&tar.Header{Name: "payload/resources.bin", Mode: 0o644, Size: int64(1024 * 1024)}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(padRand()); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestValidateCandidatesAllValid(t *testing.T) {
	dir := t.TempDir()
	wz := filepath.Join(dir, "windows.zip")
	if err := os.WriteFile(wz, zipWithPad(t, map[string][]byte{
		"app/sheytan-music-visualizer.exe": []byte("MZ binary sheytan-music-visualizer v1"),
		"app/product-name.txt":             []byte("sheytan-music-visualizer"),
		"readme.txt":                       []byte("hi"),
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	lt := filepath.Join(dir, "linux.tar.gz")
	if err := os.WriteFile(lt, tarGzWithPad(t, "SHEYTAN-Music-Visualizer-linux-x64/sheytan-music-visualizer", "SHEYTAN-Music-Visualizer-linux-x64/readme"), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := filepath.Join(dir, "macos.zip")
	if err := os.WriteFile(mt, zipWithPad(t, map[string][]byte{
		"SHEYTAN.app/Contents/Info.plist":  []byte("<plist/>"),
		"SHEYTAN.app/Contents/MacOS/app":   []byte("mach-o"),
		"SHEYTAN.app/Contents/Resources/a": []byte("r"),
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(dir, "app.apk")
	if err := os.WriteFile(at, zipWithPad(t, map[string][]byte{
		"AndroidManifest.xml":     []byte("<?xml androidmanifest.xml package=\"app\"/>"),
		"classes.dex":             []byte("dex arm64-v8a"),
		"lib/arm64-v8a/libapp.so": []byte("elf"),
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"validate-candidates", wz, lt, mt, at}); got != 0 {
		t.Fatalf("valid candidate set must exit 0, got %d", got)
	}
}

func TestValidateCandidatesRefusesEachDefect(t *testing.T) {
	dir := t.TempDir()
	good := map[string][]byte{"app/sheytan-music-visualizer.exe": []byte("MZ sheytan-music-visualizer")}
	wz := filepath.Join(dir, "windows.zip")
	if err := os.WriteFile(wz, zipWithPad(t, good), 0o644); err != nil {
		t.Fatal(err)
	}
	lt := filepath.Join(dir, "linux.tar.gz")
	if err := os.WriteFile(lt, tarGzWithPad(t, "x/sheytan-music-visualizer"), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := filepath.Join(dir, "macos.zip")
	if err := os.WriteFile(mt, zipWithPad(t, map[string][]byte{
		"SHEYTAN.app/Contents/Info.plist": []byte("<plist/>"),
		"SHEYTAN.app/Contents/MacOS/app":  []byte("mach-o"),
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(dir, "app.apk")
	if err := os.WriteFile(at, zipWithPad(t, map[string][]byte{
		"AndroidManifest.xml":     []byte("<manifest/>"),
		"lib/arm64-v8a/libapp.so": []byte("elf"),
	}), 0o644); err != nil {
		t.Fatal(err)
	}

	// Missing candidate refuses.
	if got := run([]string{"validate-candidates", filepath.Join(dir, "nope.zip"), lt, mt, at}); got != 1 {
		t.Fatalf("missing candidate must refuse (exit 1), got %d", got)
	}

	// Wrong-content: android apk without the arm64-v8a marker.
	if err := os.WriteFile(at, zipWithPad(t, map[string][]byte{
		"AndroidManifest.xml": []byte("<manifest/>"),
		"classes.dex":         []byte("dex"),
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"validate-candidates", wz, lt, mt, at}); got != 1 {
		t.Fatalf("apk lacking arm64-v8a marker must refuse, got %d", got)
	}

	// Not a zip / not a tar.gz.
	if err := os.WriteFile(wz, bytes.Repeat([]byte("junk"), 300000), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"validate-candidates", wz, lt, mt, at}); got != 1 {
		t.Fatalf("corrupt windows zip must refuse, got %d", got)
	}
	if err := os.WriteFile(wz, zipWithPad(t, good), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lt, bytes.Repeat([]byte("junk"), 300000), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"validate-candidates", wz, lt, mt, at}); got != 1 {
		t.Fatalf("corrupt linux tar must refuse, got %d", got)
	}
}

func TestValidateCandidatesUsage(t *testing.T) {
	if got := run([]string{"validate-candidates"}); got != 2 {
		t.Fatalf("usage error must exit 2, got %d", got)
	}
}
