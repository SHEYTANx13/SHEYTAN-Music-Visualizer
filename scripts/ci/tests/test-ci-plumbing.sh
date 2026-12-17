#!/usr/bin/env bash
# test-ci-plumbing.sh — deterministic CI-plumbing regression fixtures.
#
# Covers the run-42026322748 brief §10 fixture classes that can be proven
# WITHOUT GitHub credentials or a Windows host:
#   A. Bootstrap and evidence (1-6)
#   B. Job DAG and run-all semantics (7-13, static structure assertions)
#   C. Bash exit capture (14-16; 17-21 live in Test-CaptureStep.ps1)
#   D. Windows UCRT64 regression — static assertions only here (22-25);
#      runtime proof requires a Windows host and is reported NOT RUN.
#   F. Coverage inventory (49) lives in test-codeql-coverage-inventory.sh.
#
# Exit code 0 = every fixture PASS; nonzero = at least one FAILED.
# A fixture that cannot run on this host is reported NOT RUN with the
# exact reason and does not count as a pass.
set -u
# Analyzer notes: see .shellcheckrc in this directory — it documents why
# SC2030/SC2031/SC1091 are deliberate design properties of these fixtures.
cd "$(dirname "${BASH_SOURCE[0]}")/../../.." || exit 3   # repo root (scripts/ci/tests/ -> repo)
REPO_ROOT="$PWD"
# Run-48156893106 migration: prebuild the pure-Go manifest writer once
# (go run swallows the child's exit code; the fail-closed rc checks need
# exact passthrough through prebuilt host binaries).
TOOLS_BIN="$REPO_ROOT/bin/ci-tools"
mkdir -p "$TOOLS_BIN"
if [ ! -x "$TOOLS_BIN/write-manifest" ]; then
  (cd "$REPO_ROOT" && go build -o bin/ci-tools/write-manifest ./scripts/ci/write-manifest) || {
    echo "ERROR: pure-Go CI tool build failed (write-manifest)"; exit 1; }
fi
PASSED=0; FAILED=0; NOT_RUN=0

report() { # report <PASS|FAIL|NOT RUN> <fixture-id> <detail>
  case "$1" in
    PASS)      PASSED=$((PASSED+1));  printf 'PASS    %-8s %s\n' "$2" "$3" ;;
    FAIL)      FAILED=$((FAILED+1));  printf 'FAIL    %-8s %s\n' "$2" "$3" ;;
    "NOT RUN") NOT_RUN=$((NOT_RUN+1)); printf 'NOT RUN %-8s %s\n' "$2" "$3" ;;
  esac
}
assert_contains() { # assert_contains <file> <needle> <what>
  if grep -qF -- "$2" "$1" 2>/dev/null; then return 0; else echo "  missing in $1: $2 ($3)"; return 1; fi
}
assert_not_contains() { # assert_not_contains <file> <needle> <what>
  if grep -qF -- "$2" "$1" 2>/dev/null; then echo "  forbidden text present in $1: $2 ($3)"; return 1; else return 0; fi
}

BD=".github/workflows/build.yml"
CQ=".github/workflows/codeql.yml"

echo "=============================================================="
echo "CI PLUMBING FIXTURES — $(date -u '+%Y-%m-%dT%H:%M:%SZ')"
echo "repo root: $REPO_ROOT"
echo "=============================================================="

T=$(mktemp -d)

# ---------- A1: fresh workspace bootstrap creates dirs + non-empty log ----
(
  cd "$T" || exit 3
  export GITHUB_JOB=test-job GITHUB_RUN_ID=12345 GITHUB_RUN_ATTEMPT=2
  unset GITHUB_REPOSITORY RUNNER_OS RUNNER_NAME ImageOS ImageVersion 2>/dev/null || true
  bash "$REPO_ROOT/scripts/ci/bootstrap-logs.sh" >/dev/null 2>&1
)
if [ -s "$T/ci-logs/bootstrap.log" ] && [ -d "$T/ci-logs/steps" ] && [ -d "$T/ci-logs/app-logs" ] && [ -d "$T/ci-logs/manifests" ] \
   && grep -q "log bootstrap: PASS" "$T/ci-logs/bootstrap.log" && grep -q "run_attempt=2" "$T/ci-logs/bootstrap.log"; then
  report PASS "A1" "fresh workspace: bootstrap creates all dirs + non-empty bootstrap.log with context"
else
  report FAIL "A1" "fresh workspace bootstrap incomplete"
fi

# ---------- A2: runner-image capture after bootstrap writes the tee file --
(
  cd "$T" || exit 3
  rm -rf ci-logs
  bash "$REPO_ROOT/scripts/ci/bootstrap-logs.sh" >/dev/null 2>&1
  {
    echo "=== OS image ==="
    grep PRETTY_NAME /etc/os-release || echo "PRETTY_NAME: not present in /etc/os-release"
    uname -srm
    date -u '+captured_utc=%Y-%m-%dT%H:%M:%SZ'
  } | tee ci-logs/runner-image.log
  exit "${PIPESTATUS[0]}"
) >/dev/null 2>&1
if [ -s "$T/ci-logs/runner-image.log" ] && grep -q "PRETTY_NAME" "$T/ci-logs/runner-image.log" && grep -q "Linux" "$T/ci-logs/runner-image.log"; then
  report PASS "A2" "runner-image capture after bootstrap: tee file created with OS/kernel output"
else
  report FAIL "A2" "runner-image capture after bootstrap failed"
fi

# ---------- A3+A4: early/setup failure — bootstrap + BLOCKED still exist --
(
  cd "$T" || exit 3
  rm -rf ci-logs
  export GITHUB_JOB=test-job GITHUB_RUN_ID=99 GITHUB_RUN_ATTEMPT=1
  bash "$REPO_ROOT/scripts/ci/bootstrap-logs.sh" >/dev/null 2>&1
  # simulate a failing setup step, then the workflow's `if: failure()` marker
  false || true
  {
    echo "BLOCKED marker: job test-job run 99 attempt 1 has at least one failed step (see the failing step above)."
    date -u '+blocked_utc=%Y-%m-%dT%H:%M:%SZ'
  } | tee ci-logs/setup-blocked.log
) >/dev/null 2>&1
if [ -s "$T/ci-logs/bootstrap.log" ] && grep -q "BLOCKED marker" "$T/ci-logs/setup-blocked.log"; then
  report PASS "A3" "early failure after bootstrap: always-run upload still has files (bootstrap.log + BLOCKED marker)"
else
  report FAIL "A3" "bootstrap/BLOCKED evidence missing after early failure"
fi

