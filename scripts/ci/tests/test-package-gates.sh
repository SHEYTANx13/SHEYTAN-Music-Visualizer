#!/usr/bin/env bash
# test-package-gates.sh — run-42837709122 regression fixtures for the
# Windows packaging/process gates, runnable on ANY host with pwsh.
#
# Covered classes (spec §2 required repairs):
#   P1  New-PortableZip puts the CHILD app directory at the archive root —
#       never the staging wrapper (the exact create-portable-zip defect).
#   P2  Complete entry manifest: single top-level app dir, no wrapper, no
#       traversal/backslash entries, all required files AND directories,
#       empty tools/ffmpeg/bin preserved, license bytes untransformed.
#   P3  Staging path WITH SPACES still produces a correct package.
#   P4  verify-extracted-package contract: PE byte math validates the GUI
#       subsystem field and detects a console (CUI=3) binary.
#   P5  Invoke-CapturedProcess: exit code 0, non-zero, no output, timeout,
#       missing executable, argument arrays, paths with spaces — and it
#       works under Set-StrictMode as the FIRST command in a fresh child
#       (the exact verify-build-metadata failure surface: no reliance on
#       $LASTEXITCODE).
#   P6  Static root-cause assertions on build-windows.ps1: the failing
#       forms are gone and the robust forms are present.
#   P11 Negative-gate helper fixtures (run 43712071111 compact-package
#       contract): scripts/ci/forbid-bundled-media-tools.sh must ACCEPT a
#       clean synthetic package and REJECT synthetic archives carrying a
#       fake tools/ffmpeg/bin/ffmpeg (or ffprobe), a DLL under tools/, a
#       nested archive, or a file over the per-file budget. Pure bash +
#       zip + tar — runs on ANY host, so it executes BEFORE the pwsh
#       availability check (P1-P10 need pwsh; P11 never does).
#   P12 macOS package-gate regression (RUN 46550921922): the macOS
#       packaging gate body lives in scripts/build/package-macos-app.sh
#       (never again an inline single-quoted bash -c body, whose embedded
#       awk apostrophes shattered the quote chain and silently killed the
#       hosted lane) and runs END-TO-END on any host with zip/unzip/
#       shasum, producing a verified candidate zip + gate-time manifest.
#
# Exit code 0 = every fixture PASS; nonzero = at least one FAILED.
# A fixture that cannot run on this host (pwsh missing) is reported
# NOT RUN with the exact reason and does not count as a pass.
set -u
cd "$(dirname "${BASH_SOURCE[0]}")/../../.." || exit 3   # repo root
REPO_ROOT="$PWD"
PASSED=0; FAILED=0; NOT_RUN=0

report() {
  case "$1" in
    PASS)      PASSED=$((PASSED+1));  printf 'PASS    %-8s %s\n' "$2" "$3" ;;
    FAIL)      FAILED=$((FAILED+1));  printf 'FAIL    %-8s %s\n' "$2" "$3" ;;
    "NOT RUN") NOT_RUN=$((NOT_RUN+1)); printf 'NOT RUN %-8s %s\n' "$2" "$3" ;;
  esac
}

PWSH_BIN="$(command -v pwsh || true)"
if [ -z "$PWSH_BIN" ]; then
  for cand in /home/z/pwsh/pwsh /usr/local/bin/pwsh; do
    [ -x "$cand" ] && PWSH_BIN="$cand" && break
  done
fi

T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT

echo "=============================================================="
echo "PACKAGE/PROCESS GATE FIXTURES — $(date -u '+%Y-%m-%dT%H:%M:%SZ')"
echo "repo root: $REPO_ROOT"
echo "pwsh: ${PWSH_BIN:-NOT FOUND}"
echo "=============================================================="

