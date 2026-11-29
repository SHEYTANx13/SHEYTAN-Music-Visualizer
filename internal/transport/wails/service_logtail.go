package wails

// service_logtail.go — the bounded live-log tail surface (run
// 46188188887 task: "make sure the app collects log while running").
//
// The Diagnostics pane already proves the log writer's EXISTENCE (the
// log-writer self-check); this surface proves the log's CONTENT, in
// the app, while it runs: the last lines of the live log file, read
// with hard bounds (16 KiB tail window, fixed line cap, control bytes
// sanitized — the same byte rules as the CI sanitizer's contract, minus
// credential redaction because the app log already redacts at write
// time and never stores credentials).
//
// Honesty rules:
//   - a fallback (stderr-only) log or a headless/test context reports
//     state "unavailable" with the exact reason — never invented lines;
//   - a missing/empty file reports its own state (startup race is a
//     real state, not an error);
//   - the tail is ONLY read when the user asks (the pane's button); no
//     polling owns this endpoint.

import (
	"os"
	"strings"
	"unicode"
)

// logTailWindow is the maximum number of tail bytes read at once.
const logTailWindow = 16 << 10 // 16 KiB

// logTailMaxLines bounds the number of lines returned (the tail window
// is read from the end; the OLDEST lines in the window are dropped).
const logTailMaxLines = 120

// logTailDoc is the /api/diagnostics/log-tail response document.
type logTailDoc struct {
	// State: "live" (real lines from the active log file), "empty"
	// (the file exists but holds nothing yet), "unavailable".
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
	// Path is the log file's path (the Diagnostics pane already shows
	// it; repeated here so the tail card is self-describing).
	Path string `json:"path,omitempty"`
	// Truncated is true when the window had to drop older lines.
	Truncated bool   `json:"truncated,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	Lines     string `json:"lines,omitempty"`
}

// GetLogTail reads the bounded tail of the LIVE application log.
func (s *SheytanService) GetLogTail() logTailDoc {
	lg := s.runtimeLog()
	if lg == nil {
		return logTailDoc{State: "unavailable", Note: "no live log writer is attached in this shell (headless or test context)"}
	}
	if lg.IsFallback() {
		return logTailDoc{State: "unavailable", Note: "the log writer is in the stderr fallback (log directory unwritable) — there is no file to tail; check the data layout in the self checks above", Path: lg.Path()}
	}
	p := lg.Path()
	if p == "" {
		return logTailDoc{State: "unavailable", Note: "the live log writer has no file path"}
	}
	st, err := os.Stat(p)
	if err != nil {
		return logTailDoc{State: "unavailable", Note: "log file not readable: " + err.Error(), Path: p}
	}
	if st.Size() == 0 {
		return logTailDoc{State: "empty", Note: "the log file exists and is empty — the app has not recorded anything yet", Path: p}
	}
	window := logTailWindow
	if st.Size() < int64(window) {
		window = int(st.Size())
	}
	f, err := os.Open(p)
	if err != nil {
		return logTailDoc{State: "unavailable", Note: "log file not openable: " + err.Error(), Path: p}
	}
	defer f.Close()
	buf := make([]byte, window)
	if _, err := f.ReadAt(buf, st.Size()-int64(window)); err != nil {
		return logTailDoc{State: "unavailable", Note: "log tail read failed: " + err.Error(), Path: p}
	}
	text := sanitizeLogTail(string(buf))
	lines := strings.Split(text, "\n")
	truncated := false
	if len(lines) > logTailMaxLines {
		lines = lines[len(lines)-logTailMaxLines:]
		truncated = true
	}
	out := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	if out == "" {
		return logTailDoc{State: "empty", Note: "the tail window holds no complete lines yet", Path: p, SizeBytes: st.Size()}
	}
	return logTailDoc{
		State:     "live",
		Path:      p,
		SizeBytes: st.Size(),
		Truncated: truncated,
		Lines:     out,
		Note:      "last " + windowNote(window) + " of the live app log",
	}
}

func windowNote(window int) string {
	if window >= 1024 {
		return itoaKb(window/1024) + " KiB"
	}
	return itoaKb(window) + " bytes"
}

func itoaKb(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

// sanitizeLogTail strips control characters (except LF and TAB) so a
// corrupted log line can never inject markup or ANSI sequences into
// the web surface.
func sanitizeLogTail(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return '?'
		}
		return r
	}, s)
}
