# Scope committed intent path refusal in Verify

Slug: kogen-verification-scope-committed-intents
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Scope committed intent path refusal in Verify

Slug: kogen-verification-scope-committed-intents

### Problem
Commit `e14dade076fd` ("Refuse committed intent paths in Verify") adds `committedIntentChanges` in `verify/run.go`, which unconditionally fails Verify whenever any path under `.kogen/intents/` is added or modified in `start..before` or staged in the index.

When `kogen` `main` (`a526f391c112`) is checked with `kogen-verification` `e14dade076fd`, `kogen` fails across three packages:

- `kogen`: `TestProtectedFileEditsE2E` (3 subtests), `TestKnowledgeStudioRules` (3 subtests)
- `kogen/buildprogram`: `TestSatisfiedRebuildPreservesStagedIntent`, `TestKReviewVerdictStrandPinnedResume`, `TestKReviewRetryReviewOnlyResume`, `TestKReviewRetryChangedCheckout`
- `kogen/cli` (or recovery/build tests): `TestRecoverRefusalsAreSysErrorsWithTheirExit` (5 subtests), `TestBuildCarriesTheDiagnosticIntoTheBuildersConversation`, `TestBuildLandsOneCommitAndReturnsExitZero`, `TestRecoverArchivesTheBlockedBuildAndClearsTheImplementation`, `TestResumeContinuesAStoppedBuildAndLandsWithExitZero`

### Need
Fix `kogen-verification` so Verify does not reject legitimate staged or committed `.kogen/intents/` files when `kogen` runs its E2E and buildprogram tests. Keep the `verify-refuse-committed-intents` scenarios working where refusal is required, and stop blocking callers that intentionally stage or commit `.kogen/intents/` files in a Build.

### Acceptance
1. `verify-refuse-committed-intents` scenarios continue to pass in `kogen-verification`.
2. `kogen` `main` passes `go build ./...`, `go vet ./...`, and `sh test/suite.sh` against the updated `kogen-verification`.