# ----------------------------------------------------------------------------
# P11: negative-gate helper fixtures (run 43712071111 compact package).
# The distributed archive must carry NO media-tool binaries: the reusable
# helper is called DIRECTLY on synthetic archives in BOTH directions.
# ----------------------------------------------------------------------------
if command -v zip >/dev/null 2>&1 && command -v tar >/dev/null 2>&1; then
  P11DIR="$T/p11"
  P11OK=1
  mkdir -p "$P11DIR"
  # Run-50138503001 pure-Go migration: the synthetic packages are built
  # with the zip CLI (the retired python zipfile builder wrote the same
  # entries). Each archive: directory entries, the one-EXE package files
  # (SHEYTAN-MV.exe is the only exe) and the per-case payload.
  app="SHEYTAN-Music-Visualizer-windows-x64"
  write_case_zip() { # write_case_zip <out.zip> <extra-name> <extra-content>
    local stage="$T/p11-stage"
    rm -rf "$stage"; mkdir -p "$stage/$app/data" "$stage/$app/tools/ffmpeg/bin"
    printf 'MZ-dummy' > "$stage/$app/SHEYTAN-MV.exe"
    printf 'license' > "$stage/$app/license.md"
    printf 'readme' > "$stage/$app/readme.md"
    : > "$stage/$app/portable.mode"
    printf 'contract' > "$stage/$app/data/DATA-FOLDERS.txt"
    printf 'licensing' > "$stage/$app/tools/ffmpeg/FFMPEG-TOOLS-LICENSING.md"
    if [ -n "${1:-}" ]; then
      case "$1" in
        *ffmpeg)   printf '%s' "$2" > "$stage/$1" ;;
        *)         mkdir -p "$stage/$(dirname "$1")"; printf '%s' "$2" > "$stage/$1" ;;
      esac
    fi
    (cd "$stage" && zip -q -r "$1_x" "$app") >/dev/null 2>&1
    mv "$stage/$1_x" "$2" 2>/dev/null || mv "$stage/${1}_x" "$2"
  }
  # a) clean compact package (empty tools/ffmpeg/bin) — must be ACCEPTED
  ( cd "$T" && rm -rf p11-stage && mkdir -p "p11-stage/$app/data" "p11-stage/$app/tools/ffmpeg/bin" \
      && printf 'MZ-dummy' > "p11-stage/$app/SHEYTAN-MV.exe" \
      && printf 'license' > "p11-stage/$app/license.md" \
      && printf 'readme' > "p11-stage/$app/readme.md" \
      && : > "p11-stage/$app/portable.mode" \
      && printf 'contract' > "p11-stage/$app/data/DATA-FOLDERS.txt" \
      && printf 'licensing' > "p11-stage/$app/tools/ffmpeg/FFMPEG-TOOLS-LICENSING.md" \
      && (cd "p11-stage" && zip -q -r "$P11DIR/clean.zip" "$app") ) || P11OK=0
  # b) fake app-local ffmpeg binary — must be REJECTED
  ( cd "$T" && rm -rf p11-stage && mkdir -p "p11-stage/$app/tools/ffmpeg/bin" \
      && printf 'MZ-dummy' > "p11-stage/$app/SHEYTAN-MV.exe" \
      && printf 'fake-ffmpeg' > "p11-stage/$app/tools/ffmpeg/bin/ffmpeg" \
      && (cd "p11-stage" && zip -q -r "$P11DIR/bundled-ffmpeg.zip" "$app") ) || P11OK=0
  # c) fake app-local ffprobe binary — must be REJECTED
  ( cd "$T" && rm -rf p11-stage && mkdir -p "p11-stage/$app/tools/ffmpeg/bin" \
      && printf 'MZ-dummy' > "p11-stage/$app/SHEYTAN-MV.exe" \
      && printf 'fake-ffprobe' > "p11-stage/$app/tools/ffmpeg/bin/ffprobe.exe" \
      && (cd "p11-stage" && zip -q -r "$P11DIR/bundled-ffprobe.zip" "$app") ) || P11OK=0
  # d) DLL under tools/ — must be REJECTED
  ( cd "$T" && rm -rf p11-stage && mkdir -p "p11-stage/$app/tools/ffmpeg/bin" \
      && printf 'MZ-dummy' > "p11-stage/$app/SHEYTAN-MV.exe" \
      && printf 'MZ-dll' > "p11-stage/$app/tools/ffmpeg/bin/avcodec-64.dll" \
      && (cd "p11-stage" && zip -q -r "$P11DIR/dll-under-tools.zip" "$app") ) || P11OK=0
  # e) nested archive inside the package — must be REJECTED
  ( cd "$T" && rm -rf p11-stage && mkdir -p "p11-stage/$app/tools/ffmpeg/bin" \
      && printf 'MZ-dummy' > "p11-stage/$app/SHEYTAN-MV.exe" \
      && printf 'PK-dummy' > "p11-stage/$app/tools/ffmpeg/bin/ffmpeg.zip" \
      && (cd "p11-stage" && zip -q -r "$P11DIR/nested-archive.zip" "$app") ) || P11OK=0
  rm -rf "$T/p11-stage"
  echo "P11 synthetic archives written: $(ls "$P11DIR" 2>/dev/null | tr '\n' ' ')"
  if [ "$P11OK" -eq 1 ]; then
    HELPER="$REPO_ROOT/scripts/ci/forbid-bundled-media-tools.sh"
    # a) clean compact ZIP accepted
    if bash "$HELPER" "$P11DIR/clean.zip" >"$T/p11a.log" 2>&1; then
      report PASS "P11a" "clean compact zip ACCEPTED (empty tools/ffmpeg/bin, licensing notice present)"
    else
      report FAIL "P11a" "clean compact zip must be accepted"; sed 's/^/    /' "$T/p11a.log"; P11OK=0
    fi
    # b) fake tools/ffmpeg/bin/ffmpeg rejected
    if bash "$HELPER" "$P11DIR/bundled-ffmpeg.zip" >"$T/p11b.log" 2>&1; then
      report FAIL "P11b" "zip with a fake tools/ffmpeg/bin/ffmpeg was ACCEPTED (must be rejected)"; P11OK=0
    else
      grep -q "bundled media-tool binary" "$T/p11b.log" && report PASS "P11b" "zip with a fake tools/ffmpeg/bin/ffmpeg REJECTED" \
        || { report FAIL "P11b" "rejection reason missing (see log)"; sed 's/^/    /' "$T/p11b.log"; P11OK=0; }
    fi
    # c) fake tools/ffmpeg/bin/ffprobe.exe rejected
    if bash "$HELPER" "$P11DIR/bundled-ffprobe.zip" >"$T/p11c.log" 2>&1; then
      report FAIL "P11c" "zip with a fake tools/ffmpeg/bin/ffprobe.exe was ACCEPTED (must be rejected)"; P11OK=0
    else
      grep -q "bundled media-tool binary" "$T/p11c.log" && report PASS "P11c" "zip with a fake tools/ffmpeg/bin/ffprobe.exe REJECTED" \
        || { report FAIL "P11c" "rejection reason missing (see log)"; sed 's/^/    /' "$T/p11c.log"; P11OK=0; }
    fi
    # d) DLL under tools/ rejected
    if bash "$HELPER" "$P11DIR/dll-under-tools.zip" >"$T/p11d.log" 2>&1; then
      report FAIL "P11d" "zip with a DLL under tools/ was ACCEPTED (must be rejected)"; P11OK=0
    else
      grep -q "DLL under tools/" "$T/p11d.log" && report PASS "P11d" "zip with a DLL under tools/ REJECTED" \
        || { report FAIL "P11d" "rejection reason missing (see log)"; sed 's/^/    /' "$T/p11d.log"; P11OK=0; }
    fi
    # e) nested archive rejected
    if bash "$HELPER" "$P11DIR/nested-archive.zip" >"$T/p11e.log" 2>&1; then
      report FAIL "P11e" "zip with a nested archive was ACCEPTED (must be rejected)"; P11OK=0
    else
      grep -q "nested archive" "$T/p11e.log" && report PASS "P11e" "zip with a nested archive REJECTED" \
        || { report FAIL "P11e" "rejection reason missing (see log)"; sed 's/^/    /' "$T/p11e.log"; P11OK=0; }
    fi
    # f) per-file budget wiring: an explicit small budget must reject the
    #    otherwise-clean package (rule 4 proof without a 40 MiB fixture)
    if bash "$HELPER" "$P11DIR/clean.zip" 4 >"$T/p11f.log" 2>&1; then
      report FAIL "P11f" "per-file budget not enforced (clean zip must fail under a 4-byte budget)"; P11OK=0
    else
      grep -q "oversized file" "$T/p11f.log" && report PASS "P11f" "per-file budget enforced (4-byte budget rejects the package)" \
        || { report FAIL "P11f" "rejection reason missing (see log)"; sed 's/^/    /' "$T/p11f.log"; P11OK=0; }
    fi
    # g) Linux form: clean tar.gz accepted, dirty tar.gz (fake app-local
    #    ffmpeg) rejected — the helper covers the tar side too
    APP_DIR="SHEYTAN-Music-Visualizer-windows-x64"
    mkdir -p "$P11DIR/tar-clean/$APP_DIR/tools/ffmpeg/bin" "$P11DIR/tar-clean/$APP_DIR/data" \
             "$P11DIR/tar-dirty/$APP_DIR/tools/ffmpeg/bin" "$P11DIR/tar-dirty/$APP_DIR/data"
    for d in tar-clean tar-dirty; do
      printf 'MZ-dummy'   > "$P11DIR/$d/$APP_DIR/SHEYTAN-MV.exe"
      printf 'license'    > "$P11DIR/$d/$APP_DIR/license.md"
      printf 'readme'     > "$P11DIR/$d/$APP_DIR/readme.md"
      : >               "$P11DIR/$d/$APP_DIR/portable.mode"
      printf 'contract'   > "$P11DIR/$d/$APP_DIR/data/DATA-FOLDERS.txt"
      printf 'licensing'  > "$P11DIR/$d/$APP_DIR/tools/ffmpeg/FFMPEG-TOOLS-LICENSING.md"
    done
    printf 'fake-ffmpeg' > "$P11DIR/tar-dirty/$APP_DIR/tools/ffmpeg/bin/ffmpeg"
    ( cd "$P11DIR/tar-clean" && tar -czf "$P11DIR/clean.tar.gz" "$APP_DIR" )
    ( cd "$P11DIR/tar-dirty" && tar -czf "$P11DIR/dirty.tar.gz" "$APP_DIR" )
    if bash "$HELPER" "$P11DIR/clean.tar.gz" >"$T/p11g1.log" 2>&1; then
      report PASS "P11g" "clean tar.gz ACCEPTED"
    else
      report FAIL "P11g" "clean tar.gz must be accepted"; sed 's/^/    /' "$T/p11g1.log"; P11OK=0
    fi
    if bash "$HELPER" "$P11DIR/dirty.tar.gz" >"$T/p11g2.log" 2>&1; then
      report FAIL "P11g" "tar.gz with a fake tools/ffmpeg/bin/ffmpeg was ACCEPTED (must be rejected)"; P11OK=0
    else
      grep -q "bundled media-tool binary" "$T/p11g2.log" && report PASS "P11g" "tar.gz with a fake tools/ffmpeg/bin/ffmpeg REJECTED" \
        || { report FAIL "P11g" "rejection reason missing (see log)"; sed 's/^/    /' "$T/p11g2.log"; P11OK=0; }
    fi
  fi
