package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckValue(t *testing.T) {
	valid := []string{
		"always()",
		"${{ !cancelled() }}",
		"always() && !cancelled()",
		"${{ steps.win_package_decision.outputs.package_uploaded == 'true' }}",
		"failure()",
	}
	for _, v := range valid {
		if problem := checkValue(v); problem != "" {
			t.Errorf("checkValue(%q) = %q, want valid", v, problem)
		}
	}
	invalid := []struct{ value, wantSub string }{
		{"${ always() && !cancelled() }", "malformed single-brace"},
		{"${{ always() ", "unbalanced"},
		{"${{ a }} }}", "unbalanced"},
	}
	for _, c := range invalid {
		problem := checkValue(c.value)
		if problem == "" {
			t.Errorf("checkValue(%q) = valid, want violation", c.value)
		} else if !strings.Contains(problem, c.wantSub) {
			t.Errorf("checkValue(%q) = %q, want substring %q", c.value, problem, c.wantSub)
		}
	}
}

func TestScanFile(t *testing.T) {
	dir := t.TempDir()
	clean := "name: ci\non: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    if: always()\n    steps:\n      - name: s\n        if: ${{ !cancelled() }}\n        run: echo hi\n"
	bad := "name: ci\njobs:\n  a:\n    if: ${ always() }\n    steps:\n      - name: s\n        run: echo hi\n"
	nested := "name: ci\njobs:\n  a:\n    steps:\n      - name: s\n        if: ${{ always() && !cancelled() }}\n        run: echo hi\n"

	cleanPath := filepath.Join(dir, "clean.yml")
	if err := os.WriteFile(cleanPath, []byte(clean), 0o644); err != nil {
		t.Fatal(err)
	}
	badPath := filepath.Join(dir, "bad.yml")
	if err := os.WriteFile(badPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	nestedPath := filepath.Join(dir, "nested.yml")
	if err := os.WriteFile(nestedPath, []byte(nested), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if rc := scanFile(cleanPath, &out, &out); rc != 0 {
		t.Errorf("clean workflow scan rc=%d out=%q", rc, out.String())
	}
	out.Reset()
	if rc := scanFile(badPath, &out, &out); rc != 1 {
		t.Errorf("malformed workflow scan rc=%d, want 1", rc)
	}
	if !strings.Contains(out.String(), "malformed single-brace") {
		t.Errorf("missing violation text: %q", out.String())
	}
	out.Reset()
	if rc := scanFile(nestedPath, &out, &out); rc != 0 {
		t.Errorf("step-level if scan rc=%d out=%q", rc, out.String())
	}
}

func TestScanFileNoJobs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.yml")
	if err := os.WriteFile(p, []byte("name: not a workflow\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if rc := scanFile(p, &out, &out); rc != 1 || !strings.Contains(out.String(), "no jobs mapping") {
		t.Errorf("rc=%d out=%q", rc, out.String())
	}
}

func TestJobIf(t *testing.T) {
	text := "name: ci\njobs:\n  collect-logs:\n    if: always()\n    steps:\n      - run: x\n  final-verdict:\n    runs-on: ubuntu-latest\n    steps:\n      - run: y\n"
	v, found := jobIf(text, "collect-logs")
	if !found || v != "always()" {
		t.Errorf("collect-logs if = %q found=%v", v, found)
	}
	v, found = jobIf(text, "final-verdict")
	if !found || v != "" {
		t.Errorf("final-verdict if = %q found=%v (job without if must yield empty)", v, found)
	}
	if _, found = jobIf(text, "missing"); found {
		t.Error("missing job reported found")
	}
}

func TestRunCheckValueMode(t *testing.T) {
	in := strings.NewReader("always()\n${ always() }\n${{ ok }}\n")
	var out, errOut bytes.Buffer
	rc := run([]string{"--check-value"}, in, &out, &errOut)
	if rc != 1 {
		t.Errorf("rc=%d, want 1", rc)
	}
	if !strings.Contains(errOut.String(), "INVALID: malformed single-brace") {
		t.Errorf("stderr=%q", errOut.String())
	}
}

func TestRunJobIfMode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "wf.yml")
	if err := os.WriteFile(p, []byte("jobs:\n  collect-logs:\n    if: always()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	rc := run([]string{"--job-if", p, "collect-logs"}, strings.NewReader(""), &out, &errOut)
	if rc != 0 || strings.TrimSpace(out.String()) != "always()" {
		t.Errorf("rc=%d out=%q err=%q", rc, out.String(), errOut.String())
	}
	rc = run([]string{"--job-if", p, "nope"}, strings.NewReader(""), &out, &errOut)
	if rc != 3 {
		t.Errorf("missing job rc=%d, want 3", rc)
	}
}
