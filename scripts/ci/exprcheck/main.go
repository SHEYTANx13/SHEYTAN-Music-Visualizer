// Command exprcheck checks GitHub Actions `if:` expression syntax —
// the pure-Go replacement for scripts/ci/tests/expression_syntax_check.py
// (run-50138503001 pure-Go CI migration completion).
//
// Contract (run 44449832903 repair): GitHub Actions accepts an `if:`
// condition either as a bare expression (`if: always()`) or in the
// exact braced form (`if: ${{ expression }}`). The malformed
// single-brace form (`if: ${ always() && !cancelled() }`) parses as
// YAML but fails the whole workflow file at expression-evaluation
// time, so no job runs.
//
// Modes:
//
//	exprcheck --scan FILE      scan every `if:` value in FILE, print
//	                           VIOLATION/PARSE-ERROR lines, exit 1 on any
//	                           violation, 0 otherwise.
//	exprcheck --check-value    read condition values from stdin (one per
//	                           line); exit 0 when every line is VALID,
//	                           exit 1 when any line is malformed.
//	exprcheck --job-if FILE JOB
//	                           print the job-level `if:` value of JOB
//	                           (empty string when the job has none).
//
// The python version parsed the document with PyYAML; this tool scans
// the workflow text line-by-line: every line whose value position
// declares an `if:` key is inspected. Both canonical workflows keep
// every `if:` value on one physical line (a multi-line `|`/`>` block
// under an `if:` key is reported as a structural finding rather than
// silently skipped). Comments and non-`if:` keys are never inspected.
//
// Validation rules for a condition value (string only):
//
//	R1. No `${` that is not immediately followed by `{` (malformed
//	    single-brace form).
//	R2. Every `${{` opening has a matching `}}` closing in the same
//	    value (balanced braces).
//
// Standard library only. Exit codes: 0 clean, 1 violations found (or
// --scan file problems), 2 usage error, 3 --job-if lookup failure.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	openMark  = "${{"
	closeMark = "}}"
)

// checkValue returns a violation description for a condition value, or
// "" when the value is valid.
func checkValue(value string) string {
	if idx := strings.Index(value, "${"); idx >= 0 && !strings.HasPrefix(value[idx:], openMark) {
		return fmt.Sprintf("malformed single-brace expression (found `${` not `${{`): %q", value)
	}
	opens := strings.Count(value, openMark)
	closes := strings.Count(value, closeMark)
	if opens != closes {
		return fmt.Sprintf("unbalanced expression braces (open_count=%d, close_count=%d): %q", opens, closes, value)
	}
	return ""
}

// stripKeyPrefix removes leading indentation and an optional `- ` list
// marker so `if:` value lines are recognized at any nesting depth.
func stripKeyPrefix(raw string) string {
	trimmed := strings.TrimLeft(raw, " \t")
	trimmed = strings.TrimPrefix(trimmed, "- ")
	return strings.TrimLeft(trimmed, " \t")
}

type ifLine struct {
	Line  int
	Value string
}

// ifValues yields every `if:` value line of the workflow text with its
// 1-based line number.
func ifValues(text string) []ifLine {
	var out []ifLine
	for i, raw := range strings.Split(text, "\n") {
		trimmed := stripKeyPrefix(raw)
		if !strings.HasPrefix(trimmed, "if:") {
			continue
		}
		out = append(out, ifLine{Line: i + 1, Value: strings.TrimSpace(strings.TrimPrefix(trimmed, "if:"))})
	}
	return out
}

// jobIf extracts the job-level `if:` value of job from the workflow
// text. Job keys are top-level mapping entries at exactly two-space
// indentation ("  build-linux:"); the job's `if:` is the first `if:`
// line before the next top-level key (or EOF). found=false when the
// job does not exist.
func jobIf(text, job string) (value string, found bool) {
	jobKey := "  " + job + ":"
	inJob := false
	for _, raw := range strings.Split(text, "\n") {
		if !inJob {
			if raw == jobKey {
				inJob = true
			}
			continue
		}
		// A new top-level key (two-space indent, "name:" form) ends the
		// job mapping. Comments and blank lines never do.
		if raw != "" && !strings.HasPrefix(raw, "#") && strings.HasSuffix(raw, ":") && strings.HasPrefix(raw, "  ") && !strings.HasPrefix(raw, "   ") {
			break
		}
		trimmed := stripKeyPrefix(raw)
		if strings.HasPrefix(trimmed, "if:") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "if:")), true
		}
	}
	return "", inJob
}

func run(argv []string, stdin io.Reader, stdout, stderr io.Writer) int {
	mode := ""
	file := ""
	job := ""
	for i := 0; i < len(argv); i++ {
		switch argv[i] {
		case "--scan":
			mode = "scan"
			if i+1 < len(argv) {
				i++
				file = argv[i]
			}
		case "--check-value":
			mode = "check-value"
		case "--job-if":
			mode = "job-if"
			if i+2 < len(argv) {
				file = argv[i+1]
				job = argv[i+2]
				i += 2
			}
		default:
			fmt.Fprintln(stderr, "usage: exprcheck --scan FILE | --check-value | --job-if FILE JOB")
			return 2
		}
	}
	switch mode {
	case "scan":
		if file == "" {
			fmt.Fprintln(stderr, "usage: exprcheck --scan FILE | --check-value | --job-if FILE JOB")
			return 2
		}
		return scanFile(file, stdout, stderr)
	case "check-value":
		bad := 0
		sc := bufio.NewScanner(stdin)
		for sc.Scan() {
			if problem := checkValue(sc.Text()); problem != "" {
				fmt.Fprintf(stderr, "INVALID: %s\n", problem)
				bad++
			}
		}
		if bad > 0 {
			return 1
		}
		return 0
	case "job-if":
		if file == "" || job == "" {
			fmt.Fprintln(stderr, "usage: exprcheck --job-if FILE JOB")
			return 2
		}
		data, err := os.ReadFile(file)
		if err != nil {
			fmt.Fprintf(stderr, "PARSE-ERROR %s: %v\n", file, err)
			return 3
		}
		value, found := jobIf(string(data), job)
		if !found {
			fmt.Fprintf(stderr, "job %q not found in %s\n", job, file)
			return 3
		}
		fmt.Fprintln(stdout, value)
		return 0
	default:
		fmt.Fprintln(stderr, "usage: exprcheck --scan FILE | --check-value | --job-if FILE JOB")
		return 2
	}
}

func scanFile(path string, stdout io.Writer, stderr io.Writer) int {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(stdout, "PARSE-ERROR %s: %v\n", path, err)
		return 1
	}
	text := string(data)
	if !strings.Contains(text, "\njobs:") {
		fmt.Fprintf(stdout, "PARSE-ERROR %s: no jobs mapping\n", path)
		return 1
	}
	violations := 0
	for _, l := range ifValues(text) {
		if strings.HasPrefix(l.Value, "|") || strings.HasPrefix(l.Value, ">") {
			fmt.Fprintf(stdout, "VIOLATION %s at line %d: block-scalar `if:` value is not supported by this scanner (keep conditions on one line)\n", path, l.Line)
			violations++
			continue
		}
		if problem := checkValue(l.Value); problem != "" {
			fmt.Fprintf(stdout, "VIOLATION %s at line %d: %s\n", path, l.Line, problem)
			violations++
		}
	}
	if violations > 0 {
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
