## 2026-12-19 (run 50245688224 repair) — package-status-record "required flag empty" signature class closed

The run-50245688224 build-windows failure was NOT a new gate contract:
the run-48156893106 py->Go port left the legacy script-path element
inside the PowerShell caller's $statusArgs array. Go's flag package
stops parsing at the first non-flag argument, so write-package-status
saw zero flags and exited 2 with seven "required flag --X is empty or
unset" lines (reproduced). build-windows.ps1 now passes FLAGS ONLY and
the writer rejects positional arguments with a named contract error;
the signature carries a hint rule in internal/cilog/hints.go
("flags-only-invocation-required-remove-legacy-positional-from-caller-args")
and regression tests cover both directions (positional rejected;
flags-only invocation writes the record, exit 0). The same class in
ANY Go CI tool is diagnosable from the consolidated report without
re-deriving the mechanism.

## 2026-12-18 (run 50138503001/50138503162 repair) — collector rc=2 signature class closed

The run-50138503001 `collector_rc=2; build rc=0` + manifest-missing
signature (run 42376176493 class) had a NEW producer cause: the Go
write-manifest binary was invoked in collect-logs / codeql-collect
without ever being built in those jobs. Both jobs now run a
"Build pure-Go CI tools (host binaries)" step (env -u
GOOS/GOARCH/CGO_ENABLED guards); build-android prebuilds validate-apk.
The emergency emitter is pure Go (scripts/ci/emergencyemit) and
reproduces the exact record schema of the fallback reports, including
the run-42376176493 manifest-state diagnosis records. The
build-vs-invoke contract is pinned by
scripts/ci/tests/test-workflow-ci-tools-contract.sh (negative control
included).

# CI diagnostics — reading a red (or green) run

Status: current as of run 42939743766 repair (2026-11-11).

## The one consolidated report

Every `build` run (the canonical workflow build.yml, renamed from
build-desktop.yml in the run 44449832903 repair) and every independent
`codeql` run uploads exactly ONE user-facing diagnostics artifact, under
the SAME name and the SAME direct-delivery mode (run-45042834040 parity
repair: the CodeQL report used to be a ZIP-wrapped `log.txt` artifact;
both workflows now deliver a plain-text download):

- **`SHEYTAN-Music-Visualizer-all-logs.txt`** — a single plain-text file
  containing ONLY `WARNING|`/`ERROR|` records in the stable schema
  (platform/job/step/gate/command/exit/tool/file/line/column/source/
  hint/message; `hint=` carries the known-root-cause next action when a
  record matches a signature in `internal/cilog/hints.go` — the
  run-45042834042 "faster and more accurate updates" format upgrade),
  strict printable-ASCII + LF byte contract (no tabs, no CR, no BOM, no
  ANSI, no `===`/`---` runs), an EMPTY file on a clean run (zero
  diagnostics is a valid report; the collector exits 0 and the
  collection job stays green — the run-45042834040 empty-report repair),
  and a 256 KiB ceiling enforced fail-closed (records are never
  truncated; an overflow fails the collector). Compiler positions are
  extracted into the structured `file`/`line`/`column` fields with
  `source=EXACT` wherever the raw diagnostic carries them (GitHub
  annotation properties or embedded `path:line:col` positions), so a
  red run names the exact source location instead of prose. Metadata,
  job/step/gate tables and success summaries live in the GitHub Actions
  job summary (written via `ci-log-collector --summary`), never in this
  file; raw job logs never enter it either (the API-recovered logs
  contribute their diagnostic LINES only). The artifact is uploaded
  with `archive: false`: download it and open it in any editor; there
  is no ZIP wrapper.

Temporary per-job log-part artifacts (`*-logs-part-attempt*`) are internal
collector inputs. The collector deletes them only after the consolidated
report upload has succeeded and its artifact identity has been recorded;
if that upload fails, the log parts are preserved and the job fails.

## Application packages (never diagnostics)

