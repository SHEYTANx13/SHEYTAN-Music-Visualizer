#!/usr/bin/env bash
# final-verdict.sh — THE fail-closed evaluation of every required gate.
#
# Single authority for the final-verdict job in
# .github/workflows/build.yml (run-46792408706 fixture refactor). The
# workflow step maps every required gate's `${{ needs.<gate>.result }}`
# to one literal RESULT_* environment variable and calls this script;
# scripts/ci/tests/test-final-verdict-matrix.sh runs THIS EXACT FILE
# against deterministic fixtures, so hosted CI and the fixture suite
# can never diverge.
#
# PRIORITY-B FINAL VERDICT CONTRACT: every REQUIRED evidence gate must
# have succeeded. A skipped, blocked, cancelled, abandoned or unknown
# required gate is NOT a pass. if: always() on the verdict job only
# guarantees the truthful report, never success.
#
# Required gates (run 46255704023 update): build-windows, build-linux,
# build-macos, build-android (real arm64 APK) and collect-logs.
# publish-products runs AFTER this verdict by explicit task order (the
# very last job); its own conclusion reddens the run when a publication
# step fails, and it is skipped unless every required gate above is
# green. (The iOS compile smoke was removed by the run-45347124889
# update: iOS is not a supported target at this stage. The hosted
# preflight job was removed by the run-46255704023 task order.)
#
# OPTIONAL-GATE POLICY (explicit, per the run-46792408706 mission):
# this workflow defines NO optional gates. There is intentionally no
# result value that passes except exactly "success"; a missing/empty
# RESULT_* variable classifies as "unknown" and fails the verdict.
# CodeQL runs as the independent codeql workflow
# (.github/workflows/codeql.yml); its results are reported there and do
# not gate this build.
set -Eeuo pipefail

failed=0
# Run 43612608237 red-gate repair: each required gate's result is
# selected through a literal scalar key in this case dispatch (never a
# shell loop variable interpolated into a GitHub Actions expression —
# expression interpolation runs ONCE when the step script is generated,
# so a dynamic loop key can never observe per-iteration results). The
# loop variable is named `gate` so it cannot shadow any Actions context
# name. scripts/ci/tests/test-verdict-expression.sh asserts this shape
# statically, with a negative control guarding the detector itself.
for gate in build-windows build-linux build-macos build-android collect-logs; do
  case "$gate" in
    build-windows)     result="${RESULT_BUILD_WINDOWS:-unknown}" ;;
    build-linux)       result="${RESULT_BUILD_LINUX:-unknown}" ;;
    build-macos)       result="${RESULT_BUILD_MACOS:-unknown}" ;;
    build-android)     result="${RESULT_BUILD_ANDROID:-unknown}" ;;
    collect-logs)      result="${RESULT_COLLECT_LOGS:-unknown}" ;;
    *)                 result="unknown" ;;
  esac
  # An empty variable (unmapped gate, upstream expression change) is an
  # unknown conclusion, never a pass.
  if [ -z "${result:-}" ]; then
    result="unknown"
  fi
  echo "${gate}: ${result}"
  if [ "$result" != "success" ]; then
    echo "::error title=Required gate ${gate} did not succeed::result=${result} - see the ${gate} job log and the diagnostics artifact SHEYTAN-Music-Visualizer-all-logs.txt"
    failed=1
  fi
done
if [ "$failed" -ne 0 ]; then
  echo "FINAL VERDICT: RED - one or more required gates failed; the diagnostics artifact was still collected and uploaded (see collect-logs)."
  exit 1
fi
echo "FINAL VERDICT: GREEN - all four product platforms and the consolidated diagnostics are green; publish-products follows as the last job."
echo "CodeQL runs as the independent codeql workflow (.github/workflows/codeql.yml); its results are reported there and do not gate this build."