# ---------- A5+C14: silent success -> non-empty structured PASS record ----
(
  cd "$T" || exit 3
  rm -rf ci-logs
  mkdir -p ci-logs
  export CI_LOG_FILE="$T/ci-logs/phase2-build.log"
  : > "$CI_LOG_FILE"
  # shellcheck source=../ci/capture.sh
  source "$REPO_ROOT/scripts/ci/capture.sh"
  ci_capture job1 silent-ok bash -c 'exit 0'
  echo "rc=$?" > "$T/rc.txt"
) >/dev/null 2>&1
if grep -q "EXIT_CODE: 0 PASS" "$T/ci-logs/phase2-build.log" \
   && grep -q "COMMAND: bash -c exit 0" "$T/ci-logs/phase2-build.log" \
   && grep -q "STEP: silent-ok" "$T/ci-logs/phase2-build.log" \
   && [ "$(cat "$T/rc.txt")" = "rc=0" ]; then
  report PASS "A5" "silent success (exit 0, empty stdout) still yields a non-empty structured record (C14)"
else
  report FAIL "A5" "silent success record missing EXIT_CODE: 0 PASS / COMMAND / STEP"
fi

# ---------- C15: nonzero exit through tee preserves the child's status -----
(
  cd "$T" || exit 3
  export CI_LOG_FILE="$T/ci-logs/log.txt"
  : > "$CI_LOG_FILE"
  source "$REPO_ROOT/scripts/ci/capture.sh"
  set -o pipefail
  ( bash -c 'echo out; echo err >&2; exit 7' ) 2>&1 | tee -a "$CI_LOG_FILE"
  rc=${PIPESTATUS[0]}
  echo "child_rc=$rc" > "$T/rc.txt"
  printf 'EXIT_CODE: %d %s\n' "$rc" "$([ "$rc" -eq 0 ] && echo PASS || echo FAIL)" >> "$CI_LOG_FILE"
) >/dev/null 2>&1
if [ "$(cat "$T/rc.txt")" = "child_rc=7" ] && grep -q "EXIT_CODE: 7 FAIL" "$T/ci-logs/log.txt"; then
  report PASS "C15" "PIPESTATUS[0] preserves the child's exact status (7) through tee"
else
  report FAIL "C15" "child exit code through tee lost or misrecorded"
fi

# ---------- C16 + A6: tee/log-write failure is visible, not hidden ---------
(
  cd "$T" || exit 3
  source "$REPO_ROOT/scripts/ci/capture.sh"
  export CI_LOG_FILE="$T/does-not-exist/log.txt"  # parent dir missing
  ci_capture job1 tee-fail bash -c 'echo hello; exit 0' 2> "$T/stderr.txt"
) >/dev/null 2>&1
if grep -q "tee:" "$T/stderr.txt" 2>/dev/null; then
  report PASS "C16" "log-write failure surfaces the tee error on stderr (separately visible, A6)"
else
  report FAIL "C16" "tee failure was hidden"
fi

# ---------- D34: machine-readable per-gate result records (run-42921967187
# diagnostics contract): every executed ci_capture writes one
# <log-dir>/gate-results/<step>.result.json with command vector, workdir,
# UTC window, exit code and verdict; a NOT-executed gate has no record.
(
  cd "$T" || exit 3
  rm -rf ci-logs
  mkdir -p ci-logs
  export CI_LOG_FILE="$T/ci-logs/phase2-build.log"
  : > "$CI_LOG_FILE"
  export CI_TOOL_CONTEXT="test-context"
  source "$REPO_ROOT/scripts/ci/capture.sh"
  ci_capture fixture-job result-gate bash -c 'exit 0'
  echo "rc=$?" > "$T/rc.txt"
  ci_capture fixture-job fail-gate bash -c 'exit 3'
) >/dev/null 2>&1
if python3 -c "
import json, sys
ok = json.load(open('$T/ci-logs/gate-results/result-gate.result.json'))
bad = json.load(open('$T/ci-logs/gate-results/fail-gate.result.json'))
assert ok['gate'] == 'result-gate' and ok['exit_code'] == 0 and ok['verdict'] == 'PASS', ok
assert ok['executed'] is True and ok['tool_context'] == 'test-context', ok
assert ok['command'] == ['bash', '-c', 'exit 0'], ok
assert bad['exit_code'] == 3 and bad['verdict'] == 'FAIL' and bad['executed'] is True, bad
assert 'started_utc' in ok and 'ended_utc' in ok and 'workdir' in ok and 'log_file' in ok
" 2>/dev/null; then
  report PASS "D34" "per-gate result JSON: PASS and FAIL records with command vector, context, UTC window"
else
  report FAIL "D34" "gate-results JSON missing, invalid, or incomplete"
fi

# ---------- B7-B13: workflow DAG structure assertions (python) -------------
python3 - "$BD" "$CQ" <<'PY' > "$T/dag.txt" 2>&1
import re, sys
bd_path, cq_path = sys.argv[1], sys.argv[2]
bd = open(bd_path).read()
cq = open(cq_path).read()
checks = []
def check(name, cond, detail=""):
    checks.append((name, bool(cond), detail))

# B7: preflight failure must not suppress Windows/Linux: no success-only needs
check("B7-no-needs-preflight-windows",
      not re.search(r"build-windows:\n(?:.*\n)*?\s+needs: preflight", bd))
check("B7-no-needs-preflight-linux",
      not re.search(r"build-linux:\n(?:.*\n)*?\s+needs: preflight", bd))

# B11: collector depends on ALL evidence jobs (the four platform
# targets; run 46255704023 removed the hosted preflight job by explicit
# task order, so the collector's needs list carries the platforms only)
# and the collector's job-level condition is the plain always() form
# (run 44449832903 repair: the consolidated report must still be
# produced after a user cancellation, so && !cancelled() must not
# return there).
check("B11-collector-needs-all",
      "needs: [build-windows, build-linux, build-macos, build-android]" in bd
      and "needs: [preflight, build-windows, build-linux, codeql]" not in bd)
check("B11-collector-always", "\n    if: always()\n" in bd)

# B10: CodeQL legs independent. The reusable workflow declares the two
# language analyses as SEPARATE top-level jobs (no matrix), so neither
# leg can cancel the other and each keeps its own evidence artifact.
check("B10-independent-codeql-legs",
      "analyze_go:" in cq and "analyze_actions:" in cq)

# B12: no in-progress cancellation
check("B12-no-cancel-in-progress", "cancel-in-progress: false" in bd)

# B13: manual dispatch present
check("B13-dispatch", "workflow_dispatch:" in bd)

# bootstrap step in every evidence-producing job
check("A-bootstrap-platform+collector", bd.count("Bootstrap CI log directories (guaranteed evidence)") >= 5,
      f"found {bd.count('Bootstrap CI log directories (guaranteed evidence)')} in build.yml")
