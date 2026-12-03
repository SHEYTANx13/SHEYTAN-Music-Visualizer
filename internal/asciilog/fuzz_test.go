package asciilog

// fuzz_test.go — fuzz target for the ASCII log sanitizer (run-46792408706
// mission §5). The sanitizer is the last line between arbitrary bytes
// (CI logs, UI-reported errors, third-party component output) and the
// line-oriented app.log; a panic or an unbounded write here would
// break the logging contract everywhere at once.
//
// Invariants:
//   - Sanitize never panics on any input;
//   - the output ALWAYS satisfies Validate (no violations) — the
//     sanitizer cannot emit what the validator would reject;
//   - the output is bounded (never grows beyond the input plus the
//     clamp overhead).

import (
	"bytes"
	"testing"
	"unicode/utf8"
)

func FuzzSanitize(f *testing.F) {
	// Seeds: clean ASCII, ANSI escapes, BOM, CRLF, control bytes,
	// UTF-8 multibyte, separator-run spam, and an empty input.
	f.Add([]byte("clean ascii log line\n"))
	f.Add([]byte("\x1b[31mred\x1b[0m reset\n"))
	f.Add([]byte("\xef\xbb\xbfbom then \xc3\xa9xt\n"))
	f.Add([]byte("crlf\r\nand\x00nul\x07bell"))
	f.Add([]byte("\xff\xfeinvalid utf8"))
	f.Add([]byte("====----==== spam ====----"))
	f.Add([]byte(""))

	f.Fuzz(func(t *testing.T, data []byte) {
		out := Sanitize(data)
		// The sanitizer cannot emit what the validator rejects.
		if rep := Validate(out); rep.Violations() != 0 {
			t.Fatalf("Sanitize produced %d violations for input %q: %q",
				rep.Violations(), data, out)
		}
		// The output stays valid UTF-8-or-ASCII per the contract.
		if !utf8.Valid(out) {
			t.Fatalf("Sanitize produced invalid UTF-8 for input %q: %q", data, out)
		}
		// Bounded: the sanitized output never balloons (clamp contract).
		if len(out) > 4*len(data)+16 {
			t.Fatalf("Sanitize output %d bytes balloons beyond the input %d", len(out), len(data))
		}
		_ = bytes.IndexByte(out, 0) // nul bytes must be folded (checked by Validate)
	})
}
