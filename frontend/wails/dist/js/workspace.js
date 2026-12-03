/*
 * workspace.js — the UNIFIED music-production workflow of the Home
 * pane (run-46792408706 mission §9).
 *
 * The main application page is the central workspace: import a song,
 * analyze it, design the look, preview, export and open the finished
 * file — top to bottom on ONE page. Every control here performs its
 * REAL advertised operation through the existing backend surfaces:
 *
 *   A Import    → the same `import.audio` facade command the Studio
 *                 pane uses (native dialog; paths never cross into the
 *                 web layer) + the real library snapshot;
 *   B Analyze   → the real Song DNA state from /api/songdna (analysis
 *                 starts with the import, nothing is re-triggered);
 *   C Design    → the real preset catalog from /api/presets applied
 *                 through the same visualizer.preset.apply command;
 *   D Preview   → the same transport commands + the evidence canvas
 *                 (canvas.js draws the same measured evidence here);
 *   E Export    → quick format controls that WRITE the canonical
 *                 Export-form selects (single source of truth) and
 *                 start the REAL export pipeline via exportpane.js;
 *   F Final     → the real finished-result metadata + the
 *                 `export.open-folder` command (Go reveals the folder;
 *                 the web layer never learns the path).
 *
 * No fake progress, no decorative buttons: every state comes from the
 * same bounded loaders/tick the other panes use.
 */

import { $, setText, renderKV, formatDuration, presetParamText } from "./dom.js";
import { postCommand, setStatus } from "./api.js";
import { runCommand } from "./commands.js";
import { state } from "./state.js";
import { activateTab } from "./tabs.js";
import { startExportFromWorkspace } from "./exportpane.js";

/* The ENGINE_STATES that mean "cannot render right now" — the same
 * honest set exportpane.js guides on (one policy, two surfaces). */
const ENGINE_BLOCKED_STATES = new Set([
    "not-installed", "failed", "repair-needed", "unsupported-platform",
]);

let presetCacheJSON = "";
let wired = false;

export function wireHomeWorkflow() {
    if (wired) return;
    wired = true;

    const importBtn = $("cmd-home-import");
    if (importBtn) importBtn.addEventListener("click", () => runCommand("import.audio"));

    const playPause = $("cmd-home-play-pause");
    if (playPause) playPause.addEventListener("click", () => runCommand("transport.play-pause"));
    const stop = $("cmd-home-stop");
    if (stop) stop.addEventListener("click", () => runCommand("transport.stop"));
    const back = $("cmd-home-seek-back");
    if (back) back.addEventListener("click", () => runCommand("transport.seek-back", { seconds: 10 }));
    const fwd = $("cmd-home-seek-forward");
    if (fwd) fwd.addEventListener("click", () => runCommand("transport.seek-forward", { seconds: 10 }));

    // Quick format controls WRITE the canonical Export-form selects —
    // one source of truth for export arguments (the Export pane keeps
    // trim/quality/subtitles; the workspace mirrors the essentials).
    const width = $("wf-export-width");
    const canonWidth = $("export-width");
    if (width && canonWidth) {
        width.addEventListener("change", () => {
            canonWidth.value = String(width.value);
            const h = width.selectedOptions[0]?.dataset.height;
            const canonHeight = $("export-height");
            if (h && canonHeight) canonHeight.value = h;
        });
    }
    const fps = $("wf-export-fps");
    const canonFps = $("export-fps");
    if (fps && canonFps) fps.addEventListener("change", () => { canonFps.value = String(fps.value); });
    const codec = $("wf-export-codec");
    const canonCodec = $("export-codec");
    if (codec && canonCodec) codec.addEventListener("change", () => { canonCodec.value = String(codec.value); });

    const start = $("cmd-home-export-start");
    if (start) start.addEventListener("click", () => startExportFromWorkspace(start));

    const openFolder = $("cmd-home-open-folder");
    if (openFolder) {
        openFolder.addEventListener("click", async () => {
            try {
                await postCommand("export.open-folder", {});
                setStatus("the finished video's folder opened in the OS file manager");
            } catch (err) {
                setStatus(`could not open the folder — ${err.message}`);
            }
        });
    }
}

