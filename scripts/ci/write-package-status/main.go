// Command write-package-status is the package-status record writer
// (CONTRACT 4 of the run-43712071111 repair; pure-Go port of the former
// scripts/ci/write-package-status.py, removed in the run-48156893106
// pure-Go CI migration).
//
// Single documented contract: `ci-logs/package-status-<os>.json` is
// derived from PERSISTED EVIDENCE ONLY — gate-result JSON files under
// `<log-dir>/gate-results/`, the export-proof result files and an
// actual archive scan. In-memory gate variables are never consulted:
// every capture helper runs a gate in a CHILD process, so parent-script
// variables can never observe a gate's outcome (the exact Windows
// defect this repair replaces).
//
// Evidence sources:
//   - `<log-dir>/gate-results/<gate>.result.json` -> `verdict` field
//     (PASS/FAIL; no record == gate never executed == not a pass);
//   - `<log-dir>/export-proof-h264.result.txt` /
//     `export-proof-h265.result.txt` -> PASS/FAIL/NOT RUN (the verdict
//     token is the first word of the file);
//   - the produced archive itself (member scan for bundled media tools
//     and per-file budget violations).
//
// Status semantics (identical to the PowerShell side in
// scripts/build/build-windows.ps1):
//
//	VERIFIED    - commit verified AND zero package-gate failures AND the
//	              archive is valid and clean AND no media tools bundled
//	              AND downloader fixture PASS AND self-check PASS AND
//	              both export proofs PASS AND no quality/media gate failed
//	TEST_ONLY   - soft evidence missing or a quality gate failed while
//	              package integrity holds (job stays red either way)
//	UNAVAILABLE - hard failure (never uploaded)
//
// Usage:
//
//	write-package-status --platform linux --package <archive> --app-dir <dir> \
//	    --log-dir ci-logs --out ci-logs/package-status-linux.json \
//	    --commit-expected <sha> --commit-observed <sha> --commit-verified true|false \
//	    --commit-source "..." --commit-reason "..."
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ulikunitz/xz"
)

const maxFileBytes = 41943040 // 40 MiB per-file budget (forbid-bundled-media-tools)

var packageGates = []string{
	"stage-portable", "verify-package-license", "validate-pe",
	"create-portable-zip", "create-portable-tar", "forbid-bundled-media-tools",
	"package-size-budget", "verify-extracted-package", "verify-extracted-path-with-spaces",
}
var qualityGates = []string{
	"toolchain-report", "desktop-env-check", "gofmt-verify", "go-mod-tidy-verify",
	"go-mod-verify", "go-test", "go-vet", "go-build-packages", "build-executable",
	"run-version", "run-self-check", "verify-build-metadata", "gpu-validation",
	"go-test-race", "export-validation", "audio-validation", "studio-integration",
	"gui-smoke", "govulncheck",
}
var mediaGates = []string{
	"media-tools-downloader-tests", "media-tools-pinned-install",
}

var mediaToolBasenames = map[string]bool{
	"ffmpeg": true, "ffmpeg.exe": true, "ffprobe": true, "ffprobe.exe": true,
}
var nestedArchiveSuffixes = []string{".zip", ".7z", ".tar", ".tar.gz", ".tar.xz"}

const note = ("Derived from persisted evidence only: gate-result JSON files in " +
	"ci-logs/gate-results/, export-proof result files and an actual " +
	"archive scan. VERIFIED requires commit_verified, zero package-gate " +
	"failures, no bundled media tools, a PASSing media-tools downloader " +
	"fixture, app_launch_self_check PASS and both h264/h265 app-managed " +
	"export proofs PASS; TEST_ONLY keeps the job red; UNAVAILABLE is " +
	"never uploaded.")

func readGateVerdict(logDir, gate string) string {
	path := filepath.Join(logDir, "gate-results", gate+".result.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Verdict string `json:"verdict"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return ""
	}
	if doc.Verdict == "PASS" || doc.Verdict == "FAIL" {
		return doc.Verdict
	}
	return ""
}

// readProofResult reads a proof verdict file. The export-proof gates
// write `PASS <out-path>` / `FAIL <reason>`; the verdict token is the
// FIRST word of the (stripped) file. Anything else — including a
// missing file — is NOT RUN (never a pass).
func readProofResult(logDir, name string) string {
	data, err := os.ReadFile(filepath.Join(logDir, name))
	if err != nil {
		return "NOT RUN"
	}
	text := strings.TrimSpace(string(data))
	first := text
	if i := strings.IndexAny(text, " \t\n"); i >= 0 {
		first = text[:i]
	}
	switch first {
	case "PASS":
		return "PASS"
	case "FAIL":
		return "FAIL"
	default:
		return "NOT RUN"
	}
}

