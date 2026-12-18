// Command jsonfield reads one JSON document from stdin and prints a
// single field — the pure-Go replacement for the former inline
// `python3 -c 'import json,sys; print(...)'` readers in the CI build
// scripts (run-48156893106 pure-Go CI migration).
//
// Modes:
//
//	jsonfield --key observed [--default not-observed]
//	    Print the string value of the key (objects are formatted via
//	    their JSON text); when absent, print --default.
//	jsonfield --bool verified
//	    Print "true"/"false" for the boolean value of the key; when
//	    absent or non-boolean, print "false".
//	jsonfield --path streams.0.codec_name [--default ""]
//	    Navigate a dot-delimited path (numeric segments index arrays);
//	    print the leaf as a string, or --default when absent.
//	jsonfield --len jobs
//	    Print the number of elements of the ARRAY (or object) at the
//	    dot-delimited path as a decimal integer; 0 when the path is
//	    absent or the value is not a collection (run-50205916930
//	    fixture conversion: replaces the python len(...) checks).
//
// Exit codes: 0 on success; 2 on malformed JSON, a usage error or a
// missing --key/--bool. Malformed input fails loudly (exit 2, stderr
// message) because callers pipe through `|| true` / `|| echo default`
// where a silent success would fabricate a value.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func run(argv []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("jsonfield", flag.ContinueOnError)
	fs.SetOutput(stderr)
	key := fs.String("key", "", "object key whose string value is printed")
	boolKey := fs.String("bool", "", "object key whose boolean value is printed true/false")
	path := fs.String("path", "", "dot-delimited path (numeric segments index arrays) whose leaf value is printed")
	lenPath := fs.String("len", "", "dot-delimited path whose ARRAY/OBJECT element count is printed")
	def := fs.String("default", "", "value printed when --key/--path is absent")
	if err := fs.Parse(argv); err != nil {
		fmt.Fprintln(stderr, "usage: jsonfield --key NAME [--default D] | --bool NAME | --path a.b.0 [--default D] | --len a.b < doc.json")
		return 2
	}
	modes := 0
	for _, v := range []*string{key, boolKey, path, lenPath} {
		if *v != "" {
			modes++
		}
	}
	if modes != 1 {
		fmt.Fprintln(stderr, "usage: jsonfield --key NAME [--default D] | --bool NAME | --path a.b.0 [--default D] < doc.json (exactly one mode)")
		return 2
	}
	data, err := io.ReadAll(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "jsonfield: cannot read stdin: %v\n", err)
		return 2
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		fmt.Fprintf(stderr, "jsonfield: malformed JSON document: %v\n", err)
		return 2
	}
	if *boolKey != "" {
		v, ok := doc[*boolKey].(bool)
		if !ok {
			fmt.Fprintln(stdout, "false")
			return 0
		}
		fmt.Fprintf(stdout, "%t\n", v)
		return 0
	}
	if *lenPath != "" {
		v, ok := navigate(doc, strings.Split(*lenPath, "."))
		if !ok {
			fmt.Fprintln(stdout, "0")
			return 0
		}
		switch t := v.(type) {
		case []any:
			fmt.Fprintf(stdout, "%d\n", len(t))
		case map[string]any:
			fmt.Fprintf(stdout, "%d\n", len(t))
		default:
			fmt.Fprintln(stdout, "0")
		}
		return 0
	}
	if *path != "" {
		v, ok := navigate(doc, strings.Split(*path, "."))
		if !ok || v == nil {
			fmt.Fprintln(stdout, *def)
			return 0
		}
		printValue(stdout, stderr, v)
		return 0
	}
	v, ok := doc[*key]
	if !ok || v == nil {
		fmt.Fprintln(stdout, *def)
		return 0
	}
	printValue(stdout, stderr, v)
	return 0
}

// printValue renders a leaf JSON value: strings verbatim, booleans as
// true/false, numbers in a Go float/integer form, anything else as its
// compact JSON text.
func printValue(stdout, stderr io.Writer, v any) {
	switch t := v.(type) {
	case string:
		fmt.Fprintln(stdout, t)
	case bool:
		fmt.Fprintf(stdout, "%t\n", t)
	case float64:
		fmt.Fprintf(stdout, "%s\n", strconv.FormatFloat(t, 'g', -1, 64))
	default:
		b, err := json.Marshal(t)
		if err != nil {
			fmt.Fprintf(stderr, "jsonfield: cannot encode value: %v\n", err)
			os.Exit(2)
		}
		fmt.Fprintln(stdout, string(b))
	}
}

// navigate walks a dot-delimited path through objects and arrays.
func navigate(v any, segments []string) (any, bool) {
	for _, seg := range segments {
		switch node := v.(type) {
		case map[string]any:
			nv, ok := node[seg]
			if !ok {
				return nil, false
			}
			v = nv
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			v = node[idx]
		default:
			return nil, false
		}
	}
	return v, true
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
