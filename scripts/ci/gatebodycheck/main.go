// Command gatebodycheck — child-safety audit for build-windows.ps1 gate
// bodies (run-50138503001 pure-Go CI migration; replaces
// scripts/ci/tests/audit-gate-bodies.py).
//
// Capture-Step serializes each Capture-Step -Command scriptblock's TEXT
// into a CHILD pwsh process (scripts/ci/Capture-Step.ps1). The child
// sees only its own strict header, the body text and the exit epilogue;
// PowerShell variables from the parent build script NEVER cross that
// boundary. Under Set-StrictMode -Version 3.0 a body that references a
// parent-only variable dies with
//
//	The variable '$X' cannot be retrieved because it has not been set.
//
// — a message without any "error" substring, so the filtered diagnostic
// log never shows the origin (run 45347124889, gate stage-portable
// reading the parent-only $shellOk; the same class as run
// 41915116613's parent-only $goTags).
//
// The audit extracts every -Command scriptblock by brace matching,
// strips comment prose (a comment may legitimately mention a retired
// variable by name), and flags $var references that are none of:
//   - assigned inside the body (assignment, foreach target, ++/--),
//   - automatic ($null / $false / $true / $env: prefix / $LASTEXITCODE / $_),
//   - $goTags with the gate declaring -GoTags (generated preamble defines it),
//   - $repoRoot with the gate declaring -RequireRepoRoot (preamble defines it).
//
// Exit 0 = clean; exit 1 = at least one parent-only reference (with the
// exact gate and variable named). Standard library only.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	stepCmdRe   = regexp.MustCompile(`-Step "([A-Za-z0-9_.-]+)".*?-Command \{`)
	varRefRe    = regexp.MustCompile(`\$([A-Za-z0-9_]+)`)
	assignRe    = regexp.MustCompile(`\$([A-Za-z0-9_]+)[ \t\r\n]*=`)
	foreachRe   = regexp.MustCompile(`foreach[ \t]+\$?\(\$([A-Za-z0-9_]+)[ \t]+in`)
	incrRe      = regexp.MustCompile(`\$([A-Za-z0-9_]+)[ \t]*(\+\+|--)`)
	paramRe     = regexp.MustCompile(`param\(([^)]*)\)`)
	varAnyRe    = regexp.MustCompile(`\$([A-Za-z0-9_]+)`)
	forEachRune = []byte("foreach")
)

// automatic variables are always defined in a pwsh child.
var automatic = map[string]bool{
	"_": true, "false": true, "null": true, "true": true,
	"LASTEXITCODE": true, "args": true, "matches": true, "error": true,
}

// gateBlock is one extracted -Command scriptblock.
type gateBlock struct {
	name string
	body string
	ctx  string // 500 bytes from the -Step occurrence (for -GoTags/-RequireRepoRoot)
}

// extractBlocks mirrors the python audit: same-line `-Step "name" ... -Command {`
// occurrences, then balanced-brace extraction (strings are not honored —
// the python audit had the same limitation, and gate bodies never contain
// unbalanced braces inside string literals).
func extractBlocks(src string) []gateBlock {
	var blocks []gateBlock
	locations := stepCmdRe.FindAllStringSubmatchIndex(src, -1)
	for _, loc := range locations {
		name := src[loc[2]:loc[3]]
		start := loc[1] - 1 // index of the '{' (match ends right after it)
		depth := 0
		i := start
		for ; i < len(src); i++ {
			switch src[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					goto done
				}
			}
		}
	done:
		body := src[start+1 : i]
		// Comment lines are prose, not code.
		var kept []string
		for _, ln := range strings.Split(body, "\n") {
			if strings.HasPrefix(strings.TrimLeft(ln, " \t"), "#") {
				continue
			}
			kept = append(kept, ln)
		}
		stepStart := strings.LastIndex(src, `-Step "`+name+`"`)
		ctxEnd := stepStart + 500
		if ctxEnd > len(src) {
			ctxEnd = len(src)
		}
		ctx := ""
		if stepStart >= 0 {
			ctx = src[stepStart:ctxEnd]
		}
		blocks = append(blocks, gateBlock{name: name, body: strings.Join(kept, "\n"), ctx: ctx})
	}
	return blocks
}

