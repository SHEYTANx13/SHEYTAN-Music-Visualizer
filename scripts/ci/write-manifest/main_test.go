package main

// write-manifest main_test.go — end-to-end fixtures executing BOTH
// profiles with controlled environment blocks, proving the fail-closed
// classes, the unrecognized-conclusion vocabulary contract, the atomic
// write and the diagnostics block.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func callerEnv() map[string]string {
	return map[string]string{
		"RUN_ATTEMPT":      "7",
		"COMMIT_SHA":       "52CB00BA44EA2F8EEE08E2A9EC41822FE4DD63AB",
		"RUN_ID":           "48156893106",
		"REPO":             "SHEYTANx13/SHEYTAN-Music-Visualizer",
		"REF":              "refs/heads/main",
		"EVENT":            "push",
		"RUNNER_OS_LABEL":  "linux-x64",
		"STARTED_AT":       "2026-12-17T16:42:00Z",
		"RESULT_WINDOWS":   "success",
		"RESULT_LINUX":     "success",
		"RESULT_MACOS":     "success",
		"RESULT_ANDROID":   "success",
		"DOWNLOAD_WINDOWS": "success",
		"DOWNLOAD_LINUX":   "success",
		"DOWNLOAD_MACOS":   "success",
		"DOWNLOAD_ANDROID": "skipped",
	}
}

func runMain(args []string) int {
	os.Args = append([]string{"write-manifest"}, args...)
	defer func() { os.Args = os.Args[:1] }()
	main()
	return 0
}

// runMainExit runs main() capturing os.Exit via a subprocess-free trick:
// since main() calls os.Exit directly on failure, the fail-closed cases
// call the builders directly instead (build*Manifest + validateDocument).
func TestCallerProfileHappyPath(t *testing.T) {
	setEnv(t, callerEnv())
	doc, err := buildCallerManifest()
	if err != nil {
		t.Fatalf("caller manifest build: %v", err)
	}
	payload, _ := json.MarshalIndent(doc, "", "  ")
	if err := validateDocument(payload, "caller"); err != nil {
		t.Fatalf("validation: %v", err)
	}
	if doc.CommitSHA != "52cb00ba44ea2f8eee08e2a9ec41822fe4dd63ab" {
		t.Fatalf("commit sha must be lowercased: %q", doc.CommitSHA)
	}
	if doc.Downloads[3].Outcome != "skipped" {
		t.Fatalf("download outcome verbatim: %+v", doc.Downloads[3])
	}
	if len(doc.Jobs) != 4 {
		t.Fatalf("caller manifest must record exactly the four live jobs, got %d", len(doc.Jobs))
	}
	for _, j := range doc.Jobs {
		if j.Result != "success" || !j.Required || j.Kind != "workflow-job" {
			t.Fatalf("job row drifted: %+v", j)
		}
		if j.ResultRaw != "" || j.ResultNote != "" {
			t.Fatalf("raw fields must stay absent for the known vocabulary: %+v", j)
		}
	}
}

func TestUnrecognizedConclusionClassifiedAsFailure(t *testing.T) {
	env := callerEnv()
	env["RESULT_MACOS"] = "lost-in-quantum-tunnel" // a genuinely unknown conclusion
	setEnv(t, env)
	doc, err := buildCallerManifest()
	if err != nil {
		t.Fatalf("unrecognized conclusion must NOT fail closed: %v", err)
	}
	var macos *jobRow
	for i := range doc.Jobs {
		if doc.Jobs[i].Name == "build-macos" {
			macos = &doc.Jobs[i]
		}
	}
	if macos == nil || macos.Result != "failure" || macos.ResultRaw != "lost-in-quantum-tunnel" ||
		!strings.Contains(macos.ResultNote, "run 45678113841") {
		t.Fatalf("unrecognized conclusion contract violated: %+v", macos)
	}
	payload, _ := json.MarshalIndent(doc, "", "  ")
	if err := validateDocument(payload, "caller"); err != nil {
		t.Fatalf("validated manifest with raw fields failed: %v", err)
	}

	// The KNOWN extended vocabulary (run 45678113841) is recorded
	// verbatim with no raw/note fields.
	setEnv(t, callerEnv())
	t.Setenv("RESULT_MACOS", "abandoned")
	doc, err = buildCallerManifest()
	if err != nil {
		t.Fatalf("abandoned conclusion must be accepted verbatim: %v", err)
	}
	for _, j := range doc.Jobs {
		if j.Name == "build-macos" && (j.Result != "abandoned" || j.ResultRaw != "") {
			t.Fatalf("known conclusion must be verbatim and clean: %+v", j)
		}
	}
}