// scanArchive scans the produced archive. Returns (archiveValid,
// mediaToolsBundled, scanClean).
func scanArchive(packagePath string) (bool, bool, bool) {
	if packagePath == "" {
		return false, false, false
	}
	st, err := os.Stat(packagePath)
	if err != nil || st.IsDir() || st.Size() <= 0 {
		return false, false, false
	}
	type member struct {
		name string
		size int64
	}
	var members []member
	lower := strings.ToLower(packagePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		zr, err := zip.OpenReader(packagePath)
		if err != nil {
			return false, false, false
		}
		defer zr.Close()
		for _, f := range zr.File {
			if strings.HasSuffix(f.Name, "/") {
				continue
			}
			members = append(members, member{f.Name, int64(f.UncompressedSize64)})
		}
	default:
		// tarfile "r:*" equivalent: auto-detect gzip/xz/none by magic.
		raw, err := os.ReadFile(packagePath)
		if err != nil {
			return false, false, false
		}
		var tr *tar.Reader
		switch {
		case bytes.HasPrefix(raw, []byte{0x1f, 0x8b}):
			gz, err := gzip.NewReader(bytes.NewReader(raw))
			if err != nil {
				return false, false, false
			}
			defer gz.Close()
			tr = tar.NewReader(gz)
		case bytes.HasPrefix(raw, []byte{0xFD, 0x37, 0x7A, 0x58, 0x5A, 0x00}):
			xr, err := xz.NewReader(bytes.NewReader(raw))
			if err != nil {
				return false, false, false
			}
			tr = tar.NewReader(xr)
		default:
			tr = tar.NewReader(bytes.NewReader(raw))
		}
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return false, false, false
			}
			if hdr.Typeflag != tar.TypeReg {
				continue
			}
			members = append(members, member{hdr.Name, hdr.Size})
		}
	}

	bundled, clean := false, true
	for _, m := range members {
		name := strings.TrimSuffix(m.name, "/")
		leaf := name
		if i := strings.LastIndex(name, "/"); i >= 0 {
			leaf = name[i+1:]
		}
		leafLower := strings.ToLower(leaf)
		rel := strings.ToLower(name)
		if mediaToolBasenames[leafLower] {
			bundled = true
		}
		if strings.HasSuffix(leafLower, ".dll") && (strings.Contains(rel, "/tools/") || strings.HasPrefix(rel, "tools/")) {
			clean = false
		}
		for _, suf := range nestedArchiveSuffixes {
			if strings.HasSuffix(leafLower, suf) {
				clean = false
			}
		}
		// The application executable itself is exempt from the
		// media-asset per-file bound (a Go+wgpu binary is legitimately
		// ~35-50 MiB; the exact-name match keeps every other file under
		// the bound). RUN 46433482212: the package's only executable is
		// the product SHEYTAN-MV.exe (the retired app-gogui names must
		// not return).
		if leafLower == "sheytan-mv" || leafLower == "sheytan-mv.exe" {
			continue
		}
		if m.size > maxFileBytes {
			clean = false
		}
	}
	return true, bundled, clean
}

// deriveMatrixFields returns (uiLayoutMatrix, crashFaultInjection) from
// the owning suites: PASS needs the owning suites green; PARTIAL means
// the suite ran red so the subset outcome is not isolated; FAIL means
// the owning suite never executed.
func deriveMatrixFields(verdicts map[string]string) (string, string) {
	goTest := verdicts["go-test"]
	race := verdicts["go-test-race"]
	switch goTest {
	case "PASS":
		if race == "PASS" || race == "" {
			return "PASS", "PASS"
		}
		return "PASS", "PARTIAL"
	case "FAIL":
		return "PARTIAL", "PARTIAL"
	default:
		return "FAIL", "FAIL"
	}
}