Exactly two application artifacts exist, produced only by their platform
jobs:

- `SHEYTAN-Music-Visualizer-windows-x64.zip`
- `SHEYTAN-Music-Visualizer-linux-x64.tar.gz`

Each archive contains exactly one top-level application directory. When a
non-package quality gate failed but the package itself passed its
package-integrity, metadata, runtime and license checks, the single
canonical package is still uploaded and labeled **TEST-ONLY — required
gates failed** in the job summary; the required job and the workflow stay
red. If the package itself fails its checks, no unusable package is
uploaded. There is no raw EXE, no staged-folder archive and no "recovery"
variant — this contract replaced the run-42921967187 recovery path.

## Gate statuses and what they mean

| Status | Meaning | Is it a failure? |
|---|---|---|
| PASS | The gate's command record has `EXIT_CODE: 0 PASS` | no |
| FAIL | The gate's command record has a nonzero exit code | yes |
| SKIPPED | The gate was intentionally not run (`SKIPPED: gate <name> (<reason>)`) — e.g. its input was never produced | not a command failure; the run summary must explain it |
| BLOCKED | A prerequisite is missing (`BLOCKED: gate <name> (<reason>)`) — e.g. no Go toolchain | not a command failure; the run stays red |

Rules the collector enforces (run 42026322748 / 41915116613 contract):

- A gate's status comes ONLY from its own structured `EXIT_CODE:` record.
  Output presence, a created file or a later gate never implies success.
- `SKIPPED` and `BLOCKED` are never converted into `PASS`.
- A required job that ends without ANY gate record is reported as
  **GATES NOT REACHED** — never as a pass.

## Root-cause grouping

Failed gates keep their raw failure in the gate table; the report's
**ROOT-CAUSE GROUPING** section adds the shared causes. Membership requires
the exact failure signature inside the gate's own captured output:

- `GPU palette uniform not reaching shader` — signature
  `--- FAIL: TestPaletteReachesGPUShader` (one defect can fail several
  gates: Windows go-test, Linux go-test, Linux go-test-race,
  Linux gpu-validation).
- `zizmor invocation uses interpreter without installed module` — signature
  `No module named zizmor`.

Failures that match no known signature are listed as UNCLASSIFIED and are
never force-fitted into a group. The report also separates environment
capability limitations (software adapter, no physical audio, no Windows
FFmpeg on hosted runners) from failures.

## Per-gate JSON records

Every executed gate writes `ci-logs/gate-results/<gate>.result.json` with
the exact argv vector, working directory, UTC window, elapsed milliseconds,
exit code, verdict, run/attempt/commit/platform identity and the raw log
path. These records are the machine-readable source the collector
reconciles against the GitHub job conclusions. (Run 46255704023: the
hosted preflight job — which additionally wrote
`gate-results/static-workflow-validation.result.json` with the pinned
static-validator versions — was removed by explicit task order; the
per-gate record contract above is unchanged and covers every gate the
platform jobs execute.)

## Secret redaction

The collector redacts the GitHub token (exact-value) plus generic secret
patterns from everything it writes. It never prints runner credential
files or full environment dumps. Gate records carry only allowlisted
environment metadata.

## actionlint MUST run WITH shellcheck (hosted parity)

actionlint integrates shellcheck when a shellcheck binary is on PATH.
Hosted ubuntu runners preinstall shellcheck; most local environments do
not. A local "clean" actionlint run WITHOUT shellcheck is therefore
NOT hosted parity: run 45297707372's preflight failed on a shellcheck
finding (SC2034, an unused variable in codeql.yml's emergency-fallback
step) that no local no-shellcheck run could ever see. Before claiming a
local actionlint pass, install shellcheck (for example the pinned
v0.10.0 release tarball) and rerun:

```bash
actionlint -ignore 'unexpected key "queue" for "concurrency" section'   -ignore 'property "run_started_at" is not defined'
```

