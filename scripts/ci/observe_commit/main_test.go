package main

// observe_commit main_test.go — fixture matrix mirroring the Python
// tool's documented verification rules (run 43090342995 item D) and the
// shared fixture expectations of the bash/PowerShell observers.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func runObserve(expected string, exitCode int, stdout string) (result, error) {
	return observe(expected, exitCode, stdout), nil
}

func TestObserveVerifiesMatchingCommit(t *testing.T) {
	r, _ := runObserve("52cb00ba44ea2f8eee08e2a9ec41822fe4dd63ab", 0,
		`{"version":"1.0.0","commit":"52cb00ba44ea2f8eee08e2a9ec41822fe4dd63ab","date":"2026-12-09T00:00:00Z"}`)
	if !r.Verified || r.Observed != "52cb00ba44ea2f8eee08e2a9ec41822fe4dd63ab" || r.Reason != "" {
		t.Fatalf("matching commit must verify exactly: %+v", r)
	}
}

func TestObserveNonZeroExitNeverVerifies(t *testing.T) {
	r, _ := runObserve("abc", 1, `{"commit":"abc"}`)
	if r.Verified || r.Observed != notObserved {
		t.Fatalf("non-zero exit must never verify: %+v", r)
	}
	if !strings.Contains(r.Reason, "process exited with code 1") {
		t.Fatalf("reason must name the exit code: %q", r.Reason)
	}
}

func TestObserveEmptyMalformedMissingUnknown(t *testing.T) {
	cases := []struct {
		name       string
		stdout     string
		wantObs    string
		wantReason string
	}{
		{"empty", "", notObserved, "no build-info output captured"},
		{"whitespace", "   \n", notObserved, "no build-info output captured"},
		{"malformed", "{not json", notObserved, "build-info JSON malformed"},
		{"not-object", "[1,2]", notObserved, "build-info JSON"},
		{"missing-commit", `{"version":"1"}`, unknown, "commit field missing or empty in build-info JSON"},
		{"empty-commit", `{"commit":"  "}`, unknown, "commit field missing or empty in build-info JSON"},
		{"unknown-default", `{"commit":"unknown"}`, unknown, "embedded commit is the unknown default (metadata not injected)"},
	}
	for _, tc := range cases {
		r, _ := runObserve("abc", 0, tc.stdout)
		if r.Verified {
			t.Fatalf("%s: must never verify: %+v", tc.name, r)
		}
		if r.Observed != tc.wantObs {
			t.Fatalf("%s: observed = %q, want %q", tc.name, r.Observed, tc.wantObs)
		}
		if !strings.HasPrefix(r.Reason, tc.wantReason) {
			t.Fatalf("%s: reason = %q, want prefix %q", tc.name, r.Reason, tc.wantReason)
		}
	}
}

func TestObserveBlankExpectedAndMismatch(t *testing.T) {
	r, _ := runObserve("  ", 0, `{"commit":"abc"}`)
	if r.Verified || r.Observed != "abc" || r.Reason != "expected commit is blank; identity cannot be verified" {
		t.Fatalf("blank expected: %+v", r)
	}
	r, _ = runObserve("def", 0, `{"commit":"abc"}`)
	if r.Verified || r.Observed != "abc" || r.Reason != "observed commit does not match the expected commit" {
		t.Fatalf("mismatch: %+v", r)
	}
}

// TestObserveOutputShape pins the emitted JSON line: exactly the three
// documented keys in the documented order, lowercase booleans.
func TestObserveOutputShape(t *testing.T) {
	r := observe("abc", 0, `{"commit":"abc"}`)
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(r); err != nil {
		t.Fatal(err)
	}
	want := `{"observed":"abc","verified":true,"reason":""}` + "\n"
	if buf.String() != want {
		t.Fatalf("output = %q, want %q", buf.String(), want)
	}
}
