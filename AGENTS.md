# AGENTS.md — SHEYTAN Music Visualizer (agent quick rules)

The durable operating manual is `docs/agent.md` (authority map, evidence
classes, verification ladder, log-capture contract). This file is the
fast surface; the prompt defines the current mission.

## Verified commands (pure Go; zero Python)

```bash
gofmt -l .                                   # no files listed
go mod tidy -diff && go mod verify           # clean
CGO_ENABLED=1 go build -tags "goffi_static,purego" ./...   # CGO lane compiles
CGO_ENABLED=1 go vet -tags "goffi_static,purego" ./...     # clean
CGO_ENABLED=0 go test -tags "purego,nofakecgo" -count=1 ./...      # full suite (pure-Go full-GPU profile)
CGO_ENABLED=1 go test -race -tags "goffi_static,purego" ./internal/...  # concurrency
CGO_ENABLED=0 go build -tags "purego,nofakecgo" -o bin/app-wails ./cmd/app-wails  # product shell (full GPU)
go test ./internal/archtest/                 # architecture boundary gate
go test ./scripts/ci/... ./scripts/assets/... # pure-Go CI tooling packages
bash scripts/ci/tests/test-workflow-ci-tools-contract.sh  # build-vs-invoke contract
```

On hosts WITH the GTK4/webkitgtk dev packages, the default CGO profile
(`go test -tags goffi_static ./...`) additionally builds the linux
webview; without them use the CGO_ENABLED=0 lane above. `go run` NEVER
runs CI tools whose exit code is load-bearing (go run swallows child
exit codes): use the prebuilt host binaries under `bin/ci-tools/`.

## Hard rules

- No Fyne, no retired `go-gui`, no Qt/Electron/Node build pipeline.
  Enforced by `internal/archtest/arch_boundaries_test.go` plus
  `scripts/ci/check-no-fyne.sh`.
- Go core never imports `internal/transport/wails` or `wails/v3`
  (same arch gate). The data-flow chain audio -> dsp -> songdna ->
  timeline -> modulation -> render/visualizer -> export is enforced
  acyclic by `TestCoreDataFlowChain`.
- Honest CPU vs GPU: software/noop adapters are never labeled hardware
  GPUs; detection ≠ execution ≠ verification.
- One-EXE Windows contract: the consumer package carries only
  `SHEYTAN-MV.exe`; CI tools stay in `ci-logs/tools`.
- Pure-Go tooling only: no `.py`, no inline python in any CI surface
  (workflows, `scripts/ci/*.sh|*.ps1`, `scripts/build/*`, enforced by
  the archtest zero-exception gate). CI tools live in
  `scripts/ci/<name>/` with `main.go` + `main_test.go`.
- Never weaken tests, never game checks, never fabricate PASS.
- No remote mutations (push/PR/tag/release) without explicit task
  authorization.
- First-byte `logs/app.log` + `crashes/` diagnostics preserved;
  `design/tokens.json` + `internal/brand/brand.go` own identity.

## Canonical docs (single source each)

- Product plan/status: `docs/roadmap.md`
- Architecture: `docs/architecture.md` + `docs/architecture/queue-orchestration.md`
- AI work record: `docs/ai-notes.md`
- CI contract: `docs/ci.md` + `docs/CI-DIAGNOSTICS.md`
- Dependencies ledger: `docs/DEPENDENCIES.md`
- FFmpeg pin provenance: `packaging/FFMPEG-TOOLS-PROVENANCE.md`
  (kept identical with `internal/mediatools/manifest.json`,
  `scripts/ci/ensure-pinned-media-tools.sh`, `scripts/ci/MediaTools-Pinned.ps1`)
- Frontend: vanilla ES modules + per-element CSS under
  `frontend/wails/dist`, `/api` facade only (see `docs/agent.md` §3).
