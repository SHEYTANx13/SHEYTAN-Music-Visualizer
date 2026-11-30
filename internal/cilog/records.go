package cilog

// records.go — the strict warning/error record model of the FINAL
// consolidated diagnostics artifact (contract: warning/error-only
// records, stable parseable schema, byte-level ASCII/LF rules).
//
// The final artifact contains ONLY lines with these prefixes:
//
//      WARNING|...
//      ERROR|...
//
// in the fixed field order
//
//      <SEVERITY>|platform=<p>|job=<j>|step=<s>|gate=<g>|command=<c>|
//      exit=<n>|tool=<t>|file=<f>|line=<n>|column=<n>|source=<s>|
//      hint=<h>|message=<m>
//
// Fields that are genuinely unavailable are omitted. The source field
// is always emitted: EXACT (file+line+column reported by the tool),
// FILE_AND_LINE (file+line only; a column is never invented), or
// NOT_PROVIDED_BY_TOOL. hint= is emitted only when the diagnostic
// matches a known root-cause pattern (hints.go): it carries the next
// action so triage does not re-derive it from the message text
// (run-45042834042 format upgrade). Two distinct failures that mention
// the same file stay distinct (the normalized message is part of the
// dedupe key); identical records collapse deterministically.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Severity of one diagnostic record.
type Severity string

const (
	SevError   Severity = "ERROR"
	SevWarning Severity = "WARNING"
)

// Source-location provenance values.
const (
	SourceExact       = "EXACT"
	SourceFileLine    = "FILE_AND_LINE"
	SourceNotProvided = "NOT_PROVIDED_BY_TOOL"
)

// Record is one warning or error diagnostic with full provenance.
type Record struct {
	Severity Severity
	Platform string
	Job      string
	Step     string
	Gate     string
	Command  string
	// ExitCode is the recorded process exit code; -1 = unavailable.
	ExitCode int
	Tool     string
	File     string
	Line     int // 0 = not reported
	Column   int // 0 = not reported (never invented)
	// Source is SourceExact, SourceFileLine or SourceNotProvided.
	Source string
	// Hint is the known-root-cause next action (hints.go); empty = none.
	Hint    string
	Message string
}

// MaxMessageBytes bounds one record's message (kept concise per
// contract; the full text stays in the GitHub job logs).
const MaxMessageBytes = 512

// maxReportBytes is the 256 KiB target ceiling of the final artifact.
const maxReportBytes = 256 * 1024

// Line renders the record in the fixed schema. Deterministic; message
// is already single-line ASCII by construction, but Line() re-enforces
// the invariants defensively.
func (r Record) SchemaLine() string {
	var b strings.Builder
	if r.Severity == SevWarning {
		b.WriteString("WARNING|")
	} else {
		b.WriteString("ERROR|")
	}
	add := func(k, v string) {
		if v == "" {
			return // genuinely unavailable fields are omitted
		}
		b.WriteString(k)
		b.WriteString("=")
		b.WriteString(v)
		b.WriteString("|")
	}
	add("platform", asciiField(r.Platform))
	add("job", asciiField(r.Job))
	add("step", asciiField(r.Step))
	add("gate", asciiField(r.Gate))
	add("command", asciiField(r.Command))
	if r.ExitCode >= 0 {
		add("exit", strconv.Itoa(r.ExitCode))
	}
	add("tool", asciiField(r.Tool))
	add("file", asciiField(r.File))
	if r.Line > 0 {
		add("line", strconv.Itoa(r.Line))
	}
	if r.Column > 0 && r.Line > 0 {
		add("column", strconv.Itoa(r.Column))
	}
	if r.Source == "" {
		r.Source = SourceNotProvided
	}
	add("source", r.Source)
	if r.Hint == "" {
		r.Hint = hintFor(r.Tool, r.Message)
	}
	if r.Hint != "" {
		add("hint", asciiField(r.Hint))
	}
	msg := singleLineMessage(r.Message)
	if msg == "" {
		msg = "unspecified diagnostic"
	}
	b.WriteString("message=")
	b.WriteString(msg)
	return b.String()
}

