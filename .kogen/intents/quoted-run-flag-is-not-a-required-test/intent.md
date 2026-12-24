# Ignore run flags quoted without test output

Slug: quoted-run-flag-is-not-a-required-test
Model: not applicable — the analysis reads one failure message and keeps no state
Acceptance:
- .kogen/intents/quoted-run-flag-is-not-a-required-test/acceptance.feature
- features/steps/quoted-run-flag-is-not-a-required-test__steps.js
- features/steps/quoted-run-flag-is-not-a-required-test__driver/probe_test.go

The named-test analysis (`missingNamedTests` in `verify/namedtests.go`) takes every run flag in a failure message as a required test. A step that only compares the lines of a document quotes the expected line, for example `To check one tree, run go test ./orchard -run TestPear -count=1`, and `TestPear` is reported as unwritten although no test command ran. After this change such a quoted flag, with no Go test output in the message, adds nothing.

Unchanged:
- A real named test in a command that ran is still required: a flag echoed beside that command's output, naming a test the output does not show, is reported as today, also when the output is only a package result line.
- A test named by a step argument is required by the same rules as today, with or without output in the message.
- Skipped tests, tests that ran and failed, and every existing diagnostic sentence stay as they are.

Earlier Intents are history and the unit tests stay green. Add the two request examples as Go tests in `verify/named_feedback_test.go`, each with a step that has no argument naming a test: the failed step whose message is `expected the line "To check one tree, run go test ./orchard -run TestPear -count=1" exactly once`, and the same line among other lines of an expected document with a run flag selecting `TestPear` and `TestPlum` as alternatives. Both yield no feedback block and no unwritten test. Keep the comments of `verify/namedtests.go` true to the new rule.

## Decisions
- A test named only by a run flag in the failure message is required only when the same message also shows output of a Go test run: a verbose test row, a JSON test event, the no-tests-to-run notice, or a package result line that begins with ok or FAIL and names a package; without such output the flag is quoted text: it adds no required test, no feedback block and no unwritten test. (decision: D1, round 1) (evidence: verify/namedtests.go) (source: request)
- A package result line is read as Go prints it (`ok` or `FAIL` at the start of the line, any padding spaces, a tab, the package); it only lets run flags count and is not a test row, so reason sentences, tests named by step arguments and the `acceptance ran them in` line are decided as before. (decision: D2, round 1) (evidence: verify/namedtests.go; verify/envfailure_test.go) (assumption: a helper that turns the tab of a package result line into spaces and prints no other Go test output would not have its flagged test reported) (source: request)

## Source comparison
- Addressed: the request's example line and its use among other document lines with `TestPear` and `TestPlum` as alternatives are the first two scenarios of acceptance.feature.
- Addressed: the four kinds of Go test output (verbose row, JSON event, no-tests notice, `ok` or `FAIL` package line) are in the scenario Only Go test output makes a flagged test required.
- Addressed: tests named by step arguments are in the scenario A test named by a step argument is required as before.
- Addressed: skipped tests, tests that ran and failed and the existing sentences are kept by the existing tests of package verify; nothing of the request is omitted or superseded.

## Proof size
The analysis has no command or exported function that takes a failure message, and the request asks for steps with and without an argument naming a test. A small Go driver, compiled into package verify only for acceptance, hands it exactly those two inputs; going through a nested Cucumber run would need more fixture code for the same observation.

## Tests
- A run flag without Go test output adds no required test: the two request examples in verify/named_feedback_test.go (regression)
- A run flag beside each kind of Go test output still requires its test: cases in verify/named_feedback_test.go (unit)
- Step-argument tests, skipped and failed tests and the diagnostic sentences stay as they are: the tests of package verify pass unchanged (existing)

## Feasibility
- none
