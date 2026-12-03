#!/usr/bin/env bash
# Wails-Debugger/validate.sh — the frontend/Wails-shell validation
# driver of the SHEYTAN Music Visualizer repository (run-46792408706
# mission §6). Static, offline, deterministic; every check maps to a
# defect class this repository actually hit:
#
#   W1  JS module syntax — every embedded ES module must parse
#       (node --check). A module that fails to parse makes the WHOLE
#       import chain fail at runtime; the early capture records it,
#       but the check keeps it out of the tree in the first place.
#   W2  module-loading diagnostics — every import specifier in the
#       module tree resolves to an existing embedded file. (The
#       run-46168717789 class: a missing import made every ready
#       refresh throw at runtime and froze the polling loop.)
#   W3  HTML/CSS structural validation — index.html tags balance,
#       required structural ids exist, and every linked stylesheet is
#       part of the embedded set (the one-stylesheet-per-element
#       contract).
#   W4  frontend↔facade command consistency — every command id the
#       frontend dispatches (data-command attributes and runCommand
#       call sites) must exist in the Go canonical command catalog
#       (internal/presentation). A drifted id is a silent no-op
#       button — exactly what the product contract forbids.
#   W5  Wails runtime readiness markers — index.html boots the wails
#       shell entry and the early runtime-log capture loads first
#       (startup diagnostics coverage, mission §4).
#
# Exit 0 = conform; 1 = violation (never silent).
set -Eeuo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$HERE/.." && pwd)"
DIST="$REPO_ROOT/frontend/wails/dist"
fail=0
checks=0

ok()   { checks=$((checks + 1)); echo "ok: $1"; }
bad()  { checks=$((checks + 1)); echo "FAIL: $1"; fail=1; }

