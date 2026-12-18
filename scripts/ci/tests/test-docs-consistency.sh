#!/usr/bin/env bash
# test-docs-consistency.sh — deterministic documentation consistency gate
# (run 42939743766 §7). No network, no crawler: pure local checks.
#
# Checks:
#   1. The canonical CI artifact names documented in the docs match the
#      paths the workflows actually upload.
#   2. Every relative doc link inside readme.md and docs/*.md resolves to
#      an existing tracked file.
#   3. Obsolete artifact names / tool versions no longer appear anywhere
#      in the tracked docs.
set -uo pipefail
pass=0; fail=0
ok()  { pass=$((pass+1)); echo "PASS    $1"; }
bad() { fail=$((fail+1)); echo "FAIL    $1"; }

repo_root="$(cd "$(dirname "$0")/../../.." && pwd)"
cd "$repo_root"

# 1. canonical artifact names agree between docs and workflow
for name in \
  'SHEYTAN-Music-Visualizer-windows-x64.zip' \
  'SHEYTAN-Music-Visualizer-linux-x64.tar.gz' \
  'SHEYTAN-Music-Visualizer-all-logs.txt'; do
  if grep -q "$name" .github/workflows/build.yml && grep -rq "$name" docs/ readme.md; then
    ok "artifact name documented and wired: $name"
  else
    bad "artifact name missing in workflow or docs: $name"
  fi
done

# 2. relative markdown links resolve (readme.md + docs/*.md)
link_re='\]\(([^)#]+)(#[^)]*)?\)'
check_links_in() {
  local f="$1" dir link target
  dir="$(dirname "$f")"
  while IFS= read -r link; do
    case "$link" in
      http://*|https://*|mailto:*|\/*) continue ;;
    esac
    target="$dir/$link"
    if [ ! -e "$target" ]; then
      bad "broken doc link in $f: $link"
      return 0
    fi
  done < <(sed -nE "s/.*$link_re.*/\1/p" "$f")
}
for f in readme.md docs/*.md; do
  [ -f "$f" ] || continue
  check_links_in "$f"
done
ok "relative doc links checked (any failure listed above)"

# 3. obsolete names/versions must not appear in tracked docs
obsolete=(
  'windows-x64-recovery-executable'
  'windows-x64-recovery-staged-package'
  'linux-x64-portable-build'
  'windows-x64-portable-build'
  'SHEYTAN-Music-Visualizer-windows-x64-portable.zip'
  'SHEYTAN-Music-Visualizer-linux-x64-portable.tar.gz'
  'zizmor 1.16.2'
  'zizmor==1.16.2'
  # run-43712071111 compact-package contract: the removed staging gate and
  # its status field must never return to live docs (the package ships NO
  # media-tool binaries; the status schema uses ffmpeg_binaries_bundled).
  'stage-ffmpeg-tools'
  'ffmpeg_tools_staged'
)
found_obsolete=0
# Run-50138503001 pure-Go migration: the obsolete-token scan is pure
# awk (same semantics as the retired python walker): tracked .md files,
# HISTORICAL RECORD blocks excluded, per-line skip keys honored, every
# pattern matched as a plain substring.
scan_md() {
  local pat_blob="$1"
  shift
  awk -v pats="$pat_blob" '
    BEGIN {
      bad = 0; n = 0
      m = split(pats, RAW, "\n")
      for (r = 1; r <= m; r++) if (RAW[r] != "") { n++; P[n] = RAW[r] }
    }
    FNR == 1 { in_hist = 0 }
    /BEGIN HISTORICAL RECORD/ { in_hist = 1; next }
    /END HISTORICAL RECORD/ { in_hist = 0; next }
    in_hist { next }
    {
      low = tolower($0)
      skip = 0
      split("retired|superseded|replaced the run|are gone|previous|then-pinned", K, "|")
      for (k in K) if (index(low, K[k]) != 0) { skip = 1; break }
      if (skip) next
      for (i = 1; i <= n; i++) {
        if (index($0, P[i]) != 0) {
          printf "BAD %s:%d: %s\n", FILENAME, FNR, P[i]
          bad++
        }
      }
    }
    END { exit (bad == 0 ? 0 : 1) }
  ' "$@"
}
md_files=$(find . -path ./.git -prune -o -type f -name "*.md" -print 2>/dev/null)
pat_blob=""
for pat in "${obsolete[@]}"; do pat_blob="$pat_blob$pat\n"; done
scan_out=""
if [ -n "$md_files" ]; then
  scan_out="$(scan_md "$pat_blob" $md_files 2>&1)" || found_obsolete=1
fi
if [ "$found_obsolete" -ne 0 ]; then
  printf '%s\n' "$scan_out" | head -20
fi
if [ "$found_obsolete" -ne 0 ]; then
  bad "obsolete names/versions present in current doc text (see BAD lines above)"
else
  ok "no obsolete artifact names or tool versions in current doc text"
fi

echo "SUMMARY: pass=$pass fail=$fail"
if [ "$fail" -gt 0 ]; then exit 1; fi
exit 0
