/*
 * state.js — the shared client state of the SHEYTAN web shell.
 *
 * One module-owned store; every pane module reads from it after its
 * loader resolved. No cross-module mutable exports beyond this object.
 */

export const state = {
    destinations: [],
    /* Run 46691002667 task 2: the ACTIVE destination survives every
     * re-render of the tab strip (loadAll/recovery). Previously the
     * strip was wiped and rebuilt, the active marker was lost, and the
     * user was silently thrown back to the first (home) tab — the
     * "redirected to the main tab" complaint. */
    activeDest: null,
    commands: null,
    settings: null,
    presets: [],
    transport: null,
    build: null,
    library: null,
    media: null,
    dna: null,
    worlds: null,
    mesh: null,
    assets: null,
    exportJob: null,
};
