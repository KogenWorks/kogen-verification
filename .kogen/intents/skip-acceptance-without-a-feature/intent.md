# Skip acceptance on scenarioless whole passes

Slug: skip-acceptance-without-a-feature
Model: not applicable — boolean flag on verification input and pass records with no state transitions
Acceptance:
- .kogen/intents/skip-acceptance-without-a-feature/acceptance.feature
- features/steps/skip-acceptance-without-a-feature__steps.js
- features/steps/skip-acceptance-without-a-feature__driver/main.go

Add a `Scenarioless bool` field to `verify.Input` and `verify.Pass` so a package without an acceptance feature can be verified as a whole pass instead of a scoped stage gate. When `Input.Scenarioless` is set on a whole pass (`Stage == nil`), no Intent acceptance command runs, `Pass.Acceptance` is recorded as passed with zero scenarios (`Status: 0`, `Passed: 0`, `Failed: 0`, empty non-nil `Scenarios`, `Problems` and `BindingProblems`), `AcceptanceSuite` coverage is skipped without panicking or failing on uncovered features, `Pass.Scenarioless` is serialized as `"scenarioless":true` and restored by `UnmarshalJSON`, and `Pass.ChecksLine()` omits the acceptance part. Setup, fixers, Intent model, maintained models, maintained features, configured checks and maintained specifications run as before. When `Input.Scenarioless` is not set, the pass, its JSON record (omitting `"scenarioless"`), its `AcceptanceSuite` coverage and its `ChecksLine()` (including `"acceptance 0/0"`) behave as before. Add the three Go tests in `verify/` required by the command `test "$(go test ./verify -run '^TestScenariolessPassRunsNoAcceptanceAndStillRunsChecks$|^TestScenariolessPassWithAcceptanceSuiteDoesNotPanic$|^TestOnlyAScenariolessInputSkipsAcceptance$' -v | grep -c '^--- PASS')" -eq 3`.

## Decisions
- Add Scenarioless bool to verify.Input and skip the Intent acceptance item and acceptance suite coverage on whole passes when set (decision: D1, round 1) (constraint: Only a whole pass (Stage == nil) with Input.Scenarioless true skips the Intent acceptance command and AcceptanceSuite coverage) (constraint: Setup, fixers, Intent model, maintained models, maintained features, configured checks and maintained specifications run as before) (evidence: verify/run.go; verify/coverage.go) (source: request)
- Record acceptance as passed with zero scenarios and carry Scenarioless on verify.Pass with omitempty JSON serialization (decision: D2, round 1) (constraint: A scenarioless whole pass sets Pass.Scenarioless to true and initializes Pass.Acceptance with exit status 0, empty non-nil Scenarios, Problems and BindingProblems, and Passed 0) (constraint: Pass.MarshalJSON writes scenarioless with omitempty and Pass.UnmarshalJSON restores it so non-scenarioless pass records stay byte-identical) (evidence: verify/pass.go; verify/pass_test.go) (source: request)
- Omit the acceptance part from Pass.ChecksLine only when Pass.Scenarioless is true (decision: D3, round 1) (constraint: When Pass.Scenarioless is true, Pass.ChecksLine starts with the model status followed by check results) (constraint: When Pass.Scenarioless is false, Pass.ChecksLine keeps the acceptance part as before, including acceptance 0/0) (evidence: verify/pass.go; verify/pass_test.go) (source: request)

## Source comparison
- Addressed: `verify.Input.Scenarioless` field; whole-pass scenarioless behavior skipping Intent acceptance and `AcceptanceSuite` coverage without panicking, recording passed zero-scenario `Pass.Acceptance`, carrying `scenarioless` in `Pass` JSON, and omitting the acceptance part from `Pass.ChecksLine()`.
- Addressed: unchanged non-scenarioless pass behavior, JSON record omitting `scenarioless`, and `Pass.ChecksLine()` keeping `"acceptance 0/0"`.
- Addressed: setup, fixers, maintained models, maintained features, configured checks and maintained specifications running as before.
- Addressed: Build adds the three Go tests verified by `test "$(go test ./verify -run '^TestScenariolessPassRunsNoAcceptanceAndStillRunsChecks$|^TestScenariolessPassWithAcceptanceSuiteDoesNotPanic$|^TestOnlyAScenariolessInputSkipsAcceptance$' -v | grep -c '^--- PASS')" -eq 3`.
- Source commit `2c1336c932e667b8f660aadb699092d49127c39b` on branch `lab/tiny-kogen-20261225` is not in this checkout; all requested outcomes are specified directly from the request's Need and Acceptance sections.

## Tests
- Scenarioless whole pass skips acceptance command, records passed zero-scenario acceptance, carries scenarioless in JSON, omits acceptance from ChecksLine, and still runs setup, fixers, maintained models, maintained features, configured checks and maintained specs: add TestScenariolessPassRunsNoAcceptanceAndStillRunsChecks in verify/ and pass the scenarioless whole pass scenario (integration)
- Scenarioless whole pass with AcceptanceSuite configured skips coverage without panicking or failing on uncovered features: add TestScenariolessPassWithAcceptanceSuiteDoesNotPanic in verify/ and pass the acceptance suite scenario (integration)
- Only a scenarioless input skips acceptance while non-scenarioless passes keep acceptance execution, pass JSON without scenarioless, and ChecksLine including acceptance 0/0: add TestOnlyAScenariolessInputSkipsAcceptance in verify/ and pass the non-scenarioless scenario (integration)
- Existing pass record schema, golden pass feedback and completeness verdicts, and acceptance suite coverage for non-scenarioless passes remain unchanged: existing tests in verify/pass_test.go and verify/coverage_test.go (existing)

## Proof size
Three scenarios cover scenarioless whole-pass execution, AcceptanceSuite skipping without panic, and unchanged non-scenarioless behavior. A small Go driver (`features/steps/skip-acceptance-without-a-feature__driver/main.go`, compiled once per run on first use) is required because `verify` is a Go library package with no CLI entry point or existing step fixture that can construct `verify.Input` and call `verify.Run`, `verify.Verify` and `verify.Pass.ChecksLine`.

## Feasibility
- none
