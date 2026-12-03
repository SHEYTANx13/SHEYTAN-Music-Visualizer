/*
 * boot.js — staged boot, full refresh and the bounded polling loop of
 * the SHEYTAN web shell.
 *
 * Staged boot (tokens -> catalog -> surfaces): boot skeletons are
 * bounded loading placeholders shown ONLY while the first load is in
 * flight; they are removed the moment real data lands or the error
 * banner shows. The 2 s tick refreshes the transport snapshot, the
 * media-tools state, the Song DNA pane (only while an analysis can be
 * in flight) and the export job (only while it can be running) —
 * real progress at a bounded cadence, no request storm.
 */

import { isAPIHealthy, markAPIHealthy, showAPIError, setStatus } from "./api.js";
import { applyTokens } from "./tokens.js";
import { state } from "./state.js";
import { loadDestinations, renderDescriptions } from "./tabs.js";
import {
    loadBuildInfo, loadCommands, loadDiagnostics, loadLibrary,
    loadPresets, loadRenderer, loadSettings, loadTransport,
} from "./loaders.js";
import { loadMediaTools, wireMediaTools } from "./mediatools.js";
import { loadNetwork, loadSystem } from "./system.js";
import { dnaNeedsPolling, loadSongDNA } from "./songdna.js";
import { loadWorlds, worldNeedsPolling } from "./worlds.js";
import { loadMeshPlan, wireMeshPlanRefresh } from "./meshpane.js";
import { loadAssets, wireAssets } from "./assets.js";
import { refreshLogTail, wireRuntimeSurfaces } from "./runtime.js";
import { exportNeedsPolling, loadExportStatus, wireExportControls } from "./exportpane.js";
import { wireButtons, wireIntensityOptions, wireApplyPresetButtons, libraryNeedsPolling } from "./commands.js";
import { drawMusicVideoCanvas } from "./canvas.js";
import { wireMaintenance } from "./maintenance.js";
import { refreshLayoutPolicy, startLayoutPolicy } from "./layoutpolicy.js";
import { installUILogCapture } from "./uilog.js";
import { wireHomeWorkflow, renderHomeWorkflow } from "./workspace.js";
import { installScrollLock } from "./scrolllock.js";
import { initFirstRunProfile } from "./firstrun.js";

export async function loadAll() {
    showBootSkeletons();
    try {
        setStatus("loading design tokens...");
        await applyTokens();
        /* The layout policy reads its breakpoints from the canonical
         * token document — refresh once tokens have landed (or failed,
         * in which case the policy falls back to the same numbers). */
        refreshLayoutPolicy();
        setStatus("loading workspace catalog...");
        await loadDestinations();
        renderDescriptions(state.destinations);
        setStatus("loading surfaces...");
        await Promise.all([
            loadBuildInfo(),
            loadTransport(),
            loadRenderer(),
            loadLibrary(),
            loadSettings(),
            loadPresets(),
            loadCommands(),
            loadDiagnostics(),
            loadSystem(),
            loadNetwork(),
            loadMediaTools(),
            loadSongDNA(),
            loadWorlds(),
            loadMeshPlan(),
            loadAssets(),
            loadExportStatus(),
        ]);
        hideBootSkeletons();
        markAPIHealthy();
        drawMusicVideoCanvas();
        /* Run-46792408706 unified workflow: the Home page mirrors the
         * real production state on the same bounded refresh. */
        renderHomeWorkflow();
        setStatus("all surfaces refreshed");
    } catch (err) {
        hideBootSkeletons();
        showAPIError(err.message);
    }
}

/* Boot skeletons: bounded shimmer placeholders shown only while the
 * first load is in flight. They are LOADING states (never fake data):
 * they disappear the moment real data lands or the error banner shows. */
function showBootSkeletons() {
    for (const pane of document.querySelectorAll(".pane")) {
        if (pane.querySelector(".boot-skeleton")) continue;
        const sk = document.createElement("div");
        sk.className = "boot-skeleton";
        sk.setAttribute("aria-hidden", "true");
        for (let i = 0; i < 4; i++) {
            const line = document.createElement("div");
            line.className = "skeleton-line";
            sk.appendChild(line);
        }
        pane.prepend(sk);
    }
}

function hideBootSkeletons() {
    for (const sk of document.querySelectorAll(".boot-skeleton")) sk.remove();
}

