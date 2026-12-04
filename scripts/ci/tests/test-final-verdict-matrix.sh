#!/usr/bin/env bash
# test-final-verdict-matrix.sh — deterministic workflow-verdict fixtures
# for the final-verdict gate (run-46792408706 mission, §3).
#
# The final-verdict job in .github/workflows/build.yml evaluates the
# required gates through scripts/ci/final-verdict.sh. These fixtures
# run THAT EXACT FILE against the required scenario matrix, so the
# hosted gate and the fixtures can never diverge:
#
#   | Scenario                                | Expected final verdict |
#   |-----------------------------------------|------------------------|
#   | All required gates successful           | PASS                   |
#   | One required gate failed                | FAIL                   |
#   | One required gate cancelled             | FAIL                   |
#   | One required gate abandoned             | FAIL                   |
#   | Required gate result missing or unknown | FAIL                   |
#   | Required log evidence missing (rc=1/2)  | FAIL (collect-logs)    |
#   | Explicitly optional job skipped         | FAIL (policy: no       |
#   |                                         | optional gates exist)  |
#
# Fail-closed contract: the ONLY passing result value is exactly
# "success". A skipped/blocked required gate is never a pass; an unset
# or empty RESULT_* variable classifies as "unknown" and fails.
#
# Exit 0 = the whole matrix conforms; 1 = the verdict authority is
# broken (and the hosted final-verdict gate would inherit the defect).
set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
VERDICT="$SCRIPT_DIR/../final-verdict.sh"
if [ ! -f "$VERDICT" ]; then
  echo "ERROR: verdict authority not found: $VERDICT"
  exit 1
fi

GATES="build-windows build-linux build-macos build-android collect-logs"
fail=0
checks=0

expect() {
  # expect <description> <expected-exit> [RESULT_VAR=value ...]
  local desc="$1" expected="$2"
  shift 2
  local out rc
  # The verdict under test exits non-zero by design in most scenarios;
  # capture the status explicitly (an assignment from command
  # substitution would otherwise trip this test's own set -e).
  rc=0
  out="$(env "$@" bash "$VERDICT" 2>&1)" || rc=$?
  checks=$((checks + 1))
  if [ "$rc" -ne "$expected" ]; then
    echo "FAIL: $desc — expected exit $expected, got $rc"
    echo "--- verdict output ---"
    printf '%s\n' "$out"
    echo "----------------------"
    fail=1
  else
    echo "ok: $desc (exit $rc)"
  fi
}

# 1. All required gates successful → PASS.
expect "all gates success" 0 \
  RESULT_BUILD_WINDOWS=success RESULT_BUILD_LINUX=success \
  RESULT_BUILD_MACOS=success RESULT_BUILD_ANDROID=success \
  RESULT_COLLECT_LOGS=success

# 2-6. One required gate in every non-success conclusion → FAIL.
for bad in failure cancelled abandoned skipped unknown; do
  for gate in $GATES; do
    args=()
    for g in $GATES; do
      case "$g" in
        build-windows) v=RESULT_BUILD_WINDOWS ;;
        build-linux)   v=RESULT_BUILD_LINUX ;;
        build-macos)   v=RESULT_BUILD_MACOS ;;
        build-android) v=RESULT_BUILD_ANDROID ;;
        collect-logs)  v=RESULT_COLLECT_LOGS ;;
      esac
      if [ "$g" = "$gate" ]; then args+=("$v=$bad"); else args+=("$v=success"); fi
    done
    expect "required gate '$gate' $bad" 1 "${args[@]}"
  done
done

# 7. Required gate result MISSING (unset variable) → FAIL.
expect "required gate 'build-windows' result missing" 1 \
  RESULT_BUILD_LINUX=success RESULT_BUILD_MACOS=success \
  RESULT_BUILD_ANDROID=success RESULT_COLLECT_LOGS=success
expect "required gate 'collect-logs' result missing" 1 \
  RESULT_BUILD_WINDOWS=success RESULT_BUILD_LINUX=success \
  RESULT_BUILD_MACOS=success RESULT_BUILD_ANDROID=success

