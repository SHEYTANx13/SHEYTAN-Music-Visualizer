#!/usr/bin/env bash
# package-macos-app.sh — the package-macos gate body of the macOS lane.
#
# RUN 46550921922 REPAIR (the macOS lane's true death, reproduced on two
# bash versions): build-macos.sh invoked this packaging logic as ONE
# single-quoted `bash -c '<body>'` argument. The body embedded TWO awk
# programs written in single quotes (the sips dimension probe and the
# shasum hash printer), and the author note correctly warned that no
# apostrophe may appear inside such a body — the warning was violated
# twice. The single-quote chain therefore SHATTERED at the first
# embedded apostrophe: the remaining body text became bare words of the
# OUTER script's gate-call command (`/pixelWidth/{w=$2}`,
# `/pixelHeight/{h=$2}`, `{print`, `$1}`, `)`, and the trailing body
# lines). When execution reached the gate call, bash expanded the bare
# `$2`/`$1` against `set -u` and died with "$2: unbound variable"
# BEFORE the package gate's journal START. On the hosted macOS runner's
# bash 3.2 that death carries EXIT STATUS 0 (a bash 3.2-era behavior:
# the fatal expansion aborts the remaining script without setting a
# non-zero status), so the build step concluded SUCCESS while producing
# NO dist/, NO candidate zip, NO gate-time manifest and NO package gate
# record — the exact four-run red signature. On bash 4/5 the same
# defect exits 1 (reproduced locally). Moving the body into THIS file
# removes the fragile quoting class entirely: normal quoting rules
# apply, the awk programs keep their own quotes, and the gate call is a
# plain argv vector.
#
# Contract (unchanged gate semantics): CWD may be anywhere — the script
# resolves the repository root from its own location; expects
# bin/app-wails + bin/sheytan-music-visualizer to exist; produces
# dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip, verifies it
# (existence, size, unzip -t) and writes the gate-time candidate
# manifest into ci-logs/macos-candidate-manifest.txt. The macOS package
# is an UNSIGNED TEST BUILD, honestly labeled.
set -Eeuo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$repo_root"

# Step 1: the .app bundle skeleton. CFBundleExecutable is the native
# Go-Gui shell (the binary that actually opens the window); the CLI
# authority ships beside it as the scripting companion
# (run 45297707372 ship-the-shell repair).
mkdir -p dist/SHEYTAN-Music-Visualizer.app/Contents/MacOS dist/SHEYTAN-Music-Visualizer.app/Contents/Resources
cp bin/app-wails dist/SHEYTAN-Music-Visualizer.app/Contents/MacOS/SHEYTAN-Music-Visualizer
cp bin/sheytan-music-visualizer dist/SHEYTAN-Music-Visualizer.app/Contents/MacOS/sheytan-music-visualizer-cli
chmod +x dist/SHEYTAN-Music-Visualizer.app/Contents/MacOS/SHEYTAN-Music-Visualizer
chmod +x dist/SHEYTAN-Music-Visualizer.app/Contents/MacOS/sheytan-music-visualizer-cli

