#!/usr/bin/env bash
# loud-death.sh — the loud-death evidence contract for hosted build lanes
# (run 46188188887 repair).
#
# PROBLEM THIS SOLVES: the macOS lane failed hosted TWICE (runs
# 46168717789 and 46188188887) with ZERO scannable diagnostics — exit 1,
# no gate record, no ERROR line — even after an ERR trap was installed.
# The consolidated diagnostics contract (internal/cilog) scans every
# job's COMPLETE raw log for ^ERROR: / ^FAIL / EXIT_CODE: N FAIL /
# ##[error]; an empty scan means the lane died through a path no trap of
# the previous design covered:
#   - fatal shell expansion errors (set -u unbound variable, bad
#     substitution): bash exits WITHOUT firing the ERR trap — only the
#     EXIT trap runs;
#   - any `exit N` reached before the first record existed (for example
#     a pre-gate `cd ... || exit 1`);
#   - any death before the trap was installed at all (the old ERR trap
#     was armed only AFTER capture.sh sourcing and the gate plumbing).
#
# CONTRACT: source this file as the FIRST thing a lane does (before
# capture.sh, before cd, before anything else can fail). It installs:
#   - an ERR trap that converts ANY unguarded command failure into a
#     scannable `ERROR: loud-death record (ERR-trap) ...` line on stderr
#     AND (best-effort) into $CI_LOG_FILE, without exiting — guarded
#     gates keep their own `|| fail_gate` evidence path;
#   - an EXIT trap that emits `ERROR: loud-death record (EXIT) ...` when
#     the lane exits non-zero with NO prior loud record — the class the
#     ERR trap structurally cannot see (fatal expansion errors).
# A lane failure that already produced records (fail_gate incremented
# $SHEYTAN_LOUD_ERRORS) exits WITHOUT a duplicate record; a lane death
# that would previously have been silent can never be silent again.
# SIGKILL (OOM killer / runner force-kill) remains the one untrappable
# class — the runner reports it as its own exit code, and it is
# documented as an honest boundary in the diagnostics note.
#
# Bash 3.2 compatible by construction: no arrays beyond BASH_LINENO,
# no process substitution, no declare, portable $(( )).
#
# Test harness: scripts/ci/tests/test-loud-death.sh exercises all four
# mechanics on every host (no macOS required).

# Counter of loud records already emitted by this lane. fail_gate in a
# lane increments it after writing its own specific record, so the EXIT
# trap never duplicates explained failures.
SHEYTAN_LOUD_ERRORS=0

# Job identity for the records; the lane sets it right after computing
# its own JOB value. Before that the record says "pre-job-identity".
SHEYTAN_LOUD_JOB="pre-job-identity"

loud_death_emit() {
  # $1 class, $2 line, $3 command, $4 exit code. The record ALWAYS goes
  # to stderr (the hosted raw log the diagnostics contract scans); the
  # $CI_LOG_FILE append is best-effort because the file may not exist
  # yet when a pre-gate death happens.
  _ld_line="ERROR: loud-death record (${1:-unknown}) in job ${SHEYTAN_LOUD_JOB:-unknown} at line ${2:-unknown} (command: ${3:-unknown}; exit ${4:-unknown}) — a lane death must never be evidence-less again (run 46188188887)"
  printf '%s\n' "$_ld_line" >&2
  if [ -n "${CI_LOG_FILE:-}" ]; then
    printf '%s\n' "$_ld_line" >>"$CI_LOG_FILE" 2>/dev/null || true
  fi
  SHEYTAN_LOUD_ERRORS=$((SHEYTAN_LOUD_ERRORS + 1))
  return 0
}

# ERR trap: unguarded command failures get a record and CONTINUE (the
# caller's `|| fail_gate` evidence path still owns guarded failures).
trap 'rc=$?; if [ "$rc" -ne 0 ]; then loud_death_emit "ERR-trap" "${BASH_LINENO[0]:-unknown}" "${BASH_COMMAND:-unknown}" "$rc"; fi' ERR

# EXIT trap: the safety net for everything the ERR trap cannot see —
# fatal expansion errors (set -u), pre-gate `exit N`, sourcing failures.
# Fires only when no loud record was emitted yet, so an explained
# failure (gates that failed with their own ERROR records) exits quietly.
trap 'rc=$?; if [ "$rc" -ne 0 ] && [ "$SHEYTAN_LOUD_ERRORS" -eq 0 ]; then loud_death_emit "EXIT" "unlocated" "(shell exited without any prior diagnostic record)" "$rc"; fi' EXIT
