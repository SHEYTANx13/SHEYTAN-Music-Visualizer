# Troubleshooting

Status: current as of run 46188188887 (2026-11-29). This is the canonical
user-facing diagnostics + troubleshooting document (the former separate
`docs/diagnostics.md` was merged here — one subject, one document).

## No log to attach (Windows and every platform)

The app shell writes the runtime log at the path shown in Diagnostics
(data root `logs/app.log`). Since run 46168717789 the Wails shell opens
this log itself — before this repair only the CLI did, so the product
window produced no log at all. Use **Diagnostics → Export diagnostics
bundle** to write a single ZIP (app log, rotated generation, crash
reports, build metadata, data-layout facts) through a native save
dialog and attach it to a bug report. If the log writer is a stderr
fallback, Diagnostics says so explicitly (the data-layout reason is the
place to look).

## Checking that the app really collects logs while running

Diagnostics proves the log writer's existence (the `log-writer` self
check) AND its content: the **Running log (live tail)** card reads the
last lines of the live `app.log` directly (bounded: a 16 KiB window,
120 lines, control bytes sanitized). Press **Refresh log tail** — a
`live` state means real lines came from the real file while the app
runs. `unavailable` names the exact reason (stderr fallback = the log
directory could not be opened; check the data-layout self check). The
tail is read only when you ask; nothing polls it.

## Performance on this machine (on demand)

Diagnostics → **Live performance** samples THIS process only when you
press the button: CPU usage as a real delta since the previous sample
(the first sample says it is the baseline — sample again for the
percentage), uptime from the true process-start anchor, Go heap and
runtime memory, goroutines, OS threads, GC pause averages. Machine
facts that do not change (CPU model, total RAM, OS version) stay in
Settings → System profile. Nothing here samples in the background.

## Freeing space inside the app (storage cleaner)

Diagnostics → **Storage cleaner** measures the app-owned housekeeping
directories on demand (render cache, temporary files, rotated log
generations, crash reports) and cleans them on an explicit two-step
confirmation — first press arms the button and says exactly what will
be removed, second press runs the clean, and the button auto-disarms
after eight seconds so an armed button never surprises anyone. The
clean empties the CONTENTS of those directories and keeps the
directories themselves. Your projects and exported music videos are
structurally not cleanable — they are never part of the target set, by
construction in the Go core (`internal/maintenance`). A per-entry
failure (a file locked by another process, a permission denial) is
reported with its exact path instead of being silently swallowed, and
the post-clean scan shows the honest remaining sizes.

## Using your own graphics in your music videos

Library → **Your assets** imports your own PNG/JPEG/GIF/WebP files
(≤12 MiB, ≤8192px per axis) through the native dialog; the app stores
a validated, content-addressed copy under `<data root>/user-assets`
and works only with asset IDs afterwards. **Use as background** sets
the visualizer's background image (it renders dimmed behind the
reactive layers in the live preview AND the exported MP4 — the CPU
renderer composites the identical image in both). Re-importing the
same file never duplicates it; Delete removes the stored copy and
clears the background reference if it was in use. Import failures say
the exact reason (wrong format, too large, undecodable). Code-defined
asset types (for example custom shader packs) are not part of this
surface yet — the store accepts graphic files only.

## "Backend API unreachable: renderKV is not defined"

This was a frontend import bug (fixed in run 46168717789): the Song DNA
pane called `renderKV` without importing it, so the first ready-DNA
refresh threw, the error banner showed the misleading message and the
polling loop froze (importing audio appeared to do nothing). If a
similar "Backend API unreachable: <ReferenceError>" message appears, it
is a JavaScript failure surfaced through the banner — the banner names
the real error; check the named symbol's import line.

## App does not open (Windows GUI-subsystem builds)

- **The product executable is `app-wails.exe`** (run 46121470729 truth
  fix; the Wails web shell is the desktop product since the
  run-46033044814 retirement). The package also contains
  `sheytan-music-visualizer.exe` — the CLI authority — which opens NO
  window by design (it is the console scripting/self-check tool).
  Double-click `app-wails.exe`.
- **First-byte evidence**: the shell opens the runtime log before any
  other startup work. The FIRST record is the startup banner (version,
  commit, Go, OS/arch, PID, data mode, log path); every startup phase
  (design tokens, data layout, studio service, renderer selection,
  window creation) logs success or its exact failure reason; the
  process exit code is recorded at exit. A launch that never shows a
  window still leaves the origin in `app.log`.
- **Crash reports**: a recovered panic writes
  `crashes/crash-<utc>.txt` (ASCII, with the recovered value and the
  goroutine stack) plus an ERROR record in `app.log`.
- **stderr teeing**: on a GUI-subsystem build there is no console; the
  shell tees every stderr write into `app.log`, so diagnostics that a
  console build would print are persisted.