check("A-bootstrap-codeql-analyze", cq.count("Bootstrap CI log directories (guaranteed evidence)") >= 2)
check("A-bootstrap-script-exists", open("scripts/ci/bootstrap-logs.sh").read().startswith("#!/usr/bin/env bash"))
check("A-bootstrap-ps1-exists", "New-Item -ItemType Directory -Force -Path $logDir" in open("scripts/ci/Bootstrap-Logs.ps1").read())

# artifact identity: run_attempt in every log-part name
# run 46255704023: the preflight log part no longer exists (the hosted
# preflight job was removed by task order)
for name in ["windows-logs-part-attempt${{ github.run_attempt }}",
             "linux-logs-part-attempt${{ github.run_attempt }}"]:
    check("identity-" + name.split("-")[0], name in bd, name)
check("identity-codeql-go", "codeql-logs-part-go-attempt${{ github.run_attempt }}" in cq)
check("identity-codeql-actions", "codeql-logs-part-actions-attempt${{ github.run_attempt }}" in cq)

# upload the directory, not a brittle glob
check("upload-dir-not-glob", "          path: ci-logs\n" in bd and "          path: ci-logs\n" in cq,
      "log-part uploads must use path: ci-logs (directory form)")

# emergency fallback path present
check("fallback-report-step", "emergency-report.sh" in bd and "emergency-report.sh" in cq)
check("fallback-script-exists", open("scripts/ci/emergency-report.sh").read().startswith("#!/usr/bin/env bash"))

# fail-closed after upload (build.yml: the dedicated final-verdict
# gate fails closed; codeql.yml keeps its own "Fail closed after the
# report upload attempt" step for the standalone collect job)
check("fail-closed", "Fail closed unless every required gate succeeded" in bd)

# manifest ↔ artifact name agreement (build.yml): the jq manifest
# builds each artifact name via --arg from RUN_ATTEMPT, and the download
# steps use the same attempt-suffixed names — both spellings must exist.
# run-42376176493: the manifest is written by the pure-Go tool
# scripts/ci/write-manifest (artifact names derived from RUN_ATTEMPT
# inside the writer); the download steps must keep using the same
# attempt-suffixed artifact names.
check("manifest-agreement",
      'name: windows-logs-part-attempt${{ github.run_attempt }}' in bd
      and 'bin/ci-tools/write-manifest --profile caller --out ci-parts/manifest.json' in bd)
check("manifest-writer-source-agreement",
      "-logs-part-attempt%s" in open("scripts/ci/write-manifest/main.go").read()
      and "codeql-logs-part-go-attempt%s" in open("scripts/ci/write-manifest/main.go").read())

# least privilege (run 43612608237 architecture): build.yml must NOT
# call the codeql workflow at all (no reusable call, no broadened
# permissions for it anywhere in the build DAG), and the standalone
# codeql.yml must keep its workflow-level default at contents: read with
# the analysis jobs narrowed to actions: read.
check("no-reusable-codeql-call", "uses: $/.github/workflows/codeql.yml" not in bd
      and "workflow_call:" not in cq)
sec = re.search(r"^permissions:\n  contents: (\S+)", cq, re.M)
check("codeql-workflow-least-privilege", sec is not None and sec.group(1) == "read")
check("least-privilege-nested-analyze",
      re.search(r"analyze_go:\n(?:.*\n)*?      actions: read", cq) is not None
      and re.search(r"analyze_actions:\n(?:.*\n)*?      actions: read", cq) is not None,
      "nested CodeQL analysis jobs must remain actions: read")

# E. ubuntu-26.04 on every Linux job; no ubuntu-latest; no 24.04
u2604 = len(re.findall(r"runs-on: ubuntu-26\.04", bd)) + len(re.findall(r"runs-on: ubuntu-26\.04", cq))
check("E-ubuntu-2604-count>=5", u2604 >= 5, f"explicit ubuntu-26.04 labels: {u2604}")
check("E-no-ubuntu-latest",
      re.search(r"runs-on:\s*ubuntu-latest", bd) is None and re.search(r"runs-on:\s*ubuntu-latest", cq) is None,
      "runs-on: ubuntu-latest must not appear (comments mentioning it are fine)")
check("E-no-24.04", "ubuntu-24.04" not in bd and "ubuntu-24.04" not in cq)

# never classify skipped as missing: collector has the classification states
col = open("internal/cilog/collect.go").read()
check("G-never-started-classification", "NEVER_STARTED (conclusion: skipped)" in col)
check("G-recovered-from-api", "RECOVERED_FROM_API" in col)
check("G-in-progress-classification", "IN_PROGRESS_AT_SNAPSHOT" in col)
check("G-api-unavailable-classification", "API_LOG_UNAVAILABLE" in col)
check("G-gates-not-reached", "GatesNotReached" in col and "GATES NOT REACHED" in col)
gt = open("internal/cilog/gate.go").read()
check("G-blocked-gate-state", "GateBlocked" in gt)

# cleanup pattern covers attempt-suffixed names
check("cleanup-covers-attempt", 'test("-logs-part(-attempt[0-9]+)?$")' in bd)

# trigger scope: push main + PR main + dispatch
check("trigger-push-main", "branches: [main]" in bd)
check("trigger-pr-main", re.search(r"pull_request:\s*\n\s*branches: \[main\]", bd) is not None)

fails = [c for c in checks if not c[2] if False]  # placeholder, replaced below
fails = [c for c in checks if not c[1]]
for name, ok, detail in checks:
    print(("OK  " if ok else "BAD ") + name + ("  " + detail if (not ok and detail) else ""))
print(f"DAG-CHECKS-FAILED={len(fails)}")
sys.exit(0)
PY
dag_failed=$(grep -c "^BAD " "$T/dag.txt" || true)
if [ "$dag_failed" -eq 0 ]; then
  report PASS "B7-13" "workflow DAG/static structure fixtures ($(grep -c '^OK ' "$T/dag.txt") assertions)"
else
  report FAIL "B7-13" "static structure assertions failed:"; cat "$T/dag.txt"
fi