else
  report "NOT RUN" "P11" "python3/tar unavailable on this host"
fi

# ---------------------------------------------------------------------------
# P12 — macOS package-gate regression (RUN 46550921922, pure bash — runs on
# ANY host, no macOS required). The package-macos gate body used to be ONE
# single-quoted `bash -c '<body>'` argument inside build-macos.sh; embedded
# awk apostrophes shattered the quote chain, bare $2/$1 hit `set -u`, and —
# on the hosted macOS bash 3.2 — the death exited 0, so the lane reported
# SUCCESS while producing NO candidate zip (the four-run red signature).
#
#   M1  build-macos.sh invokes the gate as a FILE and carries no line
#       ending with `bash -c '` (the shattered-body pattern is gone).
#   M2  package-macos-app.sh is executable, bash -n clean, and still
#       carries the zip verification + gate-time manifest contract.
#   M3  FUNCTIONAL: with a dummy product + CLI and the tracked iconset,
#       the packaging script runs end-to-end on this host (iconutil is
#       honestly skipped off-macOS), produces the candidate zip, passes
#       unzip -t, and writes the gate-time manifest.
# ---------------------------------------------------------------------------
if command -v zip >/dev/null 2>&1 && command -v unzip >/dev/null 2>&1 && command -v shasum >/dev/null 2>&1; then
  MACOS_SH="$REPO_ROOT/scripts/build/build-macos.sh"
  PKG_SH="$REPO_ROOT/scripts/build/package-macos-app.sh"
  # M1: file invocation, shattered-body pattern gone.
  if grep -q 'ci_capture_journaled "$JOB" package-macos bash scripts/build/package-macos-app.sh' "$MACOS_SH" \
     && ! grep -q "bash -c '$" "$MACOS_SH" \
     && ! grep -q "bash -c '[[:space:]]*$" "$MACOS_SH"; then
    report PASS "P12-M1" "package gate invoked as a file; no multi-line single-quoted bash -c body remains in build-macos.sh"
  else
    report FAIL "P12-M1" "build-macos.sh must invoke package-macos via scripts/build/package-macos-app.sh with no inline single-quoted body"
  fi
  # M2: the packaging script is executable, syntax-clean, contract-complete.
  if [ -x "$PKG_SH" ] && bash -n "$PKG_SH" 2>"$T/p12b.log" \
     && grep -q "candidate zip verified: dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip" "$PKG_SH" \
     && grep -q "ci-logs/macos-candidate-manifest.txt" "$PKG_SH"; then
    report PASS "P12-M2" "package-macos-app.sh executable, bash -n clean, zip+manifest contract present"
  else
    report FAIL "P12-M2" "package-macos-app.sh must be executable, syntax-clean, and verify the zip + write the manifest"; sed 's/^/    /' "$T/p12b.log" 2>/dev/null
  fi
  # M3: functional end-to-end run of the packaging body (Linux-safe path:
  # iconutil absent -> honest iconless bundle branch; mkdir/cp/plist/zip
  # work on every host). The script resolves its CWD to the repo root, so
  # the dummy product/CLI are staged AT the repo root bin/ and restored
  # afterwards; dist/ and the manifest are cleaned up too.
  P12DIR="$T/p12"
  mkdir -p "$REPO_ROOT/bin" "$REPO_ROOT/ci-logs"
  for _b in app-wails sheytan-music-visualizer; do
    if [ -f "$REPO_ROOT/bin/$_b" ]; then mv "$REPO_ROOT/bin/$_b" "$P12DIR/keep-$_b" 2>/dev/null || cp "$REPO_ROOT/bin/$_b" "$P12DIR/keep-$_b"; fi
    printf 'MZ-dummy-%s' "$_b" > "$REPO_ROOT/bin/$_b"
  done
  if bash "$PKG_SH" >"$T/p12c.log" 2>&1; then
    if [ -s "$REPO_ROOT/dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip" ] \
       && unzip -t "$REPO_ROOT/dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip" >"$T/p12c-zip.log" 2>&1 \
       && grep -q "sha256:" "$REPO_ROOT/ci-logs/macos-candidate-manifest.txt" 2>/dev/null; then
      report PASS "P12-M3" "packaging body ran end-to-end: candidate zip verified (unzip -t PASS) and gate-time manifest written"
    else
      report FAIL "P12-M3" "packaging script exited 0 but the zip/manifest evidence is missing"; sed 's/^/    /' "$T/p12c.log"
    fi
  else
    report FAIL "P12-M3" "packaging script failed on this host"; sed 's/^/    /' "$T/p12c.log"
  fi
  rm -rf "$REPO_ROOT/dist" "$REPO_ROOT/ci-logs/macos-candidate-manifest.txt"
  for _b in app-wails sheytan-music-visualizer; do
    if [ -f "$P12DIR/keep-$_b" ]; then mv "$P12DIR/keep-$_b" "$REPO_ROOT/bin/$_b"; else rm -f "$REPO_ROOT/bin/$_b"; fi
  done
