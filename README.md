# kogen-verification

Kogen's deterministic verification: running checks, scenarios and models, and recording the evidence.

It is a component of [Kogen](https://github.com/KogenWorks/kogen), which pins an exact version of it and assembles the `kogen` program.

## Packages

- `prereq`: the lookup and guarded install of the Cucumber that tests use (`prereq.Cucumber`), and the pinned-file writer (`prereq.WriteMissing`).
- `cmd/setup-tools`: the setup command that installs Cucumber and Quint for the tests.
- `verify`: verification passes, readiness and feasibility checks, probes, the Cucumber and Quint tools, reports and evidence.

## Running independent checks together

In `.kogen/project.yaml`, give adjacent checks the same `parallel_group` only
when they can share a checkout without changing each other's inputs, files or
services. Keep prerequisites outside the group.

```yaml
version: 1
commands:
  checks:
    - name: format
      run: 'mix format --check-formatted'
      parallel_group: quality
    - name: go-test
      run: '(cd cli && go test ./...)'
      parallel_group: quality
```

Verification waits for setup and acceptance, then starts grouped checks
together. It records results in declaration order. The first failure in that
order stops the pass. Later checks in the group may already have finished or
be cancelled. Their diagnostics remain available separately.

Stage gates, timed approval attempts, passes reordered for earlier failures
and passes with dependencies between checks run sequentially. Ungrouped
checks keep their existing behavior, including automatic overlap for eligible
adjacent Go build and vet commands.

## Testing

### Prerequisites

Some tests run the real Cucumber and Quint. A test that needs Cucumber calls `prereq.Cucumber(t)` (package `github.com/KogenAI/kogen-verification/prereq`); when it cannot find an installed Cucumber it installs the pinned one itself, once, under the nearest module root — so a fresh clone, including a consumer in its own module, needs no manual step for Cucumber. Quint is not installed automatically: run the setup command once, in the module root, to install it, or to prepare both tools in advance:

```
Go 1.27.2
Node.js with npm
setup command:
go run github.com/KogenAI/kogen-verification/cmd/setup-tools
```

When the automatic Cucumber install cannot run (for example npm is not on PATH, or npm fails), the test fails with one message that names the npm command, what went wrong, and that setup command.

Then run the checks:

```sh
go build ./... && go vet ./... && go test -race -count=1 ./...
```

Run `make check` before finishing a change.

For inquiries, contact contact@kogen.dev.

### Goldens

`verify/testdata/golden` holds five JSON files (`accounts.json`, `feasibility.json`, `passes.json`, `readiness.json`, `text.json`). Each records fixed inputs and the outputs the verification code must produce for them; the tests whose names contain `Elixir` compare the code's actual output with them and fail on any drift. Each of those test files has a comment naming its golden and saying what is input and what is output.

To regenerate the recorded outputs, run the Go test flag `-update`:

```sh
go test ./... -update
```

Use it after a deliberate change to a recorded output, or to settle a merge or cherry-pick conflict in a golden by regenerating it on the combined tree. Then run the full checks without the flag and review `git diff verify/testdata/golden`: it shows exactly the values that changed. A golden whose outputs already match is not touched.

The flag rewrites only recorded outputs that differ, and only those values: every other byte of the file stays as recorded. It never rewrites recorded inputs or historical records (for example `record_text` in `readiness.json`), and it must not be used to silence an unexplained failure. The flag exists only in the tests of package `verify`; no program has it.

### Acceptance steps

Kogen's approval runs an Intent's acceptance with only that Intent's feature file, but Cucumber still loads every step file in `features/steps`, and the run has the fixed 120-second step limit. Step code therefore does no work when it is loaded or in hooks that run for every feature. A step that needs a Go program or test binary builds it once per run, on first use, and later scenarios reuse it instead of running `go build`, `go run` or `go test` again. Child processes are started asynchronously (not with `spawnSync` or `execFileSync`), so that Cucumber's report keeps the times of finished steps when a run is stopped.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
