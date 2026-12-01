/*
 * scrolllock.js — vertical-only application scrolling
 * (run 46550921922 task 3).
 *
 * The application is a single vertical page: the workspace scrolls
 * vertically; horizontal page movement is never meaningful. The lock is
 * carried by THREE coordinated layers, each independent of the others:
 *
 *   1. CSS (base.css): `overflow-x: clip` on html/body plus
 *      `overscroll-behavior-x: none` — overflowing elements can never
 *      create a horizontal page scrollbar, and touch/trackpad
 *      horizontal overscroll is dead at the root. `clip` (not
 *      `hidden`) keeps the page programmatically scrollable on the
 *      vertical axis and does not establish a scroll container that
 *      would break position: sticky.
 *
 *   2. Wheel guard (this module): a wheel/trackpad gesture whose
 *      HORIZONTAL delta dominates and which is NOT over a
 *      component-internal horizontal scroller is neutralized at page
 *      level (preventDefault) — the page can never drift sideways even
 *      if a future style regression reintroduces horizontal overflow.
 *
 *   3. Position pin (this module): if horizontal page scroll ever
 *      appears anyway (programmatic focus scrolling, find-in-page,
 *      an IME or a WebView quirk), the pin returns scrollX to 0 on the
 *      next frame and records the event through the UI log capture
 *      path (console.warn — visible in the runtime log).
 *
 * Legitimate horizontal interactions are PRESERVED: any element whose
 * computed overflow-x is auto/scroll (the tab strip, wide tables,
 * code-like blocks) scrolls natively inside itself — the wheel guard
 * explicitly yields to it, and the CSS clip only affects the ROOT
 * scroller.
 */

const INNER_SCROLLER_SELECTORS = [
    "#tabstrip",
    ".logtail-view",
    "pre",
    "table",
];

function isInnerHorizontalScroller(el) {
    for (let node = el; node && node !== document.documentElement; node = node.parentElement) {
        if (node.nodeType !== 1) continue;
        if (node.id === "tabstrip") return true;
        const ovx = getComputedStyle(node).overflowX;
        if (ovx === "auto" || ovx === "scroll") {
            /* A horizontally scrollable element: yield only when the
             * element can actually scroll (has overflow), otherwise
             * the gesture belongs to the page. */
            if (node.scrollWidth > node.clientWidth + 1) return true;
        }
        for (const sel of INNER_SCROLLER_SELECTORS) {
            if (sel !== "#tabstrip" && node.matches && node.matches(sel)) return true;
        }
    }
    return false;
}

export function installScrollLock() {
    if (window.__sheytanScrollLockInstalled) return;
    window.__sheytanScrollLockInstalled = true;

    document.documentElement.classList.add("scroll-vertical-only");

    /* RUN 46550921922 task 4 (sticky navigation chrome): publish the
     * topbar's real height as --sheytan-chrome-top so the sticky tab
     * strip (css/tabstrip.css) pins directly BELOW the sticky top bar
     * at every text scale and wrap state. A ResizeObserver keeps the
     * variable correct when the topbar reflows (compact presentation,
     * OS text scaling, font load). */
    const topbar = document.querySelector(".topbar");
    if (topbar) {
        const setChromeTop = () => {
            const h = topbar.offsetHeight;
            if (h > 0) {
                document.documentElement.style.setProperty("--sheytan-chrome-top", `${h}px`);
            }
        };
        setChromeTop();
        if (typeof ResizeObserver === "function") {
            new ResizeObserver(setChromeTop).observe(topbar);
        } else {
            window.addEventListener("resize", setChromeTop, { passive: true });
        }
    }

    window.addEventListener(
        "wheel",
        (ev) => {
            /* Synthetic wheel events from tests may lack deltas. */
            const dx = ev.deltaX || 0;
            const dy = ev.deltaY || 0;
            if (dx === 0) return; /* pure vertical — never touched */
            if (Math.abs(dy) >= Math.abs(dx)) return; /* vertical dominates */
            if (isInnerHorizontalScroller(ev.target)) return; /* component keeps it */
            /* Horizontal-dominant gesture at page level: dead. */
            ev.preventDefault();
        },
        { passive: false }
    );

    /* Position pin: page scrollX must stay 0. One rAF check per
     * horizontal deviation (no continuous loop). */
    const pin = () => {
        if (window.scrollX !== 0) {
            console.warn(
                `scrolllock: horizontal page scroll corrected (scrollX=${window.scrollX})`
            );
            window.scrollTo(0, window.scrollY);
        }
    };
    window.addEventListener("scroll", () => {
        if (window.scrollX !== 0) requestAnimationFrame(pin);
    }, { passive: true });
}
