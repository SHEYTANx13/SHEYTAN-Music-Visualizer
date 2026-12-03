/*
 * api.js — the /api/* client and the honest error surface.
 *
 * When the API is unreachable, every affected surface shows a visible
 * error state (never a fake "ok"). The banner and the topbar chip are
 * owned here; pane modules only call showAPIError/markAPIHealthy.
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

/* Run-46792408706 UI-box repair (mission §8): the error banner used to
 * be the "annoying box below the top bar with a close button that does
 * nothing" — dismissal held only until the next bounded recovery beat
 * (15 s) re-ran the load and re-showed THE SAME message, so from the
 * user's side the close control was dead. The dismissal now STICKS:
 * while unhealthy, an identical message never re-shows the banner
 * (the topbar chip keeps the honest API-error state); a DIFFERENT
 * message, or a recovered API (markAPIHealthy), re-arms the surface.
 * The banner can also never render "almost nothing": an empty or
 * blank failure message gets an honest fallback line instead of an
 * empty strip with a close button. */
let lastDismissedError = null;

function bannerTextFor(message) {
    const detail = String(message == null ? "" : message).trim();
    return detail
        ? `Backend API unreachable: ${detail}`
        : "Backend API unreachable: the shell could not reach the backend (no error detail was provided)";
}

export function showAPIError(message) {
    apiHealthy = false;
    if (uiErrorReporter) {
        try { uiErrorReporter(message); } catch { /* never recurse */ }
    }
    const banner = $("error-banner");
    const state = $("api-state");
    const text = bannerTextFor(message);
    setText($("error-banner-text"), text);
    if (banner && text !== lastDismissedError) {
        banner.hidden = false;
    }
    if (state) {
        state.textContent = "API error";
        state.classList.remove("api-state-ok", "api-state-pending");
        state.classList.add("api-state-error");
    }
    setStatus(`last refresh failed: ${String(message == null ? "" : message).trim() || "no error detail provided"}`);
}

/* dismissAPIError hides the banner and pins the dismissed message so
 * the bounded recovery loop cannot resurrect the identical error.
 * Called by the banner's close control (js/commands.js). */
export function dismissAPIError() {
    const banner = $("error-banner");
    if (banner) {
        lastDismissedError = banner.hidden ? null : String($("error-banner-text")?.textContent || "");
        banner.hidden = true;
    }
}

export function markAPIHealthy() {
    if (apiHealthy) return;
    apiHealthy = true;
    lastDismissedError = null;
    const banner = $("error-banner");
    const state = $("api-state");
    if (banner) banner.hidden = true;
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
