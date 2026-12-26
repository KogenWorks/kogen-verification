# kogen-verification specification

`kogen-verification` owns Kogen's deterministic verification: materialized verification passes (`verify.Verify`, `verify.Fix`), Cucumber Messages accounting and screen capture custody (`verify.Account`, `verify.RunAcceptance`), diagnostic redaction and failure classification (`verify.NewRedactor`, `verify.EnvFailure`, `verify.Pass.Feedback`), readiness dry runs, declared feasibility probes, tool and setup checks, step analysis, approval attempts (`verify.Readiness`, `verify.Probe`, `verify.Attempt`), and test prerequisite installation (`prereq`).

## Structure

- [Passes and scheduling](prose/passes-and-scheduling.md) — materialized clean passes, fail-fast `not_run`, mutation detection, scenarioless passes, stage gates, `Pass.Complete`, previously-red and dependency scheduling, `ParallelGroup` cohorts, maintained spec tracking, and fixer baseline guards.
- [Accounting and diagnostics](prose/accounting-and-diagnostics.md) — Cucumber Messages accounting, binding defects, screen capture custody, secret redaction, environment failure classification, named-test and runner-observer diagnostics, bounded repair feedback, and acceptance suite coverage.
- [Readiness, probes, and prerequisites](prose/readiness-probes-and-prereqs.md) — readiness dry runs and cache invalidation, feasibility declarations and probe execution, probe scratch and environment isolation, tool and setup checks, step analysis and exit-code wrapper guards, approval attempt retention and pruning, and `prereq` file writing and `KOGEN_CUCUMBER` lookup.
- Executable Gherkin features live under `spec/features/` and run through `spec/spec_test.go`.

## Checking it

Run `sh spec/check.sh` from the repository root (runs `GOFLAGS=-trimpath go test ./spec`).

`spec/check.sh` runs no separate Quint model. All pass-ordering, scheduling, concurrency, readiness-cache, and pruning invariants are checked directly against the real `verify` and `prereq` packages by the 21 executable Gherkin scenarios (and `.kogen/models/k-verify-previously-red-first/model.qnt` is already exercised by `verify`'s own tests), avoiding Quint startup overhead and missing-`quint` failures on hosts where `quint` is not on `PATH`.

## Outside this offline spec

Network `npm ci` execution in `cmd/setup-tools` and `prereq.Cucumber`, live Quint and Cucumber subprocess runs, real 120-second step / 5-minute probe / 30-minute acceptance wall-clock waits, and OS-specific live subreaper process sweeps are outside this offline spec.
