/*
 * assets.js — the user's own graphic assets (run 46188188887).
 *
 * The Library pane's "Your assets" card lists the REAL stored assets
 * (metadata + preview through /api/assets/raw?id=, a validated ID —
 * never a path). Import and delete run through the canonical command
 * surface: the file is chosen through the native dialog and consumed
 * inside Go; the web layer only ever sees asset IDs and metadata.
 */

import { fetchJSON, postCommand, setStatus } from "./api.js";
import { $, clearNode, setText } from "./dom.js";
import { state } from "./state.js";

export async function loadAssets() {
    const doc = await fetchJSON("/api/assets");
    state.assets = doc;
    setText($("assets-bg-note"), doc.note || "");
    const list = $("asset-list");
    if (!list) return;
    clearNode(list);
    const assets = Array.isArray(doc.assets) ? doc.assets : [];
    if (doc.state === "error") {
        setText($("assets-note"), doc.note || "The asset store is unavailable.");
        return;
    }
    if (assets.length === 0) {
        setText($("assets-note"),
            "No assets yet. Add a PNG, JPEG, GIF or WebP file — the app stores a validated copy (max 12 MiB, max 8192px on either axis) and keeps it across sessions.");
        return;
    }
    setText($("assets-note"), "");
    for (const a of assets) {
        const li = document.createElement("li");
        li.className = "asset-item";

        const img = document.createElement("img");
        img.className = "asset-thumb";
        img.alt = `Preview of ${a.id}`;
        img.loading = "lazy";
        img.src = `/api/assets/raw?id=${encodeURIComponent(a.id)}`;

        const meta = document.createElement("div");
        meta.className = "asset-meta";
        const dims = a.width && a.height ? `${a.width}×${a.height}` : "dimensions unknown";
        meta.innerHTML = "";
        const nameEl = document.createElement("span");
        nameEl.className = "asset-name";
        nameEl.textContent = a.id;
        const dimEl = document.createElement("span");
        dimEl.className = "asset-dims";
        dimEl.textContent = `${a.format || "image"} · ${dims} · ${a.bytes} bytes`;
        meta.append(nameEl, dimEl);

        const actions = document.createElement("div");
        actions.className = "asset-actions";

        const useBtn = document.createElement("button");
        useBtn.type = "button";
        useBtn.className = "btn btn-small";
        useBtn.textContent = "Use as background";
        useBtn.setAttribute("aria-label", `Use asset ${a.id} as the visualizer background image`);
        useBtn.addEventListener("click", async () => {
            useBtn.disabled = true;
            try {
                await postCommand("assets.background.set", { id: a.id });
                await loadAssets();
                setStatus(`background image set: ${a.id}`);
            } catch (err) {
                setText($("assets-bg-note"), `Could not set the background: ${err.message}`);
                useBtn.disabled = false;
            }
        });

        const delBtn = document.createElement("button");
        delBtn.type = "button";
        delBtn.className = "btn btn-small btn-danger";
        delBtn.textContent = "Delete";
        delBtn.setAttribute("aria-label", `Delete asset ${a.id}`);
        delBtn.addEventListener("click", async () => {
            delBtn.disabled = true;
            try {
                await postCommand("assets.delete", { id: a.id });
                await loadAssets();
                setStatus(`asset deleted: ${a.id}`);
            } catch (err) {
                setText($("assets-bg-note"), `Could not delete: ${err.message}`);
                delBtn.disabled = false;
            }
        });

        actions.append(useBtn, delBtn);
        li.append(img, meta, actions);
        list.appendChild(li);
    }
}

export function wireAssets() {
    const imp = $("cmd-asset-import");
    if (imp) {
        imp.addEventListener("click", async () => {
            imp.disabled = true;
            try {
                await postCommand("assets.import", {});
                await loadAssets();
            } catch (err) {
                setText($("assets-bg-note"), `Import failed: ${err.message}`);
            } finally {
                imp.disabled = false;
            }
        });
    }
    const clr = $("cmd-asset-clear-bg");
    if (clr) {
        clr.addEventListener("click", async () => {
            clr.disabled = true;
            try {
                await postCommand("assets.background.clear", {});
                await loadAssets();
                setStatus("background image cleared");
            } catch (err) {
                setText($("assets-bg-note"), `Could not clear: ${err.message}`);
            } finally {
                clr.disabled = false;
            }
        });
    }
}
