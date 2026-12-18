#!/usr/bin/env bash
# test-publish-artifact-names.sh — deterministic publication-contract
# fixtures for publish-products (run-46792408706 mission, §3).
#
# THE defect this locks in: every lane candidate upload uses the
# direct-delivery mode (archive: false, exactly ONE file path), whose
# documented contract (see the collector's consolidated-report upload
# step in build.yml) is that the artifact is named after the file's
# BASENAME and the `name:` input is IGNORED. publish-products must
# therefore download by the basename (final) names — downloading by the
# symbolic candidate names fails with "Artifact not found" exactly as
# observed in run 46792408706 (all gates green, final publication red).
#
# Fixtures asserted here against the real .github/workflows/build.yml:
#   1. Every lane candidate upload (archive: false) yields an effective
#      artifact name = basename(its path).
#   2. Every publish-products download-artifact name equals one of
#      those effective names (and all four candidates are covered).
#   3. publish-products bootstraps ci-logs BEFORE any step tees into it
#      (the publisher previously failed on every run at its final
#      outcome-record step because ci-logs did not exist).
#   4. NEGATIVE CONTROL: the pre-repair shape (publish downloading by
#      the symbolic candidate name) must be detected as a violation —
#      guards this detector against silent no-op rot.
#
# Exit 0 = conform; 1 = violation detected.
set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"
WF="$REPO_ROOT/.github/workflows/build.yml"
if [ ! -f "$WF" ]; then
  echo "ERROR: workflow not found: $WF"
  exit 1
fi

# Run-50138503001 pure-Go migration: the workflow artifact-name parser is
# the stdlib-only Go tool scripts/ci/wfassert (subcommand artifact-names).
# It maps every lane job's candidate upload to its EFFECTIVE artifact name
# and verifies the publisher downloads by exactly those names.
WFASSERT=""
if [ -x "$REPO_ROOT/bin/ci-tools/wfassert" ]; then
  WFASSERT="$REPO_ROOT/bin/ci-tools/wfassert"
elif command -v go >/dev/null 2>&1; then
  mkdir -p "$REPO_ROOT/bin/ci-tools"
  (cd "$REPO_ROOT" && go build -o bin/ci-tools/wfassert ./scripts/ci/wfassert) && WFASSERT="$REPO_ROOT/bin/ci-tools/wfassert"
fi
[ -n "$WFASSERT" ] || { echo "ERROR: wfassert unavailable (no prebuilt binary and no Go toolchain)"; exit 1; }

check_yaml() {
  "$WFASSERT" artifact-names "$1"
}

if check_yaml "$WF"; then
  echo "ok: real build.yml publication contract conforms"
else
  echo "FAIL: real build.yml publication contract violated"
  exit 1
fi

# NEGATIVE CONTROL: the pre-repair shape must be detected. Build a
# minimal job-shaped fixture with the OLD symbolic download names.
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
cat > "$TMP/broken.yml" <<'YEOF'
jobs:
  build-windows:
    steps:
      - name: Upload the Windows CANDIDATE package
        uses: actions/upload-artifact@v0
        with:
          name: windows-candidate-attempt${{ github.run_attempt }}
          path: dist/SHEYTAN-Music-Visualizer-windows-x64.zip
          archive: false
  build-linux:
    steps:
      - name: Upload the Linux CANDIDATE package
        uses: actions/upload-artifact@v0
        with:
          name: linux-candidate-attempt${{ github.run_attempt }}
          path: dist/SHEYTAN-Music-Visualizer-linux-x64.tar.gz
          archive: false
  build-macos:
    steps:
      - name: Upload the macOS CANDIDATE package
        uses: actions/upload-artifact@v0
        with:
          name: macos-candidate-attempt${{ github.run_attempt }}
          path: dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip
          archive: false
  build-android:
    steps:
      - name: Upload the Android CANDIDATE package
        uses: actions/upload-artifact@v0
        with:
          name: android-candidate-attempt${{ github.run_attempt }}
          path: dist/SHEYTAN-Music-Visualizer-android-arm64.apk
          archive: false
  publish-products:
    steps:
      - name: Download the Windows candidate package
        uses: actions/download-artifact@v0
        with:
          name: windows-candidate-attempt${{ github.run_attempt }}
          path: candidates/
      - name: Record the publication outcome
        run: |
          {
            echo "publisher outcome"
          } | tee ci-logs/publish-products.log
YEOF
if check_yaml "$TMP/broken.yml" >/dev/null 2>&1; then
  echo "FAIL: negative control — the detector no longer flags the pre-repair shape (rot)"
  exit 1
fi
echo "ok: negative control — the pre-repair symbolic-name shape is detected as a violation"
echo "PASS: publication contract fixtures conform (effective-name downloads, publisher bootstrap, negative control)"
