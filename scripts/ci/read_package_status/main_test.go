package main

// read_package_status main_test.go — fixtures proving the eval-safe
// contract: shell-quoted key=value output, fail-closed defaults for
// absent keys and a fail-soft silence for missing/malformed records.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRecord(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "package-status-linux.json")
	if content != "" {
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func runCapture(args []string) (int, string) {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	code := run(args)
	w.Close()
	os.Stdout = old
	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	return code, string(buf[:n])
}

func TestFullFieldSet(t *testing.T) {
	p := writeRecord(t, `{"package_status":"VERIFIED","ffmpeg_binaries_bundled":false,`+
		`"media_tools_downloader_fixture":"PASS","app_launch_self_check":"PASS",`+
		`"h264_export_proof":"PASS /tmp/o.mp4","h265_software_export_proof":"NOT RUN"}`)
	code, out := runCapture([]string{"--fields", "status,bundled,downloader,self_check,h264,h265", p})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"status=VERIFIED", "bundled=false", "downloader=PASS",
		"self_check=PASS", "h264='PASS /tmp/o.mp4'", "h265='NOT RUN'",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestDefaultsForAbsentKeys(t *testing.T) {
	p := writeRecord(t, `{}`)
	code, out := runCapture([]string{"--fields", "status,bundled,downloader,self_check,h264,h265", p})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"status=UNAVAILABLE", "bundled=true", "downloader=SKIPPED",
		"self_check=FAIL", "h264='NOT RUN'", "h265='NOT RUN'",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("default missing %q:\n%s", want, out)
		}
	}
}

func TestFailSoftOnMissingAndMalformed(t *testing.T) {
	code, out := runCapture([]string{"--fields", "status,bundled,downloader,self_check,h264,h265", filepath.Join(t.TempDir(), "nope.json")})
	if code != 0 || out != "" {
		t.Fatalf("missing record must be silent success: code=%d out=%q", code, out)
	}
	p := writeRecord(t, "{not json")
	code, out = runCapture([]string{"--fields", "status,bundled,downloader,self_check,h264,h265", p})
	if code != 0 || out != "" {
		t.Fatalf("malformed record must be silent success: code=%d out=%q", code, out)
	}
}

func TestFieldSelectionAndQuoting(t *testing.T) {
	p := writeRecord(t, `{"package_status":"TEST_ONLY","app_launch_self_check":"PASS"}`)
	code, out := runCapture([]string{"--fields", "self_check,status", p})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "self_check=") || !strings.HasPrefix(lines[1], "status=") {
		t.Fatalf("field selection/order drifted:\n%s", out)
	}
}
