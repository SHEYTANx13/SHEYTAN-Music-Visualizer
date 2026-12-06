/*
 * loaders.js — the per-surface data loaders of the SHEYTAN web shell.
 *
 * Each loader fetches ONE surface and renders it verbatim from the
 * backend: no state is upgraded, no value invented, unavailable
 * things say exactly why.
 */

import { fetchJSON } from "./api.js";
import { $, setText, renderKV, formatDuration } from "./dom.js";
import { state } from "./state.js";
import { applyIntensityDefaults, tokenDocOrNull } from "./tokens.js";
import { loadWorlds } from "./worlds.js";

export async function loadBuildInfo() {
    state.build = await fetchJSON("/api/build-info");
    // Run 46168717789 product decision: the commit identifier is no
    // longer part of the product surface - the version label is the
    // single user-facing build identity.
    setText($("build-version"), state.build.version);
    renderKV($("home-build"), [
        ["Version", state.build.version],
        ["Built", `${state.build.date} by ${state.build.builtBy}`],
        ["Go", state.build.goVersion],
    ]);
}

export async function loadTransport() {
    state.transport = await fetchJSON("/api/transport");
    const t = state.transport;
    const playing = t.state === "playing" || t.state === "priming";
    setText($("transport-state"), `state: ${t.state}`);
    setText($("transport-position"), `position: ${formatDuration(Number(t.position))}`);
    setText($("transport-total"), `total: ${formatDuration(Number(t.total))}`);
    setText($("transport-device"), `device: ${t.deviceReal ? "real output proven" : "no real device session"}`);
    renderKV($("home-transport"), [
        ["State", t.state],
        ["Position", formatDuration(Number(t.position))],
        ["Total", formatDuration(Number(t.total))],
        ["Latency", `${(Number(t.latency) / 1e9).toFixed(2)} s`],
        ["Device", t.deviceReal ? "real" : "not proven"],
        ["Session", String(t.session)],
        ["Volume", String(t.volume)],
    ]);
    // Volume slider follows the backend only while the user is not
    // dragging it (no fighting between timer and input).
    const slider = $("volume");
    if (slider && !slider.matches(":active")) {
        slider.value = String(t.volume);
        setText($("volume-out"), Number(t.volume).toFixed(2));
    }
    const playBtn = $("cmd-play-pause");
    if (playBtn) playBtn.textContent = playing ? "Pause" : "Play";
}

export async function loadRenderer() {
    const r = await fetchJSON("/api/renderer");
    renderKV($("home-renderer"), [
        ["Backend", r.backend],
        ["GPU state", r.gpuState],
        ["Backend API", r.backendApi || "(none)"],
        ["Adapter", r.adapter || "(none)"],
        ["Device type", r.deviceType || "(unknown)"],
        ["Device class", r.deviceClass || "(unknown)"],
    ]);
    setText($("home-renderer-note"), r.detail || "");
    setText($("renderer-pref-note"),
        "Renderer preference is controlled by the SHEYTAN_GPU_PREFERENCE " +
        "environment and the settings file; this shell reports evidence " +
        "only and never upgrades a GPU state.");
}

export async function loadLibrary() {
    state.library = await fetchJSON("/api/library");
    const lib = state.library;
    const formats = Array.isArray(lib.formats) ? lib.formats : [];
    renderKV($("library-summary"), [
        ["Track loaded", lib.trackLoaded ? "yes" : "no"],
        ["Track", lib.trackName || "(none)"],
        ["Duration", lib.trackLoaded ? `${Number(lib.trackDurationSeconds).toFixed(1)} s` : "(none)"],
        ["Project", lib.projectPath || "(no project open)"],
        ["Formats", formats.map((f) => f.container).join(", ") || "(none registered)"],
        ["Importing", lib.importing ? "in progress" : "idle"],
    ]);
    setText($("studio-track-note"), lib.trackLoaded
        ? `Current track: ${lib.trackName}`
        : "No track loaded. Press Import Music to pick a file through the native dialog; the Song DNA is derived from the measured analysis.");
}

export async function loadSettings() {
    state.settings = await fetchJSON("/api/settings");
    renderIntensityOptions();
    const motion = $("opt-reduced-motion");
    const glow = $("opt-reduced-glow");
    if (motion) motion.checked = !!state.settings.reducedMotion;
    if (glow) glow.checked = !!state.settings.reducedGlow;
    applyIntensityDefaults();
}

/* renderIntensityOptions builds the canonical radio row from the token
 * document; the change binding is injected by commands.js (wireModule). */
let intensityChangeHandler = null;
let presetApplyHandler = null;

export function setIntensityChangeHandler(fn) {
    intensityChangeHandler = fn;
}

export function setPresetApplyHandler(fn) {
    presetApplyHandler = fn;
}

