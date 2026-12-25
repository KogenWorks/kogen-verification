# Exempt negative tests from runner observer

Slug: runner-observer-negative-tests
Model: not applicable — runnerObserver is a stateless function of one failed step's message
Acceptance:
- .kogen/intents/runner-observer-negative-tests/acceptance.feature
- features/steps/runner-observer-negative-tests__steps.js
- features/steps/runner-observer-negative-tests__driver/main.go

In `verify/runnerobserver.go`, `runnerObserver` must return an empty string for a passing-run ExUnit or Minitest summary when the first non-blank line of the failed step's message states an expected failure or non-zero exit, so negative or mutation test steps that fail on a green base tree are not falsely refused by Shape's `runner_observer` gate (proven in lab experiment `runner-observer-negative-tests-20261225` on branch `lab/runner-observer-negative-tests-20261225`). Later lines of the failure message, such as embedded runner output, never decide exemption.

The wordings on the first non-blank line that exempt a passing-run result, in any case:
- `did not`, `didn't`, `does not`, `doesn't`, or `failed to` followed by `fail`.
- `expected`, optionally followed by `a`, `an`, or `the`, optionally followed by one of `test`, `command`, `run`, `guard`, `check`, `suite`, or `step`, followed by either `to fail`, or `failure` followed by a comma, a colon, or the end of the line.
- `expected` (optionally `a`) `non-zero` (or `nonzero`) `exit` or `status`.
- `expected` followed by `exit`, `exit code`, `exit status`, or `status`, followed by `!= 0` or `!== 0`.
- `expected` followed by `exit`, `exit code`, or `exit status` with a non-zero number.
- `must` or `should` followed by `fail`, `have failed`, `exit non-zero` (or `exit nonzero`), or `not pass`.
- `unexpectedly passed` or `passed unexpectedly`.

These remain refused when paired with a passing ExUnit or Minitest summary: an expected failure count, an expected non-zero number of tests, an expected HTTP status number, an expected failing test that should now pass, a bare strict-unequal-to-zero assertion, and any broken positive observer without an expected-failure header.

Invalidated-test ExUnit reports (`invalid > 0`) and zero-run anchored literal Minitest name-filter reports (`runs == 0`) are never exempted, even when the first non-blank line states an expected failure or non-zero exit. Failing, skipped, excluded, and zero-test summaries, `verify/report.go`, and existing consumers across `features/` and `.kogen/intents/` (where only `exunit-summary-runner-observer` exercises `runnerObserver` via `verify.Account`, with all four of its scenarios holding unchanged) remain unchanged.

Add `TestRunnerObserverNegativeTestsExemptAndBrokenPositiveRefused` in `verify/runnerobserver_test.go` covering the exempt wordings, the refused wordings, invalidated runs, anchored name filters, and exempt wording that appears only in runner output (verifiable with `go test ./verify -run '^TestRunnerObserverNegativeTestsExemptAndBrokenPositiveRefused$' -v -count=1 | grep -- '--- PASS'`).

## Decisions
- Exempt passing-run results in runnerObserver for both ExUnit and Minitest summaries when the first non-blank line of the failure message matches the request's expected-failure or non-zero-exit wordings (case-insensitive), ignoring later lines such as runner output (decision: D1, round 1) (evidence: verify/runnerobserver.go; verify/runnerobserver_test.go) (source: request)
- Keep invalidated ExUnit reports (invalid > 0) and zero-run anchored literal Minitest name-filter reports (runs == 0) non-exempt even when the first non-blank line states an expected failure or non-zero exit, and leave failing, skipped, excluded, zero-test summaries and verify/report.go unchanged (decision: D2, round 1) (evidence: verify/runnerobserver.go; verify/report.go) (source: request)
- Add TestRunnerObserverNegativeTestsExemptAndBrokenPositiveRefused in verify/runnerobserver_test.go covering exempt wordings, refused wordings, invalidated runs, anchored name filters, and exempt text appearing only in runner output (decision: D3, round 1) (evidence: verify/runnerobserver_test.go) (source: request)
- Exercise runnerObserver in acceptance through its real caller verify.Account via a small Go driver under features/steps/runner-observer-negative-tests__driver/main.go compiled once on first use (decision: D4, round 1) (evidence: verify/report.go; verify/runnerobserver.go) (source: request)

## Source comparison
- Addressed: exempting passing-run ExUnit and Minitest results in `verify/runnerobserver.go` (`runnerObserver`) based only on the first non-blank line across all seven case-insensitive wording families, preventing false `runner_observer` refusals (from `runner-observer-negative-tests-20261225` / `lab/runner-observer-negative-tests-20261225`; acceptance scenarios 1, 2, and 4).
- Addressed: keeping broken positive observers and the five narrowed non-exempt wordings refused (acceptance scenario 3).
- Addressed: never exempting invalidated ExUnit reports (`invalid > 0`) or zero-run anchored literal Minitest name-filter reports (`runs == 0`) (acceptance scenario 5).
- Addressed: adding `TestRunnerObserverNegativeTestsExemptAndBrokenPositiveRefused` in `verify/runnerobserver_test.go` (command `go test ./verify -run '^TestRunnerObserverNegativeTestsExemptAndBrokenPositiveRefused$' -v -count=1 | grep -- '--- PASS'`; `## Tests`).
- Unchanged: `verify/report.go`, failing/skipped/excluded/zero-test summaries, existing unit tests, and consumers across `features/` and `.kogen/intents/` (`exunit-summary-runner-observer` via `verify.Account`).

## Tests
- Exempt passing-run wordings, refused broken-positive wordings, invalidated runs, anchored name filters, and exempt wording only in runner output: add TestRunnerObserverNegativeTestsExemptAndBrokenPositiveRefused in verify/runnerobserver_test.go (unit)
- Passing ExUnit and Minitest summaries with negative-test headers, broken-positive headers, invalidated runs, anchored name filters, and later-line exempt text through verify.Account: acceptance.feature exercises the real accounting via the driver (scenario)
- Existing Minitest, ExUnit, and anchored name-filter cases stay green unchanged: existing TestRunnerObserver cases in verify/runnerobserver_test.go (existing)

## Proof size
- A small Go driver (`features/steps/runner-observer-negative-tests__driver/main.go`) is needed because `runnerObserver` is unexported in package `verify`, is reached through `verify.Account` in `verify/report.go`, and no existing step or fixture owned by this Intent can observe `verify.Account` directly. The driver builds one-scenario Cucumber Messages reports for failed step messages, runs `verify.Account`, and prints the resulting `RunnerObserver` strings; the step file compiles it once on first use.

## Feasibility
- none
