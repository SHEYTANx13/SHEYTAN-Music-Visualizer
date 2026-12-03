#!/usr/bin/env bash
# Wails-Debugger/selftest.sh — deterministic self-tests of the Wails
# shell/frontend validation toolkit (run-46792408706 mission §6:
# "Add meaningful automated tests. Do not create empty scripts...").
#
# Contracts proven here (offline, seconds):
#   S1  the JS-syntax detector flags a known-broken module;
#   S2  the import-graph detector flags a known-broken import;
#   S3  the HTML structure detector flags unbalanced markup;
#   S4  the command-consistency detector flags a frontend dispatching
#       an id the Go facade does not know (the silent-button class);
#   S5  the real repository tree passes the full validation.
#
# The negative controls run the SAME python logic against generated
# fixture trees — they guard every detector against silent rot.
set -Eeuo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$HERE/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
fail=0
checks=0

check() { check_desc="$1"; expected="$2"; shift 2
  rc=0; "$@" || rc=$?
  checks=$((checks + 1))
  if [ "$rc" -ne "$expected" ]; then
    echo "FAIL: $check_desc — expected exit $expected, got $rc"
    fail=1
  else
    echo "ok: $check_desc"
  fi
}

# Build a minimal fixture dist with all four defect classes available.
mkdir -p "$TMP/dist/js" "$TMP/dist/css"
cat > "$TMP/dist/main.js" <<'EOF'
import { boot } from "./js/boot.js";
boot();
EOF
cat > "$TMP/dist/js/boot.js" <<'EOF'
import { missing } from "./nonexistent.js";
export function boot() { missing(); }
EOF
cat > "$TMP/dist/js/broken.js" <<'EOF'
function oops( { return 1 }
EOF
cat > "$TMP/dist/index.html" <<'EOF'
<html><body><div id="topbar"><span>unclosed
</body></html>
EOF
cat > "$TMP/dist/css/base.css" <<'EOF'
:root { --x: 1; }
EOF

make_fixture() { # make_fixture <class> — regenerate the fixture with ONE defect class present
  cat > "$TMP/dist/js/boot.js" <<'EOF'
import { missing } from "./nonexistent.js";
export function boot() { missing(); }
EOF
  if [ "$1" != "import" ]; then
    cat > "$TMP/dist/js/boot.js" <<'EOF'
export function boot() { return 1; }
EOF
  fi
  if [ "$1" = "syntax" ]; then
    cat > "$TMP/dist/js/broken.js" <<'EOF'
function oops( { return 1 }
EOF
  else
    rm -f "$TMP/dist/js/broken.js"
  fi
  if [ "$1" = "html" ]; then
    cat > "$TMP/dist/index.html" <<'EOF'
<html><body><div id="topbar"><span>unclosed
</body></html>
EOF
  else
    cat > "$TMP/dist/index.html" <<'EOF'
<html><head><link rel="stylesheet" href="css/base.css"></head>
<body><div id="topbar"></div><nav id="tabstrip"></nav>
<div id="error-banner" hidden role="alert"><span id="error-banner-text"></span><button id="error-dismiss" type="button">&times;</button></div>
<main id="workspace"><section id="pane-home" class="pane" data-dest="home" hidden></section>
<section id="pane-studio" class="pane" data-dest="studio" hidden></section>
<section id="pane-songdna" class="pane" data-dest="songdna" hidden></section>
<section id="pane-export" class="pane" data-dest="export" hidden></section>
<section id="pane-downloads" class="pane" data-dest="downloads" hidden></section>
<section id="pane-diagnostics" class="pane" data-dest="diagnostics" hidden></section></main>
<footer id="statusstrip"><span id="status-message"></span></footer>
<script src="js/earlylog.js" type="module"></script>
<script src="main.js" type="module"></script>
</body></html>
EOF
  fi
  if [ "$1" = "command" ]; then
    cat > "$TMP/dist/js/commands.js" <<'EOF'
export function wire() { runCommand("does.not.exist"); }
EOF
  else
    cat > "$TMP/dist/js/commands.js" <<'EOF'
export function wire() { /* no dispatches */ }
EOF
  fi
}

# The fixture checker reuses validate.sh's python by running validate.sh
# against a substituted repo root: validate.sh reads $REPO_ROOT/frontend/
# wails/dist. A fixture repo root mirrors that layout with symlinks so
# the Go-side command-catalog check still runs against the REAL catalog.
FIXROOT="$TMP/repo"
mkdir -p "$FIXROOT/frontend/wails" "$FIXROOT/internal/presentation"
ln -s "$REPO_ROOT/internal/presentation/commands.go" "$FIXROOT/internal/presentation/commands.go"
ln -s "$TMP/dist" "$FIXROOT/frontend/wails/dist"
run_validate() { bash "$HERE/validate.sh" >/dev/null 2>&1 || return 1; }
export FIXROOT
sed -e "s|REPO_ROOT=.*|REPO_ROOT=\"$FIXROOT\"|" "$HERE/validate.sh" > "$TMP/validate-fixture.sh"
run_fixture_validate() { bash "$TMP/validate-fixture.sh" >/dev/null 2>&1 || return 1; }

# S1: broken JS syntax is flagged.
make_fixture syntax
check "detector flags a broken JS module" 1 run_fixture_validate

# S2: unresolved import is flagged.
make_fixture import
check "detector flags an unresolved import specifier" 1 run_fixture_validate

# S3: unbalanced HTML is flagged.
make_fixture html
check "detector flags unbalanced HTML structure" 1 run_fixture_validate

# S4: an unknown dispatched command id is flagged (silent-button class).
make_fixture command
check "detector flags a frontend dispatch unknown to the Go facade" 1 run_fixture_validate

# S5 (rot guard): a CLEAN fixture passes — the detectors are not
# positive-only (they would be useless if everything failed).
make_fixture clean
check "a clean fixture PASSES the full validation (detector not positive-only)" 0 run_fixture_validate

# S6: the REAL tree passes.
check "the real repository tree passes the full validation" 0 bash "$HERE/validate.sh"

echo "Wails-Debugger selftest: $checks checks run"
if [ "$fail" -ne 0 ]; then
  echo "FAIL: the Wails debugging toolkit is broken"
  exit 1
fi
echo "PASS: Wails-Debugger toolkit functional (all four detectors + clean control + real-tree validation)"
