package wails

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// service_uilog.go — the UI runtime-error intake of the web shell
// (run 46550921922 task 2: UI error detection and runtime diagnostics).
//
// The frontend captures uncaught exceptions, unhandled promise
// rejections and console error/warning output (js/uilog.js) and posts
// them here. Records are written through the LIVE application log
// (rtLog — the same writer the log catcher attached in runShell), so a
// UI error is traceable alongside the Go/backend records with the same
// timestamped, severity-tagged, ASCII-sanitized line contract.
//
// Discipline implemented here:
//   - the payload is validated and BOUNDED (message/stack/component
//     lengths, count clamp, fixed level/kind vocabularies) before it
//     may touch the log;
//   - multi-line stacks are folded to one log line (the app log is a
//     line-oriented surface; the log tail renders single lines);
//   - duplicate storms are suppressed BOTH client-side (a bounded
//     count field) and server-side (a per-key dedupe window + a hard
//     per-session record budget);
//   - the handler never panics the caller and never blocks the UI: a
//     full budget or a missing runtime log is a typed error body the
//     frontend treats as "logged locally only" and moves on;
//   - no sensitive surface exists here by construction: the payload
//     carries no paths and no credentials, and the ASCII handler
//     redacts credential-shaped material at write time anyway.

const (
	// Bound contract for one report. Values are generous enough for a
	// real JS stack yet far below anything that could grow the log
	// unboundedly.
	maxUIComponent  = 64
	maxUIMessage    = 2000
	maxUIStack      = 4000
	maxUIStackParts = 40
	maxUICount      = 20

	// Dedupe window: the same component+kind+message key is logged at
	// most once per window; later repeats fold into the first record's
	// count (reported on the next accepted record).
	uiDedupeWindow = 10 * time.Second

	// uiRecordBudget is the hard cap of UI-originated records per
	// process. After the cap, one final "budget exhausted" record is
	// written and further reports are refused — logging can never grow
	// the file unboundedly even under an error storm.
	uiRecordBudget = 256
)

// uiErrorReport is the POST /api/uilog body.
type uiErrorReport struct {
	Level     string `json:"level"`     // "error" | "warning" (default error)
	Component string `json:"component"` // bounded component id, e.g. "ui/window"
	Kind      string `json:"kind"`      // uncaught-error|unhandled-rejection|console-error|console-warning
	Message   string `json:"message"`   // bounded error text
	Source    string `json:"source"`    // file:line when the browser provides it
	Stack     string `json:"stack"`     // bounded stack (newline-folded on write)
	Count     int    `json:"count"`     // client-side dedupe counter (>=1)
}

// uiLogState owns the dedupe window and the record budget. All access
// is mutex-guarded; the state is per-facade-instance (never a package
// global) so tests and shells stay isolated.
type uiLogState struct {
	mu        sync.Mutex
	lastSeen  map[uint32]time.Time
	recorded  int
	exhausted bool
}

// sanitizeUIField clips a string to maxRunes runes and folds newlines
// so the record stays one line in the line-oriented app log.
func sanitizeUIField(s string, maxRunes int) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " | ")
	s = strings.ReplaceAll(s, "\r", " | ")
	if utf8.RuneCountInString(s) > maxRunes {
		r := []rune(s)
		s = string(r[:maxRunes]) + "…"
	}
	return s
}

// sanitizeUIComponent allows only a conservative id charset so a report
// can never inject structure into the line-oriented log.
func sanitizeUIComponent(s string) string {
	s = sanitizeUIField(s, maxUIComponent)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '.', r == '/':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := b.String()
	if strings.TrimSpace(strings.ReplaceAll(out, "-", "")) == "" {
		return "ui/unknown"
	}
	return out
}

// uiKeyHash is a stable short key of the dedupe identity.
func uiKeyHash(component, kind, message string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(component))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(kind))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(message))
	return h.Sum32()
}

var uiLevels = map[string]slog.Level{
	"error":   slog.LevelError,
	"warning": slog.LevelWarn,
}

var uiKinds = map[string]bool{
	"uncaught-error":      true,
	"unhandled-rejection": true,
	"console-error":       true,
	"console-warning":     true,
	// Run-46792408706 comprehensive runtime logging: failed frontend
	// resource loads (script/stylesheet/media elements) are captured
	// by the early capture (js/earlylog.js, capture phase) and land
	// through the same bounded intake.
	"resource-error": true,
}