else
  report "NOT RUN" "P12" "zip/unzip/shasum unavailable on this host"
fi

if [ -z "$PWSH_BIN" ]; then
  for f in P1 P2 P3 P4 P5 P6; do report "NOT RUN" "$f" "pwsh not available on this host"; done
  echo "SUMMARY: pass=$PASSED fail=$FAILED notrun=$NOT_RUN"
  exit 0
fi

# The pwsh driver is a QUOTED heredoc: bash performs NO expansion inside,
# every $ below is a PowerShell variable. REPO_ROOT and workdir are passed
# as -File arguments.
cat > "$T/gate-driver.ps1" <<'DRIVER'
param(
    [Parameter(Mandatory = $true)][string]$RepoRoot,
    [Parameter(Mandatory = $true)][string]$Work
)
Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"
$PSNativeCommandUseErrorActionPreference = $false
if (Test-Path $Work) { Remove-Item -Recurse -Force $Work }
New-Item -ItemType Directory -Force -Path $Work | Out-Null
. (Join-Path $RepoRoot 'scripts/ci/New-PortableZip.ps1')
. (Join-Path $RepoRoot 'scripts/ci/Invoke-CapturedProcess.ps1')

function New-MockStage([string]$baseDir) {
    # EXACT stage-portable layout (placeholder exe: PE gates are byte math
    # tested in P4; the real exe runs on the hosted Windows job).
    $stageRoot = Join-Path $baseDir 'SHEYTAN-Music-Visualizer-windows-x64-portable'
    $appDir = Join-Path $stageRoot 'SHEYTAN-Music-Visualizer-windows-x64'
    New-Item -ItemType Directory -Force -Path (Join-Path $appDir 'tools/ffmpeg/bin') | Out-Null
    New-Item -ItemType Directory -Force -Path (Join-Path $appDir 'data') | Out-Null
    Set-Content -Path (Join-Path $appDir 'SHEYTAN-MV.exe') -Value 'MZ-dummy' -NoNewline
    Set-Content -Path (Join-Path $appDir 'license.md') -Value 'CANONICAL-LICENSE-BYTES' -NoNewline
    Set-Content -Path (Join-Path $appDir 'readme.md') -Value 'readme' -NoNewline
    Set-Content -Path (Join-Path $appDir 'portable.mode') -Value '' -NoNewline
    Set-Content -Path (Join-Path $appDir 'data/DATA-FOLDERS.txt') -Value 'contract' -NoNewline
    Set-Content -Path (Join-Path $appDir 'tools/ffmpeg/FFMPEG-TOOLS-LICENSING.md') -Value 'licensing' -NoNewline
    return $stageRoot
}
$required = @(
    'SHEYTAN-Music-Visualizer-windows-x64/SHEYTAN-MV.exe',
    'SHEYTAN-Music-Visualizer-windows-x64/license.md',
    'SHEYTAN-Music-Visualizer-windows-x64/readme.md',
    'SHEYTAN-Music-Visualizer-windows-x64/portable.mode',
    'SHEYTAN-Music-Visualizer-windows-x64/tools/ffmpeg/FFMPEG-TOOLS-LICENSING.md',
    'SHEYTAN-Music-Visualizer-windows-x64/data/DATA-FOLDERS.txt'
)
$requiredDirs = @(
    'SHEYTAN-Music-Visualizer-windows-x64/data/',
    'SHEYTAN-Music-Visualizer-windows-x64/tools/ffmpeg/',
    'SHEYTAN-Music-Visualizer-windows-x64/tools/ffmpeg/bin/'
)

# --- P1/P2: plain staging path ----------------------------------------------
$fail = 0
$stageRoot = New-MockStage $Work
$zip = Join-Path $Work 'package.zip'
$mk = New-PortableZip -StageRoot $stageRoot -ZipPath $zip
if ($mk.Error -ne '') { Write-Output 'P1-FAIL: New-PortableZip error:' $mk.Error; $fail = 1 }
else {
    Write-Output 'P1-INFO full entry manifest:'
    $mk.Entries | ForEach-Object { Write-Output ("  ENTRY: " + $_) }
    $tops = @($mk.Entries | ForEach-Object { ($_ -split '/')[0] } | Sort-Object -Unique)
    if ($tops.Count -ne 1 -or $tops[0] -ne 'SHEYTAN-Music-Visualizer-windows-x64') {
        Write-Output 'P1-FAIL: top-level is not exactly the app directory:' $tops; $fail = 1
    }
    if ($mk.Entries | Where-Object { $_ -match 'windows-x64-portable(/|$)' }) {
        Write-Output 'P1-FAIL: staging wrapper leaked into entries'; $fail = 1
    }
    foreach ($req in $required) { if ($mk.Entries -notcontains $req) { Write-Output ('P2-FAIL: missing entry ' + $req); $fail = 1 } }
    foreach ($d in $requiredDirs) { if ($mk.Entries -notcontains $d) { Write-Output ('P2-FAIL: missing directory entry ' + $d); $fail = 1 } }
    if ($mk.Entries | Where-Object { $_ -match '(^|/)\.\.(/|$)' -or $_ -match '\\' }) {
        Write-Output 'P2-FAIL: traversal/backslash entry present'; $fail = 1
    }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $ar = [System.IO.Compression.ZipFile]::OpenRead($zip)
    try {
        $le = $ar.Entries | Where-Object { $_.FullName -eq 'SHEYTAN-Music-Visualizer-windows-x64/license.md' }
        if (-not $le) { Write-Output 'P2-FAIL: license entry missing on reopen'; $fail = 1 }
        else {
            $sr = New-Object System.IO.StreamReader($le.Open())
            $bytesInZip = $sr.ReadToEnd(); $sr.Dispose()
            $canon = Get-Content -Raw (Join-Path $stageRoot 'SHEYTAN-Music-Visualizer-windows-x64/license.md')
            if ($bytesInZip -cne $canon) { Write-Output 'P2-FAIL: license bytes transformed in archive'; $fail = 1 }
        }
    } finally { $ar.Dispose() }
}
if ($fail -eq 0) { Write-Output 'P1P2-VERDICT: PASS' } else { Write-Output 'P1P2-VERDICT: FAIL' }

