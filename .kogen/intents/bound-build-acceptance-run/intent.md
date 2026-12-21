# Bound build acceptance runs with a deadline

Slug: bound-build-acceptance-run
Model: not applicable — one fixed deadline bounds Build acceptance runs and converts a timeout into a failed acceptance pass; no new state machine or retry loop is added
Acceptance:
- .kogen/intents/bound-build-acceptance-run/acceptance.feature
- features/steps/bound-build-acceptance-run__steps.js
- features/steps/bound-build-acceptance-run__driver/testdata/driver.go

Build verification (`verify.Verify` calling `RunAcceptance` without an `Attempt`) must bound the acceptance command by one fixed limit, `buildAcceptanceDeadline`, a package variable in `verify` set to `20 * time.Minute` and contracted only by tests (like `shapeAcceptanceDeadline`, never by configuration). In `verify/env.go`, `runStepAs` passes `buildAcceptanceDeadline` as the timeout to `s.RunContext` for acceptance runs without an `Attempt`, so an acceptance process that stays alive asleep (which the watcher in `verify/hung.go` does not stop because a live process remains) is ended when the limit passes. When the limit passes, the command's whole process group is ended (the same stop as the step limit, followed by the existing step sweep so processes started by the command are no longer alive), and the pass is a failed acceptance pass rather than a runner error: `Verify` returns a nil error, `Pass.Failing` holds `["acceptance"]`, the next Build round can proceed, and `Pass.Feedback` contains `acceptance timed out`, the name of the last started scenario read from the partial report with `readStoppedReport`, the first failed step message if the report has one, and `wrote no output` when the command wrote no output before it was stopped.

Unchanged: Shape readiness (`BoundShapeAcceptance`) keeps `shapeAcceptanceDeadline` and its refusal; approval checks (`Attempt`) keep `StepTimeout`; commands that end in time are accounted as today; no earlier Intent scenario is changed or retired.

## Decisions
- Bound Build verification acceptance runs with package variable buildAcceptanceDeadline set to 20 minutes (decision: D1, round 1) (constraint: buildAcceptanceDeadline is a package variable in verify set to 20 * time.Minute and contracted only by tests, never by configuration) (evidence: verify/attempt.go; verify/env.go; verify/run.go) (source: request)
- Treat a Build acceptance timeout as a failed acceptance pass rather than a runner error and report the last started scenario, first failed step, and output state from readStoppedReport (decision: D2, round 1) (constraint: On timeout in Build verification, end the command's whole process group and sweep marked processes, return a nil runner error with Pass.Failing equal to ["acceptance"], and include acceptance timed out, the last started scenario and first failed step from readStoppedReport, and wrote no output when no output was written) (evidence: verify/run.go; verify/steptimes.go; verify/pass.go; verify/env.go) (source: request)
- Keep Shape readiness, approval step timeouts, and timely acceptance accounting unchanged (decision: D3, round 1) (constraint: Shape readiness keeps shapeAcceptanceDeadline and its refusal, approval checks keep StepTimeout, and commands that finish in time are accounted unchanged) (evidence: verify/readiness.go; verify/attempt.go; verify/run.go) (source: request)

## Proof size
A small Go test driver (`features/steps/bound-build-acceptance-run__driver/testdata/driver.go`) is used because `verify` is a Go library package with no CLI binary and `buildAcceptanceDeadline` is an unexported package variable in `verify`, so no existing step or fixture can observe `Verify` with a contracted `buildAcceptanceDeadline`. The step file compiles the test binary once per run (`go test -c`) and reuses it across all four scenarios.

## Source comparison
- Addressed: `buildAcceptanceDeadline` package variable in `verify` equals `20 * time.Minute` when not contracted, and is contracted only by tests like `shapeAcceptanceDeadline` (scenario "Default build acceptance deadline is 20 minutes").
- Addressed: `Verify` with `buildAcceptanceDeadline` contracted to 300 ms and an acceptance command that copies a report ending in failed scenario "Cards section", records a child pid, and sleeps 600s returns in under 10 seconds with nil error, `Pass.Failing` equal to `["acceptance"]`, feedback containing `Cards section`, `acceptance timed out`, and the first failed step message from `readStoppedReport`, and the recorded child process no longer alive (scenario "Timed-out build acceptance fails the pass with scenario and failure feedback and stops child processes").
- Addressed: `Verify` with `buildAcceptanceDeadline` contracted to 300 ms and a silent command sleeping 600s without writing a report returns `Failing` equal to `["acceptance"]` and feedback containing `acceptance timed out` and `wrote no output` (scenario "Silent timed-out build acceptance reports no output").
- Addressed: a timely acceptance command is accounted as before (scenario "Timely build acceptance is accounted as before").
- Unchanged: Shape readiness (`shapeAcceptanceDeadline` and its refusal), approval checks (`StepTimeout`), `verify/hung.go` no-live-process watching, and all earlier Intents.

## Tests
- Default `buildAcceptanceDeadline` equals `20 * time.Minute` when not contracted: add test in `verify` asserting `buildAcceptanceDeadline == 20*time.Minute` (unit)
- Build `Verify` with `buildAcceptanceDeadline` contracted to 300 ms, a report whose last started scenario is "Cards section" with a failed step, a recorded child pid, and `sleep 600` returns in under 10 seconds with nil error, `Failing` `["acceptance"]`, feedback containing `Cards section`, `acceptance timed out`, and the failed step message, and the child process no longer alive: add integration test in `verify` (integration)
- Build `Verify` with `buildAcceptanceDeadline` contracted to 300 ms and silent `sleep 600` without a report returns `Failing` `["acceptance"]` and feedback containing `acceptance timed out` and `wrote no output`: add integration test case in `verify` (integration)
- Timely Build acceptance command is accounted as before: acceptance scenario and existing `verify` pass tests (regression)
- Shape readiness (`shapeAcceptanceDeadline`) and approval (`StepTimeout`) timeouts keep their existing behavior: existing `verify` readiness and attempt tests (existing)

## Feasibility
- none
