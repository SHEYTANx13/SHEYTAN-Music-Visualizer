// Command wfassert — structured static assertions over the canonical
// GitHub workflows (run-50138503001 pure-Go CI migration; replaces the
// remaining inline python3 parsers in the CI fixtures).
//
// Subcommands:
//
//	wfassert artifact-names <build.yml>
//	    Map every lane job's candidate upload to its EFFECTIVE artifact
//	    name (basename of the uploaded file) and verify the publisher
//	    downloads by exactly those names (run-46792408706 "Artifact not
//	    found" regression). Exit 0 clean, 1 with FAIL lines.
//
//	wfassert manifest-env-parity <build.yml> <write-manifest/main.go>
//	    The build.yml manifest step's env block and the Go writer's
//	    required RESULT_*/DOWNLOAD_* slices must list EXACTLY the same
//	    names in both directions (fixture H33). Exit 0 clean, 1 with
//	    FAIL lines.
//
//	wfassert dag-structure <build.yml> <codeql.yml>
//	    The B7-B13 workflow DAG/static-structure fixture set (run
//	    50205916930 pure-Go conversion of the former python heredoc
//	    in scripts/ci/tests/test-ci-plumbing.sh, same assertions in
//	    the same order, same OK/BAD output contract): needs-list
//	    shape, collector fan-in, independent CodeQL legs,
//	    bootstrap/identity/least-privilege/label/conclusion-
//	    classification/trigger assertions. Reads the repo-relative
//	    source files (bootstrap-logs.sh, Bootstrap-Logs.ps1,
//	    emergency-report.sh, write-manifest/main.go,
//	    internal/cilog/collect.go, internal/cilog/gate.go) from the
//	    CURRENT WORKING DIRECTORY (the fixture runs at the repo
//	    root). Prints one "OK  <name>" or "BAD <name>  <detail>"
//	    line per assertion plus the final
//	    "DAG-CHECKS-FAILED=<n>" line; exits 0.
//
// Standard library only.
package main

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
)

var jobKeyRe = regexp.MustCompile(`^  ([A-Za-z0-9_-]+):\s*$`)

// jobSlice returns the lines of one top-level job mapping.
func jobSlice(lines []string, jobID string) []string {
	start := -1
	for i, l := range lines {
		if jobKeyRe.MatchString(l) && strings.TrimSpace(strings.TrimSuffix(l, ":")) == jobID {
			start = i
			break
		}
	}
	if start < 0 {
		return nil
	}
	end := len(lines)
	for j := start + 1; j < len(lines); j++ {
		if jobKeyRe.MatchString(lines[j]) {
			end = j
			break
		}
	}
	return lines[start:end]
}

var stepBoundaryRe = regexp.MustCompile(`^\s+- (name|uses):`)

// blocksAfter extracts, from a job body, the block of lines following
// each line containing the given marker up to the next step boundary.
func blocksAfter(body []string, marker string) [][]string {
	var out [][]string
	for i := 0; i < len(body); i++ {
		if !strings.Contains(body[i], marker) {
			continue
		}
		var block []string
		j := i + 1
		for ; j < len(body); j++ {
			if stepBoundaryRe.MatchString(body[j]) {
				break
			}
			block = append(block, body[j])
		}
		out = append(out, block)
		i = j - 1
	}
	return out
}

var (
	nameRe    = regexp.MustCompile(`^\s+name:\s*(.+?)\s*$`)
	pathRe    = regexp.MustCompile(`^\s+path:\s*(.+?)\s*$`)
	archiveRe = regexp.MustCompile(`^\s+archive:\s*(\S+)\s*$`)
)

type upload struct{ name, path, archive string }

func uploadsIn(body []string) []upload {
	var out []upload
	for _, block := range blocksAfter(body, "uses: actions/upload-artifact@") {
		var u upload
		for _, l := range block {
			if m := nameRe.FindStringSubmatch(l); m != nil && u.name == "" {
				u.name = m[1]
			}
			if m := pathRe.FindStringSubmatch(l); m != nil && u.path == "" {
				u.path = m[1]
			}
			if m := archiveRe.FindStringSubmatch(l); m != nil && u.archive == "" {
				u.archive = m[1]
			}
		}
		out = append(out, u)
	}
	return out
}