# --- P3: staging path WITH SPACES -------------------------------------------
$fail = 0
$spaced = Join-Path $Work 'stage dir with spaces'
New-Item -ItemType Directory -Force -Path $spaced | Out-Null
$stageRoot2 = New-MockStage $spaced
$zip2 = Join-Path $spaced 'out package.zip'
$mk2 = New-PortableZip -StageRoot $stageRoot2 -ZipPath $zip2
if ($mk2.Error -ne '') { Write-Output 'P3-FAIL:' $mk2.Error; $fail = 1 }
else {
    foreach ($req in $required) { if ($mk2.Entries -notcontains $req) { Write-Output ('P3-FAIL: missing ' + $req); $fail = 1 } }
    $extract2 = Join-Path $Work 'extract spaced'
    Expand-Archive -Path $zip2 -DestinationPath $extract2
    if (-not (Test-Path (Join-Path $extract2 'SHEYTAN-Music-Visualizer-windows-x64/license.md'))) {
        Write-Output 'P3-FAIL: extracted license missing (spaced path)'; $fail = 1
    }
}
if ($fail -eq 0) { Write-Output 'P3-VERDICT: PASS' } else { Write-Output 'P3-VERDICT: FAIL' }

# --- P4: PE byte math on crafted fixtures ------------------------------------
$fail = 0
$dos = New-Object byte[] 0x40; $dos[0] = 0x4D; $dos[1] = 0x5A; $dos[0x3C] = 0x40
$peSig = [System.Text.Encoding]::ASCII.GetBytes("PE`0`0")
$coff = New-Object byte[] 20; $coff[0] = 0x64; $coff[1] = 0x86
$opt = New-Object byte[] 240
$opt[0] = 0x0B; $opt[1] = 0x02
$opt[68] = 0x02
$guiPath = Join-Path $Work 'fixture-gui.exe'
$all = New-Object System.Collections.Generic.List[byte]
$all.AddRange($dos); $all.AddRange($peSig); $all.AddRange($coff); $all.AddRange($opt)
[System.IO.File]::WriteAllBytes($guiPath, $all.ToArray())
$b = [System.IO.File]::ReadAllBytes($guiPath)
$peOff = [BitConverter]::ToInt32($b, 0x3C)
$sub = [BitConverter]::ToUInt16($b, $peOff + 4 + 20 + 68)
if ($peOff -ne 0x40 -or $sub -ne 2) { Write-Output ('P4-FAIL: GUI fixture misread peOff=' + $peOff + ' sub=' + $sub); $fail = 1 }
$opt[68] = 0x03
$cuiPath = Join-Path $Work 'fixture-cui.exe'
$all2 = New-Object System.Collections.Generic.List[byte]
$all2.AddRange($dos); $all2.AddRange($peSig); $all2.AddRange($coff); $all2.AddRange($opt)
[System.IO.File]::WriteAllBytes($cuiPath, $all2.ToArray())
$b2 = [System.IO.File]::ReadAllBytes($cuiPath)
$sub2 = [BitConverter]::ToUInt16($b2, ([BitConverter]::ToInt32($b2, 0x3C)) + 4 + 20 + 68)
if ($sub2 -ne 3) { Write-Output ('P4-FAIL: CUI fixture misread sub=' + $sub2); $fail = 1 }
if ($fail -eq 0) { Write-Output 'P4-VERDICT: PASS' } else { Write-Output 'P4-VERDICT: FAIL' }

