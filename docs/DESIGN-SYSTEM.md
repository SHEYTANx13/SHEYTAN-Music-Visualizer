# SHEYTAN Design System — canonical tokens and shell sharing

This document describes the framework-independent design system that
keeps the product's presentation surfaces visually and behaviorally
identical. The product desktop shell is the Wails v3 web shell
(`cmd/app-wails` + embedded `frontend/wails/dist`); the retired Go-Gui
surface is recorded under "Historical shells" in `docs/architecture.md`.

## Source of truth

`design/tokens.json` is the single canonical token document
(schemaVersion 1, identity `BETA`). It is embedded by the `design`
Go package (`design/design.go`, `//go:embed`) and validated on load:

- structural checks (schema version, default preset existence, every
  preset inside the decoration contract ranges, every color `#RRGGBB`);
- the identity colors cross-checked against `internal/brand` constants
  (a drift between `design/tokens.json` and `internal/brand/brand.go`
  fails `go test ./design/`).

`design.Raw()` returns the exact JSON bytes so the Wails shell serves
the identical document to the web layer (`frontend/wails/dist/tokens.json`
is byte-compared against `design.Raw()` by a test — copies cannot drift).

## Token groups

| Group | Purpose |
|---|---|
| `color.surface` | obsidian `#080808`, deep-charcoal `#111111`, volcanic `#190909` |
| `color.accent` | dark blood `#9F0B18`, infernal red `#D51D2A`, ember `#FF453A`, hot ember `#FF7043` |
| `color.secondary` | antique gold `#B98A3E` (restrained secondary accent) |
| `color.text` | primary `#F2EEEE`, secondary `#A9A0A0` |
| `color.status` | accessible success/warning/error/info colors |
| `typography` | family stack + display/title/heading/body/caption scale |
| `spacing`, `radius`, `elevation` | 4 dp unit ramp, radii, elevation levels with optional crimson glow tint |
| `motion` | fast/base/slow durations, standard/emphasized easing, `reducedMotion`, `reducedGlow` |
| `decoration` | magic-circle rings, orbit nodes, rune marks, radial light, opacity/glow ceilings, embers |
| `intensityPresets` | `subtle` (0.05 / 0.15, no embers), `ritual` (0.10 / 0.35, embers), `infernal` (0.16 / 0.60, embers) |
| `breakpoints` | phone <600 dp stacked, tablet 600–959 stacked-wide, desktop ≥960 split, wide ≥1680 split-capped |
| `accessibility` | focus ring, WCAG AA contrast pairs, screen-reader announcement rules |

Decoration contract: original concentric magic circles, radial geometry,
orbit nodes and fictional rune-like marks only — never protected logos or
insignia. Decoration is always a low-opacity backdrop and must never
obscure timelines, waveforms, text or controls.

## Consumption rules

1. The Go core loads the canonical document through
   `design.MustLoad()` (embed + validation); `design.Raw()` is the
   byte authority the shell serves to the web layer.
2. The web frontend injects CSS custom properties from the served
   tokens (canonical bytes fetched at boot: `frontend/wails/dist/js/tokens.js`,
   applied across the per-element stylesheets in `frontend/wails/dist/css/`;
   the former single `sheytan.css` file was split into those per-element
   stylesheets by the run-46033044814 frontend redesign).
3. Framework-native controls are implemented once, in the web shell;
   the shell shares tokens, navigation destinations, command IDs, DTOs
   and events (`internal/presentation`) with the toolkit-free core —
   never widget instances.
4. Every persisted user choice (tab order, active destination,
   intensity, renderer preference, performance mode) lives in
   toolkit-free stores (`internal/presentation`, `internal/render`,
   `internal/perfpolicy`) so the shell and the core read and write
   identical state.

## Layout policy (system read)

