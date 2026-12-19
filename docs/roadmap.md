# roadmap.md — SHEYTAN Music Visualizer Product Direction

SHEYTAN™ · Licensor: Parsaetak · © 2024–2026 Parsaetak. All rights reserved.

This document is the authority for the full product direction and phase
statuses. Future features are described as planned; nothing here may be
read as delivered without code, tests and/or CI evidence.

Status vocabulary (only these): `PLANNED`, `IN PROGRESS`, `DELIVERED`,
`BLOCKED`, `DEFERRED`. A feature is `DELIVERED` only when code, tests
and/or CI prove it.

Session record — run 50205916930 repair (2026-12-18): `sheytan_nogpu`
REMOVED; the full GoGPU renderer (hardware priority Vulkan → Metal →
DX12 → GL, pure-Go software backend, honest CPU fallback) now links
into EVERY build via the proven `purego,nofakecgo` (product) and
`goffi_static,purego` (CGO verification) profiles. go-mod-tidy-verify
(stale yaml indirect), govulncheck (now exit 0 against the real
production graph) and package-status-record (dependent-skip) repaired;
NEXT-002 (pure-Go fixture completion) COMPLETE — `scripts/ci/tests/`
is interpreter-free and the archtest gate covers it. The GPU WGSL
pipeline (Radial Spectrum; adapter → device → shader → render →
readback) executes and is verified on the pure-Go software backend in
headless CI (`TestGPUPipelineRenderReadbackVerify`,
`TestPaletteReachesGPUShader` — reported as `software`, never
hardware). WGSL coverage for the remaining seven visualizer modes and
the Mesh compositor stays the next renderer workstream (see NEXT-4).

Session record — run 50245688224 repair + Stage 2 slice (2026-12-19):
package-status-record ROOT CAUSE fixed (the py->Go port left a legacy
positional inside the Windows caller's argument array — Go flag parsing
stops at it; flags-only contract restored and hardened); CodeQL CWE-22
zip-slip repaired in scripts/ci/zipinspect (name-layer hardening +
resolved-path containment, regression vectors from the alert); the
android no-cgo playback split removed the last pure-Go android
cross-compile blocker (oto oboe requires cgo; typed
ErrAudioOutputUnavailableWithoutCGO + honest silent fallback). Stage 2
clean-structure slice DELIVERED: internal/timeline (immutable
deterministic seek timeline with pre-computed DSP/beat-phase/cue data
for instant seeking and clip-scoped batch export) and
internal/modulation (pure-Go conditioner chain + Modulation Matrix
producing the shared RenderFrameUniforms contract for GPU and CPU).
The WGSL pipeline expansion for the remaining seven visualizer modes
and the Mesh compositor stays the next renderer workstream (NEXT-4);
wire-up of timeline/modulation into studio/export/render consumers is
the next integration slice.

---

## Session record — run 50138503001/50138503162 repair (2026-12-18): hosted gates root-caused, pure-Go migration COMPLETE

All hosted blockers of runs 50138503001 (build.yml) and 50138503162
(codeql.yml) were root-caused and fixed: missing same-job ci-tools
build steps (write-manifest, validate-apk), the goffi_static-only tag
set in analyze_go, the 256 MiB xz dictionary of the rotated FFmpeg pin
against the 128 MiB reader cap, the run_jsonfield scope defect in
build-linux.sh, and stale go-gui/python prose. Pure-Go migration item
(NEXT-2) is COMPLETE: the three deferred helpers are now Go tools
(scripts/assets/gen_icon, scripts/ci/exprcheck, scripts/ci/gatebodycheck)
with tests; the emergency fallback and the zip packaging gate are pure
Go (scripts/ci/emergencyemit, scripts/ci/zipinspect); zero .py files
remain; the archtest python gate is zero-exception for .py files and
every CI-load-bearing surface. The 600-line file-size budget + allowlist
was removed by explicit task order; the toolkit and DAG gates stay.
Remaining known items: the Mesh workspace feature and interactive
Diagnostics verification (NEXT-4, unchanged scope; the test-ci-plumbing
heredoc remainder — the old NEXT-002 — was completed by the
run-50205916930 repair).

