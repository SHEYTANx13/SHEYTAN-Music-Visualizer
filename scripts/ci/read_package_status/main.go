// Command read_package_status reads a persisted package-status JSON
// record (as written by scripts/ci/write-package-status) and emits
// shell-quoted key=value lines for `eval` — the pure-Go replacement for
// the former inline `python3 -c 'import json,shlex; ...'` readers in
// .github/workflows/build.yml (run-48156893106 pure-Go CI migration).
//
// Contract (mirrors the former one-liners exactly):
//   - The record path is the single positional argument.
//   - --fields selects the emitted fields, in order, from the fixed
//     vocabulary below. Each field's value is shell-quoted with single
//     quotes (apostrophes doubled), exactly like Python's shlex.quote.
//   - Defaults (eval-safe fail-closed values) are emitted for a field
//     when the record is unreadable, unparsable, or the key is absent:
//     status=UNAVAILABLE, bundled=true, downloader=SKIPPED,
//     self_check=FAIL, h264="NOT RUN", h265="NOT RUN".
//   - A missing/malformed record prints NOTHING to stdout and exits 0,
//     so the caller's `|| true` + empty-substitution defaults survive —
//     identical to the former `python3 -c ... || true` behavior.
//
// Usage:
//
//	read_package_status [--fields status,bundled,...] ci-logs/package-status-linux.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

// field vocabulary: name -> (json key, default)
var vocabulary = map[string][2]string{
	"status":     {"package_status", "UNAVAILABLE"},
	"bundled":    {"ffmpeg_binaries_bundled", "true"},
	"downloader": {"media_tools_downloader_fixture", "SKIPPED"},
	"self_check": {"app_launch_self_check", "FAIL"},
	"h264":       {"h264_export_proof", "NOT RUN"},
	"h265":       {"h265_software_export_proof", "NOT RUN"},
}

// shquote mirrors Python's shlex.quote exactly: a string composed only
// of the safe character set is emitted bare; anything else is wrapped
// in single quotes with embedded quotes escaped the shlex way ('"'"');
// the empty string becomes ”.
func shquote(v string) string {
	if v == "" {
		return "''"
	}
	for _, r := range v {
		safe := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '_' || r == '-' || r == '.' || r == '/' || r == ':' ||
			r == '@' || r == '%' || r == '+' || r == '=' || r == ','
		if !safe {
			return "'" + strings.ReplaceAll(v, "'", "'\"'\"'") + "'"
		}
	}
	return v
}

// rawValue extracts the JSON value for a key and formats it as a string.
// Booleans render as true/false; strings verbatim; anything else via
// its JSON text.
func rawValue(doc map[string]any, key string) (string, bool) {
	v, ok := doc[key]
	if !ok {
		return "", false
	}
	switch t := v.(type) {
	case string:
		return t, true
	case bool:
		if t {
			return "true", true
		}
		return "false", true
	case float64:
		return fmt.Sprintf("%v", int64(t)), true
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
}

func run(argv []string) int {
	fs := flag.NewFlagSet("read_package_status", flag.ContinueOnError)
	fields := fs.String("fields", "status,bundled,downloader,self_check,h264,h265", "comma-separated fields to emit")
	if err := fs.Parse(argv); err != nil {
		fmt.Fprintln(os.Stderr, "usage: read_package_status [--fields f1,f2,...] <package-status.json>")
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: read_package_status [--fields f1,f2,...] <package-status.json>")
		return 2
	}
	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return 0 // fail-soft: caller defaults survive (former `|| true`)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
		return 0
	}
	for _, name := range strings.Split(*fields, ",") {
		name = strings.TrimSpace(name)
		spec, ok := vocabulary[name]
		if !ok {
			continue
		}
		value, present := rawValue(doc, spec[0])
		if !present || value == "" {
			value = spec[1]
		}
		fmt.Printf("%s=%s\n", name, shquote(value))
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:]))
}
