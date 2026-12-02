/*
 * runtime.js — the Diagnostics pane's on-demand runtime surfaces
 * (run 46188188887): live performance sampling and the bounded live
 * log tail.
 *
 * Both surfaces are USER-TRIGGERED reads of real state; nothing here
 * polls or samples in the background. Performance numbers come from
 * internal/perfmon (process CPU time deltas, runtime.MemStats,
 * goroutine/OS-thread counts); the log tail reads the LIVE app log
 * file with hard bounds — the in-app proof that log collection runs.
 */

import { fetchJSON } from "./api.js";
import { $, setText, renderKV } from "./dom.js";

function fmtBytes(n) {
    if (typeof n !== "number" || !isFinite(n)) return "unknown";
    if (n >= 1024 * 1024) return (n / (1024 * 1024)).toFixed(1) + " MiB";
    if (n >= 1024) return (n / 1024).toFixed(1) + " KiB";
    return n + " B";
}

export async function samplePerformance() {
    const chip = $("perf-state");
    if (chip) {
        chip.textContent = "sampling…";
        chip.dataset.state = "pending";
    }
    try {
        const s = await fetchJSON("/api/performance");
        const cpu = s.cpuPercent != null
            ? `${Number(s.cpuPercent).toFixed(1)}% of one core (over ${Number(s.sampleWindowSeconds || 0).toFixed(1)} s window)`
            : (s.cpuNote || "baseline sample — sample again for a real delta");
        renderKV($("perf-kv"), [
            ["CPU (this process)", cpu],
            ["CPU time total", s.cpuMillisTotal != null ? `${(Number(s.cpuMillisTotal) / 1000).toFixed(2)} s` : "unknown"],
            ["CPU time source", s.cpuSource || "unavailable"],
            ["Uptime", `${Number(s.uptimeSeconds || 0).toFixed(1)} s (${s.uptimeSource || "unknown anchor"})`],
            ["Go heap (live)", fmtBytes(s.heapAllocBytes)],
            ["Go heap (sys)", fmtBytes(s.heapSysBytes)],
            ["Runtime memory", fmtBytes(s.sysBytes)],
            ["Goroutines", String(s.goroutines ?? "unknown")],
            ["OS threads", String(s.osThreads ?? "unknown")],
            ["GOMAXPROCS", String(s.gomaxprocs ?? "unknown")],
            ["GC cycles", String(s.numGC ?? "unknown")],
            ["GC pause avg", s.gcPauseNsAvg ? `${(Number(s.gcPauseNsAvg) / 1e6).toFixed(2)} ms` : "(no cycles yet)"],
        ]);
        if (chip) {
            chip.textContent = s.cpuPercent != null ? "sampled (delta)" : "baseline sample taken";
            chip.dataset.state = "ok";
        }
    } catch (err) {
        if (chip) {
            chip.textContent = "sampling failed";
            chip.dataset.state = "error";
            setText($("perf-kv"), "");
        }
        const kv = $("perf-kv");
        if (kv) {
            kv.innerHTML = "";
            const row = document.createElement("div");
            row.textContent = `Performance sample failed: ${err.message}`;
            kv.appendChild(row);
        }
    }
}

export async function refreshLogTail() {
    const chip = $("logtail-state");
    if (chip) {
        chip.textContent = "reading…";
        chip.dataset.state = "pending";
    }
    try {
        const d = await fetchJSON("/api/diagnostics/log-tail");
        renderLogTail(d.lines || "");
        if (chip) {
            chip.textContent = d.state || "unknown";
            chip.dataset.state = d.state === "live" ? "ok" : "error";
        }
        const view = $("logtail-view");
        if (view && d.state === "unavailable") {
            view.textContent = d.note || "";
        }
    } catch (err) {
        if (chip) {
            chip.textContent = "read failed";
            chip.dataset.state = "error";
        }
        setText($("logtail-view"), `Log tail failed: ${err.message}`);
    }
}

/* renderLogTail paints the bounded tail with per-line severity
 * classes (run 46691002667 task 1: the log must be READABLE — a
 * wall of identical text hides the one ERROR that matters). Every
 * line lands as textContent: log content can never inject markup. */
function renderLogTail(text) {
    const view = $("logtail-view");
    if (!view) return;
    view.textContent = "";
    for (const line of String(text).split("\n")) {
        const row = document.createElement("div");
        row.className = "logline";
        if (/level=ERROR/.test(line)) row.classList.add("logline-error");
        else if (/level=WARN/.test(line)) row.classList.add("logline-warn");
        row.textContent = line;
        view.appendChild(row);
    }
}

export function wireRuntimeSurfaces() {
    const perf = $("cmd-perf-sample");
    if (perf) perf.addEventListener("click", samplePerformance);
    const tail = $("cmd-logtail");
    if (tail) tail.addEventListener("click", refreshLogTail);
}