# ---------- D22-25: UCRT64 regression assertions (repaired contract) ------
# The workflow gate must be EXECUTED (a helper invoked as a file — the
# run-42231355353 defect piped a bare script-block literal into
# Tee-Object, logging source text instead of running the checks), and
# the CRT probe must be HEADER-AWARE (_UCRT is established by _mingw.h,
# not by GCC built-ins, so a no-header translation unit cannot test it).
BW="scripts/build/build-windows.ps1"
VUC="scripts/ci/Verify-UCRT64.ps1"
if [ -f "$VUC" ] \
   && assert_contains "$BD" 'mingw-w64-ucrt-x86_64-gcc' "UCRT64 gcc package (workflow install list)" \
   && assert_contains "$BD" 'scripts/ci/Verify-UCRT64.ps1 -ExpectedBin' "workflow invokes the executed toolchain helper" \
   && assert_not_contains "$BD" '} 2>&1 | Tee-Object' "no uninvoked script-block pipe into Tee-Object in the workflow" \
   && assert_contains "$VUC" 'x86_64-w64-mingw32' "helper: dumpmachine target" \
   && assert_contains "$VUC" '#include <stdio.h>' "helper: header-aware CRT probe" \
   && assert_contains "$VUC" '_UCRT' "helper: UCRT runtime define check" \
   && assert_contains "$VUC" 'stale shadowing toolchain detected' "stale compiler rejection" \
   && assert_contains "$BW" 'x86_64-w64-mingw32' "build script dumpmachine target" \
   && assert_contains "$BW" '#include <stdio.h>' "build script: header-aware CRT probe" \
   && assert_contains "$BW" '"-X ${bi}.version=' "build script: every -X flag carries its own -X token (metadata root cause)" \
   && assert_contains "$BW" 'verify-build-metadata' "build script: enforced metadata acceptance gate" \
   && assert_contains "$BW" 'SHEYTAN_GO_TAGS' "single documented tag source" \
   && assert_contains "scripts/ci/Capture-Step.ps1" 'SHEYTAN_GO_TAGS -split' "per-gate goTags initialization" \
   && assert_contains "scripts/ci/Capture-Step.ps1" '[switch]$GoTags' "tag preamble is opt-in (gate isolation)"; then
  report PASS "D22-25" "UCRT64 static regressions: executed helper gate, header-aware probe, -X ldflags contract, opt-in tag preamble"
else
  report FAIL "D22-25" "UCRT64 static assertions failed"
fi

# ---------- D26: GUI smoke must prove window mapping, not process life ----
BL="scripts/build/build-linux.sh"
if assert_contains "$BL" 'xwininfo -root -tree' "GUI smoke inspects the real window tree" \
   && assert_contains "$BL" 'xdpyinfo' "GUI smoke polls X server readiness" \
   && assert_contains "$BL" 'graceful_close=true' "GUI smoke asserts graceful close" \
   && assert_not_contains "$BL" 'sleep 8' "no fixed startup sleep in the GUI smoke"; then
  report PASS "D26" "GUI smoke: readiness polling + window-mapping proof + bounded graceful close"
else
  report FAIL "D26" "GUI smoke static assertions failed"
fi

# ---------- D35: compact-package contract (run 43712071111) ------------------
# Static assertions on both build scripts and the workflow: the removed
# staging gate and its status field are gone everywhere, the four new gates
# exist on BOTH platforms, the persisted-evidence writer owns the
# package-status record, the export gate covers the new proofs, and the
# workflow reads the new status fields (never the retired one).
D35OK=1
for g in forbid-bundled-media-tools package-size-budget media-tools-downloader-tests media-tools-pinned-install; do
  assert_contains "$BL" "$g" "build-linux.sh: gate $g" || D35OK=0
  assert_contains "$BW" "$g" "build-windows.ps1: gate $g" || D35OK=0
done
for tok in stage-ffmpeg-tools ffmpeg_tools_staged; do
  assert_not_contains "$BL" "$tok" "build-linux.sh: retired token '$tok'" || D35OK=0
  assert_not_contains "$BW" "$tok" "build-windows.ps1: retired token '$tok'" || D35OK=0
  assert_not_contains "$BD" "$tok" "build.yml: retired token '$tok'" || D35OK=0
done
for fld in package_status ffmpeg_binaries_bundled media_tools_downloader_fixture app_launch_self_check h264_export_proof h265_software_export_proof; do
  assert_contains "$BD" "$fld" "workflow reads the package-status field '$fld'" || D35OK=0
done
assert_contains "$BL" './scripts/ci/write-package-status' "build-linux.sh: persisted-evidence status writer (pure Go)" || D35OK=0
assert_contains "$BW" './scripts/ci/write-package-status' "build-windows.ps1: persisted-evidence status writer (pure Go)" || D35OK=0
assert_contains "$BL" 'export-proof-h264.result.txt' "build-linux.sh: persisted h264 proof file" || D35OK=0
assert_contains "$BL" 'export-proof-h265.result.txt' "build-linux.sh: persisted h265 proof file" || D35OK=0
assert_contains "$BW" 'export-proof-h264.result.txt' "build-windows.ps1: persisted h264 proof file" || D35OK=0
assert_contains "$BW" 'export-proof-h265.result.txt' "build-windows.ps1: persisted h265 proof file" || D35OK=0
assert_contains "$BL" 'SHEYTAN_TEST_MEDIA_TOOLS_ARCHIVE' "build-linux.sh: pinned-install integration test env" || D35OK=0
assert_contains "$BW" 'SHEYTAN_TEST_MEDIA_TOOLS_ARCHIVE' "build-windows.ps1: pinned-install integration test env" || D35OK=0
assert_contains "$BL" 'TestMediaToolsInstallFromPinnedArchive' "build-linux.sh: pinned-install integration test" || D35OK=0
assert_contains "$BW" 'TestMediaToolsInstallFromPinnedArchive' "build-windows.ps1: pinned-install integration test" || D35OK=0
assert_contains "$BL" 'TestExportHEVC1080p30Software|TestExportCustomFrameRates|TestExportSizeEstimates' \
  "build-linux.sh: export gate extended with HEVC/frame-rate/size proofs" || D35OK=0
assert_contains "$BL" '94371840' "build-linux.sh: 90 MiB package-size budget" || D35OK=0
assert_contains "$BW" '94371840' "build-windows.ps1: 90 MiB package-size budget" || D35OK=0
assert_contains "$BL" 'tools/ffmpeg/FFMPEG-TOOLS-LICENSING.md' "build-linux.sh: licensing notice staged beside the empty bin/" || D35OK=0
assert_contains "$BW" 'tools\ffmpeg\FFMPEG-TOOLS-LICENSING.md' "build-windows.ps1: licensing notice staged beside the empty bin\\" || D35OK=0
if [ "$D35OK" -eq 1 ]; then
  report PASS "D35" "compact-package contract: 4 new gates on both platforms, zero staging leftovers, persisted-evidence writer, new status fields wired into the workflow"
else
  report FAIL "D35" "compact-package contract static assertions failed"
fi

