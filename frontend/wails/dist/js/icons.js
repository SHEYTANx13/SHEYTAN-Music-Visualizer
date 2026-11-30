/*
 * icons.js — the per-destination SVG icon set of the tab strip
 * (run 46255704023 task: "add icons for each section").
 *
 * One inline stroke icon per destination, drawn with currentColor so
 * every tab state (idle/hover/active/unavailable) colors it for free.
 * The icons are decorative: the accessible name comes from the tab's
 * text label, so each <svg> is aria-hidden.
 */

const P = {
    home: [
        "M3 10.5 12 3l9 7.5",
        "M5 9.5V21h14V9.5",
        "M10 21v-6h4v6",
    ],
    studio: [
        "M4 4h7v16H4z",
        "M15 5h5M15 9h5M15 13h5M15 17h5",
        "M6.5 8.5v7M9.5 8.5v7",
    ],
    worlds: [
        "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18Z",
        "M3 12h18",
        "M12 3c2.5 2.4 3.8 5.4 3.8 9S14.5 18.6 12 21c-2.5-2.4-3.8-5.4-3.8-9S9.5 5.4 12 3Z",
    ],
    // Run 46404135604: the Mesh tab icon — a wireframe triangle mesh
    // (three nodes, their connecting edges), decorative like the rest.
    mesh: [
        "M4 18L12 4l8 14H4Z",
        "M4 18l8-5 8 5",
        "M12 4v9",
    ],
    templates: [
        "M4 4h16v5H4z",
        "M4 13h7v7H4z",
        "M14 13h6v7h-6z",
        "M4 11h16",
    ],
    library: [
        "M5 4v16",
        "M9 4v16",
        "M13 5.5l5.5 14.2",
        "M12.2 5.2l5.6 14.4",
    ],
    songdna: [
        "M4 19V5",
        "M4 19h16",
        "M7 15v-4M11 15V8M15 15v-6M19 15v-2",
    ],
    export: [
        "M12 15V3",
        "M8 7l4-4 4 4",
        "M4 13v6a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-6",
    ],
    requirements: [
        "M12 3a4 4 0 0 1 4 4c0 3-2 4-2 6h-4c0-2-2-3-2-6a4 4 0 0 1 4-4Z",
        "M10 16h4",
        "M10.5 19h3",
    ],
    downloads: [
        "M12 3v12",
        "M8 11l4 4 4-4",
        "M4 19h16",
    ],
    "system-files": [
        "M3 6a2 2 0 0 1 2-2h4l2 3h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6Z",
        "M3 11h18",
    ],
    settings: [
        "M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6Z",
        "M12 2.8l1.2 2.6 2.8-.7 0.7 2.8 2.6 1.2-1.7 2.3 1.7 2.3-2.6 1.2-.7 2.8-2.8-.7L12 21.2l-1.2-2.6-2.8.7-.7-2.8-2.6-1.2 1.7-2.3-1.7-2.3 2.6-1.2.7-2.8 2.8.7L12 2.8Z",
    ],
    diagnostics: [
        "M4 6h16v12H4z",
        "M7 14l2.5-4 2 3 1.5-2 2 3h2",
        "M15 8h2",
    ],
};

export function iconSVG(destID) {
    const strokes = P[String(destID)] || P.home;
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("width", "18");
    svg.setAttribute("height", "18");
    svg.setAttribute("fill", "none");
    svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", "1.7");
    svg.setAttribute("stroke-linecap", "round");
    svg.setAttribute("stroke-linejoin", "round");
    svg.setAttribute("aria-hidden", "true");
    svg.classList.add("tab-icon");
    for (const d of strokes) {
        const path = document.createElementNS(ns, "path");
        path.setAttribute("d", d);
        svg.appendChild(path);
    }
    return svg;
}
