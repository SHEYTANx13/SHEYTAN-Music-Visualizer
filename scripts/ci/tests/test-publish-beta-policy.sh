#!/usr/bin/env bash
# test-publish-beta-policy.sh — deterministic fixtures for the
# BETA-OPTIONAL publication policy (run-47677074549 mission).
#
# Hosted evidence locked in here: run 47677074549 had EVERY required gate
# green (build-windows, build-linux, build-macos, build-android,
# collect-logs, final-verdict) and the run still went RED because the very
# last job (publish-products) refused publication at candidate
# re-validation. The owner's exact task order: the last gate is OPTIONAL
# for publish, and in the current BETA phase it must not redden the run.
#
# The publication DECISION stays fail-closed everywhere: invalid candidates
# are never staged, never renamed, never published as products. What
# changed is the JOB's response to a refusal:
#   - default (beta): record the truthful BLOCKED outcome (annotation +
#     summary + durable ci-logs record), stage NOTHING, exit 0;
#   - PUBLISH_STRICT=1: exit 1 exactly like the pre-policy behavior.
#
# Fixtures executed against the REAL scripts/ci/publish-gate.sh:
#   1. beta + valid candidates   -> exit 0, validated=true, final/ staged
#                                   (fail-closed publication intact).
#   2. beta + refused candidates -> exit 0, validated=false, final/ EMPTY,
#                                   BLOCKED recorded in the log + summary,
#                                   ::warning annotation emitted.
#   3. strict + refused candidates -> exit 1 (fail-closed job preserved).
#   4. build.yml shape: the revalidate step carries the policy env, the
#      four product uploads and the cleanup are gated on
#      steps.revalidate.outputs.validated == 'true'.
#   5. NEGATIVE CONTROL: a gate script whose BLOCKED path exits 1 in beta
#      mode must be detected by this suite (guards the detectors).
#
# Exit 0 = conform; 1 = violation detected.
set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"
GATE="$REPO_ROOT/scripts/ci/publish-gate.sh"
WF="$REPO_ROOT/.github/workflows/build.yml"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

fail=0
note() { echo "  [$1] $2"; }

# Build one valid candidate set (real zips/tar with content markers, >1MiB
# floor where the validator demands it).
make_candidates() {
  local dir="$1"
  mkdir -p "$dir/candidates"
  python3 - "$dir" <<'PYEOF'
import os, sys, zipfile, tarfile
d = sys.argv[1]
c = os.path.join(d, "candidates")

def mkzip(path, content_markers, entries):
    import os as _os
    pad = bytearray(_os.urandom(2 * 1024 * 1024))
    if content_markers:
        pad[0:len(content_markers)] = content_markers
    with zipfile.ZipFile(path, "w", zipfile.ZIP_STORED) as z:
        z.writestr("pad.bin", bytes(pad))
        for n in entries:
            z.writestr(n, b"data" * 100)

def mktar(path, members):
    import tarfile, io, os as _os
    with tarfile.open(path, "w:gz") as t:
        for m in members:
            data = _os.urandom(2 * 1024 * 1024)
            ti = tarfile.TarInfo(m); ti.size = len(data)
            t.addfile(ti, io.BytesIO(data))

mkzip(os.path.join(c, "SHEYTAN-Music-Visualizer-windows-x64.zip"), b"sheytan-music-visualizer", ["SHEYTAN-Music-Visualizer-windows-x64/app.txt"])
# The real gomobile APK carries the markers inside META-INF/MANIFEST.MF
# (writer.go emits 'Name: <entry>' for every zip entry).
mkzip(os.path.join(c, "SHEYTAN-Music-Visualizer-android-arm64.apk"), b"Name: AndroidManifest.xml\r\nSHA1-Digest: x\r\n\r\nName: lib/arm64-v8a/libgojni.so\r\n", ["AndroidManifest.xml", "lib/arm64-v8a/libgojni.so"])
mkzip(os.path.join(c, "SHEYTAN-Music-Visualizer-macos-arm64.app.zip"), None, ["SHEYTAN.app/Contents/Info.plist", "SHEYTAN.app/Contents/MacOS/SHEYTAN"])
mktar(os.path.join(c, "SHEYTAN-Music-Visualizer-linux-x64.tar.gz"), ["SHEYTAN-Music-Visualizer-linux-x64/sheytan-music-visualizer"])
PYEOF
}

# Break one candidate (empty windows package).
break_candidates() {
  local dir="$1"
  mkdir -p "$dir/candidates"
  python3 - "$dir" <<'PYEOF'
import os, sys, zipfile
d = sys.argv[1]
c = os.path.join(d, "candidates")
with zipfile.ZipFile(os.path.join(c, "SHEYTAN-Music-Visualizer-windows-x64.zip"), "w") as z:
    z.writestr("pad.bin", b"no marker here")
with zipfile.ZipFile(os.path.join(c, "SHEYTAN-Music-Visualizer-android-arm64.apk"), "w") as z:
    z.writestr("empty.apk", b"")
with zipfile.ZipFile(os.path.join(c, "SHEYTAN-Music-Visualizer-macos-arm64.app.zip"), "w") as z:
    z.writestr("empty.zip", b"")
import tarfile, io
with tarfile.open(os.path.join(c, "SHEYTAN-Music-Visualizer-linux-x64.tar.gz"), "w:gz") as t:
    data = b"WRONG-TOPLEVEL " * 90000
    ti = tarfile.TarInfo("WRONG-TOPLEVEL/x"); ti.size = len(data)
    t.addfile(ti, io.BytesIO(data))
PYEOF
}

