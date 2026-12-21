# End acceptance runs when report finishes

Slug: acceptance-ends-when-report-finishes
Model: not applicable — one report-completion watcher stops an acceptance command after a fixed grace once the report holds testRunFinished with complete lines; no state machine or retry loop is added
Acceptance:
- .kogen/intents/acceptance-ends-when-report-finishes/acceptance.feature
- features/steps/acceptance-ends-when-report-finishes__steps.js
- features/steps/acceptance-ends-when-report-finishes__driver/testdata/driver.go

While an acceptance command runs via `RunAcceptance` (through `runStepAs` in `verify/env.go`, which hands non-attempt commands to `RunWatched` in `verify/hung.go` and approval attempts to `Attempt.run` in `verify/attempt.go`), Verification watches its report (`KOGEN_ACCEPTANCE_REPORT`) for a `testRunFinished` record with every non-empty line in the file being a complete JSON message. If the command is still alive after a grace period (`acceptanceExitGrace`, a package variable in `verify` set to `10 * time.Second` and contracted only by focused tests, never by configuration or `.kogen/project.yaml`), Verification ends the command's whole process group (as the step limit does, followed by the existing step sweep so processes started by the command are no longer alive), logs one `acceptance_report_complete` event with `grace_ms` in milliseconds to the run log, and judges the acceptance result by `accountRun` alone:
- The exit status of the stopped command is not counted: all expected scenarios passed yields a green acceptance pass with status 0, and any failed or missing scenario fails the pass with the same feedback as for a command that exited by itself (without `acceptance timed out`).
- This applies to every acceptance run, including Build passes (`Verify`) and approval attempts (`Attempt.run` in `verify/attempt.go`), recording the attempt's acceptance step as `passed` or `failed` from the report rather than `timed_out`.
- A command that ends by itself within `acceptanceExitGrace` is accounted as today and logs no `acceptance_report_complete` event.
- A report with no `testRunFinished` record, or with a cut-off last line, is never ended by this watcher; the command is waited for as today and logs no `acceptance_report_complete` event.

Unchanged: repositories need no edits to `.kogen/project.yaml`; `buildAcceptanceDeadline`, `shapeAcceptanceDeadline`, `StepTimeout`, and `RunWatched` (`verify/hung.go`) no-live-process watching keep their existing behavior, and no earlier Intent scenario is changed or retired (the scenarios of `.kogen/intents/bound-build-acceptance-run` write reports without a `testRunFinished` record, so the stop by limit still applies to them).

## Decisions
- Watch the acceptance report for a complete testRunFinished record and stop the command's process group after acceptanceExitGrace (10 seconds, contracted only by tests) (decision: D1, round 1) (constraint: acceptanceExitGrace is a package variable in verify set to 10 * time.Second and contracted only by focused tests, never by configuration or .kogen/project.yaml) (constraint: Stop the acceptance command's whole process group only when KOGEN_ACCEPTANCE_REPORT holds a testRunFinished record and every non-empty line of the file is a complete JSON message, and log one acceptance_report_complete event with grace_ms when the stop happens) (evidence: verify/env.go; verify/hung.go; verify/run.go; verify/attempt.go) (source: request)
- Judge an acceptance run stopped after report completion by accountRun alone and record Attempt steps from the report (decision: D2, round 1) (constraint: When stopped after report completion, ignore the stopped command's exit status, let accountRun decide pass or failure (status 0 when all expected scenarios pass, scenario failure feedback without acceptance timed out otherwise), and record any Attempt step as passed or failed from the report rather than timed_out) (evidence: verify/run.go; verify/report.go; verify/attempt.go; verify/pass.go) (source: request)
- Keep normal waiting and accounting for commands that exit within the grace or write reports without a complete testRunFinished record (decision: D3, round 1) (constraint: A command that exits by itself within acceptanceExitGrace, or whose report has no testRunFinished record or has a cut-off last line, is never stopped by the report watcher, logs no acceptance_report_complete event, and keeps existing timeout and exit-status accounting) (evidence: verify/env.go; verify/run.go; verify/report.go; verify/steptimes.go) (source: request)

## Proof size
A small Go test driver (`features/steps/acceptance-ends-when-report-finishes__driver/testdata/driver.go`) is used because `verify` is a Go library package with no CLI binary and `acceptanceExitGrace` and `buildAcceptanceDeadline` are unexported package variables in `verify`, so no existing step or fixture can observe `Verify` or `Attempt` with a contracted `acceptanceExitGrace`. The step file compiles the test binary once per run (`go test -c`) and reuses it across all scenarios.

## Source comparison
- Addressed: `acceptanceExitGrace` package variable in `verify` equals `10 * time.Second` when not contracted and is contracted only by focused tests (scenario "Default acceptance exit grace is 10 seconds").
- Addressed: `Verify` with a contracted grace and an acceptance command copying a passing report ending in `testRunFinished` then sleeping returns nil error, empty `Failing`, acceptance status 0, stops recorded child processes, and logs one `acceptance_report_complete` event with `grace_ms` (scenario "Passing acceptance command that stays alive after testRunFinished ends after grace").
- Addressed: `Verify` with a contracted grace and a failing report for scenario `Cards section` ending in `testRunFinished` then sleeping returns nil error, `Failing` `["acceptance"]`, feedback containing `Cards section` and not `acceptance timed out`, and stops recorded child processes (scenario "Failing acceptance command that stays alive after testRunFinished reports the scenario failure").
- Addressed: `Attempt` in context with contracted step bound records the acceptance step as `passed` (or `failed` for a failing report) rather than `timed_out` when stopped after `testRunFinished` (scenario "Approval attempt records a passing acceptance step when stopped after testRunFinished").
- Addressed: reports without `testRunFinished` or with a cut-off last line are not ended after grace, fall through to `buildAcceptanceDeadline` (`acceptance timed out`), and log no `acceptance_report_complete` event (scenarios "Acceptance report without testRunFinished is not ended after grace" and "Acceptance report with a cut-off last line is not ended after grace").
- Unchanged: commands exiting within the grace, `.kogen/project.yaml`, `RunWatched`, and all earlier Intents including `.kogen/intents/bound-build-acceptance-run`.

## Tests
- Default `acceptanceExitGrace` equals `10 * time.Second` when not contracted: add test in `verify` asserting `acceptanceExitGrace == 10*time.Second` (unit)
- Report completion detection requires both a `testRunFinished` record and every non-empty line to be a complete JSON object: add table-driven unit tests in `verify` covering complete reports, missing `testRunFinished`, empty files, and cut-off last lines (unit)
- Build `Verify` stops a sleeping acceptance command after `acceptanceExitGrace` when the report ends in `testRunFinished`, stops child processes, logs one `acceptance_report_complete` event with `grace_ms`, returns status 0 with empty `Failing` on a passing report, and returns `Failing` `["acceptance"]` with scenario feedback and without `acceptance timed out` on a failing report: add integration tests in `verify` (integration)
- Approval `Attempt` records the acceptance step as `passed` on a passing report and `failed` on a failing report rather than `timed_out` when stopped after `testRunFinished`: add integration test in `verify` (integration)
- Reports without `testRunFinished` or with a cut-off last line are not ended after `acceptanceExitGrace` and instead time out at `buildAcceptanceDeadline` with no `acceptance_report_complete` event: add integration tests in `verify` (integration)
- Commands that exit on their own within `acceptanceExitGrace` keep normal exit-status accounting with no `acceptance_report_complete` event: existing `verify` acceptance and pass tests plus focused regression case (regression)

## Feasibility
- none
