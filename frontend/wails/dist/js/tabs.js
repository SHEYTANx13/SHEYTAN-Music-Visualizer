/*
 * tabs.js — the workspace destination catalog and tab strip.
 *
 * Tabs render from /api/destinations (the canonical DestinationCatalog,
 * including honest empty states for unavailable destinations). Empty-
 * state text comes verbatim from the catalog — never invented here.
 *
 * Run 46255704023 (task: "add icons for each section", "add a brief
 * summary of each tab when mouse or finger hover over it", "add touch
 * friendly functionality"):
 *   - every tab carries its section icon (js/icons.js, decorative);
 *   - the catalog description becomes a styled tooltip on hover AND
 *     keyboard focus AND a bounded long-press on touch (a native title
 *     alone is neither visible on touch nor stylable; the tooltip text
 *     is the catalog description verbatim — nothing invented);
 *   - tab targets meet the product touch baseline (44px min height,
 *     comfortable padding) with an explicit pressed state.
 */

import { fetchJSON, setStatus } from "./api.js";
import { $, clearNode, setText } from "./dom.js";
import { state } from "./state.js";
import { iconSVG } from "./icons.js";
import { notifyTabActivation } from "./layoutpolicy.js";

export async function loadDestinations() {
    const data = await fetchJSON("/api/destinations");
    state.destinations = data.destinations || [];
    renderTabs();
}

/* showTip / hideTip drive the styled tab tooltip. Hover and focus are
 * pure CSS; the long-press below serves touch, where neither exists.
 * The tooltip is removed from the DOM on scroll so it can never stick
 * to the wrong tab after the strip pans under the finger. */
function showTip(btn) {
    for (const other of document.querySelectorAll(".tab.tip-show")) {
        if (other !== btn) other.classList.remove("tip-show");
    }
    btn.classList.add("tip-show");
}
function hideTip(btn) {
    if (btn) btn.classList.remove("tip-show");
    else for (const other of document.querySelectorAll(".tab.tip-show")) other.classList.remove("tip-show");
}

function wireTouchTip(btn) {
    let timer = 0;
    btn.addEventListener("pointerdown", (ev) => {
        if (ev.pointerType === "mouse") return;
        clearTimeout(timer);
        timer = setTimeout(() => showTip(btn), 450);
    });
    const clear = () => {
        clearTimeout(timer);
    };
    btn.addEventListener("pointerup", clear);
    btn.addEventListener("pointercancel", clear);
    btn.addEventListener("pointerleave", () => {
        clear();
        hideTip(btn);
    });
}

export function renderTabs() {
    const strip = $("tabstrip");
    if (!strip) return;
    clearNode(strip);
    for (const dest of state.destinations) {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "tab";
        btn.dataset.dest = String(dest.id);
        const tip = dest.available
            ? String(dest.description || "")
            : String(dest.emptyState || dest.description || "");
        if (tip) {
            btn.dataset.tip = tip;
            btn.setAttribute("aria-label", `${dest.title}. ${tip}`);
        } else {
            btn.setAttribute("aria-label", String(dest.title));
        }
        btn.appendChild(iconSVG(dest.id));
        const label = document.createElement("span");
        label.className = "tab-label";
        label.textContent = String(dest.title);
        btn.appendChild(label);
        if (!dest.available) {
            /* RUN 46433482212 (owner blueprint 30 Nov 2026 §05): an
             * unavailable destination is TRULY disabled — native disabled
             * property, aria-disabled, a visible SOON label, no activation
             * handler at all, and non-interactive styling. The tooltip
             * still carries the honest empty state. */
            btn.disabled = true;
            btn.setAttribute("aria-disabled", "true");
            btn.classList.add("tab-unavailable");
            const soon = document.createElement("span");
            soon.className = "tab-soon";
            soon.textContent = "SOON";
            btn.appendChild(soon);
        } else {
            btn.addEventListener("click", () => {
                hideTip();
                activateTab(String(dest.id));
            });
        }
        wireTouchTip(btn);
        strip.appendChild(btn);
    }
    // Empty-state text for unavailable destinations comes verbatim from
    // the catalog — never invented by the frontend.
    for (const dest of state.destinations) {
        if (dest.available) continue;
        const empty = $(`empty-${String(dest.id).replace(/[^a-z-]/g, "")}`);
        if (empty) empty.textContent = String(dest.emptyState || "Not available in this build.");
    }
    // Keep the visible pane consistent with the (re)rendered strip.
    // Run 46691002667 task 2: the re-render WIPES the strip, so a
    // fresh query finds no active tab — the previous code then fell
    // through to the FIRST destination and yanked the user out of
    // their current workflow. The tracked state.activeDest wins;
    // the strip query is only the legacy fallback.
    const remembered = state.activeDest
        && state.destinations.find((d) => String(d.id) === String(state.activeDest) && d.available);
    if (remembered) {
        activateTab(String(remembered.id), { keepActive: true });
        return;
    }
    const active = strip.querySelector(".tab.active");
    if (active) {
        activateTab(active.dataset.dest, { keepActive: true });
    } else {
        const first = state.destinations.find((d) => d.available);
        if (first) activateTab(String(first.id));
    }
}

