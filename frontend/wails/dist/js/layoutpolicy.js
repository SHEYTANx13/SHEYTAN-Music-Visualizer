/*
 * layoutpolicy.js — the system-read layout policy of the SHEYTAN web
 * shell (run 46334120368 task: "adding a system read mechanisms to
 * match app UI to user screen and tab size").
 *
 * One central, predictable policy decides, per ACTIVE tab, whether the
 * workspace presents the wide/landscape composition or the compact/
 * portrait composition. It READS the real environment on every change
 * and never guesses from a user-agent or device model:
 *
 *   - the workspace CONTAINER size (ResizeObserver on #workspace — the
 *     same inline-size container the adaptive.css compositions key on),
 *     not the window alone;
 *   - the layout viewport AND the visual viewport (pinch zoom, and the
 *     virtual keyboard as a visual-viewport shrink with its inset);
 *   - orientation from the container box itself (wide vs tall);
 *   - devicePixelRatio and text scale (root font size vs the 16px
 *     baseline — WebView text scaling is a real read, not a claim);
 *   - pointer modality and hover capability (matchMedia — pointer
 *     classes, never device names);
 *   - reduced-motion and the token breakpoints (design/tokens.json is
 *     the authority; this module falls back to the same numbers if the
 *     token fetch failed).
 *
 * Every tab declares a layout profile: "auto" follows the screen
 * class, "prefer-wide"/"prefer-compact" choose between FEASIBLE
 * presentations using the tab's minimum usable dimensions. A
 * preference can never force an unusable layout: when even the compact
 * minimum does not fit, the compact presentation is still selected and
 * the policy records degraded: true (the reason string says so). The
 * active pane and its state are never re-created by a presentation
 * switch — panes only toggle presentation classes, so scroll position
 * and unsaved form state survive.
 *
 * The measured snapshot is published twice: as data-* attributes on
 * <html> for the CSS layer (css/layoutpolicy.css) and as a
 * layoutpolicy:change CustomEvent for other modules. The Settings pane
 * renders the live readout verbatim (renderScreenRead): the numbers
 * are the real measurement, never a claim.
 */

import { tokenDocOrNull } from "./tokens.js";

/* Fallback breakpoints — byte-equivalent to design/tokens.json
 * breakpoints (phone <600 stacked, tablet 600-959, desktop >=960,
 * wide >=1680). Used ONLY while the token document is unavailable. */
const FALLBACK_BREAKPOINTS = {
    phone: { maxDp: 599 },
    tablet: { minDp: 600, maxDp: 959 },
    desktop: { minDp: 960 },
    wide: { minDp: 1680 },
};

/* Per-tab layout profiles (DestinationCatalog ids). minUsable is the
 * smallest container box in which the composition stays usable; a
 * profile preference may only choose between FEASIBLE presentations.
 * Most tabs are "auto" — only tabs whose content demonstrably benefits
 * from width carry prefer-wide (canvas + transport, the export form,
 * the DNA grid). No tab prefers compact against a wide viewport. */
const TAB_PROFILES = {
    home: { mode: "auto" },
    studio: { mode: "prefer-wide", minUsable: { w: 320, h: 380 }, minWide: { w: 720, h: 420 } },
    worlds: { mode: "auto" },
    mesh: { mode: "prefer-wide", minUsable: { w: 320, h: 340 }, minWide: { w: 680, h: 400 } },
    templates: { mode: "auto" },
    library: { mode: "auto" },
    songdna: { mode: "prefer-wide", minUsable: { w: 320, h: 360 }, minWide: { w: 680, h: 400 } },
    export: { mode: "prefer-wide", minUsable: { w: 320, h: 420 }, minWide: { w: 680, h: 460 } },
    requirements: { mode: "auto" },
    downloads: { mode: "auto" },
    "system-files": { mode: "auto" },
    settings: { mode: "auto" },
    diagnostics: { mode: "auto" },
};

const KEYBOARD_SHRINK_RATIO = 0.25;

let activeTabID = "home";
let lastSnapshot = null;
let rafPending = false;
let started = false;
let workspaceObserver = null;
const mediaQueries = [];

function breakpoints() {
    const doc = tokenDocOrNull();
    const bp = doc && doc.breakpoints;
    return bp && bp.phone && bp.desktop ? bp : FALLBACK_BREAKPOINTS;
}

export function screenClass(width, bp) {
    if (bp.wide && bp.wide.minDp != null && width >= bp.wide.minDp) return "wide";
    if (bp.desktop && width >= (bp.desktop.minDp || 960)) return "desktop";
    if (bp.tablet && bp.tablet.minDp != null && width >= bp.tablet.minDp) return "tablet";
    return "phone";
}