function renderIntensityOptions() {
    const wrap = $("intensity-options");
    const doc = tokenDocOrNull();
    if (!wrap || !doc || !doc.intensityPresets) return;
    const clear = (node) => {
        while (node && node.firstChild) node.removeChild(node.firstChild);
    };
    clear(wrap);
    for (const name of Object.keys(doc.intensityPresets)) {
        const label = document.createElement("label");
        label.className = "check-row";
        const input = document.createElement("input");
        input.type = "radio";
        input.name = "intensity";
        input.value = name;
        input.checked = state.settings && state.settings.intensity === name;
        input.addEventListener("change", () => {
            if (intensityChangeHandler) intensityChangeHandler(name);
        });
        label.appendChild(input);
        label.appendChild(document.createTextNode(name));
        wrap.appendChild(label);
    }
}

export async function loadPresets() {
    const data = await fetchJSON("/api/presets");
    state.presets = data.presets || [];
    setText($("templates-note"),
        "Applying a preset reconfigures the shared visualizer catalog the renderers consume. The live frame preview and user-authored 3D template packs stay native-shell surfaces; this pane edits nothing silently.");
    renderPresetBoard();
}

/* Run 47535895936 Template-tab repair: the pane is a compact card grid
 * plus a secondary details panel. Selection is presentation-only (it
 * never configures anything); Apply is the only mutating action and
 * goes through the same visualizer.preset.apply command as before, so
 * unrelated settings are never touched by merely browsing templates. */
let selectedPresetName = null;
let appliedPresetName = null;
let presetApplyWired = false;

/* Mode display names mirror the product catalog's own names for the
 * stable mode ids (internal/visualizer config.go); an unknown id falls
 * back to the raw id — never invented data. */
const presetModeLabels = {
    bars: "Spectrum Bars",
    radial: "Radial Spectrum",
    waveform: "Waveform / Oscilloscope",
    particles: "Particle Field",
    spectrogram: "Spectrogram Waterfall",
    tunnel: "Geometric Pulse Tunnel",
    ribbons: "Stereo Wave Ribbons",
    bloom: "Frequency Bloom",
};

const presetParamLabels = {
    sensitivity: "Sensitivity",
    smoothing: "Smoothing",
    glow: "Glow",
    palette: "Palette",
    particleDensity: "Particle density",
    spectrumTilt: "Spectrum tilt",
    pulseResponse: "Pulse response",
    motionStyle: "Motion style",
    variationSeed: "Variation seed",
    backgroundLayer: "Background layer",
    backgroundIntensity: "Background intensity",
    backgroundImageId: "Background image",
    showTitle: "Show title",
    titleText: "Title text",
    subtitleText: "Subtitle text",
    showWatermark: "Show watermark",
    bassImpact: "Bass impact",
    transientIntensity: "Transient intensity",
    vocalSensitivity: "Vocal sensitivity",
    stereoWidth: "Stereo width",
};

function presetModeLabel(config) {
    const mode = config && config.mode ? String(config.mode) : "";
    if (!mode) return "";
    return presetModeLabels[mode] || mode;
}

/* renderPresetBoard rebuilds the card grid and the details panel. Cards
 * are real buttons (native keyboard + focus visibility); selection is
 * exposed as aria-pressed; the full configuration lives ONLY in the
 * compact details panel, so a card can never grow into a full-page
 * section. A still-existing selection survives refreshes. */
function renderPresetBoard() {
    const list = $("preset-list");
    if (!list) return;
    const catalogEmpty = $("preset-catalog-empty");
    const detailsEmpty = $("preset-details-empty");
    const body = $("preset-details-body");
    list.textContent = "";
    if (catalogEmpty) catalogEmpty.hidden = state.presets.length > 0;
    if (state.presets.length === 0) {
        selectedPresetName = null;
        if (body) body.hidden = true;
        if (detailsEmpty) {
            detailsEmpty.hidden = false;
            setText(detailsEmpty, "No templates are available.");
        }
        return;
    }
    if (!state.presets.some((p) => String(p.name) === selectedPresetName)) {
        selectedPresetName = String(state.presets[0].name);
    }
    for (const p of state.presets) {
        const name = String(p.name);
        const li = document.createElement("li");
        li.className = "preset-item";
        const card = document.createElement("button");
        card.type = "button";
        card.className = "preset-card";
        card.dataset.preset = name;
        card.setAttribute("aria-pressed", name === selectedPresetName ? "true" : "false");
        const nameEl = document.createElement("span");
        nameEl.className = "preset-name";
        nameEl.textContent = name;
        const modeEl = document.createElement("span");
        modeEl.className = "preset-mode";
        modeEl.textContent = presetModeLabel(p.config);
        card.appendChild(nameEl);
        card.appendChild(modeEl);
        if (name === appliedPresetName) {
            const applied = document.createElement("span");
            applied.className = "preset-applied";
            applied.textContent = "applied";
            card.appendChild(applied);
        }
        card.addEventListener("click", () => {
            if (selectedPresetName === name) return;
            selectedPresetName = name;
            for (const el of list.querySelectorAll(".preset-card")) {
                el.setAttribute("aria-pressed", el.dataset.preset === name ? "true" : "false");
            }
            renderPresetDetails();
        });
        li.appendChild(card);
        list.appendChild(li);
    }
    wirePresetApplyOnce();
    renderPresetDetails();
}

