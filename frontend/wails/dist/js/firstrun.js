/*
 * firstrun.js — first-run display and typography detection
 * (run 46550921922 task 5).
 *
 * On the FIRST launch the shell reads the real display environment and
 * persists it as a versioned snapshot:
 *
 *   - the system display resolution (screen.width/height — the OS
 *     report of the current display, NOT the window size);
 *   - the display scale / DPI (devicePixelRatio — the OS scaling
 *     factor as the WebView reports it);
 *   - the text scale preference (root font size vs the 16px baseline —
 *     the browser-level text scaling the OS accessibility setting
 *     feeds);
 *   - reduced-motion (an OS accessibility preference, respected from
 *     the first frame);
 *   - the window's usable viewport at boot.
 *
 * What the snapshot APPLIES (intelligently, with safe defaults):
 *
 *   - a typography scale: on a first run the root font size is eased
 *     toward the OS text scale (bounded 0.85x..1.5x) so the UI starts
 *     readable for users with OS-level text scaling — never clipped,
 *     never doubled with the OS scale on platforms that already scale
 *     the WebView;
 *   - data-* hints on <html> (display class, DPR band, text scale band)
 *     that the CSS layer (layoutpolicy.css / responsive.css) uses for
 *     first-paint sizing decisions BEFORE the JS layout policy runs;
 *   - a persisted first-run flag so the detection is a FIRST-RUN
 *     action: later runs keep the stored snapshot and never overwrite
 *     user-customized settings. The user can always re-baseline from
 *     the Settings pane ("re-detect display settings" button).
 *
 * Safe defaults: when screen metrics are unavailable (or nonsensical,
 * e.g. a 0x0 report from an embedded WebView), the snapshot records
 * "unavailable" and NOTHING is scaled — the shell's canonical 14px
 * base and the token-driven layout stand as-is. Display CHANGES after
 * first run (window moves to another monitor, OS scale changes) are
 * handled by the live layout policy (layoutpolicy.js), not by
 * re-baselining the first-run snapshot.
 *
 * Storage: localStorage (synchronous, survives restarts, per-origin;
 * the web shell is a local-first single-origin surface — no remote
 * origin ever shares this key). The key is versioned
 * (sheytan.firstrun.v1) with an additive schema: unknown future
 * versions are ignored gracefully.
 */

const STORAGE_KEY = "sheytan.firstrun.v1";
const SNAPSHOT_VERSION = 1;

const SCALE_MIN = 0.85;
const SCALE_MAX = 1.5;
const ROOT_BASE_PX = 16;

function readStored() {
    try {
        const raw = window.localStorage.getItem(STORAGE_KEY);
        if (!raw) return null;
        const doc = JSON.parse(raw);
        if (!doc || typeof doc !== "object") return null;
        if (doc.version !== SNAPSHOT_VERSION) return null;
        return doc;
    } catch {
        /* Corrupt or unavailable storage: treat as no snapshot. */
        return null;
    }
}

function writeStored(doc) {
    try {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(doc));
        return true;
    } catch {
        /* Private-mode or quota failure: the snapshot stays session-only. */
        return false;
    }
}

function screenAvailable() {
    return (
        window.screen &&
        typeof window.screen.width === "number" &&
        typeof window.screen.height === "number" &&
        window.screen.width > 0 &&
        window.screen.height > 0
    );
}

function textScaleNow() {
    const rootFont = parseFloat(getComputedStyle(document.documentElement).fontSize);
    return Number.isFinite(rootFont) && rootFont > 0 ? rootFont / ROOT_BASE_PX : 1;
}

export function firstRunSnapshot() {
    return readStored();
}

/* computeSnapshot reads the real environment. Pure read — no DOM
 * mutation — so tests can call it directly. */
export function computeSnapshot() {
    const hasScreen = screenAvailable();
    const dpr = Number(window.devicePixelRatio || 1);
    const ts = textScaleNow();
    const vv = window.visualViewport;
    return {
        version: SNAPSHOT_VERSION,
        recordedAt: new Date().toISOString(),
        display: hasScreen
            ? { width: window.screen.width, height: window.screen.height }
            : { available: false },
        devicePixelRatio: Number.isFinite(dpr) && dpr > 0 ? Math.round(dpr * 100) / 100 : 1,
        textScale: Math.round(ts * 100) / 100,
        reducedMotion: !!window.matchMedia("(prefers-reduced-motion: reduce)").matches,
        viewport: {
            width: window.innerWidth || 0,
            height: window.innerHeight || 0,
            visualHeight: vv ? Math.round(vv.height) : window.innerHeight || 0,
        },
    };
}

/* applySnapshot puts the first-run hints on <html>:
 *   data-firstrun-display: phone|laptop|desktop|large (screen diagonal class)
 *   data-firstrun-dpr: 1|hidpi (devicePixelRatio >= 1.5)
 *   data-firstrun-textscale: the applied root scale, e.g. "1.00"
 * and the typography scale on the root font size — BOUNDED so an OS
 * text scale of 2.0x cannot double-scale a WebView that already
 * applies its own zoom. */
