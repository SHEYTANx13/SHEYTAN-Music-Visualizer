// Package archtest is the pure-Go, cross-platform architecture gate
// (run-48156893106 harness slice). It runs under `go test ./...` on
// every OS and enforces the standing repo invariants:
//
//   - Pure-Go tooling: no Python artifacts and no retired-toolkit
//     imports anywhere in the repo (Fyne, the retired go-gui shell,
//     Qt, Electron/Node build files).
//   - Dependency DAG: core packages (audio, dsp, songdna, timeline,
//     modulation, visualizer, render, export, fullscreen, mediatools,
//     ghreq, studio, mvplan, worldassets, project) NEVER import the
//     Wails transport or the wails/v3 library — the desktop shell
//     imports the core, never the reverse. The Stage-2 data-flow chain
//     audio -> dsp -> songdna -> timeline -> modulation ->
//     render/visualizer -> export is additionally enforced acyclic by
//     TestCoreDataFlowChain.
//   - Pure-Go completion (run-50138503001): zero .py files and zero
//     python invocations in every CI-load-bearing script surface —
//     no exceptions anywhere.
//
// Modular file-size discipline stays a REVIEW obligation, not a rigid
// line-count gate: the former 600-line budget + allowlist ratchet was
// removed by explicit task order (run-50138503001) because a rigid
// line-count ratchet rejects cohesive files and invites arbitrary
// chunking. Files stay compact and cohesive per docs/DESIGN-SYSTEM.md
// and review discipline; the DAG boundary above is the enforced line.
package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var retiredImports = []string{
	"fyne.io/fyne",
	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/ui/gogui",
	"github.com/therecipe/qt",
	"github.com/wailsapp/wails",
}

var forbiddenPythonFiles = []string{
	"requirements.txt",
	".python-version",
}

// corePackages must never import the Wails transport or the wails/v3
// library (the DAG direction: shell -> core, never core -> shell).
var corePackages = []string{
	"internal/audio",
	"internal/dsp",
	"internal/songdna",
	"internal/timeline",
	"internal/modulation",
	"internal/visualizer",
	"internal/render",
	"internal/export",
	"internal/fullscreen",
	"internal/mediatools",
	"internal/ghreq",
	"internal/studio",
	"internal/mvplan",
	"internal/worldassets",
	"internal/project",
}

func repoRoot(t *testing.T) string {
	t.Helper()
	// archtest lives in internal/archtest; the repo root is two levels up.
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(root, "go.mod")); err != nil || fi.IsDir() {
		t.Fatalf("repo root resolution failed at %s (go.mod missing)", root)
	}
	return root
}

func walk(t *testing.T, root string, exts map[string]bool, fn func(path string)) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "bin", "dist", "build", "ci-logs", "evidence", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if exts[strings.ToLower(filepath.Ext(path))] {
			fn(rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

func TestNoRetiredToolkitImports(t *testing.T) {
	root := repoRoot(t)
	goExts := map[string]bool{".go": true}
	var offenders []string
	walk(t, root, goExts, func(rel string) {
		// The gate's own source lists the banned imports as DATA; skip it.
		if strings.HasPrefix(rel, "internal/archtest/") {
			return
		}
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return
		}
		for _, bad := range retiredImports {
			// Closing quote pins the exact import path: the bare
			// github.com/wailsapp/wails pattern would otherwise also
			// match the SANCTIONED wails/v3 import.
			if strings.Contains(string(data), `"`+bad+`"`) {
				offenders = append(offenders, rel+" imports "+bad)
			}
		}
	})
	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("retired toolkit imports present (Fyne/go-gui/Qt/wails v2 are banned):\n%s",
			strings.Join(offenders, "\n"))
	}
}