The shell adapts every tab through ONE central policy
(`frontend/wails/dist/js/layoutpolicy.js`, composed by
`frontend/wails/dist/css/layoutpolicy.css`) instead of scattered
per-element heuristics. The policy READS the real environment — the
workspace container box (`ResizeObserver`), the layout and visual
viewports (including the virtual keyboard as a visual-viewport inset),
orientation from the container shape, devicePixelRatio, root-font text
scale, pointer/hover modality via `matchMedia`, safe-area insets and
the token `breakpoints` — and publishes `data-screen`,
`data-orientation`, `data-presentation`, `data-keyboard` and
`data-pointer` attributes on `<html>` plus the
`--sheytan-kb-inset` variable.

Every destination tab declares a layout profile (`auto`,
`prefer-wide`, `prefer-compact`) with its minimum usable dimensions;
`auto` follows the token screen class, a preference may only choose
between FEASIBLE presentations, and no preference can force an
unusable layout (below the compact minimum the compact composition is
kept and the policy records the degraded state with its reason). The
active tab's profile re-decides on every activation; presentation
switches toggle classes only — panes are never re-created, so scroll
position and unsaved form state survive a rotation, resize or
keyboard event. There is no user-agent or device-model detection
anywhere. The Settings pane renders the live measurement verbatim
(`#screen-kv`): the readout is evidence, never a claim. There is no
decorative motion on this layer; layout properties are never
transitioned.

## Scroll and chrome contract (run 46550921922 tasks 3-4)

The application is a single vertical page with ONE root scroller (the
document), and the horizontal axis of that root scroller is locked:

- **Vertical-only scrolling** — `overflow-x: clip` (never `hidden`:
  clip does not create a scroll container, so sticky chrome and
  programmatic vertical scrolling keep working) plus
  `overscroll-behavior-x: none` on html/body; a page-level wheel guard
  (js/scrolllock.js) neutralizes horizontal-dominant gestures; a
  scrollX pin corrects residual drift and reports it through the
  runtime log. Component-INTERNAL horizontal scrollers — the compact
  tab strip, the log tail, wide tables — keep their native
  interaction; the lock touches only the root scroller.
- **Sticky navigation chrome** — the top command bar and the
  destination strip stay visible at every scroll depth
  (`position: sticky`; opaque surfaces, deliberate z-layering). The
  strip pins directly BELOW the bar via the measured
  `--sheytan-chrome-top` variable, refreshed by a ResizeObserver so
  text scaling and rewraps never misplace it. Sticky (not fixed)
  means the chrome keeps its natural flow slot: no layout jump, no
  overlap at the top, no padding compensation anywhere.

## First-run display and typography detection (run 46550921922 task 5)

The FIRST launch reads the real display environment — screen
resolution, devicePixelRatio (DPI scaling), the OS text-scale
preference (root font size vs the 16px baseline) and the reduced-motion
accessibility preference — and persists it as a versioned snapshot
(`sheytan.firstrun.v1`, localStorage). The snapshot applies a BOUNDED
typography scale (0.85x-1.5x of the 16px base — an OS text scale can
never double-scale a WebView that already applies its own zoom) and
carries `data-firstrun-*` hints on `<html>` for first-paint sizing.
Safe defaults: when screen metrics are unavailable, nothing is scaled
and the token-driven layout stands as-is. Later runs apply the STORED
baseline and never overwrite user customization; the Settings pane
renders the snapshot verbatim (`#firstrun-kv`) and a button re-baselines
as a deliberate USER action. Live display changes (window moved to
another monitor, OS scale changed) are handled by the live layout
policy above — not by re-baselining the snapshot.

## Comprehensive runtime logging (runs 46550921922 task 2 + 46691002667 task 1)

One live log carries BOTH sides of the application; nothing visible
is silent.

