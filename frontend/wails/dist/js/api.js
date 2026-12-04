/*
 * api.js — the /api/* client and the honest error surface.
 *
 * When the API is unreachable, every affected surface shows a visible
 * error state (never a fake "ok"). The topbar chip, the status line
 * and the runtime log are owned here; pane modules only call
 * showAPIError/markAPIHealthy.
 *
 * Run-47039864151 UI repair (addendum §4): the banner box below the
 * top navigation bar was REMOVED COMPLETELY (element, CSS, dismiss
 * logic, reserved space). Error state remains visible through the
 * topbar chip (inside the nav), the status line and the runtime-log
 * pipeline — never through a floating strip under the nav.
 */

import { $, setText } from "./dom.js";

let apiHealthy = false;

export function isAPIHealthy() {
    return apiHealthy;
}

export function resetAPIHealth() {
    apiHealthy = false;
}

export async function fetchJSON(path, options) {
    const res = await fetch(path, options);
    const text = await res.text();
    let body = null;
    try {
        body = text ? JSON.parse(text) : null;
    } catch (err) {
        throw new Error(`${path}: invalid JSON response (HTTP ${res.status})`);
    }
    if (!res.ok) {
        const msg = body && body.error ? body.error : `HTTP ${res.status}`;
        throw new Error(`${path}: ${msg}`);
    }
    return body;
}

export async function postCommand(id, args) {
    return fetchJSON("/api/command", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ id, args: args || {} }),
    });
}

/* Run 46691002667 (comprehensive runtime logging): pane-visible
 * API failures are captured into the SAME runtime-log pipeline as
 * console/uncaught errors instead of living only in the status
 * strip. uilog.js registers the reporter at install time (a setter
 * here avoids the circular module import). */
let uiErrorReporter = null;

export function setUIErrorReporter(fn) {
    uiErrorReporter = typeof fn === "function" ? fn : null;
}

/* Run-47039864151 UI repair (addendum §4): showAPIError has no banner
 * any more. The honest error surfaces are the topbar chip ("API error"
 * inside the navigation bar), the status line with the failure detail
 * (empty/blank messages get the honest fallback wording) and the
 * runtime-log pipeline via uiErrorReporter. There is no element below
 * the top navigation bar, no dismissal state to resurrect, and no
 * reserved space. */
export function showAPIError(message) {
    apiHealthy = false;
    if (uiErrorReporter) {
        try { uiErrorReporter(message); } catch { /* never recurse */ }
    }
    const state = $("api-state");
    if (state) {
        state.textContent = "API error";
        state.classList.remove("api-state-ok", "api-state-pending");
        state.classList.add("api-state-error");
    }
    setStatus(`last refresh failed: ${String(message == null ? "" : message).trim() || "no error detail provided"}`);
}

export function markAPIHealthy() {
    if (apiHealthy) return;
    apiHealthy = true;
    const state = $("api-state");
    if (state) {
        state.textContent = "API connected";
        state.classList.remove("api-state-error", "api-state-pending");
        state.classList.add("api-state-ok");
    }
}

export function setStatus(message) {
    setText($("status-message"), message);
    setText($("status-checked"), `checked ${new Date().toLocaleTimeString()}`);
}
