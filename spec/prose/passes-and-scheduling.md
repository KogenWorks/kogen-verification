# Passes and scheduling

## Clean passes, fail-fast, and mutation detection
- `verify.Verify` materializes the candidate tree into a disposable scratch copy, leaves the caller's checkout untouched, and runs setup commands, acceptance, and configured checks in declaration order.
- A failing check stops the pass and records every unreached check in `Pass.NotRun`.
- If a check mutates a candidate file in the scratch copy, `Pass.Moved` lists that file and `Pass.Green` is false even when every command exits 0.

## Refused committed intent paths
- On every `verify.Verify` pass, `Verify` checks both the candidate diff (`Input.Start..before`) and `git diff --cached` with `--no-renames --name-only --diff-filter=AM -z` for added or modified paths under `.kogen/intents/`.
- Paths in the folder of the Intent being built (`Input.Intent`, `.kogen/intents/<slug>/`) are allowed, staged or committed. Staged paths under an `Input.Excluded` entry are allowed too. Every other added or modified path offends.
- Any offending path fails the pass with a `CommandResult` named `committed-intents` (status `1`) listing one line per offending path, sets the pass red, and records every scheduled item in `Pass.NotRun`.
- Deleted and untouched historical `.kogen/intents/` files are allowed, and nothing is appended to `Pass.Checks` when no offending path is found.
- Excluded uncommitted Intent folders (`Input.Excluded`) stay out of the candidate tree and are absent from the candidate diff.

## Allowed protected edits
- When `Input.AllowedProtected` is not empty, `Verify` checks those edits with `project.CheckProtectedEdits` against the `Input.Start` files before any command runs. With no `Input.Intact`, it also refuses a changed protected path that is not allowed.
- A problem makes the pass red with a failing `protected-edit-integrity` check and records every scheduled item in `Pass.NotRun`.
- A valid allowed edit of `.kogen/project.yaml` makes the pass run the candidate's commands.

## Scenarioless whole passes
- When `Input.Scenarioless` is true on a whole pass (`Stage == nil`), `Verify` skips the Intent acceptance command and `AcceptanceSuite` coverage, sets `Pass.Scenarioless` to true, records an empty passed acceptance result (`Status: 0`, `Passed: 0`, `Failed: 0`), omits `acceptance` from `Pass.ChecksLine()`, and still runs configured checks.

## Stage gates and pass completeness
- When `Input.Stage` is set, `Verify` runs setup and only the stage checks named `stage-<id>-<n>`, skipping acceptance and project checks.
- `Pass.Complete` accepts a clean green whole pass matching configured setup, expected scenarios, model state, and checks, and rejects stage passes, passes with `Moved` files, passes with `NotRun` items, or passes missing a configured check.

## Previously-red and dependency scheduling
- When `Input.PreviousRed` names a check, `Verify` pulls that check and its `Input.Dependencies` prerequisite closure ahead of unrelated checks while keeping setup first, and records `PulledForward` and `ExecutionOrder`.
- `Pass.Complete` accepts a green reordered pass when every configured check ran in `ExecutionOrder` and passed.

## Parallel check groups
- Adjacent checks sharing the same `ParallelGroup` run concurrently in one cohort and record results in declaration order; ungrouped read-only Go checks recognized by `verify.IndependentGo` (`gofmt -l`, `go build ./...`, `go vet ./...`) also overlap.
- When an earlier check in the group fails, `Verify` stops the pass, cancels later still-running checks in the cohort (recording them in `Cancelled`) or retains already-finished later checks in `Speculative`, and `Pass.Complete` rejects any pass carrying speculative or cancelled checks.

## Maintained specification tracking
- When `Input.MaintainedSpecs` declares specification and implementation paths and the candidate changes an implementation path without changing any declared specification path, `Verify` sets `SpecUpdate.SpecsNotUpdated` to true; when no implementation path changed, `SpecsNotUpdated` stays false.
- With `RequireUpdate` true, `SpecsNotUpdated` makes the pass red and appends the notice to `Failing` and `Pass.Feedback`; changing a declared specification path clears `SpecsNotUpdated` and lets the pass turn green.

## Fixer baseline guard
- `verify.Fix` runs `commands.fix` in order in the checkout and calls `Input.Intact` after each fixer, including the last.
- When `Intact` returns an error after an earlier fixer, `Fix` stops immediately with that error and does not run later fixers.

## Host Quint model cache
- `verify.Verify` remembers passed Quint model checks on the host under `$HOME/.cache/kogen/model-cache` keyed by every deciding input (model path, transitive imported `.qnt` sources, invariants, seed, samples, steps, Node and Quint entry paths, files, and version, deciding Node/Quint/color/loader environment variables, OS and arch), written atomically and pruned to bounded size, so a later Build on unchanged inputs skips Quint while any changed input or failing check runs Quint again.

## Shared host check ledger
- Passed checks are stored on the host under `$HOME/.cache/kogen/check-ledger` via `verify.HostCheckLedgerWrite` and looked up via `verify.HostCheckLedgerFind` keyed by check name, command, Git tree, toolchain and command-file environment (`verify.CheckEnvironment`), and verification snapshot (`verify.ReuseSnapshot.Key`), ignoring per-attempt variables including `KOGEN_SHAPE_REQUEST_INTENT` so Shape and Build share exact passes while any tree, command, tool, or environment change misses.