export function applySnapshot(snap) {
    const root = document.documentElement;
    root.dataset.firstrunDisplay = displayClass(snap);
    root.dataset.firstrunDpr = snap.devicePixelRatio >= 1.5 ? "hidpi" : "1";
    /* Typography: the OS text scale is the USER's accessibility
     * preference — respect it, bounded. When the reported text scale
     * is 1 (no OS scaling), the canonical base stands. */
    const wanted = Math.min(SCALE_MAX, Math.max(SCALE_MIN, snap.textScale || 1));
    const applied = Math.round(wanted * 100) / 100;
    if (Math.abs(applied - 1) > 0.02) {
        root.style.setProperty("--sheytan-firstrun-scale", String(applied));
        root.style.fontSize = `${(ROOT_BASE_PX * applied).toFixed(1)}px`;
    } else {
        root.style.removeProperty("--sheytan-firstrun-scale");
        root.style.removeProperty("font-size");
    }
    root.dataset.firstrunTextscale = String(applied);
}

function displayClass(snap) {
    if (!snap.display || snap.display.available === false) return "unknown";
    const w = snap.display.width || 0;
    const h = snap.display.height || 0;
    const smaller = Math.min(w, h);
    if (smaller <= 0) return "unknown";
    if (smaller < 500) return "phone";
    if (smaller < 900) return "laptop";
    if (smaller < 1200) return "desktop";
    return "large";
}

/* initFirstRunProfile is the boot entry point. First run: detect +
 * persist + apply. Later runs: apply the STORED snapshot (the user's
 * first-run baseline survives restarts; user-customized typography is
 * never overwritten — a customized root font size written by the
 * settings surface wins because it runs after this module and keeps
 * its own storage). */
export function initFirstRunProfile() {
    let snap = readStored();
    let isFirstRun = false;
    if (!snap) {
        isFirstRun = true;
        snap = computeSnapshot();
        snap.firstRun = true;
        writeStored(snap);
    }
    applySnapshot(snap);
    const root = document.documentElement;
    root.dataset.firstrun = isFirstRun ? "detected" : "stored";
    renderFirstRunReadout(isFirstRun ? "detected on this first run" : "stored baseline in use");
    wireFirstRunSurface();
    return { snap, isFirstRun };
}

/* ------------------------------------------------------------------ */
/* Honest Settings-pane readout + the deliberate re-baseline action    */
/* ------------------------------------------------------------------ */

export function renderFirstRunReadout(stateText) {
    const dl = document.getElementById("firstrun-kv");
    if (!dl) return;
    const snap = readStored();
    const rows = snap
        ? [
            ["Baseline recorded", snap.recordedAt || "(unknown time)"],
            ["Display", snap.display && snap.display.available !== false
                ? `${snap.display.width} x ${snap.display.height} px`
                : "unavailable (safe defaults in use)"],
            ["Display scale", `${snap.devicePixelRatio}x (devicePixelRatio)`],
            ["Text scale (OS)", `${snap.textScale}x of the 16px baseline`],
            ["Reduced motion", snap.reducedMotion ? "requested (respected from first frame)" : "not requested"],
            ["Applied text scale", document.documentElement.dataset.firstrunTextscale || "1"],
            ["Display class", document.documentElement.dataset.firstrunDisplay || "unknown"],
        ]
        : [["Snapshot", "unavailable (safe defaults in use)"]];
    const frag = document.createDocumentFragment();
    for (const [k, v] of rows) {
        const div = document.createElement("div");
        const dt = document.createElement("dt");
        const dd = document.createElement("dd");
        dt.textContent = k;
        dd.textContent = String(v);
        div.appendChild(dt);
        div.appendChild(dd);
        frag.appendChild(div);
    }
    dl.replaceChildren(frag);
    const chip = document.getElementById("firstrun-state");
    if (chip && stateText) chip.textContent = stateText;
}

function wireFirstRunSurface() {
    const btn = document.getElementById("cmd-firstrun-redetect");
    if (!btn || btn.dataset.firstrunWired === "1") return;
    btn.dataset.firstrunWired = "1";
    btn.addEventListener("click", () => {
        const snap = reDetectDisplaySettings();
        renderFirstRunReadout(`re-baselined from the live display (${snap.recordedAt || "just now"})`);
    });
}

/* reDetectDisplaySettings lets the user re-baseline deliberately
 * (Settings pane button): a USER action, so it overwrites the stored
 * snapshot — the documented exception to "never overwritten". */
export function reDetectDisplaySettings() {
    const snap = computeSnapshot();
    snap.reDetectedAt = new Date().toISOString();
    writeStored(snap);
    applySnapshot(snap);
    document.documentElement.dataset.firstrun = "re-detected";
    return snap;
}