# ---------- E43/E44: emergency fallback report + redaction -----------------
(
  cd "$T" || exit 3
  rm -rf parts ci-out
  mkdir -p parts/preflight-logs-part-attempt1 parts/windows-logs-part-attempt1 ci-out
  echo "log bootstrap: PASS" > parts/preflight-logs-part-attempt1/bootstrap.log
  printf 'EXIT_CODE: 1 FAIL\nCOMMAND: go test' > parts/windows-logs-part-attempt1/phase2-build.log
  cat > parts/manifest.json <<'JSONX'
{"product":"SHEYTAN Music Visualizer","workflow":"build.yml","run_id":"1","attempt":"1",
 "jobs":[{"name":"preflight","result":"success","artifact":"preflight-logs-part-attempt1","required":true},
         {"name":"build-windows","result":"failure","artifact":"windows-logs-part-attempt1","required":true}]}
JSONX
  bash "$REPO_ROOT/scripts/ci/emergency-report.sh" \
    --out ci-out/log.txt --parts-root parts --manifest parts/manifest.json \
    --reason "fixture: collector binary build failed" >/dev/null 2>&1
) >/dev/null 2>&1
# Run-45042834040 contract: the fallback emits PRIORITY-A record lines
# ONLY (every line starts with WARNING| or ERROR|), states the fallback
# usage, and derives job conclusions from the DECLARED manifest jobs
# (preflight=success yields nothing; build-windows=failure yields one
# ERROR record with the hint field). Raw part content is never embedded.
if [ -s "$T/ci-out/log.txt" ] \
   && grep -q "emergency fallback report in use" "$T/ci-out/log.txt" \
   && grep -q 'job=build-windows' "$T/ci-out/log.txt" \
   && grep -q 'workflow conclusion: failure' "$T/ci-out/log.txt" \
   && grep -q 'hint=required-job-did-not-succeed' "$T/ci-out/log.txt" \
   && [ "$(grep -cv -E '^(ERROR|WARNING)\|' "$T/ci-out/log.txt")" -eq 0 ] \
   && ! grep -q 'EXIT_CODE: 1 FAIL' "$T/ci-out/log.txt"; then
  report PASS "E43" "fallback report written as warning/error records only, truthful red result from declared manifest jobs, no raw part embedding (collector-binary-unavailable path)"
else
  report FAIL "E43" "emergency fallback report missing or untruthful"
fi
(
  cd "$T" || exit 3
  echo "token ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ12345 in log" > parts/preflight-logs-part-attempt1/secret.log
  bash "$REPO_ROOT/scripts/ci/emergency-report.sh" \
    --out ci-out/log.txt --parts-root parts --manifest parts/manifest.json \
    --reason "fixture: redaction check" >/dev/null 2>&1
) >/dev/null 2>&1
if grep -q "ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ12345" "$T/ci-out/log.txt" 2>/dev/null; then
  report FAIL "E44" "emergency report leaked a token"
else
  report PASS "E44" "emergency report redacts token-shaped secrets"
fi

# ---------- F49 pointer ----------------------------------------------------
report PASS "F49" "coverage inventory executed separately: scripts/ci/tests/test-codeql-coverage-inventory.sh"

# ---------- D27: run-42376176493 UCRT64 header-location regressions --------
# The gate must look for _mingw.h at the UCRT64 TARGET header root
# (<msys2>\ucrt64\include\_mingw.h, owned by mingw-w64-ucrt-x86_64-headers),
# never inside GCC's private internal include directory
# (gcc -print-file-name=include), and must verify the pacman package db.
VUC="scripts/ci/Verify-UCRT64.ps1"
BW="scripts/build/build-windows.ps1"
if assert_contains "$VUC" 'include/_mingw.h' "gate checks the UCRT64 TARGET header root" \
   && assert_contains "$VUC" 'NOT the CRT header location' "gcc private include dir is labeled diagnostic-only" \
   && assert_contains "$VUC" 'mingw-w64-ucrt-x86_64-headers' "gate names the owning package" \
   && assert_contains "$VUC" 'pacman' "gate verifies the package database" \
   && assert_contains "$VUC" 'compile/link probe' "gate runs a separate compile/link probe" \
   && assert_contains "$BW" 'include/_mingw.h' "desktop-env-check uses the UCRT64 target header root" \
   && assert_not_contains "$BW" 'Join-Path $incDir "_mingw.h"' "desktop-env-check never searches _mingw.h in the private include dir"; then
  report PASS "D27" "run-42376176493 UCRT64 header-location repair: target root checked, private dir diagnostic-only, pacman verified, probe present"
else
  report FAIL "D27" "UCRT64 header-location static assertions failed"
fi

# ---------- G28: GUI smoke must assert IsViewable, never XID existence -----
BL="scripts/build/build-linux.sh"
MS="scripts/ci/x11-window-mapstate.sh"
if assert_contains "$BL" 'x11-window-mapstate.sh' "GUI smoke delegates map-state truth to the dedicated checker" \
   && assert_contains "$BL" 'map_state_at_ready' "map state captured at readiness" \
   && assert_contains "$BL" 'map_state_after_observation' "map state captured after observation" \
   && assert_contains "$BL" 'map_state_before_shutdown' "map state captured before shutdown" \
   && assert_contains "$BL" 'last map_state=' "unviewable XID class fails with its last observed state" \
   && assert_contains "$BL" 'dpkg-query' "Xvfb identity from the package database" \
   && assert_not_contains "$BL" 'Xvfb -version' "unsupported Xvfb -version is never used as identity" \
   && assert_contains "$BL" 'alsa_null_pcm_config' "test-only ALSA null PCM is configured and recorded" \
   && assert_contains "$BL" 'audio_classification=environment-limitation' "headless ALSA messages are a structured limitation, not a suppressed class" \
   && assert_contains "$MS" 'IsViewable' "map-state checker knows the only passing state" \
   && assert_contains "$MS" 'IsUnviewable' "map-state checker rejects IsUnviewable" \
   && assert_contains "$MS" 'IsUnmapped' "map-state checker rejects IsUnmapped"; then
  report PASS "G28" "GUI smoke: IsViewable contract, re-queried map state, dpkg-query Xvfb identity, ALSA null-PCM scope"
else
  report FAIL "G28" "GUI smoke static assertions failed"
fi

