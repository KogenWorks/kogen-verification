# Host quint model cache 2

Slug: host-quint-model-cache-2
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### host-quint-model-cache-2

### Problem

A passed Quint model check in `verify/modelreuse.go` is remembered only inside one Build's run folder (`passed-models.json`). When the next Build verifies the same unchanged model on the same host, Quint runs again from scratch across every model and invariant.

### Need

Remember passed Quint model checks on the host under `$HOME/.cache/kogen/model-cache` (cleaned by the existing host cache pruners) while keeping per-Build `passed-models.json` reuse unchanged for passes within the same Build:

- Key each host entry by a versioned SHA-256 over every input that decides the Quint result: model path, transitive imported `.qnt` source bytes, normalized invariants, seed, samples, steps, Node binary path/bytes/version, Quint entry script path, Quint package and runtime dependency file hashes, sorted deciding environment variables (`NODE_*`, `QUINT_*`, `FORCE_COLOR`, `NO_COLOR`, `COLORTERM`, `TERM`, `CI`, `CLICOLOR`, `CLICOLOR_FORCE`, `LD_PRELOAD`, `LD_LIBRARY_PATH`, `DYLD_INSERT_LIBRARIES`, `DYLD_LIBRARY_PATH`, `DYLD_FRAMEWORK_PATH`), OS, and architecture.
- Write cache entries and `passed-models.json` atomically through unique temporary files beside the target followed by rename so concurrent Builds on the same host never corrupt or collide with each other.
- Treat missing, unreadable, malformed, or key/model-mismatched host cache files as misses, update file mtime on hit, and prune the cache to bounded entries (`2048`), bounded total bytes (`4 MiB`), and stale temporary files older than one hour.
- Never cache failed, timed-out, or interrupted model checks, and run Quint directly whenever deciding inputs cannot be established.
- Emit `model_reused` with `scope: "host"` on host cache hits while preserving `from_pass` for same-Build hits.
- Add unit, race/concurrency, corruption, eviction, environment-invalidation, and real-Quint tests in `verify/modelreuse_test.go`, isolate `HOME` in `verify/real_test.go` so repeated `go test ./...` runs do not hit or pollute the caller's host cache, and add the living-spec promise in `spec/prose/passes-and-scheduling.md`.
- A pass with no run folder neither reads nor writes any model cache, starts Quint as before, and starts no `node --version`.
- Intentionally superseded: in the earlier scenario "A Build checks each model once and a new Build starts afresh", a second Build on the same host now reuses the host cache at pass 71 and starts no Quint. Every other earlier scenario behaves as before.

```kogen-commit
lab/host-quint-model-cache-2 7aef958664422bf81be78a6ed672284871f6394c
```

### Acceptance

1. Two separate Builds with distinct `RunDir` sharing the same `HOME` run Quint on the first Build and reuse the host cache with zero Quint starts and `model_reused` (`scope: "host"`) on the second Build.
2. Changing the model file, any transitive imported `.qnt` file, invariants, seed, samples, steps, Node binary, Quint entry path or package files, or deciding `NODE_*`/`QUINT_*`/color/loader environment variables misses the host cache and runs Quint again; planted invariant violations fail as before.
3. Failed, timed-out, or interrupted model checks are never written to the host cache.
4. Concurrent Builds writing the same and distinct host cache entries (including concurrent pruning under the entry cap) pass under `go test -race`, malformed cache files are ignored and repaired on the next pass, and cache pruning enforces entry/byte bounds and cleans stale temporary files.
5. `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...` (including repeated runs), and `sh spec/check.sh` pass.
