## 2026-12-19 (run 50245688224 repair + Stage 2 slice) — package-status-record ROOT CAUSE, CodeQL zip-slip hardening, android no-cgo playback split, `internal/timeline` + `internal/modulation`

- **package-status-record (build-windows) root cause FIXED** (reproduced
  locally, exit 2 with seven "required flag ... is empty or unset" lines):
  the run-48156893106 pure-Go port (commit 5df586c) changed the invocation
  from `python3 <script.py> --flags` to `write-package-status.exe --flags`
  but left the legacy script-path element inside `$statusArgs` as the FIRST
  argument. Go's flag package stops parsing at the first non-flag
  argument, so every required flag stayed unparsed and the writer exited 2
  on every run that actually produced the ZIP (the bash caller in
  build-linux.sh never carried the positional, which is why build-linux
  stayed green while build-windows failed). `build-windows.ps1` now passes
  FLAGS ONLY; the writer itself rejects unexpected positional arguments
  with a named contract error (regression-tested both ways).
- **CodeQL CWE-22 zip-slip (`scripts/ci/zipinspect/main.go`)**: the extract
  path validated entry names with a custom guard only and joined `f.Name`
  straight into `os.OpenFile`. The name layer now rejects NUL bytes,
  Windows drive prefixes / ADS colons, any ".." substring plus the
  ToSlash segment check, and non-regular (symlink/device) entries; the
  extract path additionally resolves `absBase` once and verifies
  `strings.HasPrefix(absTarget, absBase+os.PathSeparator)` for EVERY
  entry before a byte is written (the CodeQL-recognized containment
  pattern). Regression vectors: `../sneaky-file`, `..\sneaky-file`,
  `/etc/passwd`, `C:\evil`, `dir/../../escape` all fail closed with
  nothing materialized outside the destination.
- **Android `CGO_ENABLED=0` cross-compile FIXED (NEXT-002 of the
  run-50205916930 ledger)**: upstream oto/v3 v3.5.1 drives Android audio
  through the cgo oboe bindings, so the unconditional oto import broke
  `CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -tags
  "purego,nofakecgo" ./cmd/app-wails` (`oboe.Play/Suspend/Resume
  undefined` — reproduced). The speaker driver is now build-tag split:
  `output_oto.go` (`!android || cgo`) keeps REAL oto/v3 playback on
  Windows/Linux/macOS/NDK Android; `output_oto_nocgo.go` (`android &&
  !cgo`) returns the typed `playback.ErrAudioOutputUnavailableWithoutCGO`
  and the studio falls back to SilentOutput with the honest reason.
  `Transport.Clock` detects real-device output through a same-package
  marker instead of the concrete type. Decoding, DSP, Song DNA,
  rendering and export stay fully functional on the pure-Go android
  lane; the exact acceptance command now exits 0.
- **Stage 2 clean-structure slice delivered**: NEW `internal/timeline`
  (immutable per-track `TrackTimeline`: pre-computed DSP frames +
  hop-grid beat phase + structural sections + parsed .lrc/.srt cues +
  Song DNA; deterministic `SampleAt`, `FramesIn` clip slicing for
  multi-aspect batch exports without re-decoding audio) and NEW
  `internal/modulation` (Noise Gate -> AGC -> asymmetric envelope ->
  response curve chain, validated Modulation Matrix routing the nine
  audio sources to the five visual targets, one typed
  `RenderFrameUniforms` contract shared identically by GPU and CPU).
  `internal/archtest` gains `TestCoreDataFlowChain` enforcing the
  audio -> dsp -> songdna -> timeline -> modulation ->
  render/visualizer -> export DAG (no pipeline inversion, documented
  same-stage/forward exceptions only).
- **Exec bits restored (again)**: the faf47d2 push landed without the
  requested `git add --chmod=+x`, so all 32 tracked `.sh` files were 644
  on main and `test-package-gates` P12-M2 failed honestly. The worktree
  and the source ZIP carry 100755 again; the NEXT push must include the
  mode changes.

## 2026-12-18 (run 50205916930 repair) — sheytan_nogpu REMOVED: the full GoGPU stack links into every build; three hosted gates repaired; pure-Go fixture completion (NEXT-002)

- **`sheytan_nogpu` is gone repo-wide** (30 files): `gpu_unlinked.go` deleted;
  `internal/render/gpu.go` + its six GPU test files are unconditional;
  `cmd/app-wails` + `internal/transport/wails/app.go` guarded by `purego` only.
  The GoGPU renderer (`gogpu/wgpu v0.35.12`, hardware priority Vulkan → Metal →
  DX12 → GL, pure-Go software backend, honest CPU fallback) is now COMPILED AND
  LINKED into every shipped profile.
