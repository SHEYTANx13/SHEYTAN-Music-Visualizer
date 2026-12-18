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

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: wfassert artifact-names <build.yml> | manifest-env-parity <build.yml> <write-manifest/main.go>")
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
	default:
		fmt.Fprintln(os.Stderr, "usage: wfassert artifact-names <build.yml> | manifest-env-parity <build.yml> <write-manifest/main.go>")
		os.Exit(2)
	}
}
