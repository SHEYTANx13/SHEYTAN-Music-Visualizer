// Package maintenance — the in-app storage cleaner for SHEYTAN Music
// Visualizer (run 46255704023 task: "inside app cache and temp files
// cleaner functionality").
//
// Design contract:
//   - The cleaner ONLY ever touches app-owned directories from the
//     resolved apppaths.Layout: Cache, Temp, LogsArch (rotated log
//     generations) and Crashes. It NEVER touches Projects, Exports,
//     Config, user assets, world plans or anything outside the layout —
//     user files are never candidates for deletion, by construction.
//   - Scan and Clean both happen ONLY when the user asks (the facade
//     endpoints are invoked by explicit buttons) — no background
//     sweeper, no ticker, no automatic deletion.
//   - Every removal is a TOP-LEVEL entry of a verified app-owned
//     directory (os.RemoveAll never follows symlinks: a link is
//     removed as a link, so nothing outside the directory can be
//     affected). Per-entry failures are returned with their exact path
//     and reason — never silently swallowed.
//   - Sizes are measured with a bounded walk (per-directory entry cap);
//     the cap-hit is reported so a truncated size is never mistaken
//     for a full one.
package maintenance

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// maxEntriesPerDir bounds one directory walk (scan AND clean): a
// runaway tree can never turn a user-initiated scan into an unbounded
// operation. The cap-hit is reported (Truncated), never hidden.
const maxEntriesPerDir = 20000

// Target is one cleanable app-owned directory.
type Target struct {
	// ID is the stable identifier the facade and UI use
	// ("cache", "temp", "logs-archive", "crash-reports").
	ID string `json:"id"`
	// Label is the human-facing name.
	Label string `json:"label"`
	// Path is the absolute directory this target resolves to.
	Path string `json:"path"`
	// Kind describes what lives here (shown to the user).
	Kind string `json:"kind"`
	// Available is false when the directory does not exist on this
	// install (honest state, never a fake zero).
	Available bool `json:"available"`
	// Entries is the recursive FILE count for a scan, or the removed
	// top-level count for a clean (0 when unavailable).
	Entries int `json:"entries"`
	// TotalBytes is the counted recursive size (0 when unavailable).
	TotalBytes int64 `json:"totalBytes"`
	// Truncated is true when the bounded walk hit the entry cap — the
	// reported size is then a lower bound, and the report says so.
	Truncated bool `json:"truncated,omitempty"`
	// UnavailableReason explains a missing/unreadable directory.
	UnavailableReason string `json:"unavailableReason,omitempty"`
}

// Report is one scan (or clean) observation.
type Report struct {
	// CollectedAt is the observation instant (UTC).
	CollectedAt time.Time `json:"collectedAt"`
	// Targets is one row per cleanable app-owned directory.
	Targets []Target `json:"targets"`
	// GrandTotalBytes is the sum over available targets.
	GrandTotalBytes int64 `json:"grandTotalBytes"`
	// GrandTotalEntries is the sum over available targets.
	GrandTotalEntries int `json:"grandTotalEntries"`
	// Removed is set by Clean: how many entries were removed.
	Removed int `json:"removed,omitempty"`
	// FreedBytes is set by Clean: the measured size removed.
	FreedBytes int64 `json:"freedBytes,omitempty"`
	// Failures carries per-entry clean errors with their exact path
	// and reason (never silently swallowed).
	Failures []string `json:"failures,omitempty"`
	// Note carries honest boundaries (protected user-data dirs).
	Note string `json:"note,omitempty"`
}

// Cleaner scans and cleans the app-owned cleanable directories of ONE
// layout. It is owned by the facade instance (never a package global)
// so every shell and test gets its own honest state.
type Cleaner struct {
	cache    string
	temp     string
	logsArch string
	crashes  string
	// scanFn and removeFn are seams for tests (default: walkDir /
	// cleanDir).
	scanFn   func(dir string, cap int) (int, int64, bool, error)
	removeFn func(dir string, cap int) (int, int64, []string)
}

// NewCleaner resolves the cleanable targets from the given layout
// paths (already absolute, from apppaths). Empty strings mean
// "unavailable on this install".
func NewCleaner(cache, temp, logsArch, crashes string) *Cleaner {
	return &Cleaner{
		cache:    cache,
		temp:     temp,
		logsArch: logsArch,
		crashes:  crashes,
		scanFn:   walkDir,
		removeFn: cleanDir,
	}
}

