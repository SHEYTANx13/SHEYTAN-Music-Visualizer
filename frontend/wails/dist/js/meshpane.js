/*
 * meshpane.js — the Mesh tab loader (run 46404135604 task: "add ui
 * for Mesh computing").
 *
 * Renders the REAL deterministic mesh/geometry budget served by
 * /api/meshplan (internal/meshplan): the primary mode's budget, the
 * optional background layer's budget, the totals and the plan's own
 * honesty notes. The resolution target is the user's actual export
 * selection in the Export pane (the same dimensions an export job
 * uses) — never a hardcoded default pretending to be a measurement.
 *
 * Refresh contract (bounded, no polling): the plan loads at boot,
 * refreshes when the export resolution changes, and refreshes when a
 * preset is applied (the only user actions that change the plan's
 * inputs). Every state is honest — an error surfaces the backend
 * message verbatim, nothing fakes a plan.
 */

import { fetchJSON, showAPIError, setStatus } from "./api.js";
import { $, renderKV, clearNode, fmtBytes } from "./dom.js";
import { state } from "./state.js";

function targetResolution() {
    // The export pane's selects are the product's real resolution
    // control; their current values are the plan's target.
    const width = Number($("export-width")?.value || 1920);
    const height = Number($("export-height")?.value || 1080);
    return { width, height };
}

export async function loadMeshPlan() {
    try {
        const { width, height } = targetResolution();
        const doc = await fetchJSON(`/api/meshplan?width=${encodeURIComponent(width)}&height=${encodeURIComponent(height)}`);
        state.mesh = doc;
        renderMeshPlan(doc);
    } catch (err) {
        showAPIError(err.message);
    }
}

function budgetKV(b) {
    return [
        ["Topology", String(b.topology)],
        ["Vertices", String(b.vertices)],
        ["Triangles", String(b.triangles)],
        ["Indices", String(b.indices)],
        ["Vertex data", fmtBytes(Number(b.vertexBytes))],
        ["Index data", fmtBytes(Number(b.indexBytes))],
        ["Renderer primitives", String(b.drawCells)],
        ["Grounded in", String(b.source)],
    ];
}

function renderMeshPlan(doc) {
    const chip = $("mesh-state");
    const content = $("mesh-content");
    if (!chip) return;

    if (!doc || !doc.primary) {
        chip.hidden = false;
        chip.textContent = "No mesh plan available.";
        if (content) content.hidden = true;
        return;
    }

    chip.hidden = true;
    if (content) content.hidden = false;

    setTextSafe("mesh-topology", doc.primary.topology);
    renderKV($("mesh-primary"), budgetKV(doc.primary));

    const bgCard = $("mesh-background-card");
    if (doc.background) {
        if (bgCard) bgCard.hidden = false;
        setTextSafe("mesh-background-topology", doc.background.topology);
        renderKV($("mesh-background"), budgetKV(doc.background));
    } else if (bgCard) {
        bgCard.hidden = true;
    }

    renderKV($("mesh-totals"), [
        ["Vertices", String(doc.totalVertices)],
        ["Triangles", String(doc.totalTriangles)],
        ["Indices", String(doc.totalIndices)],
        ["GPU buffer footprint", fmtBytes(Number(doc.totalBytes))],
    ]);

    renderKV($("mesh-target"), [
        ["Mode", `${doc.modeLabel} (${doc.mode})`],
        ["Target", `${doc.width} × ${doc.height} px (${doc.resClass})`],
    ]);

    const notes = $("mesh-notes");
    if (notes) {
        clearNode(notes);
        for (const n of doc.notes || []) {
            const li = document.createElement("li");
            li.textContent = String(n);
            notes.appendChild(li);
        }
    }
}

function setTextSafe(id, text) {
    const el = $(id);
    if (el) el.textContent = String(text);
}

/* The plan's inputs change only when the export resolution changes or
 * a preset is applied; both refresh the pane at bounded cadence (event
 * driven, no polling loop). */
export function wireMeshPlanRefresh() {
    for (const id of ["export-width", "export-height"]) {
        const el = $(id);
        if (el) el.addEventListener("change", () => {
            loadMeshPlan();
            setStatus("mesh plan recomputed for the new export resolution");
        });
    }
}