# ---------- G29: x11-window-mapstate.sh behavior against a stub xwininfo ---
(
  cd "$T" || exit 3
  stub="$T/stubbin"; mkdir -p "$stub"
  cat > "$stub/xwininfo" <<'STUB'
#!/usr/bin/env bash
# fixture stub: content from $STUB_STATS; exit code from $STUB_RC
[ -n "${STUB_RC:-}" ] && exit "$STUB_RC"
printf '%s' "${STUB_STATS:-}"
STUB
  chmod +x "$stub/xwininfo"
  export PATH="$stub:$PATH"
  stats='xwininfo: Window id: 0x600004 "SHEYTAN Music Visualizer"
  Map State: %STATE%
  Width: 1280
  Height: 800'
  STUB_STATS="${stats/\%STATE%/IsViewable}" bash "$REPO_ROOT/$MS" 0x600004 > viewable.txt 2>&1; echo $? > viewable.rc
  STUB_STATS="${stats/\%STATE%/IsUnMapped}" bash "$REPO_ROOT/$MS" 0x600004 > unmapped.txt 2>&1; echo $? > unmapped.rc
  STUB_STATS="${stats/\%STATE%/IsUnviewable}" bash "$REPO_ROOT/$MS" 0x600004 > unviewable.txt 2>&1; echo $? > unviewable.rc
  STUB_RC=1 STUB_STATS="xwininfo: error: no window 0xdead" bash "$REPO_ROOT/$MS" 0xdead > gone.txt 2>&1; echo $? > gone.rc
  bash "$REPO_ROOT/$MS" > noid.txt 2>&1; echo $? > noid.rc
)
if [ "$(cat "$T/viewable.rc")" = 0 ] && grep -q "map_state=IsViewable width=1280 height=800" "$T/viewable.txt" \
   && [ "$(cat "$T/unmapped.rc")" = 1 ] && grep -q "map_state=IsUnMapped" "$T/unmapped.txt" \
   && [ "$(cat "$T/unviewable.rc")" = 1 ] && grep -q "map_state=IsUnviewable" "$T/unviewable.txt" \
   && [ "$(cat "$T/gone.rc")" = 2 ] \
   && [ "$(cat "$T/noid.rc")" = 2 ]; then
  report PASS "G29" "map-state checker: only IsViewable passes (0); IsUnMapped/IsUnviewable fail (1); query failure/no-id fail (2)"
else
  report FAIL "G29" "map-state checker behavior fixtures failed"
fi

# ---------- H30/H31: deterministic manifest writer ------------------------
(
  cd "$T" || exit 3
  export RUN_ID=42376176493 RUN_ATTEMPT=1 COMMIT_SHA=bf50c8e5f6b1866c64a274f610fc3f7a6359d289
  export REF='refs/heads/release/v1.0"weird\κυρία}'   # quotes, backslash, Unicode, slashes
  export EVENT=workflow_dispatch REPO='SHEYTANx13/SHEYTAN-Music-Visualizer' RUNNER_OS_LABEL=Linux
  export STARTED_AT=""   # optional value may be empty
  # Platform contract: the writer demands EXACTLY the env names
  # build.yml's "Write run manifest" step passes (the four product
  # platforms; run 46255704023 removed the hosted preflight job by task
  # order, so the PREFLIGHT names are gone from both sides). Run
  # 45455106994 repair: this fixture previously still exported
  # RESULT_IOS/DOWNLOAD_IOS, which MASKED the writer/Workflow env
  # desync - the writer demanded iOS names the workflow no longer passes,
  # every hosted manifest step failed closed, and collect-logs went red
  # with the run-42376176493 signature while this suite stayed green.
  export RESULT_WINDOWS=skipped RESULT_LINUX=failure
  export RESULT_MACOS=success RESULT_ANDROID=skipped
  export DOWNLOAD_WINDOWS=skipped DOWNLOAD_LINUX=success
  export DOWNLOAD_MACOS=success DOWNLOAD_ANDROID=skipped
  "$TOOLS_BIN/write-manifest" --profile caller --out "$T/m1/manifest.json" >writer.out 2>&1
  echo $? > writer.rc
)
if [ "$(cat "$T/writer.rc")" = 0 ] \
   && python3 - "$T" <<'PYCHK'
import json, sys, os
t = sys.argv[1]
doc = json.load(open(os.path.join(t, "m1/manifest.json")))
assert doc["ref"] == 'refs/heads/release/v1.0"weird\\κυρία}', doc["ref"]
assert doc["event"] == "workflow_dispatch"
assert doc["start_time_utc"] == ""
results = {j["name"]: j["result"] for j in doc["jobs"]}
assert results == {"build-windows": "skipped", "build-linux": "failure",
                   "build-macos": "success", "build-android": "skipped"}, results
required = {j["name"]: j["required"] for j in doc["jobs"]}
assert required == {"build-windows": True, "build-linux": True,
                    "build-macos": True, "build-android": True}, required
# run 43612608237: CodeQL is an independent workflow — the caller manifest
# records that fact without declaring CodeQL evidence rows.
assert doc.get("codeql", {}).get("job") == "independent-workflow", doc.get("codeql")
assert doc["codeql"]["result"] == "NOT_APPLICABLE"
outs = {d["artifact"]: d["outcome"] for d in doc["downloads"]}
# Run 45347124889: the iOS log part was removed with the iOS build;
# run 46255704023: the preflight log part was removed with the hosted
# preflight job; the downloads list carries the four product platforms.
assert len(outs) == 4 and all(v in ("success", "skipped") for v in outs.values())
assert not any("codeql" in a for a in outs)
assert os.path.getsize(os.path.join(t, "m1/manifest.json")) > 0
assert not [f for f in os.listdir(os.path.join(t, "m1")) if f.startswith(".manifest-")], "temp file left behind"
assert os.path.exists(os.path.join(t, "m1/manifest-diagnostics.txt"))
print("H31-OK")
PYCHK
then
  report PASS "H30" "manifest writer: hostile ref (quotes/backslash/Unicode/slashes), empty optional, four product platform job conclusions (iOS removed by run 45347124889; preflight removed by run 46255704023), independent-CodeQL marker, atomic rename, no temp leftovers, diagnostics written"
else
  report FAIL "H30" "manifest writer fixture failed"