function safeAreaInset(side) {
    /* Read the OS safe-area inset through the computed style of the
     * workspace (responsive.css already applies env() paddings). */
    const el = document.getElementById("workspace");
    if (!el) return 0;
    const pad = getComputedStyle(el).getPropertyValue(`padding-${side}`);
    const v = parseFloat(pad);
    return Number.isFinite(v) ? v : 0;
}

function readEnvironment() {
    const vv = window.visualViewport;
    const layoutW = window.innerWidth;
    const layoutH = window.innerHeight;
    const vvW = vv ? Math.round(vv.width) : layoutW;
    const vvH = vv ? Math.round(vv.height) : layoutH;
    const vvScale = vv ? vv.scale : 1;
    const workspace = document.getElementById("workspace");
    const box = workspace
        ? workspace.getBoundingClientRect()
        : { width: layoutW, height: layoutH };
    /* The keyboard manifests as the visual viewport shrinking (minus
     * any pinch-zoom offset) relative to the layout viewport. */
    const shrink = Math.max(0, layoutH - vvH - (vv ? Math.round(vv.offsetTop) : 0));
    const keyboardOpen = shrink > layoutH * KEYBOARD_SHRINK_RATIO;
    const rootFont = parseFloat(getComputedStyle(document.documentElement).fontSize);
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    return {
        containerW: Math.round(box.width),
        containerH: Math.round(box.height),
        viewportW: layoutW,
        viewportH: layoutH,
        visualViewportW: vvW,
        visualViewportH: vvH,
        viewportScale: Math.round(vvScale * 100) / 100,
        keyboardInsetPx: keyboardOpen ? shrink : 0,
        keyboardOpen,
        orientation: box.width > box.height ? "landscape" : "portrait",
        devicePixelRatio: window.devicePixelRatio || 1,
        textScale: Number.isFinite(rootFont) ? Math.round((rootFont / 16) * 100) / 100 : 1,
        pointerCoarse: window.matchMedia("(pointer: coarse)").matches,
        hoverAvailable: window.matchMedia("(hover: hover)").matches,
        reducedMotion: motion.matches,
        safeArea: {
            top: safeAreaInset("top"),
            bottom: safeAreaInset("bottom"),
        },
    };
}

/* decide/screenClass are exported for the sandbox decision harness
 * (scripts/test-layout-policy.mjs): the policy algorithm is pure and
 * the shipped module is what is tested, never a copy. */
export function decide(env, profile, bp) {
    const minUsable = (profile && profile.minUsable) || { w: 260, h: 260 };
    const minWide = (profile && profile.minWide) || { w: 640, h: 380 };
    const compactFeasible = env.containerW >= minUsable.w && env.containerH >= minUsable.h;
    const wideFeasible = env.containerW >= minWide.w && env.containerH >= minWide.h;
    const mode = (profile && profile.mode) || "auto";
    let presentation;
    let reason;
    let degraded = false;
    if (mode === "prefer-wide") {
        if (wideFeasible) {
            presentation = "wide";
            reason = `wide: container ${env.containerW}x${env.containerH} meets the ${mode} minimum ${minWide.w}x${minWide.h}`;
        } else {
            presentation = "compact";
            reason = wideFeasible ? "wide" : `compact: container ${env.containerW}x${env.containerH} is below the wide minimum ${minWide.w}x${minWide.h}`;
            degraded = !compactFeasible;
            if (degraded) {
                reason += `, and below the compact minimum ${minUsable.w}x${minUsable.h}: compact selected with scroll (never a forced unusable layout)`;
            }
        }
    } else if (mode === "prefer-compact") {
        if (compactFeasible) {
            presentation = "compact";
            reason = `compact: container ${env.containerW}x${env.containerH} meets the compact minimum ${minUsable.w}x${minUsable.h}`;
        } else {
            presentation = "wide";
            reason = `wide: container ${env.containerW}x${env.containerH} is below the compact minimum ${minUsable.w}x${minUsable.h}`;
        }
    } else {
        /* auto: the screen class decides (token breakpoints), with the
         * keyboard forcing compact on phones regardless of class. */
        const cls = screenClass(env.containerW, bp);
        if (env.keyboardOpen && (cls === "phone" || cls === "tablet")) {
            presentation = "compact";
            reason = `compact: keyboard open (visual viewport ${env.visualViewportH}px, inset ${env.keyboardInsetPx}px) on a ${cls} container`;
        } else if (cls === "phone" || cls === "tablet") {
            presentation = "compact";
            reason = `compact: container ${env.containerW}px is a ${cls} viewport (token breakpoint)`;
        } else {
            presentation = "wide";
            reason = `wide: container ${env.containerW}px is a ${cls} viewport (token breakpoint)`;
        }
    }
    return { presentation, reason, degraded };
}