- **Honest boundary**: a panic on a NON-main goroutine terminates the
  process through the Go runtime, whose OS-level stderr handle cannot
  be redirected from inside a GUI-subsystem process. Main-goroutine
  panics (the whole window lifecycle) are covered by the crash-report
  boundary above; goroutine crashes are covered wherever the runtime
  prints through the teed writer.
- **Icon on the executable**: `app-wails.exe` carries the SHEYTAN brand
  icon + BETA VERSIONINFO as an embedded Windows resource (windres +
  `.syso` at build time, `assets/windows/app.rc`). If Explorer shows a
  generic icon, the Windows icon cache is stale — the file itself
  carries the resource.

## Runtime log

- **Location**: resolved by `internal/apppaths` at startup —
  `<data-root>/logs/app.log` where the data root is the portable
  `data/` directory (when `portable.mode` sits beside the executable) or
  the per-user app-data tree (Windows `%LOCALAPPDATA%\SHEYTAN Music
  Visualizer`, Linux `$XDG_DATA_HOME/SHEYTAN Music Visualizer`).
- **Rotation**: `app.log` rotates at 5 MiB with one retained generation
  (`app.log.1`). The active failure log is never truncated at startup;
  the startup record is appended.
- **Fallback**: an unwritable log file never aborts the launch — a
  stderr-backed logger takes over and the exact error is surfaced in the
  Help / Diagnostics dialog.
- **Content**: structured one-line records (UTC timestamp, severity,
  component, event, safe contextual values). The startup path emits, in
  order: `application starting` (version, commit, builder, build date,
  data mode, data root, log dir), `runtime log opened`, resource-policy
  resolution, renderer preference application, `window shown` (renderer
  summary + fullscreen intent), `startup stages complete` (measured
  stage timings anchored at true process start) and the one-per-launch
  `runtime snapshot` (GOMAXPROCS, NumCPU, heap, GC cycles). Shutdown
  logs `shutdown` with the observed fullscreen state. Subsystem
  failures log full error chains. Repetitive states are bounded/rate-
  limited; there is exactly one record per startup — never per frame,
  never per audio sample.
- **Privacy**: no audio content, no credentials, no full sensitive paths,
  no environment dumps.

## In-app diagnostics

Help / Diagnostics (inside the single main window) shows the resolved
data mode, data root and exact log path, with **Open Logs Folder**,
**Copy Log Path** and a copy-diagnostics action that never copies secrets
or personal media metadata. The System Integration dialog reports the
machine profile with provenance states only — fabricated real-time
utilization percentages are never shown ("not reported" is the honest
value when no stable source exists).

## GPU / renderer

**The app reports "software" or "noop" renderer.** The GPU path needs a
real adapter on a supported backend (Vulkan / DX12 / Metal / GL). On
headless machines and VMs the app falls back honestly to the CPU renderer
and records the reason. This is a capability statement, not an error.

**The status says DETECTED but not VERIFIED.** The state machine is
DETECTED → AVAILABLE → SELECTED → EXECUTED → VERIFIED. A state short of
VERIFIED means the GPU path did not complete a verified frame this session;
the exact reason is in the log (see "Logs" below). The app keeps working on
the CPU path.

**Palettes or colors look wrong.** The palette→shader contract is pinned by
`TestPaletteReachesGPUShader` and the layout tests listed in
[GPU-RENDERING.md](GPU-RENDERING.md). Run
`go test -tags goffi_static -v -run '^TestPaletteReachesGPUShader$' ./internal/render/`
on your machine; if it fails there, include the printed diagnostics
(adapter, backend, device class, staged uniform lanes) in your report.

## Command window / child processes

**A console window appears when launching the desktop app (Windows).** The
shipped EXE is linked `-H=windowsgui` (PE subsystem 2). If you built it
yourself, you dropped the linker flag — see [ci.md](ci.md). FFmpeg and
ffprobe child processes are always started hidden (`internal/procattr`);
if you ever see a console flash from them, report it with the log.

## FFmpeg / export

**Export says FFmpeg is missing.** MP4 export requires a working
`ffmpeg` AND `ffprobe` pair. Discovery order (documented, deterministic):
configured path (`SHEYTAN_FFMPEG`), the app-managed pair under
`<DataRoot>/media-tools/current/bin` (installed by the in-app Media
Tools & Codecs manager), app-local `tools/ffmpeg/bin`, then `PATH`. The
published packages ship no FFmpeg binaries — use the in-app manager for
the one-time pinned GPL download, or provide the pair yourself. A partial
or broken pair fails with a clear message. Without FFmpeg,
import/playback of the built-in formats (WAV/MP3/FLAC/Ogg) works;
AAC/M4A/MP4 import and MP4 export stay explicitly unavailable — the app
never advertises them falsely.

