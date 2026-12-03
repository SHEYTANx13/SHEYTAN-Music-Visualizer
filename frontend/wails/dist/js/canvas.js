/*
 * canvas.js — the MUSIC VIDEO CANVAS of the Studio pane (run
 * 46255704023 task: "add canvas for music videos").
 *
 * Boundary contract (service.go): the web shell renders EVIDENCE, it
 * does not render frames. The canvas therefore visualizes the REAL
 * measured evidence of the current track — never a synthetic preview:
 *   - the three measured spectral bands (bass / mid / treble energies
 *     from the real DSP analysis, /api/songdna "measured");
 *   - the chapter timeline of the real world plan (/api/worlds), with
 *     the same per-chapter energy the plan carries;
 *   - the beat grid derived from the measured tempo and its confidence;
 *   - the REAL transport playhead position (/api/transport).
 * Every state is honest: without a track or a plan the canvas says so,
 * on the canvas itself. It redraws ONLY when data changes (the bounded
 * 2 s tick and surface loads) — no animation loop, no per-frame cost,
 * reduced-motion respected by construction.
 */

import { $, setText } from "./dom.js";
import { state } from "./state.js";

const ENERGY_COLORS = {
    calm: "#4CAF6E",
    mid: "#D9A441",
    high: "#D51D2A",
};

function cssVar(name, fallback) {
    const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
    return v || fallback;
}

function fmtTime(sec) {
    const s = Math.max(0, Math.round(Number(sec) || 0));
    const m = Math.floor(s / 60);
    return `${m}:${String(s % 60).padStart(2, "0")}`;
}

/* draw renders the CURRENT evidence state into EVERY evidence canvas
 * present (run-46792408706 unified workflow: the Studio pane canvas
 * AND the Home workspace canvas mirror the SAME measured evidence —
 * never a second rendering path, never a per-frame loop; both redraw
 * only on the bounded data-change cadence). */
export function drawMusicVideoCanvas() {
    drawEvidenceCanvas("mv-canvas", "mv-canvas-state");
    drawEvidenceCanvas("home-canvas", "home-canvas-state");
}

/* drawEvidenceCanvas renders one canvas frame from the CURRENT
 * evidence state. Returns false when the canvas is absent (pane
 * hidden or not mounted). */
