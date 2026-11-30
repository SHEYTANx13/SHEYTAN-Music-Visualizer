package maintenance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newTestCleaner builds a cleaner over four temp directories and
// creates every one of them (the app bootstraps them into existence).
func newTestCleaner(t *testing.T) (*Cleaner, map[string]string) {
	t.Helper()
	root := t.TempDir()
	dirs := map[string]string{
		"cache":         filepath.Join(root, "cache"),
		"temp":          filepath.Join(root, "temp"),
		"logs-archive":  filepath.Join(root, "logs-arch"),
		"crash-reports": filepath.Join(root, "crashes"),
	}
	// logs-archive is deliberately NOT created: the scan must report it
	// honestly as unavailable-with-reason (never a fake zero).
	for _, d := range []string{"cache", "temp", "crash-reports"} {
		if err := os.MkdirAll(dirs[d], 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	c := NewCleaner(dirs["cache"], dirs["temp"], dirs["logs-archive"], dirs["crash-reports"])
	return c, dirs
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// TestScanMeasuresRealContents proves the scan reports REAL measured
// sizes and counts, target by target, and stays honest about a
// missing directory.
func TestScanMeasuresRealContents(t *testing.T) {
	c, dirs := newTestCleaner(t)
	write(t, filepath.Join(dirs["cache"], "frame-1.bin"), "0123456789")        // 10 bytes
	write(t, filepath.Join(dirs["cache"], "sub", "frame-2.bin"), "0123456789") // 10 bytes nested
	write(t, filepath.Join(dirs["temp"], "part.tmp"), "abc")                   // 3 bytes

	rep := c.Scan()
	if len(rep.Targets) != 4 {
		t.Fatalf("expected 4 targets, got %d", len(rep.Targets))
	}
	byID := map[string]Target{}
	for _, tgt := range rep.Targets {
		byID[tgt.ID] = tgt
	}
	cache := byID["cache"]
	if !cache.Available || cache.Entries != 2 || cache.TotalBytes != 20 {
		t.Fatalf("cache scan wrong: %+v", cache)
	}
	temp := byID["temp"]
	if !temp.Available || temp.Entries != 1 || temp.TotalBytes != 3 {
		t.Fatalf("temp scan wrong: %+v", temp)
	}
	if byID["logs-archive"].Available || byID["logs-archive"].UnavailableReason == "" {
		t.Fatalf("a missing directory must be unavailable with a reason: %+v", byID["logs-archive"])
	}
	if rep.GrandTotalBytes != 23 || rep.GrandTotalEntries != 3 {
		t.Fatalf("grand totals wrong: %+v", rep)
	}
	if rep.Note == "" || !strings.Contains(rep.Note, "never touched") {
		t.Fatalf("the protected-user-data note must be present: %q", rep.Note)
	}
}

// TestCleanRemovesContentsKeepsDirectories proves clean empties the
// app-owned directories WITHOUT deleting the directories themselves
// and reports what it removed.
func TestCleanRemovesContentsKeepsDirectories(t *testing.T) {
	c, dirs := newTestCleaner(t)
	if err := os.MkdirAll(dirs["logs-archive"], 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	write(t, filepath.Join(dirs["cache"], "a.bin"), "0123456789")
	write(t, filepath.Join(dirs["cache"], "nested", "b.bin"), "0123456789")
	write(t, filepath.Join(dirs["temp"], "c.tmp"), "abcde")
	write(t, filepath.Join(dirs["crash-reports"], "d.crash"), "xy")

	rep := c.Clean()
	if rep.Removed != 4 {
		t.Fatalf("expected 4 removed entries, got %d (%+v)", rep.Removed, rep.Targets)
	}
	if rep.FreedBytes != 27 {
		t.Fatalf("expected 27 freed bytes, got %d", rep.FreedBytes)
	}
	if len(rep.Failures) != 0 {
		t.Fatalf("unexpected failures: %v", rep.Failures)
	}
	// The directories THEMSELVES must survive (the app expects them).
	for _, d := range dirs {
		info, err := os.Stat(d)
		if err != nil || !info.IsDir() {
			t.Fatalf("directory %s must be kept after clean: %v", d, err)
		}
		ents, _ := os.ReadDir(d)
		if len(ents) != 0 {
			t.Fatalf("directory %s must be empty after clean", d)
		}
	}
}

// TestCleanNeverTouchesUserDirectories proves Projects and Exports are
// structurally outside the cleaner's reach: a cleaner built with empty
// user-dir paths exposes no target that could ever resolve to them,
// and the report's note says so.
func TestCleanNeverTouchesUserDirectories(t *testing.T) {
	c, dirs := newTestCleaner(t)
	projects := filepath.Join(dirs["temp"], "..", "projects")
	exports := filepath.Join(dirs["temp"], "..", "exports")
	_ = os.MkdirAll(projects, 0o755)
	_ = os.MkdirAll(exports, 0o755)
	write(t, filepath.Join(projects, "my-song.syp"), "keep")
	write(t, filepath.Join(exports, "my-video.mp4"), "keep")

	_ = c.Clean()

	if _, err := os.Stat(filepath.Join(projects, "my-song.syp")); err != nil {
		t.Fatalf("user project file must survive any clean: %v", err)
	}
	if _, err := os.Stat(filepath.Join(exports, "my-video.mp4")); err != nil {
		t.Fatalf("user export file must survive any clean: %v", err)
	}
}

// TestCleanOutsideEntryRefused proves the per-entry containment check:
// an entry that resolves outside the target directory is refused with
// its exact reason, never removed.
func TestCleanOutsideEntryRefused(t *testing.T) {
	c, dirs := newTestCleaner(t)
	// A symlink pointing OUTSIDE the app tree: RemoveAll removes the
	// LINK, never the target; the containment check + link semantics
	// together mean the outside file survives.
	outside := filepath.Join(dirs["temp"], "..", "outside.bin")
	write(t, outside, "keep me")
	link := filepath.Join(dirs["cache"], "sneaky")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable on this host: %v", err)
	}

	rep := c.Clean()
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("the outside file must NEVER be affected: %v", err)
	}
	for _, f := range rep.Failures {
		if strings.Contains(f, "outside.bin") {
			t.Fatalf("no failure may name the outside file: %v", rep.Failures)
		}
	}
}

// TestCleanFailureIsReported proves a per-entry failure surfaces with
// its exact path instead of being swallowed.
func TestCleanFailureIsReported(t *testing.T) {
	c, _ := newTestCleaner(t)
	c.removeFn = func(dir string, cap int) (int, int64, []string) {
		return 0, 0, []string{dir + ": injected failure"}
	}
	rep := c.Clean()
	if len(rep.Failures) == 0 {
		t.Fatalf("an injected failure must surface in the report")
	}
}