## Session record — run 48156893106 (2026-12-17): fullscreen DELIVERED (was an open roadmap item)

The fullscreen/window-state item moved from open to DELIVERED: internal/fullscreen is wired
into the Wails shell (F11 toggle, Escape exit-from-observed-fullscreen only, persisted intent
restored at startup via config/window-state.json), with fixtures on both build profiles.
Recorded next workstreams: renderer-level world-asset integration (preview + exported video
consume plan elements), template refresh, chunking of the 16 allowlisted oversized files,
conversions of the three deferred local helper scripts, Mesh and interactive Diagnostics.

## Product outcome

A premium local desktop **music-visualizer studio** that analyzes each song
and generates a unique visual identity from its frequency, rhythm, dynamics
and musical structure. Users customize the scene and export synchronized
MP4 music videos up to 3840×2160 (4K). Everything — analysis, rendering,
encoding — runs locally. No cloud dependency, no account, no telemetry.

Visual direction: black and red (hellish / infernal), premium, cinematic,
restrained. Black dominates; red is the accent. Identity tokens live in
`internal/brand/brand.go`.

## Foundation architecture

- **Go** owns application lifecycle, project model, audio-analysis
  coordination, the deterministic frame timeline, render scheduling,
  configuration, diagnostics and export orchestration. First-party engines
  are Go-only and local.
- **Presentation shell** owns the desktop UI only — never the media
  renderer or export-frame renderer. The product desktop shell is the
  Wails v3 web shell (`internal/transport/wails`, `cmd/app-wails`,
  purego profile; full GoGPU stack linked since the run-50205916930
  repair), consuming the same toolkit-free
  core contracts. Fyne and Go-Gui are retired and kept out by the
  enforced `scripts/ci/check-no-fyne.sh` gate (run 44462492262
  migration; go-gui retirement run-46033044814).
- **Local storage** owns project metadata, presets, thumbnails and user
  settings; source media is referenced, not copied unnecessarily.
- **Audio, graphics and video backend integrations sit behind narrow Go
  interfaces** with clear CPU fallbacks where meaningful.
- **UI, preview and offline export share the same deterministic visual
  render model.** The UI preview is never the source of truth for exported
  frames.
- No cloud render path, remote visualizer service, or mandatory account —
  ever.

---

## Phase 1 — foundation mission (this phase)