- **Link-profile resolution (the reason `sheytan_nogpu` existed)**: goffi and
  ebitengine/purego both ship `internal/fakecgo` and cannot link into one
  CGO_ENABLED=0 binary (`duplicated definition of symbol _cgo_init`,
  go-webgpu/goffi#22 — reproduced). The upstream `-tags nofakecgo` resolution
  drops goffi's copy and reuses purego's cgo runtime. New canonical profiles,
  all verified on go1.27.5 linux/amd64:
  - PRODUCT builds: `CGO_ENABLED=0 go build -tags "purego,nofakecgo" ./cmd/app-wails`
    — goffi's dynamic loader stays ACTIVE, so hardware backends can load real
    drivers at runtime (Vulkan/DX12/Metal/GLES).
  - CGO verification lanes: `-tags "goffi_static,purego"` (the dynamic goffi
    path fails inside CGO binaries with "unhandled relocation ... (SDYNIMPORT)"
    — re-reproduced; goffi_static disables dlopen upstream (ErrStaticBuild), so
    those lanes fall back honestly to software/CPU at runtime).
  - `internal/render/cgoruntime_provider.go` (NEW) pins the nofakecgo
    provider contract for every test binary that links the renderer;
    `ebitengine/purego v0.11.3` promoted indirect → direct in go.mod.
- **go-mod-tidy-verify (both OSes)**: the committed go.mod carried a stale
  `go.yaml.in/yaml/v3 v3.0.6 // indirect` with zero importers; `go mod tidy`
  applied, `go mod tidy -diff` clean, `go mod verify` all modules verified.
- **govulncheck (build-linux)**: ran tagless/CGO-mixed into wails v3.1.0's
  `linux_cgo.go` ("could not import C (no metadata for C)" + fakecgo pointer
  conversions). Now `CGO_ENABLED=0 govulncheck -tags "purego,nofakecgo" ./...`
  against the real production graph — exit 0, **No vulnerabilities found**.
- **package-status-record (build-windows)**: dependent-skip repair — when the
  package ZIP is missing/empty because an upstream gate failed, the gate
  records SKIPPED with the dependency reason instead of surfacing a second
  independent-looking failure beneath go-mod-tidy-verify (run 50205916930's
  exact shape). Fail-closed writer behavior for partial evidence unchanged.
- **NEXT-002 COMPLETE**: the six python heredocs in
  `scripts/ci/tests/test-ci-plumbing.sh` became pure-Go tool calls —
  `jsonfield --len` (new mode + tests) for the manifest/result JSON checks,
  `wfassert dag-structure` (NEW subcommand + tests, 36 assertions, same
  order/OK-BAD contract) for the B7-B13 DAG set, and the H33 parity block now
  executes the already-existing `wfassert manifest-env-parity`. `grep -c
  python3` = 0; the archtest zero-python gate widened to `scripts/ci/tests/`.
- **Exec bits (NEXT-003, owner item)**: all 32 tracked `.sh` files restored
  to mode 100755 in the delivered tree; the owner still lands them with
  `git add --chmod=+x` in their push commit.
- Docs: AGENTS.md commands re-verified for both profiles; agent.md,
  architecture.md, roadmap.md, DEPENDENCIES.md, readme.md updated in place;
  delve launch configs re-tagged. History entries above are preserved.
- Verified: gofmt clean; vet rc=0 (CGO lane); 61-package suite 0 FAIL on
  `CGO_ENABLED=0 -tags "purego,nofakecgo"` INCLUDING the real WGSL pipeline
  tests (`TestGPUPipelineRenderReadbackVerify`, `TestPaletteReachesGPUShader`
  — adapter → device → WGSL → render → submit → readback on the pure-Go
  software backend, reported as `software`, never hardware); race clean on
  touched packages; all fixture suites green; windows/amd64 + darwin/arm64
  cross-compiles OK; govulncheck exit 0. Android full-app cross-compile fails
  in upstream `ebitengine/oto/v3` (`oboe.Play` undefined) — proven identical
  on the base commit, pre-existing and unrelated (recorded as a NEXT item).

## 2026-12-18 (run 50138503001/50138503162 repair) — hosted-gate repair + pure-Go completion

- build.yml + codeql.yml: the collect jobs build their own host binaries
  (write-manifest was invoked but never built — exit 127, manifest
  missing, collector rc=2); build-android prebuilds validate-apk;
  analyze_go's vet/traced build use the production tag set
  goffi_static,purego,sheytan_nogpu (goffi_static alone needs
  gtk4/webkitgtk-6.0 -dev packages).
- build-linux.sh: GO_TAGS = production tag set; run_jsonfield defined
  inside the bash -c child that uses it.
- internal/mediatools: explicit xz dict cap 512 MiB (rotated BtbN pin
  compresses with 256 MiB; the 128 MiB default rejected the pinned
  archive on both desktop lanes).
- Pure-Go completion: gen_icon.py -> scripts/assets/gen_icon,
  expression_syntax_check.py -> scripts/ci/exprcheck,
  audit-gate-bodies.py -> scripts/ci/gatebodycheck; emergency-report.sh
  and forbid-bundled-media-tools.sh python blocks -> scripts/ci/
  emergencyemit + scripts/ci/zipinspect; zero .py files repo-wide; the
  archtest python gate is zero-exception for .py files and every
  CI-load-bearing script surface.
- The 600-line file-size budget + allowlist removed from archtest
  (task order); the DAG/toolkit/python gates stay.
- New fixture: scripts/ci/tests/test-workflow-ci-tools-contract.sh
  (build-vs-invoke + collector flag contract + manifest profiles).

# Changelog

## Run 48156893106 — rotated FFmpeg pin (BtbN autobuild-2026-12-10-15-30), dependency upgrades to latest stable (wgpu v0.35.12 ADR-083 migration), pure-Go CI tooling migration (8 Python tools removed, 8 Go tools added), fullscreen F11/Esc wiring, 2026 architecture gate (2026-12-17)

- **CI recovery — run 48156893106 failed BOTH desktop lanes** (build-linux on ubuntu-26.04 and
  build-windows) at the `media-tools-pinned-install` and `verify-extracted-path-with-spaces`
  gates: the pinned BtbN autobuild release `autobuild-2026-11-22-12-36` had been ROTATED AWAY
  upstream (dated autobuild releases are removed after a rolling window) and every pinned
  download 404'd. Fix: the pin was rotated to the newest existing release
  `autobuild-2026-12-10-15-30` (FFmpeg `n9.1-34-g0cad0744d7`) at all four synchronized sites
  (`scripts/ci/ensure-pinned-media-tools.sh`, `scripts/ci/MediaTools-Pinned.ps1`,
  `internal/mediatools/manifest.json`, `packaging/FFMPEG-TOOLS-PROVENANCE.md`), with the
  resolver contract fixture `scripts/ci/tests/Test-MediaToolsPinnedResolver.ps1` updated to the
  same identity. Verified locally on 2026-12-17: both pinned archives were downloaded and
  SHA-256-verified (linux `5f0ee55e…ff238`, windows `6cf03dd7…07102`), the Linux archive was
  extracted and the binary run (`ffmpeg version n9.1-34-g0cad0744d7-20261210`, GPL buildconf,
  `--enable-gpl --enable-version3`, no `--enable-nonfree`, libx264/libopenh264 present).
- **Dependency upgrades (go 1.27.5)**: toolchain `go1.27.4 → go1.27.5` (all setup-go lanes use
  `go-version-file: go.mod`, so one bump aligns every lane). Direct: `gogpu/wgpu v0.34.15 →
  v0.35.12`; `x/image v0.48.0 → v0.49.0`; `x/sys v0.50.0 → v0.51.0`. Indirect:
  `coder/websocket v1.8.16`, `go-webgpu/goffi v0.6.10`, `go-webgpu/webgpu v0.6.2`,
  `tphakala/simd v1.19.0`, `x/term v0.49.0`, `x/text v0.45.0`, `x/exp/shiny 2026-12-16` (which
  pulled `x/mobile 2026-12-02`). MVS notes recorded honestly: wgpu v0.35.12 requires
  `gputypes v0.9.3` (one patch above the v0.9.2 target), `gpucontext v0.32.3` and `naga v0.22.9`
  (one patch above the listed v0.32.1/v0.22.8 targets) — the direct wgpu target wins, the
  indirect values are the latest stable the graph admits.
- **wgpu v0.35.x ADR-083 migration** (`internal/render`): the `hal/allbackends` blank import is
  gone (v0.35 registers platform hardware backends plus the Pure-Go software backend by
  default); the software preference now selects the software backend EXPLICITLY through the
  `BackendsSoftware` instance mask (ForceFallbackAdapter alone no longer selects software);
  the Auto preference uses `BackendsAll` (hardware incl. GL, software deliberately excluded —
  a headless host yields no adapter instead of a mislabeled CPU path); tests import `wgputest`
  (registers the software backend in the test binary only) and the mask contract is locked by
  `TestExplicitBackendMaskContract` (Auto never software, Auto keeps GL, software only via
  explicit mask). Honest labeling preserved: software adapters carry BackendAPI "software" and
  DeviceClass "software".
- **Pure-Go CI tooling migration (Phase 3)**: eight Python tools removed and replaced by pure
  Go CLI packages with unit tests under `scripts/ci/<name>/` — observe_commit, validate-apk,
  validate-candidates, write-manifest, write-package-status, read_package_status (new: replaces
  the inline python3 JSON readers), jsonfield (new: replaces inline python3 field readers) —
  plus the retired dead tools `record-gate-result.py` and `gen_audit_ledger.py` (zero call
  sites). `sanitize_bytes.py` (the capture bootstrap fallback) was retired in favor of the
  canonical Go sanitizer (`cmd/cisanitize`) built on demand; the PowerShell chain
  (`Write-SanitizedChunk.ps1`/`Invoke-CapturedProcess.ps1`) follows the same Go-only chain.
  All workflow/build-script call sites were rewired to PREBUILT host binaries under
  `bin/ci-tools/` because `go run` swallows child exit codes (fail-closed rc contracts need
  exact passthrough); the publish-products job gained its own setup-go + prebuild step.
  Differential parity was proven for observe_commit and write-package-status (byte-identical
  and structurally identical output vs the former Python tools). The local fixture suites were
  updated to the new wiring and pass: test-package-status 20/20, test-ci-plumbing 22/22,
  test-sanitizer-portable 21/21, test-publish-beta-policy PASS, docs-consistency 5/5.
  Deferred honestly to the next run: `scripts/assets/gen_icon.py` (offline icon regeneration),
  `scripts/ci/tests/expression_syntax_check.py` and `scripts/ci/tests/audit-gate-bodies.py`
  (local fixture helpers; the hosted workflows invoke none of them).
- **Fullscreen wiring (roadmap item)**: `internal/fullscreen` is now attached to the Wails
  shell (`internal/transport/wails/fullscreen_wiring.go`): persisted intent restored at
  startup, F11 toggles through the controller, Escape exits observed fullscreen only, store at
  `config/window-state.json`. Covered by 4 fixtures (adapter mapping, key bindings,
  startup restore, nil safety) under both build profiles.
- **2026 architecture gate**: `internal/archtest/arch_boundaries_test.go` enforces the pure-Go
  tooling contract, the core→shell DAG direction (core packages never import the Wails
  transport or wails/v3), a 600-line file-size ratchet over .go/.js/.css/.html with a shrinking
  allowlist, and allowlist shrink-only semantics. Root `AGENTS.md` added (≤80 lines, fast
  commands + hard rules + canonical doc links).
- **Verification**: full suite 54 packages ok / 0 FAIL on the sandbox-canonical lane
  (`CGO_ENABLED=0 go test -tags "goffi_static,purego,sheytan_nogpu" -count=1 ./...`), race
  green on the touched packages (transport/wails, mediatools, archtest, all scripts/ci tools),
  gofmt clean tree, vet clean, Wails shell builds under `purego,sheytan_nogpu` (host +
  windows/amd64 + linux/arm64 + darwin/amd64 + darwin/arm64 cross-compiles). Hosted rerun NOT
  RUN (no push authorized).

## Run 47677074549 — publish gate made beta-optional with self-reporting evidence, dependency upgrades (gputypes v0.9.2, xz v0.5.18, CodeQL v4.39.5), per-generation variation seed, asset catalogue expansion (2026-12-08)

- **CI recovery — run 47677074549 (BETA #34) went RED with EVERY required gate green**:
  build-windows, build-linux, build-macos, build-android, collect-logs and final-verdict all
  succeeded and the run still failed because the very last job (publish-products) refused
  publication at its candidate re-validation step. Hosted raw logs are admin-gated; the
  repository's own evidence shows all four candidate artifacts existed at plausible sizes
  (12.64–20.09 MB) and every publisher download step succeeded, so the refusal came from the
  validator's content checks or the staging copies — the exact check is UNCONFIRMED from
  hosted evidence (recorded honestly; the fix below makes any future refusal self-reporting).
- **BETA-OPTIONAL PUBLICATION POLICY (the owner's exact task order: the last gate is optional
  for publish and must not redden the beta run)**: publication itself stays FAIL-CLOSED
  (invalid candidates are never staged, never renamed, never published as products), but the
  JOB's response to a refusal is now policy-driven by the new `scripts/ci/publish-gate.sh`:
  default (beta) records the truthful BLOCKED outcome (`::warning` annotation + step summary +
  durable `ci-logs/publish-revalidation.log` + a dedicated `publish-revalidation-attempt<N>`
  evidence artifact uploaded with `if: always()`), stages nothing, skips the four product
  uploads and the post-publication cleanup (candidates remain visible as evidence — the
  documented delta), and exits 0 so the beta run is not red. `PUBLISH_STRICT=1` (workflow
  repository variable) restores the fully fail-closed job for release runs. The re-validation
  output is tee'd from the first byte with the original exit code preserved through the
  pipeline. Deterministic fixtures: `scripts/ci/tests/test-publish-beta-policy.sh` (5 fixtures:
  beta+valid stages, beta+refused records BLOCKED and publishes nothing, strict+refused exits 1,
  build.yml shape wires the policy, negative control detects a mutated gate); the existing
  publication-contract, final-verdict-matrix, expression-syntax and verdict-expression fixtures
  stay green.
- **Dependency upgrades (exact task order)**: `github.com/gogpu/gputypes v0.9.1 → v0.9.2` and
  `github.com/ulikunitz/xz v0.5.17 → v0.5.18` via Go module tooling + `go mod tidy` (go.sum
  regenerated by the toolchain; the direct require list changed ONLY the two requested modules).
  xz v0.5.18's upstream resource-consumption fix changes small-cap decode behavior: an
  undersized-dictionary reader now rejects an oversized block AT READ TIME with an explicit
  "block dictionary size ... exceeds configured dictionary capacity" error instead of silently
  decoding. `TestXZDictCapBound` was updated to accept rejection at either boundary (never
  wrong data, never a silent accept) and a NEW `TestXZSmallCapRejectsOversizedBlock` locks the
  bounded rejection + its diagnostic contract. The production default reader (no explicit cap)
  still round-trips 64 MiB-dictionary streams (asserted). Malformed-archive and path-traversal
  fixtures unchanged and green.
- **CodeQL action upgrade**: `github/codeql-action/{init,analyze}` v4.39.4 → v4.39.5 at all four
  sites in `.github/workflows/codeql.yml`, pinned to the full SHA
  `915412ff23e8b7659517e607487dbeae018f2934` with `# v4.39.5` comments; no stale v4.39.4
  references remain in any active workflow.
- **Per-generation variation seed (mission §4)**: `mvplan.Plan` carries a persisted
  `variationSeed` (additive, `omitempty` for old projects); `mvplan.BuildWithVariation` mixes it
  into the plan seed once at build time (0 = exact pre-variation behavior, so old saved projects
  rebuild identically); `mvplan.NewVariationSeed` draws from `crypto/rand` with an explicit error
  path. The studio resolves the seed by policy — user-locked (creation settings) > persisted
  generation (reused verbatim so reopen/re-preview/re-export of the SAME generation is
  reproducible) > fresh crypto/rand for a NEW generation — and records the reason in the plan
  notes. `Studio.RegenerateWorldPlan` is the explicit variation action (fresh seed, same
  measured analysis, remark re-applied, persisted under the same canonical path, honest refusals
  for no-analysis and locked-seed states), exposed as the `worlds.plan.regenerate` command and
  wired as the Worlds-tab "New variation" button. Measured DSP facts (chapters, tempo, duration)
  are untouched by construction; randomness only moves RNG-owned creative decisions. Fixtures:
  5 mvplan tests (same-seed determinism, different-seed creative divergence incl. asset picks +
  DSP-fact invariance, seed-0 old-project compatibility, crypto/rand distinctness, long-track
  caps) + 5 studio tests (fresh draw, persisted reuse, locked override, regenerate end-to-end,
  refusals).
- **Asset catalogue expansion (mission §2, bounded)**: the authored procedural catalogue grows
  from 5 sigils/3 trees to 7 sigils/5 trees (`sigil/chain-star`, `sigil/veil-knot`,
  `tree/spire-of-ash`, `tree/umbra-pine` with unit-space-validated geometry), directly
  multiplying the creative combinations the variation seed can reach at the plan layer and in
  the OBJ export. HONEST BOUNDARY: the world-plan elements still reach the Worlds UI and the
  Blender OBJ export, not yet the frame renderers — preview/video consumption of world assets
  remains the open workstream (see `docs/roadmap.md`); nothing in the UI claims otherwise.
- **Exec bit (fourth loss)**: `scripts/build/package-macos-app.sh` was still 100644 at HEAD
  `14943f5`; re-applied locally (filesystem + index). The macOS lane succeeded on this run
  because it invokes the script via `bash`, so the bit is not load-bearing for that lane — the
  owner should still commit the mode change.


## Run 47535895936 — build-windows + build-macos go-test root cause (host-platform-dependent mediatools fixtures) fixed and regression-proven, Template tab rebuilt as a compact card grid with a secondary details panel, honest command success contract (2026-12-06)

- **CI recovery — run 47535895936 (BETA #33) build-windows AND build-macos both failed inside
  their `Build and verify <platform> desktop app` steps while build-linux and build-android stayed
  green (root cause CONFIRMED by reproduction on the pristine b56b49c tree)**: the six asset-size
  fixtures added in run 47455975180 (`internal/mediatools/manager_assetsize_test.go`) build
  managers whose test manifests carry ONLY the `linux/amd64` pack but never pin the package's
  platform indirection — unlike every pre-existing fixture in `manager_test.go`, which pins
  `runtimeGOOS, runtimeArch = "linux", "amd64"` precisely because the test pack is linux/amd64.
  On the hosted windows-latest and darwin-arm64 runners `New()` resolves the HOST platform,
  `PackFor` finds no pack, the manager enters `StateUnsupportedPlatform` with `m.err` set, and
  every fixture dies at its first `CheckForUpdate`/`Install` — failing the whole go-test gate on
  both lanes. The previous session verified only on a linux/amd64 host and was structurally blind
  to the class; the hosted lanes caught it. Fix: the shared `pinTestPlatform(t)` helper (same
  convention as the pre-existing fixtures) is applied in `assetManager` (covers four fixtures) and
  in `TestCheckForUpdateReadyNeedsNoSize` (its own `New`), plus a NEW regression fixture
  `TestAssetSizeFixturesIndependentOfHostPlatform` that simulates a windows/amd64 host around the
  same helper path — it FAILS on ANY host against the pre-fix code (reproduced in a b56b49c
  worktree with the exact hosted message
  `mediatools: no pinned media-tool pack for windows/amd64 (supported: linux/amd64)`) and passes
  post-fix on every host, so the class can never silently return. Assertions of the original
  fixtures are unchanged. Evidence reconciliation: run #33's job matrix (windows step 10 / macos
  step 8 / linux + android green), the #32 baseline (both lanes green on 5d57012, whose tree does
  not contain the fixtures), gofmt/vet clean on linux+windows+darwin targets, and both BtbN
  pinned URLs probed HTTP 200 (asset rotation REFUTED as a cause).
- **Template tab repair (task §4)**: in the running app every preset card measured 260 x 1132 px
  — taller than the viewport, so each option consumed more than a full page (the inline
  six-pair `key=value` parameter line wrapped inside the narrow card). The pane is now a compact
  board: a scannable card grid (`auto-fill, minmax(200px, 1fr)`, cards 242 x 65 px measured at
  1600x900; one column at 760 px with zero horizontal overflow) plus a bounded secondary details
  panel (`max-height 440px`, own scroll) that carries the FULL real configuration (every scalar
  field verbatim; objects summarized as "(composed)"; unset text fields omitted — 0 and false
  stay), a single Apply button and a live status line. Cards are real buttons: native Tab/Enter
  activation (verified with trusted key events), global :focus-visible ring, `aria-pressed`
  selection state mirrored by the details panel, and an "applied" marker set only after the
  backend confirms. Selecting a card changes NOTHING until Apply (the same
  `visualizer.preset.apply` command as before — unrelated settings untouched); a still-existing
  selection survives refreshes; the empty catalog state is explicit. The Home workflow quick list
  shares `.preset-list` and keeps its inline layout with its parameter line now clamped to two
  lines (measured 114 px per item). `runCommand` now resolves with an honest success boolean
  (backwards compatible — existing callers ignore it) so the UI never marks a failed apply as
  applied; the error surface stays exactly where it was.
- **Diagnostic capture (LOG-57)**: the media-tools update check was silent in the central
  diagnostic record — a failed size probe (a dependency/network operation) was visible only in the
  UI's unknown-size detail, never in the log. `internal/mediatools/manager.go` now emits exactly
  ONE bounded structured record per check (never per probe request) through `Options.Logger` when
  injected, falling back to the process-default slog logger — which the app wires to its central
  runtime log (`cmd/app-wails` main.go `SetAsDefault`), so the record lands in the same central
  channel the facade uses, with no second logging system: `size-resolved` (Info, with the byte
  count), `size-unknown` (Warn, with an actionable reason) or `ready-no-download-needed` (Info,
  with the installed version). Three new fixtures in `internal/mediatools/manager_diag_test.go`
  capture the slog stream and prove the record is actually written — exactly one record per check,
  the right level, component, operation, outcome and payload — for all three paths.
- **CI-49 exec bit (third loss, owner action REQUIRED)**: `scripts/build/package-macos-app.sh`
  is mode 100644 in pushed HEAD b56b49c AGAIN (the previous session's 100755 fix was not part of
  the owner's push, exactly as in 5d57012). Re-applied locally via
  `git update-index --chmod=+x` — the owner MUST commit the mode change this time or the mode-bit
  check stays violated in the pushed tree.


## Run 47455975180 — CI recovery (studio test deadline outlier aligned to the 60 s package contract), Requirements and System Files tabs removed from navigation, one-line non-wrapping tab strip, authoritative download size at update-check time, per-attribute evidence-based Song DNA confidence (2026-12-05)

- **CI recovery — the hosted go-test failure on `TestStudioJobsOverviewExposesLanes` (root cause
  CONFIRMED by local reproduction)**: run 47455975180's build-linux failed go-test on the studio
  package at exactly that test, and go-test-race failed with exit 1. A local stress loop
  reproduced the EXACT hosted failure signature under `go test -race`:
  `studio_jobs_test.go: expected at least import+analysis to be metered, got 1`. Root cause: the
  scheduler meters a lane job in `jobDoneLocked` AFTER the job BODY returns
  (internal/jobs/jobs.go: worker → runJob → jobDoneLocked increments ls.succeeded), while the
  studio publishes the body's observable completion (DNA non-nil) as the body's last act — reading
  `JobsOverview()` the instant DNA turns non-nil races the accounting, and under a loaded hosted
  runner or -race the window is wide enough to sample the unmetered interleaving. Fix: the test
  now waits (same bounded waitFor helper, 60 s) for BOTH lanes to be metered before asserting —
  the Job Center contract is eventual per job completion; the assertions themselves are unchanged
  (import must succeed, analysis must complete, import AND analysis lanes must be metered, CPU
  budget in contract) and 15 consecutive race-mode executions of the fixed test are green.
  Second hazard fixed in the same test: its analysis wait was the ONLY 20 s deadline in the
  package (every other import/analysis/world-plan wait uses the 60 s contract) — aligned to the
  package contract. Separately recorded: the export race suite needs ~315 s alone on this 2-CPU
  sandbox and exceeded the gate's 480 s only under full parallel-package contention (passes with
  adequate timeout — a loaded-runner timeout hazard, not a test defect); the hosted 4-vCPU lanes
  have passed it in every prior green run.
- **Navigation cleanup (task §3)**: Requirements and System Files removed from the visible
  navigation — Go `DestinationCatalog`/`Destinations` (13→11), the frontend panes/icons/layout
  profiles/description pairs, and the requirements mirror in mediatools.js (UI-only; the
  media-tools backend and APIs are untouched). Persisted layouts migrate through the existing
  `ReconcileDestinationOrder` machinery (retired ids dropped like unknown ids; user relative order
  preserved — regression-tested).
- **Top navigation is ONE line, unconditionally (task §3)**: `.tabstrip` is now `flex-wrap: nowrap`
  with `overflow-x: auto` at every viewport width (the wrap-at-desktop behavior is gone; the
  599px media query is now an assertion, not a special case); the active tab is scrolled into view
  on every activation (`tabs.js`); wrapping, clipping or a second row is impossible by
  construction.
- **Downloads show the real size BEFORE downloading (task §4)**: `CheckForUpdate` now resolves the
  authoritative archive size from the SAME pinned URL and allowlisted redirect chain the downloader
  uses (bounded 15 s HEAD, 1-byte Range GET fallback, body never transferred); the snapshot
  exposes `assetBytes`/`assetSizeKnown`/`assetSizeDetail`, clears stale values at the start of
  every check, and records an explicit unknown state when metadata cannot be retrieved — never
  zero or a previous value. The Downloads pane renders per-component sizes immediately after the
  check plus a combined total row ("one pack serves both FFmpeg and FFprobe — single download",
  never double-counted; "0 B — up to date" when current). Regression fixtures cover HEAD success,
  range fallback, unavailable metadata, stale-value clearing, ready-needs-no-size, and the
  Content-Range parser.
- **Song DNA per-attribute evidence confidence (task §5)**: the DNA now carries a per-attribute
  `Confidence` (tempo, key, brightness, punchiness, warmth, loudness, and the track-wide signal
  floor) computed from the measured v3 analysis evidence — rhythm tempo confidence/reliability,
  beat coverage, candidate agreement, half/double ambiguity, key/tuning confidence, measured
  silence and clipping, frame coverage and duration — never one arbitrary whole-song number.
  Exposed verbatim through `/api/songdna` and rendered as secondary confidence meters with honest
  verdict wording in the Song DNA pane. Nil-analysis safety fixed in the legacy `Derive` path
  (latent panic on the fallback path, exposed by the new tests). Determinism preserved
  (regression-tested).
- **Workflow trigger anomaly recorded, not changed**: `build.yml`'s `on.push.branches`/
  `on.pull_request.branches` literally read `branches: ain]` (a corrupted `[main]`) since ≥50
  commits back; hosted push runs demonstrably still trigger (runs #31/#32 are push events), so it
  is not a red-gate cause; recorded for a future authorized workflow hygiene fix rather than
  edited blind.
- **Verification (local, pinned toolchain go1.27.4)**: whole-tree `gofmt -l .` clean; full
  `go test -tags goffi_static ./...` gate command green; `go vet` green on every touched package;
  Wails-Debugger validate 4/4 + selftest 6/6; five desktop cross-compiles OK. Hosted rerun remains
  the owner's push (NQ-1).

## Run 47362866394 repair — build matrix root causes fixed: whole-tree gofmt gate failure (one spaces-indented test file), macOS hosted-runner loss classified as infrastructure, packaging-script exec-bit contract restored (2026-12-04)

- **Root cause 1 — gofmt-verify failed on build-linux AND build-windows (CONFIRMED, shared)**:
  `internal/studio/creation_test.go` (new in the run-47039864151 candidate) was authored with space
  indentation, and the platform gates run the WHOLE-TREE check `gofmt -l .` from the repo root
  (`scripts/build/build-linux.sh`, `scripts/build/build-macos.sh`, `scripts/build/build-windows.ps1`),
  so both lanes failed gofmt-verify at commit 406d60f while every later gate in the same jobs stayed
  green. Fixed by running the canonical formatter (`gofmt -w`); the diff is whitespace-only
  (208/208 lines reindented, `git diff -w` empty). Lesson recorded in docs/ai-notes.md: local
  pre-flights must use the repo's canonical whole-tree check (`gofmt -l .` or
  `scripts/build/build-linux.sh --mode preflight`), never a narrower scope.
- **Root cause 2 — build-macos "runner lost mid-job" (infrastructure, NO code change)**: the job was
  never acquired by a hosted runner (no logs uploaded, job-log API 404, log-part artifact missing) —
  the GitHub-wide macOS hosted-runner acquisition incident class of early November 2026
  (actions/runner#4833; community discussions #211885, #212069, #186208). NOT a workflow defect: the
  same `macos-26` label succeeded in run 47039864151, `cancel-in-progress` is false, and the
  60-minute timeout was never reached. Recovery is the owner's rerun of the failed job(s).
- **Fail-closed machinery behaved correctly (verified from the run's evidence, unchanged)**:
  collect-logs exited rc=1 = "incomplete coverage" (the missing build-macos log source; contract in
  build.yml and docs/ci.md); final-verdict EXECUTED the verdict script this time — the
  run-47039864151 checkout fix works (6 s verdict vs the previous exit-127 at 4 s) — and correctly
  went red; publish-products was skipped by its all-success condition. build-android SUCCEEDED (the
  collector's API-conclusion pass emitted "did not succeed" records only for linux and macos).
- **Latent validation repair (pre-existing, NOT a run-47362866394 gate cause)**:
  `scripts/build/package-macos-app.sh` carried index mode 100644 since 7dfdb45, failing the P12-M2
  contract of `scripts/ci/tests/test-package-gates.sh` ("packaging script is executable") on every
  local preflight; surfaced by this run's canonical `build-linux.sh --mode preflight` verification.
  Mode restored to 100755 (commit the mode change with the next push). No hosted lane runs this
  fixture (the hosted preflight job was removed in run 46255704023; the linux desktop lane owns the
  hosted gates), so this defect never caused a hosted red gate.
- **Verification (local, this run)**: `gofmt -l .` clean at the final state; full suite
  `go test -tags goffi_static -count=1 ./...` 45 packages ok; `go vet` clean on the affected
  packages; verdict matrix 33/33 + verdict-expression + publish-artifact-names + expression-syntax
  fixtures PASS; Wails-Debugger validate + selftest PASS; 5 desktop cross-compiles
  (linux/amd64, linux/arm64, windows/amd64, darwin/amd64, darwin/arm64) OK; preflight pass=11
  fail=0 (6 pwsh checks NOT RUN — no pwsh on this host). Hosted rerun NOT performed (no push
  authorized) — the next hosted run owns the actual green.

## Run 47039864151 repair + creation workflow run — final-verdict job fixed (missing checkout → hosted exit 127), the persistent top box removed completely, FFmpeg/FFprobe installed-vs-available per-component update display, pre-generation video setup (aspect/resolution/FPS/quality/remark) with the remark as real generation input (2026-12-04)

- **Final CI gate (addendum §3)**: run 47039864151 (run #30, the push of the previous
  candidate `a4f5947`) failed with EVERY build lane and collect-logs GREEN: the
  final-verdict job's only step ran `bash scripts/ci/final-verdict.sh` but the job
  never checked out the repository — exit 127 ("command not found") on the fresh
  runner, verdict red, publish-products skipped, so NO products were published at
  all. Fixed: the job checks out (same pinned SHA as the other jobs,
  persist-credentials off) BEFORE the verdict step. NEW hosted-shape regression in
  `test-final-verdict-matrix.sh` (section 12): the fixture parses the workflow and
  fails unless the checkout precedes the script invocation — the exact run-47039864151
  shape is now locally testable (negative control proves the old shape fails).
  The verdict authority, its 33-check matrix and the no-optional-gates policy are
  unchanged; no gate weakened.
- **UI box removed completely (addendum §4)**: the error banner element below the
  top navigation bar (the run-46792408706 compromise) is DELETED from the source —
  element, CSS rules, dismiss logic, `dismissAPIError`, reserved space. Error state
  stays visible through surfaces INSIDE the nav (the api-state chip + the status
  line) and the runtime-log pipeline; the boot recovery loop is unchanged. The
  contract test now asserts the REMOVAL (no residue in the embedded dist) plus the
  surviving honest surfaces.
- **FFmpeg/FFprobe update display (addendum §5)**: `Snapshot.Runtime` now carries
  per-component installed versions detected by EXECUTING the installed binaries
  (`ffmpeg -version` / `ffprobe -version`, hardened process contract, identity-keyed
  cache so no per-poll re-exec). The Downloads pane renders a per-component table —
  Installed (executed binary) vs Available (pinned pack) vs compressed download size
  vs status (installed / up-to-date / update available / not installed / repair
  needed / unavailable / error) — never a generic "Update available". A binary that
  fails to run reports the honest per-component error. Digest verification, atomic
  replacement and rollback (already present) unchanged.
- **Pre-generation video setup (addendum §6)**: NEW creation workflow — aspect
  (16:9 / 9:16 / 1:1 / 4:5 / custom W:H), resolution class (480p…4K), FPS
  (24/30/60), video quality (standard/high/maximum), audio quality (128/192/320
  kbit/s AAC) and the multiline creative remark, configured in the new "Video
  setup" section (workflow step 3) BEFORE generation, persisted atomically to
  `creation.json`, reloaded at startup, validated exhaustively in Go. Dimensions
  follow the industry convention (landscape class = height, portrait class =
  width) so nothing is cropped or stretched; the saved setup pre-fills the
  canonical export form (a hidden custom option carries exact vertical/square
  dimensions) so the Export step stays final review only. The saved audio quality
  drives the export AAC bitrate and the video quality the CRF preset default —
  explicit export-form values always win.
- **The remark is real generation input (addendum §6.6)**: `mvplan.ParseCreativeBrief`
  parses the remark into a deterministic bias set (theme, mood, pulse/density/
  smoothing biases); the fresh world plan carries the remark verbatim + the parsed
  bias + an application note; until the user hand-customizes templates, the biases
  also move the visualizer render defaults (clamped). Unmatched wording changes
  nothing — no invented effects.
- **Docs**: traceability rows CI-47…MV-51; ai-notes session record added. No
  dependency changes (go.mod untouched; Wails v3.1.0 pinned).

## Run 46792408706 repair run — final CI gate fixed (publication artifact-name contract + publisher bootstrap), runtime logging completed (std log, Wails, jobs panics, early frontend capture), Go-Debugger/ + Wails-Debugger/ toolkits, FFmpeg release-asset redirect repaired, error-banner dismissal made real, unified Home production workspace (2026-12-02)

- **Final CI gate (mission §3)**: run 46792408706 ended RED although every
  product lane, the collector AND final-verdict were GREEN — publish-products
  downloaded the Windows candidate by a symbolic name (`windows-candidate-attempt1`)
  that the direct-delivery (`archive: false`) upload contract never creates
  (artifacts carry the file's BASENAME — the collector's own documented
  contract; the user's own product came from the basename artifact), and the
  publisher's outcome step teed into a never-bootstrapped `ci-logs/` (which
  fails EVERY run, green or red). Fixed: downloads use the real artifact
  names; the publisher bootstraps ci-logs; the outcome also lands in the run
  summary. The verdict evaluation moved into `scripts/ci/final-verdict.sh`
  (single authority) with a deterministic 32-check matrix fixture
  (`test-final-verdict-matrix.sh`: all-success PASS; failed / cancelled /
  abandoned / skipped / unknown / missing / empty FAIL; explicit no-optional-
  gates policy), a publication-name fixture with negative control
  (`test-publish-artifact-names.sh`), and the verdict-expression fixture
  extended to the delegated shape. No gate weakened, removed or bypassed; the
  three fixtures are REQUIRED gates in the build-linux lane.
- **Runtime logging completed (mission §4)**: `slog.SetDefault` bridges the
  STANDARD `log` package into app.log (proven by test); Wails' own
  diagnostics route into app.log with `component=WAILS` (v3.1.0
  `Options.Logger` previously discarded EVERYTHING); the last silent panic
  site (the jobs scheduler's OnDone trampoline) is reported through a
  `jobs.PanicHook` (scheduler keeps the job outcome); the frontend gained a
  zero-import EARLY capture (`js/earlylog.js`) for startup/module-init
  failures and failed resource loads (capture phase), handing over cleanly
  to the full uilog capture. The mandatory proof is automated:
  `TestComprehensiveRuntimeLoggingContract` generates Go warn/error, a Wails
  diagnostic, frontend console.warn/error, an uncaught exception, an
  unhandled rejection and a failed resource load, then asserts every record
  on the real app.log with severity + component.
- **Go-Debugger/ + Wails-Debugger/ (mission §5/§6)**: two FUNCTIONAL
  toolkits (driver + self-tests with negative controls + READMEs + delve
  config). Go: fmt/vet/govulncheck (pinned v1.9.0 = CI)/race/cover/fuzz/
  profile/trace/delve; real fuzz targets now guard the manifest parser and
  the ASCII sanitizer (seeds run in the default suite). Wails: JS module
  syntax, import-graph resolution, HTML structure, frontend↔facade command
  consistency and readiness markers. Both are REQUIRED build-linux gates.
- **FFmpeg downloads (mission §7)**: the user-reported defect
  (`refusing redirect to unapproved host release-assets.githubusercontent.com`)
  came from mediatools' OWN allowlist missing GitHub's release-asset host
  (ghreq's copy already had it). Host added with parity documentation; the
  exact-host policy is otherwise UNCHANGED (HTTPS-only, unapproved-host
  refusal, HTTP-downgrade refusal, 5-hop bound — all regression-tested, plus
  an end-to-end install test through the real 302 shape with zero real
  network).
- **The error banner (mission §8)**: the "annoying box below the top bar"
  was the honest error surface with a DEFECT — dismissal never stuck (the
  15 s recovery beat resurrected the identical message) and empty messages
  rendered an almost-empty strip. Dismissal now pins the dismissed message
  (sticky), empty messages get honest fallback text, a recovered API re-arms
  the banner. Contract test locks it in.
- **Unified Home production workspace (mission §9)**: the Home page is now
  the complete Import → Analyze → Design → Preview → Export → Final-video
  workflow (persistent sections, responsive). Every control runs the REAL
  backend surface (same import command, same transport commands, same
  preset apply, quick export controls WRITE the canonical Export-form
  selects, same export pipeline), drag-and-drop import arrives through the
  NATIVE window (Wails v3.1.0 file drop — paths never cross into the web
  layer), and `export.open-folder` reveals the Go-owned result directory.
- **Traceability (mission §10)**: docs/REQUIREMENTS-TRACEABILITY.md gained
  rows CI-40…WS-45 with evidence and honest statuses; hosted-CI results are
  explicitly NOT claimed (no push was authorized or performed).


## Run 46691002667 repair run — comprehensive backend+frontend runtime logging, persistent Retry button removed (tab-preserving recovery), DNA-to-video workflow connected, honest engine guidance, log-tail severity rendering (2026-12-02)

- **Comprehensive runtime logging (task 1)**: the hosted-built product's app.log captured only the startup banner while the user saw multiple visible errors — the backend simply never logged. Now every consequential record lands in ONE live log: the facade logs every command OUTCOME (invalid/unknown input = WARN `command.invalid`, refused operation = ERROR `command.rejected`, consequential mutating commands = INFO `command ok`, each with the command id and reason), the studio mirrors its lifecycle events from the single `emit()` choke point (`import.*`, `analysis.*`, `export.*`, `project.*` — failures ERROR, completions INFO, progress-class events excluded), terminal play outcomes log (`play.failed` ERROR, `play.superseded` WARN, `play.device` INFO), and contained panics are RECORDED with the goroutine stack instead of swallowed (`shell` `logPanic` for the `/api/command` handler + mediatools installer — which also answers a typed 500 now —, `play.sink.panic` in the studio dispatcher, `playback.PanicHook` in the transport trampoline). On the frontend, pane-visible API failures (`showAPIError`) now feed the same bounded/deduped `/api/uilog` intake as console/uncaught captures (`ui/api` component). The Diagnostics log tail renders per-line severity classes so the one ERROR in a wall of INFO is visible. Go regressions: `service_logging_test.go` (4 tests) + `studio_logging_test.go` (3 tests) — all fail for the pre-fix silent state.
- **Persistent Retry button removed (task 2)**: the global error banner no longer carries a permanent Retry control (it re-showed on every 2 s tick failure and re-ran the full boot refresh). The banner is a passive, dismissable alert; the bounded recovery loop retries in the background WITHOUT navigating. The second half of the defect — every strip re-render wiping the active tab marker and silently throwing the user back to the Home tab — is fixed: `state.activeDest` survives `renderTabs` (the strip query is only the legacy fallback).
- **DNA-to-video workflow connected (task 3)**: a ready Song DNA (or a ready world plan) now leads DIRECTLY into music-video creation — a one-click `Create music video` / `Render this world to video` action that starts the REAL Go export pipeline with the DNA-derived visual defaults (native save dialog, then live progress in the Export tab). When the FFmpeg/FFprobe engines are missing or unusable, the flow guides the user to the one-click Downloads install instead of dead-ending, and the Export pane shows an honest engine-guidance row mirroring the real media-tools state. The Go render→encode→ffprobe-validate pipeline itself was verified GREEN at the base commit on this host (1080p30, HEVC 1080p, 4K24 end-to-end tests) — the failure users experienced was the disconnected workflow + missing engines with no guidance, both now fixed.
- **Documentation**: this entry; DESIGN-SYSTEM error-surface policy + DNA→video workflow + expanded runtime-logging contract (replacing the frontend-only section); architecture runtime-surfaces list updated; readme walkthrough + log contract updated to the now-true comprehensive behavior.

## Run 46550921922 repair run — macOS lane root cause fixed (the shattered package-gate body), Windows extracted-product gate realigned, vertical-only scroll lock, sticky navigation chrome, UI error capture into the runtime log, first-run display detection, import feedback repair (2026-12-01)

- **macOS lane RED four runs in a row — ROOT CAUSE FOUND AND FIXED (not a
  runner anomaly)**: the package-macos gate body was ONE single-quoted
  `bash -c '<body>'` argument inside `scripts/build/build-macos.sh`. The
  body embedded two awk programs written in single quotes, shattering the
  quote chain: fragments (`/pixelWidth/{w=$2}`, `/pixelHeight/{h=$2}`,
  `{print`, `$1}`, `)`, the trailing body lines) became BARE WORDS of the
  outer gate-call command. At execution bash expanded the bare `$2` under
  `set -u` and died with "unbound variable" BEFORE the package gate's
  journal START — no dist/, no candidate zip, no manifest, no package
  gate record. On the hosted macOS runner's bash 3.2 that death carries
  EXIT STATUS 0 (reproduced on a real bash 3.2 build), so the build step
  concluded SUCCESS while producing nothing — the exact four-run red
  signature; the previous sessions' timeout/segment-loss hypotheses are
  hereby REFUTED by two-bash-version replication of the real script. The
  gate body now lives in `scripts/build/package-macos-app.sh` (invoked as
  a FILE — the quote-shattering class is structurally gone), the lane
  journal re-writes its LANE-START pin after initialization (the old
  truncation erased it), a REACHED pin names the guard decision, the
  verify step emits the LAST journal line as its own record (a death
  between journal writes is named even with no open START), and the P12
  fixture runs the packaging body END-TO-END on any host with
  zip/unzip/shasum (regression-proof: the candidate zip is produced,
  unzip -t verified and the gate-time manifest written on this host).
- **Windows lane RED ("extracted EXE --self-check exited with 2") —
  ROOT CAUSE FIXED**: `verify-extracted-package` ran `--self-check` on
  the extracted PRODUCT (`SHEYTAN-MV.exe` = cmd/app-wails), whose flag
  set has only `--version` and `--build-info-json`. Go's flag package
  rejected the unknown flag with exit code 2 — deterministic, exactly
  the hosted extract. The gate now verifies the product's OWN supported
  runtime surface: `--version` plus the STABLE `--build-info-json`
  machine contract on EVERY run (valid single JSON object, non-empty
  version/commit; CI-mode commit/version identity; truthful
  `unknown/unknown/local` defaults outside CI). The foundation
  self-check stays where the one-EXE contract put it: the CI-only CLI
  authority (`run-self-check` gate).
- **Vertical-only scrolling (task 3)**: the root scroller locks the
  horizontal axis (`overflow-x: clip` + `overscroll-behavior-x: none`;
  clip — never `hidden` — keeps sticky chrome and programmatic vertical
  scroll working), a page-level wheel guard neutralizes
  horizontal-dominant gestures, a scrollX pin corrects any residual
  drift (and reports it through the runtime log), and component-internal
  horizontal scrollers (the compact tab strip, the log tail, wide
  tables) keep their native interaction. Verified rendered: a 4000 px
  probe cannot widen the page, programmatic horizontal scroll is
  corrected to 0, and the compact strip still pans natively.
- **Sticky navigation chrome (task 4)**: the top command bar and the
  destination strip stay visible through the whole vertical scroll
  (`position: sticky`; the strip pins directly below the bar via the
  measured `--sheytan-chrome-top` variable, refreshed by a
  ResizeObserver so text scaling and rewraps stay correct). Verified
  rendered at 1400x900, 480x800 and at a 1.33x text scale. A
  `body { overflow-y: auto }` intermediate version was caught by the
  rendered check (it broke the pinning) and is not shipped.
- **UI error detection and runtime diagnostics (task 2)**: the shell
  captures uncaught exceptions, unhandled promise rejections and
  console error/warning output (js/uilog.js) and posts them to the new
  `POST /api/uilog` facade route (service_uilog.go), which writes each
  record through the LIVE application log with the same
  severity/component/timestamp line contract as the Go records —
  visible in the Diagnostics log tail and traceable next to backend
  errors. The intake is bounded and deduped on BOTH sides (client
  counting + token bucket; server dedupe window + a hard 256-record
  session budget with one honest exhaustion warning); stacks fold to
  single log lines; the component id is reduced to a safe charset;
  refusals are surfaced once in the status strip and never crash the
  shell. Regression tests pin normalization, one-line logging, the
  dedupe window, the budget and the HTTP contract.
- **First-run display and typography detection (task 5)**: the first
  launch reads the real display environment (screen resolution,
  devicePixelRatio, OS text scale via the root font size, reduced-motion)
  and persists a versioned snapshot (localStorage,
  `sheytan.firstrun.v1`). The snapshot applies a BOUNDED typography
  scale (0.85x-1.5x of the 16px base) plus data-hints on `<html>` for
  first-paint sizing; safe defaults (no scaling) when metrics are
  unavailable. Later runs apply the STORED baseline and never overwrite
  user customization; a Settings-pane readout shows the snapshot and a
  button re-baselines deliberately. Verified rendered: a stored 1.33x
  scale applies a 21.3px root font and the sticky chrome offset adapts.
  Initial WINDOW sizing stays the shell's 1280x800 default with a 960x600
  minimum: the pinned Wails v3.1.0 build exposes no Go-side screen
  enumeration before Run, and the frontend deliberately talks HTTP only
  (recorded as the honest boundary of this slice).
- **Music import feedback repair (task 6)**: the file-selection pipeline
  itself audited CLEAN against the pinned Wails v3.1.0 dialog source
  (dialogs dispatch to the main thread internally; the semicolon filter
  format matches upstream; the path never crosses into the web layer).
  The demonstrated defect was the FEEDBACK: the Library/Studio surfaces
  were not in the polling tick, so a successful import left the Studio
  pane saying "No track loaded" forever. Now the Library pane refreshes
  immediately after the import command returns, the status strip reports
  the OBSERVED outcome (track name / decoding in progress / nothing
  loaded — cancelled or refused), and the pane keeps refreshing only
  while an import can still be in flight (bounded 6 s window, never a
  permanent poll). Verified rendered end-to-end against a scripted
  import lifecycle (idle -> importing -> trackLoaded).

## Run 46433482212 continuation run — macOS lane surviving-witness evidence, one-EXE Windows package (SHEYTAN-MV.exe), Mesh SOON placeholder, scroll-stability repair (2026-11-30)

- **macOS lane evidence closure**: run 46433482212 died with the same
  signature as its two predecessors (no candidate, no manifest, no
  gate-result, dist/ absent) while the verify step's five diagnostics
  AND its sixth "journal exists" branch proved the build script RAN and
  started gates — the journal it printed was plain text, invisible to
  the collector's record grammar. The verify step now re-emits the lane
  journal, the gate-results inventory and the tail of the build step's
  durable log as extract-visible `ERROR:` records, and names the last
  journal START without a DONE as the death point. The collector gains
  the runner kill-class patterns (`has exceeded the maximum execution
  time`, `The runner has received a shutdown signal`). The macOS job's
  pre-script steps run under `!cancelled()` so an early failure can no
  longer silently skip the build script, and the script writes a
  LANE-START journal line before anything can fail.
- **One-EXE Windows package (owner blueprint 30 Nov 2026 §02)**: the
  product output is `bin/SHEYTAN-MV.exe` — the ONLY `.exe` in the
  Windows package (asserted by a new exactly-one-exe zip gate). The CLI
  authority is CI-only (`ci-logs/tools`), still powering --version,
  --self-check, --export-cli and package-status evidence, never staged.
  The extracted-package PE gate verifies the product's GUI subsystem,
  .rsrc icon/VERSIONINFO and runtime identity from the archived bytes.
- **Mesh SOON placeholder (owner blueprint §05)**: the Mesh destination
  is `available=false` with an honest empty state — natively disabled
  (`disabled` + `aria-disabled`), no activation handler, a visible SOON
  badge, unavailable destinations never become/stay active. The
  `/api/meshplan` backend and pane files are kept for the later
  scene-runtime workstream.
- **Scroll stability (owner blueprint §05)**: the generic pointer
  drag-to-scroll handler (drag.js) is temporarily unwired — native pane
  scrolling is the single scroll owner (the handler captured the
  pointer and preventDefault-ed after a 4 px move on every pane,
  without excluding inputs, text selection, buttons or scrollbar
  drags).

## Run 46404135604 repair + feature run — Windows go-test determinism, macOS lane-death evidence, clamped go-test record naming, Mesh computing tab, go-flac 1.5.0, CodeQL action commit pins (2026-11-30)

- **Windows go-test determinism (run 46404135604 root cause)**: the
  hosted Windows go-test gate failed on `internal/perfmon` with only a
  package-level `FAIL` record — the per-test name was structurally
  invisible because the capture-time ASCII contract clamps
  three-dash runs to two, so go test's `--- FAIL:` lines arrive as
  `-- FAIL:` and the collector matched only the raw form. The failing
  test was `TestMonitorDelta`, whose real-clock second sample raced
  the hosted Windows monotonic tick: the read-bounded advance wait
  (4096 reads ≈ 0.1–0.2 ms) cannot cross a ~0.5 ms tick when reads
  are cheap, so the honest "sample window too small" path failed the
  test as a coin flip (run 46334120368 green, run 46404135604 red,
  identical code). The delta test now injects its wall clock
  (deterministic on every runner), the coarse-tick and frozen-clock
  mechanisms keep their dedicated pins, and `waitRealWindow` gains a
  bounded REAL-sleep fallback (3 × 2 ms, sleep-hook injectable) so a
  real coarse-tick clock always yields a measured window while stub
  clocks stay read-bounded.
- **Clamped go-test record naming**: the collector now parses
  `-- FAIL: TestName` (the only form that survives the ASCII clamp)
  into a `test failure:` record and scans it as an error finding, so
  a hosted go-test failure names its failing test again.
- **macOS lane-death evidence (run 46404135604 root-cause class)**:
  the build lane produced NO candidate zip, NO gate-time manifest and
  NO gate-result record at verify time, yet also no scannable record
  of its own death — the step's console segment was lost runner-side
  (the run-45678113841 log-loss class). `build-macos.sh` now writes a
  durable lane progress journal (`ci-logs/macos-lane-progress.txt`,
  START/DONE/FAIL/SKIP per gate via a `ci_capture_journaled`
  wrapper), gate skips are console-visible, a package-or-name-it
  epilogue refuses a green exit without the candidate manifest, and a
  new `if: always()` workflow step captures the candidate zip +
  manifest + journal + package gate-result into their own artifact
  immediately after the build step. The verify step prints the
  journal in its missing-zip diagnostics: the last START without a
  DONE pins where the lane died.
- **Mesh computing tab**: new canonical destination `mesh` (order 4)
  with a real, deterministic mesh-plan computation
  (`internal/meshplan` + `GET /api/meshplan` + `js/meshpane.js` +
  `css/mesh.css`): the vertex/triangle/index/bytes budget of the
  active visualizer mode (and its optional background layer) at the
  user's export resolution, grounded in the renderer's real geometry
  constants and pinned 1:1 by an integrity test against
  `internal/render`/`internal/visualizer`. The pane states verbatim
  that the native renderers draw primitives directly — the mesh
  budget is the blueprint UI-MV-01 §05 scene-runtime contract, not a
  claim of mesh rendering.
- **Catalog growth no longer resets layouts**: adding the 13th
  destination would have made `ValidateDestinationOrder` reject every
  persisted v0/v1 layout and reset users' tab order. Load paths now
  reconcile (`ReconcileDestinationOrder`): known destinations keep
  their exact relative order, missing canonical destinations are
  inserted at their canonical-consistent position, unknown ids are
  dropped; corrupt files still recover. Strict validation stays on
  Save and on the API surface.
- **Dependencies**: `github.com/tphakala/go-flac` v1.4.0 → v1.5.0
  (published 2026-11-26; full decoder suite green). The four
  `github/codeql-action/init` + `analyze` pins move from the
  v4.39.4 TAG-object SHA (`e0462179…`) to the same release's COMMIT
  SHA (`1bd86f2f…`, verified `refs/tags/v4.39.4^{}` via ls-remote) —
  the commit-SHA pinning form.

## Run 46334120368 repair + UI layout-policy run — macOS candidate verify contract made log-loss-proof, system-read layout policy for every tab (2026-11-30)

- **macOS candidate verify step made evidence-loss-proof (run
  46334120368 root cause)**: hosted, the "Verify the macOS candidate
  package exists" step concluded failure while emitting NONE of its
  designed ERROR diagnostics — the collector provably scanned the
  complete raw job log (the upload step's `##[error]` lines WERE
  captured) and found no `ERROR:` record from the gate or the verify
  step, while every upstream gate including `package-macos` (which
  verifies the zip itself) was green. The no-output red step is the
  hosted runner log-loss class this repo already recorded (run
  45678113841). The verify contract no longer trusts the job console:
  the `package-macos` gate writes a gate-time candidate manifest
  (bytes + sha256 + zip listing) into `ci-logs/` (uploaded with the
  log part, `if: always()`), the verify step tees ALL output into
  `ci-logs/macos-package-verify.log`, an EXIT trap converts any silent
  death into an `ERROR:` record (matching the collector's `^ERROR:`
  rule) written to both console and file, exit codes are explicit, and
  gate-time vs workspace manifest drift is named. A vanish or drift
  between gate and upload can never again be evidence-less.
- **System-read layout policy for every tab**: new
  `frontend/wails/dist/js/layoutpolicy.js` +
  `css/layoutpolicy.css` — one central policy reads the real
  environment (workspace container box, layout and visual viewports,
  virtual-keyboard inset, orientation from the container shape,
  devicePixelRatio, text scale, pointer/hover modality, safe areas,
  token breakpoints) and publishes `data-screen` / `data-orientation`
  / `data-presentation` / `data-keyboard` / `data-pointer` plus
  `--sheytan-kb-inset` for the CSS compositions. Every destination tab
  declares a layout profile (auto / prefer-wide / prefer-compact with
  minimum usable dimensions); a preference may only choose between
  FEASIBLE presentations and can never force an unusable layout
  (degraded is recorded with its reason). Presentation switches toggle
  classes only — panes are never re-created, so state survives
  rotation/resize/keyboard. No user-agent or device-model detection.
  The Settings pane gained a "Screen adaptation (live read)" fieldset
  rendering the live measurement verbatim. The decision algorithm is
  exercised against the shipped module by the sandbox harness (18
  checks) — DOM/touch behavior itself is not claimed as verified
  (no display in this environment).

## Run 46255704023 repair + feature run — Windows perfmon clock repair, macOS candidate-zip verification, preflight removal, publish-last restructure, music video canvas, tab icons/tooltips, storage cleaner (2026-11-29)

- **Windows go-test gate RED (`package failed: internal/perfmon`) —
  ROOT CAUSE FIXED**: the hosted Windows gate compiles and runs the
  full suite, and the consolidated record (`FAIL <pkg> <duration>`,
  no `[build failed]`) proves the test binary RAN and failed. The only
  platform-dependent behavior in the package is the wall window
  between two immediate samples: Windows' monotonic resolution is
  ~0.5 ms (official `time` package documentation), so two consecutive
  samples can land on the SAME tick — the honest "sample window too
  small" path then reports no delta and `TestMonitorDelta` fails
  (Linux granularity is ns; the Linux/macOS gates passed). The fix
  makes the window REAL instead of skipped: `Sample()` now waits a
  bounded number of clock reads (4096 ≈ a few hundred µs, far under
  one Windows tick) for the clock to advance past the previous sample
  and measures the true elapsed window; a frozen/stub clock still
  terminates and reports the honest too-small note. New injectable
  clock (`nowFn`) + `TestMonitorDeltaCoarseClock` /
  `TestMonitorFrozenClock` pin the behavior deterministically on
  every host.
- **macOS candidate .app.zip missing at upload while every gate was
  green — structural repair**: hosted run 46255704023's macOS job had
  steps 1–16 ALL green (build, package, all parity gates) yet the
  upload found no `dist/SHEYTAN-Music-Visualizer-macos-arm64.app.zip`.
  The `package-macos` gate verified the BUNDLE contents but never THE
  ZIP ITSELF, so a green gate could not prove the candidate exists
  (the raw hosted log remains inaccessible — 403 — so the exact
  disappearance trigger is not nameable; the class is now closed
  structurally). The gate now verifies the archive (existence, size,
  `unzip -t` integrity, byte count echoed into the log) and a new
  workflow step re-verifies the candidate before the upload, failing
  with a NAMED record carrying the dist/ listing and the package-macos
  gate-result JSON (whose absence proves the gate never executed —
  absence is NOT PASS).
- **Workflow restructure (explicit task order)**: the hosted preflight
  job is REMOVED with every reference (collect-logs needs/env/manifest
  writer tuples/emergency fallback arg, publish + verdict conditions,
  header comments); the env-parity fixture still proves
  build.yml ↔ write-manifest.py in BOTH directions. publish-products
  is now the VERY LAST job (file order AND execution order, needs the
  final verdict), absorbs the former cleanup-internal job as its
  post-publication cleanup step (with `actions: write` scoped to the
  publisher), and a red run never publishes a product artifact.
  Documented delta: on a red run the internal candidate artifacts
  remain visible as evidence instead of being deleted by a separate
  cleanup job. Fixtures updated to the new contract
  (test-ci-plumbing.sh 22/22 PASS).
- **Music video canvas (Studio)**: a new evidence canvas draws the
  REAL measured data — the three DSP band energies, the world-plan
  chapter timeline with per-chapter energy colors, the measured beat
  grid (bounded tick count) and the live transport playhead — with an
  honest on-canvas empty state. It redraws ONLY when data changes
  (bounded tick), never renders frames, and respects reduced motion
  by construction (the web shell renders evidence, it does not render
  frames — contract unchanged).
- **Tab strip: icons + summaries + touch**: every destination tab now
  carries its section icon (inline SVG, aria-hidden — the text label
  stays the accessible name), the catalog description becomes a
  styled tooltip on hover AND keyboard focus AND a bounded 450 ms
  long-press on touch, tab targets stay at/above the 44px baseline
  (48px compact), the strip scrolls horizontally in the compact
  presentation with contained overscroll, and the active tab gets a
  deliberate ember underline. The broken `.pane[hidden]`-adjacent
  card/brand polish and a pane-enter animation complete the visual
  pass (all transform/opacity, reduced-motion collapsed).
- **In-app storage cleaner (Diagnostics)**: new
  `internal/maintenance` (scan/clean of app-owned cache, temp,
  rotated logs and crash reports with bounded walks, per-entry
  failure reasons, symlink-refusing top-level removal) served at
  `GET /api/maintenance` + `POST /api/maintenance/clean`
  (user-triggered only); the UI card uses a two-step in-page
  confirmation (never a native dialog), shows real measured sizes
  and honest per-target states. Projects and exports are
  structurally untouchable.
- **Docs (replace-and-remove)**: docs/ci.md (gate ownership, artifact
  publisher table, verdict/publish order, static-validation posture),
  docs/CI-DIAGNOSTICS.md (per-gate records, fallback arguments,
  consequence contract), docs/architecture.md (canvas + cleaner
  surfaces), docs/TROUBLESHOOTING.md (new "Freeing space inside the
  app" section), scripts/ci/write-manifest.py (preflight rows
  removed), scripts/ci/tests/test-ci-plumbing.sh (contract updated).

## Run 46188188887 repair + feature run — Windows/metadata gate repair, macOS loud-death contract, user graphic assets, on-demand performance, live log tail, touch-first UX (2026-11-29)

- **Windows lane RED (build metadata verification FAILED) — ROOT CAUSE
  FIXED**: run 46168717789's commit-free product identity change
  (`buildinfo.Line()` no longer carries the commit; the self-check line
  dropped `commit=`) broke four text-scraping checks in
  build-windows.ps1: `*commit <sha>,*` on the version line, the
  `* built <date> by*` date pattern (the commit-free format renders
  "(built <date> by" — no space before "built"), the self-check
  `commit=<sha>` scrape, and the extracted-package commit scrape. All
  four now verify through the STABLE machine contract
  (`--build-info-json`, typed decode — the same precedence
  observe_commit.py / Get-PackageCommitStatus.ps1 already use); the
  human line keeps its product-identity checks (version prefix, date
  rendering with the corrected pattern, local/dev truth through JSON).
  The commit stays OFF the human surface (the user's product decision).
- **macOS lane RED with ZERO evidence AGAIN — the remaining silent
  class eliminated**: run 46188188887's macOS step died exit 1 with no
  scannable record even under the ERR trap (the collector reads the
  COMPLETE raw job log, so the absence is real). The uncovered class:
  fatal shell expansion errors (`set -u`) exit WITHOUT firing the ERR
  trap, and any exit path reached before the old trap was armed was
  equally invisible. New `scripts/ci/loud-death.sh` is sourced FIRST by
  build-macos.sh (before capture.sh, before cd): it installs BOTH the
  ERR trap (unguarded failures get a scannable record and continue) and
  an EXIT safety net (any non-zero exit with NO prior loud record gets
  one). Mechanics fixture-proven on every host by
  `scripts/ci/tests/test-loud-death.sh` (5 cases: unbound-variable
  death, unguarded failure, pre-gate exit, no duplicate on explained
  failures, clean exit) and wired into the macOS job as its own step.
  The build STEP's outer shell carries its own EXIT trap too (run
  46188188887's step 7 died at 96 s inside the go-test window — an
  outer-shell death such as fork/ENOMEM under compile pressure bypasses
  the script's traps entirely; the outer record makes even that class
  scannable). SIGKILL of the whole process tree remains the documented
  untrappable class.
- **User graphic assets (your own assets in your music videos)**: new
  `internal/userassets` store under `<DataRoot>/user-assets` — import
  through the native dialog (PNG/JPEG/GIF/WebP, ≤12 MiB, ≤8192px per
  axis, full decode before landing, atomic write, content-addressed
  dedup), list/delete/use via the facade (`/api/assets`, raw preview
  bytes for a validated ID only, `assets.import/delete/background.set/
  background.clear` commands). `visualizer.Config.BackgroundImageID`
  (clamped against the ID grammar) drives a new CPU-renderer overlay
  (internal/render/userbg.go): cover-scaled, cached per (id,size),
  deterministic alpha-over with a subtle measured-bass pulse — preview
  and export composite the identical image. The web layer never sees a
  path; deletion clears the config reference.
- **On-demand performance surface**: new `internal/perfmon` —
  user-triggered samples ONLY (no background sampler): real process
  CPU-percentage DELTA over the wall window since the previous sample
  (first sample honestly reports the baseline), uptime from the TRUE
  process-start anchor (perf.ProcessStart), runtime.MemStats heap
  numbers, goroutine/OS-thread counts, GC pause averages; CPU time
  from /proc/self/stat (Linux), getrusage (Unix), GetProcessTimes
  (Windows). Served at `/api/performance` + a Diagnostics-pane card.
- **Live log tail (proof that log collection runs)**:
  `/api/diagnostics/log-tail` reads the LIVE app log with hard bounds
  (16 KiB window, 120 lines, control bytes sanitized) with honest
  empty/unavailable states; the Diagnostics pane shows it on demand.
- **Touch-first UX + stability**: every button now meets the 44px
  minimum touch-target baseline (was 32px); safe-area insets respected
  (viewport-fit=cover + env() padding on workspace/status strip); the
  2s polling loop RECOVERS (bounded 15s retry of the staged load) after
  any transient API error instead of freezing forever; a global
  unhandledrejection/error surface routes unexpected failures to the
  honest status strip; new Library "Your assets" card and Diagnostics
  performance/log cards follow the card/kv/token conventions with
  compact breakpoints and reduced-motion guards.
- **Upstream research (cycle 4)**: pinned Wails v3.1.0 is on the
  released v3 line (desktop stable, mobile experimental — unchanged);
  go1.27.4 is the current security release; golang.org/x/image v0.48
  provides the WebP decoder already in use. No dependency changes.

## Run 46168717789 repair + feature run — macOS lane loud-death fix, app log catcher, Worlds tab, editing tools, smart media-tool search/download, commit-free product identity (2026-11-28)

- **build-macos lane RED with ZERO gate evidence (step 7 conclusion
  failure only) — SILENT-DEATH CLASS FIXED**: the script ran under
  bare `set -u` on the macOS runner's bash 3.2, where an unguarded
  abnormal exit dies with exit 1 and NO scannable record (every
  ci_capture-guarded failure provably emits one, so the absence of any
  gate record is the signature). The script now uses the
  hosted-green build-linux.sh mechanics: `set -Eeuo pipefail` plus an
  ERR trap that converts any unguarded death into an explicit, scannable
  `ERROR:` record naming the failing command and line, and the
  linux-proven tag/ldflags expansion idioms. A future anomaly can never
  again surface as an evidence-less red.
- **App log catcher (Windows: "no log to attach") — ROOT CAUSE FIXED**:
  only the CLI authority opened the app log; the Wails product shell
  (the binary users run) NEVER wrote app.log, so Diagnostics showed a
  path no file backed. runShell now opens the log before the studio
  (closed last, after teardown) and hands it to the facade; the
  Diagnostics tab reports the LIVE writer state (including the honest
  stderr-fallback failure class) and a new `diagnostics.export`
  command writes a single ZIP bundle (app log + rotated generation +
  crash reports + build metadata + data-layout facts) through the
  native save dialog — everything sanitized app evidence, no media
  content, no web-layer path access.
- **"Backend API unreachable: renderKV is not defined" + dead audio
  selection — ROOT CAUSE FIXED**: `frontend/wails/dist/js/songdna.js`
  called `renderKV` without importing it; the first ready-DNA refresh
  threw a ReferenceError, surfaced by the catch as the misleading
  banner, and `isAPIHealthy` went false — freezing the whole 2 s
  polling loop, which is why importing audio "did nothing". Import
  added; the DNA pane, error banner and polling recover.
- **Worlds tab completed (real product surface)**: the facade serves
  the REAL per-track multi-scene world plan (`/api/worlds`, internal/
  mvplan — chapters, world elements, camera, lighting, long-audio
  policy, notes) with honest no-track/pending/ready/unavailable
  states; the destination catalog flips Worlds to available; the pane
  renders identity/camera/lighting cards, the chapter timeline and the
  bounded element list with its own stylesheet and compact-breakpoint
  behavior. No invented worlds anywhere.
- **Video editing tools (export engine + facade + UI)**: trim/cut
  (`TrimStart`/`TrimDuration` — render timeline and audio stream use
  the SAME validated window, so the cut cannot drift), subtitle
  burn-in (`export.subtitle` native picker; SRT/ASS/SSA/WebVTT and
  every other format the local FFmpeg libass bridge reads; the build
  is probed for the `subtitles` filter up front — a libass-less FFmpeg
  is an actionable pre-flight error, never a mid-export death), and
  `export.preview` — a REAL, ffprobe-validated sample encoded with the
  EXACT chosen resolution/fps/codec/quality/cut/subtitles (bounded to
  a representative length) so users choose format/quality with
  evidence. Regression-pinned by real encode tests.
- **FFmpeg/FFprobe recognition: search ALL the system**: fflocate
  gained a bounded, read-only "well-known system locations" rule
  between the app-local and PATH rules (winget/scoop/choco/Program
  Files dirs on Windows, Homebrew/MacPorts on macOS, /usr/local,
  /snap, ~/.local/bin on Linux) so tools installed by OTHER
  applications are found. Media-tools downloads became smart: a
  pinned pack that is ALREADY installed (version + digest identity in
  current/manifest.json + the pair on disk) is never re-downloaded —
  zero bytes transferred, state flips straight to Ready.
- **Commit number removed from the product identity**: the human
  `--version` line, the CLI metadata lines, the topbar version chip
  and the Home Build card no longer carry the commit identifier; the
  machine-readable `--build-info-json` contract (the package-integrity
  CI observers' authority) is deliberately unchanged.
- **Automation (minimal-design ask)**: after an import finishes, the
  measured Song DNA personalizes the config as before and, when the
  user has not customized anything, the video starts from the FIRST
  built-in template with the DNA tuning applied on top — one action
  from audio file to running music video.


## Run 46121470729 / 46121470699 repair — gofmt, Wails webview runtime, Windows shell build tags, CodeQL manifest tuple, deterministic zizmor, app icon runtime surface, docs truth cleanup (2026-11-28)

- **gofmt-verify RED on every lane (preflight/linux/macos/windows) —
  ROOT CAUSE FIXED**: `internal/transport/wails/app.go` carried
  8-space indentation (gofmt requires tabs); `gofmt -l` reproduced the
  hosted gate failure verbatim. Reformatted; `gofmt -l .` is clean.
  The macOS "artifact-path-missing" record was a cascade: package-macos
  is skipped when earlier gates fail, so the lane uploaded no
  `.app.zip`.
- **Linux gui-smoke RED ("application exited before its window became
  viewable") — ROOT CAUSE FIXED**: the build lane's apt list still
  targeted the RETIRED go-gui shell (pure-Go X11, no webview) and
  installed NO webview runtime, while the product shell `app-wails`
  (Wails v3.1.0 purego backend) dlopens GTK4 + WebKitGTK 6.0 at
  runtime (`libgtk-4.so.1`, `libwebkitgtk-6.0.so.4`,
  `libjavascriptcoregtk-6.0.so.1`, `libsoup-3.0.so.0` per upstream
  `PUREGO_LINUX.md`). build.yml now installs
  `libgtk-4-1 libwebkitgtk-6.0-4 libjavascriptcoregtk-6.0-1
  libsoup-3.0-0 libgbm1` (required, fail loudly) plus the ALSA runtime
  package under its per-image name (`libasound2t64`/`libasound2`
  probed). Locally reproduced in a Debian 13 sandbox: the same binary
  panics inside the Wails purego binding (`gtk_get_major_version` nil
  deref) when the GTK4 stack is absent — the exact hosted failure
  class.
- **Windows build-wails-shell RED ("build constraints exclude all Go
  files") + full staging/zip/verify cascade — ROOT CAUSE FIXED**:
  every `cmd/app-wails` file is guarded by `purego && sheytan_nogpu`,
  but build-windows.ps1 built the shell with the generic lane tag set
  (`goffi_static`) only. The gate now appends
  `-tags purego,sheytan_nogpu` (Go flag parsing: last `-tags` wins,
  mirroring the hosted-green Linux lane). Cross-compile proof:
  `goffi_static` only → excluded-all-files error; with the shell tags →
  PE32+ GUI executable links clean.
- **CodeQL collect-logs RED (manifest MISSING, collector rc=2) — ROOT
  CAUSE FOUND AND FIXED**: `write-manifest.py`'s `build_codeql_manifest`
  assigned the whole `(result, result_raw, result_note)` TUPLE from
  `checked_result()` to each job row, so the serialized manifest read
  `"result": ["success", "", ""]`, schema validation failed closed, the
  manifest never landed and the collector refused — the exact hosted
  signature of runs 46033044805 and 46121470699 (the previous session
  had judged the writer "bulletproof" WITHOUT executing the codeql
  profile; it was wrong). The tuple bug also flipped the aggregate to
  "failure" even when both analyze jobs succeeded. Fixed with `[0]`
  indexing plus NEW plumbing fixture H35 that executes BOTH profiles
  end-to-end with simulated hosted env (plain-string results, verbatim
  "abandoned" vocabulary, aggregate honesty).
- **zizmor preflight RED ("findings at low severity or above") —
  deterministic OFFLINE mode restored**: the audit had been switched to
  ONLINE mode (job token) in a previous repair while the workflow
  header still documented offline as the contract — and the gate
  labels ANY nonzero exit "findings". Online-only audit units
  (known-vulnerable-actions, ref-confusion, stale-action-refs,
  ref-version-mismatch) make the verdict depend on live API/advisory
  state. The audit runs `--offline` again (verified clean at pinned
  zizmor 1.32.0 with the exact gate flags: 6 ignored, 18 suppressed),
  the contradictory comments are reconciled, and the error line now
  names exit code + captured log instead of asserting "findings" it
  could not prove.
- **App icon on the runtime surface**: `application.Options.Icon` is
  now wired from `internal/appicon.PNG()` in `BuildApp` (Wails hands it
  to the platform shell on Linux and the about/dialog surfaces
  elsewhere). The EXECUTION-FILE icon contract stays with the build
  lanes (Windows `resource.syso` via windres, macOS `AppIcon.icns` via
  iconutil, Linux freedesktop hicolor PNG) — verified wired in all
  three lanes; desktop cross-compiles (windows/darwin/linux) green.
- **Docs truth cleanup (merge + delete + repair)**: the orphaned
  standalone `docs/RUNTIME-DIAGNOSTICS.md` (not in INDEX, same
  category) was MERGED into `docs/operations/runtime-diagnostics.md`
  (startup baseline anchor, play-session correlation, diagnostics
  export) and deleted; the retired session note `docs/note.md` was
  deleted (canonical history lives in `docs/ai-notes.md` + git
  history); every inbound `note.md`/`RUNTIME-DIAGNOSTICS.md` reference
  was repaired (roadmap, performance-baseline, REQUIREMENTS-TRACEABILITY,
  export_test.go, build.yml comment). `docs/architecture.md`,
  `docs/TROUBLESHOOTING.md`, `readme.md`, `docs/INDEX.md` and
  `internal/appicon`/`assets/windows/app.rc` comments no longer
  describe the REMOVED go-gui shell as the product surface — they now
  document the actual Wails shell, its startup sequence, boundary and
  close contract. The media-tools size-bound exemption lists the real
  product executable (`app-wails`) instead of the retired
  (`app-gogui`) in both the bash and PowerShell guards.
- **Boundaries (honest)**: hosted step-level logs for both runs were
  NOT readable this session (GitHub API rate limit from this sandbox);
  the Windows UCRT64 CGO build, the macOS lane and the full Xvfb
  windowed paint were NOT executed here; the zizmor online-mode finding
  (if any) is therefore not named — the gate is now deterministic by
  construction. No remote operation was performed; nothing was pushed.

## Run 45678113841 repair — conclusion-vocabulary collapse (manifest writer + collector), full system-profile and secure-network surfaces, honest requirements/templates panes, staged loading and animations (2026-11-27)

- **collect-logs RED (manifest MISSING, collector rc=2, emergency
  fallback, UNVERIFIED coverage) — ROOT CAUSE FOUND AND FIXED**: hosted
  run 45678113841's `build-macos` job concluded **"abandoned"** (the
  macos-26 runner was lost mid-job). `scripts/ci/write-manifest.py`
  whitelisted only success/failure/cancelled/skipped, so the writer
  failed closed, the run manifest never existed, the collector refused
  (rc=2, "the manifest step did not create it" — the run-42376176493
  signature through a different door), and the emergency fallback
  published environment-derived rows with UNVERIFIED coverage. Fixed at
  BOTH enforcement points with the complete GitHub conclusion
  vocabulary (success, failure, cancelled, skipped, neutral, timed_out,
  action_required, startup_failure, **abandoned**): the writer records
  known conclusions verbatim and maps any FUTURE unrecognized value to
  failure + result_raw/result_note (never destroys the manifest), and
  `internal/cilog` accepts the same vocabulary, names the abandoned
  class ("runner lost mid-job") in failure/missing-source records, and
  keeps genuinely invalid values ("green") as hard manifest errors.
  Contract fixtures: `collect_conclusion_test.go` (abandoned named and
  red, extended vocabulary accepted, garbage rejected,
  deriveFailures naming) and the reworked H30/H31 plumbing fixtures
  (abandoned verbatim, garbage as failure+result_raw, manifest ALWAYS
  produced).
- **System information surface**: the facade now serves the REAL
  sysprofile snapshot (`/api/system`, `GetSystemProfile`, 30 s TTL
  cache, instance-scoped state): OS family/version/arch, CPU model,
  logical CPUs, effective parallelism, SIMD features, physical memory,
  power state, audio backend facts and the active renderer evidence
  verbatim — every fact with explicit provenance, unknowns stated with
  their exact reason. Settings pane renders it (System profile card).
- **Secure network status surface**: `/api/network` serves the
  immutable origin/security policy from the ghreq authority
  (HTTPS-only, allowlisted hosts, bounded redirects, credentials never
  sent, SSRF-guarded dial, digest-verified size-bounded downloads) and
  the last USER-TRIGGERED probe outcome. The probe
  (`ghreq.Probe`, `POST /api/network/probe`) is bounded (6 s), targets
  only the pinned allowlisted origin, sends no credentials, treats an
  HTML error page behind HTTP 200 as NOT healthy, and never runs
  automatically. Fixtures: `probe_test.go` (policy classes, honest
  unreachable, HTML guard, 500, context cancel) +
  `service_system_test.go` (real snapshot + TTL, immutable policy,
  never-probed default, honest probe outcomes, route wiring).
- **Honest state repairs**: the destination catalog no longer claims
  Downloads is "not implemented in this build" (the real download
  manager has been wired since run 45532045379); the Requirements pane
  now mirrors the SAME real mediatools snapshot instead of a stale
  "not wired" note; the Templates pane renders each preset's REAL
  config parameters and states the customization boundary explicitly.
- **Loading mechanisms and animations**: staged boot status
  (tokens -> catalog -> surfaces), bounded boot skeletons (shimmer,
  removed when real data lands or the error banner shows), and busy
  states with spinners on every real backend action (media tools
  check/install/cancel, connection test). Both animations degrade to
  static under prefers-reduced-motion and the reduced-motion
  preference.

## Run 45532045379 repair — Windows go-test logging-test env leak, macOS canonical Go link profile, invisible-diagnostics parser gap, self-describing gate failures, adaptive web-shell platform layer, download size/status surface, action bumps (2026-11-25)

- **build-windows go-test RED — ROOT CAUSE FOUND AND FIXED**: the gate
  process exports `SHEYTAN_LOG_DIR` / `SHEYTAN_DATA_DIR` for its runtime
  captures, and the dd65d46 Bootstrap-override change made the six
  Bootstrap-based tests in `internal/logging` honor the leaked override:
  `Bootstrap(lay)` wrote the runtime log into the CI's shared app-logs
  directory while the tests asserted on their own layout paths. Reproduced
  locally byte-for-byte (six `--- FAIL` records under the exact gate
  environment; green without it — which is why every local suite passed
  while hosted Windows failed). Fixed BOTH sides: the tests pin their
  environment hermetic (`clearLogDirEnv`, `t.Setenv` restores afterwards)
  and the go-test/go-vet/go-build gates clear both overrides in their own
  child process. Full suite re-run WITH the CI-style leaks: 42 packages ok.
- **build-macos RED (no .app.zip again) — link-profile repair + named
  failures**: the in-script gates ran bare `go test/vet/build` without the
  repository-canonical `goffi_static` tag and without pinned CGO. Without
  the tag, the goffi v0.6.8 dynamic-loader path fails to link
  (reproduced: "unhandled relocation ... SDYNIMPORT" for cmd/app-gogui and
  the ui/gogui, internal/studio, internal/transport/wails test binaries on
  linux/amd64; the purego/goffi fakecgo duplicate-`_cgo_init` link error on
  CGO-disabled darwin). build-macos.sh now pins `CGO_ENABLED=1` and
  `-tags goffi_static` for every Go gate (the profile the workflow's own
  parity steps already use), so the hosted lane links under the canonical
  profile regardless of runner defaults. The exact hosted macOS gate of
  run 45532045379 remains at the hosted-evidence boundary (job logs need
  admin auth); the repaired diagnostics chain now NAMES the failing gate.
- **Invisible diagnostics class closed (no exit 1 without a specific
  explanation)**: `internal/cilog` extracted compiler diagnostics only
  when the tool printed a severity token; go build/link errors
  ("path.go:42:5: undefined: X", "link: duplicated definition of symbol",
  clang "Undefined symbols for architecture arm64:", goffi stub
  "unhandled relocation") fell through unrecorded — the exact reason both
  failing lanes produced almost no consolidated-log records. New contract
  rules (records_linker_test.go pairs every rule with negative cases) and
  conservative guards (URLs never parse as positions; generic
  no-severity positions only for known compiler source extensions).
- **Self-describing gate failures**: fail_gate (build-macos.sh) and
  Fail-Gate (build-windows.ps1) now emit an explicit, extractable
  "ERROR: gate <name> FAILED" record beside the captured output, so a
  failing gate whose tool output matches no diagnostic pattern still
  lands in the consolidated log with its name.
- **Adaptive web-shell platform layer** (structure applied from the
  "Adaptive Wails UI Platform" blueprint, 25 Nov 2026): the workspace is a
  CSS container (`workspace-root`) with the blueprint's four screen
  classes (compact < 640, medium 640-1023, expanded 1024-1439,
  wide 1440+); pane-level container queries adapt the grids; pointer-
  media touch contract (44 px minimum targets on coarse pointers, larger
  scroll bars); pane scroll surfaces get touch-action/overscroll/
  momentum behavior plus pointer-drag panning (wireDragScroll — mouse,
  pen and touch-native fallback); reduced-motion respected.
- **Download size and download status in the web shell**: the Wails
  facade now owns the same real mediatools manager the go-gui shell uses
  (`GetMediaToolsStatus` / check / install-in-background / cancel; real
  JSON-tagged mediatools.Snapshot — state, stage, downloadedBytes,
  totalBytes, bytesPerSecond, pack). The downloads pane renders the real
  file size, progress bar, transfer speed and lifecycle actions; no
  synthetic bytes (contract-tested in service_media_test.go).
- **Action bumps (SHA-pinned, tag-verified via git ls-remote)**:
  msys2/setup-msys2 v2.33.0 -> v2.34.0
  (3c51bf698df1e37b2261f53cb67797b97761185c);
  github/codeql-action init/analyze v4.39.3 -> v4.39.4
  (e0462179768953fd6790193e15caaef674ff709e, four sites).
  actions/setup-go was already at the target v7.1.0: the pinned SHA
  d8cbb8045d7f43706b9177cceb36c1f91a6644d5 IS the official v7.1.0 tag
  (verified) — no change needed. golang.org/x/net 0.62.0->0.63.0,
  fyne.io/fyne/v2 2.8.2->2.8.3 and chromedp/chromedp 0.23.1->0.24.0 +
  cdproto 0.160.3->0.160.8 are NOT APPLICABLE to this tree: x/net
  contributes zero packages (only stdlib vendor copies are built; the
  module graph selects v0.60.0 transitively via wails), fyne is fully
  retired with the enforced check-no-fyne gate, chromedp/cdproto are not
  in the module graph. Adding unused modules to satisfy a version string
  would violate the minimal-dependency contract; recorded instead.

## Run 45455106994 repair — run-manifest env desync (collect-logs red), complete emergency-fallback verdicts, iconutil `.iconset` source-name contract, license pointer (2026-11-25)

- **collect-logs ROOT CAUSE (run manifest MISSING, collector rc=2, emergency
  fallback)**: the run-45347124889 update removed the iOS job, its manifest
  env rows from build.yml and the iOS job rows from the manifest schema —
  but left `RESULT_IOS` / `DOWNLOAD_IOS` in `write-manifest.py`'s
  `REQUIRED_CALLER_RESULTS` / `REQUIRED_CALLER_DOWNLOADS`. On every hosted
  run the manifest step then failed closed ("required environment variable
  RESULT_IOS is empty or unset") BEFORE writing `ci-parts/manifest.json`,
  the collector's `[ -s ]` guard refused (rc=2), the emergency fallback
  published an UNVERIFIED report and collect-logs went red with the
  run-42376176493 signature ("the manifest step did not create it"). The
  local H30 fixture masked the desync by still exporting the iOS names —
  first fixture executed with the real env set reproduced the failure
  exactly (rc=2), and the repaired writer passes with build.yml's exact
  five-platform env. The retired tuples are gone, and a NEW H33 parity
  fixture in `test-ci-plumbing.sh` parses build.yml's manifest-step env
  block and asserts BOTH directions (workflow env == writer tuples, iOS
  stays retired), so a future platform addition/removal cannot desync the
  pair again.
- **emergency-fallback verdict completeness**: the fallback step passed
  only preflight/windows/linux conclusions to `emergency-report.sh`, so a
  red macOS or Android lane produced NO record in an emergency report —
  run 45455106994's `build-macos` failure was invisible in the consolidated
  log (exactly the "exit without specific explanations" class). The step
  now passes all five platform conclusions; verified locally that a
  manifest-missing fallback emits the macOS record
  (`platform=macos-arm64|job=build-macos`) alongside windows.
- **build-macos package-macos ROOT CAUSE (follow-up)**: iconutil's
  documented contract requires the SOURCE DIRECTORY to be a `.iconset`
  folder; the gate pointed it at `assets/icon/iconset` (no suffix), so the
  run-45347124889 dimension repair alone still left the conversion failing
  and no `.app.zip` was produced. The gate now copies the validated set to
  `dist/AppIcon.iconset`, converts from there, and every failure mode
  (failed copy, iconutil exit, missing/empty output) carries an explicit
  ERROR line instead of an opaque pipefail death.
- **build-windows staging proof**: the run-45347124889 filesystem-derived
  stage-portable body and the license-identity preconditions were executed
  for the first time through the REAL Capture-Step child-pwsh mechanism
  (pwsh 7.4.6, StrictMode 3.0, exit epilogue) against a simulated job
  workspace: staging green with the full 8-file tree, license byte-identity
  green, and the negative control (missing `bin/app-gogui.exe`) fails rc=1
  with the loud self-describing ERROR. The lane's remaining red in this run
  is upstream of staging; with the collector fixed, the next hosted run
  names the failing gate in the consolidated report.
- **LICENSE**: a root `LICENSE` pointer file was added (GitHub
  discoverability) explicitly deferring all legal authority to
  `docs/license.md`, the sole licensing artifact (Parsaetak Proprietary
  License v1.1); the readme License section states the pointer contract.
- **iOS removal completion**: `scripts/build/build-ios.sh` still existed in
  the tree (the run-45347124889 deletion did not survive the squash into
  main) even though the workflow, manifest, collector mapping and roadmap
  all record the lane as removed; the orphan is deleted and the tree now
  matches the documented state everywhere.

## Run 45347124889 repair — dsp race-gate timeout, P7 repo-root fixture, Windows staging child-safety root cause, macOS iconutil contract, go-gui v0.99.1, iOS removal, drag-to-scroll, logging override (2026-11-24)

- **build-linux go-test + go-test-race ROOT CAUSE (both records one
  cause)**: the CPU-bound dsp suite (85 tests over 16 s multi-resolution
  fixtures) exceeded the race gate's 480 s budget on 2-core hosts —
  reproduced locally (`panic: test timed out after 480s` inside
  `Analyzer.Process`); the go-test record was the collector deriving a
  second `package failed` row from the same `FAIL` line (its parser
  labels any `FAIL <pkg>` line tool=go-test). All 85 top-level dsp tests
  now run `t.Parallel()` (self-contained: no t.Setenv, no subtests, no
  AllocsPerRun, package state read-only) — the exact hosted race-gate
  command finishes in 388 s locally on 2 cores, inside the budget.
- **preflight P7 ROOT CAUSE**: `Test-ResolveRepoRoot.ps1` fixture R8
  pinned the six-RequireRepoRoot-gate era; the run-45297707372
  ship-the-shell repair added a legitimate seventh root consumer
  (`build-shell-resource`: windres + app.rc paths through `$repoRoot`,
  no helper import). The fixture follows the live architecture (7 call
  sites, an exact empty-helper lookahead variant) — first local
  execution ever (pwsh 7.7.0 installed in the sandbox), pass=11 fail=0.
- **build-windows staging ROOT CAUSE (the lane's five failing gates,
  one cause)**: the stage-portable gate body read the parent-only
  `$shellOk` variable. Capture-Step serializes every gate into a CHILD
  pwsh process whose PowerShell surface is only the generated script
  text, so under `Set-StrictMode -Version 3.0` the read threw "The
  variable '$shellOk' cannot be retrieved because it has not been set."
  — a message with no "error" substring, which the filtered diagnostic
  log therefore never showed (same parent-only-variable class as run
  41915116613's `$goTags`; the CLI/shell binaries themselves passed
  validate-pe/validate-pe-gui around the failed copy). The gate now
  derives the shell-exe state from the file system; staging gained
  per-file source asserts, a bounded transient-sharing-violation retry
  (logged per attempt) and full try/catch self-describing failures;
  verify-package-license gained missing-input preconditions. New P13
  fixture (`scripts/ci/tests/audit-gate-bodies.py`) audits all 26 gate
  bodies for parent-only references — the class is now structurally
  guarded.
- **build-macos package-macos ROOT CAUSE (the missing .app artifact)**:
  the tracked iconset violated the iconutil contract —
  `icon_512x512@2x.png` carried 512x512 pixels (must be 1024x1024),
  five canonical names were missing, and a non-standard
  `icon_64x64.png` was present; the gate died inside iconutil under
  `set -Eeuo pipefail` and no artifact was produced (the "No files were
  found" upload error). `gen_icon.py` now emits exactly the documented
  Apple iconset table (10 entries, dimension-correct @2x naming), and
  `build-macos.sh` validates every entry (name + pixel dimensions via
  sips) BEFORE iconutil runs, so a regression is a per-file diagnostic
  instead of an opaque exit.
- **go-gui v0.98.0 -> v0.99.1** across go.mod and every reference
  (workflow comments, docs, package docs). v0.99.0's Windows GL->CPU
  renderer fallback verified live (the sandbox smoke logs
  `gl: no GPU context; drawing with the CPU renderer` and renders).
- **Drag-to-scroll everywhere**: `DragScroll` wired on every scroll
  surface (all workspace panels, studio rail, studio main pane) — a
  finger or a held pointer pans the content directly (go-gui #783; a
  tap still reaches the child; the touch pan fallback skips DragScroll
  containers so one finger never scrolls twice). Complements the
  existing class-resolved scroll bars, wheel multiplier and
  scroll-to-top behavior.
- **iOS removed everywhere (not a supported target at this stage)**:
  the `ios-compile-smoke` workflow job, `scripts/build/build-ios.sh`,
  the gomobile glue build tags (`//go:build android` / `//go:build
  !android`), the run-manifest writer rows, the collector job/platform
  mappings, the plumbing fixture expectations, the readme platform
  table row and a roadmap note. Android stays the REQUIRED product
  gate (real arm64 APK).
- **Logging override contract repaired**: `logging.Bootstrap` now
  honors `SHEYTAN_LOG_DIR` exactly like `logging.Dir()` — the build
  scripts route runtime logs into `ci-logs/app-logs` through that
  documented variable and the previous layout-only path silently
  ignored it (regression test `TestBootstrapHonorsLogDirOverride`).
- **pwsh-availability parity (two stale fixtures exposed and
  repaired)**: with pwsh 7.7.0 on PATH for the first time,
  `test-ci-plumbing.sh`'s pwsh group actually ran: D23b still asserted
  the pre-run-44648357437 `go test $goTags ./...` line (updated to the
  live `-skip` form) and H30's download-count matched the pre-iOS-removal
  manifest (6 -> 5). Suite now PASS=22 FAIL=0.
- **Verification (linux/amd64, go1.27.4, 2 vCPU)**: gofmt clean; tidy
  -diff clean; `go mod verify` all modules verified; CI-canonical build
  + vet green; full suite 42 packages ok / 0 FAIL; race green on
  dsp (388 s), gogui, logging, cilog, app-gogui; actionlint 1.7.12 +
  shellcheck 0.10.0 clean on both workflows (documented ignores);
  fixture suites green (expression 4/4 negative controls,
  docs-consistency 5/5, verdict-expression, sanitizer-portable 6/6,
  package-status 20/20, package-gates 19 PASS / 0 FAIL / 1 NOT RUN,
  ci-plumbing 22/22); Xvfb smoke exit 0 (60 frames, backend=cpu
  gpu=none) with the full banner -> phases -> exit log chain; Windows
  cross-compiles green (CLI pure + shell mingw-CGO GUI-subsystem), and
  the FULL icon-on-executable chain exercised locally (windres ->
  resource.syso -> linked .rsrc, CLI console(3) / shell GUI(2)
  verified from the produced PE bytes). Hosted rerun of all four lanes
  is the honest NOT RUN boundary (no push authorized).

## Run 45297707372 repair — Windows ship-the-shell, first-byte crash logging, android gomobile lifecycle glue, preflight shellcheck parity, icon on the executable, scrolling/download/touch UX (2026-11-24)

- **Windows "app did not open and recorded no logs" ROOT CAUSE (the
  reported defect)**: the Windows package shipped ONLY
  `sheytan-music-visualizer.exe` — the CLI AUTHORITY, whose own
  documentation says "It never opens a window" — linked with
  `-H=windowsgui`. Double-clicking it showed nothing: no window (the
  CLI opens none by design) and no console (the GUI subsystem has
  none). The product desktop executable is now the native Go-Gui shell
  `app-gogui.exe` (GUI subsystem, staged first), the CLI stays the
  console-subsystem scripting/self-check companion,
  `validate-pe` asserts console(3) on the CLI, and the new
  `validate-pe-gui` gate asserts GUI(2) + an `.rsrc` resource section +
  the VERSIONINFO product name on the shell binary — both at build
  time and on the extracted package bytes.
- **Icon on the EXECUTION FILE**: new tracked brand assets
  (`assets/icon/icon.png` 512px, `assets/icon/icon.ico` 7 sizes,
  `iconset/` for macOS) generated deterministically by
  `scripts/assets/gen_icon.py` from the design token palette (obsidian
  plate, inverted pentagram in infernal red, ember ring, gold horn
  caps — matching `internal/worldassets` sigil geometry).
  `internal/appicon` embeds them (consistency-tested against the
  tracked source). `build-windows.ps1` compiles
  `assets/windows/app.rc` (1 ICON + BETA VERSIONINFO) with windres into
  `cmd/app-gogui/resource.syso` (gitignored, generated per build) so
  Explorer/taskbar/shortcuts carry the mark and metadata; the gogui
  window uses `WindowCfg.IconPNG`; the Linux package stages
  `icon.png` + a freedesktop launcher entry
  (`packaging/linux/sheytan-music-visualizer.desktop`, hicolor 512);
  the macOS bundle builds `AppIcon.icns` from the iconset via iconutil
  (BLOCKED-recorded when absent) and ships the shell as
  CFBundleExecutable (the CLI becomes a companion binary inside
  `Contents/MacOS/`); gomobile reads `cmd/app-gogui/assets/icon.png`
  for the APK launcher icon.
- **First-byte crash logging**: `cmd/app-gogui/main.go` now opens the
  runtime log BEFORE anything else (`logging.Bootstrap`, never fatal),
  writes the startup banner (version/commit/go/os/arch/pid/data
  mode/log path) as the first record, tees stderr into the log
  (`TeeStderr` — a GUI-subsystem process without a console now
  persists what a console process would print), logs every startup
  phase in `gogui.Run` (design tokens, data layout, studio service,
  renderer selection, window created — each failure with its reason),
  persists every recovered panic as
  `crashes/crash-<utc>.txt` + an ERROR record (`WriteCrashReport`),
  and records the process exit code (`LogExit`). Honest boundary
  (documented in docs/TROUBLESHOOTING.md): a panic on a non-main
  goroutine terminates via the Go runtime whose OS-level stderr handle
  cannot be redirected on a GUI-subsystem Windows build.
- **Android required-APK gate repair (run 45297707372 root cause,
  reproduced locally against NDK r28c 28.2.13676358 + the pinned
  x/mobile revision)**: gomobile REFUSES to package a main package that
  does not import `golang.org/x/mobile/app`
  (`cmd/gomobile/build.go` symbol check; the NativeActivity/UIKit glue
  is linked only when the app imports it). The glue now lives in
  `cmd/app-gogui/gui_mobile.go` (`//go:build android || ios`): it
  imports `golang.org/x/mobile/app` and runs the real lifecycle loop
  (`app.Main(func(app.App))`). Runtime scope stays honest: go-gui's
  android delivery is the Kotlin GLSurfaceView host pattern (its
  backend panics on the desktop Run path), documented as a later
  slice; the APK is the experimental compile-class carrier (structure,
  identity, ABI, signature — never a runtime claim). Verified locally:
  `gomobile build -target android/arm64 -androidapi 31` now exits 0
  with `lib/arm64-v8a/libapp_gogui.so` + manifest. The APK step also
  gained `emit_error` evidence plumbing
  (`ci-logs/android-apk-build-errors.log`) so any future gate failure
  carries its own origin into the consolidated report.
- **Preflight shellcheck parity (run 45297707372 root cause)**: the
  `codeql.yml` emergency-fallback step computed a `result_codeql`
  variable it never consumed (shellcheck SC2034). actionlint runs its
  shell-check integration only when shellcheck exists — hosted runners
  preinstall it, local environments usually do not, which is exactly
  why the finding appeared ONLY hosted while local runs were "clean".
  The unused variable is removed. actionlint 1.7.12 WITH shellcheck on
  PATH is now the local verification parity requirement.
- **Scrolling (all sections)**: every workspace panel, the studio
  rail and the studio main pane use a class-resolved visible
  scroll bar (`ShellTheme.ScrollbarCfgForWidth`: 14dp thumb on
  phone/tablet, 10dp on desktop/wide, rounded accent thumb over the
  surface ink, 40dp minimum thumb) replacing the nearly invisible 7dp
  theme default; the app wheel step (`ScrollMultiplier`) rises from
  20 to 32px per wheel line; switching destinations scrolls the new
  panel back to its top instead of restoring the previous section's
  leftover offset.
- **Download size/status (engine updates)**: the Media Tools & Codecs
  panel shows the LIVE download line — transferred bytes, total (when
  the server provides one), percent and measured speed — plus the bar
  when the total is known and an explicit "size unknown" line when it
  is not; the not-installed / update-available / repair-needed states
  surface the pinned pack's compressed/installed size estimates before
  the user chooses to download.
- **Touch friendliness**: destination tabs and command buttons also
  meet the class minimum WIDTH (a narrow strip can no longer shrink a
  tab below the touch target); the class-resolved scroll bar sizing
  above completes the touch scroll story.
- **Version**: the product label remains BETA everywhere
  (buildinfo authority, VERSIONINFO string table, Info.plist,
  .desktop entry).

## Run 45182658992 repair — Android goff tag conflict, Windows CRLF log writer, preflight evidence plumbing, world assets + Blender export, responsive space management, cache disk budget (2026-11-24)

- **Android required-APK gate repair (`.github/workflows/build.yml`)**: the
  `goffi_static` tag added in the previous session is exactly what made
  run 45182658992's APK build fail with three goff v0.6.8 compiler
  errors (`errno_static.go` ErrnoFnAddr redeclared; `errno_android_cgo.go`
  other declaration + undefined `dl.AndroidErrnoAddr`). Root cause is an
  upstream build-tag inconsistency: `errno_android_cgo.go` matches
  `android && cgo && arm64` without a `!goffi_static` guard, while the
  `dl.AndroidErrnoAddr` symbol it calls only exists under
  `android && cgo && arm64 && !goffi_static`, and `errno_static.go` also
  matches `goffi_static && android && arm64` — with CGO_ENABLED=1 AND the
  tag, both files compile and the package cannot build. Reproduced
  locally with an aarch64 cross toolchain: with the tag the exact three
  hosted errors appear; without the tag the goff android+cgo path
  (dl_android_cgo.go C wrappers) compiles clean. The tag remains a
  DESKTOP link requirement only. Additionally, goff v0.6.8 ships android
  implementations for arm64 ONLY, so the build target is now
  `android/arm64` (matching the gate validator and the artifact name)
  instead of a universal APK that can never compile with the linked GPU
  renderer profile.
- **Windows ASCII-log-contract repair (`.github/workflows/build.yml`)**:
  the "Verify UCRT64 toolchain" step wrote `ci-logs/windows-compiler.log`
  through `Tee-Object`, which terminates every written record with CRLF
  on Windows — the exact "521-class control-byte" defect that
  `scripts/ci/Capture-Step.ps1` documents as forbidden for ci-logs
  writers. Every Windows run that wrote that file therefore failed the
  byte-level "Validate ASCII log contract" gate (runs 45097038674 and
  45182658992), independent of any gate-crash downstream effect (the
  previous session's assessment). The file is now written through
  `[System.IO.File]::WriteAllText` with explicit LF-only content and
  UTF-8 without BOM (the Capture-Step discipline); console passthrough
  and the fail-closed sanitizer-unavailable branch are unchanged.
- **Preflight evidence plumbing (`.github/workflows/build.yml`)**: the
  static-validation step's four sub-gate error lines were printed only
  to the step log, so a hosted sub-gate failure leaves the consolidated
  diagnostics with a bare "step conclusion failure" and no origin (the
  observed preflight signature of both runs). Every sub-gate error now
  also lands in `ci-logs/static-validation-errors.log` via an
  `emit_error` helper (ASCII-pure; the fixture-acceptance message lost
  its em-dash), which travels with the preflight log part into the
  consolidated report. All locally reproducible sub-gates re-verified
  with the pinned tools after the workflow edits (actionlint 1.7.12 with
  the repository ignore set: clean on both workflows; negative fixture
  still rejected, exit 1).
- **New `internal/worldassets`**: the canonical 3D world asset catalog —
  five Luciferian sigils (inverted pentagram, horned mark, serpent coil,
  inverted cross, eye of the abyss), three ritual trees (dead conifer,
  twisted oak, cypress column) and five floor variants (obsidian tile,
  cracked earth, ritual circle, bone grid, mirror water) as
  deterministic unit-space geometry (outlines, segment skeletons,
  bounded pattern descriptors). Pure data, contract-tested (catalog
  invariants, family coverage, determinism, validator rejects).
- **`internal/mvplan` wiring**: new element kinds (sigil, tree, floor),
  per-element `Asset` bindings chosen deterministically from the
  catalog, per-chapter `Floor` selected by environment, and
  sigil/tree motion classes. Existing bounds (24/chapter, 480 total,
  96 chapters) are unchanged and still enforced.
- **New `internal/worldexport` + CLI `--world-export-obj`**: the
  Blender-friendly round trip. A world-plan JSON document exports to a
  Wavefront OBJ + MTL pair (y-up, 1 unit = 1 meter, one named object per
  element, tiled chapter floor quads, extruded sigil prisms, tree line
  skeletons, token-derived materials). Verified end-to-end locally with
  a real plan (27 objects, 3360 vertices, 684 faces, 456 lines, 5
  materials) and honest failure paths (missing/malformed plan, missing
  output path, zero-element plan all fail with actionable errors).
- **Studio world-plan persistence**: after each successful v3 analysis
  the plan JSON is written to `world-plans/<fingerprint>.json` (atomic
  tmp+rename; one document per track, overwritten on rebuild; the path
  is exposed via `Studio.WorldPlanPath()` and reported in the
  analysis-done event). This is the per-track premade music-video
  document users and the CLI consume.
- **Cache disk budget (`internal/audio`, studio wiring)**: new
  `Cache.Sweep(keep, maxBytes)` + `audio.CacheBudgetBytes` (4 GiB) —
  orphaned cache families (tracks no longer loaded) are deleted oldest
  first until the byte budget holds; the kept/active family is never
  touched; best-effort with the outcome reported in the import-done
  event, never silent and never failing the import. Contract-tested
  (oldest-first ordering, budget stop, keep-protection, within-budget
  no-op).
- **Responsive space management (`ui/gogui`)**: new token-driven
  `ShellTheme.SpacingForWidth` + per-frame `SetSpacingForWidth` next to
  the touch-target resolution. Phones/tablets get roomier bars, panels
  and rows (touch-friendly); desktop/wide tighten vertically for a
  denser professional workspace; horizontal gutters never collapse. The
  command bar, status strip, tab strip, scroll panels, surface boxes and
  compact control rows all compose from the resolved profile — covered
  by `TestSpacingProfileForWidth` + `TestSpacingDefaultsArePhoneSafe`.
- Full CI-canonical suite (goffi_static): 41 packages ok, 0 FAIL; race
  green on every touched package; `go vet` clean; `gofmt -l .` empty;
  tidy/verify clean; windows/amd64 cross-compiles green; actionlint
  clean on both workflows after all edits.

## Run 45097038674 repair — Windows license-gate fix, Android APK gate fix, dependency upgrades, touch-safe UI, per-track 3D world plans (2026-11-23)

- **Windows post-archive license gate repair (`scripts/build/build-windows.ps1`)**:
  the documentation relocation (previous session, root keeps only
  `readme.md`) moved `license.md` to `docs/`, and the staging side was
  updated — but the post-archive `verify-extracted-package` gate still
  hashed the root path. `Get-FileHash` on the now-missing root file
  failed the gate closed on run 45097038674 (`gate verify-extracted-package
  failed with exit code 1`), taking the "Build and verify Windows x64
  desktop app" step, the ASCII-log-contract step and the required job
  down with it. The gate now compares the distributed copy against
  `docs/license.md` (Join-Path via the gate's resolved repo root).
- **Android required-APK gate repair (`.github/workflows/build.yml`)**:
  two stacked defects. (1) The gomobile build ran without build tags, and
  without `goffi_static` the oto android driver does not compile
  (`undefined: oboe.Play/Suspend/Resume` in `driver_android.go`) — proven
  locally by cross-compiling `./cmd/app-gogui` for `android/arm64` with
  and without the tag; the tag is now passed (the CI-canonical profile
  everywhere else in the repository). (2) The job only PROBED for an NDK
  while the required gate needs one; the step now provisions a pinned NDK
  revision through the runner's sdkmanager when none is pre-installed
  (fail-closed with actionable diagnostics, identity recorded in the log).
- **Dependency upgrades (user-requested, dependabot branches confirmed)**:
  `astral-sh/setup-uv` `10.3.3` → `10.4.0`
  (`1db35dd8eee11c5894872e0b383ae6c406cf738d`), `actions/setup-go`
  `7.0.0` → `7.1.0` (`d8cbb8045d7f43706b9177cceb36c1f91a6644d5`, 9 sites:
  build.yml + codeql.yml), `github.com/gogpu/gputypes` `0.8.2` → `0.9.1`
  (`go mod tidy` clean, CI-canonical build and `go vet` green with the
  new graph). actionlint 1.7.12 and zizmor 1.32.0 re-run locally clean on
  the updated workflows.
- **Touch-safe UI (token applied)**: the token document has declared
  `touchTargetMinDp` per responsive class (48 dp phone/tablet, 32 dp
  desktop/wide) since its introduction, but no Go code applied it —
  interactive targets could shrink below the documented minimum. The
  shell now resolves the class minimum every frame
  (`ShellTheme.SetTouchTargetForWidth`) and every shell button
  (tab strip, command bar, button rows, template actions) enforces it
  through `MinHeight` (plus `MinWidth` for the tab reorder controls), so
  the interface stays touch- and phone-friendly and remains
  touch-friendly on big screens. Covered by `TestTouchTargetForWidth`.
- **Per-track 3D world plans (`internal/mvplan`, wired into `internal/studio`)**:
  the "premade music video exclusively for each audio track" slice: after
  the v3 analysis completes, the studio derives a deterministic world
  plan from the measured analysis + Song DNA — chapters from detected
  structural sections (documented single-chapter fallback when the
  structure layer is unavailable), world elements (monolith / ring / gate
  / pillar / current / ember-storm / mirror-shard) with bounded budgets,
  seeded generative placement that is stable per track (seed mixes the
  DNA seed with the track fingerprint), camera choreography beat-synced
  only when the rhythm layer measured one, lighting from measured
  warmth/palette, and an explicit long-audio policy (streamed section
  render; export 8 h bound reported honestly). The builder consumes only
  the analysis document — never PCM — and is O(sections) with capped
  element counts, proven by a 6-hour-track test (bounded world) and a
  9-hour-track test (honest out-of-bound flag). Determinism, coverage,
  degradation notes and JSON round-trip are contract-tested.
  The plan is DATA for the renderers; audio reactivity remains the
  renderers' job (no fake reactivity was added).

## Runs 45042834040 + 45042834042 repair — build/CodeQL green, diagnostic format upgrade, UI readiness (2026-11-23)

- **Android universal-APK compile repair (`internal/mediatools/archive.go`)**:
  the untyped `3 << 30` archive-bomb bound overflowed a 32-bit `int` at
  both `fmt.Errorf` call sites, breaking every 32-bit-ABI leg of the
  gomobile universal build (run 45042834042, build-android). The bound is
  now typed `int64` (unchanged value; `ExtractResult.Bytes` was already
  `int64`), verified by cross-compiling `android/arm`, `windows/386` and
  `linux/arm64`.
- **Rotated FFmpeg pin repair (all four pin sites)**: the pinned BtbN
  autobuild release `autobuild-2026-11-08-12-35` was removed upstream, so
  both desktop lanes 404'd `media-tools-pinned-install` and
  `verify-extracted-path-with-spaces` (run 45042834042). The pin moved to
  the newest existing autobuild `2026-11-22-12-36`
  (`ffmpeg-n9.0.2-61-gd59078794d`, new SHA-256 digests) in
  `scripts/ci/ensure-pinned-media-tools.sh`, `scripts/ci/MediaTools-Pinned.ps1`,
  `internal/mediatools/manifest.json` and `packaging/FFMPEG-TOOLS-PROVENANCE.md`;
  the observed binary (`ffmpeg version n9.0.2-61-gd59078794d-20261122`,
  GPL buildconf, no nonfree, libx264/x265 present) was verified from the
  archive itself. A 404 now names the rotation cause and the exact re-pin
  procedure in both provisioners.
- **CodeQL collection repair (run 45042834040)**: a zero-byte consolidated
  report from a collector that exited 0 (a clean run with zero
  diagnostics) was misclassified as a missing report, tripping the
  emergency fallback and failing the collection job; the fallback then
  emitted bogus `workflow conclusion: unknown` records for build.yml jobs
  that do not exist in the codeql workflow (profile-blind
  `emergency-report.sh`). The empty report is now valid exactly when the
  collector completed, and the fallback derives job conclusions from the
  declared manifest jobs (profile-correct) plus explicitly passed
  `--result-*` arguments only.
- **CodeQL artifact parity (run-45042834040 user request)**: the CodeQL
  consolidated report is now named `SHEYTAN-Music-Visualizer-all-logs.txt`
  and uploaded with `archive: false` — a plain-text download, identical to
  the build log delivery, no ZIP wrapper.
- **Diagnostic format upgrade (`internal/cilog`)**: the "better output
  format for faster and more accurate updates" pass — records now carry a
  `hint=` field with the known-root-cause next action (overflow, rotated
  pin, missing APK, missing artifact path, CodeQL no-compile), compiler
  positions from GitHub annotation properties and embedded
  `path:line:col` forms are extracted into structured
  `file`/`line`/`column` fields with `source=EXACT`, and finding records
  no longer invent a misleading `exit=0` (exit is omitted when the
  diagnostic carries no process exit code). Enforced by new contract
  tests; the emergency fallback emits the same schema.
- **Stale CI fixture repair (`scripts/ci/tests/test-ci-plumbing.sh`)**:
  four pre-existing red fixtures repaired to assert the implemented
  contracts (the renamed `ios-compile-smoke` job in the collector
  `needs`/manifest assertions, the record-format emergency report, the
  current `NEVER_STARTED` message, the required build-android manifest
  flag): 20 pass / 0 fail.
- **UI/UX readiness (`ui/gogui`, `internal/presentation`)**: the MRU
  import-path list — the documented manual fallback next to the native
  file dialogs — now persists across restarts through the versioned
  workspace-layout store (additive optional v1 field, sanitized on load
  and save: bounded, deduplicated, hostile entries dropped, never
  fatal). Race-tested.
- **Documentation relocation**: all root `.md` files moved into `docs/`
  (the repository root keeps only `readme.md`), with every packaging,
  workflow, test and comment reference updated; the package still stages
  the canonical `license.md` (now sourced from `docs/license.md`).

## Run 44462492262 work order — Go-Gui + GoGPU + Wails shell architecture (2026-11-19/20)

- **Shell architecture**: one toolkit-free Go application core
  (`internal/*`, unchanged ownership rules) with TWO alternative
  presentation shells and ONE renderer subsystem behind an explicit
  contract. No shell owns another shell's window or widget tree; the
  product never starts both shells in one session.
- **`ui/gogui` + `cmd/app-gogui` (new)**: the native Go-Gui shell on
  Gio (`gioui.org v0.10.3`) — one top-level window, top command bar,
  the eleven canonical workspace tabs (Home, Studio, Worlds,
  Templates, Library, Export, Requirements, Downloads, System Files,
  Settings, Diagnostics), responsive breakpoints from the design
  tokens, the CPU-frame preview bridge over the real
  `internal/render` renderer (bounded buffers, stale-session guard,
  honest backend evidence), command dispatch over the shared command
  IDs, `--smoke N` windowed runtime evidence mode, `--self-check`,
  `--version`, `--build-info-json`.
- **`internal/transport/wails` + `cmd/app-wails` + `frontend/wails/dist`
  (new)**: the Wails v3.1.0 web shell as a clearly isolated, buildable
  vertical slice — a validated DTO-only Go service facade, embedded
  token-driven vanilla HTML/CSS/JS frontend, `/api/*` JSON endpoints
  for every facade capability. Built cgo-free in the
  `purego,sheytan_nogpu` profile for linux/windows/darwin; the profile
  renders through the honest CPU renderer (the gogpu fakecgo stack and
  Wails' purego fakecgo cannot link into one binary — documented in
  `internal/render/gpu_unlinked.go`).
- **`design/tokens.json` + `design` package + `internal/presentation`
  (new)**: the canonical framework-independent token document
  (obsidian/crimson/ember/gold identity, Subtle/Ritual/Infernal
  intensity presets, reduced-motion/reduced-glow, breakpoints,
  accessibility contrast pairs) and the shared shell contracts:
  11 navigation destinations, stable command IDs, typed event
  envelopes with bounded coalescing delivery, versioned DTOs, and the
  versioned workspace-layout store with corrupt-state recovery and
  v0→v1 migration.
- **Fyne removed**: `ui/fyne` deleted after the replacement surface
  reached parity; `go.mod`/`go.sum` carry no Fyne reference;
  `cmd/sheytan-music-visualizer` is now the toolkit-free CLI authority
  (version / build-info-json / self-check / export-cli; the desktop
  shells have their own entry points). `scripts/ci/check-no-fyne.sh`
  enforces the removal in preflight.
- **`internal/perfpolicy` (new)**: the persisted performance-mode
  store moved out of the deleted Fyne package into the toolkit-free
  core (same corrupt-document-is-error semantics).
- **`internal/render` build profiles**: `Preference`, `ParsePreference`
  and helper contracts moved to profile-neutral files; the
  `sheytan_nogpu` profile (`gpu_unlinked.go`) provides the honest
  GPU-unlinked fallback (exact reason in `BackendInfo`, CPU selection,
  nothing reported detected/available/executed).
- **CI capture/sanitizer repair (run 44462492262 failures)**:
  `scripts/ci/capture.sh` no longer uses `sed` at all (BSD-safe):
  the canonical sanitizer is the new `cmd/cisanitize` (Go,
  SanitizeAndRedact with credential/token redaction), with a
  byte-exact pure-stdlib Python fallback
  (`scripts/ci/sanitize_bytes.py --self-test`). Windows producers
  write LF-only logs through `scripts/ci/Write-SanitizedChunk.ps1`;
  `Capture-Step.ps1` and `Invoke-CapturedProcess.ps1` never emit CRLF
  into ci-logs and route every chunk through the sanitizer chain;
  `Bootstrap-Logs.ps1` writes UTF-8-no-BOM LF content. Every
  ci-logs producer is routed at capture time; the byte-level
  validator stays strict. Sanitizer portability regression suite
  (`scripts/ci/tests/test-sanitizer-portable.sh`) runs in preflight
  and on the macOS/iOS jobs (BSD-safe).
- **Workflow**: preflight gains the Fyne-removal gate; all five
  platform jobs build the shells they own (Linux: native shell +
  Wails 3-target; Windows: both shells cgo-free; macOS: native shell
  + darwin Wails); Android gains a recorded gomobile APK attempt
  (no emulator claim — UNAVAILABLE is recorded); iOS gains a recorded
  simulator `.app` attempt with the device path recorded
  `BLOCKED_SIGNING_NOT_CONFIGURED`. Windowed smokes are EXPERIMENTAL,
  recorded, never faked.
- **Honesty notes**: the windowed gio smoke could not be exercised in
  the migration sandbox (gio maps no window under Xvfb there — silent
  block, recorded); compile, self-check, unit, vet and full-suite
  evidence is local and green; hosted-run status remains pending.


## Run 44094081531 work order - GitHub Requirements Manager core (2026-11-18)

- **`internal/ghreq` (new)**: the package-acquisition core for the
  GitHub Requirements Manager and Download Center. One resumable
  download engine (typed job states, bounded queue with typed
  saturation, global/per-host concurrency caps, cooperative pause,
  transient-only bounded retries with jitter, `Retry-After` surfaced
  without auto-retry); strict 206/Content-Range/If-Range resume
  validation with atomic sidecar persistence and safe 200-restart;
  EWMA throughput with a minimum-sample rule before any numeric ETA;
  closed validated requirements catalog derived from the mediatools
  provenance manifest; official GitHub REST discovery (latest stable,
  exact tag, bounded pagination, ETag caching, rate-limit state);
  deterministic platform asset selection (no first-pick, no source
  archives); HTTPS-only allowlisted origin policy with redirect
  validation, credential stripping and private-address dial refusal;
  integrity classification (pinned manifest digest / GitHub release
  digest / transport only) with a hard executable trust gate. 30
  tests, race-clean; wired into the platform go-test gates and the
  Linux race gate. No UI route yet (documented PARTIAL); no Git or
  source-control surface anywhere in the package.
- **Docs**: `docs/features/requirements-manager.md` added and indexed.
- **CI**: `./internal/ghreq/...` added to the `go-test-race` gate in
  `scripts/build/build-linux.sh`.
- **CI repairs (both pre-existing defects found by this session's
  local static runs, not caused by the new package)**:
  `scripts/build/build-linux.sh` package-size-budget restored to the
  90 MiB = 94371840-byte contract value the Windows gate, the script
  header comment and the D35 plumbing assertions own (the gate had
  silently tightened to 70 MiB; `test-ci-plumbing.sh` was red at HEAD
  because of it); `scripts/ci/tests/test-codeql-coverage-inventory.sh`
  current-tree expectation re-anchored to the HEAD inventory plus
  documented per-session additions (the run2-relative expectation had
  gone stale across several BETA commits and was silently red at HEAD).

## Run 44010666873 work order — bounded work orchestration, secure selected-file analysis (2026-11-17)

- **`internal/jobs` (new)**: the single app-owned bounded work
  scheduler. Queue classes A–I (real-time audio and UI deliberately
  NOT scheduled); hard lane ceilings (waiting 12/4/2/2/1/4/1, active
  2/2/1/1/1/1/1, total 26 waiting); typed admission outcomes
  (`accepted`, `coalesced`, `rejected_full`, `rejected_shutdown`,
  `rejected_unauthorized`, `rejected_budget`); job records with stable
  IDs, idempotency + newest-wins coalescing, stage-based monotonic
  progress, attempt/retry contracts (transient-only, bounded) and
  correlation IDs; weighted fair sharing (4/2/1/1/1) with borrowable
  shares and 30 s monotonic aging capped below the audio/UI classes;
  shared CPU-heavy budget `max(1, min(3, GOMAXPROCS/3))` adapting DOWN
  under pressure; per-lane memory ceilings and a global temporary-disk
  budget; panic containment at the worker boundary; bounded
  graceful/cancelling shutdown (never blocks forever on a
  non-cooperative job; stall is observable, never claimed as drained);
  a metadata-only JSONL job journal with atomic compaction and crash
  reconciliation (orphaned running jobs are marked `interrupted`,
  never implicitly successful, never resurrected). 24 tests, clean
  under `-race`, including the mixed-workload stress scenario and
  enqueue-storm accounting.
- **`internal/studio/jobs.go` + studio routing**: media import (decode)
  and DSP/Song-DNA analysis run on `audio_analysis`; first-play
  preparation (device open + canonical cache open) on
  `interactive_io`; offline export on `export` (1+1). All prior
  single-flight semantics and events preserved (existing test suite
  unchanged and green); queue-full paths return actionable messages.
  The play-event sink now runs on ONE bounded dispatcher goroutine
  (buffer 256) with inline delivery on overflow — previously one
  goroutine per event with no bound. `JobsOverview()` /
  `CancelJob()` / `SetSchedulerPressure()` expose the Job Center data
  model and pressure governor. `Close()` drains the scheduler within
  documented bounds.
- **`internal/fileaccess` (new)**: user-authorized, read-only, scoped,
  revocable selected-folder analysis. No elevation anywhere (asInvoker;
  no helper — none is needed to read files the user can already read).
  Authorization summary shown before any walk (roots, purpose, depth,
  count/byte/time budgets); 10-minute confirmation window; root
  identity (device+inode) re-checked at confirmation. Traversal is
  anchored to `os.Root` (openat containment): path traversal and
  symlink/junction escapes refused by the OS; symlinks/FIFOs/devices/
  sockets counted, never opened; paged directory reads; depth, file
  count, per-file, aggregate-byte and time caps with cancellation.
  Well-known sensitive locations (credential stores, SSH/GPG keys,
  wallets, browser logins/cookies, OS hives, dumps, `.env`/secrets,
  key containers) skipped by default; a direct selection requires a
  separate confirmation and still cannot bypass OS controls. Redacted
  bounded audit trail (labels + opaque scope IDs, classified errors,
  never full paths). 11 adversarial tests, clean under `-race`.
- **Docs**: `docs/architecture/queue-orchestration.md`,
  `docs/security/file-access-and-privileges.md`,
  `docs/operations/runtime-diagnostics.md` (canonical, indexed in
  `docs/INDEX.md`; docs-consistency gate green).
- Verification on commit `5b306dd` (Linux, Go 1.27.4,
  `goffi_static`): `go build ./...`, `go vet ./...` and the full test
  suite (`go test -skip '^TestPaletteReachesGPUShader$' ./...`) pass;
  `internal/jobs`, `internal/studio`, `internal/fileaccess` also pass
  under `-race`.

## v3 work order — dependencies, playback confirmation contract, xz matrix (2026-11-16)

- Dependencies (work-order item B, exact versions): `astral-sh/setup-uv`
  v8.2.0 → **v10.3.3** pinned to the verified full commit
  `68559e99cc807c1eb7e9238fd43a15bba460eec2` (tag→commit verified via
  `git ls-remote` during execution; comment updated; unrelated inputs
  untouched); `github.com/ulikunitz/xz` v0.5.15 → **v0.5.17** exactly
  (Go proxy-verified tag `6ead826b…`, 2026-09-19; v0.6.0 alphas
  deliberately not taken). `go mod tidy`/`verify`/`tidy -diff` clean;
  no other dependency churn.
- Playback (item C): the transport can no longer report `Playing`
  merely because a Play call was accepted. New states `Priming`
  (device started, confirmation pending) and `Ended` (natural
  end-of-track, previously a stuck "playing" at the total); promotion
  to `Playing` happens only once the processed-sample counter has
  actually advanced beyond the transition epoch; replay-after-end
  restarts from the start; every player spawn increments a session
  (generation) ID exposed via `ClockInfo.Session`. Structured
  lifecycle events (`play.preroll.started/completed`,
  `play.state.changed`, `play.position.advanced`, `play.eos`,
  `play.stop.requested`, `play.resources.released`, `play.error`) flow
  through `Transport.SetEventSink` → `Studio.SetPlayEventSink` into
  the runtime log; the UI also logs `play.requested` /
  `play.pause.requested`. No media bytes/titles/paths logged. Six new
  contract tests (plus all 17 pre-existing deterministic clock tests,
  none weakened) pass under `-race`; pause-during-priming, EOS,
  seek-at-end, session and event-stream behaviors pinned. Backend
  unchanged: Oto v3 (NOT GStreamer; no migration per rule 27).
- `internal/mediatools/xz_test.go` (new, 16 tests): the v3-required xz
  regression matrix against the real v0.5.17 code — round-trips
  (single/multi-block/empty/8 MiB), concatenated streams, truncation
  (documented lenient block-boundary case: never wrong data, never
  silent partial data), corrupt header/body, dictionary-cap bounds,
  writer Close-error propagation (constructor writes 24 bytes —
  measured), early/double Close, tar.xz extraction integration
  (happy/traversal/corrupt/non-xz), CRC64 end-to-end guarantee.
  Stable across `-count=25`.
- Security documentation (item A): `docs/security/CODEQL-ALERT-REMEDIATION.md`
  records the live OPEN alert inventory as `BLOCKED` with the exact
  access evidence (no credentials in the execution environment;
  unauthenticated API 403; web UI requires an authenticated session)
  — no alert count invented, no dismissal/suppression added,
  `codeql.yml` audited and unmodified. New `docs/DEPENDENCIES.md`,
  `docs/AUDIO-PLAYBACK.md`, `docs/RUNTIME-DIAGNOSTICS.md`;
  traceability extended with rows R25–R29 (work-order item V3-D).
- Verified on Linux x64 (Go 1.27.4, `goffi_static`, CGO): full build,
  `go vet`, `gofmt`, `go test ./...` (25 packages) all green; the
  built executable's `--self-check` passes end-to-end. Windows-native
  and real-audio-device verification remain hosted gates (no
  Windows/audio hardware in this sandbox); Cogent Core POC and the 3D
  vertical slice remain STAGED_WITH_GATE (no display/GPU here) — see
  the traceability ledger.

## Run 43767556517 repair + content-integrity milestone (2026-11-16)

Five confirmed CI defects fixed at root cause (no assertion weakening):

- `internal/mediatools` (Gates B/C): `InspectInstalled` resolved executable
  names from `runtime.GOOS` while the installer used the package-level
  platform pin — on Windows CI a verified install inspected as
  `not-installed`. One platform decision now owns the whole package
  (`paths.go`), with a host-agnostic regression test that reproduces the
  exact `state=not-installed` failure on any runner, plus corrupt-manifest,
  update-available, spaces/Unicode data-root and idempotent-remove tests.
- `scripts/ci/MediaTools-Pinned.ps1` (Gate D): the resolver emitted
  `Write-Output` progress strings, so callers received an `object[]` and
  StrictMode threw on `.Url`/`.BinDir`. It now returns ONE schema-validated
  `[pscustomobject]` (`Version, AssetURL, ArchivePath, SHA256, BinaryDir,
  FFmpegPath, FFprobePath, Platform, ArchiveFormat`), progress goes to the
  host stream, every consumer uses the authoritative fields, and the export
  proofs use the resolver's validated `FFmpegPath`/`FFprobePath`.
- `scripts/ci/tests/test-package-gates.sh` P6 (Gate A): the stale awk range
  (`/^    }$/` never matched) swallowed the rest of build-windows.ps1 and
  false-fired on other gates' legitimate `$LASTEXITCODE` reads; `echo | grep -q`
  pipelines produced broken pipes. P6 now extracts exact gate blocks
  (Capture-Step … Fail-Gate), greps files only, and rejects two negative
  mutants so it cannot rot into always-pass.
- `scripts/ci/tests/Test-ResolveRepoRoot.ps1` R8 (Gate E): updated to the
  live SIX-gate RequireRepoRoot contract with exact ordered helper lists
  (verify-build-metadata, create-portable-zip, verify-extracted-package,
  forbid-bundled-media-tools, media-tools-pinned-install,
  verify-extracted-path-with-spaces — the last with its two-helper list).
- New fixture P12 (`scripts/ci/tests/Test-MediaToolsPinnedResolver.ps1`):
  11-case resolver contract matrix (schema inventory, null/array rejection,
  per-field missing-field diagnostics, digest-format strictness, URL/version
  coherence, missing binaries, spaces+Unicode, env-gated dynamic contract).

Content-integrity milestone (work order §3.12, `internal/content`):

- Stable typed IDs (`prj-…`) stored additively in the existing project
  schema; legacy documents get IDs on first write. Format, extension and
  backward compatibility preserved.
- Optimistic revision tokens plus external-modification (bytes-hash)
  detection; stale or overwritten documents are refused, never
  last-write-wins.
- Transaction journal with deterministic crash recovery for move-class
  operations; stale staging cleanup on open; corrupt journals fail safe.
- Trash/restore with tombstones; explicit purge only for trashed entities;
  external source media is out of reach by construction; render guard.
- Bounded revision-scoped undo/redo with exact-state inverses.
- Duplicate-aware import with canonical-content hashing and collision-safe
  names (spaces/Unicode/hostile characters).
- Studio routing: library-rooted saves go through the validated boundary;
  saves outside keep plain atomic save. Scenario tests A–L all PASS
  (Linux x64, `-count=1` and `-race -count=2`).

# CHANGELOG — SHEYTAN Music Visualizer

All notable changes to the application and its engineering machinery.
The canonical licensing document is `license.md`; this changelog is
informational only.

<!-- END HISTORICAL RECORD -->

## 2026-11-14 — run 43541087097 repair, performance and visualizer quality

- **Windows close regression fixed at the contract level.**
  `TestSingleConfirmationSurfaceForDuplicates` failed on Windows
  (`duration not recorded`) because a sub-resolution teardown measured
  as a zero span on the coarse monotonic clock. `internal/appclose`
  now normalizes every completed shutdown to the documented
  `MinCompletedDuration` floor (no sleeps), records a non-zero
  `CompletedAt`, publishes the immutable result BEFORE `Done` closes,
  and takes its timestamps from an injectable clock — the fixed-clock
  test reproduces the exact Windows condition deterministically on
  every platform (100/100 green, race-clean).
- **Confirmation callbacks are generation-validated and once-only.**
  A stale `proceed()` captured by a cancelled confirmation can never
  close the app after the user chose Stay (generation tokens bumped by
  `CancelClose` and by every new confirmation); double-invoking
  `proceed()` runs the teardown exactly once; close-request admission,
  the work snapshot and the confirming/cancelling transition happen
  under one lock hold, so a concurrent no-work close can no longer
  start teardown while another caller's dialog is opening. New
  concurrency tests: proceed-vs-cancel race (50 iterations),
  simultaneous close surfaces, stale-proceed-after-stay, result
  visibility on every completion path.
- **Three critical audio decode defects fixed (all reproduced by new
  regression tests).** (1) Partial sample frames were silently dropped
  at every 64 KiB chunk boundary whenever the frame size did not
  divide 64 KiB — 3/5/6/7-channel sources (e.g. 5.1 M4A) degraded into
  garbage from the first boundary; a frame-aligning reader now carries
  partial frames between reads. (2) The FLAC bit-depth mapping was
  wrong for every depth outside {16,24,32} — 8-bit FLAC decoded as
  pure noise at the wrong duration; the decoder now converts every
  depth to a fixed 24-bit wire. (3) 8-bit WAV decoded with a +1.0 DC
  offset (unsigned samples read as signed); digital silence imported
  as a full-scale DC signal. Also: WAV format tags are validated
  (compressed ADPCM/µ-law files are rejected instead of decoded as
  PCM noise), a hostile 4 GiB `fmt` chunk can no longer trigger a
  giant allocation, NaN/±Inf float32 samples are sanitized at the
  wire, the 2-hour duration limit is enforced DURING the decode, and a
  cancelled FFmpeg decode now unblocks a stuck read (context watcher
  kills the child, which closes the pipe).
- **Honest audio-device fallback restored.** oto v3's asynchronous
  context error is checked after the ready signal, so a machine with
  no audio device gets the documented silent-preview fallback instead
  of a "real" device that plays nothing.
- **Shutdown teardown is complete and dependency-ordered.**
  `studio.Close()` now cancels the running import, the running
  analysis (previously uncancellable), the export job (reaping the
  FFmpeg child) and the transport — idempotently; the appclose hooks
  read the export job from the synchronized studio service instead of
  the dialog-scoped UI field; closing the export dialog no longer
  abandons a running export (the Cancel control stays reachable and
  the terminal events clear the reference).
- **SpectrumTilt actually renders.** The configured perceptual tilt
  (presets, Song DNA defaults, projects) silently never affected the
  picture because the scene only applied it when the input spectrum
  was shorter than 64 bins; it is now applied on the normal path with
  the same formula in preview and export.
- **Waveform mode gets a real trace.** The analysis envelope
  resolution rose from 2 to 60 points/second (8 → 240 points in the
  ±2 s window; AnalysisVersion bumped to 2).
- **GPU/CPU render parity.** The GPU radial path now (a) consumes the
  same attack/release-smoothed scene bins as the CPU path (previously
  raw bins — visibly jittery), (b) composites the title/subtitle/
  watermark overlays the CPU path always drew (GPU exports no longer
  lack the configured overlays), and (c) export renderer selection
  requires a hardware-class adapter exactly like the UI selection
  (WARP can no longer render exports as "GPU").
- **Renderer hardening + hot-path repair.** An unclamped caller config
  (zero Sensitivity) no longer collapses the audio-reactive targets —
  the config is normalized once, in place, before the scene update;
  re-rendering an identical timestamp is bit-stable on both backends
  (a paused preview no longer animates by itself) and a backward seek
  restarts the deterministic evolution. Overlay text faces are cached
  per pixel size (A/B on this repository's benchmark host: 41 → 6
  allocations and 35,784 → 169 bytes per 1080p frame with overlays,
  −99.5% churn) and the preview loop rotates three frame buffers
  instead of allocating ~2 MiB per frame.
- **Export environment honesty.** A failed `DetectEnv` is never cached
  (the second call used to return an empty environment with a nil
  error, silently skipping the "Export requires FFmpeg" dialog);
  callers receive deep copies so encoder proofing cannot race the
  process cache, and proofs accumulate in the cache across dialogs.
- **CI verdict separation.** `collect-logs` now concludes on
  collection health only (a green collector always means the
  consolidated report WAS uploaded); the new `final-verdict` job fails
  closed when any required gate (preflight, build-windows,
  build-linux, codeql, collect-logs) did not succeed. The Linux
  package observer now receives the real `--build-info-json` exit code
  (it was hardcoded to 0, so the "non-zero exit never verified" rule
  was not enforced on Linux).
- **Docs consolidated.** `docs/BUILDING.md` merged into `docs/ci.md`
  (one canonical build/CI reference, internal duplicate artifact table
  removed) and `docs/diagnostics.md` merged into
  `docs/TROUBLESHOOTING.md`; index and cross-links updated; the
  documentation-consistency gate passes.

## 2026-11-13 — run 43090342995 repair

- **Playback clock contract fixed at its source.** The Windows
  `TestSilentTransportClockAndSeek` failure (`position advanced while
  paused: 580ms → 590ms`) was a real state race: the playhead was
  recomputed from live device counters even when paused, and the silent
  pacer could deliver one in-flight tick after `Pause()` returned. The
  transport now owns one epoch triple (`basePos/baseCount/baseBuf`)
  captured atomically at every transition; a paused/stopped transport
  returns the frozen epoch base and ignores every late tick; seeks are
  frame-aligned; the silent pacer runs one goroutine per play session
  and exits on pause (no idle ticker accumulation). A deterministic
  test suite (`transport_clock_test.go`) drives device consumption
  synchronously — pending-tick, pause-before/after-tick, seek-while-
  paused, 60 repeated cycles, buffered arithmetic, zero-duration,
  end-of-track, close idempotence and goroutine-leak checks — with the
  original test text unchanged.
- **One authoritative shutdown path.** New `internal/appclose` state
  machine behind the titlebar close intercept and a File→Quit menu:
  duplicate close events never duplicate dialogs or teardown; active
  playback/export/import get exactly one confirmation; cancel→flush→
  release stages are bounded and evidence-recorded; the window closes
  explicitly once after cleanup.
- **Responsive studio.** Breakpoint recomposition of shared regions
  (phone <480 px single column with touch-sized action grid; compact
  split; desktop workspace; ultrawide content capped at 1680 px and
  centered), long-title truncation, phone-safe dialogs, and a
  23-viewport layout-contract test suite (no overlap/overflow, actions
  reachable, state preserved across breakpoint transitions).
- **First-frame deferral.** The renderer probe and the audio-device
  open no longer block the first frame (truthful "probing…"/not-yet-
  initialized states instead); the idle preview repaints at ~6 fps.
- **Machine-readable build identity.** `--build-info-json` prints one
  stable JSON line; the package-status observers (PowerShell +
  bash/python) parse typed JSON from the built AND the extracted
  executable — the false `commit_observed: not-observed` class is
  structurally impossible now. Package-status semantics enforced:
  commit-identity failure is UNAVAILABLE (never TEST_ONLY), integrity
  gates run even when unrelated tests already failed (valid TEST_ONLY
  packages are no longer withheld).
- **Root-resolver contract.** R8 now pins the real 4-gate
  `-RequireRepoRoot` contract with exact helper call sites; the
  generated-gate diagnostic prints the actual resolved root (the
  literal `$repoRoot` interpolation bug is fixed); new R9 and P9/P10
  fixture blocks.
- **Workflow hygiene.** The ShellCheck SC2129 finding at
  `build-desktop.yml:702` fixed by grouping the step-summary appends
  (order and append semantics preserved); zizmor runs online with the
  workflow's scoped token; the documented actionlint ignores and the
  negative fixture are unchanged.

## 2026-11-11 — run 42939743766 repair

- **GPU: palettes now provably reach the shader.** The fragment color
  target declared no `WriteMask`; in the pinned gputypes the zero value is
  `ColorWriteMaskNone`, so every fragment write was silently dropped and
  all GPU frames stayed at the clear color (identical for every palette).
  Fixed with an explicit `ColorWriteMaskAll` and a formalized Go↔WGSL
  uniform contract: one `packUniforms` encoder, documented offset table,
  16-byte vec4 color lanes (R,G,B,A), a WGSL peak-highlight lane read and
  five contract tests pinning offsets, lane order, packed bytes, WGSL
  member order and the end-to-end palette difference
  (`TestPaletteReachesGPUShader` now passes).
- **GPU test ownership.** `TestPaletteReachesGPUShader` runs exactly once
  per platform in the dedicated `gpu-validation` gate; the default and
  race suites exclude it by exact name only. No other test was removed.
- **CI security tooling.** zizmor upgraded to pinned 1.32.0 executed
  through ONE isolated `uvx` environment (version-verified before the
  audit; the previous `pip`-install vs `/usr/bin/python3` interpreter
  mismatch cannot recur). actionlint negative fixture added; the `$/`
  self-repository reusable-workflow syntax adopted (zizmor requirement);
  a third narrowly-documented actionlint ignore covers actionlint 1.7.12
  not knowing that syntax yet (upstream issue #711).
- **One canonical build per OS.** The recovery-EXE / staged-package
  artifacts are retired. GitHub Actions produces exactly
  `SHEYTAN-Music-Visualizer-windows-x64.zip`,
  `SHEYTAN-Music-Visualizer-linux-x64.tar.gz` and the plain-text
  `SHEYTAN-Music-Visualizer-all-logs.txt`. Package uploads are driven by
  machine-readable package-status records (VERIFIED / TEST_ONLY /
  UNAVAILABLE) with fail-closed commit verification against `github.sha`;
  valid packages of red runs are labeled TEST-ONLY and the workflow stays
  red.
- **Diagnostics.** Per-gate JSON records gained run/attempt/commit/
  platform/elapsed fields; the consolidated report gained a root-cause
  grouping (exact-signature membership, unclassified failures listed
  honestly) and environment-capability limitation statements; a path-with-
  spaces extracted-package runtime check was added on both platforms.
- **Toolchain.** `go.mod` toolchain bumped go1.27.3 → go1.27.4 to clear
  GO-2026-6859 (net/http MaxBytesReader header race, fixed in 1.27.4);
  `govulncheck` now reports "No vulnerabilities found." on the scanned
  packages. The runners provision the version from `go.mod`
  (`actions/setup-go` `go-version-file`), so no workflow change is needed.
- **Docs.** New `docs/BUILDING.md`, `docs/GPU-RENDERING.md`,
  `docs/CI-DIAGNOSTICS.md`, `docs/PERFORMANCE.md`, `docs/TROUBLESHOOTING.md`
  and `docs/REQUIREMENTS-TRACEABILITY.md`; a deterministic docs-consistency
  gate validates artifact names and local links.


<!-- BEGIN HISTORICAL RECORD — run-42921967187 session (superseded artifact/tool
claims are historical; the current contract is the run-42939743766 entry below) -->

## [Unreleased] — run-42921967187 repair session (2026-11-11)

### Fixed

- **CI: shared Windows gate root cause.** The three gates that failed in
  run 42921967187 (`verify-build-metadata`, `create-portable-zip`,
  `verify-extracted-package` — all on `Cannot bind argument to parameter
  'Path' because it is null`) shared one root cause: the generated gate
  scripts referenced `$env:SHEYTAN_REPO_ROOT`, which was never defined
  for the spawned gate process. Fixed at the workflow/gate-generation
  boundary: job-level `SHEYTAN_REPO_ROOT: ${{ github.workspace }}` in
  `build-desktop.yml`, a parent-side assignment in `build-windows.ps1`,
  a new canonical resolver `scripts/ci/Resolve-RepoRoot.ps1`
  (`SHEYTAN_REPO_ROOT` → standard `GITHUB_WORKSPACE` fallback → precise
  gate-named diagnostic; the current working directory is never used),
  and a generated preamble (`Capture-Step -RequireRepoRoot
  -RepoRootHelpers …`) that validates repository identity and every
  required helper before any package output is touched.
- **CI: generated gate scripts** now use `Set-StrictMode -Version 3.0`
  (deterministic; `Latest` changes meaning as PowerShell evolves).
- **CI: Windows artifact availability.** A guaranteed recovery path runs
  `if: always()` after the Windows build step: an independently
  re-validated EXE is uploaded as `windows-x64-recovery-executable`
  (single unzipped file) and the staged app folder as
  `windows-x64-recovery-staged-package` when the final ZIP gate fails —
  so a valid binary can never again be lost to a packaging-only defect
  (run 42921967187's exact user-facing symptom). Eligibility is decided
  from fresh evidence only and recorded in
  `ci-logs/recovery-eligibility.json`; a recovery upload never turns a
  failed required gate green.
- **Diagnostics: machine-readable gate records.** Every executed gate
  now also writes `ci-logs/gate-results/<gate>.result.json` (command
  vector, working directory, UTC window, exit status, verdict, executed
  flag) from both capture helpers; every non-executed gate has no
  record — absence is not a pass.
- **Process helper observations**: `Invoke-CapturedProcess` records
  Started/Ended UTC, elapsed time, PID and an outcome kind
  (`exited`/`timeout`/`start-failed`/`invalid-argument`), and on timeout
  kills only the exact process tree it created.
- **CodeQL coverage**: Go analysis now sets
  `CODEQL_EXTRACTOR_GO_OPTION_EXTRACT_TESTS=true` (run 42921967187
  scanned 58/102 tracked Go files with test extraction disabled); the
  source inventory step additionally captures the exact tracked-file
  list so remaining coverage deltas can be reconciled file-by-file.
- **Application startup logging**: the first runtime-log record now
  carries version, commit, builder, build date, data mode, data root and
  log directory (run-42921967187 logging contract; previously a Windows
  runtime log could be attributed to nothing).

### Added

- Pinned static workflow validation in preflight: `actionlint` v1.7.12
  (checksum-verified) and `zizmor` 1.16.2, failing on findings at low
  severity or above; two exactly-scoped schema-staleness false positives
  are ignored with comments.
- `.github/dependabot.yml` (Go modules + GitHub Actions, weekly),
  `.github/SECURITY.md` (private vulnerability reporting) and
  `.github/CONTRIBUTING.md`.
- `docs/ci.md` (build requirements, gate evidence contract, repo-root
  contract, artifact/recovery distinction, local reproduction),
  `docs/diagnostics.md` (log layout, startup metrics, capability state
  model) and `docs/architecture.md` (package map, startup sequence,
  threading contracts).
- Regression fixtures: `scripts/ci/tests/Test-ResolveRepoRoot.ps1`
  (10 subprocess scenarios) wired as fixture P7 of
  `scripts/ci/tests/test-package-gates.sh`, plus plumbing fixture D34
  for the gate-result records.
- A build-windows job-summary gate table (PASS/FAIL/BLOCKED/NOT RUN per
  gate) on the run page.

### Changed

- **Performance (measurement-led, output-identical):**
  - DSP analysis allocates 98% fewer objects per minute of audio
    (5 649 → 115 allocs/op; 55.71 → 49.32 MB/op) via a chunked display-
    spectrum backing store; wall time unchanged within noise.
  - CPU renderer: glow bounding-box clipping makes 1080p bar frames
    ~18.7% faster, layered bars ~13% faster, 4K waveform ~6% faster;
    the radial mode (centered disc) is unchanged, confirming no
    regression. Details and method: `docs/performance-baseline.md`.
- readme.md feature table and logs section updated to the new
  documentation set and evidence paths.

### Known platform limitations (unchanged, honestly stated)

- Windows: FFmpeg is NOT bundled. MP4 export stays NOT PROVEN on clean
  Windows installs until a real local FFmpeg is provided and an export
  is ffprobe-validated there; the UI and self-check report the absence
  explicitly.
- Physical-GPU acceleration claims require a VERIFIED state (real
  pipeline + readback); software adapters (e.g. Microsoft Basic Render
  Driver) are always labeled software/virtual.
- Hosted GitHub Actions evidence for this source update is pending a
  user-triggered run on the delivered commit (no push was made by the
  repair session).


## 2026-11-28 — repair/run-46033044814 (local-only candidate)

- Diagnostics chain evidence: runs 46033044814 (build.yml) and
  46033044805 (codeql.yml) analyzed line by line; every record carried
  into the consolidated deliverable log. The hosted manifest/zizmor
  step-level evidence remained unread (API rate limit boundary); both
  failures are recorded verbatim as the honest boundary.
- Go-Gui retirement: `ui/gogui` and the desktop `cmd/app-gogui` shell
  removed; `go.mod`/`go.sum` no longer reference go-gui; the gomobile
  Android carrier moved to `cmd/app-android` (x/mobile glue only);
  `scripts/ci/check-no-fyne.sh` now guards BOTH retired toolkits.
- Product packaging lanes switch the desktop executable to the Wails
  v3 web shell (`cmd/app-wails`, purego + sheytan_nogpu profile) in
  `scripts/build/build-{linux,macos,windows}` and build.yml.
- Web shell redesign: `frontend/wails/dist` is now one HTML document,
  fourteen vanilla ES modules under `js/` (one file per element) and
  eleven per-element stylesheets under `css/` — the monolithic
  `sheytan.css` is removed. Tokens stay byte-identical (guarded test).
- Product surfaces: `import.audio` and `export.start`/`export.cancel`
  are dispatched through a native dialog host (`host.go` + Wails v3
  dialogs); Song DNA is served at `/api/songdna` and export job state
  at `/api/export`; the Song DNA workspace destination is canonical
  (twelve destinations now). The DNA pane renders the measured DSP
  features and the artistic defaults the studio applies to the
  visualizer config.