// asciiField forces a field value through the printable-ASCII, no-
// separator contract ('|' and '=' inside values become '/'), tabs
// become spaces, runs of '=' and '-' clamp, non-ASCII becomes '?'.
func asciiField(v string) string {
	if v == "" {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == '|' || c == '=':
			b.WriteByte('/')
		case c == '\t' || c == '\r' || c == '\n':
			b.WriteByte(' ')
		case c >= 0x20 && c <= 0x7E:
			b.WriteByte(c)
		default:
			b.WriteByte('?') // non-ASCII / control bytes
		}
	}
	s := b.String()
	s = clampEqDash(s)
	return s
}

// clampEqDash clamps runs of '=' or '-' longer than two.
func clampEqDash(s string) string {
	var b strings.Builder
	run := 0
	var prev byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == prev && (c == '=' || c == '-') {
			run++
			if run >= 3 {
				continue
			}
		} else {
			run = 1
			prev = c
		}
		b.WriteByte(c)
	}
	return b.String()
}

// singleLineMessage normalizes a message: single line, tabs/CR/NEL
// become spaces, collapsed whitespace runs, bounded length.
func singleLineMessage(m string) string {
	var b strings.Builder
	space := false
	for i := 0; i < len(m); i++ {
		c := m[i]
		switch {
		case c == '\t' || c == '\r' || c == '\n' || c == 0x0B || c == 0x0C:
			space = true
		case c >= 0x20 && c <= 0x7E:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteByte(c)
		default:
			b.WriteByte('?') // non-ASCII degrades, by contract
			space = false
		}
	}
	out := b.String()
	// Clamp separator runs (=== ---) defensively.
	out = clampEqDash(out)
	if len(out) > MaxMessageBytes {
		out = out[:MaxMessageBytes-3] + "..."
	}
	return out
}

// ---------------------------------------------------------------------------
// Diagnostic extraction
// ---------------------------------------------------------------------------