| Item | Status | Evidence |
|---|---|---|
| Root documents (`license.md`, `readme.md`, `agent.md`, `roadmap.md`, `ai-notes.md`) | DELIVERED | files present, mutually consistent |
| Go/Fyne application scaffold, identity, buildinfo, logging authorities | DELIVERED | `internal/*`, `cmd/*`, `ui/fyne`; `go build ./...`, `go test ./...` PASS |
| `--version` / `--self-check` CLI contracts | DELIVERED | captured in `evidence/phase1-build.log` |
| Build scripts with first-byte capture and true exit codes (Linux + Windows) | DELIVERED (Linux executed; Windows script statically validated, NOT RUN — no Windows host) | `evidence/phase1-build.log` |
| `build.yml` (canonical build workflow; renamed from build-desktop.yml in the run 44449832903 repair; preflight, Windows x64 UCRT64, Linux x64, macOS arm64, Android/iOS experimental compile smoke, collect-logs) | DELIVERED as workflow definition; 2026-11-06 repair: guaranteed log bootstrap in every job, fully independent evidence DAG (a failed preflight can no longer skip Windows/Linux), attempt-suffixed artifact identity, emergency fallback report, GATES NOT REACHED semantics. 2026-11-07 repair (run 42231355353): the "Verify UCRT64 toolchain" step is EXECUTED (scripts/ci/Verify-UCRT64.ps1 invoked as a file — the bare script-block-into-Tee-Object false green is gone), manifest rows carry kind + result basis, and the Linux job installs xvfb + x11-utils so the GUI smoke can prove a mapped window. 2026-11-24 update (run 45347124889 repair): the iOS compile smoke was removed everywhere (job, build-ios.sh, gomobile glue tags, manifest, collector mapping, docs) — iOS is not a supported target at this stage; go-gui v0.99.1 is the UI toolkit. HOSTED CI: NOT RUN (no push was made) | actionlint + YAML parse + semantic spot checks + `scripts/ci/tests/test-ci-plumbing.sh` PASS (`evidence/phase-workflow-validation.log`) |
| `codeql.yml` (go manual + actions none) | DELIVERED as workflow definition; 2026-11-06 repair: structured capture for the traced build, per-leg attempt-suffixed parts, least-privilege caller. Go-file coverage 40/66 explained: 66 = 40 production + 26 test files (extract_tests=false); `scripts/ci/tests/test-codeql-coverage-inventory.sh` reproduces the proof. CodeQL execution itself: NOT RUN (no push) | `evidence/codeql-coverage-inventory.txt`, `evidence/phase-codeql.log` |
| Log capture + consolidation subsystem with fixture tests | DELIVERED | `internal/cilog` tests PASS |
| Source archive + external handoff note | DELIVERED | ZIP integrity + extracted-tree verification |
| Runtime logging users can attach (run 42481815519) | DELIVERED: `internal/logging` rewritten as a normal-startup subsystem (readable UTC text `app.log`, 5 MiB rotation with one retained generation, append never truncate, stderr fallback surfaced, legacy `%APPDATA%`/`~/.config` logs preserved by copy as `app.legacy.log`, concurrent-writer safe, `--debug` verbose mode without changing default volume). Startup wiring resolves the data layout BEFORE any subsystem. Probe evidence: real binary run in portable mode with a space-containing path — banner, subsystem events, concurrent records, clean shutdown, second launch appends | `internal/logging`, `ui/fyne/runtime.go`, `cmd/sheytan-music-visualizer` |
| Predictable app-local data layout (run 42481815519) | DELIVERED: single resolver `internal/apppaths` (portable marker / installed per-user LOCALAPPDATA / XDG / visible fallback with reason), directory bootstrap with write probes, non-destructive migration; `studio.DataDir()` no longer invents its own `os.UserConfigDir()` path; packages stage the full tree (exe, license.md, readme.md, `portable.mode`, `tools/ffmpeg/`, `data/`) with ONE top-level folder | `internal/apppaths`, `internal/studio`, `scripts/build/*`, `packaging/` |
| Fullscreen state controller (run 42481815519) | DELIVERED: `internal/fullscreen` — desired (persisted `config/window-state.json`) vs observed (`Window.FullScreen()`) separation, F11 toggle + Esc exit, event-driven debounced reconciliation (no timers, no focus stealing, user exit is final), geometry preservation, refusal handling with truthful logging. State-transition tests PASS; interactive desktop flows: NOT RUN (headless host) | `internal/fullscreen`, `ui/fyne` |
| FFmpeg single resolution authority + app-local tools (run 42481815519) | DELIVERED: `internal/fflocate` (configured override > app-local `tools/ffmpeg/bin` > PATH) used by BOTH export and the optional audio adapter; dead `pathOverride` removed. No binary bundled — redistribution cannot be legally verified for this proprietary package within this task; documented in `packaging/FFMPEG-TOOLS-LICENSING.md` | `internal/fflocate`, `internal/export/ffmpeg.go`, `internal/audio/decoders_ffmpeg.go` |
| Direct artifact delivery (run 42481815519) | DELIVERED: final `SHEYTAN-Music-Visualizer-all-logs.txt` uploaded with upload-artifact v7 `archive: false` (plain-text download, ZIP-signature gate added in the workflow), Windows portable ZIP and Linux portable tar.gz uploaded non-archived (no double ZIP); artifact id/URL recorded to the job summary after upload | `.github/workflows/build-desktop.yml` |
| Package license identity gates (run 42481815519) | DELIVERED: byte-for-byte SHA-256/cmp comparison canonical → staged → extracted archive in both platform build scripts; gates fail the run on any mismatch | `scripts/build/build-windows.ps1`, `scripts/build/build-linux.sh` |
| Virtual-display GUI smoke with window proof | DELIVERED: the gui-smoke gate polls Xvfb readiness (xdpyinfo, bounded), asserts a MAPPED application window (xwininfo root tree, product-title match), keeps it under observation, scans the UI log for panics and closes gracefully via SIGTERM with a bounded wait; SIGKILL is cleanup-only and recorded as a failed graceful-close assertion. Tooling (xvfb, x11-utils) is installed by the Linux CI job. It is virtual-display evidence and never real display-driver/physical-GPU evidence. | `scripts/build/build-linux.sh` (gui-smoke gate), `scripts/ci/tests/test-ci-plumbing.sh` D26 |