func downloadsIn(body []string) []string {
	var out []string
	for _, block := range blocksAfter(body, "uses: actions/download-artifact@") {
		for _, l := range block {
			if m := nameRe.FindStringSubmatch(l); m != nil {
				out = append(out, m[1])
				break
			}
		}
	}
	return out
}

func cmdArtifactNames(path string, stdout io.Writer) int {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(stdout, "FAIL: cannot read workflow: %v\n", err)
		return 1
	}
	lines := strings.Split(string(data), "\n")
	fail := 0

	lanes := []string{"build-windows", "build-linux", "build-macos", "build-android"}
	effective := map[string]string{}
	uploadPathByBase := map[string]string{}
	for _, lane := range lanes {
		body := jobSlice(lines, lane)
		if body == nil {
			fmt.Fprintf(stdout, "FAIL: lane job not found: %s\n", lane)
			fail = 1
			continue
		}
		found := false
		for _, u := range uploadsIn(body) {
			if u.name != "" && strings.Contains(u.name, "candidate-attempt") {
				found = true
				if u.archive != "false" {
					fmt.Fprintf(stdout, "FAIL: %s candidate upload is not direct-delivery (archive: %s); the basename contract below would not hold\n", lane, u.archive)
					fail = 1
					continue
				}
				if u.path == "" || !strings.Contains(u.path, "/") {
					fmt.Fprintf(stdout, "FAIL: %s candidate upload has no single file path (%q)\n", lane, u.path)
					fail = 1
					continue
				}
				base := strings.TrimSpace(u.path)
				if i := strings.LastIndexByte(base, '/'); i >= 0 {
					base = base[i+1:]
				}
				effective[u.name] = base
				uploadPathByBase[base] = lane
			}
		}
		if !found {
			fmt.Fprintf(stdout, "FAIL: no candidate upload found in lane %s\n", lane)
			fail = 1
		}
	}
	if len(effective) != 4 {
		fmt.Fprintf(stdout, "FAIL: expected exactly 4 lane candidate uploads, saw %d\n", len(effective))
		fail = 1
	}

	pub := jobSlice(lines, "publish-products")
	if pub == nil {
		fmt.Fprintln(stdout, "FAIL: publish-products job not found")
		return 1
	}
	var dl []string
	for _, n := range downloadsIn(pub) {
		if n != "" {
			dl = append(dl, n)
		}
	}
	if len(dl) != 4 {
		fmt.Fprintf(stdout, "FAIL: expected exactly 4 publish download steps, saw %d\n", len(dl))
		fail = 1
	}
	vals := make([]string, 0, len(effective))
	for _, v := range effective {
		vals = append(vals, v)
	}
	sort.Strings(vals)
	for _, n := range dl {
		if lane, ok := uploadPathByBase[n]; !ok {
			fmt.Fprintf(stdout, "FAIL: publish downloads artifact %q which is NOT an effective candidate artifact name (effective: %s) — the run-46792408706 'Artifact not found' defect shape\n", n, strings.Join(vals, ", "))
			fail = 1
		} else {
			fmt.Fprintf(stdout, "ok: publish download %q matches the effective artifact name of the %s candidate\n", n, lane)
		}
	}

	pubText := strings.Join(pub, "\n")
	bootPos := strings.Index(pubText, "bootstrap-logs.sh")
	teePos := strings.Index(pubText, "tee ci-logs/")
	if bootPos < 0 || (teePos >= 0 && teePos < bootPos) {
		fmt.Fprintln(stdout, "FAIL: publish-products must run bootstrap-logs.sh before the first tee into ci-logs/")
		fail = 1
	} else {
		fmt.Fprintln(stdout, "ok: publish-products bootstraps ci-logs before any tee into it")
	}

	if fail != 0 {
		return 1
	}
	return 0
}

