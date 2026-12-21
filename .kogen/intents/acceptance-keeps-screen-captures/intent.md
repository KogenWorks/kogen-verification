# Keep acceptance screen captures in run custody

Slug: acceptance-keeps-screen-captures
Model: not applicable — one per-run capture directory and file classification attaches optional capture metadata to the acceptance record; no state machine, concurrency protocol or retry loop is added
Acceptance:
- .kogen/intents/acceptance-keeps-screen-captures/acceptance.feature
- features/steps/acceptance-keeps-screen-captures__steps.js
- features/steps/acceptance-keeps-screen-captures__driver/testdata/driver.go

The acceptance runner (`runFeature` in `verify/run.go`, used by `Verify` and `RunAcceptance`) sets `KOGEN_CAPTURE_DIR` to a fresh empty directory outside the checkout, next to `KOGEN_ACCEPTANCE_REPORT` (falling back to the system temporary directory if the report path itself is inside the checkout root). After the acceptance command finishes, Verification inspects the directory:

- Each regular PNG file left directly in `KOGEN_CAPTURE_DIR` is kept in the run's private custody directory next to `KOGEN_ACCEPTANCE_REPORT` and listed in the `Acceptance` record with its filename, custody path, `sha256`, byte size, and the identity of the candidate tree the run used (`Pass.Tree`).
- Each file that is not a regular PNG file (including non-PNG files such as `notes.txt`, invalid PNG bytes, or non-regular entries such as symlinks) or that sits in a subdirectory is listed as ignored with that reason and kept out of custody.
- The per-run `KOGEN_CAPTURE_DIR` is removed after collection so ignored files and subdirectories are not left behind, and runs that write no files create no custody directory.
- Each run gets a fresh empty `KOGEN_CAPTURE_DIR` and its own private custody directory, so a later run on another tree never reuses an earlier run's files and never overwrites an earlier run's record or kept captures.
- `KOGEN_CAPTURE_DIR` is excluded alongside `KOGEN_ACCEPTANCE_REPORT` in `environmentValues` (`verify/identity.go`) so per-run capture paths do not perturb check identity or reuse hashes.

Unchanged: how scenarios are run and accounted, `KOGEN_ACCEPTANCE_REPORT`, timeouts, `Pass.Complete`, and the serialized `Acceptance` / `Pass` record for runs that save no capture (the optional capture field is omitted with `omitempty` when neither kept nor ignored entries exist, so the record gains no new field).

## Decisions
- Set KOGEN_CAPTURE_DIR on every acceptance run to a fresh empty directory outside the checkout, next to KOGEN_ACCEPTANCE_REPORT, and exclude it from check identity environment hashing (decision: D1, round 1) (constraint: KOGEN_CAPTURE_DIR is a fresh empty directory created per run next to KOGEN_ACCEPTANCE_REPORT and outside the checkout root, falling back to the system temp directory if report is inside root) (constraint: Exclude KOGEN_CAPTURE_DIR from environmentValues in verify/identity.go alongside KOGEN_ACCEPTANCE_REPORT so per-run capture paths do not change check identity or reuse hashes) (evidence: verify/run.go; verify/env.go; verify/identity.go) (source: request)
- Collect regular PNG files directly in KOGEN_CAPTURE_DIR into per-run private custody and record kept and ignored entries on Acceptance with omitempty (decision: D2, round 1) (constraint: Each regular PNG file directly in KOGEN_CAPTURE_DIR is copied into per-run private custody and recorded on Acceptance with its name, custody path, sha256, byte size and candidate tree identity (Pass.Tree)) (constraint: Any non-PNG file, non-regular file or file sitting in a subdirectory is recorded as ignored with that reason and kept out of custody, and the staging KOGEN_CAPTURE_DIR is removed after collection) (constraint: When KOGEN_CAPTURE_DIR has neither kept nor ignored entries, the Acceptance JSON record omits the capture field completely (omitempty)) (evidence: verify/report.go; verify/pass.go; verify/run.go) (source: request)
- Preserve per-run isolation, scenario accounting, KOGEN_ACCEPTANCE_REPORT and timeouts unchanged (decision: D3, round 1) (constraint: A later run on a changed tree gets a fresh empty KOGEN_CAPTURE_DIR, never reuses an earlier run's files, and leaves earlier run records and kept captures unchanged) (constraint: Existing scenario accounting, KOGEN_ACCEPTANCE_REPORT, timeouts and Pass.Complete behavior remain unchanged) (evidence: verify/run.go; verify/report.go; verify/pass.go) (source: request)

## Proof size
A small Go test driver (`features/steps/acceptance-keeps-screen-captures__driver/testdata/driver.go`) is used because `verify` is a Go library package with no CLI binary, so no existing step or fixture can invoke `Verify` with custom acceptance commands and inspect the resulting serialized `Pass` record and custody files. The step file compiles the test binary once per run (`go test -c`) and reuses it across all scenarios.

## Source comparison
- Addressed: Acceptance item 1 — writing `shot.png` into `KOGEN_CAPTURE_DIR` keeps it in per-run private custody and lists `shot.png` in the acceptance record with its `sha256`, byte size, and candidate tree identity (scenario "Regular PNG capture is kept in custody with hash, size and candidate tree").
- Addressed: Acceptance item 2 and Need subdirectory rule — writing `notes.txt` and `sub/nested.png` into `KOGEN_CAPTURE_DIR` lists both as ignored with reasons and keeps neither in custody (scenario "Non-PNG and subdirectory files are listed as ignored and not kept").
- Addressed: Acceptance item 3 — a second run on a changed tree whose step writes nothing lists no capture and leaves the first run's record and kept file unchanged (scenario "Second run on a changed tree does not reuse earlier captures").
- Addressed: Acceptance item 4 and Must stay unchanged — a run whose steps ignore `KOGEN_CAPTURE_DIR` produces an acceptance record with no capture field (scenario "Run ignoring KOGEN_CAPTURE_DIR produces a record with no capture field").
- Addressed: Acceptance item 5 and Need directory placement — `KOGEN_CAPTURE_DIR` is a fresh empty directory next to `KOGEN_ACCEPTANCE_REPORT` and not inside the checkout (scenario "KOGEN_CAPTURE_DIR is a fresh empty directory outside the checkout next to KOGEN_ACCEPTANCE_REPORT").
- Unchanged: scenario running and accounting, `KOGEN_ACCEPTANCE_REPORT`, timeouts, and existing pass golden records.

## Tests
- Regular PNG files directly in KOGEN_CAPTURE_DIR are kept in per-run private custody with name, sha256, byte size and candidate tree identity: add integration test in verify running Verify with a step that writes a valid PNG file (integration)
- Non-PNG files, non-regular files and files in subdirectories are listed as ignored with their reason and kept out of custody: add table-driven unit and integration tests in verify covering non-PNG files, invalid PNG bytes, symlinks and subdirectory files (integration)
- A subsequent run on a changed tree starts with an empty KOGEN_CAPTURE_DIR, lists no captures when nothing is written, and leaves the earlier run's record and kept file unchanged: add integration test in verify running two passes on different candidate trees (integration)
- Runs that write nothing to KOGEN_CAPTURE_DIR omit the capture field from the Acceptance JSON record: add regression test in verify checking serialized Acceptance keys and keeping existing pass goldens green (regression)
- KOGEN_CAPTURE_DIR is set to a fresh empty directory next to KOGEN_ACCEPTANCE_REPORT and outside the checkout, and is excluded from check identity hashing: add integration test in verify and update identity exclusion test in verify/identity_test.go (integration)

## Feasibility
- none
