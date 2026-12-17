// Command observe_commit is the bash-side package-status commit observer
// (pure-Go port of the former scripts/ci/observe_commit.py; the Python
// tool was removed in the run-48156893106 pure-Go CI migration).
//
// Single documented contract (run 43090342995 item D): the observed commit
// comes EXCLUSIVELY from the app's machine-readable `--build-info-json`
// output, parsed with a real JSON decoder. Human `--version` console text
// is never scraped. Verification rules MUST stay identical to
// scripts/ci/Get-PackageCommitStatus.ps1 (the PowerShell-side observer;
// both are covered by the same fixture matrix):
//
//   - A non-zero process exit code is never verified, regardless of output.
//   - Empty/whitespace output, malformed JSON, a missing/empty commit field
//     and the literal "unknown" default are never verified.
//   - The observed value is reported EXACTLY as embedded; trailing
//     LF/CRLF/whitespace of the whole stdout is tolerated by the decoder.
//   - A non-blank expected commit must equal the observed commit exactly.
//
// Usage:
//
//	observe_commit <expected-commit> <process-exit-code>   # JSON on stdin
//
// Output: one JSON line {"observed": ..., "verified": bool, "reason": ...}
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	notObserved = "not-observed"
	unknown     = "unknown"
)

// result is the single JSON line emitted on stdout. Field order matches
// the former Python tool's json.dumps insertion order.
type result struct {
	Observed string `json:"observed"`
	Verified bool   `json:"verified"`
	Reason   string `json:"reason"`
}

// observe implements the verification rules above. stdout is the whole
// captured stdout of the --build-info-json process.
func observe(expectedCommit string, processExitCode int, stdout string) result {
	res := result{Observed: notObserved, Verified: false, Reason: ""}
	if processExitCode != 0 {
		res.Reason = fmt.Sprintf("process exited with code %d; output is not trusted", processExitCode)
		return res
	}
	if strings.TrimSpace(stdout) == "" {
		res.Reason = "no build-info output captured"
		return res
	}
	var info map[string]any
	dec := json.NewDecoder(strings.NewReader(stdout))
	if err := dec.Decode(&info); err != nil {
		res.Reason = fmt.Sprintf("build-info JSON malformed: %v", err)
		return res
	}
	if info == nil {
		res.Reason = "build-info JSON is not an object"
		return res
	}
	// A non-string commit (never produced by --build-info-json) is
	// stringified for comparison, mirroring the Python str() coercion.
	commitValue, ok := info["commit"]
	if !ok || commitValue == nil {
		res.Observed = unknown
		res.Reason = "commit field missing or empty in build-info JSON"
		return res
	}
	commit := ""
	switch v := commitValue.(type) {
	case string:
		commit = v
	default:
		commit = fmt.Sprintf("%v", v)
	}
	if strings.TrimSpace(commit) == "" {
		res.Observed = unknown
		res.Reason = "commit field missing or empty in build-info JSON"
		return res
	}
	if commit == unknown {
		res.Observed = unknown
		res.Reason = "embedded commit is the unknown default (metadata not injected)"
		return res
	}
	res.Observed = commit
	expected := strings.TrimSpace(expectedCommit)
	if expected == "" {
		res.Reason = "expected commit is blank; identity cannot be verified"
		return res
	}
	if commit == expected {
		res.Verified = true
		return res
	}
	res.Reason = "observed commit does not match the expected commit"
	return res
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: observe_commit <expected-commit> <process-exit-code> < build-info.json")
		os.Exit(2)
	}
	expected := os.Args[1]
	var exitCode int
	if _, err := fmt.Sscanf(os.Args[2], "%d", &exitCode); err != nil {
		fmt.Fprintf(os.Stderr, "invalid exit code argument: %q\n", os.Args[2])
		os.Exit(2)
	}
	stdout, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot read stdin: %v\n", err)
		os.Exit(2)
	}
	res := observe(expected, exitCode, string(stdout))
	obs, _ := json.Marshal(res.Observed)
	reason, _ := json.Marshal(res.Reason)
	// Emit with the Python json.dumps default spacing (", " and ": ")
	// so the output line is byte-identical to the former tool's contract.
	fmt.Printf("{\"observed\": %s, \"verified\": %t, \"reason\": %s}\n", obs, res.Verified, reason)
}