function drawEvidenceCanvas(canvasId, chipId) {
    const canvas = $(canvasId);
    if (!canvas) return false;
    const ctx = canvas.getContext("2d");
    if (!ctx) return false;

    const chip = $(chipId);
    const measuredReady = !!(state.dna && state.dna.state === "ready");
    const planReady = !!(state.worlds && state.worlds.state === "ready");
    if (chip) {
        if (measuredReady && planReady) setText(chip, "full evidence loaded");
        else if (measuredReady || planReady) setText(chip, "partial evidence — the rest lands with its analysis");
        else setText(chip, "waiting for evidence");
    }

    // HiDPI: size the backing store from the real layout box and the
    // device pixel ratio, capped to keep huge displays honest and cheap.
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const rect = canvas.getBoundingClientRect();
    const w = Math.max(1, Math.round(rect.width * dpr));
    const h = Math.max(1, Math.round(rect.height * dpr));
    if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const W = rect.width;
    const H = rect.height;

    const surface = cssVar("--c-surface-deepCharcoal", "#111111");
    const line = cssVar("--c-line-divider", "#342020");
    const text2 = cssVar("--c-text-secondary", "#A9A0A0");
    const text1 = cssVar("--c-text-primary", "#F2EEEE");
    const accent = cssVar("--c-accent-infernalRed", "#D51D2A");
    const gold = cssVar("--c-secondary-antiqueGold", "#B98A3E");

    ctx.clearRect(0, 0, W, H);
    ctx.fillStyle = surface;
    ctx.fillRect(0, 0, W, H);

    const measured = state.dna && state.dna.state === "ready"
        ? state.dna.measured : null;
    const plan = state.worlds && state.worlds.state === "ready"
        ? (state.worlds.plan || {}) : null;

    if (!measured && !plan) {
        ctx.fillStyle = text2;
        ctx.font = "13px system-ui, sans-serif";
        ctx.textAlign = "center";
        ctx.fillText("the music video canvas draws your measured analysis", W / 2, H / 2 - 8);
        ctx.fillText("import music in Studio — the bands, chapters and beat grid land here as real evidence", W / 2, H / 2 + 12);
        return;
    }

    // --- top: the three measured spectral bands -----------------------
    const bandX = 14;
    const bandW = (W - 28) / 3 - 10;
    const bandY = 14;
    const bandH = Math.max(28, H * 0.3);
    const bands = measured
        ? [
            ["BASS", Number(measured.bassEnergy)],
            ["MID", Number(measured.midEnergy)],
            ["TREBLE", Number(measured.trebleEnergy)],
        ]
        : null;
    ctx.textAlign = "left";
    if (bands) {
        const maxE = Math.max(...bands.map((b) => b[1]), 1e-6);
        for (let i = 0; i < 3; i++) {
            const x = bandX + i * (bandW + 14);
            const v = Math.max(0, Math.min(1, bands[i][1] / maxE));
            ctx.strokeStyle = line;
            ctx.lineWidth = 1;
            ctx.strokeRect(x, bandY, bandW, bandH);
            const fillH = bandH * v;
            const grad = ctx.createLinearGradient(0, bandY + bandH - fillH, 0, bandY + bandH);
            grad.addColorStop(0, accent);
            grad.addColorStop(1, cssVar("--c-accent-darkBlood", "#9F0B18"));
            ctx.fillStyle = grad;
            ctx.fillRect(x + 1, bandY + bandH - fillH - 1, bandW - 2, fillH);
            ctx.fillStyle = text2;
            ctx.font = "10px system-ui, sans-serif";
            ctx.fillText(bands[i][0], x + 4, bandY + bandH - 4);
            ctx.fillStyle = text1;
            ctx.fillText(Number(bands[i][1]).toFixed(2), x + 4, bandY + 12);
        }
    } else {
        ctx.fillStyle = text2;
        ctx.font = "12px system-ui, sans-serif";
        ctx.fillText("spectral bands pending the measured analysis…", bandX, bandY + 14);
    }

    // --- middle: the chapter timeline of the real world plan ----------
    const tlY = bandY + bandH + 22;
    const tlH = Math.max(26, H * 0.2);
    const tlW = W - 28;
    ctx.strokeStyle = line;
    ctx.strokeRect(bandX, tlY, tlW, tlH);
    const dur = Math.max(Number(state.transport?.total) || (plan ? Number(plan.duration) || 0 : 0), 1);
    if (plan && Array.isArray(plan.chapters) && plan.chapters.length) {
        for (const c of plan.chapters) {
            const start = Math.max(0, Number(c.start) || 0);
            const end = Math.min(dur, Math.max(start, Number(c.end) || start));
            const x = bandX + (start / dur) * tlW;
            const cw = Math.max(1, ((end - start) / dur) * tlW);
            ctx.fillStyle = ENERGY_COLORS[String(c.energy)] || ENERGY_COLORS.mid;
            ctx.globalAlpha = 0.32;
            ctx.fillRect(x + 1, tlY + 1, cw - 2, tlH - 2);
            ctx.globalAlpha = 1;
            if (cw > 52) {
                ctx.fillStyle = text1;
                ctx.font = "10px system-ui, sans-serif";
                const label = String(c.name || "scene");
                ctx.fillText(label.length > 12 ? label.slice(0, 11) + "…" : label, x + 5, tlY + tlH / 2 + 3);
            }
        }
        ctx.fillStyle = text2;
        ctx.font = "10px system-ui, sans-serif";
        ctx.fillText(`${plan.chapters.length} chapters (world plan)`, bandX + 4, tlY - 4);
    } else {
        ctx.fillStyle = text2;
        ctx.font = "12px system-ui, sans-serif";
        ctx.fillText(measured ? "world plan pending — the chapter timeline lands with it" : "chapter timeline pending the world plan", bandX + 4, tlY + tlH / 2);
    }

    // beat grid from the MEASURED tempo, bounded for long tracks
    const bpm = measured ? Number(measured.bpm) : 0;
    if (bpm > 0 && measured.tempoReliable) {
        const beat = 60 / bpm;
        const totalBeats = Math.floor(dur / beat);
        const step = Math.max(1, Math.ceil(totalBeats / 240));
        ctx.strokeStyle = gold;
        ctx.globalAlpha = 0.5;
        ctx.beginPath();
        for (let b = 0; b < totalBeats; b += step) {
            const x = bandX + ((b * beat) / dur) * tlW;
            ctx.moveTo(x, tlY + tlH - 6);
            ctx.lineTo(x, tlY + tlH);
        }
        ctx.stroke();
        ctx.globalAlpha = 1;
    }

    // --- the REAL transport playhead ----------------------------------
    const pos = Math.max(0, Math.min(dur, Number(state.transport?.position) || 0));
    const px = bandX + (pos / dur) * tlW;
    ctx.strokeStyle = accent;
    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(px, tlY - 3);
    ctx.lineTo(px, tlY + tlH + 3);
    ctx.stroke();
    ctx.fillStyle = text1;
    ctx.font = "10px system-ui, sans-serif";
    ctx.fillText(fmtTime(pos), Math.min(W - 34, px + 4), tlY + tlH + 12);

    // --- bottom row: the measured tempo + loudness evidence ------------
    const footY = H - 10;
    ctx.font = "11px system-ui, sans-serif";
    ctx.fillStyle = text2;
    const bits = [];
    if (measured) {
        bits.push(`tempo ${bpm > 0 ? `${bpm.toFixed(1)} BPM` : "not measured"}${measured.tempoReliable ? "" : " (low confidence)"}`);
        bits.push(`onsets ${Number(measured.onsetCount) || 0}`);
        bits.push(`RMS mean ${Number(measured.meanRMS).toFixed(3)} / peak ${Number(measured.peakRMS).toFixed(3)}`);
    }
    bits.push(`total ${fmtTime(dur)}`);
    ctx.fillText(bits.join("   ·   "), bandX, footY);
    ctx.textAlign = "right";
    ctx.fillStyle = text2;
    ctx.fillText("evidence canvas — the frames themselves render in the Go core", W - 14, footY);
    ctx.textAlign = "left";
    return true;
}