var (
	// Go compiler/test/vet: path.go:LINE:COL: severity: text
	reGoDiag = regexp.MustCompile(`^(\S{1,512}?\.go):([0-9]+):([0-9]+): (error|warning|note): (.+)$`)
	// Generic compilers/linkers (gcc/clang/MSVC/kotlinc/swiftc): file:LINE:COL: severity: text
	reGenericDiag = regexp.MustCompile(`^(\S{1,512}?):([0-9]+):([0-9]+): (?:fatal |)(error|warning): (.+)$`)
	// Go tools without a column (vet, some linker forms): path.go:LINE: text
	reGoLineOnly = regexp.MustCompile(`^(\S{1,512}?\.go):([0-9]+): (.+)$`)
	// GitHub workflow annotations. Raw API job logs prefix annotation
	// lines with a timestamp; both bare and timestamp-prefixed forms
	// are recognized and the wrapper syntax never reaches the record
	// message. The file/line/col/endLine/endColumn/title properties
	// are captured separately and become structured location fields
	// (run-45042834042 format upgrade).
	reAnnotation  = regexp.MustCompile(`^(?:[0-9TZ:.\-]+ )?::(error|warning)(?:(?: |::)(.*))?$`)
	reWorkflowCmd = regexp.MustCompile(`^(?:[0-9TZ:.\-]+ )?##\[(error|warning)\]\s*(.*)$`)
	// Compiler positions WITHOUT a severity token (go build prints
	// errors as path:LINE:COL: text; gcc/clang use the same shape).
	reGoPosNoSev      = regexp.MustCompile(`^(\S{1,512}?\.go):([0-9]{1,6}):([0-9]{1,6}): (.+)$`)
	reGenericPosNoSev = regexp.MustCompile(`^(\S{1,512}?):([0-9]{1,6}):([0-9]{1,6}): (.+)$`)
	// Plain severity prefixes.
	rePlainError   = regexp.MustCompile(`(?i)^error:\s*(.+)$`)
	rePlainWarning = regexp.MustCompile(`(?i)^warning:\s*(.+)$`)
	// Go test failures.
	reGoTestFail = regexp.MustCompile(`^--- FAIL: (\S+)(?: \((\d+\.\d+)s\))?$`)
	// RUN 46404135604 repair: the capture-time ASCII contract clamps runs
	// of three or more dashes to two (no "---" sequence survives into any
	// captured log, by design), so go test's per-test failure lines arrive
	// as "-- FAIL: TestName (0.42s)" and the raw form above is dead code
	// for captured gate output. The hosted Windows go-test failure of run
	// 46404135604 (internal/perfmon) therefore carried ONLY the
	// package-level FAIL record - the failing TEST name was structurally
	// invisible in every record and finding. The clamped form is added:
	// "-- FAIL:" cannot arise any other way (the clamp is lossy, one-way,
	// and go test is the only producer of this exact shape).
	reGoTestFailClamped = regexp.MustCompile(`^-- FAIL: (\S+)(?: \((\d+\.\d+)s\))?$`)
	reGoPkgFail         = regexp.MustCompile(`^FAIL[ \t]+(\S+?)[ \t]+\[build failed\]`)
	reGoPkgFail2        = regexp.MustCompile(`^FAIL[ \t]+(\S+?)[ \t]+([0-9.]+s)`)
	// RUN 45532045379 repair (no exit 1 without a specific
	// explanation): linker diagnostics carry no severity token and no
	// file position. The Go internal linker prints "link: duplicated
	// definition of symbol X" / clang prints "Undefined symbols for
	// architecture arm64:"; the goffi stub resolution failure prints
	// "stub_name: unhandled relocation for symbol (...)". These exact
	// classes hid the hosted build failures from the consolidated log
	// (run 45455106994 build-macos, run 45532045379 build-macos).
	reLinkerDiag = regexp.MustCompile(`(?i)^(?:link: )?(?:duplicated? definition of symbol|undefined symbols? for|duplicate symbol)`)
	reRelocDiag  = regexp.MustCompile(`^\S{1,512}?: unhandled relocation for \S{1,512}?(?: |$)`)
)