run_gate() {
  local dir="$1"; shift
  mkdir -p "$dir/final" "$dir/ci-logs"
  (cd "$dir" && PUBLISH_STRICT="$1" GITHUB_STEP_SUMMARY="$dir/summary.md" GITHUB_OUTPUT="$dir/output.env" \
    bash "$GATE" > "$dir/stdout.log" 2> "$dir/stderr.log")
  echo $?
}

# Fixture 1: beta + valid -> exit 0, staged.
make_candidates "$TMP/f1"
rc=$(run_gate "$TMP/f1" 0) || rc=$?
if [ "$rc" -eq 0 ] && grep -q "validated=true" "$TMP/f1/output.env" 2>/dev/null \
   && [ -s "$TMP/f1/final/SHEYTAN-Music-Visualizer-windows-x64.zip" ]; then
  note "PASS" "fixture 1: beta + valid candidates -> exit 0, validated=true, products staged"
else
  note "FAIL" "fixture 1: beta + valid candidates (rc=$rc)"; fail=1
fi

# Fixture 2: beta + refused -> exit 0, nothing staged, BLOCKED recorded.
break_candidates "$TMP/f2"
rc=$(run_gate "$TMP/f2" 0) || rc=$?
if [ "$rc" -eq 0 ] && grep -q "validated=false" "$TMP/f2/output.env" 2>/dev/null \
   && [ ! -s "$TMP/f2/final/SHEYTAN-Music-Visualizer-windows-x64.zip" ] \
   && grep -q "PUBLICATION BLOCKED" "$TMP/f2/ci-logs/publish-revalidation.log" \
   && grep -q "BLOCKED" "$TMP/f2/summary.md" \
   && grep -q "::warning" "$TMP/f2/stdout.log"; then
  note "PASS" "fixture 2: beta + refused -> exit 0, BLOCKED recorded, nothing published"
else
  note "FAIL" "fixture 2: beta + refused (rc=$rc)"; fail=1
fi

# Fixture 3: strict + refused -> exit 1.
break_candidates "$TMP/f3"
rc=$(run_gate "$TMP/f3" 1) || rc=$?
if [ "$rc" -ne 0 ]; then
  note "PASS" "fixture 3: PUBLISH_STRICT=1 + refused -> exit $rc (fail-closed preserved)"
else
  note "FAIL" "fixture 3: strict mode did not fail closed"; fail=1
fi

# Fixture 4: build.yml shape gates.
shape_fail=0
grep -q "PUBLISH_STRICT: \${{ vars.PUBLISH_STRICT || '0' }}" "$WF" || shape_fail=1
grep -q "steps.revalidate.outputs.validated == 'true'" "$WF" || shape_fail=1
grep -q "publish-revalidation-attempt" "$WF" || shape_fail=1
[ "$(grep -c "steps.revalidate.outputs.validated == 'true'" "$WF")" -ge 5 ] || shape_fail=1
if [ "$shape_fail" -eq 0 ]; then
  note "PASS" "fixture 4: build.yml wires the policy env + gates uploads/cleanup on validated"
else
  note "FAIL" "fixture 4: build.yml shape"; fail=1
fi

# Fixture 5: NEGATIVE CONTROL — a beta gate that exits 1 on refusal must be
# detected (i.e., the suite's expectations must catch the pre-policy shape).
if sed 's/exit 0$/exit 1/' "$GATE" > "$TMP/broken-gate.sh" 2>/dev/null \
   && grep -q 'exit 1' "$TMP/broken-gate.sh"; then
  mkdir -p "$TMP/f5" "$TMP/f5/candidates"
  printf 'not-a-zip' > "$TMP/f5/candidates/SHEYTAN-Music-Visualizer-windows-x64.zip"
  rc=0
  (cd "$TMP/f5" && PUBLISH_STRICT=0 bash "$TMP/broken-gate.sh" > /dev/null 2>&1) || rc=$?
  if [ "$rc" -ne 0 ]; then
    note "PASS" "fixture 5: negative control detected (mutated gate fails the beta expectation)"
  else
    note "FAIL" "fixture 5: negative control not detected"; fail=1
  fi
else
  note "FAIL" "fixture 5: mutation setup failed"; fail=1
fi

if [ "$fail" -ne 0 ]; then
  echo "test-publish-beta-policy: FAIL"
  exit 1
fi
echo "test-publish-beta-policy: PASS (beta-optional publication policy verified)"