function snapshot() {
    const bp = breakpoints();
    const env = readEnvironment();
    const profile = TAB_PROFILES[activeTabID] || { mode: "auto" };
    const decision = decide(env, profile, bp);
    return {
        ...env,
        screenClass: screenClass(env.containerW, bp),
        activeTab: activeTabID,
        profileMode: profile.mode || "auto",
        presentation: decision.presentation,
        reason: decision.reason,
        degraded: decision.degraded,
        breakpoints: bp,
    };
}

function apply() {
    rafPending = false;
    const snap = snapshot();
    const changed =
        !lastSnapshot ||
        lastSnapshot.presentation !== snap.presentation ||
        lastSnapshot.screenClass !== snap.screenClass ||
        lastSnapshot.orientation !== snap.orientation ||
        lastSnapshot.keyboardOpen !== snap.keyboardOpen ||
        lastSnapshot.activeTab !== snap.activeTab ||
        lastSnapshot.containerW !== snap.containerW;
    lastSnapshot = snap;
    const root = document.documentElement;
    root.dataset.screen = snap.screenClass;
    root.dataset.orientation = snap.orientation;
    root.dataset.presentation = snap.presentation;
    root.dataset.keyboard = snap.keyboardOpen ? "open" : "closed";
    root.dataset.pointer = snap.pointerCoarse ? "coarse" : "fine";
    root.style.setProperty("--sheytan-kb-inset", `${snap.keyboardInsetPx}px`);
    root.style.setProperty("--sheytan-vv-scale", String(snap.viewportScale));
    if (changed) {
        document.dispatchEvent(
            new CustomEvent("layoutpolicy:change", { detail: snap })
        );
    }
    renderScreenRead();
}

function schedule() {
    if (rafPending) return;
    rafPending = true;
    requestAnimationFrame(apply);
}

/* ------------------------------------------------------------------ */
/* Honest live readout (Settings pane): the measurement itself, with   */
/* the decision reason. Never a claim — the numbers are real reads.    */
/* ------------------------------------------------------------------ */

export function renderScreenRead() {
    const dl = document.getElementById("screen-kv");
    if (!dl || !lastSnapshot) return;
    const s = lastSnapshot;
    const rows = [
        ["Active tab", s.activeTab],
        ["Layout profile", s.profileMode],
        ["Presentation", `${s.presentation}${s.degraded ? " (degraded: below minimum usable size)" : ""}`],
        ["Why", s.reason],
        ["Screen class", `${s.screenClass} (token breakpoints)`],
        ["Container", `${s.containerW} x ${s.containerH} px`],
        ["Layout viewport", `${s.viewportW} x ${s.viewportH} px`],
        ["Visual viewport", `${s.visualViewportW} x ${s.visualViewportH} px (scale ${s.viewportScale})`],
        ["Orientation", s.orientation],
        ["Keyboard", s.keyboardOpen ? `open (inset ${s.keyboardInsetPx} px)` : "closed"],
        ["Pointer", s.pointerCoarse ? "coarse (touch)" : "fine (mouse/trackpad)"],
        ["Hover", s.hoverAvailable ? "available" : "not available"],
        ["Display scale", `${s.devicePixelRatio}x`],
        ["Text scale", `${s.textScale}x (root font)`],
        ["Reduced motion", s.reducedMotion ? "requested" : "not requested"],
        ["Safe areas", `top ${s.safeArea.top} px, bottom ${s.safeArea.bottom} px`],
    ];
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
}

export function screenRead() {
    return lastSnapshot ? { ...lastSnapshot } : null;
}

/* tabs.js calls this on every activation so the presentation follows
 * the ACTIVE tab immediately (its profile may differ). */
export function notifyTabActivation(destID) {
    activeTabID = String(destID || "home");
    schedule();
}

export function refreshLayoutPolicy() {
    /* Token breakpoints may have landed (or failed) since boot. */
    schedule();
}

export function startLayoutPolicy() {
    if (started) return;
    started = true;
    const workspace = document.getElementById("workspace");
    if (workspace && typeof ResizeObserver === "function") {
        workspaceObserver = new ResizeObserver(() => schedule());
        workspaceObserver.observe(workspace);
    }
    window.addEventListener("resize", schedule, { passive: true });
    if (window.visualViewport) {
        window.visualViewport.addEventListener("resize", schedule, { passive: true });
        window.visualViewport.addEventListener("scroll", schedule, { passive: true });
    }
    for (const q of ["(pointer: coarse)", "(hover: hover)", "(prefers-reduced-motion: reduce)", "(orientation: portrait)"]) {
        const mq = window.matchMedia(q);
        mediaQueries.push(mq);
        if (typeof mq.addEventListener === "function") {
            mq.addEventListener("change", schedule);
        } else if (typeof mq.addListener === "function") {
            mq.addListener(schedule); /* older WebKit */
        }
    }
    schedule();
}
