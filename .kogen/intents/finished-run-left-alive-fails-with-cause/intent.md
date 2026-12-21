# Fail acceptance when finished run stays alive

Slug: finished-run-left-alive-fails-with-cause
Model: not applicable — failing an acceptance pass and attempt step when reportStop ends a lingering command changes outcome classification and feedback for one stop condition without adding state transitions
Acceptance:
- .kogen/intents/finished-run-left-alive-fails-with-cause/acceptance.feature
- features/steps/finished-run-left-alive-fails-with-cause__steps.js
- features/steps/finished-run-left-alive-fails-with-cause__driver/testdata/driver.go

When Verification (`verify.Verify` / `runFeature` in `verify/run.go`) ends an acceptance command after `acceptanceExitGrace` (`reportStop` in `verify/reportwatch.go`, used from `verify/env.go` and `verify/attempt.go`, the stop that logs `acceptance_report_complete`), the lingering command is no longer treated as a green pass:
- The acceptance pass fails (`Failing` holds `"acceptance"`), also when every expected scenario in the report passed.
- The acceptance pass feedback starts with one fixed line: `acceptance command did not exit after its run finished: something it started is still open (a connection, a child process or a timer); close it in the step files or the driver`. After it come the scenario results from the report as today, so any failed scenario is still named, and `acceptance timed out` does not appear.
- With an `Attempt` in the context (`verify/attempt.go`), the acceptance step is recorded with status `"failed"` and `TimedOut` false, not `"passed"` and not `"timed_out"`.
- The `acceptance_report_complete` event and ending the whole process group stay as they are.

Unchanged: a command that exits by itself within `acceptanceExitGrace` is accounted as today, with no fixed line and no `acceptance_report_complete` event. A report without `testRunFinished`, or with a cut-off last line, is still never ended by the report watcher.

Earlier Intent `acceptance-ends-when-report-finishes` has `.kogen/intents/acceptance-ends-when-report-finishes/acceptance.feature` updated for the two scenarios made false by this change (passing command stopped after grace now fails with the fixed line; approval attempt now records `"failed"` rather than `"timed_out"`), while its failing-scenario and remaining scenarios stay true and its historical `intent.md` stays untouched. Existing tests in `verify/reportwatch_test.go` that expected passing outcomes when stopped after grace are updated to assert the failing outcome and fixed line.

## Decisions
- Fail acceptance passes stopped after acceptanceExitGrace and prepend the fixed left-alive cause line before report scenario results (decision: D1, round 1) (constraint: When Verification ends an acceptance command after acceptanceExitGrace (the stop that logs acceptance_report_complete), the acceptance pass fails (Failing contains "acceptance") even when every expected scenario in the report passed) (constraint: The acceptance pass feedback starts with the fixed line "acceptance command did not exit after its run finished: something it started is still open (a connection, a child process or a timer); close it in the step files or the driver", followed by the scenario results from the report as today and without "acceptance timed out") (constraint: The acceptance_report_complete event and ending the whole process group stay unchanged) (evidence: verify/reportwatch.go; verify/env.go; verify/run.go; verify/pass.go; verify/report.go) (source: request)
- Record approval Attempt acceptance steps stopped after acceptanceExitGrace as failed rather than passed or timed_out (decision: D2, round 1) (constraint: With an Attempt in the context, an acceptance command ended after acceptanceExitGrace is recorded with status "failed" and timed_out false, never "passed" and never "timed_out") (evidence: verify/attempt.go; verify/run.go) (source: request)
- Keep normal accounting for timely exits and incomplete reports, and update acceptance-ends-when-report-finishes and reportwatch tests for the new failing outcome (decision: D3, round 1) (constraint: A command that exits by itself within acceptanceExitGrace is accounted as today with no fixed left-alive line and no acceptance_report_complete event) (constraint: A report without testRunFinished or with a cut-off last line is never ended by the report watcher) (constraint: Update .kogen/intents/acceptance-ends-when-report-finishes/acceptance.feature and verify/reportwatch_test.go where they expected passing outcomes for commands stopped after grace, while keeping all other assertions and scenarios unchanged) (evidence: verify/reportwatch.go; verify/reportwatch_test.go; .kogen/intents/acceptance-ends-when-report-finishes/acceptance.feature) (source: request)

## Proof size
A small Go test driver (`features/steps/finished-run-left-alive-fails-with-cause__driver/testdata/driver.go`) is used because `verify` is a Go library package with no CLI binary and `acceptanceExitGrace` is an unexported package variable in `verify`, so no existing step or fixture can observe `Verify` or `Attempt` with a contracted `acceptanceExitGrace`. The step file compiles the test binary once per run (`go test -c`) and reuses it across all three scenarios.

## Source comparison
- Addressed: ending a passing acceptance command after `acceptanceExitGrace` returns without a runner error, puts `"acceptance"` in `Failing`, includes the fixed left-alive cause line in pass feedback, stops the process group, and logs `acceptance_report_complete` (scenario "Passing acceptance command left alive after testRunFinished fails with cause").
- Addressed: ending a failing acceptance command after `acceptanceExitGrace` puts the fixed left-alive cause line before the report's failing scenario in pass feedback and omits `acceptance timed out` (scenario "Failing acceptance command left alive after testRunFinished reports the cause before the scenario failure").
- Addressed: with an `Attempt` in the context, ending a passing acceptance command after `acceptanceExitGrace` records the acceptance step as `failed` with `timed_out` false (scenario "Approval attempt records a failed acceptance step when stopped after testRunFinished").
- Addressed: earlier Intent `acceptance-ends-when-report-finishes` has `.kogen/intents/acceptance-ends-when-report-finishes/acceptance.feature` updated for the two scenarios made false, and `verify/reportwatch_test.go` is updated accordingly.
- Unchanged: commands exiting by themselves within `acceptanceExitGrace`, and reports without `testRunFinished` or with a cut-off last line.

## Tests
- Passing acceptance command stopped after `acceptanceExitGrace` fails the pass with `"acceptance"` in `Failing`, includes the fixed left-alive line, stops child processes, and logs `acceptance_report_complete`: update the passing-report-stopped subtest in `verify/reportwatch_test.go` (integration)
- Failing acceptance command stopped after `acceptanceExitGrace` puts the fixed left-alive line before the failing scenario in pass feedback and omits `acceptance timed out`: update the failing-report-stopped subtest in `verify/reportwatch_test.go` (integration)
- Approval `Attempt` records the acceptance step as `failed` with `TimedOut` false when a passing command is stopped after `acceptanceExitGrace`: update the passing-report-under-Attempt subtest in `verify/reportwatch_test.go` (integration)
- Commands exiting within `acceptanceExitGrace` and reports without `testRunFinished` or with a cut-off last line keep their existing accounting and timeout behavior: existing subtests in `verify/reportwatch_test.go` (existing)

## Feasibility
- none
