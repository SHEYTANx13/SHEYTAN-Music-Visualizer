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

check_yaml() {
  python3 - "$1" <<'PYEOF'
import os, re, sys

path = sys.argv[1]
text = open(path, encoding="utf-8").read()
lines = text.splitlines()

def job_slice(lines, job_id):
    start = None
    for i, l in enumerate(lines):
        if re.match(r"^  %s:\s*$" % re.escape(job_id), l):
            start = i
            break
    if start is None:
        return None
    end = len(lines)
    for j in range(start + 1, len(lines)):
        if re.match(r"^  [A-Za-z0-9_-]+:\s*$", lines[j]):
            end = j
            break
    return lines[start:end]

def uploads_in(body):
    # upload-artifact steps: capture name, path, archive mode.
    out = []
    i = 0
    while i < len(body):
        if "uses: actions/upload-artifact@" in body[i]:
            block = []
            j = i + 1
            while j < len(body) and not re.match(r"\s+- (name|uses):", body[j]):
                block.append(body[j]); j += 1
            name = path = archive = None
            for l in block:
                m = re.match(r"\s+name:\s*(.+?)\s*$", l)
                if m and name is None: name = m.group(1)
                m = re.match(r"\s+path:\s*(.+?)\s*$", l)
                if m and path is None: path = m.group(1)
                m = re.match(r"\s+archive:\s*(\S+)\s*$", l)
                if m and archive is None: archive = m.group(1)
            out.append((name, path, archive))
            i = j
        else:
            i += 1
    return out

def downloads_in(body):
    out = []
    i = 0
    while i < len(body):
        if "uses: actions/download-artifact@" in body[i]:
            block = []
            j = i + 1
            while j < len(body) and not re.match(r"\s+- (name|uses):", body[j]):
                block.append(body[j]); j += 1
            name = None
            for l in block:
                m = re.match(r"\s+name:\s*(.+?)\s*$", l)
                if m and name is None: name = m.group(1)
            out.append((i, name))
            i = j
        else:
            i += 1
    return out

fail = 0

# Map every lane job's candidate upload to its EFFECTIVE artifact name.
lanes = ["build-windows", "build-linux", "build-macos", "build-android"]
effective = {}      # candidate symbolic name -> effective (basename) name
upload_path_by_base = {}
for lane in lanes:
    body = job_slice(lines, lane)
    if body is None:
        print("FAIL: lane job not found: %s" % lane)
        fail = 1
        continue
    found = False
    for (name, upath, archive) in uploads_in(body):
        if name and "candidate-attempt" in name:
            found = True
            if archive != "false":
                print("FAIL: %s candidate upload is not direct-delivery (archive: %s); "
                      "the basename contract below would not hold" % (lane, archive))
                fail = 1
                continue
            if not upath or "/" not in upath:
                print("FAIL: %s candidate upload has no single file path (%r)" % (lane, upath))
                fail = 1
                continue
            base = os.path.basename(upath.strip())
            effective[name] = base
            upload_path_by_base[base] = lane
    if not found:
        print("FAIL: no candidate upload found in lane %s" % lane)
        fail = 1

if len(effective) != 4:
    print("FAIL: expected exactly 4 lane candidate uploads, saw %d" % len(effective))
    fail = 1

# publish-products must download by the EFFECTIVE names.
pub = job_slice(lines, "publish-products")
if pub is None:
    print("FAIL: publish-products job not found")
    sys.exit(1)
dl = [n for (_i, n) in downloads_in(pub) if n]
if len(dl) != 4:
    print("FAIL: expected exactly 4 publish download steps, saw %d" % len(dl))
    fail = 1
for n in dl:
    if n not in effective.values():
        print("FAIL: publish downloads artifact %r which is NOT an effective "
              "candidate artifact name (effective: %s) — the run-46792408706 "
              "'Artifact not found' defect shape" % (n, sorted(effective.values())))
        fail = 1
    else:
        print("ok: publish download %r matches the effective artifact name of the %s candidate"
              % (n, upload_path_by_base.get(n, "?")))

# Publisher must bootstrap ci-logs before any tee into it.
pub_text = "\n".join(pub)
boot_pos = pub_text.find("bootstrap-logs.sh")
tee_pos = pub_text.find("tee ci-logs/")
if tee_pos == -1:
    print("FAIL: publish-products no longer records its outcome into ci-logs (evidence contract lost)")
    fail = 1
elif boot_pos == -1 or boot_pos > tee_pos:
    print("FAIL: publish-products does not bootstrap ci-logs before writing into it "
          "(the publisher fails on every run at the outcome step)")
    fail = 1
else:
    print("ok: publish-products bootstraps ci-logs before the outcome tee (position %d < %d)"
          % (boot_pos, tee_pos))

sys.exit(1 if fail else 0)
PYEOF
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
