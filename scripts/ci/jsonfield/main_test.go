package main

// jsonfield main_test.go — fixtures for both modes, defaults and the
// loud malformed-JSON failure.

import (
	"io"
	"strings"
	"testing"
)

type runResult struct {
	code   int
	output string
	stderr string
}

func runWithStdin(t *testing.T, args []string, in string) runResult {
	t.Helper()
	var outBuf, errBuf strings.Builder
	code := run(args, strings.NewReader(in), &outBuf, &errBuf)
	return runResult{code: code, output: outBuf.String(), stderr: errBuf.String()}
}

func TestKeyMode(t *testing.T) {
	in := `{"observed":"52cb","verified":true}`
	got := runWithStdin(t, []string{"--key", "observed", "--default", "not-observed"}, in)
	if got.output != "52cb\n" || got.code != 0 {
		t.Fatalf("string mode: code=%d out=%q", got.code, got.output)
	}
	got = runWithStdin(t, []string{"--key", "missing", "--default", "not-observed"}, in)
	if got.output != "not-observed\n" || got.code != 0 {
		t.Fatalf("default mode: code=%d out=%q", got.code, got.output)
	}
}

func TestBoolMode(t *testing.T) {
	got := runWithStdin(t, []string{"--bool", "verified"}, `{"verified":true}`)
	if got.output != "true\n" || got.code != 0 {
		t.Fatalf("bool true: code=%d out=%q", got.code, got.output)
	}
	got = runWithStdin(t, []string{"--bool", "verified"}, `{"verified":false}`)
	if got.output != "false\n" || got.code != 0 {
		t.Fatalf("bool false: code=%d out=%q", got.code, got.output)
	}
	got = runWithStdin(t, []string{"--bool", "absent"}, `{"x":1}`)
	if got.output != "false\n" || got.code != 0 {
		t.Fatalf("bool absent must print false: code=%d out=%q", got.code, got.output)
	}
	got = runWithStdin(t, []string{"--bool", "verified"}, `{"verified":"yes"}`)
	if got.output != "false\n" {
		t.Fatalf("non-boolean must print false: out=%q", got.output)
	}
}

func TestMalformedJSONFailsLoudly(t *testing.T) {
	got := runWithStdin(t, []string{"--key", "x"}, "{nope")
	if got.code != 2 {
		t.Fatalf("malformed JSON must exit 2, got %d", got.code)
	}
	if !strings.Contains(got.stderr, "malformed JSON document") {
		t.Fatalf("stderr must name the defect: %q", got.stderr)
	}
}

func TestUsageErrors(t *testing.T) {
	got := runWithStdin(t, nil, `{"a":1}`)
	if got.code != 2 {
		t.Fatalf("no mode flag must exit 2, got %d", got.code)
	}
	got = runWithStdin(t, []string{"--key", "a", "--bool", "b"}, `{"a":1}`)
	if got.code != 2 {
		t.Fatalf("both mode flags must exit 2, got %d", got.code)
	}
}

func TestLenMode(t *testing.T) {
	var out strings.Builder
	rc := run([]string{"--len", "jobs"}, strings.NewReader(`{"jobs":[{"name":"a"},{"name":"b"},{"name":"c"},{"name":"d"}]}`), &out, io.Discard)
	if rc != 0 || out.String() != "4\n" {
		t.Fatalf("len jobs rc=%d out=%q", rc, out.String())
	}
	out.Reset()
	rc = run([]string{"--len", "downloads"}, strings.NewReader(`{"jobs":[]}`), &out, io.Discard)
	if rc != 0 || out.String() != "0\n" {
		t.Fatalf("absent path rc=%d out=%q", rc, out.String())
	}
	out.Reset()
	rc = run([]string{"--len", "codeql"}, strings.NewReader(`{"codeql":{"result":"x"}}`), &out, io.Discard)
	if rc != 0 || out.String() != "1\n" {
		t.Fatalf("object len rc=%d out=%q", rc, out.String())
	}
}