// extractDiag parses one raw log line into a Record when it carries an
// actual diagnostic. The returned Record has Job/Step left empty (the
// caller fills provenance); ok=false when the line is not a diagnostic
// (documentation text, echoed source, shell chatter).
func extractDiag(line string) (Record, bool) {
	trim := strings.TrimRight(line, " \t\r")
	if m := reGoDiag.FindStringSubmatch(trim); m != nil {
		return toolRecord("go-compiler", m[1], m[2], m[3], m[4], m[5]), true
	}
	if m := reGenericDiag.FindStringSubmatch(trim); m != nil {
		return toolRecord(toolFromPath(m[1]), m[1], m[2], m[3], m[4], m[5]), true
	}
	if m := reGoLineOnly.FindStringSubmatch(trim); m != nil {
		r := toolRecord("go-tool", m[1], m[2], "", "", m[3])
		return r, true
	}
	if m := reAnnotation.FindStringSubmatch(trim); m != nil {
		sev := SevError
		if m[1] == "warning" {
			sev = SevWarning
		}
		r := Record{Severity: sev, Tool: "github-annotation", ExitCode: -1, Source: SourceNotProvided}
		// Standard shape: ::<level> properties ::<message>. Lines that
		// merely START with ::error/::warning (no closing '::') are kept
		// too: the whole remainder is the message (a lost diagnostic is
		// worse than an unparsed one).
		rest := m[2]
		if i := strings.Index(rest, "::"); i >= 0 && strings.Contains(rest[:i], "=") {
			r.Message = rest[i+2:]
			applyAnnotationProps(&r, rest[:i])
		} else {
			r.Message = rest
			applyEmbeddedPosition(&r)
		}
		return r, true
	}
	if m := reWorkflowCmd.FindStringSubmatch(trim); m != nil {
		sev := SevError
		if m[1] == "warning" {
			sev = SevWarning
		}
		r := Record{Severity: sev, Tool: "github-workflow-command", ExitCode: -1, Source: SourceNotProvided, Message: m[2]}
		applyEmbeddedPosition(&r)
		return r, true
	}
	if m := reGoTestFail.FindStringSubmatch(trim); m != nil {
		return Record{Severity: SevError, Tool: "go-test", ExitCode: -1, Source: SourceNotProvided, Message: "test failure: " + m[1]}, true
	}
	if m := reGoTestFailClamped.FindStringSubmatch(trim); m != nil {
		return Record{Severity: SevError, Tool: "go-test", ExitCode: -1, Source: SourceNotProvided, Message: "test failure: " + m[1]}, true
	}
	if m := reGoPkgFail.FindStringSubmatch(trim); m != nil {
		return Record{Severity: SevError, Tool: "go-test", ExitCode: -1, Source: SourceNotProvided, Message: "package build failed: " + m[1]}, true
	}
	if m := reGoPkgFail2.FindStringSubmatch(trim); m != nil {
		return Record{Severity: SevError, Tool: "go-test", ExitCode: -1, Source: SourceNotProvided, Message: "package failed: " + m[1]}, true
	}
	// RUN 45532045379 repair: compiler positions WITHOUT a severity
	// token (go build prints "path:LINE:COL: text"; vet and clang
	// print the same shape) were invisible to this extractor - every
	// gate failure they caused was an unexplained exit code in the
	// consolidated log. The extraction stays conservative: a URL can
	// never be a position, and the generic (non-.go) form is accepted
	// only for known compiler-source extensions so ordinary text like
	// "12:30: meeting" stays non-diagnostic.
	if m := reRelocDiag.FindStringSubmatch(trim); m != nil {
		return Record{Severity: SevError, Tool: "go-linker", ExitCode: -1, Source: SourceNotProvided, Message: singleLineMessage(trim)}, true
	}
	if m := reLinkerDiag.FindStringSubmatch(trim); m != nil {
		return Record{Severity: SevError, Tool: "go-linker", ExitCode: -1, Source: SourceNotProvided, Message: singleLineMessage(trim)}, true
	}
	if m := reGoPosNoSev.FindStringSubmatch(trim); m != nil && !strings.Contains(m[1], "://") {
		return toolRecord("go-compiler", m[1], m[2], m[3], "error", m[4]), true
	}
	if m := reGenericPosNoSev.FindStringSubmatch(trim); m != nil && !strings.Contains(m[1], "://") && strings.Contains(m[1], ".") && isCompilerSourceExt(m[1]) {
		return toolRecord(toolFromPath(m[1]), m[1], m[2], m[3], "error", m[4]), true
	}
	if m := rePlainError.FindStringSubmatch(trim); m != nil {
		r := Record{Severity: SevError, Tool: "generic", ExitCode: -1, Source: SourceNotProvided, Message: m[1]}
		applyEmbeddedPosition(&r)
		return r, true
	}
	if m := rePlainWarning.FindStringSubmatch(trim); m != nil {
		r := Record{Severity: SevWarning, Tool: "generic", ExitCode: -1, Source: SourceNotProvided, Message: m[1]}
		applyEmbeddedPosition(&r)
		return r, true
	}
	return Record{}, false
}

// toolRecord builds a location-carrying Record. A column is kept ONLY
// when the tool reported one; a line-only report never invents one.
func toolRecord(tool, file, lineS, colS, severity, message string) Record {
	line, _ := strconv.Atoi(lineS)
	col := 0
	if colS != "" {
		col, _ = strconv.Atoi(colS)
	}
	sev := SevError
	if severity == "warning" {
		sev = SevWarning
	}
	r := Record{
		Severity: sev,
		Tool:     tool,
		ExitCode: -1, // the diagnostic line carries no process exit code
		File:     file,
		Line:     line,
		Source:   SourceFileLine,
		Message:  message,
	}
	if col > 0 {
		r.Column = col
		r.Source = SourceExact
	}
	return r
}