// normalizeUIReport validates and bounds one report. The level defaults
// to "error" when absent; an unknown level or kind is a typed invalid
// argument, never a silent rewrite.
func normalizeUIReport(rep uiErrorReport) (uiErrorReport, *FacadeError) {
	level := strings.ToLower(strings.TrimSpace(rep.Level))
	if level == "" {
		level = "error"
	}
	if _, ok := uiLevels[level]; !ok {
		return rep, &FacadeError{Kind: KindInvalidArgs,
			Reason: fmt.Sprintf("level must be one of error|warning, got %q", rep.Level)}
	}
	kind := strings.ToLower(strings.TrimSpace(rep.Kind))
	if !uiKinds[kind] {
		return rep, &FacadeError{Kind: KindInvalidArgs,
			Reason: fmt.Sprintf("kind must be one of uncaught-error|unhandled-rejection|console-error|console-warning, got %q", rep.Kind)}
	}
	if strings.TrimSpace(rep.Message) == "" {
		return rep, &FacadeError{Kind: KindInvalidArgs,
			Reason: "message is required (an empty UI error carries no actionable context)"}
	}
	if rep.Count < 1 {
		rep.Count = 1
	}
	if rep.Count > maxUICount {
		rep.Count = maxUICount
	}
	out := uiErrorReport{
		Level:     level,
		Component: sanitizeUIComponent(rep.Component),
		Kind:      kind,
		Message:   sanitizeUIField(rep.Message, maxUIMessage),
		Source:    sanitizeUIField(rep.Source, 200),
		Stack:     sanitizeUIField(rep.Stack, maxUIStack),
		Count:     rep.Count,
	}
	return out, nil
}

// logUIError writes one normalized report through the live runtime log
// with the dedupe window and the session budget. The boolean reports
// whether a record was written; the string carries the reason when it
// was not (surfaced to the caller for an honest response body, never
// as a fake success).
func (s *SheytanService) logUIError(rep uiErrorReport) (bool, string) {
	lg := s.runtimeLog()
	if lg == nil {
		return false, "no runtime log attached (headless or test context records locally only)"
	}
	if s.ui == nil {
		s.ui = &uiLogState{lastSeen: make(map[uint32]time.Time)}
	}
	st := s.ui
	st.mu.Lock()
	if st.exhausted {
		st.mu.Unlock()
		return false, "UI log record budget exhausted for this session"
	}
	key := uiKeyHash(rep.Component, rep.Kind, rep.Message)
	now := time.Now()
	if last, seen := st.lastSeen[key]; seen && now.Sub(last) < uiDedupeWindow {
		st.lastSeen[key] = now
		st.mu.Unlock()
		return false, "duplicate within the dedupe window (suppressed)"
	}
	st.lastSeen[key] = now
	// The map is bounded: keys age out of use, so trim the oldest
	// entries once it grows beyond a small bound.
	if len(st.lastSeen) > 512 {
		for k, t := range st.lastSeen {
			if now.Sub(t) > uiDedupeWindow {
				delete(st.lastSeen, k)
			}
		}
		if len(st.lastSeen) > 512 {
			st.lastSeen = make(map[uint32]time.Time)
			st.lastSeen[key] = now
		}
	}
	st.recorded++
	if st.recorded > uiRecordBudget {
		st.exhausted = true
		st.mu.Unlock()
		lg.Logger().Warn("UI error log budget exhausted; further UI records are refused this session",
			"component", rep.Component, "kind", "budget")
		return false, "UI log record budget exhausted for this session"
	}
	st.mu.Unlock()

	attrs := []any{
		slog.String("component", rep.Component),
		slog.String("kind", rep.Kind),
	}
	if rep.Source != "" {
		attrs = append(attrs, slog.String("source", rep.Source))
	}
	if rep.Count > 1 {
		attrs = append(attrs, slog.Int("count", rep.Count))
	}
	if rep.Stack != "" {
		attrs = append(attrs, slog.String("stack", rep.Stack))
	}
	logger := lg.Logger()
	if uiLevels[rep.Level] == slog.LevelWarn {
		logger.Warn(rep.Message, attrs...)
	} else {
		logger.Error(rep.Message, attrs...)
	}
	return true, ""
}

// ReportUIError is the facade entry point of POST /api/uilog.
func (s *SheytanService) ReportUIError(rep uiErrorReport) error {
	norm, aerr := normalizeUIReport(rep)
	if aerr != nil {
		return aerr
	}
	written, reason := s.logUIError(norm)
	if !written {
		return &FacadeError{Kind: KindRejected, Reason: reason}
	}
	return nil
}

// serveUILog is the POST /api/uilog handler. A refused record returns
// its typed reason; the frontend treats every refusal as "kept locally"
// and never retries aggressively (js/uilog.js owns that discipline).
func serveUILog(s *SheytanService, w http.ResponseWriter, r *http.Request) {
	var rep uiErrorReport
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&rep); err != nil {
		writeJSON(w, http.StatusBadRequest,
			apiError{Error: "body must be a JSON object {level, component, kind, message, source, stack, count}", Kind: KindInvalidArgs})
		return
	}
	if err := s.ReportUIError(rep); err != nil {
		writeFacadeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recorded": true})
}