func TestFailClosedClasses(t *testing.T) {
	base := callerEnv()
	cases := []struct {
		name   string
		mutate func(map[string]string)
	}{
		{"missing attempt", func(m map[string]string) { m["RUN_ATTEMPT"] = "" }},
		{"non-numeric attempt", func(m map[string]string) { m["RUN_ATTEMPT"] = "7x" }},
		{"bad sha", func(m map[string]string) { m["COMMIT_SHA"] = "xyz" }},
		{"uppercase sha rejected", func(m map[string]string) { m["COMMIT_SHA"] = "ZZCB00BA44EA2F8EEE08E2A9EC41822FE4DD63AB" }},
		{"non-numeric run id", func(m map[string]string) { m["RUN_ID"] = "abc" }},
		{"empty result", func(m map[string]string) { m["RESULT_LINUX"] = "" }},
		{"invalid download outcome", func(m map[string]string) { m["DOWNLOAD_MACOS"] = "abandoned" }},
	}
	for _, tc := range cases {
		env := map[string]string{}
		for k, v := range base {
			env[k] = v
		}
		tc.mutate(env)
		setEnv(t, env)
		if _, err := buildCallerManifest(); err == nil {
			t.Fatalf("%s: must fail closed", tc.name)
		}
	}
}

func TestCodeqlProfileAggregate(t *testing.T) {
	setEnv(t, map[string]string{
		"RUN_ATTEMPT": "3", "COMMIT_SHA": strings.Repeat("ab", 32), "RUN_ID": "46121470699",
		"REPO": "SHEYTANx13/SHEYTAN-Music-Visualizer", "REF": "refs/heads/main",
		"EVENT": "schedule", "RUNNER_OS_LABEL": "linux-x64",
		"RESULT_ANALYZE_GO": "success", "RESULT_ANALYZE_ACTIONS": "success",
	})
	doc, err := buildCodeqlManifest()
	if err != nil {
		t.Fatalf("codeql manifest: %v", err)
	}
	if doc.Codeql.Result != "success" || doc.Codeql.Job != "aggregate" {
		t.Fatalf("aggregate contract: %+v", doc.Codeql)
	}
	if len(doc.Jobs) != 2 || doc.Jobs[0].Result != "success" || doc.Jobs[1].Result != "success" {
		t.Fatalf("codeql job rows: %+v", doc.Jobs)
	}
	// Both must be required.
	for _, j := range doc.Jobs {
		if !j.Required {
			t.Fatalf("codeql job %q must be required", j.Name)
		}
	}
	// One failing analyze job drags the aggregate to failure.
	t.Setenv("RESULT_ANALYZE_ACTIONS", "timed_out")
	doc, err = buildCodeqlManifest()
	if err != nil {
		t.Fatalf("codeql manifest 2: %v", err)
	}
	if doc.Codeql.Result != "failure" || doc.Jobs[1].Result != "timed_out" {
		t.Fatalf("aggregate must fail when an analyze job is not success: %+v", doc)
	}
}

func TestAtomicWriteEndToEnd(t *testing.T) {
	setEnv(t, callerEnv())
	dir := t.TempDir()
	out := filepath.Join(dir, "ci-parts", "manifest.json")
	diag := filepath.Join(dir, "ci-parts", "manifest-diagnostics.txt")
	os.Args = []string{"write-manifest", "--profile", "caller", "--out", out, "--diagnostics", diag}
	defer func() { os.Args = os.Args[:1] }()
	main()
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("manifest missing after main(): %v", err)
	}
	if len(b) == 0 {
		t.Fatal("manifest is empty")
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("manifest does not parse: %v", err)
	}
	d, err := os.ReadFile(diag)
	if err != nil {
		t.Fatalf("diagnostics missing: %v", err)
	}
	if !strings.Contains(string(d), "validation: OK (reparsed bytes, schema checked)") ||
		!strings.Contains(string(d), "manifest_bytes: ") {
		t.Fatalf("diagnostics block drifted:\n%s", d)
	}
	// No temp leftovers in the output directory.
	entries, err := os.ReadDir(filepath.Join(dir, "ci-parts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}
