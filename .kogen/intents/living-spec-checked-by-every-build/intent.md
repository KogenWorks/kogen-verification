# Add living spec check to every build

Slug: living-spec-checked-by-every-build
Model: not applicable — adding static specification files, a Go test runner, and a project check introduces no new runtime state machine
Acceptance:
- .kogen/intents/living-spec-checked-by-every-build/acceptance.feature
- features/steps/living-spec-checked-by-every-build__steps.js

Fetch branch `lab/living-spec` of this repository and apply its single commit's files under `spec/` to the working tree uncommitted (`.kogen/project.yaml` changes only through `.kogen/intents/living-spec-checked-by-every-build/protected-changes.json`). Whether or not `lab/living-spec` is reachable, add a zero-dependency living behavioral specification under `spec/` with no new Go module dependencies, no changes outside `spec/`, `.kogen/project.yaml`, and this Intent's own files, and no inline comments, docstrings, or TODOs in code:

- `spec/README.md` mapping `kogen-verification`, the living spec layout, and `sh spec/check.sh`, and explaining why `spec/check.sh` runs no separate Quint model: the Gherkin scenarios check the invariants directly against the real `verify` and `prereq` packages without Quint startup or missing-`quint` failures.
- Three prose topic files under `spec/prose/`: `spec/prose/passes-and-scheduling.md`, `spec/prose/accounting-and-diagnostics.md`, and `spec/prose/readiness-probes-and-prereqs.md`.
- 21 executable Gherkin scenarios, 7 in each `.feature` file under `spec/features/`:
  - `spec/features/passes-and-scheduling.feature`: clean scratch passes with fail-fast `not_run` and mutation detection, scenarioless whole passes, stage gates with `ChecksLine` and `Pass.Complete` guards, previously-red transitive dependency scheduling, `ParallelGroup` cohorts and failure cancellation, `MaintainedSpecs` update tracking, and fixer checkout execution with baseline guards.
  - `spec/features/accounting-and-diagnostics.feature`: Cucumber Messages accounting with real Scenario Outline AST expansion, run-hook failures, and binding preservation, `KOGEN_CAPTURE_DIR` PNG custody and filtering, `NewRedactor` secret-named masking to `"[REDACTED]"` with 8-byte short-value and non-secret exemptions, `EnvFailure` classification including ordinary-failure and indented-timeout rejection, named-test `Unwritten` and `RunnerObserver` diagnostics with ran-test, failing-runner, and negative-test exemptions, bounded grouped feedback enforcing the 16,384-byte bound, and `AcceptanceSuite` coverage.
  - `spec/features/readiness-probes-and-prereqs.feature`: readiness dry-run red acceptance, refusal of invalid runs, and independent cache invalidation across candidate, `HEAD`, baseline list, and baseline `sha256`, feasibility declarations and probe execution, probe scratch and env isolation plus overlay escape refusal, `RequireTools` across setup/fix/checks/acceptance and warm setup reuse, `OwnStepFiles` and `StepItems` valid/defect/warning handling with `ExitWrapper`, approval attempt private redacted retention including direct `Attempt.Refuse` redaction and passed-first 20-folder pruning, and `prereq` pinned-file writing plus `KOGEN_CUCUMBER` lookup and missing-file fallback.
- Native Go runner `spec/spec_test.go` and executable `spec/check.sh` (mode 0755) running `GOFLAGS=-trimpath go test ./spec`. `spec/spec_test.go` imports `verify` and `prereq` so Go's test cache invalidates whenever production or `.feature` files change, parses every `.feature` file in `spec/features/` strictly (failing on unexpected lines before `Feature:` or `Scenario:`, invalid step lines, missing `Then`, unbound steps, unused bindings, or broken assertions), and runs every scenario offline with synthetic temporary repositories and Cucumber Messages reports.
- Wire the `spec` check into `.kogen/project.yaml` via `.kogen/intents/living-spec-checked-by-every-build/protected-changes.json` (a nonempty JSON array of `path`, `before`, `after` padded base64 full file bytes), keeping every existing line byte for byte and inserting `- name: spec` and `run: 'sh spec/check.sh'` directly after `run: 'GOFLAGS=-trimpath go test ./...'` of the `go-test` check.
- Do not change production source under `verify`, `prereq`, or `cmd`, `go.mod`, `go.sum`, `Makefile`, or existing files under `features/steps`. Existing verification pass execution, scheduling, accounting, redaction, readiness, probes, step analysis, prerequisite helpers, and existing unit and contract tests remain unchanged.

