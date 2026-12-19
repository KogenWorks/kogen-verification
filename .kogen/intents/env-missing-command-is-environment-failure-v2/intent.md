# Report env missing command as environment failure

Slug: env-missing-command-is-environment-failure-v2
Model: not applicable — EnvFailure is a stateless function of one command result
Acceptance:
- .kogen/intents/env-missing-command-is-environment-failure-v2/acceptance.feature
- features/steps/env-missing-command-is-environment-failure-v2__steps.js

`EnvFailure` in `verify/envfailure.go` must also report the line the `env` program prints when a check runs a missing tool through `env`, in both the single-quoted Linux form (`env: '<command>': No such file or directory`) and the unquoted macOS form (`env: <command>: No such file or directory`), for any nonempty command name. It follows the existing missing-command rules in `verify/envfailure.go`: match only when exit status is nonzero, return the matched line trimmed of surrounding whitespace, and ignore lines inside a failing Go test's own log block. Add the unit test cases to the table in `TestEnvFailure` in `verify/envfailure_test.go`. Existing shell, dash, launcher, timeout, resource, authentication and network detections remain unchanged; nothing is removed and no setting is added.

## Decisions
- EnvFailure in verify/envfailure.go reports a nonzero check result as a missing-command environment failure when a trimmed line starts with "env: ", contains a nonempty command name (either unquoted or wrapped in matching single quotes), and ends with ": No such file or directory", returning that trimmed line (decision: D1, round 1) (evidence: verify/envfailure.go; verify/envfailure_test.go) (source: request)
- The env missing-command check follows the existing rules in verify/envfailure.go: zero exit status never matches, lines inside a failing Go test block are ignored, earlier matching lines in the output still win in line order, and existing shell, dash, launcher, timeout, resource, auth and network detections remain unchanged (decision: D2, round 1) (evidence: verify/envfailure.go; verify/envfailure_test.go) (source: request)
- Table-driven unit test cases covering quoted Linux env lines, unquoted macOS env lines, padded lines after compiler output, failing Go test logs, zero status and empty command names are added to TestEnvFailure in verify/envfailure_test.go (decision: D3, round 1) (evidence: verify/envfailure_test.go) (source: request)
- Acceptance exercises verify.EnvFailure through the existing features/steps/envfailure Go driver, compiled once on first use and reused across scenarios (decision: D4, round 1) (evidence: features/steps/envfailure/main.go; features/steps/dash-not-found-is-environment-failure__steps.js) (source: request)

## Source comparison
- Addressed: Linux quoted (`env: 'kogen-nonexistent-tool': No such file or directory`) and macOS unquoted (`env: kogen-nonexistent-tool: No such file or directory`) env missing-command lines with any command name are reported as environment failures in `verify/envfailure.go` (acceptance scenario "Both forms of the env line are environment failures").
- Addressed: a padded env line following compiler output is returned trimmed (acceptance scenario "A padded env line is returned trimmed").
- Addressed: an indented env line inside a failing Go test log and an unindented env line with status 0 are not reported, while the unindented line with status 127 is reported (acceptance scenario "A test's own log and a zero status do not count").
- Addressed: new cases added to the table in `verify/envfailure_test.go`.
- Unchanged: zero status never matches; existing shell, dash, launcher, timeout, resource, authentication and network detections in `verify/envfailure.go`.

## Tests
- Linux quoted and macOS unquoted env missing-command lines are environment failures, padded lines are returned trimmed, and failing Go test logs, zero status and empty command names are not: add table cases to TestEnvFailure in verify/envfailure_test.go (unit)
- Both env line forms, trimmed padded output, and rejection of failing Go test logs and zero status through the real entry point: acceptance.feature runs verify.EnvFailure via the existing driver (scenario)
- Existing shell, dash, launcher, resource, timeout, auth and network environment-failure rules: existing TestEnvFailure cases keep passing unchanged (existing)

## Feasibility
- none