/* renderHomeWorkflow refreshes every workflow surface from the REAL
 * state. Called on the same bounded cadence as the other panes (the
 * 2 s tick and after loadAll) — no polling of its own. */
export function renderHomeWorkflow() {
    renderImport();
    renderAnalyze();
    renderDesign();
    renderPreview();
    renderExport();
    renderFinal();
}

function renderImport() {
    const lib = state.library;
    const chip = $("wf-import-chip");
    if (chip) {
        const st = !lib ? "unknown" : lib.importing ? "importing" : lib.trackLoaded ? "track loaded" : "no track";
        chip.textContent = st;
    }
    renderKV($("home-track-kv"), lib ? [
        ["Track", lib.trackName || "(none)"],
        ["Duration", lib.trackLoaded ? `${Number(lib.trackDurationSeconds).toFixed(1)} s` : "(none)"],
        ["Import", lib.importing ? "in progress (decoding + analysis)" : "idle"],
    ] : [["State", "unavailable (the backend library surface is unreachable)"]]);
    // Engine availability + download status (mission §9A): the real
    // media-tools manager state, mirrored honestly.
    const note = $("home-engine-note");
    if (note) {
        const st = String((state.media && state.media.state) || "");
        if (ENGINE_BLOCKED_STATES.has(st)) {
            note.textContent = `The FFmpeg/FFprobe render engines are ${st === "not-installed" ? "not installed yet" : "not usable (" + st + ")"} — exports need them; install with one click in the Downloads tab.`;
            note.hidden = false;
        } else if (st === "downloading" || st === "verifying" || st === "installing") {
            note.textContent = `The FFmpeg/FFprobe engines are being installed (${st}) — live progress is in the Downloads tab.`;
            note.hidden = false;
        } else if (st === "ready") {
            note.textContent = `Render engines ready (${state.media.detail || "installed"}).`;
            note.hidden = false;
        } else {
            note.hidden = true;
        }
    }
}

function renderAnalyze() {
    const dna = state.dna;
    const chip = $("wf-dna-chip");
    if (chip) {
        const st = String((dna && dna.state) || "unknown").replace(/-/g, " ");
        chip.textContent = st;
        chip.dataset.state = String((dna && dna.state) || "unknown");
    }
    const rows = [];
    if (dna && dna.state === "ready" && dna.dna) {
        const m = dna.measured || {};
        rows.push(["Tempo", m.tempoReliable
            ? `${Number(m.bpm).toFixed(1)} BPM (confidence ${Number(m.tempoConfidence).toFixed(2)})`
            : (m.tempoNote || "tempo not reliable")]);
        rows.push(["Onsets", String(m.onsetCount ?? "unknown")]);
        rows.push(["Default mode", String(dna.dna.defaultMode)]);
        rows.push(["Motion style", String(dna.dna.motionStyle)]);
        rows.push(["Pulse response", Number(dna.dna.pulseResponse).toFixed(2)]);
    } else if (dna && dna.state === "pending") {
        rows.push(["Analysis", "running — the measured features land when the DSP pass finishes"]);
    } else if (dna) {
        rows.push(["Analysis", dna.note || String(dna.state)]);
    } else {
        rows.push(["Analysis", "unavailable (the Song DNA surface is unreachable)"]);
    }
    renderKV($("wf-analyze-kv"), rows);
}