/* renderPresetDetails fills the secondary panel with the FULL real
 * configuration of the selected template: every scalar field verbatim
 * from the backend catalog; objects and arrays are summarized as
 * "(composed)"; nothing is invented or hidden. */
function renderPresetDetails() {
    const body = $("preset-details-body");
    const detailsEmpty = $("preset-details-empty");
    const status = $("preset-details-status");
    const p = (state.presets || []).find((x) => String(x.name) === selectedPresetName);
    if (!p) {
        if (body) body.hidden = true;
        if (detailsEmpty) detailsEmpty.hidden = false;
        return;
    }
    if (detailsEmpty) detailsEmpty.hidden = true;
    if (!body) return;
    body.hidden = false;
    setText($("preset-details-name"), String(p.name));
    setText($("preset-details-mode"), presetModeLabel(p.config));
    const dl = $("preset-details-params");
    if (dl) {
        dl.textContent = "";
        const config = p.config && typeof p.config === "object" ? p.config : {};
        for (const [k, v] of Object.entries(config)) {
            if (k === "name") continue;
            if (v === null || v === undefined) continue;
            // An empty string is a field the template leaves unset; a
            // bounded panel stays scannable, so unset text fields are
            // omitted (0 and false are REAL values and stay).
            if (typeof v === "string" && v.trim() === "") continue;
            const dt = document.createElement("dt");
            dt.textContent = presetParamLabels[k] || k;
            const dd = document.createElement("dd");
            dd.textContent = typeof v === "object" ? "(composed)" : String(v);
            dl.appendChild(dt);
            dl.appendChild(dd);
        }
    }
    if (status) {
        setText(status, String(p.name) === appliedPresetName
            ? "Currently applied."
            : "Selection only — nothing changes until you apply.");
    }
    const apply = $("cmd-preset-apply");
    if (apply) apply.disabled = String(p.name) === appliedPresetName;
}

/* wirePresetApplyOnce binds the single details-panel Apply button. The
 * handler is injected by commands.js (wireApplyPresetButtons); it now
 * resolves with the command's honest success boolean, so the applied
 * marker is only set when the backend actually applied the preset. */
function wirePresetApplyOnce() {
    const apply = $("cmd-preset-apply");
    if (!apply || presetApplyWired) return;
    presetApplyWired = true;
    apply.addEventListener("click", () => {
        const p = (state.presets || []).find((x) => String(x.name) === selectedPresetName);
        if (!p || !presetApplyHandler) return;
        const res = presetApplyHandler(String(p.name));
        if (res && typeof res.then === "function") {
            res.then((ok) => {
                if (ok === false) return; // failed: runCommand owns the error surface
                appliedPresetName = String(p.name);
                renderPresetBoard();
            });
        }
    });
}

export async function loadCommands() {
    state.commands = await fetchJSON("/api/commands");
    // Buttons for supported commands get enabled; unsupported surfaces
    // keep their honest static notes. Unknown IDs never get buttons.
    const supported = new Set((state.commands.supported || []).map((c) => c.id));
    for (const btn of document.querySelectorAll("[data-command]")) {
        btn.disabled = !supported.has(btn.dataset.command);
        if (!supported.has(btn.dataset.command)) {
            btn.title = "Command not wired to this web shell";
        }
    }
}

export async function loadDiagnostics() {
    const d = await fetchJSON("/api/diagnostics");
    const list = $("selfchecks");
    if (list) {
        const clear = (node) => {
            while (node && node.firstChild) node.removeChild(node.firstChild);
        };
        clear(list);
        for (const c of d.selfChecks || []) {
            const li = document.createElement("li");
            li.className = c.passed ? "check-pass" : "check-fail";
            li.textContent = `${c.passed ? "PASS" : "FAIL"} ${c.name}${c.detail ? ` — ${c.detail}` : ""}`;
            list.appendChild(li);
        }
    }
    const view = $("diagnostics-json");
    if (view) view.textContent = JSON.stringify(d, null, 2);
    renderKV($("home-data"), [
        ["Mode", d.dataMode],
        ["Root", d.dataRoot],
        ["Log", d.logPath || "(unresolved)"],
        ["Checked at", new Date(d.checkedAt).toLocaleString()],
    ]);
}
