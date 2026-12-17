// Command write-manifest is the deterministic, atomic, self-validating
// run-manifest writer (pure-Go port of the former
// scripts/ci/write-manifest.py, removed in the run-48156893106 pure-Go
// CI migration).
//
// Run 42376176493 root cause this tool repairs: the manifest steps built
// JSON exclusively with `jq -n`. When jq was unavailable on the runner
// image, the `> ci-parts/manifest.json` shell redirect still created the
// file, jq failed, and the step left a ZERO-BYTE manifest behind. The
// collector's `[ -s ci-parts/manifest.json ]` guard correctly refused to
// run (exit 2 = hard error class "invalid/missing manifest").
//
// Contract (run-42376176493 repair phase 5; conclusion vocabulary
// extended for run 45678113841):
//   - All context arrives via environment variables — never via shell
//     string interpolation into JSON.
//   - GitHub can emit job conclusions outside the historical four-value
//     whitelist (run 45678113841: build-macos concluded "abandoned").
//     Unrecognized conclusions are recorded as result="failure" with
//     result_raw/result_note kept verbatim — never fail-closed. Empty
//     conclusions and malformed SHAs/ids remain fail-closed.
//   - JSON is produced with the Go standard library encoding/json only.
//   - The manifest is written to a temporary file in the SAME directory,
//     fsynced, re-read, parsed, schema-checked (required keys/types,
//     result vocabulary, numeric attempt, SHA shape) and only then
//     atomically renamed to the final path. A failure never leaves a
//     plausible-looking empty or partial manifest at the final path.
//   - A diagnostics block (cwd, absolute output path, byte length,
//     writer identity, validation result, allowlisted summary) is
//     printed to stdout and written next to the manifest — tokens and
//     secrets are never read.
//   - Exit codes: 0 manifest written and validated; 2 fail-closed
//     (missing/invalid environment input or validation failure), with a
//     specific stderr message. The calling step must fail.
//
// Usage:
//
//	write-manifest --profile caller|codeql \
//	    --out ci-parts/manifest.json [--diagnostics ci-parts/manifest-diagnostics.txt]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// The complete GitHub Actions job-conclusion vocabulary (run 45678113841
// repair; "abandoned" was observed hosted).
var validResults = map[string]bool{
	"success": true, "failure": true, "cancelled": true, "skipped": true,
	"neutral": true, "timed_out": true, "action_required": true,
	"startup_failure": true, "abandoned": true,
}
var validOutcomes = map[string]bool{
	"success": true, "failure": true, "cancelled": true, "skipped": true,
}

var shaRe = regexp.MustCompile(`^[0-9a-f]{40}$|^[0-9a-f]{64}$`)

// REQUIRED_* tuples list EXACTLY the env names the "Write run manifest"
// step of build.yml / codeql.yml passes. The env-parity contract is
// enforced structurally by scripts/ci/tests/test-ci-plumbing.sh (both
// directions), so a future job addition/removal can never desync again.
var requiredCallerResults = []string{
	"RESULT_WINDOWS", "RESULT_LINUX", "RESULT_MACOS", "RESULT_ANDROID",
}
var requiredCallerDownloads = []string{
	"DOWNLOAD_WINDOWS", "DOWNLOAD_LINUX", "DOWNLOAD_MACOS", "DOWNLOAD_ANDROID",
}

type manifestError struct{ msg string }

func (e *manifestError) Error() string { return e.msg }

func fail(format string, args ...any) *manifestError {
	return &manifestError{msg: fmt.Sprintf(format, args...)}
}

func env(name string, required bool) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		if required {
			return "", fail("required environment variable %s is empty or unset; "+
				"the manifest step must pass every context value via env", name)
		}
		return "", nil
	}
	return value, nil
}

