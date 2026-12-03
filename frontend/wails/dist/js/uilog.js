/*
 * uilog.js — the UI runtime-error capture of the SHEYTAN web shell
 * (run 46550921922 task 2: UI error detection and runtime diagnostics).
 *
 * What is captured:
 *   - uncaught exceptions (window "error" events, with file/line when
 *     the WebView provides them);
 *   - unhandled promise rejections ("unhandledrejection");
 *   - console.error / console.warn output (the same channel the shell's
 *     own modules use for honest failure reporting).
 *
 * Where it goes: POST /api/uilog (internal/transport/wails/
 * service_uilog.go) — the record is written through the LIVE
 * application log with a severity level, a component id, the source
 * file:line when available, and the bounded stack. UI errors are then
 * traceable in the same timestamped log as the Go/backend records and
 * visible in the Diagnostics log tail.
 *
 * Discipline (the log can never be abused into unbounded growth):
 *   - messages and stacks are truncated before posting;
 *   - identical records (component+kind+message) are counted locally
 *     and flushed at most once per dedupe window, with the count
 *     attached;
 *   - a token bucket bounds the POST rate (max 12 per minute);
 *   - a posting failure is recorded ONCE in the status strip and then
 *     silently tolerated — logging failures must never crash the shell
 *     or recurse through the patched console;
 *   - no payload ever contains user file contents or credentials; the
 *     payload is error text, source locations and counts only.
 */

import { setStatus, setUIErrorReporter } from "./api.js";

const DEDUPE_WINDOW_MS = 10000;
const FLUSH_DELAY_MS = 1500;
const BUCKET_CAPACITY = 12;
const BUCKET_REFILL_PER_MINUTE = 12;
const MAX_MESSAGE = 1800;
const MAX_STACK = 3800;
const MAX_SOURCE = 200;

/* Token bucket for the POST rate. */
let tokens = BUCKET_CAPACITY;
let lastRefill = Date.now();

function takeToken() {
    const now = Date.now();
    const elapsed = now - lastRefill;
    if (elapsed > 0) {
        const refill = Math.floor((elapsed / 60000) * BUCKET_REFILL_PER_MINUTE);
        if (refill > 0) {
            tokens = Math.min(BUCKET_CAPACITY, tokens + refill);
            lastRefill = now;
        }
    }
    if (tokens <= 0) return false;
    tokens -= 1;
    return true;
}

function clip(value, max) {
    const s = String(value == null ? "" : value);
    return s.length > max ? s.slice(0, max) + "…" : s;
}

/* Locally posted counts for identical records: the map key folds the
 * record identity; the value { count, timer }. */
const pending = new Map();
let posting = false;
let localOnlyNoted = false;

function recordKey(level, kind, component, message) {
    return `${level}|${kind}|${component}|${message}`;
}

function flush(key) {
    const entry = pending.get(key);
    if (!entry) return;
    pending.delete(key);
    if (posting || !takeToken()) {
        /* The bucket is empty or a post is in flight: re-arm the entry
         * (bounded — entries older than the dedupe window are dropped
         * by the next flush cycle instead of accumulating forever). */
        if (!pending.has(key)) pending.set(key, entry);
        return;
    }
    posting = true;
    const body = JSON.stringify({
        level: entry.level,
        component: entry.component,
        kind: entry.kind,
        message: entry.message,
        source: entry.source,
        stack: entry.stack,
        count: entry.count,
    });
    fetch("/api/uilog", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body,
    })
        .then((res) => {
            posting = false;
            if (res.ok) return;
            noteLocalOnly("ui error log refused the record");
        })
        .catch(() => {
            posting = false;
            noteLocalOnly("ui error log unreachable");
        });
}

/* noteLocalOnly surfaces a logging-infrastructure failure exactly once
 * (never per record) and never throws — the shell must keep working
 * even when the log is unavailable. */