export function startTransportPolling() {
    const tick = async () => {
        if (!isAPIHealthy()) return;
        try {
            await loadTransport();
            // The downloads pane polls at the same low cadence: real
            // progress bytes for an in-flight engine download.
            await loadMediaTools();
            // Song DNA lands while an analysis can still be running.
            if (dnaNeedsPolling()) await loadSongDNA();
            // The Worlds pane polls only while an analysis can still be
            // in flight — the plan lands with the DNA, never before.
            if (worldNeedsPolling()) await loadWorlds();
            // Export progress lands while a job can be running (and one
            // extra beat after a completion so the result row appears).
            if (exportNeedsPolling()) await loadExportStatus();
            // RUN 46550921922 task 6: the Library pane refreshes only
            // while an audio import can still be in flight (bounded
            // window, see commands.js libraryNeedsPolling) so the
            // import outcome becomes visible without a manual reload —
            // never a permanent poll.
            if (libraryNeedsPolling()) await loadLibrary();
            // The music video canvas redraws from the refreshed evidence
            // (transport playhead, DNA bands, world plan). Draw-only on
            // data change: no animation loop, no per-frame cost.
            drawMusicVideoCanvas();
            renderHomeWorkflow();
        } catch (err) {
            showAPIError(err.message);
        }
    };
    setInterval(tick, 2000);
}

export function boot() {
    wireButtons();
    /* Run-46792408706 unified workflow: the Home page is the central
     * music-production workspace (import -> analyze -> design ->
     * preview -> export -> final video, one page). */
    wireHomeWorkflow();
    wireIntensityOptions();
    wireApplyPresetButtons();
    wireExportControls();
    wireMediaTools();
    wireAssets();
    wireMeshPlanRefresh();
    wireMaintenance();
    wireRuntimeSurfaces();
    /* RUN 46550921922 task 2 (UI error detection and runtime
     * diagnostics): the global error surface now CAPTURES AND LOGS —
     * uncaught exceptions, unhandled rejections and console
     * error/warning output are recorded through the LIVE application
     * log (POST /api/uilog → service_uilog.go) with severity,
     * component, source file:line and a bounded stack, deduped and
     * rate-bounded on both sides. The status strip still carries the
     * honest visible state; nothing is swallowed silently. */
    installUILogCapture();
    wirePollingRecovery();
    /* RUN 46550921922 task 3 (vertical-only application scrolling):
     * the page-level scroll is locked to the vertical axis — the DOM
     * and CSS carry the lock (overflow-x clip), the wheel guard below
     * neutralizes horizontal-only deltas at page level while every
     * component-internal horizontal scroller (the tab strip, code-like
     * tables) keeps its native interaction. */
    installScrollLock();
    /* RUN 46550921922 task 5 (first-run display and typography
     * detection): on the FIRST run the real display geometry (screen
     * resolution, devicePixelRatio, text scale, safe areas) is read
     * and persisted; the typography scale and layout hints are applied
     * from that snapshot. Later runs keep the stored snapshot unless
     * the user has customized the scale (never overwritten). */
    initFirstRunProfile();
    /* RUN 46433482212 (owner blueprint 30 Nov 2026 §05, scroll-stability
     * defect): the generic pointer drag-to-scroll handler (drag.js) is
     * TEMPORARILY unwired. It wrote scrollTop = startScroll - dy after a
     * 4 px pointer move on every pane — capturing the pointer and calling
     * preventDefault on wheel-adjacent interactions, text selection,
     * scrollbar drags, inputs, sliders and buttons — the blueprint's
     * concrete suspect for the scroll-jumps / scroll-conflict defect. One
     * intentional vertical scroll owner per tab remains: the native .pane
     * scroll (overflow-y:auto with a stable flex height). drag.js stays on
     * disk for a later dedicated non-interactive drag surface; do not
     * rewire it without excluding inputs, selects, sliders, buttons,
     * links and scrollbar drags (blueprint §05). */
    startLayoutPolicy();
    loadAll();
    startTransportPolling();
    refreshLogTail().catch(() => { /* the runtime surface reports its own state */ });
}

/* Polling recovery (run 46188188887 stability): the previous tick
 * stopped FOREVER once the API went unhealthy — one transient error
 * (a slow export poll, a backend hiccup) permanently froze every live
 * surface until a full reload. Recovery is bounded instead: while the
 * API is unhealthy, a slower tick retries the full staged load; a
 * success restores the fast loop. */
let recovering = false;
export function wirePollingRecovery() {
    setInterval(async () => {
        if (isAPIHealthy() || recovering) return;
        recovering = true;
        try {
            await loadAll();
        } catch {
            // loadAll surfaces its own error state; try again next beat.
        } finally {
            recovering = false;
        }
    }, 15000);
}

/* Global error capture moved to js/uilog.js (run 46550921922 task 2):
 * the handlers there record through the application log AND keep the
 * status strip honest. This module keeps no duplicate listeners. */
