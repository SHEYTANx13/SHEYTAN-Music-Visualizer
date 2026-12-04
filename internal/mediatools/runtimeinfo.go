package mediatools

// runtimeinfo.go — run-47039864151 (task addendum §5): the update UI
// must show the ACTUAL installed version of each component, detected
// by executing the installed binaries. The install-time manifest
// (current/manifest.json) records what was installed; only the binary
// itself proves what runs now (an interrupted update, a manually
// swapped binary or a broken install must be visible, never masked by
// metadata). Version detection reuses the hardened verification
// process contract: explicit argv, sanitized environment, bounded
// output, timeout, never a shell.

import (
	"fmt"
	"path/filepath"
	"strings"
)

// RuntimeComponent is the per-binary evidence the update display
// requires. Detected carries the version the binary self-reports via
// `-version` (e.g. "n9.0.2-61-gd59078794d", "7.1.5-0+deb13u1"); Error
// carries the honest failure reason when the binary could not be
// executed or did not report a parsable banner.
type RuntimeComponent struct {
	Detected string `json:"detected,omitempty"`
	Error    string `json:"error,omitempty"`
	Source   string `json:"source"`
}

// RuntimePair is the per-component installed-version evidence for
// FFmpeg and FFprobe (addendum §5 table: component, installed
// version, available version, download size, status — the manager
// snapshot already carries the pinned pack version and the compressed
// download size; this pair adds the executed-binary evidence).
type RuntimePair struct {
	FFmpeg  RuntimeComponent `json:"ffmpeg"`
	FFprobe RuntimeComponent `json:"ffprobe"`
}

// parseVersionLine extracts the version token from a `-version`
// banner: the first line shaped "<name> version <ver> ...". The first
// whitespace token after the "version" prefix is the version, so
// distro suffixes and upstream build tags survive verbatim while the
// trailing Copyright/footer text is dropped. Returns "" when no
// banner line matches.
func parseVersionLine(name, out string) string {
	prefix := name + " version "
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		rest := strings.TrimPrefix(line, prefix)
		if idx := strings.IndexAny(rest, " \t"); idx >= 0 {
			rest = rest[:idx]
		}
		return rest
	}
	return ""
}

// detectRuntimeVersion executes ONE installed binary and parses its
// self-reported version.
func detectRuntimeVersion(binPath string) (string, error) {
	if binPath == "" {
		return "", fmt.Errorf("mediatools: no binary path to probe")
	}
	base := filepath.Base(binPath)
	out, err := runCapture(binPath, []string{"-version"})
	if err != nil {
		return "", fmt.Errorf("mediatools: %s -version failed: %w", base, err)
	}
	name := strings.TrimSuffix(base, ".exe")
	v := parseVersionLine(name, out)
	if v == "" {
		return "", fmt.Errorf("mediatools: %s did not report a parsable version banner", base)
	}
	return v, nil
}

// RuntimeVersionsFor probes BOTH installed binaries by executing them
// (addendum §5: "Detect installed versions by executing the installed
// binaries"). A component that cannot be executed carries the honest
// error reason and no Detected value — the UI must never fall back to
// the install manifest silently: a binary that does not run is a real
// defect the user needs to see.
func RuntimeVersionsFor(info *InstalledInfo) RuntimePair {
	pair := RuntimePair{
		FFmpeg:  RuntimeComponent{Source: "executed binary"},
		FFprobe: RuntimeComponent{Source: "executed binary"},
	}
	if info == nil {
		pair.FFmpeg.Source = "not installed"
		pair.FFprobe.Source = "not installed"
		pair.FFmpeg.Error = "no app-managed installation to probe"
		pair.FFprobe.Error = "no app-managed installation to probe"
		return pair
	}
	pair.FFmpeg = probeComponent(info.FFmpeg)
	pair.FFprobe = probeComponent(info.FFprobe)
	return pair
}

func probeComponent(binPath string) RuntimeComponent {
	comp := RuntimeComponent{Source: "executed binary"}
	if binPath == "" || !isRegular(binPath) {
		comp.Source = "missing binary"
		comp.Error = "the expected executable is not present on disk"
		return comp
	}
	v, err := detectRuntimeVersion(binPath)
	if err != nil {
		comp.Error = err.Error()
		return comp
	}
	comp.Detected = v
	return comp
}