## Phase 2 — studio and media implementation (Phase 2 slice, 2026-11-04)

Status after the Phase 2 session (evidence: `evidence/phase2-build.log`,
`ai-notes.md`). Statuses distinguish what is implemented+verified locally
from what still requires hardware or hosts this session never had.

1. **Studio foundation UI/UX** — DELIVERED. Full studio shell (top bar,
   library/presets rail, live preview of actual renderer output, inspector,
   audio-clock transport, export dialog) with the hellish black/red theme
   driving real widgets. Keyboard navigation beyond tab order: DELIVERED
   (Space = play/pause, Left/Right = ±5 s seek through the same service
   actions as the transport buttons; `ui/fyne/studio.go`).
2. **Media foundation** — DELIVERED. WAV (int16/int24/int32/float32), MP3,
   FLAC, Ogg/Vorbis import through first-party Go decoders; canonical
   48 kHz stereo float32 disk cache with fingerprint-keyed sidecars,
   bounded streaming, cancellation; malformed-input tests.
   M4A/AAC/ALAC input: DELIVERED as an OPTIONAL adapter through the
   user's local FFmpeg/ffprobe (no bundled codec, no new dependency;
   the formats register only when FFmpeg is present and the registry,
   UI file dialog and cache sidecars report the provenance truthfully;
   `internal/audio/decoders_ffmpeg.go`). First-party AAC decoding
   without FFmpeg remains deliberately not promised.
3. **Audio playback and synchronization** — DELIVERED (Linux). Oto v3
   single context/player, seek/pause/stop/volume, buffering-aware playhead
   with documented latency uncertainty. Windows playback runtime: NOT RUN
   on this session's Linux host. Manual tempo/offset correction: DELIVERED
   (per-project tempo override 30–300 BPM that bypasses the confidence
   gate, ±5 s sync offset; both reach the shared frame model and persist
   in projects; `internal/studio`, `internal/project`).
4. **DSP / song analysis** — DELIVERED. Hann FFT-2048/hop-512 (Gonum),
   RMS envelope, bass/mid/treble bands, spectral centroid, flux/onset
   detection with adaptive threshold, BPM estimate with confidence,
   half/double-time handling, waveform envelope and spectral rolloff
   (85% energy accumulation frequency). Verified against generated
   fixtures (pure tones → bands/centroid/rolloff; 120 BPM click → BPM;
   broadband clicks → high rolloff; steady tone → unreliable).
5. **Song-specific identity (`Song DNA`)** — DELIVERED. Deterministic
   derivation from measured features + content fingerprint + user seed;
   reproducibility verified by test; measured-vs-artistic split documented
   in the UI.
6. **Visualizer engines** — DELIVERED. Spectrum Bars, Radial Spectrum,
   Waveform and Particle Field all respond to measured audio features with
   bounded complexity; preview and export share the same logic, config and
   scene contract; determinism verified per mode. Layered
   compositions: DELIVERED on the CPU renderer (a dimmed background
   mode behind the primary mode, user-selectable with bounded
   intensity 0–0.6, deterministic, preview and export share it; the
   GPU shader path covers the primary radial mode only and reports
   honestly; `internal/visualizer.Config.BackgroundLayer`,
   `internal/render/cpu.go`).