**Export fails with encoder errors.** The app validates the encoder with a
real ffprobe pass; check your FFmpeg build includes libx264 and the AAC
encoder. Windows hosted-CI runners carry no FFmpeg, so Windows export
problems must be reproduced locally.

## Portable vs installed data locations

- **Portable mode** (a `portable.mode` marker beside the executable):
  data lives in `data/` beside the executable — used only when that
  location is writable. If it is not writable (e.g. `C:\Program Files`),
  the app reports the fallback and uses the per-user platform location
  instead; it never writes into protected install folders.
- **Installed mode**: per-user data root — Windows `%LOCALAPPDATA%`,
  Linux XDG (`~/.local/share` etc.). Config, logs, cache, projects,
  exports, temp and crash/support folders are laid out as documented in
  the package's `data/DATA-FOLDERS.txt`.

## Logs and support bundles

**Where are the logs?** The Help / Diagnostics dialog shows the resolved
data mode and log path and can open the log folder directly. Logs are UTC
text with rotation; startup phases, version/commit/OS, renderer selection
and fallback, audio/decoder events, playback, export, fullscreen, recoverable
and fatal errors and graceful shutdown are recorded. Logs never contain
secrets or personal media paths beyond the necessary diagnostic context.

**Reporting a problem:** include (1) the app `--version` line, (2) the log
file, (3) your OS and GPU/audio hardware description, and (4) whether the
issue reproduces with a fresh portable data folder. Do not send media files.

## CI failures

See [CI-DIAGNOSTICS.md](CI-DIAGNOSTICS.md) for the ordered red-run
checklist, gate-status semantics (PASS / FAIL / BLOCKED / SKIPPED) and the
root-cause grouping. A `TEST-ONLY` package label means the package itself
passed all package-level checks while another gate failed. Since run
43541087097 the overall verdict is the dedicated `final-verdict` job:
`collect-logs` green means the consolidated report WAS collected;
`final-verdict` red means a required gate failed.

## Startup metrics and benchmarks

`internal/perf` anchors a recorder at true OS process start (procfs on
Linux, `GetProcessTimes` on Windows; the Linux anchor carries a documented
up-to-±1 s bound from second-granularity `btime`) and marks:
`runtime-entry`, `logger-and-data-paths`, `app-shell-created`,
`studio-service-and-audio-init`, `ui-shell-built`, `first-window-usable`
(first event-loop iteration — the honest "window visible/usable" stage,
distinct from "all optional checks done") and `startup-recorded`. The
complete stage list is one structured record (`startup stages complete`,
field `first-window-usable=<N>ms`). Reproduce on a display-capable host
with:

    scripts/bench/startup-bench.sh <samples> [bin path]

Cold runs use a fresh data root; warm runs reuse one. Numbers are
host-specific samples — compare only same-host same-commit runs.

Benchmarks and profiling:

    go test -tags goffi_static -bench . -benchmem ./internal/dsp/ ./internal/render/ ./internal/audio/
    go test -tags goffi_static -bench BenchmarkCPURender1080pBars -cpuprofile cpu.prof ./internal/render/
    go tool pprof -top cpu.prof

Measured baselines and the before/after records of every accepted
optimization live in [performance-baseline.md](performance-baseline.md).
Rules of the road: baseline first, profile second, optimize real hotspots
third; never speculative rewrites; outputs must stay bit-identical unless
the change is explicitly reviewed as a visual change.

## Reading capability states

Each acceleration path (GPU render, audio device, FFmpeg export) moves
through separate, honest states — a device being listed by the OS is
only DETECTED, never proof of acceleration:

| State | Meaning | Evidence required |
| --- | --- | --- |
| DETECTED | The OS/inventory lists it | Enumeration only |
| SUPPORTED | The API/backend class is usable by this build | Backend probe without claiming execution |
| SELECTED | The app chose it for the pipeline | Renderer/adapter decision record |
| EXECUTING | The real pipeline is running on it | Live render/export path usage |
| VERIFIED | Output validated (readback/ffprobe) | Measured artifact check |

Interpretation rules baked into the UI and the logs:

- `Microsoft Basic Render Driver`, software rasterizers and virtual
  adapters are always reported as software/virtual — never as physical
  GPU acceleration.
- An ALSA null sink (used by headless CI) proves no audio playback.
- `FFmpeg absent` is reported explicitly as NOT AVAILABLE; MP4 export
  stays NOT PROVEN until a real export has run and ffprobe-validated on
  that platform. A Linux runner proof never proves Windows export.
- Self-check renderer evidence distinguishes the selected backend, the
  device class and the exact fallback reason on one line
  (`backend=… gpu=… api=… adapter=… devtype=… class=…`).
