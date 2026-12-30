# Accounting and diagnostics

## Cucumber Messages accounting
- `verify.Account` matches each expected scenario (including expanded Scenario Outline rows) by relative feature path and line number and verifies one-to-one step coverage.
- Missing scenarios, duplicate scenario runs, unexpected extra scenarios, incomplete reports, non-zero command exits when all scenarios passed, and failed `BeforeAll`/`AfterAll` run hooks each produce accounting problems.
- `undefined` and `ambiguous` step bindings remain recorded in `Acceptance.BindingProblems` even when another step in the scenario failed.

## Screen capture custody
- `verify.RunAcceptance` provides a fresh `KOGEN_CAPTURE_DIR` outside the checkout and copies regular valid `.png` files placed directly in it into a private custody directory beside the report with verified `SHA256` and `Size`.
- Symlinks, non-PNG files, invalid PNG files, and files inside subdirectories of `KOGEN_CAPTURE_DIR` are recorded in `Captures.Ignored` and are not copied into custody.

## Diagnostic secret redaction
- `verify.NewRedactor` masks values of at least 8 bytes from secret-named environment variables (`TOKEN`, `KEY`, `PASSWORD`, `SECRET`) and from secret-named string fields in `~/.kogen/credentials/*.json`, as well as `Authorization` headers, `Bearer` tokens, and labeled secret assignments and long options, replacing them with `[REDACTED]`.
- Environment and credential values shorter than 8 bytes stay unmasked, and invalid UTF-8 bytes are replaced with U+FFFD.

## Environment failure classification
- `verify.EnvFailure` returns the first matching environment failure line from a non-zero check result: unindented Go test timeout panics, disk quota or memory exhaustion, network resolution failures, and shell, dash, `env`, or launcher command-not-found lines.
- `EnvFailure` returns no match for zero-status checks and ignores non-timeout environment-looking text logged inside a failing `--- FAIL:` Go test block while still matching an unindented `panic: test timed out after ` line.

## Named-test and runner-observer diagnostics
- For a failed acceptance step naming Go test IDs or `-run` selectors alongside Go test output where a required test did not run or was skipped, `Account` appends the required-test diagnostic and populates `ScenarioResult.Unwritten` for tests that did not run.
- A `-run` flag quoted without Go test output does not trigger missing-named-test diagnostics.
- `Account` sets `ScenarioResult.RunnerObserver` when a failed step's Minitest or ExUnit summary reports a passing run, invalidated tests, or zero Minitest runs with an anchored literal name filter, and exempts negative tests whose first non-blank line states an expected failure or non-zero exit.

## Bounded, grouped repair feedback
- `Pass.Feedback` masks labeled secrets, groups identical normalized failures across scenarios or checks into one entry naming the group, includes `NotRun` notices, keeps the output within 16,384 UTF-8 bytes on complete line boundaries with a trailing `left out N items, B bytes` notice when truncated, and for long failed-check output selects failure lines with surrounding context and the end (or the beginning and end when none match) while marking omitted line counts and naming any saved masked full-output file.

## Acceptance suite coverage
- When `Input.AcceptanceSuite` names a feature folder, `Verify` records `.feature` files executed by acceptance or reported in `KOGEN_CHECK_REPORT` JSON, lists unexecuted `.feature` files in `UncoveredAcceptance`, and fails the pass when `RequireFullCoverage` is true.
