package wails

// service_uibox_test.go — the UI-box regression contract (addendum §4,
// run-47039864151). The user-visible defect history:
//
//   - run 46691002667: a persistent box directly under the top
//     navigation bar whose close control did nothing;
//   - run 46792408706: the box survived as an error banner (hidden by
//     default, sticky dismissal) — but the user STILL reported the
//     box, and the exact task now requires COMPLETE REMOVAL, not a
//     hide-only repair;
//   - run 47039864151 (this run): the element, its CSS rules, its
//     dismiss logic and the reserved space are deleted from the
//     embedded frontend source. Error state remains visible through
//     surfaces INSIDE the top navigation bar (the api-state chip and
//     the status line) and through the runtime-log pipeline.
//
// These fixtures lock the REMOVAL contract into the embedded dist
// (the same bytes the product serves), no browser needed:
//
//  1. index.html contains NO banner element and NO dismiss control
//     below the top navigation bar (the workspace <main> directly
//     follows the </nav> with no floating strip between them);
//  2. the stylesheet contains no .error-banner rules (no dead CSS,
//     no reserved space);
//  3. api.js contains no banner logic at all, while showAPIError
//     still drives the topbar chip, the status line (with the honest
//     empty-detail fallback) and the runtime-log reporter;
//  4. commands.js no longer wires a dismiss control or imports the
//     removed dismissAPIError;
//  5. the boot recovery loop is intact (errors stay honest, never
//     silent).

import (
	"bytes"
	"io"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-Music-Visualizer/frontend/wails/dist"
)

func readDistForUIBox(t *testing.T, name string) []byte {
	t.Helper()
	rc, err := dist.FS().Open(name)
	if err != nil {
		t.Fatalf("open embedded dist %s: %v", name, err)
	}
	t.Cleanup(func() { rc.Close() })
	raw, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read embedded dist %s: %v", name, err)
	}
	return raw
}

func TestUIErrorBannerRemovedContract(t *testing.T) {
	index := readDistForUIBox(t, "index.html")
	css := readDistForUIBox(t, "css/workspace.css")
	api := readDistForUIBox(t, "js/api.js")
	commands := readDistForUIBox(t, "js/commands.js")

	// 1. The banner element and its dismiss control are GONE from the
	//    markup — removal, not hiding (no hidden attribute, no
	//    display:none trick: the element itself must not exist).
	for _, marker := range []string{
		`id="error-banner"`,
		`error-banner-text`,
		`id="error-dismiss"`,
		`error-banner-dismiss`,
		`class="error-banner`,
	} {
		if bytes.Contains(index, []byte(marker)) {
			t.Errorf("index.html: the removed banner residue %q is still present (the box must be deleted, not hidden)", marker)
		}
	}

	// 2. No banner CSS remains: no dead rules, no reserved space.
	for _, marker := range []string{
		".error-banner",
		"error-banner-dismiss",
	} {
		if bytes.Contains(css, []byte(marker)) {
			t.Errorf("workspace.css: the removed banner CSS %q is still present (obsolete rules must be deleted)", marker)
		}
	}

	// 3. api.js has no banner logic at all, but keeps the honest
	//    error surfaces that live INSIDE the top navigation bar.
	for _, marker := range []string{
		"error-banner",
		"dismissAPIError",
		"lastDismissedError",
		"bannerTextFor",
	} {
		if bytes.Contains(api, []byte(marker)) {
			t.Errorf("api.js: removed banner logic %q is still referenced", marker)
		}
	}
	for _, marker := range []string{
		`$("api-state")`,           // the topbar chip (inside the nav)
		"api-state-error",          // honest error state
		"no error detail provided", // empty-message fallback in the status line
		"uiErrorReporter",          // runtime-log pipeline
	} {
		if !bytes.Contains(api, []byte(marker)) {
			t.Errorf("api.js: honest error-surface contract missing marker %s", marker)
		}
	}

	// 4. commands.js no longer wires a dismiss control.
	if bytes.Contains(commands, []byte("dismissAPIError")) {
		t.Error("commands.js: the removed dismissAPIError import/wiring is still referenced")
	}
	if bytes.Contains(commands, []byte(`$("error-dismiss")`)) {
		t.Error("commands.js: the removed #error-dismiss wiring is still present")
	}

	// 5. The top navigation bar and the honest chip survive the removal.
	if !bytes.Contains(index, []byte(`id="topbar"`)) || !bytes.Contains(index, []byte(`id="api-state"`)) {
		t.Error("index.html: the topbar and its api-state chip must survive the banner removal (errors stay visible inside the nav)")
	}
	// The workspace main element must directly follow the tabstrip —
	// no reserved strip container may remain between them.
	navEnd := bytes.Index(index, []byte(`</nav>`))
	mainStart := bytes.Index(index, []byte(`<main id="workspace"`))
	if navEnd == -1 || mainStart == -1 || mainStart < navEnd {
		t.Fatal("index.html: structural navigation/workspace order broken")
	}
	between := index[navEnd:mainStart]
	if bytes.Contains(between, []byte("<div")) {
		t.Errorf("index.html: a container still occupies the space between the top navigation bar and the workspace: %q", string(between))
	}
}

func TestUIBootRecoveryStillHonest(t *testing.T) {
	// With the banner gone the recovery loop must remain the honest
	// background repair path: boot.js still calls showAPIError (chip +
	// status + log) and markAPIHealthy on recovery — errors are never
	// silenced by the removal.
	boot := readDistForUIBox(t, "js/boot.js")
	api := readDistForUIBox(t, "js/api.js")
	if !bytes.Contains(boot, []byte("showAPIError")) || !bytes.Contains(boot, []byte("markAPIHealthy")) {
		t.Error("boot.js: the bounded recovery loop must keep calling showAPIError/markAPIHealthy after the banner removal")
	}
	if !bytes.Contains(api, []byte("export function showAPIError")) || !bytes.Contains(api, []byte("export function markAPIHealthy")) {
		t.Error("api.js: the honest error-surface entry points must remain exported")
	}
}

func TestEarlyRuntimeLogCaptureContract(t *testing.T) {
	// Run-46792408706 comprehensive runtime logging, frontend startup
	// coverage: the EARLY zero-import capture must load BEFORE the
	// main module chain, capture resource-load failures (capture
	// phase) and hand ownership to the full capture without double
	// records.
	index := readDistForUIBox(t, "index.html")
	early := readDistForUIBox(t, "js/earlylog.js")
	uilog := readDistForUIBox(t, "js/uilog.js")

	earlyPos := bytes.Index(index, []byte(`js/earlylog.js`))
	mainPos := bytes.Index(index, []byte(`main.js`))
	if earlyPos == -1 || mainPos == -1 || earlyPos > mainPos {
		t.Error("index.html: js/earlylog.js must be loaded BEFORE main.js so startup failures are captured")
	}
	for _, marker := range []string{
		`window.addEventListener("error"`,
		"tagName", // resource-load capture (SCRIPT/LINK/IMG targets)
		`addEventListener("unhandledrejection"`,
		`fetch("/api/uilog"`,
		"__sheytanEarlyLogActive",
	} {
		if !bytes.Contains(early, []byte(marker)) {
			t.Errorf("earlylog.js: early-capture contract missing marker %s", marker)
		}
	}
	if !bytes.Contains(uilog, []byte("__sheytanUiLogTakeover")) {
		t.Error("uilog.js: the full capture must take ownership from earlylog (no double records)")
	}
}