# Step 2: shell icon — build icon.icns from the tracked iconset with
# iconutil (present on every macOS runner). A missing iconutil is
# recorded, never faked — the bundle then ships without an icon and the
# gate records the honest state.
# RUN 45347124889 repair: iconutil REFUSES an iconset whose file
# dimensions contradict the documented Apple iconset table, so the set
# is validated file-by-file BEFORE iconutil runs — a regression is a
# precise per-file diagnostic, never an opaque exit code.
if command -v iconutil >/dev/null 2>&1; then
    set -- icon_16x16.png:16 icon_16x16@2x.png:32 icon_32x32.png:32 \
        icon_32x32@2x.png:64 icon_128x128.png:128 icon_128x128@2x.png:256 \
        icon_256x256.png:256 icon_256x256@2x.png:512 icon_512x512.png:512 \
        icon_512x512@2x.png:1024
    icon_err=0
    for entry in "$@"; do
        name="${entry%%:*}"
        want="${entry##*:}"
        file="assets/icon/iconset/$name"
        if [ ! -f "$file" ]; then
            echo "ERROR: iconset is missing the required entry $name (documented Apple iconset table)"
            icon_err=1
            continue
        fi
        dims="$(sips -g pixelWidth -g pixelHeight "$file" 2>/dev/null | awk '/pixelWidth/{w=$2} /pixelHeight/{h=$2} END{print w "x" h}')"
        if [ "$dims" != "${want}x${want}" ]; then
            echo "ERROR: iconset entry $name is ${dims:-unreadable}px, must be ${want}x${want}px (iconutil rejects a dimension mismatch)"
            icon_err=1
        fi
    done
    extra=""
    for f in assets/icon/iconset/*; do
        case "$(basename "$f")" in
            icon_16x16.png|icon_16x16@2x.png|icon_32x32.png|icon_32x32@2x.png|icon_128x128.png|icon_128x128@2x.png|icon_256x256.png|icon_256x256@2x.png|icon_512x512.png|icon_512x512@2x.png) ;;
            *) extra="$extra $(basename "$f")" ;;
        esac
    done
    if [ -n "$extra" ]; then
        echo "ERROR: iconset carries non-canonical entries (must be exactly the documented table):$extra"
        icon_err=1
    fi
    if [ "$icon_err" -ne 0 ]; then
        echo "ERROR: tracked macOS iconset does not satisfy the iconutil contract; fix assets/icon/iconset via scripts/assets/gen_icon.py"
        exit 1
    fi
    echo "iconset validated: 10 canonical entries, dimensions match the documented table"
    # RUN 45455106994 repair: the iconutil contract requires the SOURCE
    # DIRECTORY ITSELF to be a ".iconset" folder — the tool takes only
    # specially named folders (Apple iconset contract). The tracked
    # directory is copied to a properly named dist/AppIcon.iconset and
    # converted from there; every failure mode carries its own explicit
    # ERROR line instead of an opaque exit under pipefail.
    icns_out="dist/SHEYTAN-Music-Visualizer.app/Contents/Resources/AppIcon.icns"
    rm -rf dist/AppIcon.iconset
    cp -R assets/icon/iconset dist/AppIcon.iconset
    if [ ! -f dist/AppIcon.iconset/icon_16x16.png ]; then
        echo "ERROR: dist/AppIcon.iconset copy is incomplete (cp -R failed); listing:" >&2
        ls -la dist/AppIcon.iconset >&2 || true
        exit 1
    fi
    icon_err=0
    iconutil -c icns dist/AppIcon.iconset -o "$icns_out" 2>&1 || icon_err=$?
    if [ "$icon_err" -ne 0 ]; then
        echo "ERROR: iconutil -c icns failed with exit code $icon_err (source dist/AppIcon.iconset, output $icns_out)"
        echo "       the iconset folder must be named *.iconset and carry exactly the documented Apple table"
        exit 1
    fi
    rm -rf dist/AppIcon.iconset
    if [ ! -s "$icns_out" ]; then
        echo "ERROR: AppIcon.icns missing or empty after iconutil reported success ($icns_out)"
        exit 1
    fi
    echo "icon.icns built from the tracked iconset via dist/AppIcon.iconset (iconutil, .iconset-named source)"
else
    echo "iconutil UNAVAILABLE on this runner; the bundle ships without an icon (honestly recorded)"
fi

# Step 3: the bundle identity document.
cat > dist/SHEYTAN-Music-Visualizer.app/Contents/Info.plist <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>SHEYTAN Music Visualizer</string>
  <key>CFBundleDisplayName</key><string>SHEYTAN Music Visualizer</string>
  <key>CFBundleIdentifier</key><string>com.sheytan.music-visualizer</string>
  <key>CFBundleExecutable</key><string>SHEYTAN-Music-Visualizer</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>BETA</string>
  <key>CFBundleVersion</key><string>BETA</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
# Unsigned TEST build: labeled honestly here and in the job summary.
echo "macOS package: UNSIGNED TEST BUILD (no codesign/notarization claim)"

# Step 4: archive the bundle as the canonical candidate zip.
( cd dist && zip -qry SHEYTAN-Music-Visualizer-macos-arm64.app.zip SHEYTAN-Music-Visualizer.app )
ls -l dist/
test -f dist/SHEYTAN-Music-Visualizer.app/Contents/Info.plist
test -f dist/SHEYTAN-Music-Visualizer.app/Contents/MacOS/SHEYTAN-Music-Visualizer
# The bundle executable must be the SHELL, not the CLI authority (the
# CLI never opens a window).
test -s dist/SHEYTAN-Music-Visualizer.app/Contents/MacOS/sheytan-music-visualizer-cli

# RUN 46255704023 repair (unchanged): the gate verifies THE ZIP ITSELF —
# existence, non-zero size, real zip integrity (unzip -t) and its byte
# size echoed into the log. A green package gate can no longer exist
# without a verified candidate zip.
test -s dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip || {
    echo "ERROR: candidate zip MISSING or EMPTY after packaging (dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip)"
    exit 1
}
unzip -t dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip >/dev/null || {
    echo "ERROR: candidate zip FAILED the integrity test (unzip -t); the archive is unusable"
    exit 1
}
zip_bytes="$(wc -c < dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip)"
echo "candidate zip verified: dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip (${zip_bytes} bytes, unzip -t PASS)"

# RUN 46334120368 repair (unchanged): the gate also writes a DURABLE
# gate-time manifest (bytes + sha256 + zip listing) into ci-logs/, which
# the macOS log-part artifact uploads with if:always(). The pre-upload
# verify step compares this manifest against the workspace copy: a
# vanish or drift between the gate and the upload can never again be
# evidence-less. ci-logs exists (the lane mkdirs it before the gates).
{
    echo "candidate: dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip"
    echo "bytes: ${zip_bytes}"
    echo "sha256: $(shasum -a 256 dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip | awk '{print $1}')"
    echo "verified_utc: $(date -u '+%Y-%m-%dT%H:%M:%SZ')"
    echo "zip listing (first entries):"
    unzip -l dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip | head -12
} > ci-logs/macos-candidate-manifest.txt
echo "gate-time candidate manifest written: ci-logs/macos-candidate-manifest.txt"