7. **GPU backend** — DELIVERED as code with an honest evidence chain.
   `github.com/gogpu/wgpu` v0.34.7 renders the Radial Spectrum mode
   through a WGSL fragment shader with submit + verified readback; the
   full pipeline proof passes on the software adapter and the renderer
   refuses to label software/noop adapters as GPU. 2026-11-07 repair
   (run 42231355353): adapter classification is PROPERTY-based
   (`classifyAdapterInfo`: PCI identity — Microsoft's 0x1414/0x008c
   software adapter — device type, backend) and every renderer reports a
   device class of hardware / software / virtual / unknown; only
   `hardware` can ever be selected as the GPU backend, so a dx12-reported
   "Microsoft Basic Render Driver" (WARP) can never be presented as
   physical GPU acceleration even when the D3D layer mislabels its device
   type. Hardware-GPU execution (Vulkan/DX12/Metal): **NOT AVAILABLE** —
   the verification host has no GPU/display; must be proven on real
   hardware before any acceleration claim. CPU fallback always available
   and verified.
8. **Export pipeline** — DELIVERED (Linux). Deterministic frame schedule,
   streamed RGBA to local FFmpeg, canonical-WAV audio, H.264/AAC,
   720p/1080p/1440p/4K at 24/30/60, quality presets, real progress,
   cancellation, atomic finalize, ffprobe validation. Verified: 1080p30
   and 4K24 short-fixture proofs with metadata/duration/codec checks.
   Windows export runtime: NOT RUN (no Windows host). Hardware encoders
   (NVENC/QSV/AMF) are offered only after a proof encode; none proven on
   this host.
9. **Presets/projects** — DELIVERED. Versioned JSON with validation,
   atomic save, unknown-field tolerance, media relinking, four built-in
   presets (Hellfire Pulse, Crimson Orbit, Obsidian Wave, Ember Storm);
   round-trip tested.
10. **Quality/security** — PARTIALLY DELIVERED. Race tests pass on the
    concurrent core packages; `go mod verify`/`tidy -diff` clean;
    govulncheck (pinned v1.9.0): **no vulnerabilities found** after the
    minimal safe bump (x/net v0.62.0, x/text v0.43.0, x/image v0.45.0);
    licence inventory updated. Performance benchmarks: DELIVERED
    (`internal/dsp/bench_test.go`, `internal/render/cpu_bench_test.go`;
    reference numbers in `ai-notes.md`). GPU-device-loss recovery
    drills: the recovery PATH is drilled (injected ErrDeviceLost →
    FALLBACK state + explicit "device lost:" detail + valid CPU frame;
    `internal/render/gpu_recovery_test.go`); a drill on real hardware
    remains open. Windows packaging/signing: portable staging+ZIP
    proven in the hosted run; code signing still NOT DONE (no
    certificate).

## Research questions kept open for Phase 2

Do not lock unproven libraries during Phase 1. Each item below is an
explicit research gate with measurable requirements:

- **DSP/FFT**: which Go implementation offers numerical correctness,
  maintenance, performance and license compatibility on Windows? Gonum is
  a conservative candidate to evaluate, not a mandate.
- **Decoding**: which decoders cover the required formats? Prefer Go-native
  libraries or OS codec interfaces; document coverage and licensing. Do
  not silently make an external FFmpeg install a mandatory runtime
  requirement.
- **Playback**: which Go playback library gives device stability, seeking,
  buffer/clock observability and Windows support?
- **GPU**: which Go-accessible API works reliably with Windows Direct3D 12
  and can expose real execution/readback? Treat a young or pre-1.0 WGPU
  wrapper as experimental until tested on target hardware.
- **Encoding**: what is the defensible local MP4/H.264/AAC path on Windows?
  Evaluate Windows Media Foundation bindings and codec redistribution
  terms. If an external codec runtime would be required, stop and present
  the exact licensing/runtime trade-off instead of silently adopting it.
