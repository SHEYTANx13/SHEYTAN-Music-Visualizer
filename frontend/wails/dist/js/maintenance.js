/*
 * maintenance.js — the in-app storage cleaner surface of the
 * Diagnostics pane (run 46255704023 task: "inside app cache and temp
 * files cleaner functionality").
 *
 * Both actions are USER-TRIGGERED only (GET /api/maintenance scan,
 * POST /api/maintenance/clean). The destructive step uses a TWO-STEP
 * in-page confirmation (never a swipe/long-press-only pattern, never a
 * native confirm dialog): the button arms, states what will be
 * removed, and only a second press runs the clean. Sizes, counts and
 * per-target states render verbatim from the report — the projects
 * and exports protection is part of the report note from the Go core.
 */

import { fetchJSON } from "./api.js";
import { $, clearNode, setText, setBusy } from "./dom.js";

let armed = false;
let armTimer = 0;

function fmtBytes(n) {
    const v = Number(n) || 0;
    if (v < 1024) return `${v} B`;
    if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
    if (v < 1024 * 1024 * 1024) return `${(v / (1024 * 1024)).toFixed(1)} MB`;
    return `${(v / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function renderTargets(report) {
    const dl = $("maint-targets");
    if (!dl) return;
    clearNode(dl);
    for (const t of report.targets || []) {
        const dt = document.createElement("dt");
        const dd = document.createElement("dd");
        dt.textContent = t.label;
        if (t.available) {
            dd.textContent = `${fmtBytes(t.totalBytes)} in ${t.entries} ${t.entries === 1 ? "file" : "files"}`
                + (t.truncated ? " (bounded count — a lower bound)" : "");
        } else {
            dd.textContent = `unavailable: ${t.unavailableReason || "not present"}`;
        }
        dt.title = t.path || "";
        dl.appendChild(dt);
        dl.appendChild(dd);
    }
}

function renderNote(report, elID) {
    const el = $(elID);
    if (!el) return;
    const bits = [];
    if (report.note) bits.push(report.note);
    if (report.failures && report.failures.length) {
        bits.push(`${report.failures.length} entries could not be removed: ${report.failures.slice(0, 3).join("; ")}`);
    }
    el.textContent = bits.join(" ");
}

function disarm(btn) {
    armed = false;
    clearTimeout(armTimer);
    if (btn) btn.textContent = "Clean now";
}

function setCardLoading(loading) {
    const card = $("maint-targets")?.closest(".card");
    if (card) card.classList.toggle("surface-loader", !!loading);
}

export async function scanMaintenance() {
    const stateEl = $("maint-state");
    const btn = $("cmd-maint-scan");
    setBusy(btn, true, "Measuring…");
    setCardLoading(true);
    if (stateEl) stateEl.textContent = "measuring the cleanable directories…";
    try {
        const rep = await fetchJSON("/api/maintenance");
        renderTargets(rep);
        renderNote(rep, "maint-note");
        const total = Number(rep.grandTotalBytes) || 0;
        if (stateEl) {
            stateEl.textContent = total > 0
                ? `cleanable right now: ${fmtBytes(total)}`
                : "nothing to clean right now";
        }
    } catch (err) {
        if (stateEl) stateEl.textContent = `scan failed: ${err.message}`;
    } finally {
        setBusy(btn, false);
        setCardLoading(false);
    }
}

export async function cleanMaintenance() {
    const btn = $("cmd-maint-clean");
    const stateEl = $("maint-state");
    if (!armed) {
        // First press: ARM (bounded — auto-disarms after 8 s so a
        // forgotten armed button never surprises anyone).
        armed = true;
        if (btn) btn.textContent = "Confirm: remove cache, temp, rotated logs, crash reports";
        if (stateEl) stateEl.textContent = "press again to confirm; projects and exports are never touched";
        clearTimeout(armTimer);
        armTimer = setTimeout(() => disarm(btn), 8000);
        return;
    }
    disarm(btn);
    setBusy(btn, true, "Cleaning…");
    setCardLoading(true);
    if (stateEl) stateEl.textContent = "cleaning the app-owned directories…";
    try {
        const rep = await fetchJSON("/api/maintenance/clean", { method: "POST" });
        renderTargets(rep);
        renderNote(rep, "maint-note");
        if (stateEl) {
            stateEl.textContent = `removed ${rep.removed || 0} entries, freed ${fmtBytes(rep.freedBytes)}`;
        }
    } catch (err) {
        if (stateEl) stateEl.textContent = `clean failed: ${err.message}`;
    } finally {
        setBusy(btn, false);
        setCardLoading(false);
        // A fresh scan shows the honest post-clean sizes.
        scanMaintenance();
    }
}

export function wireMaintenance() {
    const scanBtn = $("cmd-maint-scan");
    const cleanBtn = $("cmd-maint-clean");
    if (scanBtn) scanBtn.addEventListener("click", scanMaintenance);
    if (cleanBtn) cleanBtn.addEventListener("click", cleanMaintenance);
}
