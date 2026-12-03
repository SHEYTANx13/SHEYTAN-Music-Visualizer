#!/usr/bin/env bash
# Go-Debugger/debug.sh — the Go engineering and debugging driver of the
# SHEYTAN Music Visualizer repository (run-46792408706 mission §5).
#
# A functional toolkit, not documentation: every subcommand runs a real
# pinned tool with repository-appropriate flags. This is the ONE place
# a developer (or agent) needs for Go diagnostics; the hosted CI lanes
# own their own copies of the same commands (build-linux.sh), so the
# tooling here never duplicates a gate with DIFFERENT flags.
#
# Usage: bash Go-Debugger/debug.sh <subcommand>
#   fmt           gofmt structural check (list-only, fail on findings)
#   vet           go vet with the canonical repository tags
#   vuln          govulncheck (pinned v1.9.0; install: install-vuln)
#   install-vuln  install the pinned govulncheck (same version CI uses)
#   race          go test -race on the supported configuration
#   test          the full default suite with the canonical tags
#   cover         coverage measurement + HTML report (Go-Debugger/out/)
#   fuzz          bounded fuzzing of the critical input parsers
#   profile       CPU/memory profiling helper (pprof entry points)
#   trace         runtime execution-trace capture helper
#   delve         print the ready-to-paste delve/IDE commands
#
# All artifacts land under Go-Debugger/out/ (development-only; the
# packaging gates forbid dev-only files inside release packages).
set -Eeuo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$HERE/.." && pwd)"
OUT="$HERE/out"
mkdir -p "$OUT"
cd "$REPO_ROOT"

CANONICAL_TAGS="goffi_static"

need_go() {
  if ! command -v go >/dev/null 2>&1; then
    echo "ERROR: the Go toolchain is not on PATH (this repository pins go.mod toolchain go1.27+)" >&2
    exit 2
  fi
}

case "${1:-help}" in
  fmt)
    need_go
    out="$(gofmt -l .)"
    if [ -n "$out" ]; then
      printf '%s\n' "$out"
      echo "ERROR: gofmt reported unformatted files" >&2
      exit 1
    fi
    echo "gofmt clean"
    ;;
  vet)
    need_go
    go vet -tags "$CANONICAL_TAGS" ./...
    echo "go vet clean ($CANONICAL_TAGS)"
    ;;
  vuln)
    need_go
    govulncheck ./...
    echo "govulncheck clean (pinned v1.9.0 — the exact version the build-linux lane installs)"
    ;;
  install-vuln)
    need_go
    go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
    govulncheck -version 2>&1 | head -4
    ;;
  race)
    need_go
    # Race detection on the supported configuration of this host; the
    # hosted parity gate (build-macos) owns the macOS arm64 run.
    go test -race -count=1 ./internal/...
    echo "race suite clean"
    ;;
  test)
    need_go
    go test -tags "$CANONICAL_TAGS" -count=1 ./...
    echo "default suite clean ($CANONICAL_TAGS)"
    ;;
  cover)
    need_go
    go test -tags "$CANONICAL_TAGS" -count=1 -coverprofile="$OUT/cover.out" ./internal/...
    go tool cover -func="$OUT/cover.out" | tail -1
    go tool cover -html="$OUT/cover.out" -o "$OUT/cover.html"
    echo "coverage report: $OUT/cover.html"
    ;;
  fuzz)
    need_go
    # Bounded mutation runs over the two critical input boundaries:
    # the media-tools manifest parser and the ASCII log sanitizer.
    # The seed corpora ALWAYS run in the default suite; this adds real
    # mutation time (bounded so a developer run stays minutes).
    go test -run '^$' -fuzz 'FuzzParseManifest' -fuzztime 30s ./internal/mediatools/
    go test -run '^$' -fuzz 'FuzzSanitize' -fuzztime 30s ./internal/asciilog/
    echo "bounded fuzzing clean (30s per target; crashes leave testdata under the package)"
    ;;
  profile)
    need_go
    echo "CPU/memory profiling entry points (pprof):"
    echo "  go test -bench . -cpuprofile $OUT/cpu.out ./internal/dsp/ ./internal/render/"
    echo "  go test -bench . -memprofile $OUT/mem.out ./internal/audio/"
    echo "  go tool pprof -http=:0 $OUT/cpu.out"
    echo "  scripts/bench/startup-bench.sh  (the repository startup baseline)"
    go test -tags "$CANONICAL_TAGS" -bench . -benchtime 1x -run '^$' -cpuprofile "$OUT/cpu-smoke.out" ./internal/dsp/ >/dev/null
    echo "profiling smoke complete: $OUT/cpu-smoke.out"
    ;;
  trace)
    need_go
    go test -tags "$CANONICAL_TAGS" -run '^$' -bench . -benchtime 1x -trace "$OUT/trace.out" ./internal/dsp/ >/dev/null
    echo "execution trace: $OUT/trace.out (go tool trace $OUT/trace.out)"
    ;;
  delve)
    cat "$HERE/delve/USAGE.txt"
    ;;
  help|*)
    sed -n '2,32p' "$0" | sed 's/^# \{0,1\}//'
    ;;
esac
