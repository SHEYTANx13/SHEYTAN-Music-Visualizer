/*
 * drag.js — pointer-based drag-to-scroll for every pane.
 *
 * RUN 46433482212 (owner blueprint 30 Nov 2026 §05, scroll-stability
 * defect): TEMPORARILY UNWIRED — boot.js no longer imports or calls
 * wireDragScroll. The handler conflicted with native pane scrolling
 * (pointer capture + preventDefault + scrollTop writes after a 4 px
 * move on EVERY pane, without excluding inputs, text selection,
 * buttons or scrollbar drags). Native .pane scrolling is the single
 * scroll owner. The module stays on disk for a later dedicated,
 * non-interactive drag surface; see the boot.js note for the rewire
 * preconditions.
 *
 * Every section pans with finger, pen and mouse drag. Vertical finger
 * scrolling stays native (touch-action: pan-y); this adds mouse-drag
 * panning and pointer capture so a drag that leaves the pane keeps
 * scrolling until release.
 */

export function wireDragScroll() {
    for (const el of document.querySelectorAll(".pane")) {
        let dragging = false;
        let startY = 0;
        let startScroll = 0;
        let moved = false;
        el.addEventListener("pointerdown", (ev) => {
            if (ev.pointerType === "touch") return; // native scroll for touch
            if (ev.button !== 0) return;
            dragging = true;
            moved = false;
            startY = ev.clientY;
            startScroll = el.scrollTop;
        });
        el.addEventListener("pointermove", (ev) => {
            if (!dragging) return;
            const dy = ev.clientY - startY;
            if (!moved && Math.abs(dy) > 4) {
                moved = true;
                el.classList.add("drag-scrolling");
                try { el.setPointerCapture(ev.pointerId); } catch (err) { /* pane may be gone */ }
            }
            if (moved) {
                el.scrollTop = startScroll - dy;
                ev.preventDefault();
            }
        });
        const endDrag = (ev) => {
            if (!dragging) return;
            dragging = false;
            el.classList.remove("drag-scrolling");
            if (moved && ev.pointerId !== undefined) {
                try { el.releasePointerCapture(ev.pointerId); } catch (err) { /* already released */ }
            }
        };
        el.addEventListener("pointerup", endDrag);
        el.addEventListener("pointercancel", endDrag);
    }
}
