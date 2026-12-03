# Go-Debugger — the Go engineering and debugging toolkit

SHEYTAN Music Visualizer · SHEYTAN™ · Licensor: Parsaetak

This directory is a FUNCTIONAL toolkit, not documentation drift: every
capability below is executable from this directory and its correct
operation is enforced by `selftest.sh` (a required CI gate in the
build-linux lane). It exists to make Go development in this repository
substantially more capable, observable, secure and maintainable —
WITHOUT misrepresenting the Go language and WITHOUT duplicating a gate
with different flags than hosted CI runs.

## One driver

```bash
bash Go-Debugger/debug.sh <subcommand>
```

| Subcommand | What it runs | Notes |
|---|---|---|
| `fmt` | `gofmt -l .` | structural formatting gate (same as CI `gofmt-verify`) |
| `vet` | `go vet -tags goffi_static ./...` | the canonical repository tags |
| `vuln` | `govulncheck ./...` | pinned **v1.9.0** — the exact version the build-linux lane installs (`install-vuln` installs it) |
| `race` | `go test -race ./internal/...` | the hosted macOS parity gate owns the arm64 run |
| `test` | `go test -tags goffi_static -count=1 ./...` | the default suite |
| `cover` | coverage profile + HTML report | artifacts under `Go-Debugger/out/` only |
| `fuzz` | bounded mutation fuzzing (30 s per target) | targets: `internal/mediatools.FuzzParseManifest`, `internal/asciilog.FuzzSanitize` |
| `profile` | pprof entry points + CPU smoke | `go test -cpuprofile`, `go tool pprof` |
| `trace` | execution-trace capture | `go test -trace`, `go tool trace` |
| `delve` | prints the delve/IDE commands | configs in `delve/` |

## Fuzzing contract

The two critical input boundaries carry REAL fuzz targets:

- `internal/mediatools/fuzz_test.go` — `FuzzParseManifest`: the
  media-tools manifest drives every download/verify/extract decision.
  Invariant: parse either returns a typed error or a manifest whose
  packs re-resolve without panicking.
- `internal/asciilog/fuzz_test.go` — `FuzzSanitize`: the last line of
  defense between arbitrary bytes and the line-oriented app.log.
  Invariants: never panics, output always passes `Validate`, output is
  bounded.

The seed corpora ALWAYS run in the default `go test` suite (so parser
corruption is caught even without a `-fuzz` run); `debug.sh fuzz` adds
bounded mutation time. A crash leaves its failing input as testdata
under the package — commit it as a regression fixture.

## Self-test (required CI gate)

```bash
bash Go-Debugger/selftest.sh
```

Proves: the gofmt/vet detectors still flag known-bad fixtures
(negative controls — a detector that detects nothing is rot), the
fuzz targets exist and their seeds pass, and the pinned govulncheck
version matches hosted CI exactly.

## Boundaries

- Development-only artifacts (profiles, coverage HTML, traces) land
  under `Go-Debugger/out/` and are never part of a release package
  (the packaging gates forbid dev-only files inside products).
- No tool here weakens, replaces or bypasses a hosted gate: the hosted
  lanes keep their own commands; this toolkit documents and reproduces
  them with the SAME flags and versions for local work.
