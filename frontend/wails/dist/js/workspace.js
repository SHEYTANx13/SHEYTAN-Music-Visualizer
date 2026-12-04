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
 *   C Video setup → the PRE-GENERATION configuration (task addendum
 *                 §6, run-47039864151): aspect, resolution, fps,
 *                 video/audio quality and the creative remark through
 *                 the canonical creation.set command; the saved setup
 *                 pre-fills the canonical export form;
 *   D Design    → the real preset catalog from /api/presets applied
 *                 through the same visualizer.preset.apply command;
 *   E Preview   → the same transport commands + the evidence canvas
 *                 (canvas.js draws the same measured evidence here);
 *   F Export    → quick format controls that WRITE the canonical
 *                 Export-form selects (single source of truth) and
 *                 start the REAL export pipeline via exportpane.js;
 *   G Final     → the real finished-result metadata + the
 *                 `export.open-folder` command (Go reveals the folder;
 *                 the web layer never learns the path).
 *
 * No fake progress, no decorative buttons: every state comes from the
 * same bounded loaders/tick the other panes use.
 */

import { $, setText, renderKV, formatDuration, presetParamText } from "./dom.js";
import { fetchJSON, postCommand, setStatus, showAPIError } from "./api.js";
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

/* Run-47039864151 (task addendum §6): the pre-generation video setup
 * state. Loaded once from /api/creation, refreshed after every save;
 * the form never invents values and the derived output facts
 * (dimensions, quality mapping, audio bitrate) come from Go. */
let creationState = null;
let creationFormDirty = false;

async function refreshCreationState() {
    try {
        creationState = await fetchJSON("/api/creation");
    } catch (err) {
        creationState = null;
        showAPIError(err.message);
    }
    return creationState;
}

/* prefillExportFromCreation writes the SAVED setup into the canonical
 * export form (one source of truth preserved) and the workspace quick
 * controls. When the derived dimensions do not match a canned option,
 * the hidden "Custom (from video setup)" option carries the exact
 * values — vertical/square/custom aspects export exactly as configured
 * (addendum §6: no cropping, stretching or re-entry at export time). */
function prefillExportFromCreation(dto) {
    if (!dto || !dto.width || !dto.height) return;
    const width = String(dto.width);
    const height = String(dto.height);
    const setSelect = (id, value) => {
        const el = $(id);
        if (!el) return false;
        const match = Array.from(el.options).find((o) => o.value === value && o.id.indexOf("custom") === -1);
        if (match) {
            el.value = value;
            return true;
        }
        const custom = el.querySelector("option[id*=custom]");
        if (custom) {
            custom.value = value;
            if (id === "export-width" || id === "wf-export-width") {
                custom.dataset.height = height;
            }
            custom.hidden = false;
            el.value = value;
            return true;
        }
        return false;
    };
    const okWidth = setSelect("export-width", width);
    if (okWidth) setSelect("export-height", height);
    setSelect("wf-export-width", width);
    if (dto.config && dto.config.fps !== undefined) setSelect("export-fps", String(dto.config.fps));
    if (dto.exportQuality) setSelect("export-quality", dto.exportQuality);
}

function collectCreationConfig() {
    const aspect = $("creation-aspect");
    const resolution = $("creation-resolution");
    const fps = $("creation-fps");
    const video = $("creation-video-quality");
    const audio = $("creation-audio-quality");
    const remark = $("creation-remark");
    return {
        aspect: aspect ? String(aspect.value) : "",
        aspectCustom: aspect && aspect.value === "custom" ? String(($("creation-aspect-custom") || {}).value || "") : "",
        resolution: resolution ? String(resolution.value) : "",
        fps: fps ? Number(fps.value) : 0,
        qualityPreset: video ? String(video.value) : "",
        audioQuality: audio ? String(audio.value) : "",
        remark: remark ? String(remark.value || "") : "",
    };
}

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

    /* Run-47039864151 (task addendum §6): the creation form wiring.
     * The aspect custom field only shows for the custom choice; the
     * form marks itself dirty so the periodic render never overwrites
     * in-progress editing; Apply persists through the canonical
     * creation.set command and refreshes the export prefill. */
    const aspectSel = $("creation-aspect");
    if (aspectSel) {
        const syncCustomField = () => {
            const field = $("creation-aspect-custom-field");
            if (field) field.hidden = aspectSel.value !== "custom";
        };
        aspectSel.addEventListener("change", () => {
            creationFormDirty = true;
            syncCustomField();
        });
        syncCustomField();
    }
    for (const id of ["creation-aspect-custom", "creation-resolution", "creation-fps",
        "creation-video-quality", "creation-audio-quality", "creation-remark"]) {
        const el = $(id);
        if (el) el.addEventListener("input", () => { creationFormDirty = true; });
    }
    const applyBtn = $("cmd-creation-apply");
    if (applyBtn) {
        applyBtn.addEventListener("click", async () => {
            const cfg = collectCreationConfig();
            try {
                await postCommand("creation.set", cfg);
                const dto = await refreshCreationState();
                creationFormDirty = false;
                renderCreation();
                prefillExportFromCreation(dto);
                setStatus(dto && dto.saved
                    ? `video setup saved: ${dto.config.aspect} ${dto.width}x${dto.height} @ ${dto.config.fps} fps (${dto.exportQuality} video / ${dto.audioBitrate} audio) — export form pre-filled`
                    : "video setup saved");
            } catch (err) {
                showAPIError(err.message);
                setStatus(`video setup rejected: ${err.message}`);
            }
        });
    }
    refreshCreationState().then(() => renderCreation());
}

/* renderHomeWorkflow refreshes every workflow surface from the REAL
 * state. Called on the same bounded cadence as the other panes (the
 * 2 s tick and after loadAll) — no polling of its own. */
export function renderHomeWorkflow() {
    renderImport();
    renderAnalyze();
    renderCreation();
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

/* renderCreation reflects the SAVED setup in the chip/summary and
 * fills the form fields only while the user is not editing (the form
 * never fights an in-progress input). The derived output facts come
 * from Go (/api/creation): width/height, quality mapping, bitrate. */
function renderCreation() {
    const chip = $("wf-creation-chip");
    const summary = $("creation-summary");
    if (!creationState) {
        if (chip) chip.textContent = "unknown";
        return;
    }
    const cfg = creationState.config || {};
    if (chip) {
        chip.textContent = creationState.saved
            ? `${cfg.aspect} ${creationState.width}x${creationState.height} @ ${cfg.fps} fps`
            : "defaults (not saved yet)";
    }
    if (!creationFormDirty) {
        const setVal = (id, v) => { const el = $(id); if (el && v !== undefined && v !== null) el.value = String(v); };
        setVal("creation-aspect", cfg.aspect);
        setVal("creation-aspect-custom", cfg.aspectCustom);
        const field = $("creation-aspect-custom-field");
        if (field) field.hidden = cfg.aspect !== "custom";
        setVal("creation-resolution", cfg.resolution);
        setVal("creation-fps", cfg.fps);
        setVal("creation-video-quality", cfg.videoQuality);
        setVal("creation-audio-quality", cfg.audioQuality);
        setVal("creation-remark", cfg.remark || "");
    }
    if (summary) {
        summary.textContent = creationState.saved
            ? `saved — exports default to ${creationState.width}x${creationState.height} @ ${cfg.fps} fps, ${creationState.exportQuality} video, ${creationState.audioBitrate} audio${creationState.worldPlanApplied ? "; the remark feeds the generated world plan" : ""}`
            : "choose the video's creative and output setup before rendering; the export form pre-fills from this";
    }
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