function renderDesign() {
    const dna = state.dna;
    const chip = $("wf-design-chip");
    if (chip) {
        chip.textContent = dna && dna.state === "ready" && dna.dna
            ? `DNA defaults: ${dna.dna.defaultMode} / ${dna.dna.motionStyle}`
            : "defaults";
    }
    // The REAL preset catalog, applied through the same command the
    // Templates pane uses. Rebuilt only when the catalog changes.
    const list = $("wf-preset-list");
    if (!list) return;
    const json = JSON.stringify(state.presets || []);
    if (json === presetCacheJSON) return;
    presetCacheJSON = json;
    list.textContent = "";
    for (const p of state.presets || []) {
        const li = document.createElement("li");
        li.className = "preset-item";
        const head = document.createElement("div");
        head.className = "preset-head";
        const name = document.createElement("span");
        name.className = "preset-name";
        name.textContent = String(p.name);
        const mode = document.createElement("span");
        mode.className = "preset-mode";
        mode.textContent = p.config && p.config.mode ? String(p.config.mode) : "";
        const btn = document.createElement("button");
        btn.type = "button";
        btn.textContent = "Apply";
        btn.dataset.command = "visualizer.preset.apply";
        btn.addEventListener("click", () => runCommand("visualizer.preset.apply", { name: p.name }));
        head.appendChild(name);
        head.appendChild(mode);
        head.appendChild(btn);
        li.appendChild(head);
        const params = document.createElement("div");
        params.className = "preset-params";
        params.textContent = presetParamText(p.config);
        li.appendChild(params);
        list.appendChild(li);
    }
}

function renderPreview() {
    const t = state.transport;
    const chip = $("wf-transport-chip");
    if (chip) chip.textContent = t ? String(t.state) : "unknown";
    setText($("wf-transport-position"), t ? `position: ${formatDuration(Number(t.position))}` : "position: unknown");
    setText($("wf-transport-total"), t ? `total: ${formatDuration(Number(t.total))}` : "total: unknown");
    const playBtn = $("cmd-home-play-pause");
    if (playBtn && t) playBtn.textContent = (t.state === "playing" || t.state === "priming") ? "Pause" : "Play";
}

function renderExport() {
    const job = state.exportJob || {};
    const st = String(job.state || "idle");
    const chip = $("wf-export-chip");
    if (chip) {
        chip.textContent = st;
        chip.dataset.state = st;
    }
    // Engine guidance mirrors the SAME real state the Export pane uses.
    const note = $("wf-engine-note");
    if (note) {
        const mst = String((state.media && state.media.state) || "");
        note.hidden = !ENGINE_BLOCKED_STATES.has(mst);
        if (!note.hidden) {
            note.textContent = `The FFmpeg/FFprobe engines are ${mst === "not-installed" ? "not installed yet" : "not usable (" + mst + ")"} — install them with one click in the Downloads tab first.`;
        }
    }
    const prog = $("wf-export-progress");
    if (prog) prog.hidden = st !== "running";
    if (st === "running") {
        const pct = Number(job.percent || 0);
        setText($("wf-export-phase"), `phase: ${job.phase || "rendering"}`);
        setText($("wf-export-percent"), `${pct.toFixed(0)}%`);
        const fill = $("wf-export-bar-fill");
        if (fill) fill.style.width = `${Math.max(2, Math.min(100, pct))}%`;
        const bar = $("wf-export-bar");
        if (bar) bar.setAttribute("aria-valuenow", String(Math.round(pct)));
    }
    const errEl = $("wf-export-error");
    if (errEl) {
        errEl.hidden = st !== "failed";
        if (st === "failed") errEl.textContent = job.error || "export failed (no detail)";
    }
}

function renderFinal() {
    const job = state.exportJob || {};
    const chip = $("wf-final-chip");
    const resultEl = $("wf-final-result");
    if (job.state === "done" && job.result) {
        const r = job.result;
        if (chip) chip.textContent = "finished";
        if (resultEl) {
            resultEl.textContent = `finished: ${r.outputPath} — ${r.width}x${r.height} @ ${r.fps} fps, ` +
                `${r.frames} frames, ${r.videoCodec} video / ${r.audioCodec} audio`;
        }
    } else {
        if (chip) chip.textContent = job.state === "running" ? "rendering…" : "none yet";
        if (resultEl) resultEl.textContent = "";
    }
}