- **Hardware encode**: which GPU video-encoding APIs exist on target
  devices/drivers? GPU rendering and hardware video encoding are separate
  capabilities; never conflate them.

---

## CI repair sessions (runs 42231355353 / 42376176493)

The run-42231355353 repairs (Windows build-metadata `-X` contract, executed
UCRT64 identity gate, header-aware `_UCRT` probe, gate tag isolation,
gofmt exit handling, collector report reconciliation) are recorded in
`ai-notes.md` (2026-11-07 session).

The run-42376176493 repairs (2026-11-08, all local, no push) close three
further CI-integrity defects: (1) the manifest is now written by a
deterministic, atomic, self-validating writer (`scripts/ci/write-manifest.py`)
so a missing JSON tool can never again leave an empty manifest behind and
fail the primary collector (rc=2) the way this run did; (2) the UCRT64
gate locates `_mingw.h` at the UCRT64 target header root (verified against
the pacman package database) instead of GCC's private include directory,
with a separate compile/link probe — the run's false negative class is
covered by runtime fixtures; (3) the Linux GUI smoke asserts the real
X11 viewability contract (`Map State: IsViewable` at readiness, through
the observation window and before shutdown) instead of XID existence, and
records headless audio as a structured environment limitation with a
test-only null-PCM configuration. Verification:
`evidence/local-verification-run-42376176493-repair.log`. Hosted
confirmation on the exact repair commit remains NOT RUN (no push was
made).

## CI repair session (2026-11-06, run 42026322748)

The consolidated-log/workflow repair for GitHub Actions run 42026322748 is
complete and locally verified. Root cause and fix map: `evidence/run-42026322748-forensic-analysis.log`.
What changed and why: `ai-notes.md` (2026-11-06 section) and `note.md`
(external handoff). Local verification: full Linux ladder PASS (tests, race,
export proofs, GUI smoke on Xvfb, govulncheck), collector fixtures PASS,
workflow validation PASS. Everything hosted (the actual workflow run,
Windows-target build, CodeQL alerts) remains NOT RUN / NOT OBSERVED because
no push was made — the status vocabulary above was not inflated.

## Phase boundary rule

Phase 1 delivered the foundation only. Phase 2 (this session) implemented
and locally verified the studio slice listed above; every NOT DONE / NOT
RUN / NOT AVAILABLE item is stated exactly and requires either real
hardware (Windows host, hardware GPU) or explicit follow-up work. See
`ai-notes.md` for the evidence-backed state and the next narrow mission.

## CI repair session (2026-11-13, run 43090342995 — delivered locally, awaiting user-triggered CI run)

DELIVERED (code + local Linux verification; hosted CI is the platform authority):

- Playback transport clock contract (APP-19), close/shutdown state
  machine (APP-20), responsive breakpoint shell with viewport matrix
  tests (APP-21), first-frame deferral + idle throttle (APP-22/23),
  `--build-info-json` identity authority + package-status observer
  repair with enforced VERIFIED/TEST_ONLY/UNAVAILABLE semantics
  (APP-24/25), resolver contract R8 + interpolation R9 (APP-26),
  SC2129 fix + online zizmor mode (APP-27), docs index + traceability
  (APP-29). Local evidence and honest gaps: `docs/REQUIREMENTS-
  TRACEABILITY.md` and that session's execution note (git history;
  the standalone file was retired by the run-46121470729 docs
  cleanup).