# W1 — JS module syntax.
if command -v node >/dev/null 2>&1; then
  js_ok=1
  for f in "$DIST"/main.js "$DIST"/js/*.js; do
    if ! node --check "$f" >/dev/null 2>&1; then
      bad "JS module does not parse: ${f#$DIST/}"
      node --check "$f" || true
      js_ok=0
    fi
  done
  [ "$js_ok" -eq 1 ] && ok "every frontend ES module parses (node --check)"
else
  bad "node is unavailable — the syntax gate cannot run (never silently pass)"
fi

# W2 — module-loading diagnostics: import graph resolution.
python3 - "$DIST" <<'PYEOF'
import os, re, sys

dist = sys.argv[1]
fail = 0
mods = ["main.js"] + ["js/" + f for f in sorted(os.listdir(os.path.join(dist, "js"))) if f.endswith(".js")]
checked = 0
for mod in mods:
    path = os.path.join(dist, mod)
    if not os.path.isfile(path):
        print("FAIL: module missing:", mod); fail = 1; continue
    text = open(path, encoding="utf-8").read()
    base = os.path.dirname(mod)
    for m in re.finditer(r'(?:import|export)\s+(?:[\w*{},\s]+\s+from\s+)?["\'](\./[^"\']+)["\']', text):
        spec = m.group(1)
        target = os.path.normpath(os.path.join(base, spec))
        checked += 1
        if not os.path.isfile(os.path.join(dist, target)):
            print("FAIL: %s imports missing module %s" % (mod, spec)); fail = 1
if fail:
    sys.exit(1)
print("ok: %d import specifiers across %d modules all resolve" % (checked, len(mods)))
PYEOF
[ $? -eq 0 ] && ok "import graph resolves" || bad "import graph has unresolved specifiers"

# W3 + W5 — HTML/CSS structure and runtime readiness markers.
python3 - "$DIST" <<'PYEOF'
import os, re, sys
from html.parser import HTMLParser

dist = sys.argv[1]
doc = open(os.path.join(dist, "index.html"), encoding="utf-8").read()

VOID = {"area","base","br","col","embed","hr","img","input","link","meta",
        "param","source","track","wbr"}

class Checker(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.stack = []
        self.errors = []
    def handle_starttag(self, tag, attrs):
        if tag not in VOID:
            self.stack.append((tag, self.getpos()))
    def handle_endtag(self, tag):
        if tag in VOID:
            return
        if not self.stack:
            self.errors.append("unbalanced closing </%s> at %s" % (tag, self.getpos()))
            return
        open_tag, pos = self.stack.pop()
        if open_tag != tag:
            self.errors.append("mismatch: <%s> (opened at %s) closed by </%s>" % (open_tag, pos, tag))

c = Checker()
c.feed(doc)
c.close()
if c.stack:
    c.errors.append("unclosed tags: %s" % ", ".join(t for t, _ in c.stack))
if c.errors:
    for e in c.errors:
        print("FAIL: index.html structure:", e)
    sys.exit(1)
print("ok: index.html tags balance")

required_ids = ["topbar", "tabstrip", "error-banner", "error-dismiss", "workspace",
                "statusstrip", "status-message", "pane-home", "pane-studio",
                "pane-songdna", "pane-export", "pane-downloads", "pane-diagnostics"]
missing = [i for i in required_ids if ('id="%s"' % i) not in doc]
if missing:
    print("FAIL: index.html missing structural ids: %s" % ", ".join(missing))
    sys.exit(1)
print("ok: structural ids present (%d checked)" % len(required_ids))

# Every linked stylesheet exists in the embedded set.
for m in re.finditer(r'href="(css/[a-z-]+\.css)"', doc):
    if not os.path.isfile(os.path.join(dist, m.group(1))):
        print("FAIL: index.html links missing stylesheet %s" % m.group(1))
        sys.exit(1)
print("ok: every linked stylesheet exists")

# W5: the wails shell entry boots and the early runtime-log capture
# loads BEFORE the main chain (startup diagnostics coverage).
early = doc.find("js/earlylog.js")
main = doc.find("main.js")
if early == -1 or main == -1 or early > main:
    print("FAIL: the early runtime-log capture must load before the main entry")
    sys.exit(1)
print("ok: earlylog.js loads before main.js (startup failure capture armed)")
PYEOF
[ $? -eq 0 ] && ok "HTML/CSS structure and readiness markers conform" || bad "HTML/CSS structure violated"

# W4 — frontend↔facade command consistency.
python3 - "$REPO_ROOT" <<'PYEOF'
import os, re, sys

root = sys.argv[1]
dist = os.path.join(root, "frontend/wails/dist")

# Go canonical set: CommandID constants in internal/presentation.
go_ids = set(re.findall(r'CommandID\s*=\s*"([a-z][a-z0-9.-]*)"',
             open(os.path.join(root, "internal/presentation/commands.go"), encoding="utf-8").read()))
if not go_ids:
    print("FAIL: no CommandID constants parsed from internal/presentation/commands.go")
    sys.exit(1)

# Frontend dispatch sites: data-command attributes + runCommand("...").
fe_ids = set()
for sub in ("", "js"):
    d = os.path.join(dist, sub) if sub else dist
    for f in os.listdir(d):
        if not f.endswith((".html", ".js")):
            continue
        text = open(os.path.join(d, f), encoding="utf-8").read()
        fe_ids.update(re.findall(r'data-command="([a-z][a-z0-9.-]*)"', text))
        fe_ids.update(re.findall(r'runCommand\(\s*"([a-z][a-z0-9.-]*)"', text))
        fe_ids.update(re.findall(r'postCommand\(\s*"([a-z][a-z0-9.-]*)"', text))

unknown = sorted(fe_ids - go_ids)
if unknown:
    print("FAIL: frontend dispatches command ids unknown to the Go facade: %s" % ", ".join(unknown))
    sys.exit(1)
print("ok: %d frontend command dispatch sites all exist in the Go canonical catalog (%d ids)" % (len(fe_ids), len(go_ids)))
PYEOF
[ $? -eq 0 ] && ok "frontend↔facade command consistency" || bad "frontend dispatches unknown commands"

echo "Wails-Debugger validate: $checks checks run"
if [ "$fail" -ne 0 ]; then
  echo "FAIL: the Wails shell/frontend validation found violations"
  exit 1
fi
echo "PASS: Wails-Debugger validation conforms (syntax, import graph, HTML/CSS structure, command consistency, readiness)"