func assignedVars(body string) map[string]bool {
	assigned := map[string]bool{}
	for _, m := range assignRe.FindAllStringSubmatch(body, -1) {
		// RE2 has no negative lookahead: skip `==` comparisons ($var == x).
		idx := strings.Index(m[0], "=")
		if idx+1 < len(m[0]) && m[0][idx+1] == '=' {
			continue
		}
		assigned[m[1]] = true
	}
	for _, m := range foreachRe.FindAllStringSubmatch(body, -1) {
		assigned[m[1]] = true
	}
	for _, m := range incrRe.FindAllStringSubmatch(body, -1) {
		assigned[m[1]] = true
	}
	for _, m := range paramRe.FindAllStringSubmatch(body, -1) {
		for _, v := range varAnyRe.FindAllStringSubmatch(m[1], -1) {
			assigned[v[1]] = true
		}
	}
	return assigned
}

// audit returns the list of (gate, variable) parent-only references.
func audit(src string) [][2]string {
	var problems [][2]string
	for _, b := range extractBlocks(src) {
		assigned := assignedVars(b.body)
		seen := map[string]bool{}
		var refs []string
		for _, m := range varRefRe.FindAllStringSubmatch(b.body, -1) {
			v := m[1]
			if seen[v] {
				continue
			}
			seen[v] = true
			refs = append(refs, v)
		}
		sort.Strings(refs)
		for _, v := range refs {
			if v == "env" {
				continue // "$env:NAME" — the token stops at the colon
			}
			if automatic[v] || assigned[v] {
				continue
			}
			if v == "goTags" && strings.Contains(b.ctx, "-GoTags") {
				continue // defined by the generated -GoTags preamble
			}
			if v == "repoRoot" && strings.Contains(b.ctx, "-RequireRepoRoot") {
				continue // defined by the -RequireRepoRoot preamble
			}
			problems = append(problems, [2]string{b.name, v})
		}
	}
	return problems
}

func main() {
	// Target resolution: repo root is three levels above this binary's
	// conventional scripts/ci/gatebodycheck source location.
	target := filepath.Join("scripts", "build", "build-windows.ps1")
	if len(os.Args) > 1 {
		target = os.Args[1]
	} else if _, err := os.Stat(target); err != nil {
		// Walk upward from CWD until scripts/build/build-windows.ps1 exists.
		dir, wdErr := os.Getwd()
		for wdErr == nil {
			cand := filepath.Join(dir, "scripts", "build", "build-windows.ps1")
			if _, e := os.Stat(cand); e == nil {
				target = cand
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	data, err := os.ReadFile(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gatebodycheck: cannot read %s: %v\n", target, err)
		os.Exit(2)
	}
	src := string(data)
	problems := audit(src)
	if len(problems) > 0 {
		fmt.Println("ERROR: build-windows.ps1 gate bodies reference parent-only variables")
		fmt.Println("       (Capture-Step runs each gate in a CHILD pwsh process; parent")
		fmt.Println("        variables never cross the boundary and Set-StrictMode makes")
		fmt.Println("        the read a silent death with no 'error' substring):")
		seen := map[[2]string]bool{}
		for _, p := range problems {
			if seen[p] {
				continue
			}
			seen[p] = true
			fmt.Printf("         gate '%s': $%s\n", p[0], p[1])
		}
		fmt.Println("       fix: derive the state in-body (filesystem checks, env:) or pass")
		fmt.Println("       it through the documented env sources (SHEYTAN_GO_TAGS,")
		fmt.Println("       SHEYTAN_REPO_ROOT).")
		os.Exit(1)
	}
	fmt.Printf("OK: %d gate bodies in %s are child-safe (no parent-only variable references)\n",
		len(extractBlocks(src)), filepath.Base(target))
}