// checkedResult returns (result, resultRaw, resultNote). Known
// conclusions are recorded verbatim; an unrecognized value is NEVER
// fail-closed (run 45678113841 class) — it becomes "failure" with the
// raw value and a note kept verbatim. An EMPTY value is still
// fail-closed (env() raises).
func checkedResult(name string) (string, string, string, error) {
	value, err := env(name, true)
	if err != nil {
		return "", "", "", err
	}
	if validResults[value] {
		return value, "", "", nil
	}
	return "failure", value,
		"unrecognized workflow conclusion recorded verbatim and classified " +
			"as failure (run 45678113841 conclusion-vocabulary contract)", nil
}

func checkedOutcome(name string) (string, error) {
	value, err := env(name, true)
	if err != nil {
		return "", err
	}
	if !validOutcomes[value] {
		return "", fail("%s=%q is not a step outcome (want one of %s)",
			name, value, "success, failure, cancelled, skipped")
	}
	return value, nil
}

func baseFields(workflow string) (map[string]string, error) {
	fields := map[string]string{}
	for _, name := range []string{"RUN_ATTEMPT", "COMMIT_SHA", "RUN_ID", "REPO", "REF", "EVENT", "RUNNER_OS_LABEL"} {
		v, err := env(name, true)
		if err != nil {
			return nil, err
		}
		fields[name] = v
	}
	started, err := env("STARTED_AT", false)
	if err != nil {
		return nil, err
	}
	fields["STARTED_AT"] = started
	if !isDigits(fields["RUN_ATTEMPT"]) {
		return nil, fail("RUN_ATTEMPT=%q is not numeric", fields["RUN_ATTEMPT"])
	}
	sha := strings.ToLower(fields["COMMIT_SHA"])
	if !shaRe.MatchString(sha) {
		return nil, fail("COMMIT_SHA=%q is not a 40/64-char lowercase hex commit SHA", sha)
	}
	if !isDigits(fields["RUN_ID"]) {
		return nil, fail("RUN_ID=%q is not numeric", fields["RUN_ID"])
	}
	fields["COMMIT_SHA"] = sha
	_ = workflow
	return fields, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// jobRow is one manifest job entry. resultRaw/resultNote are emitted
// ONLY for unrecognized conclusions (omitempty), so the manifest stays
// clean for the known vocabulary.
type jobRow struct {
	Name        string `json:"name"`
	Kind        string `json:"kind,omitempty"`
	Result      string `json:"result"`
	ResultBasis string `json:"result_basis,omitempty"`
	Artifact    string `json:"artifact"`
	ResultRaw   string `json:"result_raw,omitempty"`
	ResultNote  string `json:"result_note,omitempty"`
	Required    bool   `json:"required"`
}

type downloadRow struct {
	Artifact string `json:"artifact"`
	Outcome  string `json:"outcome"`
}

type manifestDoc struct {
	Product      string        `json:"product"`
	Repository   string        `json:"repository"`
	Workflow     string        `json:"workflow"`
	RunID        string        `json:"run_id"`
	Attempt      string        `json:"attempt"`
	CommitSHA    string        `json:"commit_sha"`
	Ref          string        `json:"ref"`
	Event        string        `json:"event"`
	RunnerOS     string        `json:"runner_os"`
	StartTimeUTC string        `json:"start_time_utc"`
	Codeql       codeqlBlock   `json:"codeql"`
	Downloads    []downloadRow `json:"downloads,omitempty"`
	Jobs         []jobRow      `json:"jobs"`
}

type codeqlBlock struct {
	Workflow string `json:"workflow"`
	Job      string `json:"job"`
	Result   string `json:"result"`
	Note     string `json:"note,omitempty"`
}

func buildCallerManifest() (*manifestDoc, error) {
	base, err := baseFields("build.yml")
	if err != nil {
		return nil, err
	}
	results := map[string]string{}
	raws := map[string]string{}
	notes := map[string]string{}
	for _, name := range requiredCallerResults {
		r, raw, note, err := checkedResult(name)
		if err != nil {
			return nil, err
		}
		results[name], raws[name], notes[name] = r, raw, note
	}
	downloads := map[string]string{}
	for _, name := range requiredCallerDownloads {
		o, err := checkedOutcome(name)
		if err != nil {
			return nil, err
		}
		downloads[name] = o
	}
	art := func(platform string) string {
		return fmt.Sprintf("%s-logs-part-attempt%s", platform, base["RUN_ATTEMPT"])
	}
	doc := &manifestDoc{
		Product:      "SHEYTAN Music Visualizer",
		Repository:   base["REPO"],
		Workflow:     "build.yml",
		RunID:        base["RUN_ID"],
		Attempt:      base["RUN_ATTEMPT"],
		CommitSHA:    base["COMMIT_SHA"],
		Ref:          base["REF"],
		Event:        base["EVENT"],
		RunnerOS:     base["RUNNER_OS_LABEL"],
		StartTimeUTC: base["STARTED_AT"],
		Codeql: codeqlBlock{
			Workflow: "codeql.yml",
			Job:      "independent-workflow",
			Result:   "NOT_APPLICABLE",
			Note: "CodeQL is no longer invoked by build.yml; it is " +
				"a standalone workflow (push/pull_request/schedule/dispatch) " +
				"whose results are consolidated in that workflow's own " +
				"log.txt and never gate this build.",
		},
		Downloads: []downloadRow{
			{Artifact: art("windows"), Outcome: downloads["DOWNLOAD_WINDOWS"]},
			{Artifact: art("linux"), Outcome: downloads["DOWNLOAD_LINUX"]},
			{Artifact: art("macos"), Outcome: downloads["DOWNLOAD_MACOS"]},
			{Artifact: art("android"), Outcome: downloads["DOWNLOAD_ANDROID"]},
		},
		Jobs: []jobRow{
			{
				Name: "build-windows", Kind: "workflow-job",
				Result:      results["RESULT_WINDOWS"],
				ResultBasis: "needs.build-windows.result (workflow conclusion)",
				Artifact:    art("windows"), Required: true,
				ResultRaw: raws["RESULT_WINDOWS"], ResultNote: notes["RESULT_WINDOWS"],
			},
			{
				Name: "build-linux", Kind: "workflow-job",
				Result:      results["RESULT_LINUX"],
				ResultBasis: "needs.build-linux.result (workflow conclusion)",
				Artifact:    art("linux"), Required: true,
				ResultRaw: raws["RESULT_LINUX"], ResultNote: notes["RESULT_LINUX"],
			},
			{
				Name: "build-macos", Kind: "workflow-job",
				Result:      results["RESULT_MACOS"],
				ResultBasis: "needs.build-macos.result (workflow conclusion)",
				Artifact:    art("macos"),
				ResultRaw:   raws["RESULT_MACOS"], ResultNote: notes["RESULT_MACOS"],
				// Required: macOS is a desktop parity target; its gate
				// contract is a documented reduced subset of the Linux
				// contract; not-yet-ported parity gates are recorded
				// BLOCKED inside the job, never passed.
				Required: true,
			},
			{
				Name: "build-android", Kind: "workflow-job",
				Result:      results["RESULT_ANDROID"],
				ResultBasis: "needs.build-android.result (workflow conclusion)",
				Artifact:    art("android"),
				ResultRaw:   raws["RESULT_ANDROID"], ResultNote: notes["RESULT_ANDROID"],
				// REQUIRED product target: a real arm64 APK is built,
				// validated and published through the workflow-wide
				// publisher. Emulator runtime evidence remains honestly
				// UNAVAILABLE on hosted runners (no nested
				// virtualization) and is never claimed.
				Required: true,
			},
		},
	}
	return doc, nil
}

func buildCodeqlManifest() (*manifestDoc, error) {
	base, err := baseFields("codeql.yml")
	if err != nil {
		return nil, err
	}
	// RUN 46121470699 repair: only the conclusion (index [0] of the
	// former Python tuple) lands in each job row's "result" field.
	resultGo, _, _, err := checkedResult("RESULT_ANALYZE_GO")
	if err != nil {
		return nil, err
	}
	resultActions, _, _, err := checkedResult("RESULT_ANALYZE_ACTIONS")
	if err != nil {
		return nil, err
	}
	resultCodeql := "failure"
	if resultGo == "success" && resultActions == "success" {
		resultCodeql = "success"
	}
	att := base["RUN_ATTEMPT"]
	return &manifestDoc{
		Product:      "SHEYTAN Music Visualizer",
		Repository:   base["REPO"],
		Workflow:     "codeql.yml",
		RunID:        base["RUN_ID"],
		Attempt:      att,
		CommitSHA:    base["COMMIT_SHA"],
		Ref:          base["REF"],
		Event:        base["EVENT"],
		RunnerOS:     base["RUNNER_OS_LABEL"],
		StartTimeUTC: base["STARTED_AT"],
		Codeql: codeqlBlock{
			Workflow: "codeql.yml",
			Job:      "aggregate",
			Result:   resultCodeql,
		},
		Jobs: []jobRow{
			{
				Name: "analyze (go)", Result: resultGo,
				Artifact: fmt.Sprintf("codeql-logs-part-go-attempt%s", att), Required: true,
			},
			{
				Name: "analyze (actions)", Result: resultActions,
				Artifact: fmt.Sprintf("codeql-logs-part-actions-attempt%s", att), Required: true,
			},
		},
	}, nil
}

func validateDocument(raw []byte, profile string) error {
	var doc struct {
		Product    string `json:"product"`
		Repository string `json:"repository"`
		Workflow   string `json:"workflow"`
		RunID      string `json:"run_id"`
		Attempt    string `json:"attempt"`
		CommitSHA  string `json:"commit_sha"`
		Ref        string `json:"ref"`
		Event      string `json:"event"`
		Downloads  []struct {
			Artifact string `json:"artifact"`
			Outcome  string `json:"outcome"`
		} `json:"downloads"`
		Jobs []struct {
			Name   string `json:"name"`
			Kind   string `json:"kind"`
			Result string `json:"result"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fail("serialized manifest does not parse: %v", err)
	}
	for key, val := range map[string]string{
		"product": doc.Product, "repository": doc.Repository,
		"workflow": doc.Workflow, "run_id": doc.RunID, "attempt": doc.Attempt,
		"commit_sha": doc.CommitSHA, "ref": doc.Ref, "event": doc.Event,
	} {
		if val == "" && key != "start_time_utc" {
			return fail("serialized manifest is missing required key %q", key)
		}
	}
	if len(doc.Jobs) == 0 {
		return fail("serialized manifest 'jobs' must be a non-empty array")
	}
	for _, job := range doc.Jobs {
		if job.Name == "" {
			return fail("serialized manifest has a job row without a name")
		}
		if !validResults[job.Result] {
			return fail("job %q has invalid result %q", job.Name, job.Result)
		}
		if profile == "caller" && job.Kind == "" {
			return fail("job %q is missing its 'kind' label", job.Name)
		}
	}
	for _, dl := range doc.Downloads {
		if !validOutcomes[dl.Outcome] {
			return fail("download row has invalid outcome: %+v", dl)
		}
	}
	return nil
}

func main() {
	profile := flag.String("profile", "", "caller|codeql (required)")
	out := flag.String("out", "", "final manifest path (written atomically) (required)")
	diagnostics := flag.String("diagnostics", "", "diagnostics text path (default: <out dir>/manifest-diagnostics.txt)")
	flag.Parse()
	if *profile == "" || *out == "" || (*profile != "caller" && *profile != "codeql") {
		fmt.Fprintln(os.Stderr, "usage: write-manifest --profile caller|codeql --out ci-parts/manifest.json [--diagnostics PATH]")
		os.Exit(2)
	}

	outPath, err := filepath.Abs(*out)
	if err != nil {
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: cannot resolve output path: %v\n", err)
		os.Exit(2)
	}
	outDir := filepath.Dir(outPath)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: cannot create output directory: %v\n", err)
		os.Exit(2)
	}

	var doc *manifestDoc
	if *profile == "caller" {
		doc, err = buildCallerManifest()
	} else {
		doc, err = buildCodeqlManifest()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: %v\n", err)
		os.Exit(2)
	}

	payload, merr := json.MarshalIndent(doc, "", "  ")
	if merr != nil {
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: cannot serialize manifest: %v\n", merr)
		os.Exit(2)
	}
	payload = append(payload, '\n')

	// Atomic write: temp file in the SAME directory, fsync, validate the
	// reparsed bytes, then rename. A crash or validation failure can
	// never leave an empty/partial file at the final path.
	tmp, err := os.CreateTemp(outDir, ".manifest-*.tmp")
	if err != nil {
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: cannot create temp file: %v\n", err)
		os.Exit(2)
	}
	tmpPath := tmp.Name()
	cleanup := func() { os.Remove(tmpPath) }
	if _, err := tmp.Write(payload); err != nil {
		tmp.Close()
		cleanup()
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: cannot write temp manifest: %v\n", err)
		os.Exit(2)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		cleanup()
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: cannot fsync temp manifest: %v\n", err)
		os.Exit(2)
	}
	tmp.Close()
	reparsed, err := os.ReadFile(tmpPath)
	if err == nil {
		err = validateDocument(reparsed, *profile)
		if err != nil {
			var me *manifestError
			if ok := errorsAs(err, &me); ok {
				fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: %v\n", err)
			} else {
				fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: serialized manifest failed schema validation\n")
			}
			cleanup()
			os.Exit(2)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: reparse failed: %v\n", err)
		cleanup()
		os.Exit(2)
	}
	os.Remove(outPath) // remove a stale/empty artifact before the rename
	if err := os.Rename(tmpPath, outPath); err != nil {
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: atomic rename failed: %v\n", err)
		cleanup()
		os.Exit(2)
	}

	st, err := os.Stat(outPath)
	if err != nil || st.Size() <= 0 {
		// Unreachable in practice (rename of an fsynced temp file), but
		// the byte-size invariant is part of the contract.
		fmt.Fprintln(os.Stderr, "write-manifest: FAIL-CLOSED: final manifest byte size is zero")
		os.Exit(2)
	}
	size := st.Size()

	summary := map[string]any{
		"workflow": doc.Workflow, "run_id": doc.RunID, "attempt": doc.Attempt,
		"commit_sha": doc.CommitSHA, "ref": doc.Ref, "event": doc.Event,
	}
	jobs := make([]map[string]string, 0, len(doc.Jobs))
	for _, j := range doc.Jobs {
		jobs = append(jobs, map[string]string{"name": j.Name, "result": j.Result})
	}
	summary["jobs"] = jobs
	dls := make([]map[string]string, 0, len(doc.Downloads))
	for _, d := range doc.Downloads {
		dls = append(dls, map[string]string{"artifact": d.Artifact, "outcome": d.Outcome})
	}
	summary["downloads"] = dls
	summaryBytes, _ := json.Marshal(summary)

	diag := strings.Join([]string{
		"=== run-manifest writer diagnostics (allowlisted fields only; no env dump) ===",
		fmt.Sprintf("go: %s (stdlib json)", runtime.Version()),
		fmt.Sprintf("profile: %s", *profile),
		fmt.Sprintf("cwd: %s", func() string { wd, _ := os.Getwd(); return wd }()),
		fmt.Sprintf("manifest_path_absolute: %s", outPath),
		fmt.Sprintf("manifest_bytes: %d", size),
		"validation: OK (reparsed bytes, schema checked)",
		"atomic_write: OK (temp file in same directory, fsync, rename)",
		"summary: " + string(summaryBytes),
	}, "\n") + "\n"

	diagPath := *diagnostics
	if diagPath == "" {
		diagPath = filepath.Join(outDir, "manifest-diagnostics.txt")
	}
	if err := os.WriteFile(diagPath, []byte(diag), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write-manifest: FAIL-CLOSED: cannot write diagnostics: %v\n", err)
		os.Exit(2)
	}
	fmt.Print(diag)
	fmt.Printf("write-manifest: manifest written and validated: %s (%d bytes)\n", outPath, size)
}

// errorsAs is a tiny local errors.As to avoid importing the errors
// package in several call sites above.
func errorsAs(err error, target **manifestError) bool {
	for err != nil {
		if me, ok := err.(*manifestError); ok {
			*target = me
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}