// toolFromPath guesses the tool family from a diagnostic file path.
func toolFromPath(path string) string {
	p := strings.ToLower(path)
	switch {
	case strings.HasSuffix(p, ".go"):
		return "go-compiler"
	case strings.HasSuffix(p, ".ps1"):
		return "powershell"
	case strings.HasSuffix(p, ".sh") || strings.HasSuffix(p, ".bash"):
		return "shell"
	case strings.HasSuffix(p, ".kt") || strings.HasSuffix(p, ".kts") || strings.HasSuffix(p, ".gradle"):
		return "gradle-kotlin"
	case strings.HasSuffix(p, ".swift"):
		return "xcode-swift"
	case strings.HasSuffix(p, ".m") || strings.HasSuffix(p, ".mm"):
		return "clang-objective-c"
	case strings.HasSuffix(p, ".rs"):
		return "rustc"
	case strings.HasSuffix(p, ".c") || strings.HasSuffix(p, ".h") || strings.HasSuffix(p, ".cpp") || strings.HasSuffix(p, ".hpp"):
		return "c-compiler"
	case strings.HasSuffix(p, ".yml") || strings.HasSuffix(p, ".yaml"):
		return "actionlint"
	default:
		return "generic-compiler"
	}
}

// isCompilerSourceExt reports whether a path carries a known compiler
// source extension (the conservative whitelist for the no-severity
// generic-position extraction; .go is handled by the dedicated Go rule).
func isCompilerSourceExt(path string) bool {
	p := strings.ToLower(path)
	for _, ext := range []string{
		".c", ".h", ".cpp", ".hpp", ".cc", ".cxx", ".m", ".mm",
		".rs", ".swift", ".kt", ".kts", ".s", ".asm", ".zig",
	} {
		if strings.HasSuffix(p, ext) {
			return true
		}
	}
	return false
}

// applyAnnotationProps parses GitHub annotation properties
// (file=,line=,col=,endLine=,endColumn=,title=) into structured
// location fields. When no usable properties are present the message
// itself is probed for an embedded compiler position instead.
func applyAnnotationProps(r *Record, props string) {
	var file string
	line, col := 0, 0
	for _, kv := range strings.Split(props, ",") {
		i := strings.Index(kv, "=")
		if i <= 0 {
			continue
		}
		k, v := kv[:i], kv[i+1:]
		switch k {
		case "file":
			file = v
		case "line":
			line, _ = strconv.Atoi(v)
		case "col":
			col, _ = strconv.Atoi(v)
		}
	}
	if file == "" || line <= 0 {
		applyEmbeddedPosition(r)
		return
	}
	r.File = file
	r.Line = line
	r.Source = SourceFileLine
	if col > 0 {
		r.Column = col
		r.Source = SourceExact
	}
}

// applyEmbeddedPosition extracts an embedded compiler position
// (path.go:LINE:COL: text / path:LINE:COL: text / path.go:LINE: text)
// from the record message into structured fields (run-45042834042:
// the Go compile error surfaced only as raw text with
// source=NOT_PROVIDED_BY_TOOL). URLs are never treated as positions.
func applyEmbeddedPosition(r *Record) {
	if r.File != "" {
		return // already located (annotation properties)
	}
	m := reGoPosNoSev.FindStringSubmatch(r.Message)
	if m == nil {
		m = reGenericPosNoSev.FindStringSubmatch(r.Message)
	}
	if m != nil {
		if strings.Contains(m[1], "://") || !strings.Contains(m[1], ".") {
			return // URL or extension-less token, not a source position
		}
		line, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		r.File = m[1]
		r.Line = line
		r.Source = SourceFileLine
		if col > 0 {
			r.Column = col
			r.Source = SourceExact
		}
		if !strings.HasSuffix(r.Tool, "-compiler") && r.Tool != "go-tool" {
			r.Tool = toolFromPath(m[1])
		}
		r.Message = m[4]
		return
	}
	if m := reGoLineOnly.FindStringSubmatch(r.Message); m != nil {
		line, _ := strconv.Atoi(m[2])
		r.File = m[1]
		r.Line = line
		r.Source = SourceFileLine
		r.Message = m[3]
	}
}