// manifestEnvNames mirrors the H33 python extraction exactly: the text
// after "Write run manifest", the block after its "env:" up to the
// "run:" line, and every RESULT_*/DOWNLOAD_* key there.
func manifestEnvNames(wf string) []string {
	afterName := strings.SplitN(wf, "Write run manifest", 2)
	if len(afterName) < 2 {
		return nil
	}
	parts := strings.SplitN(afterName[1], "env:", 2)
	if len(parts) < 2 {
		return nil
	}
	envBlock := strings.SplitN(parts[1], "\n        run:", 2)[0]
	resRe := regexp.MustCompile(`(?m)^\s+(RESULT_[A-Z0-9_]+):`)
	dlRe := regexp.MustCompile(`(?m)^\s+(DOWNLOAD_[A-Z0-9_]+):`)
	names := []string{}
	for _, m := range resRe.FindAllStringSubmatch(envBlock, -1) {
		names = append(names, m[1])
	}
	for _, m := range dlRe.FindAllStringSubmatch(envBlock, -1) {
		names = append(names, m[1])
	}
	sort.Strings(names)
	return names
}

// writerSliceNames mirrors the H33 python extraction: the
// requiredCallerResults and requiredCallerDownloads slice literals only.
func writerSliceNames(src string) []string {
	extract := func(sliceName string) []string {
		re := regexp.MustCompile(regexp.QuoteMeta(sliceName) + `\s*=\s*\[\]string\{([^}]*)\}`)
		m := re.FindStringSubmatch(src)
		if m == nil {
			return nil
		}
		names := regexp.MustCompile(`"([A-Z0-9_]+)"`).FindAllStringSubmatch(m[1], -1)
		out := make([]string, 0, len(names))
		for _, n := range names {
			out = append(out, n[1])
		}
		sort.Strings(out)
		return out
	}
	res := extract("requiredCallerResults")
	dl := extract("requiredCallerDownloads")
	return append(res, dl...)
}

func cmdManifestEnvParity(wfPath, writerPath string, stdout io.Writer) int {
	wfData, err := os.ReadFile(wfPath)
	if err != nil {
		fmt.Fprintf(stdout, "FAIL: cannot read workflow: %v\n", err)
		return 1
	}
	wData, err := os.ReadFile(writerPath)
	if err != nil {
		fmt.Fprintf(stdout, "FAIL: cannot read writer: %v\n", err)
		return 1
	}
	wfResults := manifestEnvNames(string(wfData))
	wfDownloads := filterPrefix(wfResults, "DOWNLOAD_")
	wfResults = filterPrefix(wfResults, "RESULT_")
	wmResults := writerSliceNames(string(wData))
	wmDownloads := filterPrefix(wmResults, "DOWNLOAD_")
	wmResults = filterPrefix(wmResults, "RESULT_")
	fail := 0

	if len(wfResults) == 0 || len(wmResults) == 0 || len(wfDownloads) == 0 || len(wmDownloads) == 0 {
		fmt.Fprintf(stdout, "FAIL: extraction produced empty name lists (wf_results=%d wf_downloads=%d wm_results=%d wm_downloads=%d)\n",
			len(wfResults), len(wfDownloads), len(wmResults), len(wmDownloads))
		return 1
	}
	if !equalSets(wfResults, wmResults) {
		fmt.Fprintf(stdout, "FAIL: build.yml RESULT_* vs writer tuple: wf=%v writer=%v\n", wfResults, wmResults)
		fail = 1
	}
	if !equalSets(wfDownloads, wmDownloads) {
		fmt.Fprintf(stdout, "FAIL: build.yml DOWNLOAD_* vs writer tuple: wf=%v writer=%v\n", wfDownloads, wmDownloads)
		fail = 1
	}
	everywhere := strings.Join(append(append(wfResults, wmResults...), append(wfDownloads, wmDownloads...)...), "")
	if strings.Contains(everywhere, "IOS") {
		fmt.Fprintln(stdout, "FAIL: iOS env names must stay retired (run-45347124889)")
		fail = 1
	}
	if fail == 0 {
		fmt.Fprintf(stdout, "ok: manifest env parity in both directions (results=%d downloads=%d; iOS stays retired)\n", len(wfResults), len(wfDownloads))
		return 0
	}
	return 1
}

func filterPrefix(items []string, prefix string) []string {
	var out []string
	for _, it := range items {
		if strings.HasPrefix(it, prefix) {
			out = append(out, it)
		}
	}
	return out
}

func equalSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	ma := map[string]bool{}
	for _, x := range a {
		ma[x] = true
	}
	for _, x := range b {
		if !ma[x] {
			return false
		}
	}
	return true
}

// dagCheck mirrors the python fixture's check tuple: a name, the
// boolean verdict and an optional detail printed only on failure.
type dagCheck struct {
	name   string
	ok     bool
	detail string
}

// matchesAfter reports whether re matches anywhere in text[idx:]
// (the faithful port of the python `marker\n(?:.*\n)*?pattern`
// lazy-scan semantics: any pattern occurrence after ANY marker
// occurrence matches, exactly as the unanchored python regex did).
func matchesAfter(text, marker string, re *regexp.Regexp) bool {
	idx := strings.Index(text, marker)
	if idx < 0 {
		return false
	}
	return re.MatchString(text[idx:])
}

// repoFile reads a repo-relative source file from the current working
// directory; a missing file becomes a failing check, never a panic.
func repoFile(rel string) (string, bool) {
	b, err := os.ReadFile(rel)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// cmdDagStructure implements the B7-B13 (plus A/identity/E/G/cleanup/
// trigger) fixture set — the run 50205916930 pure-Go conversion of the
// former python heredoc, with the same assertions in the same order and
// the same "OK  name"/"BAD name  detail" output contract.
func cmdDagStructure(bdPath, cqPath string, stdout io.Writer) int {
	bdData, err := os.ReadFile(bdPath)
	if err != nil {
		fmt.Fprintf(stdout, "FAIL: cannot read build workflow: %v\n", err)
		return 1
	}
	cqData, err := os.ReadFile(cqPath)
	if err != nil {
		fmt.Fprintf(stdout, "FAIL: cannot read codeql workflow: %v\n", err)
		return 1
	}
	bd, cq := string(bdData), string(cqData)

	var checks []dagCheck
	add := func(name string, ok bool, detail string) {
		checks = append(checks, dagCheck{name: name, ok: ok, detail: detail})
	}

	needsRe := regexp.MustCompile(`(?m)^\s+needs:\s*preflight\s*$`)
	// B7: preflight failure must not suppress Windows/Linux: no success-only needs
	add("B7-no-needs-preflight-windows", !matchesAfter(bd, "build-windows:\n", needsRe), "")
	add("B7-no-needs-preflight-linux", !matchesAfter(bd, "build-linux:\n", needsRe), "")

	// B11: collector depends on ALL evidence jobs (the four platform
	// targets; run 46255704023 removed the hosted preflight job by explicit
	// task order, so the collector's needs list carries the platforms only)
	// and the collector's job-level condition is the plain always() form
	// (run 44449832903 repair: the consolidated report must still be
	// produced after a user cancellation, so && !cancelled() must not
	// return there).
	add("B11-collector-needs-all",
		strings.Contains(bd, "needs: [build-windows, build-linux, build-macos, build-android]") &&
			!strings.Contains(bd, "needs: [preflight, build-windows, build-linux, codeql]"), "")
	add("B11-collector-always", strings.Contains(bd, "\n    if: always()\n"), "")

	// B10: CodeQL legs independent. The reusable workflow declares the two
	// language analyses as SEPARATE top-level jobs (no matrix), so neither
	// leg can cancel the other and each keeps its own evidence artifact.
	add("B10-independent-codeql-legs",
		strings.Contains(cq, "analyze_go:") && strings.Contains(cq, "analyze_actions:"), "")

	// B12: no in-progress cancellation
	add("B12-no-cancel-in-progress", strings.Contains(bd, "cancel-in-progress: false"), "")

	// B13: manual dispatch present
	add("B13-dispatch", strings.Contains(bd, "workflow_dispatch:"), "")

	// bootstrap step in every evidence-producing job
	bootMarker := "Bootstrap CI log directories (guaranteed evidence)"
	n := strings.Count(bd, bootMarker)
	add("A-bootstrap-platform+collector", n >= 5, fmt.Sprintf("found %d in build.yml", n))
	add("A-bootstrap-codeql-analyze", strings.Count(cq, bootMarker) >= 2, "")
	boot, okBoot := repoFile("scripts/ci/bootstrap-logs.sh")
	add("A-bootstrap-script-exists", okBoot && strings.HasPrefix(boot, "#!/usr/bin/env bash"), "")
	ps1, okPs1 := repoFile("scripts/ci/Bootstrap-Logs.ps1")
	add("A-bootstrap-ps1-exists", okPs1 && strings.Contains(ps1, "New-Item -ItemType Directory -Force -Path $logDir"), "")

	// artifact identity: run_attempt in every log-part name
	// run 46255704023: the preflight log part no longer exists (the hosted
	// preflight job was removed by task order)
	add("identity-windows", strings.Contains(bd, "windows-logs-part-attempt${{ github.run_attempt }}"), "windows-logs-part-attempt${{ github.run_attempt }}")
	add("identity-linux", strings.Contains(bd, "linux-logs-part-attempt${{ github.run_attempt }}"), "linux-logs-part-attempt${{ github.run_attempt }}")
	add("identity-codeql-go", strings.Contains(cq, "codeql-logs-part-go-attempt${{ github.run_attempt }}"), "")
	add("identity-codeql-actions", strings.Contains(cq, "codeql-logs-part-actions-attempt${{ github.run_attempt }}"), "")

	// upload the directory, not a brittle glob
	add("upload-dir-not-glob",
		strings.Contains(bd, "          path: ci-logs\n") && strings.Contains(cq, "          path: ci-logs\n"),
		"log-part uploads must use path: ci-logs (directory form)")

	// emergency fallback path present
	add("fallback-report-step", strings.Contains(bd, "emergency-report.sh") && strings.Contains(cq, "emergency-report.sh"), "")
	er, okEr := repoFile("scripts/ci/emergency-report.sh")
	add("fallback-script-exists", okEr && strings.HasPrefix(er, "#!/usr/bin/env bash"), "")

	// fail-closed after upload (build.yml: the dedicated final-verdict
	// gate fails closed; codeql.yml keeps its own "Fail closed after the
	// report upload attempt" step for the standalone collect job)
	add("fail-closed", strings.Contains(bd, "Fail closed unless every required gate succeeded"), "")

	// manifest ↔ artifact name agreement (build.yml): the jq manifest
	// builds each artifact name via --arg from RUN_ATTEMPT, and the download
	// steps use the same attempt-suffixed names — both spellings must exist.
	// run-42376176493: the manifest is written by the pure-Go tool
	// scripts/ci/write-manifest (artifact names derived from RUN_ATTEMPT
	// inside the writer); the download steps must keep using the same
	// attempt-suffixed artifact names.
	add("manifest-agreement",
		strings.Contains(bd, "name: windows-logs-part-attempt${{ github.run_attempt }}") &&
			strings.Contains(bd, "bin/ci-tools/write-manifest --profile caller --out ci-parts/manifest.json"), "")
	wm, okWm := repoFile("scripts/ci/write-manifest/main.go")
	add("manifest-writer-source-agreement",
		okWm && strings.Contains(wm, "-logs-part-attempt%s") && strings.Contains(wm, "codeql-logs-part-go-attempt%s"), "")

	// least privilege (run 43612608237 architecture): build.yml must NOT
	// call the codeql workflow at all (no reusable call, no broadened
	// permissions for it anywhere in the build DAG), and the standalone
	// codeql.yml must keep its workflow-level default at contents: read with
	// the analysis jobs narrowed to actions: read.
	add("no-reusable-codeql-call",
		!strings.Contains(bd, "uses: $/.github/workflows/codeql.yml") && !strings.Contains(cq, "workflow_call:"), "")
	permRe := regexp.MustCompile(`(?m)^permissions:\n  contents: (\S+)`)
	perm := permRe.FindStringSubmatch(cq)
	add("codeql-workflow-least-privilege", perm != nil && perm[1] == "read", "")
	actionsRe := regexp.MustCompile(`(?m)^      actions: read`)
	add("least-privilege-nested-analyze",
		matchesAfter(cq, "analyze_go:\n", actionsRe) && matchesAfter(cq, "analyze_actions:\n", actionsRe),
		"nested CodeQL analysis jobs must remain actions: read")

	// E. ubuntu-26.04 on every Linux job; no ubuntu-latest; no 24.04
	runsRe := regexp.MustCompile(`runs-on: ubuntu-26\.04`)
	u2604 := len(runsRe.FindAllString(bd, -1)) + len(runsRe.FindAllString(cq, -1))
	add("E-ubuntu-2604-count>=5", u2604 >= 5, fmt.Sprintf("explicit ubuntu-26.04 labels: %d", u2604))
	latestRe := regexp.MustCompile(`(?m)^\s*runs-on:\s*ubuntu-latest`)
	add("E-no-ubuntu-latest",
		!latestRe.MatchString(bd) && !latestRe.MatchString(cq),
		"runs-on: ubuntu-latest must not appear (comments mentioning it are fine)")
	add("E-no-24.04", !strings.Contains(bd, "ubuntu-24.04") && !strings.Contains(cq, "ubuntu-24.04"), "")

	// never classify skipped as missing: collector has the classification states
	col, okCol := repoFile("internal/cilog/collect.go")
	gt, okGt := repoFile("internal/cilog/gate.go")
	add("G-never-started-classification", okCol && strings.Contains(col, "NEVER_STARTED (conclusion: skipped)"), "")
	add("G-recovered-from-api", okCol && strings.Contains(col, "RECOVERED_FROM_API"), "")
	add("G-in-progress-classification", okCol && strings.Contains(col, "IN_PROGRESS_AT_SNAPSHOT"), "")
	add("G-api-unavailable-classification", okCol && strings.Contains(col, "API_LOG_UNAVAILABLE"), "")
	add("G-gates-not-reached", okCol && strings.Contains(col, "GatesNotReached") && strings.Contains(col, "GATES NOT REACHED"), "")
	add("G-blocked-gate-state", okGt && strings.Contains(gt, "GateBlocked"), "")

	// cleanup pattern covers attempt-suffixed names
	add("cleanup-covers-attempt", strings.Contains(bd, `test("-logs-part(-attempt[0-9]+)?$")`), "")

	// trigger scope: push main + PR main + dispatch
	add("trigger-push-main", strings.Contains(bd, "branches: [main]"), "")
	prRe := regexp.MustCompile(`pull_request:\s*\n\s*branches: \[main\]`)
	add("trigger-pr-main", prRe.MatchString(bd), "")

	failed := 0
	for _, c := range checks {
		if !c.ok {
			failed++
		}
		if c.ok {
			fmt.Fprintf(stdout, "OK  %s\n", c.name)
		} else if c.detail != "" {
			fmt.Fprintf(stdout, "BAD %s  %s\n", c.name, c.detail)
		} else {
			fmt.Fprintf(stdout, "BAD %s\n", c.name)
		}
	}
	fmt.Fprintf(stdout, "DAG-CHECKS-FAILED=%d\n", failed)
	return 0
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: wfassert artifact-names <build.yml> | manifest-env-parity <build.yml> <write-manifest/main.go> | dag-structure <build.yml> <codeql.yml>")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "artifact-names":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: wfassert artifact-names <build.yml>")
			os.Exit(2)
		}
		os.Exit(cmdArtifactNames(os.Args[2], os.Stdout))
	case "manifest-env-parity":
		if len(os.Args) != 4 {
			fmt.Fprintln(os.Stderr, "usage: wfassert manifest-env-parity <build.yml> <write-manifest/main.go>")
			os.Exit(2)
		}
		os.Exit(cmdManifestEnvParity(os.Args[2], os.Args[3], os.Stdout))
	case "dag-structure":
		if len(os.Args) != 4 {
			fmt.Fprintln(os.Stderr, "usage: wfassert dag-structure <build.yml> <codeql.yml>")
			os.Exit(2)
		}
		os.Exit(cmdDagStructure(os.Args[2], os.Args[3], os.Stdout))
	default:
		fmt.Fprintln(os.Stderr, "usage: wfassert artifact-names <build.yml> | manifest-env-parity <build.yml> <write-manifest/main.go> | dag-structure <build.yml> <codeql.yml>")
		os.Exit(2)
	}
}