**Frontend capture (run 46550921922).** Uncaught exceptions,
unhandled promise rejections, console error/warning output AND (run
46691002667) pane-visible API failures (js/api.js `showAPIError`)
are captured (js/uilog.js) and posted to `POST /api/uilog`
(internal/transport/wails/service_uilog.go), which writes each
record through the LIVE application log with the same
severity/component/timestamp line contract as the Go records — UI
errors are traceable in the Diagnostics log tail next to backend
errors. The intake is bounded and deduped on BOTH sides (client
counting + a token bucket; a server-side dedupe window plus a hard
256-record session budget with one honest exhaustion warning).
Payloads carry error text, source file:line and counts only — no
user content, no paths, no credentials; the ASCII log handler
redacts credential-shaped material at write time. A refused record
is surfaced once in the status strip ("kept locally only") and
never crashes the shell.

**Backend coverage (run 46691002667).** Previously the web-shell
backend logged only its startup banner; every visible failure below
it was log-invisible. Now: (1) the facade logs every command
outcome — invalid/unknown input as WARN `command.invalid`, refused
operations as ERROR `command.rejected`, consequential mutating
commands as INFO `command ok`, each carrying the command id and
reason (`service.go` `logCommandOutcome`); (2) the studio mirrors
its consequential lifecycle events from the single `emit()` choke
point (`import.*`, `analysis.*`, `export.*`, `project.*`; failures
ERROR, completions INFO; progress-class events are excluded — they
are high-frequency and carry no new failure information); (3)
terminal play outcomes log (`play.failed` ERROR, `play.superseded`
WARN, `play.device` INFO); (4) containment is never silent — a
panic in the `/api/command` handler is logged with a stack AND
answered as a typed 500, a mediatools-installer panic logs through
the same `logPanic` writer, the studio play dispatcher records
`play.sink.panic`, and the transport trampoline reports through the
shell-installed `playback.PanicHook`. Every logging helper is
panic-guarded and nil-safe: a broken log can never break the
operation that produced the record.

**Reading the log.** The Diagnostics log tail renders one styled
line per record with severity classes (ERROR red, WARN gold;
js/runtime.js `renderLogTail`, textContent-only — log content can
never inject markup).

## Error surface policy (run 46691002667 task 2)

The global error banner is a PASSIVE alert: it states the failure
honestly and carries a dismiss control — never a persistent Retry
button. Recovery is owned by the bounded background loop in
boot.js, which re-runs the staged refresh while the API is
unhealthy and restores the fast tick on success WITHOUT navigating
the user. The active workspace destination is tracked
(`state.activeDest`) and survives every tab-strip re-render, so a
recovery pass (or any refresh) can never throw the user back to
the first tab — the workflow the user is in is preserved.

## DNA-to-video workflow (run 46691002667 task 3)

A ready Song DNA — or a ready world plan — leads directly into
music-video creation: a one-click `Create music video` (DNA pane)
or `Render this world to video` (Worlds pane) action starts the
real Go export pipeline (`export.start` with no overrides — the
facade attaches the live visualizer configuration the DNA already
shaped) with the native save dialog, then live progress in the
Export tab. The dialog-cancel outcome is reported honestly (no
video written), never as a fake success. When the FFmpeg/FFprobe
engines are missing or unusable, the same action routes the user
to the one-click Downloads install, and the Export pane mirrors
the real media-tools state in a guidance row
(`exportpane.js updateEngineNote`) — engine absence is a guided
state, not a dead end.

## Mesh tab (mesh computing — disabled SOON placeholder)

The Mesh tab is a disabled SOON destination since run 46433482212
(owner blueprint 30 Nov 2026 §05): a placeholder for a mesh surface
the product has not shipped must not surface a half-deployed feature,
so the catalog entry is `available=false` with an honest empty state,
the tab is natively disabled (`disabled` + `aria-disabled`, no
activation handler, a visible SOON badge `.tab-soon` in
`css/tabstrip.css`), and an unavailable destination can never become
or stay active (a persisted layout pointing at mesh falls through to
the first available destination). The `/api/meshplan` backend
(`internal/meshplan` — the deterministic mesh/geometry budget grounded
1:1 in the renderer's geometry constants) and the pane files
(`js/meshpane.js`, `css/mesh.css`) are KEPT for the later
scene-runtime workstream (blueprint §08/§09); they are unreachable
from the tab strip until the mesh surface ships.
