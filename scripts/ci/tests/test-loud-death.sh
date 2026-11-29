#!/usr/bin/env bash
# test-loud-death.sh — mechanical proof of the loud-death evidence
# contract (scripts/ci/loud-death.sh), run 46188188887.
#
# The macOS lane failed hosted twice with ZERO scannable diagnostics.
# The fix is the loud-death contract; this fixture proves its mechanics
# on ANY host with bash (no macOS required):
#   1. a fatal expansion error (set -u unbound variable) — the class the
#      ERR trap structurally cannot see — still emits an ERROR record;
#   2. an unguarded command failure emits exactly one ERR-trap record;
#   3. a pre-gate `exit 1` with no prior record emits an EXIT record;
#   4. an explained failure (a gate already emitted its record) exits 1
#      WITHOUT a duplicate loud record;
#   5. a clean exit emits nothing.
# Every case runs in an isolated subshell with its own stderr capture;
# failures are asserted with exact counts, never vibes.

set -u
here="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)" || exit 1
LOUD="$here/../loud-death.sh"

if [ ! -f "$LOUD" ]; then
  echo "ERROR: loud-death.sh not found at $LOUD"
  exit 1
fi

fails=0

# run_case <name> <expected_min_records> <expected_max_records> <script...>
run_case() {
  _name="$1"; _min="$2"; _max="$3"; shift 3
  _errfile="$(mktemp "${TMPDIR:-/tmp}/loud-death-XXXXXX")" || exit 1
  ( "$@" ) 2>"$_errfile"
  _rc=$?
  _count="$(grep -c '^ERROR: loud-death record' "$_errfile" 2>/dev/null || true)"
  rm -f "$_errfile"
  if [ "$_count" -ge "$_min" ] && [ "$_count" -le "$_max" ]; then
    echo "PASS $_name (records=$_count rc=$_rc)"
  else
    echo "FAIL $_name: expected records in [$_min..$_max], observed $_count (rc=$_rc)"
    fails=$((fails + 1))
  fi
}

# 1. set -u fatal expansion error — previously the silent class.
run_case "unbound-variable-death" 1 1 bash -c '
  set -u
  . "$0"
  printf "%s" "${SHEYTAN_LUOD_DEATH_UNSET_PROBE}"' "$LOUD"

# 2. unguarded command failure — exactly one ERR-trap record.
run_case "unguarded-failure" 1 1 bash -c '
  . "$0"
  false
  exit 0' "$LOUD"

# 3. pre-gate exit 1 with no prior record — EXIT record required.
run_case "pre-gate-exit" 1 1 bash -c '
  . "$0"
  exit 1' "$LOUD"

# 4. explained failure — the gate already emitted its record; the EXIT
#    trap must NOT duplicate it.
run_case "explained-failure-no-duplicate" 1 1 bash -c '
  . "$0"
  loud_death_emit "gate-x" "12" "false" "1"
  exit 1' "$LOUD"

# 5. clean exit — no records at all.
run_case "clean-exit" 0 0 bash -c '
  . "$0"
  exit 0' "$LOUD"

if [ "$fails" -ne 0 ]; then
  echo "ERROR: loud-death contract fixture failed $fails case(s)"
  exit 1
fi
echo "loud-death contract: all cases PASS"
exit 0