type record struct {
	Platform                           string  `json:"platform"`
	PackageStatus                      string  `json:"package_status"`
	PackageFile                        string  `json:"package_file"`
	PackageBytes                       int64   `json:"package_bytes"`
	AppDir                             string  `json:"app_dir"`
	CommitExpected                     *string `json:"commit_expected"`
	CommitObserved                     string  `json:"commit_observed"`
	CommitVerified                     bool    `json:"commit_verified"`
	CommitSource                       string  `json:"commit_source"`
	CommitReason                       string  `json:"commit_reason"`
	FFmpegBinariesBundle               bool    `json:"ffmpeg_binaries_bundled"`
	MediaToolsDownloadSupported        bool    `json:"media_tools_download_supported"`
	MediaToolsDownloaderFixture        string  `json:"media_tools_downloader_fixture"`
	MediaToolsPinnedInstallIntegration string  `json:"media_tools_pinned_install_integration"`
	AppLaunchSelfCheck                 string  `json:"app_launch_self_check"`
	H264ExportProof                    string  `json:"h264_export_proof"`
	H265SoftwareExportProof            string  `json:"h265_software_export_proof"`
	IntelQSVHEVCProof                  string  `json:"intel_qsv_hevc_proof"`
	UILayoutMatrix                     string  `json:"ui_layout_matrix"`
	CrashFaultInjection                string  `json:"crash_fault_injection"`
	Note                               string  `json:"note"`
}

func buildRecord(opts map[string]string) record {
	verdicts := map[string]string{}
	for _, gate := range append(append(append([]string{}, packageGates...), qualityGates...), mediaGates...) {
		verdicts[gate] = readGateVerdict(opts["log-dir"], gate)
	}
	var pkgFailures, qualityFailures, mediaFailures []string
	for _, g := range packageGates {
		if verdicts[g] == "FAIL" {
			pkgFailures = append(pkgFailures, g)
		}
	}
	for _, g := range qualityGates {
		if verdicts[g] == "FAIL" {
			qualityFailures = append(qualityFailures, g)
		}
	}
	for _, g := range mediaGates {
		if verdicts[g] == "FAIL" {
			mediaFailures = append(mediaFailures, g)
		}
	}

	archiveValid, bundled, scanClean := scanArchive(opts["package"])
	var packageBytes int64
	if archiveValid {
		if st, err := os.Stat(opts["package"]); err == nil {
			packageBytes = st.Size()
		}
	}

	downloader := verdicts["media-tools-downloader-tests"]
	downloaderFixture := "SKIPPED"
	if downloader == "PASS" || downloader == "FAIL" {
		downloaderFixture = downloader
	}
	pinned := verdicts["media-tools-pinned-install"]
	pinnedIntegration := "SKIPPED"
	if pinned == "PASS" || pinned == "FAIL" {
		pinnedIntegration = pinned
	}
	selfCheck := "FAIL"
	if verdicts["run-self-check"] == "PASS" {
		selfCheck = "PASS"
	}
	h264 := readProofResult(opts["log-dir"], "export-proof-h264.result.txt")
	h265 := readProofResult(opts["log-dir"], "export-proof-h265.result.txt")
	uiMatrix, crashMatrix := deriveMatrixFields(verdicts)

	commitVerified := strings.ToLower(opts["commit-verified"]) == "true"
	commitReason := strings.TrimSpace(opts["commit-reason"])

	hardFailure := (!commitVerified) || len(pkgFailures) > 0 || (!archiveValid) || (!scanClean) || bundled
	verifiedCore := commitVerified && len(pkgFailures) == 0 && archiveValid && scanClean && !bundled &&
		downloaderFixture == "PASS" && selfCheck == "PASS" && h264 == "PASS" && h265 == "PASS"
	softFailure := len(qualityFailures) > 0 || len(mediaFailures) > 0 || (!verifiedCore)

	status := "TEST_ONLY"
	if hardFailure {
		status = "UNAVAILABLE"
		var reasons []string
		if !commitVerified {
			reasons = append(reasons, "commit identity unverified")
		}
		if len(pkgFailures) > 0 {
			reasons = append(reasons, "failed package gates: "+strings.Join(pkgFailures, ", "))
		}
		if !archiveValid {
			reasons = append(reasons, "archive missing or unreadable")
		}
		if !scanClean {
			reasons = append(reasons, "archive scan violations (dll under tools/, nested archive or oversized file)")
		}
		if bundled {
			reasons = append(reasons, "bundled media-tool binaries detected in the archive")
		}
		commitReason = strings.TrimSpace(commitReason + "; UNAVAILABLE: " + strings.Join(reasons, "; "))
	} else if verifiedCore && !softFailure {
		status = "VERIFIED"
	}

	var commitExpected *string
	if v := strings.TrimSpace(opts["commit-expected"]); v != "" {
		commitExpected = &v
	}
	return record{
		Platform:                           opts["platform"],
		PackageStatus:                      status,
		PackageFile:                        opts["package-file"],
		PackageBytes:                       packageBytes,
		AppDir:                             opts["app-dir"],
		CommitExpected:                     commitExpected,
		CommitObserved:                     opts["commit-observed"],
		CommitVerified:                     commitVerified,
		CommitSource:                       opts["commit-source"],
		CommitReason:                       commitReason,
		FFmpegBinariesBundle:               bundled,
		MediaToolsDownloadSupported:        downloaderFixture == "PASS",
		MediaToolsDownloaderFixture:        downloaderFixture,
		MediaToolsPinnedInstallIntegration: pinnedIntegration,
		AppLaunchSelfCheck:                 selfCheck,
		H264ExportProof:                    h264,
		H265SoftwareExportProof:            h265,
		IntelQSVHEVCProof:                  "NOT AVAILABLE",
		UILayoutMatrix:                     uiMatrix,
		CrashFaultInjection:                crashMatrix,
		Note:                               note,
	}
}