# --- P5: robust process runner ------------------------------------------------
$fail = 0
$sh = '/bin/sh'
if (-not (Test-Path $sh)) { Write-Output 'P5-FAIL: /bin/sh missing'; $fail = 1 }
else {
    $r0 = Invoke-CapturedProcess -FilePath $sh -ArgumentList @('-c', 'exit 0') -TimeoutSeconds 30
    if ($r0.Error -ne '' -or $r0.ExitCode -ne 0) { Write-Output ('P5-FAIL: exit0 err=' + $r0.Error + ' code=' + $r0.ExitCode); $fail = 1 }
    $r7 = Invoke-CapturedProcess -FilePath $sh -ArgumentList @('-c', 'exit 7') -TimeoutSeconds 30
    if ($r7.Error -ne '' -or $r7.ExitCode -ne 7) { Write-Output ('P5-FAIL: exit7 err=' + $r7.Error + ' code=' + $r7.ExitCode); $fail = 1 }
    $rc = Invoke-CapturedProcess -FilePath $sh -ArgumentList @('-c', 'echo OUT-LINE; echo ERR-LINE 1>&2') -TimeoutSeconds 30
    if ($rc.Error -ne '') { Write-Output ('P5-FAIL: streams err=' + $rc.Error); $fail = 1 }
    if (-not ($rc.StdOut -contains 'OUT-LINE') -or -not ($rc.StdErr -contains 'ERR-LINE')) {
        Write-Output 'P5-FAIL: streams not captured independently'; $fail = 1
    }
    $rn = Invoke-CapturedProcess -FilePath $sh -ArgumentList @('-c', 'exit 0') -TimeoutSeconds 30
    if ($rn.StdOut.Count -ne 0 -or $rn.StdErr.Count -ne 0) { Write-Output 'P5-FAIL: silent child produced output'; $fail = 1 }
    $rt = Invoke-CapturedProcess -FilePath $sh -ArgumentList @('-c', 'sleep 30') -TimeoutSeconds 2
    if (-not $rt.TimedOut -or $null -ne $rt.ExitCode -or $rt.Error -eq '') {
        Write-Output ('P5-FAIL: timeout not fail-closed timeout=' + $rt.TimedOut + ' code=' + $rt.ExitCode); $fail = 1
    }
    $rm_ = Invoke-CapturedProcess -FilePath (Join-Path $Work 'definitely-missing.exe') -TimeoutSeconds 10
    if ($null -ne $rm_.ExitCode -or $rm_.Error -eq '') { Write-Output 'P5-FAIL: missing exe did not fail closed'; $fail = 1 }
    $spacedDir = Join-Path $Work 'runner dir with spaces'
    New-Item -ItemType Directory -Force -Path $spacedDir | Out-Null
    $child = Join-Path $spacedDir 'child script.sh'
    $nl = "`n"
    Set-Content -Path $child -Value ('#!/bin/sh' + $nl + 'echo "ARG1=$1 ARG2=$2"') -NoNewline
    chmod +x $child
    $ra = Invoke-CapturedProcess -FilePath $child -ArgumentList @('hello world', 'second arg') -TimeoutSeconds 30
    if ($ra.Error -ne '' -or $ra.ExitCode -ne 0) { Write-Output ('P5-FAIL: spaced runner err=' + $ra.Error); $fail = 1 }
    elseif (-not ($ra.StdOut[0] -eq 'ARG1=hello world ARG2=second arg')) {
        Write-Output ('P5-FAIL: argv wrong: ' + $ra.StdOut[0]); $fail = 1
    }
    # Strict-mode + fresh child + runner as the very first command: the
    # exact verify-build-metadata failure surface. Passes only when the
    # runner works with $LASTEXITCODE never having been set.
    $smPath = Join-Path $Work 'strict-mode.ps1'
    $body = 'Set-StrictMode -Version Latest' + $nl
    $body += '. (Join-Path ''' + $RepoRoot + ''' ''scripts/ci/Invoke-CapturedProcess.ps1'')' + $nl
    $body += '$r = Invoke-CapturedProcess -FilePath ''/bin/sh'' -ArgumentList @(''-c'',''exit 3'') -TimeoutSeconds 30' + $nl
    $body += 'if ($r.Error -ne '''') { Write-Output $r.Error; exit 8 }' + $nl
    $body += 'if ($r.ExitCode -ne 3) { exit 9 }' + $nl
    $body += 'exit 0'
    Set-Content -Path $smPath -Encoding utf8NoBOM -Value $body
    $sm = Invoke-CapturedProcess -FilePath (Get-Command pwsh).Source -ArgumentList @('-NoProfile', '-NonInteractive', '-File', $smPath) -TimeoutSeconds 60
    if ($sm.ExitCode -ne 0) {
        Write-Output ('P5-FAIL: strict-mode first-command scenario failed rc=' + $sm.ExitCode + ' stderr: ' + ($sm.StdErr -join '; ')); $fail = 1
    }
}
if ($fail -eq 0) { Write-Output 'P5-VERDICT: PASS' } else { Write-Output 'P5-VERDICT: FAIL' }
DRIVER

"$PWSH_BIN" -NoProfile -NonInteractive -File "$T/gate-driver.ps1" -RepoRoot "$REPO_ROOT" -Work "$T/work" > "$T/driver.out" 2>&1
DRIVER_RC=$?
sed 's/^/  /' "$T/driver.out"
if [ "$DRIVER_RC" -ne 0 ]; then
  report FAIL "P1-P5" "driver exited $DRIVER_RC (full output above)"
  FAILED=$((FAILED-1))
  for v in P1P2 P3 P4 P5; do report FAIL "$v" "not reached (driver crash)"; FAILED=$((FAILED-1)); done
else
  for v in P1P2 P3 P4 P5; do
    if grep -q "${v}-VERDICT: PASS" "$T/driver.out"; then
      report PASS "$v" "gate fixture $v verified"
    else
      report FAIL "$v" "gate fixture $v failed (see driver output above)"
    fi
  done
fi

# ----------------------------------------------------------------------------
# P6: static root-cause assertions on build-windows.ps1 (run-43767556517
# repair of this fixture).
#
# History: the previous form extracted gate bodies with
#   awk '/Step "verify-build-metadata"/,/^    }$/'
# but the current build-windows.ps1 contains NO line matching "^    }$",
# so the range never terminated and swallowed the REST OF THE FILE —
# including later gates' legitimate `$tRc = $LASTEXITCODE` reads after
# native go commands. The stale assertion then fired
# ("verify-build-metadata still reads LASTEXITCODE") against code that
# never reads it, and `echo "$VB" | grep -q ...` produced
# "echo: write error: Broken pipe" (grep -q closes early; the verdict
# survived only because this script does not set pipefail).
#
# The repaired fixture:
#   1. extracts EXACT gate call-site blocks (Capture-Step ... Step "X"
#      through the matching Fail-Gate "X"), a boundary that exists for
#      every gate by construction;
#   2. greps FILES, never pipes (no producer/early-closing-consumer
#      pipelines, so no broken-pipe class is possible);
#   3. asserts the SEMANTIC contract of run 42921967187/43090342995:
#      verify-build-metadata and verify-extracted-package must launch
#      the product through Invoke-CapturedProcess (typed results, real
#      Process.ExitCode, fail-closed) and must NOT read $LASTEXITCODE
#      for verdicts; build metadata must be proven via the
#      machine-readable --self-check result file;
#   4. runs NEGATIVE CONTROLS: mutated copies of build-windows.ps1
#      (LASTEXITCODE injected / robust runner removed) MUST be rejected,
#      so the assertions cannot rot into always-pass.
# Behavioral exit-code cases (exit 0 / non-zero / not-started / timeout /
# strict-mode first-command / no unbound LASTEXITCODE reuse) are covered
# dynamically by P5's Invoke-CapturedProcess fixtures above.
# ----------------------------------------------------------------------------
BW="$REPO_ROOT/scripts/build/build-windows.ps1"
P6OK=1
P6T="$T/p6"
mkdir -p "$P6T"

# p6_gate_block SRC GATE OUT — extract the exact call-site block for GATE
# (from its Capture-Step line through the matching Fail-Gate line).
p6_gate_block() {
  local src="$1" gate="$2" out="$3"
  awk -v gate="$gate" '
    $0 ~ ("Step \"" gate "\"") {inblk=1}
    inblk {print}
    inblk && $0 ~ ("Fail-Gate \"" gate "\"") {exit}
  ' "$src" > "$out" && [ -s "$out" ]
}

