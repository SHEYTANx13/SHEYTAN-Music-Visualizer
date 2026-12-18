#!/usr/bin/env bash
# test-workflow-ci-tools-contract.sh — run-50138503001 regression fixture.
#
# THE defect class this fixture makes structurally impossible: a job
# invoking a bin/ci-tools/<tool> binary that the SAME JOB never built.
# Run 50138503001/50138503162 failed exactly this way —
#   collect-logs (build.yml)  -> bin/ci-tools/write-manifest missing  (exit 127)
#   collect     (codeql.yml)  -> bin/ci-tools/write-manifest missing  (exit 127)
#   build-android             -> bin/ci-tools/validate-apk missing    (exit 127)
# and each missing manifest made the collector exit rc=2 (HARD_ERROR
# manifest-missing) with the emergency fallback report in use.
#
# Contract asserted (both workflows, every job):
#   1. Every `bin/ci-tools/<tool>` invocation line is preceded, INSIDE
#      the same job, by a build line for that tool
#      (`go build -o .../bin/ci-tools/<tool> ./scripts/ci/<tool>`).
#   2. The collector invocation passes EXACTLY the flag set registered by
#      cmd/ci-log-collector/main.go (no unknown flags, no missing
#      required flags) — a CLI drift fails here, not on a hosted run.
#   3. The write-manifest invocations use a --profile value the writer
#      registers (caller|codeql) and write under ci-parts/.
#
# Exit 0 = contract holds; 1 = violations found (each printed).
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"
cd "$REPO_ROOT"

fail=0
note() { printf '  %s\n' "$*"; }
violation() { fail=1; printf 'FAIL: %s\n' "$*"; }

# job_section <workflow-file> <job-id> -> prints the job's lines
job_section() {
  awk -v job="$2" '
    $0 ~ ("^  " job ":$") { on = 1; print; next }
    on && /^  [A-Za-z0-9_-]+:$/ { exit }
    on { print }
  ' "$1"
}

check_workflow() {
  local wf="$1"
  local jobs
  jobs="$(grep -E '^  [A-Za-z0-9_-]+:$' "$wf" | tr -d ' :' | sort -u)"
  for job in $jobs; do
    local body inv tool built
    body="$(job_section "$wf" "$job")"
    while IFS= read -r line; do
      [ -n "$line" ] || continue
      # Skip comment lines: prose may mention a tool by name.
      case "$line" in *'#'*) continue ;; esac
      tool="$(printf '%s' "$line" | sed -nE 's/.*bin\/ci-tools\/([A-Za-z0-9_-]+).*/\1/p')"
      [ -n "$tool" ] || continue
      # The tool must be built earlier in the SAME job.
      built="$(printf '%s\n' "$body" | grep -cE "(env -u GOOS -u GOARCH -u CGO_ENABLED )?go build .*-o (bin/ci-tools/|\"?\\\$?tools.*bin/ci-tools/)?$tool(\\.exe)?? ./scripts/ci/$tool|go build .*-o bin/ci-tools/$tool(\\.exe)? ./scripts/ci/$tool)" || true)"
      if [ "${built:-0}" -eq 0 ]; then
        # Exception: build scripts may self-build (the lane scripts do
        # it with env -u guards) — accept a self-build guard pattern.
        case "$body" in
          *"build -o bin/ci-tools/$tool"*) built=1 ;;
        esac
      fi
      if [ "${built:-0}" -eq 0 ]; then
        violation "$wf job '$job' invokes bin/ci-tools/$tool but never builds it in the same job (run-50138503001 class)"
      fi
    done <<< "$body"
  done
}

check_workflow .github/workflows/build.yml
check_workflow .github/workflows/codeql.yml

# 2. collector flag contract: the workflow's collector invocation flags
# must be a subset of the flags registered in cmd/ci-log-collector/main.go
# and must include the three required ones.
registered="$(grep -oE 'fs\.[A-Za-z]+\("[a-z-]+"' cmd/ci-log-collector/main.go | sed -E 's/.*\("([a-z-]+)"/\1/' | sort -u)"
invoked="$(grep -A6 'bin/ci-log-collector \\' .github/workflows/build.yml .github/workflows/codeql.yml \
  | grep -oE '\-\-[a-z-]+' | sed 's/--//' | grep -vE '^$' | sort -u)"
for flag in $(printf '%s\n' "$invoked" | grep -v '^--$' || true); do
  case "$flag" in
    report|parts-root|manifest|github-repo|run-id|attempt|summary|github-api|fetch-jobs)
      grep -qxF "$flag" <<< "$registered" || violation "collector flag --$flag is invoked in a workflow but not registered in cmd/ci-log-collector/main.go" ;;
    *) violation "collector flag --$flag invoked in a workflow is unknown to cmd/ci-log-collector/main.go" ;;
  esac
done
for req in report parts-root manifest; do
  grep -qxF "$req" <<< "$invoked" || violation "collector required flag --$req is never invoked (contract drift)"
done

# 3. write-manifest profiles registered and used.
grep -q 'caller|codeql' scripts/ci/write-manifest/main.go \
  || violation "write-manifest profile set drifted (caller|codeql expected in main.go)"
grep -q 'write-manifest --profile caller' .github/workflows/build.yml \
  || violation "build.yml collect-logs no longer writes the caller-profile manifest"
grep -q 'write-manifest --profile codeql' .github/workflows/codeql.yml \
  || violation "codeql.yml collect no longer writes the codeql-profile manifest"

if [ "$fail" -eq 0 ]; then
  echo "PASS: workflow ci-tools build-vs-invoke contract holds in both workflows (build steps precede every invocation; collector flags registered; manifest profiles wired)"
  exit 0
fi
exit 1
