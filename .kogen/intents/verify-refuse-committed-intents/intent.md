# Refuse committed intent paths in Verify

Slug: verify-refuse-committed-intents
Model: not applicable — stateless diff check over added or modified paths under .kogen/intents/ in Verify
Acceptance:
- .kogen/intents/verify-refuse-committed-intents/acceptance.feature
- features/steps/verify-refuse-committed-intents__steps.js
- features/steps/verify-refuse-committed-intents__driver/main.go

Refuse any verification pass in `kogen-verification` when `git diff --cached` or the candidate commit adds or modifies any path under `.kogen/intents/`, reporting each offending path and stopping the pass before running remaining items. As Kogen moves to living `spec/` as the single committed contract with transient `.kogen/runs/<slug>/`, Verify enforces this rule mechanically without deleting or failing on untouched historical `.kogen/intents/` files, and without changing Verify prompts or model-calling logic.

## Proof size
`kogen-verification` is a Go library with no CLI binary for `verify.Verify`, so the acceptance scenarios compile and invoke a small driver under `features/steps/verify-refuse-committed-intents__driver/main.go` that calls `verify.Verify` on temporary Git repositories.

## Decisions
- Refuse added or modified paths under `.kogen/intents/` from both the candidate diff (`start..before`) and `git diff --cached` using `--no-renames --name-only --diff-filter=AM -z`, leaving deleted and untouched historical `.kogen/intents/` files allowed (evidence: verify/run.go) (source: request)
- Record a refusal as a failing `CommandResult` named `committed-intents` with status `1` and one line per offending path naming that exact path, setting `red = true` so subsequent items are recorded in `Pass.NotRun`, and append nothing to `p.Checks` when no offending path is found (evidence: verify/run.go) (source: request)
- Follow Kogen principle #2 (simple, one way to do it) by adding no option, flag, or environment variable to bypass or configure the `.kogen/intents/` check (source: request)
- Follow Kogen principle #9 (nothing is committed with a failing check) by running the check unconditionally on every `verify.Verify` pass (evidence: verify/run.go) (source: request)
- Do not fail on untouched historical `.kogen/intents/` files and do not delete historical `.kogen/intents/` files in any repository (source: request)
- Do not change Verify prompts or model-calling logic (source: request)
- Leave excluded uncommitted Intent folders (`Input.Excluded`) out of the candidate tree as before; they are absent from `start..before` and not staged in `git diff --cached` (evidence: verify/verify_test.go) (source: request)
- Update the existing tests that write uncommitted changes under `.kogen/intents/fixture/` before calling `verify.Verify` so they commit their fixture state or test `unallowedProtectedChanges` directly (evidence: verify/real_test.go; verify/verify_test.go; verify/protected_edits_test.go) (source: request)
- Update `spec/prose/passes-and-scheduling.md` in the same change to document the `committed-intents` refusal rule (evidence: spec/prose/passes-and-scheduling.md) (source: request)

## Source comparison
- Addressed: Verify fails when `git diff --cached` or the candidate commit adds or modifies any path under `.kogen/intents/` (request Wanted 1; `verify/run.go`).
- Addressed: Failure message names the offending `.kogen/intents/` path(s) (request Wanted 2; `committed-intents` check output).
- Addressed: Verify continues to pass when no `.kogen/intents/` path is added or modified, including when untouched historical `.kogen/intents/` files exist (request Wanted 3; request Not wanted).
- Addressed: Unit/acceptance tests cover rejected commits touching `.kogen/intents/`, staged-only `.kogen/intents/` changes, and passing commits touching only non-intent files (request Wanted 4).
- Preserved: `spec/` as the living committed contract and transient `.kogen/runs/<slug>/` framing; no deletion of historical `.kogen/intents/` files; no Verify prompt or model-calling changes.

## Tests
- Verify fails and names offending paths when the candidate commit adds or modifies files under `.kogen/intents/`: `acceptance.feature` add/modify scenarios and focused Go tests in `verify/` (integration)
- Verify fails and names offending paths when `git diff --cached` stages an added or modified file under `.kogen/intents/` even if absent from the working tree: `acceptance.feature` staged-only scenario and focused Go test in `verify/` (integration)
- Verify passes when only non-intent files change alongside untouched historical `.kogen/intents/` files: `acceptance.feature` clean scenario and focused Go test in `verify/` (integration)
- Verify continues to ignore excluded uncommitted other-intent folders: existing `TestExcludedIntentFoldersAndWorkspaceArtifactsStayOutOfTheCandidate` in `verify/verify_test.go` (existing)
- Existing tests that mutate `.kogen/intents/fixture/` without committing before calling `verify.Verify`: update `verify/real_test.go`, `verify/verify_test.go`, and `verify/protected_edits_test.go` (regression)
- Configured checks pass including `spec`: `sh spec/check.sh` and `GOFLAGS=-trimpath go test ./...` (existing)

## Feasibility
- none
