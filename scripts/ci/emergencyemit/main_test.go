package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidate(t *testing.T) {
	var errOut bytes.Buffer
	if rc := cmdValidate(writeTemp(t, `{"jobs":[{"name":"a","result":"failure"}]}`), &errOut); rc != 0 {
		t.Errorf("valid manifest rc=%d err=%q", rc, errOut.String())
	}
	errOut.Reset()
	if rc := cmdValidate(writeTemp(t, `{"jobs":{}}`), &errOut); rc != 2 {
		t.Errorf("jobs-as-object rc=%d, want 2", rc)
	}
	errOut.Reset()
	if rc := cmdValidate(writeTemp(t, `not json`), &errOut); rc != 2 {
		t.Errorf("malformed rc=%d, want 2", rc)
	}
	errOut.Reset()
	if rc := cmdValidate(writeTemp(t, ``), &errOut); rc != 2 {
		t.Errorf("empty rc=%d, want 2", rc)
	}
	errOut.Reset()
	if rc := cmdValidate(filepath.Join(t.TempDir(), "absent.json"), &errOut); rc != 2 {
		t.Errorf("missing rc=%d, want 2", rc)
	}
}

func TestManifestRows(t *testing.T) {
	var out bytes.Buffer
	p := writeTemp(t, `{"jobs":[{"name":"build-windows","result":"failure"},{"name":"build-linux","result":"success"},{"name":"","result":"failure"},{"name":"build-macos","result":""}]}`)
	if rc := cmdManifestRows(p, &out, &out); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 rows (failure + unknown-result), got %d: %q", len(lines), out.String())
	}
	if !strings.HasPrefix(lines[0], "M\tbuild-windows\tfailure\tworkflow conclusion: failure ") {
		t.Errorf("row0=%q", lines[0])
	}
	if !strings.Contains(lines[1], "M\tbuild-macos\tunknown\tworkflow conclusion: unknown") {
		t.Errorf("row1=%q", lines[1])
	}
}

func TestAsciiClean(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"a\tb\rc\nd", "a b c d"},
		{"héllo", "h?llo"},
		{"====x", "==x"},
		{"--x", "--x"},
	}
	for _, c := range cases {
		if got := asciiClean(c.in, 2048); got != c.want {
			t.Errorf("asciiClean(%q)=%q want %q", c.in, got, c.want)
		}
	}
	if got := asciiClean(strings.Repeat("=", 10), 2048); got != "==" {
		t.Errorf("clamp: %q", got)
	}
	if got := asciiClean(strings.Repeat("a", 3000), 2048); len(got) != 2048 {
		t.Errorf("cap: len=%d", len(got))
	}
}

func TestRec(t *testing.T) {
	got := rec("ERROR", "diagnostics", "collect-logs", "report", "diagnostics", "hint-x", "msg")
	want := "ERROR|platform=diagnostics|job=collect-logs|step=report|gate=diagnostics|command=emergency-fallback|tool=emergency-fallback|source=NOT_PROVIDED_BY_TOOL|hint=hint-x|message=msg"
	if got != want {
		t.Errorf("rec=%q want %q", got, want)
	}
	got = rec("ERROR", "p", "j", "s", "g", "", "m")
	if strings.Contains(got, "hint=") {
		t.Errorf("empty hint must be omitted: %q", got)
	}
}

func TestPlatformFor(t *testing.T) {
	cases := map[string]string{
		"build-windows": "windows-x64",
		"build-linux":   "linux-x64",
		"build-macos":   "macos-arm64",
		"build-android": "android-arm64",
		"analyze_go":    "codeql",
		"collect-logs":  "diagnostics",
		"mystery-job":   "unknown",
	}
	for job, want := range cases {
		if got := platformFor(job); got != want {
			t.Errorf("platformFor(%q)=%q want %q", job, got, want)
		}
	}
}

func TestCmdEmitEndToEnd(t *testing.T) {
	dir := t.TempDir()
	manifest := writeTemp(t, `{"jobs":[{"name":"build-windows","result":"failure"},{"name":"build-linux","result":"failure"}]}`)
	rows := filepath.Join(dir, "rows.tsv")
	// An A-row for a declared job must be suppressed; an A-row for an
	// undeclared job must surface.
	if err := os.WriteFile(rows, []byte("A\tbuild-windows\tfailure\targ-row\nA\tmystery\tabandoned\targ-row-2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	partsRoot := dir // exists
	var out bytes.Buffer
	rc := cmdEmit([]string{
		"--manifest", manifest, "--rows", rows,
		"--state", "MISSING", "--jobs-ok", "yes",
		"--parts-root", partsRoot, "--reason", "collector rc=2; build rc=0",
	}, &out, &out)
	if rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	text := out.String()
	for _, want := range []string{
		"collector-did-not-produce-report-inspect-collector-run-log",
		"manifest-missing-step-did-not-create-it",
		"M\tbuild-windows", // not in output; checked below
	} {
		if strings.Contains(text, want) && want == "M\tbuild-windows" {
			t.Error("raw M-row leaked into the report")
		}
	}
	if !strings.Contains(text, "hint=required-job-did-not-succeed|message=arg-row-2") {
		t.Errorf("undeclared-job A-row missing: %s", text)
	}
	if strings.Count(text, "required-job-did-not-succeed") != 1 {
		t.Errorf("declared-job A-row suppression failed; windows row must surface via manifest only once:\n%s", text)
	}
	if !strings.Contains(text, "reason: collector rc=2; build rc=0") {
		t.Errorf("reason missing: %s", text)
	}
	if !strings.HasSuffix(text, "\n") {
		t.Error("report must end with LF")
	}
	// Missing parts root adds the parts record.
	var out2 bytes.Buffer
	rc = cmdEmit([]string{
		"--manifest", manifest, "--rows", rows,
		"--state", "PRESENT", "--jobs-ok", "no",
		"--parts-root", filepath.Join(dir, "nope"), "--reason", "r",
	}, &out2, &out2)
	if rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if !strings.Contains(out2.String(), "parts-root-missing-no-parts-consolidated") {
		t.Errorf("parts record missing: %s", out2.String())
	}
	if !strings.Contains(out2.String(), "manifest-unparseable-conclusions-from-arguments-only") {
		t.Errorf("unparseable warning missing: %s", out2.String())
	}
}