## Decisions
- Register the spec check in .kogen/project.yaml via protected-changes.json directly after the go-test check (decision: D1, round 1) (constraint: Keep every existing line of .kogen/project.yaml byte for byte and insert only - name: spec and run: 'sh spec/check.sh' after run: 'GOFLAGS=-trimpath go test ./...') (evidence: .kogen/project.yaml) (source: request)
- Keep the living specification zero-dependency inside spec/ without modifying go.mod, go.sum, Makefile, verify, prereq, cmd, or existing features/steps files (decision: D2, round 1) (constraint: spec/spec_test.go imports only standard library packages plus verify and prereq) (constraint: spec/check.sh is mode 0755 and runs GOFLAGS=-trimpath go test ./spec) (evidence: go.mod; Makefile) (source: request)
- Defer controls.json because the 9 files under spec/ from lab/living-spec total 129,039 bytes and .kogen/project.yaml is updated via protected-changes.json (decision: D3, round 1) (constraint: Omit correct in controls.json and list every acceptance.feature scenario under unproven with needs .kogen/project.yaml) (evidence: .kogen/project.yaml) (source: request)

## Source comparison
- Executable living spec script with 21 scenarios (`test -x spec/check.sh && test "$(cat spec/features/*.feature | grep -c '^  Scenario:')" -eq 21 && sh spec/check.sh`): addressed in `acceptance.feature` and `features/steps/living-spec-checked-by-every-build__steps.js`.
- `spec/README.md` explaining why no separate Quint model runs (`grep -q 'Quint' spec/README.md`): addressed in `acceptance.feature` and `intent.md`.
- Three prose topic files under `spec/prose/` (`test -f spec/prose/passes-and-scheduling.md && test -f spec/prose/accounting-and-diagnostics.md && test -f spec/prose/readiness-probes-and-prereqs.md`): addressed in `acceptance.feature` and `intent.md`.
- Formatted and vetted `spec/spec_test.go` (`test -f spec/spec_test.go && test -z "$(gofmt -l spec/spec_test.go)" && go vet ./spec`): addressed in `acceptance.feature` and `intent.md` (`go vet`).
- `.kogen/project.yaml` `spec` check wiring (`grep -A1 'name: spec' .kogen/project.yaml | grep -q "run: 'sh spec/check.sh'"`): addressed in `.kogen/intents/living-spec-checked-by-every-build/protected-changes.json` and `acceptance.feature`.
- Deferred controls for 9 files (129,039 bytes) from `lab/living-spec` and unchanged production/existing files (`verify`, `prereq`, `cmd`, `go.mod`, `go.sum`, `Makefile`, `features/steps`): addressed in `controls.json` and `intent.md`.

## Tests
- Executable `spec/check.sh` runs all 21 scenarios across `spec/features/` against `verify` and `prereq`: `spec/spec_test.go` via `sh spec/check.sh` and acceptance scenario (integration)
- Strict Gherkin parsing and binding validation in `spec/spec_test.go`: `spec/spec_test.go` (unit)
- Presence of `spec/README.md`, `spec/prose/` topic documents, `gofmt` and `go vet` cleanliness of `spec/spec_test.go`, and `.kogen/project.yaml` `spec` check registration: acceptance scenarios in `.kogen/intents/living-spec-checked-by-every-build/acceptance.feature` (scenario)
- Unchanged verification behavior across `verify`, `prereq`, and `cmd`: existing `go test ./...` and configured checks in `.kogen/project.yaml` (existing)

## Feasibility
- none