PLANNED (unchanged, owned by the next hosted run): Windows-hosted rerun
of the playback suite and observer fixtures, CodeQL on the repaired
commit, and the consolidated-log collector reaching terminal success.
(Run-46121470729 update: the static-validation zizmor gate is back to
the documented deterministic OFFLINE mode — the "online zizmor audit
result" item is obsolete and was removed; the hosted red class of the
online gate is recorded in that run's evidence instead.)

## CI repair session (2026-11-11, run 42921967187)

The shared Windows-gate root-cause repair is complete and locally
verified. Root cause: the three failed gates all dot-sourced helpers
through `$env:SHEYTAN_REPO_ROOT`, which the spawned gate process never
had (reproduced verbatim pre-fix: `evidence/repro-run42921967187-repo-root.json`).
The contract now has three independent layers (workflow job env, parent
assignment, generated-gate preamble with GITHUB_WORKSPACE fallback and
validated helpers via the new `scripts/ci/Resolve-RepoRoot.ps1`).
Additionally delivered this session: the single canonical Windows package
path (VERIFIED or TEST-ONLY upload; the run-42939743766 repair retired the
recovery-EXE/staged-folder duplicates), machine-readable per-gate result
records, CodeQL Go test
extraction, pinned actionlint/zizmor preflight validation, Dependabot,
SECURITY/CONTRIBUTING docs, the docs/ set (ci, diagnostics, architecture,
performance), and two measured output-identical optimizations (DSP
allocations −98%, render bars −18.7% — see
`docs/performance-baseline.md`). Hosted verification of this source
update remains NOT RUN (no push permitted).

## Update session (2026-11-27, run 45678113841 repair)

DELIVERED locally (hosted CI remains NOT RUN for the candidate — no push
was authorized; the same honesty boundary as every prior session):

- Conclusion-vocabulary repair for the hosted diagnostics chain: the
  run-45678113841 `build-macos` "abandoned" conclusion can no longer
  blind the collector (see `docs/CI-DIAGNOSTICS.md`, "Job conclusions
  are recorded, never rejected").
- Real system-profile and secure-network surfaces in the Wails web
  shell (`/api/system`, `/api/network`, user-triggered bounded probe).
- Honest state repairs (downloads catalog row, requirements pane,
  templates pane real parameters) and staged loading/boot skeletons.
- PLANNED (not delivered here): user-authored custom visualizer
  template packs for 3D/world scenes — the web slice states this
  boundary verbatim and the native shell owns live editing; a full
  authoring pipeline needs new studio persistence, native-shell parity
  and content-integrity gates before any DELIVERED claim.



## Update session (2026-12-08, run 47677074549 mission)

DELIVERED locally (hosted verification remains NOT RUN — no push was
authorized; the standing honesty boundary):

- BETA-OPTIONAL publication policy with self-reporting evidence
  (`scripts/ci/publish-gate.sh`, `test-publish-beta-policy.sh`,
  documented canonically in `docs/ci.md`): a publisher refusal records
  BLOCKED and no longer reddens a beta run whose required gates are all
  green; publication itself stays fail-closed; `PUBLISH_STRICT=1`
  restores the strict release behavior.
- Per-generation variation seed delivered end-to-end (plan layer:
  `mvplan.BuildWithVariation` + persisted `variationSeed`; studio
  policy: locked > persisted-generation > fresh crypto/rand;
  `worlds.plan.regenerate` command + Worlds-tab "New variation"
  button; 10 new fixtures). Repeatability of saved generations and
  invariance of measured DSP facts are test-locked.
- Dependency and action upgrades applied exactly as ordered: gputypes
  v0.9.2, xz v0.5.18 (with the read-time bounded-rejection behavior
  locked by tests), codeql-action v4.39.5 SHA-pinned at all four sites.
- Asset catalogue: +4 authored entries (7 sigils / 5 trees) consumed by
  the plan's asset picks and the OBJ export; family-count fixtures
  updated.

IN PROGRESS / next workstream (unchanged priority order):

- World-asset rendering integration: plan elements (assets, floors)
  still reach the Worlds UI and the OBJ export only; the frame
  renderers do not yet consume them. This is the remaining gap between
  "selectable asset" and "asset visible in preview + exported video"
  (mission §2 CRITICAL). No UI surface claims otherwise.
- Template refresh (mission §3): the existing template catalogue is
  unchanged this run; the variation-seed plumbing is the prerequisite
  layer the refresh builds on.
- NQ queue carried forward: owner push + hosted rerun (NQ-1'), pwsh
  one-EXE gates (NQ-2), desktop walkthrough (NQ-3'), editable DNA
  mappings (NQ-9).
