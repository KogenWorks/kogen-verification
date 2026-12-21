# Configure build acceptance run timeout

Slug: build-acceptance-limit-is-configured
Model: not applicable — configuring the build acceptance limit from Input.Config.Acceptance maps three static configuration cases (unset default, explicit duration, none) to one timeout value and feedback format without new state transitions
Acceptance:
- .kogen/intents/build-acceptance-limit-is-configured/acceptance.feature
- features/steps/build-acceptance-limit-is-configured__steps.js
- features/steps/build-acceptance-limit-is-configured__driver/testdata/driver.go

Update `github.com/KogenAI/kogen-coordinator` in `go.mod` and `go.sum` to `v0.0.0-20261221152651-ccbffcc49f7f` (commit `ccbffcc49f7f7fd66a1ff6fd3be34b3ea5f01b05`), which adds `Timeout` and `TimeoutExplicit` to `project.Acceptance`.

Build verification (`verify.Verify`) resolves the acceptance command's wall-time limit from `Input.Config.Acceptance` (`acceptance.timeout`):
- No setting (`Config.Acceptance == nil` or `!Config.Acceptance.TimeoutExplicit`): 30 minutes. `buildAcceptanceDeadline` in `verify/attempt.go` becomes `30 * time.Minute`, still contracted by focused tests.
- Explicit duration (`TimeoutExplicit` is true and `Timeout > 0`): that limit replaces `buildAcceptanceDeadline`.
- Explicit `none` (`TimeoutExplicit` is true and `Timeout == 0`): the acceptance run has no wall-time limit, so `buildAcceptanceDeadline` does not apply.

On timeout, `timedOutAcceptance` in `verify/run.go` keeps the existing feedback (last started scenario, first failure, step times, output) and its first line names the limit and the setting:
- Default limit (30 minutes uncontracted, or the contracted `buildAcceptanceDeadline`): `acceptance timed out after <seconds> (limit 30m0s, the default; set acceptance.timeout in .kogen/project.yaml to raise it, or none to remove it)` followed by ` and was stopped with its process group`.
- Explicit limit: `acceptance timed out after <seconds> (limit <limit>, from acceptance.timeout) and was stopped with its process group`.

Unchanged: Shape readiness keeps `shapeAcceptanceDeadline` and its refusal; approval checks keep `StepTimeout`; `RunAcceptance` keeps its exported signature.

Earlier Intent `bound-build-acceptance-run` is updated so its default deadline expectation changes from 20 minutes to 30 minutes across its `acceptance.feature`, step file, `intent.md`, `controls.json`, and `TestBuildAcceptanceDeadlineDefault` in `verify/steptimes_test.go`, and `features/steps/bound-build-acceptance-run__driver/testdata/driver.go` is updated to use `Config.Acceptance.Timeout` with `TimeoutExplicit` set while its other three scenarios remain true.

## Decisions
- Configure Build verification acceptance timeout from Input.Config.Acceptance with a 30-minute default in buildAcceptanceDeadline (decision: D1, round 1) (constraint: Update github.com/KogenAI/kogen-coordinator in go.mod and go.sum to v0.0.0-20261221152651-ccbffcc49f7f and resolve the Build acceptance limit from Input.Config.Acceptance: default to buildAcceptanceDeadline (30 * time.Minute, still contracted by tests) when unset or TimeoutExplicit is false, use Config.Acceptance.Timeout when TimeoutExplicit is true and Timeout > 0, and apply no timeout when TimeoutExplicit is true and Timeout == 0 (none)) (evidence: go.mod; verify/attempt.go; verify/env.go; verify/run.go) (source: request)
- Name the active limit and acceptance.timeout setting in timedOutAcceptance feedback (decision: D2, round 1) (constraint: Keep the existing timeout feedback (last started scenario, first failure, step times, output) and format the first line with limit <limit>, the default; set acceptance.timeout in .kogen/project.yaml to raise it, or none to remove it when using the default, or limit <limit>, from acceptance.timeout when set explicitly) (evidence: verify/run.go; verify/steptimes_test.go) (source: request)
- Preserve Shape readiness and approval step bounds and update bound-build-acceptance-run's default deadline expectation to 30 minutes (decision: D3, round 1) (constraint: Keep shapeAcceptanceDeadline and its refusal in Shape readiness, keep StepTimeout in approval Attempts, keep RunAcceptance's exported signature unchanged, and update bound-build-acceptance-run's default deadline expectation and TestBuildAcceptanceDeadlineDefault from 20 minutes to 30 minutes) (evidence: verify/attempt.go; verify/readiness.go; verify/steptimes_test.go; .kogen/intents/bound-build-acceptance-run/acceptance.feature; features/steps/bound-build-acceptance-run__steps.js) (source: request)

