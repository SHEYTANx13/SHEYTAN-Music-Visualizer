package main

// write-package-status main_test.go — fixtures proving the
// persisted-evidence-only contract: gate verdict records, proof files,
// the archive scan rules (bundled media tools, nested archives, DLL
// under tools/, per-file budget, the SHEYTAN-MV exemption) and the
// VERIFIED / TEST_ONLY / UNAVAILABLE status matrix.

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gate(t *testing.T, logDir, gateName, verdict string) {
	writeFile(t, filepath.Join(logDir, "gate-results", gateName+".result.json"),
		`{"gate":"`+gateName+`","verdict":"`+verdict+`"}`)
}

func zipArchive(t *testing.T, path string, entries map[string]int64) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, size := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		// Real zero bytes: the zip writer recomputes the uncompressed
		// size from the written data, so the declared size must actually
		// be written for the scanner's per-file budget to see it.
		if _, err := w.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
	}
	zw.Close()
	os.WriteFile(path, buf.Bytes(), 0o644)
}

func baseOpts(dir string) map[string]string {
	return map[string]string{
		"platform": "linux-x64", "package": filepath.Join(dir, "pkg.zip"),
		"package-file": "dist/SHEYTAN-Music-Visualizer-linux-x64.zip",
		"app-dir":      "SHEYTAN-Music-Visualizer-linux-x64", "log-dir": filepath.Join(dir, "ci-logs"),
		"commit-expected": "52cb00ba44ea2f8eee08e2a9ec41822fe4dd63ab",
		"commit-observed": "52cb00ba44ea2f8eee08e2a9ec41822fe4dd63ab",
		"commit-verified": "true", "commit-source": "test", "commit-reason": "",
	}
}

func TestVerifiedRequiresFullEvidenceChain(t *testing.T) {
	dir := t.TempDir()
	// Clean archive: app exe (exempt), assets, nothing bundled.
	zipArchive(t, baseOpts(dir)["package"], map[string]int64{
		"SHEYTAN-Music-Visualizer-linux-x64/app-wails":    40 << 20,
		"SHEYTAN-Music-Visualizer-linux-x64/readme.md":    4 << 10,
		"SHEYTAN-Music-Visualizer-linux-x64/assets/a.png": 900 << 10,
	})
	logDir := baseOpts(dir)["log-dir"]
	for _, g := range packageGates {
		gate(t, logDir, g, "PASS")
	}
	for _, g := range qualityGates {
		gate(t, logDir, g, "PASS")
	}
	gate(t, logDir, "media-tools-downloader-tests", "PASS")
	gate(t, logDir, "media-tools-pinned-install", "PASS")
	writeFile(t, filepath.Join(logDir, "export-proof-h264.result.txt"), "PASS /tmp/out.mp4")
	writeFile(t, filepath.Join(logDir, "export-proof-h265.result.txt"), "PASS /tmp/out265.mp4")

	rec := buildRecord(baseOpts(dir))
	if rec.PackageStatus != "VERIFIED" {
		t.Fatalf("status = %s, want VERIFIED (reason trail: %s)", rec.PackageStatus, rec.CommitReason)
	}
	if rec.UILayoutMatrix != "PASS" || rec.CrashFaultInjection != "PASS" {
		t.Fatalf("matrices: %s / %s", rec.UILayoutMatrix, rec.CrashFaultInjection)
	}
}

func TestBundledMediaToolsForceUnavailable(t *testing.T) {
	dir := t.TempDir()
	zipArchive(t, baseOpts(dir)["package"], map[string]int64{
		"SHEYTAN-Music-Visualizer-linux-x64/app-wails":               40 << 20,
		"SHEYTAN-Music-Visualizer-linux-x64/tools/ffmpeg/bin/ffmpeg": 70 << 20,
	})
	rec := buildRecord(baseOpts(dir))
	if rec.PackageStatus != "UNAVAILABLE" {
		t.Fatalf("status = %s, want UNAVAILABLE when ffmpeg is bundled", rec.PackageStatus)
	}
	if !rec.FFmpegBinariesBundle {
		t.Fatal("ffmpeg_binaries_bundled must be true")
	}
	if !strings.Contains(rec.CommitReason, "bundled media-tool binaries detected") {
		t.Fatalf("reason must name the violation: %s", rec.CommitReason)
	}
}

func TestScanRules(t *testing.T) {
	dir := t.TempDir()
	opts := baseOpts(dir)
	zipArchive(t, opts["package"], map[string]int64{
		"app/sheytan-mv.exe":  45 << 20, // exempt from the per-file bound
		"app/tools/codec.dll": 1 << 10,  // dll under tools/ -> violation
		"app/data/inner.zip":  1 << 10,  // nested archive -> violation
	})
	archiveValid, bundled, clean := scanArchive(opts["package"])
	if !archiveValid || bundled || clean {
		t.Fatalf("scan: valid=%v bundled=%v clean=%v, want true/false/false", archiveValid, bundled, clean)
	}
}

