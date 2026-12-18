#!/usr/bin/env bash
# emergency-report.sh - tested fallback for the collect-logs job.
#
# PRIORITY-A CONTRACT (record format): the final artifact contains ONLY
# WARNING|/ERROR| records in the stable schema (see internal/cilog/
# records.go), strict ASCII/LF. This fallback emits records for the
# authoritative conclusions and the collection failure itself - never
# raw logs, never metadata sections. It runs ONLY when
# cmd/ci-log-collector could not produce the report; coverage is
# UNVERIFIED and the collecting job fails closed after the upload (the
# caller marks collector-fallback.used).
#
# Run-45042834040 repair (profile-blind fallback): this script used to
# hardcode the build.yml job set (preflight/build-windows/build-linux)
# and emitted "workflow conclusion: unknown" ERROR records for jobs
# that DO NOT EXIST in the codeql workflow. Job-conclusion records are
# now derived from the run manifest's declared jobs (profile-correct by
# construction) and, only for jobs the manifest does not declare, from
# --result-* arguments the caller EXPLICITLY passed. Unpassed arguments
# no longer invent "unknown" records.
#
# Exit codes: 0 report written; 2 could not write (upload step then fails).
set -Eeuo pipefail

out="" parts_root="" manifest="" reason=""
declare -A passed_results=()

while [ $# -gt 0 ]; do
  case "$1" in
    --out) out="$2"; shift 2 ;;
    --parts-root) parts_root="$2"; shift 2 ;;
    --manifest) manifest="$2"; shift 2 ;;
    --reason) reason="$2"; shift 2 ;;
    --result-*)
      key="${1#--result-}"
      case "$key" in
        *[!A-Za-z0-9_-]*) echo "emergency-report.sh: invalid result key: $1" >&2; exit 2 ;;
      esac
      passed_results["$key"]="$2"
      shift 2 ;;
    *) echo "emergency-report.sh: unknown argument: $1" >&2; exit 2 ;;
  esac
done

[ -n "$out" ] || { echo "emergency-report.sh: --out is required" >&2; exit 2; }
[ -n "$parts_root" ] || { echo "emergency-report.sh: --parts-root is required" >&2; exit 2; }
[ -n "$manifest" ] || { echo "emergency-report.sh: --manifest is required" >&2; exit 2; }
mkdir -p "$(dirname "$out")"

# Secret hygiene for the emergency path: scrub the common token/Bearer
# shapes before anything leaves the runner (same pattern classes as the
# internal redactors).
redact() {
  sed -E \
    -e 's/gh[pousr]_[A-Za-z0-9_]{20,}/***REDACTED***/g' \
    -e 's/github_pat_[A-Za-z0-9_]{20,}/***REDACTED***/g' \
    -e 's/([Bb]earer[ \t]+)[A-Za-z0-9._-]{16,}/\1***REDACTED***/g'
}

reason="$(printf '%s' "${reason:-not provided}" | redact | tr '\t\r\n' '   ' | cut -c1-512)"

# Run-50138503001 pure-Go migration: the manifest validation, the
# declared-job rows and the deterministic emitter live in the stdlib-only
# Go tool scripts/ci/emergencyemit (prebuilt under bin/ci-tools/ by the
# collect jobs' "Build pure-Go CI tools" step, or compiled here on
# demand). No python3 is used anywhere in the emergency path anymore.
# Resolve the repository root from THIS script's location (the callers
# run from the repo workspace, but the fixtures invoke it from temp dirs).
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
ER_REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
EMIT_BIN=""
if [ -x "$ER_REPO_ROOT/bin/ci-tools/emergencyemit" ]; then
  EMIT_BIN="$ER_REPO_ROOT/bin/ci-tools/emergencyemit"
elif command -v go >/dev/null 2>&1; then
  mkdir -p "$ER_REPO_ROOT/bin/ci-tools"
  if (cd "$ER_REPO_ROOT" && go build -o bin/ci-tools/emergencyemit ./scripts/ci/emergencyemit) 2>/dev/null; then
    EMIT_BIN="$ER_REPO_ROOT/bin/ci-tools/emergencyemit"
  fi
fi

manifest_state="PRESENT"
manifest_jobs_ok="no"
if [ ! -f "$manifest" ]; then
  manifest_state="MISSING"
elif [ ! -s "$manifest" ]; then
  manifest_state="EMPTY (0 bytes)"
elif [ -n "$EMIT_BIN" ]; then
  if "$EMIT_BIN" validate "$manifest" >/dev/null 2>&1; then
    manifest_jobs_ok="yes"
  fi
fi

# Job-conclusion rows (tab-separated: job, result, message). PRIMARY
# source: the run manifest's declared non-success jobs (profile-correct
# by construction). SECONDARY source: --result-* arguments the caller
# explicitly passed, used ONLY for jobs the manifest does not declare.
rows="$(mktemp)"
trap 'rm -f "$rows"' EXIT
if [ "$manifest_jobs_ok" = "yes" ] && [ -n "$EMIT_BIN" ]; then
  "$EMIT_BIN" manifest-rows "$manifest" >> "$rows"
fi
for key in "${!passed_results[@]}"; do
  val="${passed_results[$key]}"
  [ "$val" = "success" ] && continue
  case "$key" in
    analyze-go) job="analyze_go" ;;
    analyze-actions) job="analyze_actions" ;;
    *) job="$key" ;;
  esac
  printf 'A\t%s\t%s\t%s\n' "$job" "$val" \
    "workflow conclusion: $val (explicitly passed conclusion argument; the manifest row was unreadable or absent)" >> "$rows"
done

# Run-50138503001 pure-Go migration: the deterministic emitter is the
# Go tool (same record schema, same ascii_clean family, same
# manifest-state diagnosis records). When neither the prebuilt binary
# nor the Go toolchain is available, a MINIMAL single-record report is
# written directly so the artifact contract (non-empty, record-format)
# still holds on the emergency path — loudly marked as degraded.
if [ -n "$EMIT_BIN" ]; then
  "$EMIT_BIN" emit \
    --manifest "$manifest" --rows "$rows" --state "$manifest_state" \
    --jobs-ok "$manifest_jobs_ok" --parts-root "$parts_root" --reason "$reason" > "$out"
else
  {
    printf 'ERROR|platform=diagnostics|job=collect-logs|step=report|gate=diagnostics|command=emergency-fallback|tool=emergency-fallback|source=NOT_PROVIDED_BY_TOOL|hint=emergencyemit-unavailable-degraded-report|message=emergency fallback report DEGRADED: the pure-Go emitter was unavailable (no prebuilt binary and no Go toolchain); collector reason: %s\n' "$reason"
    printf 'ERROR|platform=diagnostics|job=collect-logs|step=report|gate=diagnostics|command=emergency-fallback|tool=emergency-fallback|source=NOT_PROVIDED_BY_TOOL|hint=manifest-state-%s|message=run manifest state: %s; job conclusions were NOT reconciled (degraded emergency path)\n' "$(printf '%s' "$manifest_state" | tr '[:upper:]' '[:lower:]' | sed 's/[^a-z0-9]/_/g')" "$manifest_state"
  } > "$out"
fi

echo "emergency-report.sh: wrote $out ($(wc -c < "$out") bytes, record format)"