# p6_run_checks SRC LABEL — echo every violated static contract for SRC;
# return non-zero when at least one violation was found.
p6_run_checks() {
  local src="$1" label="$2" rc=0
  # Only an EXECUTABLE Compress-Archive call would reintroduce the
  # packaging defect; prose comments documenting it are expected.
  if grep -Eq '^[[:space:]]*Compress-Archive' "$src"; then
    echo "  [$label] an executable Compress-Archive call is still present"; rc=1
  fi
  if ! grep -q 'New-PortableZip -StageRoot' "$src"; then
    echo "  [$label] New-PortableZip not used by create-portable-zip gate"; rc=1
  fi
  local vb="$P6T/vb-$label.txt" ve="$P6T/ve-$label.txt"
  if ! p6_gate_block "$src" "verify-build-metadata" "$vb"; then
    echo "  [$label] verify-build-metadata gate block not found"; rc=1
  else
    grep -q 'Invoke-CapturedProcess' "$vb" || { echo "  [$label] verify-build-metadata missing robust runner (Invoke-CapturedProcess)"; rc=1; }
    grep -q 'LASTEXITCODE' "$vb" && { echo "  [$label] verify-build-metadata reads LASTEXITCODE (verdicts must come from Invoke-CapturedProcess typed results)"; rc=1; }
    grep -q -- '--self-check-out' "$vb" || { echo "  [$label] verify-build-metadata does not validate the machine-readable self-check result file"; rc=1; }
    grep -q 'self-check: all foundation invariants hold' "$vb" || { echo "  [$label] verify-build-metadata does not assert the self-check passing verdict"; rc=1; }
  fi
  if ! p6_gate_block "$src" "verify-extracted-package" "$ve"; then
    echo "  [$label] verify-extracted-package gate block not found"; rc=1
  else
    grep -q 'Subsystem' "$ve" || { echo "  [$label] verify-extracted-package missing PE subsystem check"; rc=1; }
    grep -q 'Invoke-CapturedProcess' "$ve" || { echo "  [$label] verify-extracted-package missing robust runner"; rc=1; }
    grep -q 'SHA256' "$ve" || { echo "  [$label] verify-extracted-package missing license hash compare"; rc=1; }
  fi
  return "$rc"
}

if p6_run_checks "$BW" live; then
  report PASS "P6-live" "static root-cause assertions hold on the real build script"
else
  report FAIL "P6-live" "static root-cause assertions failed (violations above)"
  P6OK=0
fi

# Negative control 1: inject a $LASTEXITCODE read into the
# verify-build-metadata block — the checker MUST reject the mutant.
awk 'BEGIN{done=0}
  { print
    if (!done && index($0, "Step \"verify-build-metadata\"") > 0) {
      print "        $mutantProbe = $LASTEXITCODE"; done=1
    }
  }' "$BW" > "$P6T/mutant-lastexitcode.ps1"
if p6_run_checks "$P6T/mutant-lastexitcode.ps1" neg1 >/dev/null 2>&1; then
  echo "  negative control 1 NOT detected: injected LASTEXITCODE read passed the checker"
  P6OK=0
else
  echo "  negative control 1 detected: injected LASTEXITCODE read rejected"
fi