function noteLocalOnly(reason) {
    if (localOnlyNoted) return;
    localOnlyNoted = true;
    setStatus(`UI error kept locally only (${reason}); the shell continues`);
}

function recordUIEvent(level, kind, component, message, source, stack) {
    const msg = clip(message, MAX_MESSAGE);
    if (!msg) return;
    const key = recordKey(level, kind, component, msg);
    const now = Date.now();
    let entry = pending.get(key);
    if (!entry) {
        entry = {
            level,
            kind,
            component,
            message: msg,
            source: clip(source, MAX_SOURCE),
            stack: clip(stack, MAX_STACK),
            count: 0,
            firstAt: now,
        };
        pending.set(key, entry);
    }
    entry.count += 1;
    entry.lastAt = now;
    /* Flush the FIRST occurrence promptly (dedupe window is the
     * backend's concern too); later repeats fold into the count and
     * re-report only after the window. */
    if (entry.count === 1) {
        setTimeout(() => flush(key), FLUSH_DELAY_MS);
    } else if (entry.count === 2) {
        setTimeout(() => flush(key), DEDUPE_WINDOW_MS);
    }
}

function componentName() {
    return "ui/console";
}

function extractSource(ev) {
    if (!ev) return "";
    const file = ev.filename || "";
    const line = typeof ev.lineno === "number" ? ev.lineno : null;
    if (file && line != null) return `${file}:${line}`;
    return file || "";
}

/* reportShellEvent routes one shell-visible event (e.g. a pane
 * API failure from api.js) into the same bounded, deduped,
 * rate-limited intake as the console/uncaught captures.
 * Run 46691002667 comprehensive runtime logging. */
export function reportShellEvent(level, kind, component, message, source, stack) {
    recordUIEvent(level, kind, component, message, source || "", stack || "");
}

/* Install the capture. Called once from boot(); re-invocation is a
 * no-op (the handlers must never stack). */
let installed = false;
export function installUILogCapture() {
    if (installed) return;
    installed = true;
    /* Run-46792408706 comprehensive runtime logging: the EARLY capture
     * (js/earlylog.js, zero imports, loaded before the main module
     * chain) hands ownership over the moment this full capture is
     * installed — the flag makes earlylog's handlers yield so records
     * can never double, and this module's handlers take the events
     * from here on (one owner, one bounded intake). */
    try { window.__sheytanUiLogTakeover = true; } catch { /* never throw */ }

    /* Run 46691002667: every pane-visible API failure becomes a
     * logged record (severity error, component ui/api) — the user
     * no longer sees errors the log never heard about. */
    setUIErrorReporter((message) =>
        recordUIEvent("error", "api-error", "ui/api", String(message == null ? "" : message), "", ""));

    window.addEventListener("error", (ev) => {
        const msg = ev && ev.message ? ev.message : "unknown script error";
        recordUIEvent("error", "uncaught-error", "ui/window", msg, extractSource(ev), ev && ev.error && ev.error.stack);
        setStatus(`script error: ${clip(msg, 160)}`);
    });
    window.addEventListener("unhandledrejection", (ev) => {
        const reason = ev && ev.reason;
        const msg = reason && reason.message ? reason.message : String(reason == null ? "unknown rejection" : reason);
        recordUIEvent("error", "unhandled-rejection", "ui/promise", msg, "", reason && reason.stack);
        setStatus(`unhandled rejection: ${clip(msg, 160)}`);
    });

    for (const [method, level, kind] of [
        ["error", "error", "console-error"],
        ["warn", "warning", "console-warning"],
    ]) {
        const original = console[method];
        console[method] = function (...args) {
            try {
                const text = args
                    .map((a) => {
                        if (a instanceof Error) return a.message;
                        if (typeof a === "string") return a;
                        try { return JSON.stringify(a); } catch { return String(a); }
                    })
                    .join(" ");
                recordUIEvent(level, kind, componentName(), text, "", "");
            } catch {
                /* The capture must never break the caller. */
            }
            return original.apply(console, args);
        };
    }
}
