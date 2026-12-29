# Verify allowed protected file edits

Slug: verify-allowed-protected-file-edits
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### verify-allowed-protected-file-edits
Depends-on: kogen-coordinator/332a8550-0728-492a-af56-79e79c9cbe80

### Problem

`kogen-verification` does not accept Intent-declared protected-file edit allowances or enforce `project.CheckProtectedEdits` during verification. Because `kogen-build` calls `verify.Verify` (which shares `verify(...)` in `verify/run.go` with `verify.Run`), leaving `verify(...)` unaware of allowed protected edits lets a Build allowed to edit a project file, dependency manifest, lockfile, or check script remove, skip, or weaken checks, corrupt lockfile integrity, or run checks under an unvalidated candidate configuration.

### Need

Update `kogen-verification` to pin the updated `kogen-coordinator` and enforce protected-edit integrity inside the shared `verify(...)` path called by both `verify.Verify` and `verify.Run` (with no legacy `protected-changes.json` path):

- Update `go.mod` and `go.sum` to pin the `kogen-coordinator` commit providing `project.ProtectedEdit` and `project.CheckProtectedEdits` (`go.mod` and `go.sum` are not protected in this repository).
- Add `verify/protected.go` implementing `startFileReader(repo *git.Repo, start string) project.StartFileReader` reading start-commit blob bytes and mode via `git ls-tree` and `git cat-file blob` (returning `exists=false` for absent paths, without mutating the working tree).
- In `verify/run.go`:
  - Add `AllowedProtected []project.ProtectedEdit` to `verify.Input`.
  - Inside the shared `verify(...)` function (never only `verify.Run`), using the already-resolved `repo := in.repo(s)` and the materialized candidate directory `scratch` (snapshot `before`):
    - When `len(in.AllowedProtected) > 0`, materialize `scratch` and run protected-edit validation before building the `items` schedule (or rebuild `items` afterward):
      - Run `project.CheckProtectedEdits(in.Config, startFileReader(repo, in.Start), scratch, in.AllowedProtected)`.
      - Also, when `in.Intact == nil` and `in.Start != ""` and `in.Intent != nil`, verify that no path changed between `in.Start` and `before` outside `in.AllowedProtected` is a protected path that already existed at `in.Start` (via `git ls-tree`) or newly matches `in.Config.Protect`, `project.ConfigPath`, or `project.ModelsPath` (excluding newly added uncommitted own-Intent files absent from `in.Start`, and without altering passes with empty `AllowedProtected`).
      - When any problem is returned, append a failing `CommandResult` named `protected-edit-integrity` (status `1`, problems joined by newlines) to `p.Checks`, set `red = true` before the item loop (do not return early before the `verify(...)` epilogue so `p.NotRun`, `p.Failing`, `p.Moved`, `in.intact()`, and pass logging complete normally).
      - When `project.ConfigPath` is in `in.AllowedProtected` and `CheckProtectedEdits` passes, parse candidate `project.ConfigPath` from `scratch` via `project.ParseConfig` (preserving `in.Config.Models`) and build `items` from that validated candidate configuration so setup, acceptance, model, and configured checks run under it.
- Add `verify/protected_edits_test.go` containing `TestVerifyAllowedProtectedEditsIntegrity` exercising `verify.Verify` (and `verify.Run`) across five cases:
  1. Valid `package.json` dependency addition plus regenerated `package-lock.json` with `integrity` hashes passes green.
  2. Weakened `package.json` script (`"check": "true"`) fails red with `protected-edit-integrity` and records skipped downstream items in `NotRun`.
  3. Weakened check command (`|| true` or dropped check) in `project.ConfigPath` fails red with `protected-edit-integrity`.
  4. Invalid `go.sum` and unauthorized `replace` directive in `go.mod` fail red with `protected-edit-integrity`.
  5. Weakened executable check script (`exit 0`) fails red with `protected-edit-integrity`.

Unchanged: this repository's own configuration stays untouched; passes with empty `AllowedProtected`, existing setup/fixer/acceptance/model/check execution, caching, and `VER-9` `Moved` checks behave identically; `go build ./...`, `go vet ./...`, and `sh spec/check.sh` stay green.

### Acceptance

Each check fails on main and passes after, run from the repository root.

1. `verify.Input` carries `AllowedProtected`, `verify/protected.go` provides `startFileReader`, and `verify/run.go` runs `project.CheckProtectedEdits` inside shared `verify(...)` emitting `protected-edit-integrity`: `test -f verify/protected.go && grep -q 'AllowedProtected' verify/run.go && grep -q 'CheckProtectedEdits' verify/run.go && grep -q 'protected-edit-integrity' verify/run.go`
2. `TestVerifyAllowedProtectedEditsIntegrity` exists in `verify/protected_edits_test.go` and passes via `verify.Verify`: `grep -qE '^func TestVerifyAllowedProtectedEditsIntegrity\(' verify/protected_edits_test.go && go test -v -count=1 ./verify -run '^TestVerifyAllowedProtectedEditsIntegrity$'`


Landed prerequisites:
kogen-coordinator/332a8550-0728-492a-af56-79e79c9cbe80 484851cd2d186af5a6413e496271868371954707