## Proof size
A small Go test driver (`features/steps/build-acceptance-limit-is-configured__driver/testdata/driver.go`) is used because `verify` is a Go library package with no CLI binary and `buildAcceptanceDeadline` is an unexported package variable in `verify`, so no existing step or fixture can observe `Verify` with a contracted `buildAcceptanceDeadline` and explicit `project.Acceptance` timeout settings. The step file compiles the test binary once per run (`go test -c`) and reuses it across all five scenarios.

## Source comparison
- Addressed: default Build acceptance limit is 30 minutes when `Config.Acceptance` carries no setting, and `buildAcceptanceDeadline` becomes this default while remaining contractible by tests (scenario "Default build acceptance limit is 30 minutes when unset").
- Addressed: an explicit `acceptance.timeout` bounds `Verify`, returns a failed acceptance pass with `Failing` equal to `["acceptance"]`, keeps partial-report feedback, and reports `limit <limit>, from acceptance.timeout` (scenario "Explicit acceptance.timeout bounds Verify and names the setting in feedback").
- Addressed: an unset `acceptance.timeout` uses `buildAcceptanceDeadline` and reports `acceptance timed out after <seconds> (limit 30m0s, the default; set acceptance.timeout in .kogen/project.yaml to raise it, or none to remove it)` (with the active default duration) on timeout (scenario "Unset acceptance.timeout uses buildAcceptanceDeadline and names the default in feedback").
- Addressed: an explicit `acceptance.timeout` of `none` removes the limit so a command outliving a contracted default completes with a green pass (scenario "Explicit acceptance.timeout of none removes the limit").
- Addressed: an explicit duration setting replaces the default so a command outliving a contracted default completes with a green pass within the explicit limit (scenario "Explicit acceptance.timeout replaces the default").
- Addressed: earlier Intent `bound-build-acceptance-run` (`acceptance.feature`, step file, `intent.md`, `controls.json`, and `features/steps/bound-build-acceptance-run__driver/testdata/driver.go`) and `TestBuildAcceptanceDeadlineDefault` in `verify/steptimes_test.go` are updated to the 30-minute default and `acceptance.timeout` setting.
- Unchanged: Shape readiness (`shapeAcceptanceDeadline` and its refusal) and approval checks (`StepTimeout`).

## Tests
- Default Build acceptance deadline is 30 minutes when `Config.Acceptance` carries no setting: update `TestBuildAcceptanceDeadlineDefault` in `verify/steptimes_test.go` (unit)
- Explicit `acceptance.timeout` duration bounds `Verify` and names `from acceptance.timeout` in feedback: add integration test case in `verify/steptimes_test.go` (integration)
- Unset `acceptance.timeout` uses `buildAcceptanceDeadline` and names `the default` and `set acceptance.timeout in .kogen/project.yaml` in feedback: add integration test case in `verify/steptimes_test.go` (integration)
- Explicit `acceptance.timeout` of `none` removes the limit so the default does not apply: add integration test case in `verify/steptimes_test.go` (integration)
- Explicit `acceptance.timeout` duration replaces a shorter contracted default: add integration test case in `verify/steptimes_test.go` (integration)
- Shape readiness (`shapeAcceptanceDeadline`) and approval checks (`StepTimeout`) keep their existing bounds: existing `verify` readiness and attempt tests (existing)

## Feasibility
- none