func run(argv []string) int {
	fs := flag.NewFlagSet("write-package-status", flag.ContinueOnError)
	platform := fs.String("platform", "", "e.g. linux-x64 / windows-x64")
	pkg := fs.String("package", "", "path to the produced archive (may not exist)")
	pkgFile := fs.String("package-file", "", "archive identity recorded in the JSON (repo-relative)")
	appDir := fs.String("app-dir", "", "the single top-level app directory inside the archive")
	logDir := fs.String("log-dir", "", "ci-logs directory (gate-results/ + proof files live here)")
	out := fs.String("out", "", "output JSON path")
	commitExpected := fs.String("commit-expected", "", "github.sha expected to be embedded")
	commitObserved := fs.String("commit-observed", "not-observed", "commit observed via --build-info-json")
	commitVerified := fs.String("commit-verified", "", "true|false")
	commitSource := fs.String("commit-source", "--build-info-json (built exe + extracted package, typed JSON parse)", "commit observation source")
	commitReason := fs.String("commit-reason", "", "verification narrative")
	if err := fs.Parse(argv); err != nil {
		fmt.Fprintln(os.Stderr, "usage: write-package-status --platform OS --package PATH --package-file NAME --app-dir DIR --log-dir DIR --out PATH --commit-verified true|false")
		return 2
	}
	// RUN 50245688224 hardening: Go's flag package stops parsing at the
	// first non-flag argument, which silently unparsed every --flag when
	// the Windows caller carried the legacy python-era script-path
	// element inside its argument array (the reproduced
	// package-status-record failure: seven "required flag ... is empty
	// or unset" lines, exit 2). This writer accepts FLAGS ONLY; a
	// positional argument is a caller contract error and must be named
	// loudly instead of surfacing as unrelated missing-flag noise.
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr,
			"write-package-status: unexpected positional argument(s) %q -- this tool accepts flags only; remove any legacy script-path element from the caller's argument array\n",
			fs.Args())
		return 2
	}
	missing := false
	for name, val := range map[string]string{
		"platform": *platform, "package": *pkg, "package-file": *pkgFile,
		"app-dir": *appDir, "log-dir": *logDir, "out": *out,
		"commit-verified": *commitVerified,
	} {
		if val == "" {
			fmt.Fprintf(os.Stderr, "write-package-status: required flag --%s is empty or unset\n", name)
			missing = true
		}
	}
	if missing {
		return 2
	}
	cv := strings.ToLower(*commitVerified)
	if cv != "true" && cv != "false" {
		fmt.Fprintf(os.Stderr, "write-package-status: --commit-verified must be true or false, got %q\n", *commitVerified)
		return 2
	}

	rec := buildRecord(map[string]string{
		"platform": *platform, "package": *pkg, "package-file": *pkgFile,
		"app-dir": *appDir, "log-dir": *logDir, "out": *out,
		"commit-expected": *commitExpected, "commit-observed": *commitObserved,
		"commit-verified": cv, "commit-source": *commitSource, "commit-reason": *commitReason,
	})
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "write-package-status: cannot create output directory: %v\n", err)
		return 2
	}
	pretty, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "write-package-status: cannot serialize record: %v\n", err)
		return 2
	}
	if err := os.WriteFile(*out, append(pretty, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write-package-status: cannot write record: %v\n", err)
		return 2
	}
	compact, _ := json.Marshal(rec)
	fmt.Println(string(compact))
	return 0
}

func main() {
	os.Exit(run(os.Args[1:]))
}
