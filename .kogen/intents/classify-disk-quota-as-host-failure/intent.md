# Classify disk quota exceeded as host failure

Slug: classify-disk-quota-as-host-failure
Model: not applicable — EnvFailure is a stateless function of one command result
Acceptance:
- .kogen/intents/classify-disk-quota-as-host-failure/acceptance.feature
- features/steps/classify-disk-quota-as-host-failure__steps.js
- features/steps/classify-disk-quota-as-host-failure__driver/main.go

The environment-failure classifier EnvFailure in `/verify/envfailure.go` already reports host failures such as `no space left on device`, but misses the exhausted disk quota diagnostic. Verification therefore missed a real Go compilation error (`compile: writing output: write $WORK/b132/_pkg_.a: disk quota exceeded`) as a host issue and could report a later error instead. EnvFailure now also recognizes a disk quota failure on a nonzero result: a line that is, after trimming, `disk quota exceeded` alone or ends with `: disk quota exceeded`, in any letter case; a line that is exactly `EDQUOT`; and a line ending with the npm code `code EDQUOT`, as in `npm ERR! code EDQUOT`. It returns the first matching line trimmed of surrounding whitespace, whole, including any path, with true, in line order alongside the current host failures. Zero status, the exclusion of lines logged inside a failing Go test body with re-entry after `FAIL`, timeout precedence by line order and the recognition of `no space left on device` stay as they are. `EDQUOTED`, `user quota exceeded` and prose such as `expected disk quota exceeded in text` do not match. The change is confined to `/verify/envfailure.go` and package tests in `/verify/envfailure_test.go`; no filesystem, quota, check command, other failure class or dependency changes, and no comments, fallbacks or options.

## Decisions
- A nonzero check result with a line that, trimmed and compared case-insensitively, equals `disk quota exceeded` or ends with `: disk quota exceeded` is a host failure; EnvFailure returns that whole trimmed line (including the path of the actual compiler line) and true. (decision: D1, round 1) (evidence: verify/envfailure.go; verify/envfailure_test.go) (source: request)
- A nonzero check result with a trimmed line that is exactly `EDQUOT`, or that ends with ` code EDQUOT` (the terminal npm code), is a host failure; the match is not a substring match, so `EDQUOTED` never matches. EDQUOT is matched in capitals only, as the request asks for case-insensitivity only of the disk quota phrase. (decision: D2, round 1) (evidence: verify/envfailure.go) (assumption: the user accepts that EDQUOT itself is matched in capitals only) (source: request)
- The new check sits in the same per-line condition as the existing host failures, after the failing-test-body skip, so the first matching line in output order wins whatever its class: a quota line before a `no space left on device` line is returned, and the reverse; a timeout panic line before a quota line is returned, and the reverse. A quota line logged inside a failing Go test body is ignored, and one after that block's `FAIL` boundary is reported. Zero status is never a failure, and CRLF line endings are trimmed. (decision: D3, round 1) (evidence: verify/envfailure.go; verify/envfailure_test.go) (source: request)
- Package tests call the real EnvFailure with synthetic CommandResult values as table cases in TestEnvFailure in `/verify/envfailure_test.go`, covering the first error, ordering, zero status, CRLF and the false positives. Acceptance calls EnvFailure through this Intent's own driver program, compiled once on first use and reused, with {timeout:-1} on the async steps and no child deadline, as the README requires of step code. (decision: D4, round 1) (evidence: features/steps/envfailure/main.go; features/steps/envfailure-name-resolution-network-failures__steps.js; README.md; verify/envfailure_test.go) (source: request)

## Source comparison
- Addressed: the actual compiler line `compile: writing output: write $WORK/b132/_pkg_.a: disk quota exceeded` is returned whole (scenario Go compiler quota failure keeps its whole line).
- Addressed: the standalone and colon-suffixed phrase in any letter case, `EDQUOT` alone and `npm ERR! code EDQUOT` (scenarios Standalone diagnostic in any letter case, Colon-suffixed diagnostic in capitals, Bare EDQUOT, npm code EDQUOT).
- Addressed: first matching line and ordering against `no space left on device` and the timeout panic (scenarios Quota line before disk full, Disk full before quota line, Timeout before quota line, Quota line before timeout).
- Addressed: preserved behavior — status zero, quota text inside a failing test body ignored, re-entry after FAIL, CRLF, recognition of `no space left on device` (scenarios Zero status, Quota text logged inside a failing test, Quota line after a failed test block, CRLF line endings, Disk full still recognized).
- Addressed: not matching `EDQUOTED`, `user quota exceeded`, and prose `expected disk quota exceeded in text` or ending in the phrase (scenarios Longer code EDQUOTED, User quota, Prose containing the phrase, Prose ending with the phrase).
- Unchanged and out of scope: filesystems, quotas, check commands, other failure classes, dependencies; no disk is filled.
- Request decisions listed (modules before library, no AGENTS.md or GEMINI.md, no hard limits) are repository-wide principles; none adds work here.

## Tests
- Quota diagnostics are host failures (first error, whole line, ordering with other host failures and timeout, zero status, CRLF, failing-test-body exclusion with re-entry, false positives): add table cases to TestEnvFailure in `/verify/envfailure_test.go` (unit)
- The requested behaviors through the real EnvFailure entry point: acceptance.feature runs verify.EnvFailure via the Intent's driver program (scenario)
- Existing host, network, timeout and missing-command cases: the existing TestEnvFailure cases keep passing unchanged (existing)

## Feasibility
- none
