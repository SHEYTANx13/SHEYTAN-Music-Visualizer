/*
 * earlylog.js — the PRE-MODULE early error capture of the SHEYTAN web
 * shell (run-46792408706 comprehensive runtime logging, §4 frontend
 * coverage: "Frontend errors during startup and module initialization"
 * and "Failed frontend resource loading").
 *
 * WHY THIS EXISTS: js/uilog.js installs the full, bounded capture from
 * boot.js's import chain. If ANY module in that chain fails to parse,
 * fails to load or throws at module-evaluation time, uilog.js never
 * runs and the failure was invisible to the app runtime log. This
 * module deliberately has ZERO imports so it evaluates before the
 * main entry and can report exactly those early failures.
 *
 * What is captured here (until uilog.js takes over):
 *   - uncaught exceptions (window "error" events);
 *   - failed resource loads (capture-phase "error" events whose target
 *     is a SCRIPT/LINK/IMG element — bubble-phase listeners never see
 *     those);
 *   - unhandled promise rejections;
 *   - console.error / console.warn output.
 *
 * Discipline (identical contract to service_uilog.go's intake):
 *   - messages/stacks/sources are truncated before posting;
 *   - a token bucket bounds the POST rate;
 *   - a posting failure is swallowed ONCE and the module goes
 *     local-only — logging failures must never crash the shell or
 *     recurse through the patched console;
 *   - no payload ever contains file contents or credentials.
 *
 * TAKEOVER: installUILogCapture() (js/uilog.js) sets
 * window.__sheytanUiLogTakeover = true BEFORE wiring its own
 * listeners; from that moment this module's handlers still run but
 * only yield (no double records, no lost records — uilog owns
 * capture). The flag check happens inside every handler so the
 * takeover is safe even if uilog loads late or never.
 */

(function () {
    "use strict";

    if (window.__sheytanEarlyLogActive) return; // never stack (HMR/re-injection)
    window.__sheytanEarlyLogActive = true;

    var MAX_MESSAGE = 1800;
    var MAX_STACK = 3800;
    var MAX_SOURCE = 200;
    var BUCKET_CAPACITY = 8;
    var BUCKET_REFILL_PER_MINUTE = 8;

    var tokens = BUCKET_CAPACITY;
    var lastRefill = Date.now();
    var localOnlyNoted = false;
    var lastKey = "";
    var lastKeyAt = 0;

    function takeToken() {
        var now = Date.now();
        if (now - lastRefill > 0) {
            var refill = Math.floor(((now - lastRefill) / 60000) * BUCKET_REFILL_PER_MINUTE);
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
        var s = value == null ? "" : String(value);
        return s.length > max ? s.slice(0, max) + "…" : s;
    }

    function post(level, kind, component, message, source, stack) {
        var msg = clip(message, MAX_MESSAGE);
        if (!msg) return;
        var takeover = !!window.__sheytanUiLogTakeover;
        if (takeover) return; // uilog.js owns capture from here on
        var now = Date.now();
        // Minimal early dedupe: identical records within 2 s collapse.
        var key = level + "|" + kind + "|" + msg;
        if (key === lastKey && now - lastKeyAt < 2000) return;
        lastKey = key;
        lastKeyAt = now;
        if (posting || !takeToken()) return;
        posting = true;
        fetch("/api/uilog", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                level: level,
                component: component,
                kind: kind,
                message: msg,
                source: clip(source, MAX_SOURCE),
                stack: clip(stack, MAX_STACK),
                count: 1,
            }),
        }).then(function (res) {
            posting = false;
            if (!res.ok) noteLocalOnly("early log refused the record");
        }).catch(function () {
            posting = false;
            noteLocalOnly("early log unreachable");
        });
    }

    var posting = false;

    function noteLocalOnly(reason) {
        if (localOnlyNoted) return;
        localOnlyNoted = true;
        try { if (window.console && console.warn) console.warn("earlylog: " + reason); } catch (e) { /* never throw */ }
    }

    function isErrorEventAResourceLoad(ev) {
        // Resource-load errors fire ON the element during the capture
        // phase and carry no meaningful ev.message; the target tells
        // the truth. bubble-phase listeners (uilog.js) do NOT see them.
        if (!ev || !ev.target || ev.target === window) return false;
        var tag = ev.target.tagName;
        return tag === "SCRIPT" || tag === "LINK" || tag === "IMG" ||
            tag === "AUDIO" || tag === "VIDEO" || tag === "SOURCE";
    }

    window.addEventListener("error", function (ev) {
        try {
            if (isErrorEventAResourceLoad(ev)) {
                var el = ev.target;
                var url = el && (el.src || el.href) || "";
                post("error", "resource-error", "ui/resource",
                    "resource failed to load: " + (el.tagName || "element") + " " + clip(url, 300),
                    "", "");
                return;
            }
            var msg = ev && ev.message ? ev.message : "unknown early script error";
            var src = ev && ev.filename ? ev.filename + (typeof ev.lineno === "number" ? ":" + ev.lineno : "") : "";
            post("error", "uncaught-error", "ui/window", msg, src, ev && ev.error && ev.error.stack);
        } catch (e) { /* never throw from a handler */ }
    }, true);

    window.addEventListener("unhandledrejection", function (ev) {
        try {
            var reason = ev && ev.reason;
            var msg = reason && reason.message ? reason.message : String(reason == null ? "unknown early rejection" : reason);
            post("error", "unhandled-rejection", "ui/promise", msg, "", reason && reason.stack);
        } catch (e) { /* never throw from a handler */ }
    });

    ["error", "warn"].forEach(function (method) {
        if (!window.console || typeof console[method] !== "function") return;
        var original = console[method];
        console[method] = function () {
            try {
                var text = Array.prototype.map.call(arguments, function (a) {
                    if (a instanceof Error) return a.message;
                    if (typeof a === "string") return a;
                    try { return JSON.stringify(a); } catch (e) { return String(a); }
                }).join(" ");
                post(method === "error" ? "error" : "warning",
                    method === "error" ? "console-error" : "console-warning",
                    "ui/console", text, "", "");
            } catch (e) { /* never break the caller */ }
            return original.apply(console, arguments);
        };
    });
})();
