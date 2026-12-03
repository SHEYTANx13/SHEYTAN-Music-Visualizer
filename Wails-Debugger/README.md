# Wails-Debugger — the Wails v3 shell and frontend debugging toolkit

SHEYTAN Music Visualizer · SHEYTAN™ · Licensor: Parsaetak

A functional debugging and verification environment for the EXISTING
Wails v3 desktop application (pinned wails v3.1.0, vanilla JS
ES-modules frontend under `frontend/wails/dist` — one file per
element, no bundler). It does NOT migrate the project to another UI
framework and it does NOT expose any production user to developer
tooling: everything here is a static, offline verification of the
source tree that ships.

## One driver

```bash
bash Wails-Debugger/validate.sh
```

Every check maps to a defect class this repository actually hit:

| Check | Defect class it prevents |
|---|---|
| W1 `node --check` every ES module | a module that fails to parse kills the WHOLE import chain at startup |
| W2 import-graph resolution | the run-46168717789 class: a missing import made every ready refresh throw and froze the polling loop |
| W3 HTML/CSS structure (python html.parser: tag balance, required structural ids, linked stylesheets exist) | broken markup/missing panes; the one-stylesheet-per-element contract |
| W4 frontend↔facade command consistency (every `data-command`/`runCommand`/`postCommand` id must exist in `internal/presentation/commands.go`) | the "silent button" class — a UI control dispatching a command the Go facade does not know |
| W5 Wails runtime readiness markers (early runtime-log capture loads BEFORE the main chain) | startup/module-init failures invisible to the app runtime log (mission §4 frontend coverage) |

## Self-test (required CI gate)

```bash
bash Wails-Debugger/selftest.sh
```

Runs all four detectors against generated fixture trees containing
each defect class (negative controls), a clean control (the detectors
are not positive-only), and the REAL repository tree.

## Runtime debugging facilities (development only)

- The frontend already ships the early error capture
  (`frontend/wails/dist/js/earlylog.js`) and the bounded full capture
  (`js/uilog.js`) — every console/uncaught/rejection/resource record
  reaches the canonical app.log through `POST /api/uilog`
  (`internal/transport/wails/service_uilog.go`). Debugging a UI
  problem therefore STARTS from the Diagnostics pane log tail.
- Devtools in the WebView are a DEVELOPER activity launched locally
  (e.g. `SHEYTAN_DEBUG=1` builds / a local dev runner); nothing in
  this directory adds debug endpoints, open listeners or developer
  tooling to production packages.
- Wails-side diagnostics (window lifecycle, service registration,
  transport) are routed into the same app.log by the shell
  (`application.Options.Logger` with `component=WAILS`, see
  `internal/transport/wails/app.go` BuildApp).

## Boundaries

- Static checks only in CI — no headless browser is required, so the
  gate runs in seconds on any lane.
- Go-side debugging lives in the sibling `Go-Debugger/` toolkit (the
  two are deliberately separated by technology, not by purpose).