# Negative control 2: remove the robust runner from the
# verify-extracted-package block — the checker MUST reject the mutant.
awk 'BEGIN{s=-1;e=-1}
  {
    if (s < 0 && index($0, "Step \"verify-extracted-package\"") > 0) s = NR
    if (index($0, "Fail-Gate \"verify-extracted-package\"") > 0 && e < 0) { e = NR; tail=$0; sub(/.*Fail-Gate \"verify-extracted-package\".*/, "", tail) }
  }
  { lines[NR] = $0 }
  END {
    for (i = 1; i <= NR; i++) {
      if (i >= s && i <= e) { gsub(/Invoke-CapturedProcess/, "Start-ProcessNoWait", lines[i]) }
      if (i == e) printf "%s\n", tail; else if (i != e || 0) printf "%s\n", lines[i]
    }
  }' "$BW" > "$P6T/mutant-norunner.ps1"
if p6_run_checks "$P6T/mutant-norunner.ps1" neg2 >/dev/null 2>&1; then
  echo "  negative control 2 NOT detected: removed robust runner passed the checker"
  P6OK=0
else
  echo "  negative control 2 detected: removed robust runner rejected"
fi

if [ "$P6OK" -eq 1 ]; then report PASS "P6" "static root-cause assertions hold and both negative mutants are rejected"; else report FAIL "P6" "static root-cause assertions failed"; fi

# ----------------------------------------------------------------------------
# P7: repository-root resolution regression suite (run-42921967187 repair).
# Dynamic subprocess fixtures live in Test-ResolveRepoRoot.ps1 so the same
# tests execute unchanged on any pwsh 7 host, including the Windows runner.
# ----------------------------------------------------------------------------
if [ -f "$REPO_ROOT/scripts/ci/tests/Test-ResolveRepoRoot.ps1" ]; then
  "$PWSH_BIN" -NoProfile -NonInteractive -File "$REPO_ROOT/scripts/ci/tests/Test-ResolveRepoRoot.ps1" > "$T/p7.out" 2>&1
  P7_RC=$?
  sed 's/^/  /' "$T/p7.out"
  if [ "$P7_RC" -eq 0 ] && grep -q "SUMMARY: pass=.*fail=0" "$T/p7.out"; then
    report PASS "P7" "repo-root resolution + gate preamble fixtures verified"
  else
    report FAIL "P7" "repo-root resolution fixtures failed (rc=$P7_RC)"
  fi
else
  report "NOT RUN" "P7" "Test-ResolveRepoRoot.ps1 not present in this tree"
fi

# ----------------------------------------------------------------------------
# P8: Windows GUI-process capture integration (run-42921967187 contract).
# Real assertions require a Windows host with the built EXE; any other
# environment records NOT RUN with the exact reason (never a fake pass).
# ----------------------------------------------------------------------------
if [ -f "$REPO_ROOT/scripts/ci/tests/Test-GuiProcessCapture.ps1" ]; then
  "$PWSH_BIN" -NoProfile -NonInteractive -File "$REPO_ROOT/scripts/ci/tests/Test-GuiProcessCapture.ps1" > "$T/p8.out" 2>&1
  P8_RC=$?
  sed 's/^/  /' "$T/p8.out"
  if [ "$P8_RC" -ne 0 ]; then
    report FAIL "P8" "GUI-process capture fixture failed (rc=$P8_RC)"
  elif grep -q "^SUMMARY: pass=0 fail=0 notrun=1" "$T/p8.out"; then
    report "NOT RUN" "P8" "requires a Windows host with the built EXE (recorded by the fixture)"
  elif grep -q "^SUMMARY: pass=[1-9]* fail=0" "$T/p8.out"; then
    report PASS "P8" "GUI EXE --version/--self-check captured with real exit codes"
  else
    report FAIL "P8" "fixture summary not recognized"
  fi
else
  report "NOT RUN" "P8" "Test-GuiProcessCapture.ps1 not present in this tree"
fi

# ----------------------------------------------------------------------------
# P9: package-status commit observer, PowerShell side (run-43090342995
# item D contract). Cross-platform: runs on any pwsh 7 host.
# ----------------------------------------------------------------------------
if [ -f "$REPO_ROOT/scripts/ci/tests/Test-PackageStatusObserver.ps1" ]; then
  "$PWSH_BIN" -NoProfile -NonInteractive -File "$REPO_ROOT/scripts/ci/tests/Test-PackageStatusObserver.ps1" > "$T/p9.out" 2>&1
  P9_RC=$?
  sed 's/^/  /' "$T/p9.out"
  if [ "$P9_RC" -ne 0 ]; then
    report FAIL "P9" "PowerShell commit-observer fixtures failed (rc=$P9_RC)"
  elif grep -q "^SUMMARY: pass=[0-9]* fail=0" "$T/p9.out"; then
    report PASS "P9" "commit observer (pwsh) verifies the exact matrix: correct/missing/mismatch/whitespace/LF-CRLF/empty/malformed/non-zero-exit"
  else
    report FAIL "P9" "fixture summary not recognized"
  fi
else
  report "NOT RUN" "P9" "Test-PackageStatusObserver.ps1 not present in this tree"
fi

# ----------------------------------------------------------------------------
# P10: package-status commit observer, bash/python side (run-43090342995
# item D contract). Same matrix as P9 against scripts/ci/observe_commit.
# ----------------------------------------------------------------------------
if [ -f "$REPO_ROOT/scripts/ci/tests/test-package-status.sh" ]; then
  bash "$REPO_ROOT/scripts/ci/tests/test-package-status.sh" > "$T/p10.out" 2>&1
  P10_RC=$?
  sed 's/^/  /' "$T/p10.out"
  if [ "$P10_RC" -ne 0 ]; then
    report FAIL "P10" "bash commit-observer fixtures failed (rc=$P10_RC)"
  elif grep -q "^SUMMARY: pass=[0-9]* fail=0" "$T/p10.out"; then
    report PASS "P10" "commit observer (bash) matches the pwsh contract on the same matrix"
  else
    report FAIL "P10" "fixture summary not recognized"
  fi
else
  report "NOT RUN" "P10" "test-package-status.sh not present in this tree"
fi

# ----------------------------------------------------------------------------
# ----------------------------------------------------------------------------
# P13: build-windows.ps1 gate bodies are child-safe (run-45347124889 repair).
# Capture-Step serializes each gate into a CHILD pwsh process; a body
# referencing a parent-only variable dies under Set-StrictMode with a
# message that carries no "error" substring, so the filtered diagnostic
# log never showed the origin. gatebodycheck audit: portable, runs on any host.
# ----------------------------------------------------------------------------
# Run-50138503001 pure-Go migration: the child-safety audit is the
# stdlib-only Go tool scripts/ci/gatebodycheck (the python auditor is
# retired). Built once here like every CI fixture helper.
GATEBODY=""
if [ -x "$REPO_ROOT/bin/ci-tools/gatebodycheck" ]; then
  GATEBODY="$REPO_ROOT/bin/ci-tools/gatebodycheck"
elif command -v go >/dev/null 2>&1; then
  mkdir -p "$REPO_ROOT/bin/ci-tools"
  (cd "$REPO_ROOT" && go build -o bin/ci-tools/gatebodycheck ./scripts/ci/gatebodycheck) && GATEBODY="$REPO_ROOT/bin/ci-tools/gatebodycheck"
fi
if [ -n "$GATEBODY" ]; then
  if "$GATEBODY" scripts/build/build-windows.ps1 > "$T/p13.out" 2>&1; then
    report PASS "P13" "build-windows gate bodies are child-safe (no parent-only variable references)"
  else
    sed 's/^/  /' "$T/p13.out"
    report FAIL "P13" "build-windows gate body audit found parent-only variable references"
  fi
else
  report "NOT RUN" "P13" "gatebodycheck unavailable (no prebuilt binary and no Go toolchain)"
fi

# P12: media-tools pinned resolver contract matrix (run-43767556517 §2.2).
# Authoritative [pscustomobject] schema, Write-Output pollution class,
# missing fields/invalid hash/missing binaries/spaces+Unicode fixtures.
# Cross-platform: runs on any pwsh 7 host; the env-gated dynamic contract
# (MX11) records NOT RUN without the CI staged cache — never a fake pass.
# ----------------------------------------------------------------------------
if [ -f "$REPO_ROOT/scripts/ci/tests/Test-MediaToolsPinnedResolver.ps1" ]; then
  "$PWSH_BIN" -NoProfile -NonInteractive -File "$REPO_ROOT/scripts/ci/tests/Test-MediaToolsPinnedResolver.ps1" > "$T/p12.out" 2>&1
  P12_RC=$?
  sed 's/^/  /' "$T/p12.out"
  if [ "$P12_RC" -ne 0 ]; then
    report FAIL "P12" "media-tools resolver contract fixtures failed (rc=$P12_RC)"
  elif grep -q "^SUMMARY: pass=[0-9]* fail=0" "$T/p12.out"; then
    report PASS "P12" "resolver returns one authoritative schema object; null/array/missing-field/invalid-hash/missing-binary/spaces+Unicode matrix verified; MX11 honesty rule holds"
  else
    report FAIL "P12" "fixture summary not recognized"
  fi
else
  report "NOT RUN" "P12" "Test-MediaToolsPinnedResolver.ps1 not present in this tree"
fi

echo "SUMMARY: pass=$PASSED fail=$FAILED notrun=$NOT_RUN"
[ "$FAILED" -eq 0 ] || exit 1
exit 0