func TestMissingGateRecordIsNeverAPass(t *testing.T) {
	dir := t.TempDir()
	zipArchive(t, baseOpts(dir)["package"], map[string]int64{
		"app/sheytan-mv": 40 << 20,
	})
	// No gate records at all: downloader fixture SKIPPED, self-check FAIL,
	// proofs NOT RUN -> soft failure -> TEST_ONLY (not VERIFIED).
	rec := buildRecord(baseOpts(dir))
	if rec.PackageStatus != "TEST_ONLY" {
		t.Fatalf("status = %s, want TEST_ONLY without any gate records", rec.PackageStatus)
	}
	if rec.MediaToolsDownloaderFixture != "SKIPPED" || rec.AppLaunchSelfCheck != "FAIL" ||
		rec.H264ExportProof != "NOT RUN" || rec.H265SoftwareExportProof != "NOT RUN" {
		t.Fatalf("evidence defaults drifted: %+v", rec)
	}
	if rec.UILayoutMatrix != "FAIL" || rec.CrashFaultInjection != "FAIL" {
		t.Fatalf("owning suites never executed -> FAIL matrices: %s/%s", rec.UILayoutMatrix, rec.CrashFaultInjection)
	}
}

func TestUnverifiedCommitForcesUnavailable(t *testing.T) {
	dir := t.TempDir()
	opts := baseOpts(dir)
	opts["commit-verified"] = "false"
	zipArchive(t, opts["package"], map[string]int64{"app/sheytan-mv": 40 << 20})
	rec := buildRecord(opts)
	if rec.PackageStatus != "UNAVAILABLE" || rec.CommitVerified {
		t.Fatalf("unverified commit must force UNAVAILABLE: %+v", rec)
	}
}

func TestMissingArchiveForcesUnavailable(t *testing.T) {
	dir := t.TempDir()
	opts := baseOpts(dir)
	opts["package"] = filepath.Join(dir, "does-not-exist.tar.gz")
	rec := buildRecord(opts)
	if rec.PackageStatus != "UNAVAILABLE" || rec.PackageBytes != 0 {
		t.Fatalf("missing archive must force UNAVAILABLE: %+v", rec)
	}
}

func TestRunFlagContract(t *testing.T) {
	// Missing required flag fails closed with exit 2.
	if got := run([]string{"write-package-status", "--platform", "linux-x64"}); got != 2 {
		t.Fatalf("missing flags must exit 2, got %d", got)
	}
	// Bad commit-verified value fails closed.
	if got := run([]string{"write-package-status", "--platform", "p", "--package", "x",
		"--package-file", "f", "--app-dir", "a", "--log-dir", "l", "--out", "o.json",
		"--commit-verified", "maybe"}); got != 2 {
		t.Fatalf("bad --commit-verified must exit 2, got %d", got)
	}
}

// TestRejectsPositionalArguments is the run-50245688224 regression test:
// Go's flag package stops parsing at the first non-flag argument, so the
// legacy python-era script-path element the Windows caller carried made
// every required flag unparsed (exit 2, "required flag ... is empty or
// unset" x7) and failed package-status-record on every run that produced
// the ZIP. The writer must NAME the positional loudly instead.
func TestRejectsPositionalArguments(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldErr := os.Stderr
	os.Stderr = w
	rc := run([]string{
		"scripts/ci/write-package-status", // the reproduced legacy positional
		"--platform", "windows-x64",
		"--package", "dist/x.zip",
		"--package-file", "dist/SHEYTAN-Music-Visualizer-windows-x64.zip",
		"--app-dir", "app", "--log-dir", "ci-logs",
		"--out", filepath.Join(t.TempDir(), "status.json"),
		"--commit-verified", "true",
	})
	os.Stderr = oldErr
	w.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	r.Close()
	if rc != 2 {
		t.Fatalf("positional argument must exit 2, got %d", rc)
	}
	if !strings.Contains(buf.String(), "unexpected positional argument") {
		t.Fatalf("stderr must name the positional contract error, got: %s", buf.String())
	}
}

// TestFlagsOnlyInvocationSucceeds proves the exact caller contract of
// build-windows.ps1 / build-linux.sh after the run-50245688224 repair:
// a FLAGS-ONLY invocation parses every required flag and writes the
// record (UNAVAILABLE against missing evidence — the honest fold — but
// exit 0, because a written record is the gate's success criterion).
func TestFlagsOnlyInvocationSucceeds(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "ci-logs")
	out := filepath.Join(dir, "package-status-windows.json")
	rc := run([]string{
		"--platform", "windows-x64",
		"--package", filepath.Join(dir, "missing.zip"),
		"--package-file", "dist/SHEYTAN-Music-Visualizer-windows-x64.zip",
		"--app-dir", "SHEYTAN-Music-Visualizer-windows-x64",
		"--log-dir", logDir,
		"--out", out,
		"--commit-expected", "faf47d2824274e474c992690d9d3b3beef5fd5ee",
		"--commit-observed", "not-observed",
		"--commit-verified", "false",
		"--commit-source", "test",
		"--commit-reason", "",
	})
	if rc != 0 {
		t.Fatalf("flags-only invocation must exit 0, got %d", rc)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("record must be written: %v", err)
	}
	if !strings.Contains(string(data), `"package_status": "UNAVAILABLE"`) {
		t.Fatalf("missing evidence must fold to UNAVAILABLE, got: %s", data)
	}
}