// Scan measures every cleanable app-owned directory. Read-only.
func (c *Cleaner) Scan() Report {
	rep := Report{CollectedAt: time.Now().UTC(), Note: protectedNote()}
	rep.Targets = c.forEach(func(t *Target) {
		entries, bytes, truncated, err := c.scanFn(t.Path, maxEntriesPerDir)
		if err != nil {
			t.Available = false
			t.UnavailableReason = err.Error()
			return
		}
		t.Available = true
		t.Entries = entries
		t.TotalBytes = bytes
		t.Truncated = truncated
	})
	for _, t := range rep.Targets {
		rep.GrandTotalBytes += t.TotalBytes
		rep.GrandTotalEntries += t.Entries
	}
	return rep
}

// Clean removes the CONTENTS of every cleanable app-owned directory
// (the directories themselves are kept — the app expects them to
// exist). Projects and Exports are structurally not part of the target
// set: user music videos and projects are never deletable here.
func (c *Cleaner) Clean() Report {
	rep := Report{CollectedAt: time.Now().UTC(), Note: protectedNote()}
	rep.Targets = c.forEach(func(t *Target) {
		removed, freed, failures := c.removeFn(t.Path, maxEntriesPerDir)
		t.Available = true
		t.Entries = removed
		t.TotalBytes = freed
		if len(failures) > 0 {
			rep.Failures = append(rep.Failures, failures...)
		}
	})
	for _, t := range rep.Targets {
		rep.Removed += t.Entries
		rep.FreedBytes += t.TotalBytes
	}
	return rep
}

// forEach builds the target rows and applies opt to each configured
// one (empty path rows stay honestly unavailable).
func (c *Cleaner) forEach(opt func(t *Target)) []Target {
	rows := []struct {
		id, label, path, kind string
	}{
		{"cache", "Render cache", c.cache, "Cached render and analysis artifacts — rebuilt automatically when needed."},
		{"temp", "Temporary files", c.temp, "Scratch space from interrupted or finished work — safe to clear."},
		{"logs-archive", "Rotated logs", c.logsArch, "Archived previous log generations — the live log is never touched."},
		{"crash-reports", "Crash reports", c.crashes, "Crash evidence collected for diagnostics bundles."},
	}
	out := make([]Target, 0, len(rows))
	for _, r := range rows {
		t := Target{ID: r.id, Label: r.label, Path: r.path, Kind: r.kind}
		if r.path == "" {
			t.UnavailableReason = "not configured on this install"
		} else {
			opt(&t)
		}
		out = append(out, t)
	}
	return out
}

func protectedNote() string {
	return "Only app-owned cache, temp, rotated-log and crash directories are cleanable. Your projects and exported music videos are never touched."
}

// walkDir measures one directory with a bounded recursive walk.
func walkDir(dir string, cap int) (int, int64, bool, error) {
	var (
		entries   int
		bytes     int64
		truncated bool
	)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir || d.IsDir() {
			return nil
		}
		if entries >= cap {
			truncated = true
			return fs.SkipAll
		}
		entries++
		if info, ierr := d.Info(); ierr == nil {
			bytes += info.Size()
		}
		return nil
	})
	return entries, bytes, truncated, err
}

// cleanDir removes the CONTENTS of one directory, top-level entry by
// entry (RemoveAll handles nested subtrees; a symlink inside the
// directory is removed as a LINK, never followed). The directory
// itself is preserved. Per-entry failures carry the exact path.
func cleanDir(dir string, cap int) (int, int64, []string) {
	dirEnts, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, []string{dir + ": " + err.Error()}
	}
	sort.Slice(dirEnts, func(i, j int) bool { return dirEnts[i].Name() < dirEnts[j].Name() })
	var (
		removed  int
		freed    int64
		failures []string
	)
	for _, e := range dirEnts {
		if removed >= cap {
			failures = append(failures, dir+": entry cap reached; run the cleaner again for the rest")
			break
		}
		path := filepath.Join(dir, e.Name())
		if !insideDir(dir, path) {
			failures = append(failures, path+": refusing entry outside the target directory")
			continue
		}
		size := subtreeSize(path, maxEntriesPerDir)
		if err := os.RemoveAll(path); err != nil {
			failures = append(failures, path+": "+err.Error())
			continue
		}
		removed++
		freed += size
	}
	return removed, freed, failures
}

// insideDir verifies lexically that path is dir itself or lives under
// it (a defensive second check beside the Join above).
func insideDir(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// subtreeSize measures one entry (file or subtree) with a bounded
// walk; measurement failure is not fatal (0 is reported for that
// entry).
func subtreeSize(path string, cap int) int64 {
	var (
		total   int64
		visited int
	)
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		visited++
		if visited >= cap {
			return fs.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
