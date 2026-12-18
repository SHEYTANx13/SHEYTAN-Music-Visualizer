// Command emergencyemit — the pure-Go engine of scripts/ci/emergency-report.sh
// (run-50138503001 pure-Go CI migration completion; replaces the three
// inline python3 blocks).
//
// The emergency fallback report is used when the primary collector
// (cmd/ci-log-collector) could not produce the consolidated report. It
// writes ONLY `WARNING|`/`ERROR|` schema records (strict ASCII/LF,
// stable field order, command=emergency-fallback) so the consolidated
// artifact contract holds even on the fallback path.
//
// Subcommands:
//
//	emergencyemit validate <manifest>
//	    exit 0 when the file parses as JSON with a jobs ARRAY,
//	    exit 2 otherwise (manifest missing/empty/malformed/no-jobs-list).
//	emergencyemit manifest-rows <manifest>
//	    print one tab-separated M-row per declared non-success job:
//	    M\t<name>\t<result>\tworkflow conclusion: <result> (declared job
//	    result at collection time; the full step evidence is in that
//	    job's own log)
//	emergencyemit emit --manifest M --rows R --state S --jobs-ok yes|no
//	                 --parts-root P --reason TEXT
//	    write the deterministic fallback report to stdout.
//
// Standard library only. The caller (emergency-report.sh) degrades
// gracefully when this binary cannot be built (loud single-record
// report) so the emergency path never silently disappears.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// job mirrors the manifest's jobs[] entries the emitter consumes.
type job struct {
	Name   string `json:"name"`
	Result string `json:"result"`
}

type manifestDoc struct {
	Jobs []json.RawMessage `json:"jobs"`
}

// parseManifestJobs decodes the jobs array leniently: entries keep
// their raw bytes; name/result decode per-entry with defaults ("",
// "unknown") exactly like the python dict.get contract.
func parseManifestJobs(data []byte) ([]job, bool, error) {
	var doc manifestDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, false, err
	}
	jobs := make([]job, 0, len(doc.Jobs))
	for _, raw := range doc.Jobs {
		var j job
		if err := json.Unmarshal(raw, &j); err != nil {
			jobs = append(jobs, job{Name: "", Result: "unknown"})
			continue
		}
		jobs = append(jobs, j)
	}
	return jobs, true, nil
}

func cmdValidate(path string, stderr io.Writer) int {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(stderr, "emergencyemit validate: %v\n", err)
		return 2
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		fmt.Fprintln(stderr, "emergencyemit validate: manifest is empty")
		return 2
	}
	_, ok, err := parseManifestJobs(data)
	if err != nil || !ok {
		fmt.Fprintf(stderr, "emergencyemit validate: manifest has no jobs array: %v\n", err)
		return 2
	}
	return 0
}

func cmdManifestRows(path string, stdout, stderr io.Writer) int {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(stderr, "emergencyemit manifest-rows: %v\n", err)
		return 2
	}
	jobs, ok, err := parseManifestJobs(data)
	if err != nil || !ok {
		fmt.Fprintf(stderr, "emergencyemit manifest-rows: manifest has no jobs array: %v\n", err)
		return 2
	}
	for _, j := range jobs {
		name := j.Name
		result := j.Result
		if result == "" {
			result = "unknown"
		}
		if name == "" || result == "success" {
			continue
		}
		fmt.Fprintf(stdout, "M\t%s\t%s\tworkflow conclusion: %s (declared job result at collection time; the full step evidence is in that job's own log)\n",
			name, result, result)
	}
	return 0
}

// asciiClean normalizes a message to the strict record charset (same
// family as the Go collector): tabs/CR/LF become spaces, non-ASCII and
// C0 controls degrade to '?' per RUNE, runs of '='/'-' clamp to two,
// and the result is capped at cap runes.
func asciiClean(s string, cap int) string {
	var b strings.Builder
	run := 0
	prev := rune(-1)
	for _, r := range s {
		if r == '\t' || r == '\r' || r == '\n' {
			r = ' '
		}
		if r < 0x20 || r > 0x7E {
			r = '?'
		}
		if r == prev && (r == '=' || r == '-') {
			run++
			if run >= 3 {
				continue
			}
		} else {
			run = 1
			prev = r
		}
		b.WriteRune(r)
	}
	out := b.String()
	if len(out) > cap {
		out = out[:cap]
	}
	return out
}

func rec(sev, plat, job, step, gate, hint, msg string) string {
	fields := []string{
		sev,
		"platform=" + plat,
		"job=" + job,
		"step=" + step,
		"gate=" + gate,
		"command=emergency-fallback",
		"tool=emergency-fallback",
		"source=NOT_PROVIDED_BY_TOOL",
	}
	if hint != "" {
		fields = append(fields, "hint="+hint)
	}
	fields = append(fields, "message="+msg)
	return strings.Join(fields, "|")
}

// platformFor maps a job name to its diagnostic platform label (same
// keyword order as the python emitter).
func platformFor(job string) string {
	low := strings.ToLower(job)
	for _, pair := range []struct{ key, val string }{
		{"windows", "windows-x64"},
		{"macos", "macos-arm64"},
		{"darwin", "macos-arm64"},
		{"android", "android-arm64"},
		{"codeql", "codeql"},
		{"analyze", "codeql"},
		{"linux", "linux-x64"},
		{"preflight", "preflight"},
		{"collect", "diagnostics"},
	} {
		if strings.Contains(low, pair.key) {
			return pair.val
		}
	}
	return "unknown"
}

