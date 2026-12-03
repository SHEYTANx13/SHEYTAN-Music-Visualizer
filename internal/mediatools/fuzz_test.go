package mediatools

// fuzz_test.go — fuzz target for the critical input-boundary parser
// (run-46792408706 mission §5: "Fuzz testing for critical parsers,
// media processing and input-validation boundaries").
//
// The media-tools manifest drives every download/extract/install
// decision the application makes (URLs, digests, paths); a parser
// confusion here would be security-relevant. The seed corpus always
// runs in the default suite (plain `go test`), so corruption of the
// parser is caught even without a -fuzz run; bounded mutation runs
// come from Go-Debugger/debug.sh fuzz (30 s per target in CI-scale
// developer runs).
//
// Invariant: ParseManifest either returns a valid Manifest with a nil
// error or an error — it must never panic, never hang, and any
// accepted manifest must re-serve its pinned platform pack through
// PackFor without panicking.

import (
	"strings"
	"testing"
)

func FuzzParseManifest(f *testing.F) {
	// Seeds: the real embedded manifest (the production shape), a
	// minimal valid manifest, and the classic corruption classes
	// (truncated JSON, wrong schema, path traversal in pack paths).
	f.Add(embeddedManifest)
	f.Add([]byte(`{"schema":1,"updated":"2026-01-01","platforms":{}}`))
	f.Add([]byte(`{"schema":99999999999999999999}`))
	f.Add([]byte(`{"schema":1,"platforms":{"linux/amd64":{"platform":"linux/amd64","url":"http://x/y","sha256":"..","ffmpegPath":"../../etc/passwd"}}}`))
	f.Add([]byte(`{"schema":1,"platforms":{"linux/amd64":{"platform":"linux/amd64","url":"https://x/y","sha256":"` +
		strings.Repeat("a", 64) + `","ffmpegPath":"bin/ffmpeg","ffprobePath":"bin/ffprobe"}}}`))
	f.Add([]byte(`{"schema":1`))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := ParseManifest(data)
		if err != nil {
			return // a typed refusal is the contract for malformed input
		}
		// An accepted manifest must be internally consistent: every
		// platform pack it carries must re-resolve without panicking.
		for key := range m.Platforms {
			parts := strings.SplitN(key, "/", 2)
			if len(parts) != 2 {
				continue
			}
			if _, perr := PackFor(m, parts[0], parts[1]); perr != nil {
				continue // unsupported platform pairs are a typed refusal
			}
		}
	})
}
