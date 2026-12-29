# Shared host check ledger

Slug: shared-host-check-ledger
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### shared-host-check-ledger

### Problem

Shape and Build run the same configured project checks on the same Git tree, and Build's host check ledger currently lives only inside `kogen-build` under the home dot-kogen check-ledger directory with no size bound and outside the `$HOME/.cache` directories pruned on hosts. In addition, `verify/identity.go` treats `KOGEN_SHAPE_REQUEST_INTENT` (set only on `kogen intent shape`) as a deciding check environment variable, preventing Shape and Build from sharing keys, and `verify/concurrent.go` does not export `IndependentGo` or recognize `test -z "$(gofmt -l .)"` as an independent read-only Go check.

### Need

Provide one shared, bounded host check ledger and exported check-concurrency helper in `kogen-verification/verify` so both Shape and Build share exact check passes without duplicating ledger code:

- In `verify/env.go`, export `func (t Tools) Env() map[string]string` returning the same map as `t.env()`.
- In `verify/identity.go`, add `KOGEN_SHAPE_REQUEST_INTENT` (along with the existing step/report temp variables `KOGEN_STEP_RUN`, `KOGEN_ACCEPTANCE_RUN`, `KOGEN_CHECK_REPORT`, `KOGEN_ACCEPTANCE_REPORT`, `KOGEN_CAPTURE_DIR`) to `perAttemptVariable` so Shape and Build compute identical check environments and `ReuseSnapshot.Key` values when only session/step variables differ.
- In `verify/concurrent.go`, export `IndependentGo(command string, s *sys.Session) bool` (safely handling `s == nil`) and include `test -z "$(gofmt -l .)"` alongside `go build ./...` and `go vet ./...` (with their existing `GOFLAGS` rules). Do not implicitly group `go test` or arbitrary commands.
- Add `verify/checkledger.go` with `CheckLedgerRecord`, `CheckKey`, `CommandEnv`, `ToolchainIdentity`, `CheckEnvironment`, `HostCheckLedgerPath`, `HostCheckLedgerFind`, and `HostCheckLedgerWrite`:
  - Store records at `$HOME/.cache/kogen/check-ledger/<sha256(canonicalCheckoutRoot)[:8]>/<key>.json` (resolving `filepath.Abs` before `filepath.EvalSymlinks` so relative and symlinked roots hash identically; cleaned by existing host cache pruners).
  - Key each record by check name, command, Git tree, toolchain and absolute command-file environment (`CheckEnvironment`), and require exact match of all fields plus `ReuseSnapshot.Key` (`Snapshot`) on lookup.
  - Write atomically via unique temp file and rename (`writeAtomicFile`), touch mtime on hit, treat corrupt or mismatched files as misses, and prune each checkout bucket to at most `2048` entries, `16 MiB`, and stale `.tmp-*` files older than one hour.
- Update `contract/contract_test.go` (`TestConsumerSurface`), `verify/concurrent_test.go` (including a `Verify` cohort test proving `gofmt` overlaps `go build` and catches a planted formatting fault), add `verify/checkledger_test.go` (covering env/PATH/command-file/tree/snapshot invalidation, relative/symlink root parity, corruption recovery, concurrent writes under `-race`, and entry/byte/stale-temp pruning), and update the living spec prose in `spec/prose/passes-and-scheduling.md`.

```kogen-commit
lab/shared-host-check-ledger a852c656e8dc314511316963e82dabcee591959a
```

### Acceptance

1. `CheckEnvironment` and `NewReuseSnapshot(...).Key(...)` produce identical keys with and without `KOGEN_SHAPE_REQUEST_INTENT=1`, and change whenever any real env variable, `PATH` entry, absolute command file, lockfile, tool version, command, or tree changes.
2. `HostCheckLedgerWrite` stores records under `$HOME/.cache/kogen/check-ledger/...`; `HostCheckLedgerFind` returns the record across canonicalized symlink paths, ignores corrupt or mismatched files, and passes concurrent write/prune tests under `go test -race`.
3. `IndependentGo` returns true for ``test -z "$(gofmt -l .)"``, `go build ./...`, and `go vet ./...` (under allowed `GOFLAGS`) and false for `go test ./...`.
4. `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...`, and `sh spec/check.sh` pass.