with `shellcheck` on PATH, and confirm `shellcheck --version` prints
first. A comment line whose first word after `#` is `shellcheck` is
parsed as a shellcheck DIRECTIVE — never write prose lines in `run:`
blocks that start that way.

The same parity class applies to pwsh-gated fixtures:
`test-ci-plumbing.sh`'s C17-21 group (and `Test-ResolveRepoRoot.ps1`'s
R8 fixture inside `test-package-gates.sh`) execute only when a `pwsh`
binary is on PATH; every session before 2026-11-24 recorded them
`NOT RUN` and the stale assertions inside them (D23b's pre-run-44648357437
`go test $goTags ./...` line, H30's pre-iOS-removal download count)
stayed invisible until a pwsh-capable host ran the suite. Install pwsh 7
before claiming a local plumbing/fixture pass.

Gate-body child safety (run 45347124889): a Capture-Step gate body that
references a parent-only build-script variable dies under
`Set-StrictMode -Version 3.0` with a message carrying no "error"
substring, so the filtered diagnostic log never shows the origin. The
P13 fixture (`scripts/ci/tests/audit-gate-bodies.py`, invoked by
`test-package-gates.sh`) audits every `build-windows.ps1` gate body for
parent-only variable references; extend it whenever a gate gains a new
documented preamble variable.

Manifest env parity (run 45455106994): the run manifest is written by
`scripts/ci/write-manifest.py`, whose `REQUIRED_CALLER_RESULTS` /
`REQUIRED_CALLER_DOWNLOADS` tuples must list EXACTLY the `RESULT_*` /
`DOWNLOAD_*` names the "Write run manifest" step of build.yml passes.
The writer fail-closes on any missing name BEFORE a manifest exists, so a
desync is always the "run manifest MISSING: the manifest step did not
create it" signature (run-42376176493 class). The run-45347124889 iOS
removal desynced the pair (writer still demanded RESULT_IOS) while the
H30 fixture masked it by exporting the iOS names; the H33 fixture in
`test-ci-plumbing.sh` now parses build.yml's manifest-step env block and
asserts both directions, so adding/removing a platform without updating
both sides fails locally.

Emergency-fallback completeness (run 45455106994; updated run
46255704023): the fallback step of collect-logs must pass ALL platform
conclusions to `emergency-report.sh` (`--result-build-windows`,
`--result-build-linux`, `--result-build-macos`,
`--result-build-android`). The hosted preflight job was removed by
explicit task order, so its `--result-preflight` argument no longer has
a caller (the script still accepts it for older manifests). The script
intentionally invents no records for unpassed arguments, so a missing
argument means a red lane with NO record in an emergency report — the
"exit without specific explanations" class. Any new required gate must
gain both a `RESULT_*` env row and a `--result-*` argument in the same
change.

macOS iconset contract (runs 45347124889 + 45455106994): iconutil
requires the iconset CONTENT (the documented Apple table, exact
names/dimensions, no extra entries) AND the SOURCE DIRECTORY named
`*.iconset`. The package-macos gate pre-validates the content file-by-file
(sips dimension reads with per-file ERROR lines) and converts from a
properly named `dist/AppIcon.iconset` copy; every conversion failure
carries its own ERROR line before the gate exits.

## Diagnosing a red run, in order

1. Open the run page; check which required job(s) are red.
2. Download `SHEYTAN-Music-Visualizer-all-logs.txt`.
3. Read section A (job/step conclusions) and section B (gate table).
4. Read the ROOT-CAUSE GROUPING; follow the listed occurrences into the
   raw logs (section 4) by the file:line provenance in each gate row.
5. Check ENVIRONMENT CAPABILITY LIMITATIONS before treating a software
   adapter or missing Windows FFmpeg as a defect.
6. If a package is marked TEST-ONLY, the package itself passed all
   package-level checks; only non-package gates failed.

## No-severity compiler/linker diagnostics are diagnostics (run 45532045379)

The extractor historically required a severity token (go: "path:LINE:COL:
error: text") or a FAIL prefix. Go build/link errors print NO severity
("path:LINE:COL: text", "link: duplicated definition of symbol ..."), clang
prints "Undefined symbols for architecture ..." and goffi stub failures
print "name: unhandled relocation for symbol". Every gate failure of that
class surfaced as a bare exit code with no consolidated-log record — the
run 45455106994 and 45532045379 build-macos lanes both failed this way.

Contract since run 45532045379 (internal/cilog/records.go, pinned by
records_linker_test.go):

- Go positions without severity (`*.go:LINE:COL: text`) are go-compiler
  ERROR records; URLs never parse as positions.
- Generic positions without severity are accepted only for known compiler
  source extensions (.c/.h/.cpp/.hpp/.cc/.cxx/.m/.mm/.rs/.swift/.kt/.kts/
  .s/.asm/.zig); text like "12:30: meeting" stays non-diagnostic.
- Linker shapes ("link: duplicated/undefined...", "Undefined symbols
  for ...", "name: unhandled relocation for ...") are go-linker ERROR
  records.

## Job conclusions are recorded, never rejected (run 45678113841)

Hosted run 45678113841: `build-macos` concluded **"abandoned"** (runner
lost mid-job on macos-26). The manifest writer's historical
four-value whitelist (`success|failure|cancelled|skipped`) failed
closed, the run manifest never existed, the collector refused (rc=2)
and the emergency fallback published UNVERIFIED coverage — the
run-42376176493 "manifest MISSING" signature returning through a
different door: this time the trigger was GitHub's OWN vocabulary, not
a repo bug.

Contract (enforced at both enforcement points, pinned by fixtures):

1. `scripts/ci/write-manifest.py` records the COMPLETE GitHub
   job-conclusion vocabulary verbatim: success, failure, cancelled,
   skipped, neutral, timed_out, action_required, startup_failure,
   abandoned. An unrecognized value is NEVER fail-closed: it is
   recorded as `result: "failure"` plus `result_raw`/`result_note`
   carrying the raw value, so the collector always receives a manifest
   and the consolidated report is always produced. Fail-closed remains
   for genuine input defects (missing env, non-numeric run/attempt,
   malformed SHA) — those are repository bugs.
2. `internal/cilog` accepts the same vocabulary. A required job whose
   conclusion is anything but success is a named failure; "abandoned"
   additionally names the runner-lost class in the failure row and in
   the missing-log-source classification (a lost runner can never have
   uploaded a log part). Genuinely invalid values ("green") remain a
   hard manifest error.
3. Consequence contract: a runner loss or a red required gate can make
   the RUN red (honest), but it can no longer blind the diagnostics
   chain. The next hosted run with any red lane produces a REAL
   consolidated report naming the failing job and its captured gate
   evidence. (Run 46255704023: the hosted preflight job no longer exists;
   the same contract now covers the four platform jobs and collect-logs.)

## Failed gates are self-describing (run 45532045379)

fail_gate (scripts/build/build-macos.sh) and Fail-Gate
(scripts/build/build-windows.ps1) emit an explicit, extractable
`ERROR: gate <name> FAILED (...)` record beside the captured output, so a
gate whose raw tool output matches no diagnostic pattern still produces a
specific consolidated-log record naming the gate. Any NEW gate in either
script must go through these helpers — a bare exit without the ERROR line
violates the no-unexplained-exit-code contract.

## Go gates must not inherit runtime env overrides (run 45532045379)

build-windows.ps1 sets SHEYTAN_LOG_DIR/SHEYTAN_DATA_DIR for its runtime
captures; the go-test/go-vet/go-build gates clear both overrides in their
own child process (Capture-Step command block), and the internal/logging
tests pin the environment hermetic regardless (clearLogDirEnv). Contract:
environment overrides set for RUNTIME evidence must never leak into Go
gates; tests that call Bootstrap/Init/Dir must clear SHEYTAN_LOG_DIR in
their own scope so the suite passes on any host with the override set.