func cmdEmit(argv []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("emit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	manifestPath := fs.String("manifest", "", "run manifest JSON path")
	rowsPath := fs.String("rows", "", "tab-separated conclusion rows path")
	state := fs.String("state", "", "manifest state label (PRESENT/MISSING/EMPTY...)")
	jobsOK := fs.String("jobs-ok", "", "yes when the manifest parsed with a jobs array")
	partsRoot := fs.String("parts-root", "", "downloaded log-part root")
	reason := fs.String("reason", "", "collector failure reason (already redacted)")
	if err := fs.Parse(argv); err != nil {
		return 2
	}

	lines := []string{rec(
		"ERROR", "diagnostics", "collect-logs", "report", "diagnostics",
		"collector-did-not-produce-report-inspect-collector-run-log",
		"emergency fallback report in use: the primary collector could not produce the report (reason: "+*reason+"); consolidated coverage is UNVERIFIED and the collecting job fails closed")}

	// PRIMARY source: manifest-declared non-success jobs.
	declared := map[string]string{}
	if *jobsOK == "yes" {
		if data, err := os.ReadFile(*manifestPath); err == nil {
			if jobs, ok, perr := parseManifestJobs(data); perr == nil && ok {
				for _, j := range jobs {
					declared[j.Name] = j.Result
				}
			}
		}
	}

	seenJobs := map[string]bool{}
	rowsData, err := os.ReadFile(*rowsPath)
	if err != nil {
		fmt.Fprintf(stderr, "emergencyemit emit: rows: %v\n", err)
		return 2
	}
	for _, line := range strings.Split(string(rowsData), "\n") {
		line = strings.TrimRight(line, "\n")
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 4 {
			continue
		}
		src, job, result, msg := parts[0], parts[1], parts[2], parts[3]
		if seenJobs[job] {
			continue
		}
		if src == "A" && *jobsOK == "yes" {
			if _, ok := declared[job]; ok {
				// The manifest is authoritative when readable: every
				// declared job is already covered by its own M-row; the
				// secondary argument row for the same job is suppressed.
				continue
			}
		}
		if src == "M" && result == "success" {
			continue // defensive; the builder never emits success rows
		}
		seenJobs[job] = true
		lines = append(lines, rec("ERROR", platformFor(job), job, "job", "diagnostics",
			"required-job-did-not-succeed", asciiClean(msg, 2048)))
	}

	// Manifest-state diagnosis (run-42376176493 signature classes).
	switch {
	case *state == "EMPTY (0 bytes)":
		lines = append(lines, rec(
			"ERROR", "diagnostics", "collect-logs", "log-source", "diagnostics",
			"manifest-empty-writer-failed-after-file-creation",
			"run manifest EMPTY (0 bytes): the manifest writer failed after file creation and before writing content (run 42376176493 signature class); emergency coverage cannot be reconciled against declared jobs"))
	case *state == "MISSING":
		lines = append(lines, rec(
			"ERROR", "diagnostics", "collect-logs", "log-source", "diagnostics",
			"manifest-missing-step-did-not-create-it",
			"run manifest MISSING: the manifest step did not create it (run 42376176493 signature class); emergency coverage cannot be reconciled against declared jobs"))
	case *jobsOK != "yes":
		lines = append(lines, rec(
			"WARNING", "diagnostics", "collect-logs", "log-source", "diagnostics",
			"manifest-unparseable-conclusions-from-arguments-only",
			"run manifest PRESENT but not parseable as JSON with a jobs array; job conclusions were taken from explicitly passed --result arguments only"))
	}

	if fi, statErr := os.Stat(*partsRoot); statErr != nil || !fi.IsDir() {
		lines = append(lines, rec(
			"ERROR", "diagnostics", "collect-logs", "log-source", "diagnostics",
			"parts-root-missing-no-parts-consolidated",
			"parts root missing ("+*partsRoot+"): no per-job log parts were consolidated"))
	}

	fmt.Fprintln(stdout, strings.Join(lines, "\n"))
	return 0
}

func run(argv []string, stdout, stderr io.Writer) int {
	if len(argv) == 0 {
		fmt.Fprintln(stderr, "usage: emergencyemit validate|manifest-rows|emit ...")
		return 2
	}
	switch argv[0] {
	case "validate":
		if len(argv) != 2 {
			fmt.Fprintln(stderr, "usage: emergencyemit validate <manifest>")
			return 2
		}
		return cmdValidate(argv[1], stderr)
	case "manifest-rows":
		if len(argv) != 2 {
			fmt.Fprintln(stderr, "usage: emergencyemit manifest-rows <manifest>")
			return 2
		}
		return cmdManifestRows(argv[1], stdout, stderr)
	case "emit":
		return cmdEmit(argv[1:], stdout, stderr)
	default:
		fmt.Fprintln(stderr, "usage: emergencyemit validate|manifest-rows|emit ...")
		return 2
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
