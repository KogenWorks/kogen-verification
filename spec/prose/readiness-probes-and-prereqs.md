# Readiness, probes, and prerequisites

## Readiness dry runs and cache invalidation
- `Readiness.Check` runs setup and acceptance in a clean scratch copy of the candidate tree, accepts accounted assertion failures (dry-run red) as valid readiness, and publishes `.kogen/local/readiness/<slug>.json`.
- `Readiness.Check` refuses undefined steps, unexplained setup failures, and candidate file mutations during readiness without publishing readiness evidence.
- `Readiness.Cached` returns the published `*Ready` while baseline files, baseline contents, `HEAD`, and candidate tree match, and returns nil when any of those four inputs changes.

## Feasibility declarations and probe execution
- `verify.Declarations` enforces unique IDs, repository-relative paths, capability declarations with one `support` check and no observers, and observer declarations naming Intent acceptance files with `good` (exit 0) and `bad` (non-zero exit) checks.
- `verify.Execute` requires regular-file inputs and observers, runs each declared check in a scratch probe copy, appends the actual results to `.kogen/local/readiness/<slug>-feasibility.ndjson`, and refuses exit/output mismatches or checks that mutate bound input files; `verify.Valid` rejects proof after a bound file changes.

## Probe scratch and environment isolation
- `Probe.Run` runs commands in a disposable scratch copy with a private `HOME` and `TMPDIR`, filters caller secrets out of the probe environment, and leaves the source checkout unchanged.
- `Probe.Run` refuses overlay `ProbeFile` paths that escape the scratch copy or traverse a symlink with `*ProbeFileError` before running the command.

## Tool checks and setup reuse
- `verify.RequireTools` inspects configured commands without executing them, skipping leading `NAME=value` assignments and grouping punctuation, and refuses missing programs with `environment/tool_missing` (exit 3) naming the configured command key.
- `Readiness.Setup` runs `commands.setup` in order, refuses failures with `environment/setup_failed` (exit 3), skips re-running when `reuse` is true and non-`.kogen` checkout state has not changed, and reruns after a non-`.kogen` edit or when `reuse` is false.

## Step definition analysis and exit-code wrapper guards
- `verify.OwnStepFiles` keeps only `.js` files under the steps directory, and `verify.StepItems` flags undefined steps, ambiguous steps, and exit-code-altering wrappers (`go run`, `npm run`, `npx` without `--` passthrough) as defects (`OK: false`) while keeping unused definitions as non-failing warnings (`OK: true`, `Warning: true`).

## Approval attempt retention and pruning
- `Attempt.Refuse` writes a private `0700`/`0600` `attempt.json` under `.kogen/local/readiness/attempts`, records unreached planned steps in `NotRun`, and redacts secrets from refusal lines.
- Pruning past the 20-folder retention limit removes oldest passed attempts first, then oldest refused attempts, and never removes the newest refusal.

## Prerequisite file writing and Cucumber lookup
- `prereq.WriteMissing` writes missing pinned `package.json` and `package-lock.json` files without overwriting existing regular files, and refuses existing non-regular targets such as directories or symlinks.
- `prereq.Cucumber` returns the `KOGEN_CUCUMBER` directory directly when it contains `@cucumber/cucumber/bin/cucumber.js`.