# 8. EMPTY result value (an upstream expression regression) → FAIL.
expect "required gate 'build-macos' result empty" 1 \
  RESULT_BUILD_WINDOWS=success RESULT_BUILD_LINUX=success \
  RESULT_BUILD_MACOS= RESULT_BUILD_ANDROID=success RESULT_COLLECT_LOGS=success

# 9. Required log evidence missing = collect-logs incomplete/hard-error
#    (collector rc 1/2 → job conclusion failure) → FAIL.
expect "collect-logs incomplete coverage (failure)" 1 \
  RESULT_BUILD_WINDOWS=success RESULT_BUILD_LINUX=success \
  RESULT_BUILD_MACOS=success RESULT_BUILD_ANDROID=success \
  RESULT_COLLECT_LOGS=failure

# 10. Policy: NO optional gates exist. A skipped lane is never a pass —
#     covered above; the negative control here proves the fixture
#     harness itself still detects a broken verdict (rot guard).
out="$(RESULT_BUILD_WINDOWS=success RESULT_BUILD_LINUX=success \
       RESULT_BUILD_MACOS=success RESULT_BUILD_ANDROID=success \
       RESULT_COLLECT_LOGS=success bash "$VERDICT" 2>&1)" || {
  echo "FAIL: negative control — the verdict authority rejected an all-green matrix"
  fail=1
}
checks=$((checks + 1))
case "$out" in
  *"FINAL VERDICT: GREEN"*) echo "ok: negative control — all-green matrix prints the GREEN verdict" ;;
  *) echo "FAIL: all-green matrix did not print FINAL VERDICT: GREEN"; fail=1 ;;
esac

# 11. The script must carry the fail-closed policy text (documented
#     optional/required policy), so the contract cannot rot silently.
checks=$((checks + 1))
if grep -q "this workflow defines NO optional gates" "$VERDICT"; then
  echo "ok: explicit optional-gate policy documented in the verdict authority"
else
  echo "FAIL: the verdict authority no longer documents the optional-gate policy"
  fail=1
fi

# 12. Run-47039864151 hosted-shape regression: the workflow's
#     final-verdict job must CHECK OUT the repository BEFORE the step
#     that invokes this script. Run 47039864151 failed in exactly the
#     missing-checkout shape: every build lane and the collector were
#     green, then `bash scripts/ci/final-verdict.sh` exited 127 on the
#     fresh hosted runner ("command not found" — no repository files in
#     the workspace), the verdict went red, and publish-products was
#     skipped. The fixture parses the workflow textually (no expression
#     evaluation) and asserts the checkout precedes the script step, so
#     this defect class is locally testable from now on.
ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"
WORKFLOW="$ROOT/.github/workflows/build.yml"
checks=$((checks + 1))
if [ ! -f "$WORKFLOW" ]; then
  echo "FAIL: workflow not found at $WORKFLOW"
  fail=1
else
  job_block="$(awk '/^  final-verdict:/{flag=1; next} flag && /^  publish-products:/{exit} flag' "$WORKFLOW")"
  script_line="$(printf '%s\n' "$job_block" | grep -n 'run: bash scripts/ci/final-verdict.sh' | head -1 | cut -d: -f1)"
  checkout_line="$(printf '%s\n' "$job_block" | grep -n 'uses: actions/checkout@' | head -1 | cut -d: -f1)"
  if [ -z "$script_line" ]; then
    echo "FAIL: the final-verdict job no longer invokes scripts/ci/final-verdict.sh (fixture contract drifted)"
    fail=1
  elif [ -z "$checkout_line" ]; then
    echo "FAIL: run-47039864151 regression — the final-verdict job invokes the verdict script WITHOUT a repository checkout (the hosted exit-127 shape)"
    fail=1
  elif [ "$checkout_line" -ge "$script_line" ]; then
    echo "FAIL: the final-verdict checkout must run BEFORE the verdict script step"
    fail=1
  else
    echo "ok: final-verdict job checks out the repository before invoking the verdict script (run-47039864151 regression guarded)"
  fi
fi

echo "final-verdict matrix: $checks checks run"
if [ "$fail" -ne 0 ]; then
  echo "FAIL: final-verdict matrix fixtures detected a broken verdict authority"
  exit 1
fi
echo "PASS: final-verdict matrix conforms (all-success PASS; failed/cancelled/abandoned/skipped/unknown/missing/empty FAIL; no optional gates)"