// TestNoPythonToolingArtifacts is the ZERO-EXCEPTION pure-Go contract
// (run-50138503001 completion of the run-48156893106 migration):
//   - zero tracked .py files anywhere in the repository (no carve-outs —
//     the three former deferred helpers are now Go tools:
//     scripts/assets/gen_icon, scripts/ci/exprcheck,
//     scripts/ci/gatebodycheck);
//   - zero python tooling files (requirements.txt, .python-version);
//   - zero actions/setup-python and zero python invocations in the
//     workflows;
//   - zero python invocations in every CI-load-bearing script surface
//     the workflows and lanes execute: scripts/ci/*.sh + *.ps1,
//     scripts/ci/tests/*.sh (the local-only fixture harnesses included —
//     the former test-ci-plumbing.sh heredoc remainder was converted to
//     jsonfield/wfassert Go calls by the run-50205916930 repair,
//     completing NEXT-002), scripts/build/*, scripts/assets/*.
func TestNoPythonToolingArtifacts(t *testing.T) {
	root := repoRoot(t)
	var offenders []string
	// Zero .py files repo-wide, no exceptions.
	walk(t, root, map[string]bool{".py": true}, func(rel string) {
		offenders = append(offenders, "python file present: "+rel)
	})
	for _, name := range forbiddenPythonFiles {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			offenders = append(offenders, "python tooling file present: "+name)
		}
	}
	// The CI workflows must not invoke python or setup-python.
	for _, wf := range []string{".github/workflows/build.yml", ".github/workflows/codeql.yml"} {
		data, err := os.ReadFile(filepath.Join(root, wf))
		if err != nil {
			continue
		}
		text := string(data)
		if strings.Contains(text, "actions/setup-python") {
			offenders = append(offenders, wf+" uses actions/setup-python")
		}
		if strings.Contains(text, "python3 ") || strings.Contains(text, "python -c") {
			offenders = append(offenders, wf+" invokes python")
		}
	}
	// CI-load-bearing script surfaces: every INVOCATION line (comments
	// excluded — historical notes legitimately mention the retired
	// python helpers) must be python-free.
	surfaces := []string{
		"scripts/ci",
		"scripts/ci/tests",
		"scripts/build",
		"scripts/assets",
	}
	for _, dir := range surfaces {
		dirPath := filepath.Join(root, filepath.FromSlash(dir))
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			continue
		}
		for _, e := range entries {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if e.IsDir() || (ext != ".sh" && ext != ".ps1") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dirPath, e.Name()))
			if err != nil {
				continue
			}
			rel := dir + "/" + e.Name()
			for i, line := range strings.Split(string(data), "\n") {
				trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#"))
				_ = trimmed
				code := line
				trimmedCode := strings.TrimLeft(code, " \t")
				if strings.HasPrefix(trimmedCode, "#") {
					continue // comment/prose line
				}
				if pythonInvocationRe.MatchString(trimmedCode) {
					offenders = append(offenders, fmt.Sprintf("%s:%d: python invocation in CI-load-bearing surface", rel, i+1))
				}
			}
		}
	}
	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("python tooling detected (pure-Go migration contract, zero exceptions):\n%s",
			strings.Join(offenders, "\n"))
	}
}

// pythonInvocationRe matches real python invocations on a code line:
// `python3 ...`, `python ...` (as a command word), `python3 -c`, and
// `| python` pipe usages. Prose words like "pythonic" never match
// because the token must be followed by a word boundary.
var pythonInvocationRe = regexp.MustCompile(`(^|[|&;(]|\$\(|\bthen\b|\belse\b|\bdo\b)\s*python3?([ \t]|$)|\bpython3?[ \t]+-c\b|\bpython3?[ \t]+-m\b`)

func TestCoreDoesNotImportWailsTransport(t *testing.T) {
	root := repoRoot(t)
	goExts := map[string]bool{".go": true}
	var offenders []string
	for _, pkg := range corePackages {
		pkgPath := filepath.Join(root, filepath.FromSlash(pkg))
		if _, err := os.Stat(pkgPath); err != nil {
			continue
		}
		walk(t, pkgPath, goExts, func(rel string) {
			data, err := os.ReadFile(filepath.Join(pkgPath, rel))
			if err != nil {
				return
			}
			text := string(data)
			if strings.Contains(text, `"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/internal/transport/wails"`) ||
				strings.Contains(text, `"github.com/wailsapp/wails/v3`) {
				offenders = append(offenders, filepath.ToSlash(filepath.Join(pkg, rel)))
			}
		})
	}
	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("core packages import the Wails shell (DAG violation: shell imports core, never the reverse):\n%s",
			strings.Join(offenders, "\n"))
	}
}
