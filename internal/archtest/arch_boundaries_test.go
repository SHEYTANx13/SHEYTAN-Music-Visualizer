// Package archtest is the pure-Go, cross-platform architecture gate
// (run-48156893106 harness slice). It runs under `go test ./...` on
// every OS and enforces the standing repo invariants:
//
//   - Pure-Go tooling: no Python artifacts and no retired-toolkit
//     imports anywhere in the repo (Fyne, the retired go-gui shell,
//     Qt, Electron/Node build files).
//   - Dependency DAG: core packages (audio, dsp, songdna, visualizer,
//     render, export, fullscreen, mediatools, ghreq, studio, mvplan,
//     worldassets, project) NEVER import the Wails transport or the
//     wails/v3 library — the desktop shell imports the core, never the
//     reverse.
//   - File-size ratchet: any NEW .go/.js/.css/.html file over the
//     600-line budget fails. Existing oversized files are on a
//     shrinking allowlist below; when a listed file is chunked below
//     the budget, REMOVE its entry (the list may only shrink).
package archtest

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const lineBudget = 600

// oversizedAllowlist lists the legacy files above the budget at the
// time the ratchet landed. Entries are removed as the files are
// chunked; new entries are forbidden.
var oversizedAllowlist = map[string]bool{
	"internal/studio/studio.go":                true,
	"internal/jobs/jobs.go":                    true,
	"internal/transport/wails/service.go":      true,
	"internal/dsp/rhythm.go":                   true,
	"internal/cilog/collect.go":                true,
	"internal/jobs/jobs_test.go":               true,
	"internal/render/gpu.go":                   true,
	"internal/content/library.go":              true,
	"internal/mediatools/manager.go":           true,
	"internal/ghreq/download.go":               true,
	"internal/fileaccess/fileaccess.go":        true,
	"internal/mediatools/manager_test.go":      true,
	"internal/content/content_test.go":         true,
	"internal/mediatools/archive_test.go":      true,
	"internal/dsp/corpus.go":                   true,
	"internal/cilog/records.go":                true,
	"internal/cilog/report.go":                 true,
	"internal/dsp/analysis_types.go":           true,
	"internal/ghreq/download_test.go":          true,
	"internal/mvplan/mvplan.go":                true,
	"internal/playback/transport.go":           true,
	"internal/render/cpu.go":                   true,
	"internal/transport/wails/service_test.go": true,
	"frontend/wails/dist/index.html":           true,
}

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

func TestNoPythonToolingArtifacts(t *testing.T) {
	root := repoRoot(t)
	var offenders []string
	// The three remaining asset/fixture regeneration helpers
	// (scripts/assets/gen_icon.py, scripts/ci/tests/expression_syntax_check.py,
	// scripts/ci/tests/audit-gate-bodies.py) are the recorded deferred
	// slice of the pure-Go migration; they must live under scripts/ and
	// are never invoked by the hosted workflows.
	walk(t, root, map[string]bool{".py": true}, func(rel string) {
		if strings.HasPrefix(rel, "scripts/assets/") || strings.HasPrefix(rel, "scripts/ci/tests/") {
			return
		}
		offenders = append(offenders, "python file present outside the deferred fixture scope: "+rel)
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
	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("python tooling detected (pure-Go migration contract):\n%s",
			strings.Join(offenders, "\n"))
	}
}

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

var sizeRatchetExts = map[string]bool{".go": true, ".js": true, ".css": true, ".html": true}

func TestFileSizeRatchet(t *testing.T) {
	root := repoRoot(t)
	var offenders []string
	walk(t, root, sizeRatchetExts, func(rel string) {
		if oversizedAllowlist[rel] {
			return
		}
		f, err := os.Open(filepath.Join(root, rel))
		if err != nil {
			return
		}
		defer f.Close()
		lines := 0
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			lines++
		}
		if lines > lineBudget {
			offenders = append(offenders, rel+" ("+itoa(lines)+" lines > "+itoa(lineBudget)+")")
		}
	})
	if len(offenders) > 0 {
		sort.Strings(offenders)
		t.Fatalf("files exceed the %d-line budget and are not on the shrinking allowlist:\n%s",
			lineBudget, strings.Join(offenders, "\n"))
	}
}

// TestAllowlistOnlyShrinks fails if the allowlist contains entries that
// no longer exist or no longer exceed the budget — the list must shrink
// as files are chunked, never grow.
func TestAllowlistOnlyShrinks(t *testing.T) {
	root := repoRoot(t)
	var stale []string
	for rel := range oversizedAllowlist {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			stale = append(stale, rel+" (missing)")
			continue
		}
		lines := strings.Count(string(data), "\n") + 1
		if lines <= lineBudget {
			stale = append(stale, rel+" ("+itoa(lines)+" lines — chunk it and remove the entry)")
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("allowlist entries must be removed once resolved:\n%s", strings.Join(stale, "\n"))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
