#!/usr/bin/env bash
# publish-gate.sh — the publisher's re-validation + staging step body, with
# the explicit BETA-OPTIONAL publication policy (run 47677074549 mission).
#
# Hosted evidence (run 47677074549, commit 14943f5): every required gate was
# green (build-windows, build-linux, build-macos, build-android, collect-logs,
# final-verdict) and the run still went RED because this step — the very last
# job — failed inside candidate re-validation. The repository is in BETA: the
# four product artifacts are candidates, not releases, and the owner's exact
# task order is that a publication-stage refusal must NOT redden the run.
#
# Policy (documented in .github/workflows/build.yml and docs/ci.md):
#   - Publication itself stays FAIL-CLOSED: invalid candidates are NEVER
#     staged, never renamed, never published as products. That contract is
#     unchanged.
#   - PUBLISH_STRICT=1 (release runs): a re-validation refusal exits 1 and
#     fails the job exactly as before this update.
#   - Default (beta runs): a refusal records the truthful BLOCKED outcome
#     (::warning annotation + step summary + durable ci-logs record + a
#     dedicated evidence artifact uploaded by the workflow), stages NOTHING,
#     skips the product uploads and the post-publication cleanup (the
#     candidate artifacts then remain visible as evidence, the documented
#     delta), and exits 0 so the beta run is not red. The refusal is never
#     reported as a PASS: it is recorded as BLOCKED everywhere the run
#     reports state.
#
# Evidence contract: the validator's complete stdout+stderr is tee'd into
# ci-logs/publish-revalidation.log from the first byte, with the original
# exit code preserved through the tee pipeline, so any future refusal
# carries its own diagnostics without admin log access.
set -Eeuo pipefail

# The validator lives in the repository this script belongs to; candidates/
# live in the workflow workspace (== repo root on hosted runners; a fixture
# sandbox locally). Resolving both explicitly keeps the gate honest in both.
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "${GITHUB_WORKSPACE:-$(pwd)}"
mkdir -p ci-logs final

# Absolute paths (run-48156893106 migration): the pure-Go validator
# runs with its module-root cwd (the go run -C pattern), so the
# workspace-relative candidate paths must be made absolute here.
wz="$PWD/candidates/SHEYTAN-Music-Visualizer-windows-x64.zip"
lt="$PWD/candidates/SHEYTAN-Music-Visualizer-linux-x64.tar.gz"
mt="$PWD/candidates/SHEYTAN-Music-Visualizer-macos-arm64.app.zip"
at="$PWD/candidates/SHEYTAN-Music-Visualizer-android-arm64.apk"

strict="${PUBLISH_STRICT:-0}"
validated="false"
reason=""

# Failure-tolerant listing: a missing candidates/ directory must not abort
# under set -e; the validator itself refuses publication for missing
# candidates (the BLOCKED path below).
find candidates -type f -printf '%P %s bytes\n' 2>/dev/null | sort | tee ci-logs/publish-revalidation.log || true
{
  echo "[section] re-validation (PUBLISH_STRICT=${strict})"
} >> ci-logs/publish-revalidation.log

gh_output="${GITHUB_OUTPUT:-}"

rc=0
(cd "$REPO_ROOT" \
  && env -u GOOS -u GOARCH -u CGO_ENABLED go build -o bin/ci-tools/validate-candidates ./scripts/ci/validate-candidates \
  && "$REPO_ROOT/bin/ci-tools/validate-candidates" "$wz" "$lt" "$mt" "$at") 2>&1 \
  | tee -a ci-logs/publish-revalidation.log || rc=$?
# Preserve the validator's original exit code through the tee pipeline.
if [ "$rc" -eq 0 ]; then
  for f in "$wz" "$lt" "$mt" "$at"; do
    test -s "$f" || { rc=1; echo "ERROR: staged candidate vanished: $f" | tee -a ci-logs/publish-revalidation.log; }
  done
fi

if [ "$rc" -ne 0 ]; then
  reason="candidate re-validation refused publication (validator exit ${rc}); see ci-logs/publish-revalidation.log and the publish-revalidation evidence artifact"
  if [ "$strict" = "1" ]; then
    echo "PUBLICATION REFUSED (strict mode): $reason"
    echo "validated=false"
    exit 1
  fi
  # BETA-OPTIONAL policy: record BLOCKED truthfully; publish nothing; do
  # not redden the run.
  echo "::warning title=Publication BLOCKED (optional in beta)::${reason}"
  {
    echo "PUBLICATION BLOCKED (optional gate in beta): ${reason}"
    echo "Products staged: NONE. Candidate artifacts remain visible as evidence (documented delta)."
    date -u '+blocked_utc=%Y-%m-%dT%H:%M:%SZ'
  } | tee -a ci-logs/publish-revalidation.log
  if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
    {
      echo "### publish-products outcome"
      echo "- **BLOCKED (optional in beta):** ${reason}"
      echo "- No product artifacts were published; candidate artifacts remain visible as evidence."
      date -u '+- blocked_utc=%Y-%m-%dT%H:%M:%SZ'
    } >> "$GITHUB_STEP_SUMMARY"
  fi
  echo "validated=false"
  if [ -n "$gh_output" ]; then
    {
      echo "validated=false"
      echo "reason=${reason}"
    } >> "$gh_output"
  fi
  exit 0
fi

echo "[section] staging final canonical names" | tee -a ci-logs/publish-revalidation.log
cp "$wz" final/SHEYTAN-Music-Visualizer-windows-x64.zip
cp "$lt" final/SHEYTAN-Music-Visualizer-linux-x64.tar.gz
cp "$mt" final/SHEYTAN-Music-Visualizer-macos-arm64.app.zip
cp "$at" final/SHEYTAN-Music-Visualizer-android-arm64.apk
echo "validated=true"
if [ -n "$gh_output" ]; then
  echo "validated=true" >> "$gh_output"
fi
