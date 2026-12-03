/*
 * commands.js — the command dispatcher and static wiring of the
 * SHEYTAN web shell.
 *
 * Honest failure: the exact backend message is surfaced, never a
 * silent no-op or a fabricated success. Settings-affecting commands
 * refresh the visible state after a successful run.
 */

import { dismissAPIError, postCommand, showAPIError, setStatus } from "./api.js";
import { $, setText } from "./dom.js";
import { state } from "./state.js";
import { loadLibrary, loadSettings, loadTransport, setIntensityChangeHandler, setPresetApplyHandler } from "./loaders.js";
import { loadMeshPlan } from "./meshpane.js";

/* RUN 46550921922 task 6 (restore music attach/import — honest
 * feedback): after an import command finishes, the LIBRARY surface is
 * refreshed IMMEDIATELY and the status strip reports the OBSERVED
 * truth (track name / decoding in progress / nothing loaded). The
 * previous contract set a static "native dialog handled" message and
 * never refreshed the Library pane (it is not part of the 2 s tick),
 * so a SUCCESSFUL import left the Studio pane saying "No track
 * loaded" — the user had no way to see the import had worked.
 * libraryNeedsPolling keeps the Library pane refreshing only while an
 * import can still be in flight (bounded: 6 s beyond the last
 * in-progress observation), never a permanent poll. */
let importPollUntil = 0;

export function libraryNeedsPolling() {
    if (state.library && state.library.importing) {
        importPollUntil = Date.now() + 6000;
        return true;
    }
    return Date.now() < importPollUntil;
}

async function reportImportOutcome() {
    try {
        await loadLibrary();
    } catch {
        /* loadLibrary surfaces its own error state. */
    }
    const lib = state.library;
    if (lib && lib.importing) {
        setStatus("import started: decoding and analyzing the selected file (live state in the Library tab)");
    } else if (lib && lib.trackLoaded && lib.trackName) {
        setStatus(`import ok — current track: ${lib.trackName}`);
    } else {
        setStatus("import finished with no track loaded (the selection was cancelled, or the file was refused — see the Diagnostics log)");
    }
}

export async function runCommand(id, args) {
    try {
        await postCommand(id, args);
        setStatus(`command ok: ${id}`);
        // Settings-affecting commands refresh the visible state.
        if (id.startsWith("theme.")) await loadSettings();
        if (id === "transport.set-volume") await loadTransport();
        if (id === "visualizer.preset.apply") {
            setStatus(`preset applied: ${args && args.name}`);
            // The mesh plan is derived from the visualizer config; the
            // pane refreshes at the same bounded cadence as the other
            // config-driven surfaces (no polling loop).
            await loadMeshPlan();
        }
        if (id === "import.audio") {
            // RUN 46550921922 task 6: the dialog blocked this POST until
            // the user picked (or cancelled); the library snapshot is
            // the observed truth about what happened next.
            await reportImportOutcome();
        }
        if (id === "export.start") setStatus("export: destination chosen, job handed to the export lane");
        if (id === "diagnostics.export") setStatus("diagnostics: bundle written — attach it to your bug report");
        // Panes that show command-adjacent state refresh lazily via the
        // 2 s transport tick and their own loaders; nothing faked here.
    } catch (err) {
        showAPIError(err.message);
        setStatus(`command failed: ${id} — ${err.message}`);
        // A refused import refreshes the library too, so the pane never
        // claims a stale success after a typed failure.
        if (id === "import.audio") {
            try { await loadLibrary(); } catch { /* already surfaced */ }
        }
    }
}

/* Apply buttons in the templates pane are rendered by loaders.js with
 * an injected handler; this wires that handler to the dispatcher. */
export function wireApplyPresetButtons() {
    setPresetApplyHandler((name) => runCommand("visualizer.preset.apply", { name }));
}

export function wireButtons() {
    const map = {
        "cmd-play-pause": () => runCommand("transport.play-pause"),
        "cmd-stop": () => runCommand("transport.stop"),
        "cmd-seek-back": () => runCommand("transport.seek-back", { seconds: 10 }),
        "cmd-seek-forward": () => runCommand("transport.seek-forward", { seconds: 10 }),
        "cmd-import": () => runCommand("import.audio"),
        "cmd-diagnostics-export": () => runCommand("diagnostics.export"),
    };
    for (const [id, fn] of Object.entries(map)) {
        const btn = $(id);
        if (btn) btn.addEventListener("click", fn);
    }
    const volume = $("volume");
    if (volume) {
        volume.addEventListener("input", () => {
            setText($("volume-out"), Number(volume.value).toFixed(2));
        });
        volume.addEventListener("change", () => {
            runCommand("transport.set-volume", { volume: Number(volume.value) });
        });
    }
    const motion = $("opt-reduced-motion");
    if (motion) {
        motion.addEventListener("change", () =>
            runCommand("theme.reduced-motion.set", { enabled: motion.checked }));
    }
    const glow = $("opt-reduced-glow");
    if (glow) {
        glow.addEventListener("change", () =>
            runCommand("theme.reduced-glow.set", { enabled: glow.checked }));
    }
    const probe = $("network-probe");
    if (probe) probe.addEventListener("click", () => probeNetwork());
    /* Run 46691002667 task 2: the Retry button is gone. The banner
     * carries a dismiss control; the bounded recovery loop retries
     * automatically without navigating the user anywhere. */
    const dismiss = $("error-dismiss");
    if (dismiss) {
        dismiss.addEventListener("click", () => {
            /* Run-46792408706 UI-box repair: the dismissal STICKS —
             * api.js pins the dismissed message so the bounded
             * recovery loop cannot resurrect the identical error;
             * a different message or a recovered API re-arms the
             * banner. The topbar chip keeps the honest live state. */
            dismissAPIError();
        });
    }
    const dnaCreate = $("cmd-dna-create-video");
    if (dnaCreate) {
        dnaCreate.addEventListener("click", async () => {
            const mod = await import("./exportpane.js");
            return mod.createMusicVideoFromDNA(dnaCreate);
        });
    }
    const worldsCreate = $("cmd-worlds-create-video");
    if (worldsCreate) {
        worldsCreate.addEventListener("click", async () => {
            const mod = await import("./exportpane.js");
            return mod.createMusicVideoFromDNA(worldsCreate);
        });
    }
    const engineGoto = $("cmd-export-engine-goto");
    if (engineGoto) {
        engineGoto.addEventListener("click", async () => {
            const mod = await import("./tabs.js");
            mod.activateTab("downloads");
            setStatus("install the FFmpeg/FFprobe engines below — exports need them to render video");
        });
    }
}

/* The intensity radio row is rendered by loaders.js; the change handler
 * is injected here to avoid a circular import at module-eval time. */
export function wireIntensityOptions() {
    setIntensityChangeHandler((name) => runCommand("theme.intensity.set", { name }));
}

/* probeNetwork lives in system.js; wiring keeps its own lazy import so
 * this module stays free of pane-specific code paths. */
async function probeNetwork() {
    const mod = await import("./system.js");
    return mod.probeNetwork();
}
