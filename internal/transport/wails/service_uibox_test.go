package wails

// service_uibox_test.go — the UI-box regression contract (mission §8,
// run-46792408706). The user-visible defect: an error banner directly
// under the top bar that showed "almost nothing" and whose close
// control did nothing (dismissal was resurrected by the bounded
// recovery loop on every beat). These fixtures lock the repaired
// contract into the embedded frontend source:
//
//  1. the banner markup starts hidden and carries a dismiss control;
//  2. the dismissal handler routes through api.js dismissAPIError,
//     which PINS the dismissed message (sticky dismissal — the
//     recovery loop can never resurrect the identical error);
//  3. showAPIError can never render an empty strip: an empty/blank
//     failure message gets the honest fallback line;
//  4. a recovered API re-arms the banner (lastDismissedError reset).
//
// Deterministic static fixtures over the EMBEDDED dist (the same
// bytes the product serves), no browser needed.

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

func TestUIErrorBannerContract(t *testing.T) {
	index := readDistForUIBox(t, "index.html")
	api := readDistForUIBox(t, "js/api.js")
	commands := readDistForUIBox(t, "js/commands.js")

	// 1. The banner markup starts HIDDEN and carries the dismiss
	//    control (an honest, passive alert — never a permanent box).
	if !bytes.Contains(index, []byte(`id="error-banner" class="error-banner" hidden role="alert"`)) {
		t.Error("index.html: the error banner must start hidden with role=alert (no permanent box below the top bar)")
	}
	if !bytes.Contains(index, []byte(`id="error-dismiss"`)) {
		t.Error("index.html: the banner dismiss control is missing")
	}

	// 2. The dismissal STICKS: the close control routes through
	//    dismissAPIError, which pins the dismissed message; the
	//    recovery loop cannot resurrect the identical error.
	if !bytes.Contains(commands, []byte("dismissAPIError()")) {
		t.Error("commands.js: the dismiss control must call api.js dismissAPIError (sticky dismissal)")
	}
	for _, marker := range []string{
		"export function dismissAPIError",
		"lastDismissedError",
		"banner.hidden = true",
	} {
		if !bytes.Contains(api, []byte(marker)) {
			t.Errorf("api.js: sticky-dismissal contract missing marker %s", marker)
		}
	}
	// The re-show path must compare against the pinned dismissal.
	if !bytes.Contains(api, []byte("text !== lastDismissedError")) {
		t.Error("api.js: showAPIError must not re-show an error the user already dismissed")
	}

	// 3. The banner can never render almost-nothing: an empty or
	//    blank failure message gets the honest fallback line.
	for _, marker := range []string{
		"no error detail was provided",
		"no error detail provided",
	} {
		if !bytes.Contains(api, []byte(marker)) {
			t.Errorf("api.js: empty-message fallback contract missing marker %s", marker)
		}
	}

	// 4. A recovered API re-arms the banner for future errors.
	if !bytes.Contains(api, []byte("lastDismissedError = null")) {
		t.Error("api.js: markAPIHealthy must reset the pinned dismissal")
	}

	// 5. The OLD defect shape must be gone: the bare template that
	//    interpolated the message without the fallback (the old
	//    showAPIError) is regression-marked absent.
	if bytes.Contains(api, []byte("`Backend API unreachable: ${message}`")) {
		t.Error("api.js: the old empty-message-interpolating banner text is back (the UI-box defect)")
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