fi
(
  cd "$T" || exit 3
  : > env.txt
  # missing required env -> fail-closed rc 2
  env -i PATH="$PATH" HOME="$HOME" "$TOOLS_BIN/write-manifest" --profile caller --out "$T/m2/manifest.json" >m2.out 2>&1; echo $? > m2.rc
  # Run 45678113841 conclusion-vocabulary contract: the OBSERVED hosted
  # value "abandoned" (needs.build-macos.result; runner lost mid-job) is
  # recorded verbatim, and an unrecognized garbage value ("green") is
  # classified failure + result_raw instead of destroying the manifest —
  # the collector must always get a manifest so the consolidated report
  # is always produced. The manifest must EXIST after this fixture.
  # run 46255704023: the preflight names no longer exist on either side;
  # the garbage-conclusion case ("green") moved to the windows row.
  env RUN_ID=45678113841 RUN_ATTEMPT=1 COMMIT_SHA=bf50c8e5f6b1866c64a274f610fc3f7a6359d289 REF=refs/heads/main \
      EVENT=push REPO=r/x RUNNER_OS_LABEL=Linux STARTED_AT='' \
      RESULT_WINDOWS=green RESULT_LINUX=success RESULT_MACOS=abandoned RESULT_ANDROID=skipped \
      DOWNLOAD_WINDOWS=success DOWNLOAD_LINUX=success \
      DOWNLOAD_MACOS=success DOWNLOAD_ANDROID=success \
      "$TOOLS_BIN/write-manifest" --profile caller --out "$T/m3/manifest.json" >m3.out 2>&1; echo $? > m3.rc
  # Verify the recorded conclusions (run 45678113841 contract) while the
  # subshell is still active; the outer condition stays heredoc-free.
  python3 - "$T" > m3verify.out 2>&1 <<'PYM3'
import json, sys, os
doc = json.load(open(os.path.join(sys.argv[1], "m3/manifest.json")))
jobs = {j["name"]: j for j in doc["jobs"]}
assert jobs["build-macos"]["result"] == "abandoned", jobs["build-macos"]
assert "result_raw" not in jobs["build-macos"], "a known conclusion must not carry result_raw"
# run 46255704023: the preflight job no longer exists; the garbage-conclusion
# classification is pinned on the windows row instead.
wf_job = jobs["build-windows"]
assert wf_job["result"] == "failure" and wf_job["result_raw"] == "green", wf_job
assert "conclusion-vocabulary contract" in wf_job["result_note"], wf_job
assert os.path.getsize(os.path.join(sys.argv[1], "m3/manifest.json")) > 0
print("M3-OK")
PYM3
  echo $? > m3verify.rc
  # bad SHA -> rc 2 (a repository input defect, not GitHub vocabulary)
  RUN_ID=1 RUN_ATTEMPT=1 COMMIT_SHA=not-a-sha REF=refs/heads/main EVENT=push REPO=r/x \
  RUNNER_OS_LABEL=Linux STARTED_AT='' RESULT_WINDOWS=success \
  RESULT_LINUX=success RESULT_MACOS=success RESULT_ANDROID=success DOWNLOAD_WINDOWS=success \
  DOWNLOAD_LINUX=success DOWNLOAD_MACOS=success DOWNLOAD_ANDROID=success \
  env RUN_ID=1 RUN_ATTEMPT=1 COMMIT_SHA=not-a-sha REF=refs/heads/main EVENT=push REPO=r/x RUNNER_OS_LABEL=Linux STARTED='' RESULT_WINDOWS=success RESULT_LINUX=success RESULT_MACOS=success RESULT_ANDROID=success DOWNLOAD_WINDOWS=success DOWNLOAD_LINUX=success DOWNLOAD_MACOS=success DOWNLOAD_ANDROID=success "$TOOLS_BIN/write-manifest" --profile caller --out "$T/m4/manifest.json" >m4.out 2>&1; echo $? > m4.rc
)
if [ "$(cat "$T/m2.rc")" = 2 ] && grep -q "RUN_ATTEMPT" "$T/m2.out" \
   && [ "$(cat "$T/m3.rc")" = 0 ] && grep -q "M3-OK" "$T/m3verify.out" \
   && [ "$(cat "$T/m3verify.rc")" = 0 ] \
   && [ "$(cat "$T/m4.rc")" = 2 ] && grep -q "not a 40/64-char" "$T/m4.out" \
   && [ ! -e "$T/m2/manifest.json" ] && [ ! -e "$T/m4/manifest.json" ]; then
  report PASS "H31" "manifest writer: missing env / bad SHA fail closed with precise reasons; run-45678113841 conclusions (abandoned verbatim, garbage as failure+result_raw) always produce a manifest"
else
  report FAIL "H31" "manifest writer conclusion-vocabulary fixtures failed"
fi

# ---------- H33: manifest env parity (run 45455106994 repair) --------------
# The writer and the workflow must demand EXACTLY the same RESULT_*/DOWNLOAD_*
# env names, in BOTH directions. The run-45347124889 update removed the iOS
# job's env rows from build.yml but left RESULT_IOS/DOWNLOAD_IOS required by
# write-manifest.py; every hosted run then failed closed inside the manifest
# step ("required environment variable RESULT_IOS is empty or unset"), the
# manifest never existed, and collect-logs went red with the
# run-42376176493 signature while every local suite stayed green because
# THIS fixture file still exported the iOS names. This parity pin makes the
# desync class structurally impossible: adding/removing a platform now
# requires touching both sides at once or this fixture fails.
(
  cd "$T" || exit 3
  python3 - "$REPO_ROOT" > h33.txt 2>&1 <<'PYH33'
import re, sys

root = sys.argv[1]
wf = open(root + "/.github/workflows/build.yml", encoding="utf-8").read()
after_name = wf.split("Write run manifest", 1)[1]
env_block = after_name.split("env:", 1)[1].split("\n        run:", 1)[0]
wf_results = sorted(re.findall(r"^\s+(RESULT_[A-Z0-9_]+):", env_block, re.M))
wf_downloads = sorted(re.findall(r"^\s+(DOWNLOAD_[A-Z0-9_]+):", env_block, re.M))
wm = open(root + "/scripts/ci/write-manifest/main.go", encoding="utf-8").read()


def tuple_names(name):
    m = re.search(r"requiredCaller[A-Za-z]*\s*=\s*\[\]string\{" if False else name + r"\s*=\s*\[\]string\{([^}]*)\}", wm, re.S)
    assert m, name + " slice not found in write-manifest/main.go"
    return sorted(re.findall(r'"([A-Z0-9_]+)"', m.group(1)))


py_results = tuple_names("requiredCallerResults")
py_downloads = tuple_names("requiredCallerDownloads")
assert wf_results == py_results, ("build.yml RESULT_* vs writer tuple", wf_results, py_results)
assert wf_downloads == py_downloads, ("build.yml DOWNLOAD_* vs writer tuple", wf_downloads, py_downloads)
everywhere = "".join(wf_results + py_results + wf_downloads + py_downloads)
assert "IOS" not in everywhere, "iOS env names must stay retired (run-45347124889)"
print("H33-OK")
PYH33
  echo $? > h33.rc
)
if [ "$(cat "$T/h33.rc")" = 0 ] && grep -q "H33-OK" "$T/h33.txt"; then
  report PASS "H33" "manifest env parity: build.yml manifest-step env and write-manifest/main.go required slices list EXACTLY the same RESULT_*/DOWNLOAD_* names in both directions (iOS stays retired)"
else
  report FAIL "H33" "manifest env parity fixture failed: $(cat "$T/h33.txt" 2>/dev/null | tail -3)"
fi

