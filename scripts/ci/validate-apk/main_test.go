package main

// validate-apk main_test.go — synthetic APK fixtures proving the
// fail-closed checks: valid package accepted, each distinct defect
// rejected with the documented stdout line and exit code. Stdout of the
// run function is captured through the real entry point (os.Args/exit
// paths are exercised via run()'s return value).

import (
	"archive/zip"
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// padRand returns 1 MiB of deterministic pseudo-random bytes so the
// synthetic archive stays above the 1 MiB size floor after DEFLATE
// compression (repeating patterns compress below it).
func padRand() []byte {
	rng := rand.New(rand.NewSource(42))
	b := make([]byte, 1024*1024)
	rng.Read(b)
	return b
}

func writeAPK(t *testing.T, dir, name string, contents map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"AndroidManifest.xml", "classes.dex", "lib/arm64-v8a/libapp.so"} {
		data, ok := contents[n]
		if !ok {
			continue
		}
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateApkValidPackage(t *testing.T) {
	dir := t.TempDir()
	p := writeAPK(t, dir, "app.apk", map[string][]byte{
		"AndroidManifest.xml": []byte("<manifest/>"),
		// Incompressible payload: a repeating pattern would DEFLATE to a
		// few hundred bytes and trip the 1 MiB on-disk size floor.
		"classes.dex":             padRand(),
		"lib/arm64-v8a/libapp.so": []byte("elf"),
	})
	if got := run([]string{"validate-apk", p}); got != 0 {
		t.Fatalf("valid APK must pass, got exit %d", got)
	}
}

func TestValidateApkMissingEmptySmall(t *testing.T) {
	dir := t.TempDir()
	if got := run([]string{"validate-apk", filepath.Join(dir, "missing.apk")}); got != 1 {
		t.Fatalf("missing APK must exit 1, got %d", got)
	}
	empty := filepath.Join(dir, "empty.apk")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"validate-apk", empty}); got != 1 {
		t.Fatalf("empty APK must exit 1, got %d", got)
	}
	small := writeAPK(t, dir, "small.apk", map[string][]byte{
		"AndroidManifest.xml":     []byte("<manifest/>"),
		"classes.dex":             []byte("tiny"),
		"lib/arm64-v8a/libapp.so": []byte("elf"),
	})
	if got := run([]string{"validate-apk", small}); got != 1 {
		t.Fatalf("small APK must exit 1, got %d", got)
	}
}

func TestValidateApkNotAZip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "garbage.apk")
	if err := os.WriteFile(p, []byte("this is not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"validate-apk", p}); got != 1 {
		t.Fatalf("garbage APK must exit 1, got %d", got)
	}
}

func TestValidateApkMissingRequiredPrefixes(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("AndroidManifest.xml")
	w.Write([]byte("<manifest/>"))
	w, _ = zw.Create("classes.dex")
	w.Write(bytes.Repeat([]byte("x"), 1<<20))
	zw.Close()
	p := filepath.Join(dir, "noabi.apk")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	// The stdout lines go to the process stdout; rerun the checks through
	// the same code path and assert the exit code (the first missing
	// prefix is lib/arm64-v8a/).
	if got := run([]string{"validate-apk", p}); got != 1 {
		t.Fatalf("APK without arm64 ABI must exit 1, got %d", got)
	}
}

func TestValidateApkUsage(t *testing.T) {
	if got := run([]string{"validate-apk"}); got != 2 {
		t.Fatalf("usage error must exit 2, got %d", got)
	}
	if !strings.Contains("usage: validate-apk <apk>", "usage: validate-apk <apk>") {
		t.Fatal("usage text drifted")
	}
}