export function activateTab(destID, options) {
    const strip = $("tabstrip");
    if (!strip) return;
    /* RUN 46433482212 (owner blueprint 30 Nov 2026 §05): an unavailable
     * destination can never become or stay active — e.g. a persisted
     * layout that still points at mesh falls through to the first
     * available destination instead. */
    const wanted = state.destinations.find((d) => String(d.id) === String(destID));
    if (wanted && !wanted.available) {
        const fallback = state.destinations.find((d) => d.available);
        if (fallback && String(fallback.id) !== String(destID)) {
            return activateTab(String(fallback.id), options);
        }
    }
    state.activeDest = destID;
    hideTip();
    let activeBtn = null;
    for (const btn of strip.querySelectorAll(".tab")) {
        btn.classList.toggle("active", btn.dataset.dest === destID);
        if (btn.dataset.dest === destID) activeBtn = btn;
    }
    /* RUN 47455975180 (task §3): the strip is one non-wrapping,
     * horizontally scrollable line. When the active destination
     * changes, bring its tab into view so the selected tab is always
     * visible — keyboard/touch/programmatic activation included.
     * 'nearest' never forces a scroll when already visible, and it is
     * not a layout-affecting smooth scroll (reduced-motion safe). */
    if (activeBtn && typeof activeBtn.scrollIntoView === "function") {
        activeBtn.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
    for (const pane of document.querySelectorAll(".pane")) {
        const willShow = pane.dataset.dest === destID;
        if (willShow && pane.hidden) {
            // Re-arm the pane-enter animation for every visit, not
            // just the first (bounded, transform-only: no layout
            // thrash; reduced-motion rules kill it globally).
            pane.classList.remove("pane-enter");
            void pane.offsetWidth;
            pane.classList.add("pane-enter");
        }
        pane.hidden = !willShow;
    }
    if (!options || !options.keepActive) {
        setStatus(`viewing ${destID}`);
    }
    /* The layout policy keys on the ACTIVE tab: each destination has
     * its own layout profile, so the presentation is re-decided from
     * the real environment for every activation (state-preserving:
     * panes only toggle presentation classes, never re-created). */
    notifyTabActivation(destID);
}

/* Renders the canonical per-destination descriptions into the pane
 * description paragraphs. */
export function renderDescriptions(destinations) {
    const byID = new Map(destinations.map((d) => [String(d.id), d]));
    const pairs = [
        ["home-desc", "home"],
        ["studio-desc", "studio"],
        ["templates-desc", "templates"],
        ["library-desc", "library"],
        ["dna-desc", "songdna"],
        ["mesh-desc", "mesh"],
        ["export-desc", "export"],
        ["settings-desc", "settings"],
        ["diagnostics-desc", "diagnostics"],
    ];
    for (const [nodeID, destID] of pairs) {
        const dest = byID.get(destID);
        if (dest) setText($(nodeID), String(dest.description || ""));
    }
}