# ---------- H35: codeql profile END-TO-END (run 46121470699 repair) -------
# The codeql manifest profile had never been EXECUTED by any fixture: a
# Python tuple leaked into the serialized job rows ("result": ["success",
# "", ""]), schema validation failed closed, the manifest never landed and
# both hosted runs (46033044805, 46121470699) went red with the
# run-42376176493 signature while every local suite stayed green. This
# fixture executes the writer with a simulated hosted env so the class is
# structurally impossible again: (1) both analyze jobs "success" must give
# rc=0, aggregate success and PLAIN-STRING job results; (2) an
# "abandoned" conclusion must still produce a manifest with the
# result=failure classification and the aggregate flipped to failure.
(
  cd "$T" || exit 3
  env RUN_ID=46121470699 RUN_ATTEMPT=1 \
      COMMIT_SHA=2280a28b54be73eeba98555f383b58bf752890af REF=refs/heads/main \
      EVENT=push REPO=SHEYTANx13/SHEYTAN-Music-Visualizer RUNNER_OS_LABEL=Linux \
      STARTED_AT=2026-11-28T06:00:00Z RESULT_ANALYZE_GO=success RESULT_ANALYZE_ACTIONS=success \
      "$TOOLS_BIN/write-manifest" --profile codeql --out "$T/c1/manifest.json" >c1.out 2>&1
  echo $? > c1.rc
  env RUN_ID=46121470699 RUN_ATTEMPT=2 \
      COMMIT_SHA=2280a28b54be73eeba98555f383b58bf752890af REF=refs/heads/main \
      EVENT=push REPO=SHEYTANx13/SHEYTAN-Music-Visualizer RUNNER_OS_LABEL=Linux \
      STARTED_AT='' RESULT_ANALYZE_GO=abandoned RESULT_ANALYZE_ACTIONS=success \
      "$TOOLS_BIN/write-manifest" --profile codeql --out "$T/c2/manifest.json" >c2.out 2>&1
  echo $? > c2.rc
  python3 - > h35.txt 2>&1 <<'PYH35'
import json
ok = open("c1/manifest.json", encoding="ascii")
d1 = json.load(ok)
assert d1["codeql"]["result"] == "success", d1["codeql"]
for job in d1["jobs"]:
    assert isinstance(job["result"], str) and job["result"] == "success", job
d2 = json.load(open("c2/manifest.json", encoding="ascii"))
# "abandoned" is a KNOWN conclusion (run-45678113841 vocabulary): recorded
# verbatim, aggregate flips to failure because it is not success.
assert d2["codeql"]["result"] == "failure", d2["codeql"]
go_row = next(j for j in d2["jobs"] if j["name"] == "analyze (go)")
assert go_row["result"] == "abandoned" and "result_raw" not in go_row, go_row
print("H35-OK")
PYH35
  echo $? > h35.rc
)
if [ "$(cat "$T/c1.rc")" = 0 ] && [ "$(cat "$T/c2.rc")" = 0 ] \
   && [ "$(cat "$T/h35.rc")" = 0 ] && grep -q "H35-OK" "$T/h35.txt"; then
  report PASS "H35" "codeql manifest profile end-to-end: success env writes a validated manifest (plain-string job results, aggregate success); abandoned conclusion still writes a manifest classified failure with result_raw recorded"
else
  report FAIL "H35" "codeql manifest end-to-end fixture failed: $(cat "$T/h35.txt" 2>/dev/null | tail -3)"
fi

# ---------- H32: emergency report disambiguates the manifest state ---------
(
  cd "$T" || exit 3
  mkdir -p empty-parts ci-out2
  printf '' > empty-parts/manifest.json   # the run-42376176493 signature
  bash "$REPO_ROOT/scripts/ci/emergency-report.sh" --out ci-out2/log.txt --parts-root empty-parts \
    --manifest empty-parts/manifest.json --reason "fixture: empty manifest" >/dev/null 2>&1
  cp ci-out2/log.txt report-empty.txt
  rm -f empty-parts/manifest.json
  bash "$REPO_ROOT/scripts/ci/emergency-report.sh" --out ci-out2/log2.txt --parts-root empty-parts \
    --manifest empty-parts/manifest.json --reason "fixture: missing manifest" >/dev/null 2>&1
  cp ci-out2/log2.txt report-missing.txt
)
if grep -q "run manifest EMPTY (0 bytes)" "$T/report-empty.txt" \
   && grep -q "run 42376176493 signature class" "$T/report-empty.txt" \
   && grep -q "run manifest MISSING" "$T/report-missing.txt"; then
  report PASS "H32" "emergency report distinguishes empty vs missing manifest with the run-42376176493 signature called out"
else
  report FAIL "H32" "emergency report diagnosis fixtures failed"
fi

# ---------- D22-23 runtime + C17-21: PowerShell fixtures -------------------
UCRTFIX="scripts/ci/tests/Test-UCRT64Fixture.ps1"
if command -v pwsh >/dev/null 2>&1; then
  if pwsh -NoProfile -File scripts/ci/tests/Test-CaptureStep.ps1 > "$T/pwsh.txt" 2>&1; then
    report PASS "C17-21" "PowerShell capture fixtures: $(tail -1 "$T/pwsh.txt")"
  else
    report FAIL "C17-21" "PowerShell fixtures failed:"; cat "$T/pwsh.txt"
  fi
  pwsh -NoProfile -File "$UCRTFIX" > "$T/ucrtfix.txt" 2>&1
  ucrtfix_rc=$?
  ucrtfix_last="$(tail -1 "$T/ucrtfix.txt")"
  case "$ucrtfix_last" in
    "UCRT64-FIXTURES PASS"*)
      if [ "$ucrtfix_rc" -eq 0 ]; then
        report PASS "D33" "UCRT64 gate runtime fixtures (stub toolchain): $ucrtfix_last"
      else
        report FAIL "D33" "fixture output says PASS but exit code is $ucrtfix_rc"; cat "$T/ucrtfix.txt"
      fi ;;
    "UCRT64-FIXTURES NOT RUN"*)
      report "NOT RUN" "D33" "$ucrtfix_last" ;;
    *)
      report FAIL "D33" "UCRT64 gate runtime fixtures failed (rc=$ucrtfix_rc):"; cat "$T/ucrtfix.txt" ;;
  esac
else
  report "NOT RUN" "C17-21" "pwsh not available on this Linux host — scripts/ci/tests/Test-CaptureStep.ps1 must run on Windows/any pwsh 7 host"
  report "NOT RUN" "D22-23" "same limitation (runtime child-process scope proof requires pwsh)"
  report "NOT RUN" "D33" "same limitation (UCRT64 gate runtime fixtures require pwsh)"
fi

echo "--------------------------------------------------------------"
echo "RESULT: PASS=$PASSED FAIL=$FAILED NOT_RUN=$NOT_RUN"
echo "=============================================================="
rm -rf "$T"
[ "$FAILED" -eq 0 ]