// platformForJob derives the platform tag from a declared job name.
func platformForJob(job string) string {
	l := strings.ToLower(job)
	switch {
	case strings.Contains(l, "windows"):
		return "windows-x64"
	case strings.Contains(l, "macos") || strings.Contains(l, "darwin"):
		return "macos-arm64"
	case strings.Contains(l, "android"):
		return "android-arm64"
	case strings.Contains(l, "codeql") || strings.Contains(l, "analyze"):
		return "codeql"
	case strings.Contains(l, "linux"):
		return "linux-x64"
	case strings.Contains(l, "publish"):
		return "publication"
	case strings.Contains(l, "collect") || strings.Contains(l, "log"):
		return "diagnostics"
	case strings.Contains(l, "preflight"):
		return "preflight"
	case strings.Contains(l, "verdict"):
		return "verdict"
	default:
		return "unknown"
	}
}

// ---------------------------------------------------------------------------
// Deduplication and ordering
// ---------------------------------------------------------------------------

// dedupeKey is the stable identity of one diagnostic record.
func (r Record) dedupeKey() string {
	return strings.Join([]string{
		string(r.Severity),
		r.Platform, r.Job, r.Step, r.Gate, r.Command,
		strconv.Itoa(r.ExitCode),
		r.Tool, r.File, strconv.Itoa(r.Line), strconv.Itoa(r.Column),
		normalizeForDedupe(r.Message),
	}, "\x1f")
}

func normalizeForDedupe(m string) string {
	return strings.Join(strings.FieldsFunc(singleLineMessage(m), func(r rune) bool { return r == ' ' }), " ")
}

// DedupeRecords collapses identical records deterministically: the
// first occurrence wins, later provenance does not create duplicates.
// Distinct messages that mention the same file remain distinct.
func DedupeRecords(in []Record) []Record {
	seen := map[string]bool{}
	out := make([]Record, 0, len(in))
	for _, r := range in {
		k := r.dedupeKey()
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, r)
	}
	return out
}

// SortRecords orders records deterministically: ERROR before WARNING,
// then platform, job, step, gate, tool, file, line, column, message.
func SortRecords(rs []Record) {
	sort.SliceStable(rs, func(i, k int) bool {
		a, b := rs[i], rs[k]
		if a.Severity != b.Severity {
			return a.Severity == SevError
		}
		for _, pair := range [][2]string{
			{a.Platform, b.Platform}, {a.Job, b.Job}, {a.Step, b.Step},
			{a.Gate, b.Gate}, {a.Tool, b.Tool}, {a.File, b.File},
		} {
			if pair[0] != pair[1] {
				return pair[0] < pair[1]
			}
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		return a.Message < b.Message
	})
}

// RenderRecords joins records into the final artifact body (one line
// each, LF-terminated).
func RenderRecords(rs []Record) []byte {
	var b strings.Builder
	for _, r := range rs {
		b.WriteString(r.SchemaLine())
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// CapRecords applies the 256 KiB contract: after deduplication the
// distinct record set must fit; when it cannot, the caller fails the
// collector closed with ErrReportCap (no silent truncation, no raw-log
// workaround). overCap reports the post-dedup byte size.
func CapRecords(rs []Record) (errRecord *Record, overCap bool, size int) {
	size = len(RenderRecords(rs))
	if size <= maxReportBytes {
		return nil, false, size
	}
	r := Record{
		Severity: SevError,
		Platform: "diagnostics",
		Job:      "collect-logs",
		Step:     "report",
		Gate:     "diagnostics",
		Command:  "ci-log-collector",
		ExitCode: -1,
		Tool:     "ci-log-collector",
		Source:   SourceNotProvided,
		Message: fmt.Sprintf("diagnostic record limit exceeded: deduplicated warning/error records need %d bytes > %d byte ceiling; distinct records are NOT truncated; full details remain in the GitHub Actions job logs",
			size, maxReportBytes),
	}
	return &r, true, size
}
