package mediatools

// runtimeinfo_test.go — run-47039864151 (task addendum §5) fixtures:
// the installed-version evidence must come from EXECUTING the
// installed binaries and parsing the banner reliably. Fixtures use
// stub executables (POSIX shell scripts that print a realistic
// banner) so the detection path is exercised end-to-end with zero
// real network and zero dependence on a system FFmpeg build.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func requireUnixForStub(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub-executable fixtures need a POSIX shell; the hosted windows lane does not run go test")
	}
}

func writeStubBinary(t *testing.T, dir, name, banner string, exitCode int) string {
	t.Helper()
	path := filepath.Join(dir, name)
	script := "#!/bin/sh\n" +
		"printf '%s\\n' " + quoteShell(banner) + "\n" +
		"exit " + itoa(exitCode) + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub %s: %v", name, err)
	}
	return path
}

func quoteShell(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func TestParseVersionLine(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "upstream BtbN banner",
			in:   "ffmpeg version n9.0.2-61-gd59078794d Copyright (c) 2000-2026 the FFmpeg developers\nbuilt with gcc 13.2.0\n",
			want: "n9.0.2-61-gd59078794d",
		},
		{
			name: "distro banner",
			in:   "ffmpeg version 7.1.5-0+deb13u1 Copyright (c) 2000-2026 the FFmpeg developers\n",
			want: "7.1.5-0+deb13u1",
		},
		{
			name: "ffprobe banner",
			in:   "ffprobe version 7.1.5-0+deb13u1\n",
			want: "7.1.5-0+deb13u1",
		},
		{
			name: "no banner line",
			in:   "garbage output\nsecond line\n",
			want: "",
		},
		{
			name: "empty output",
			in:   "",
			want: "",
		},
		{
			name: "bare version without suffix",
			in:   "ffmpeg version 7.1\n",
			want: "7.1",
		},
		{
			name: "wrong component name is not matched",
			in:   "ffprobe version 7.1\n",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseVersionLine("ffmpeg", tc.in); got != tc.want && !strings.HasPrefix(tc.name, "ffprobe") {
				t.Fatalf("parseVersionLine(ffmpeg) = %q, want %q", got, tc.want)
			}
		})
	}
	// The ffprobe-specific case is asserted directly.
	if got := parseVersionLine("ffprobe", "ffprobe version 7.1.5-0+deb13u1\n"); got != "7.1.5-0+deb13u1" {
		t.Fatalf("parseVersionLine(ffprobe) = %q", got)
	}
	if got := parseVersionLine("ffmpeg", "ffprobe version 7.1\n"); got != "" {
		t.Fatalf("parseVersionLine must not match a foreign component banner, got %q", got)
	}
}

func TestRuntimeVersionsForExecutesBinaries(t *testing.T) {
	requireUnixForStub(t)
	dir := t.TempDir()
	ff := writeStubBinary(t, dir, "ffmpeg",
		"ffmpeg version n9.0.2-61-gd59078794d Copyright (c) 2000-2026 the FFmpeg developers", 0)
	fp := writeStubBinary(t, dir, "ffprobe",
		"ffprobe version n9.0.2-61-gd59078794d Copyright (c) 2000-2026 the FFmpeg developers", 0)

	pair := RuntimeVersionsFor(&InstalledInfo{FFmpeg: ff, FFprobe: fp})
	if pair.FFmpeg.Detected != "n9.0.2-61-gd59078794d" {
		t.Fatalf("ffmpeg detected = %q (error=%q)", pair.FFmpeg.Detected, pair.FFmpeg.Error)
	}
	if pair.FFprobe.Detected != "n9.0.2-61-gd59078794d" {
		t.Fatalf("ffprobe detected = %q (error=%q)", pair.FFprobe.Detected, pair.FFprobe.Error)
	}
	if pair.FFmpeg.Source != "executed binary" || pair.FFprobe.Source != "executed binary" {
		t.Fatalf("source labels wrong: %+v", pair)
	}
	if pair.FFmpeg.Error != "" || pair.FFprobe.Error != "" {
		t.Fatalf("unexpected component errors: %+v", pair)
	}
}

func TestRuntimeVersionsForReportsComponentError(t *testing.T) {
	requireUnixForStub(t)
	dir := t.TempDir()
	// ffmpeg answers; ffprobe exits non-zero — the honest per-component
	// error must be visible instead of a silently masked pair.
	ff := writeStubBinary(t, dir, "ffmpeg", "ffmpeg version 7.1.5-0+deb13u1 Copyright", 0)
	fp := writeStubBinary(t, dir, "ffprobe", "ffprobe: some failure", 2)

	pair := RuntimeVersionsFor(&InstalledInfo{FFmpeg: ff, FFprobe: fp})
	if pair.FFmpeg.Detected != "7.1.5-0+deb13u1" {
		t.Fatalf("ffmpeg detected = %q", pair.FFmpeg.Detected)
	}
	if pair.FFprobe.Detected != "" || pair.FFprobe.Error == "" {
		t.Fatalf("ffprobe must carry the honest error, got %+v", pair.FFprobe)
	}
	if !strings.Contains(pair.FFprobe.Error, "ffprobe") {
		t.Fatalf("ffprobe error must name the component, got %q", pair.FFprobe.Error)
	}
}

func TestRuntimeVersionsForNilInstall(t *testing.T) {
	pair := RuntimeVersionsFor(nil)
	if pair.FFmpeg.Detected != "" || pair.FFprobe.Detected != "" {
		t.Fatalf("nil install must not invent versions: %+v", pair)
	}
	if pair.FFmpeg.Error == "" || pair.FFprobe.Error == "" {
		t.Fatalf("nil install must carry the honest not-installed reason: %+v", pair)
	}
}

func TestRuntimeVersionsForMissingBinary(t *testing.T) {
	requireUnixForStub(t)
	dir := t.TempDir()
	ff := writeStubBinary(t, dir, "ffmpeg", "ffmpeg version 7.1.5 Copyright", 0)
	pair := RuntimeVersionsFor(&InstalledInfo{FFmpeg: ff, FFprobe: filepath.Join(dir, "ffprobe")})
	if pair.FFmpeg.Detected == "" {
		t.Fatalf("ffmpeg should have been probed: %+v", pair.FFmpeg)
	}
	if pair.FFprobe.Error == "" || pair.FFprobe.Source != "missing binary" {
		t.Fatalf("missing ffprobe binary must be reported honestly: %+v", pair.FFprobe)
	}
}
