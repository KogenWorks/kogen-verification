# Match run selectors as Go does in the test gate

Slug: named-test-gate-run-prefix
Model: not applicable — the change is a pure reading of one failure message and keeps no state
Acceptance:
- .kogen/intents/named-test-gate-run-prefix/acceptance.feature
- features/steps/named-test-gate-run-prefix__steps.js
- features/steps/named-test-gate-run-prefix__driver/probe_test.go.txt

Bug fix. The "tests that did not run" gate promises to refuse only tests that do not exist before the Build, but it refuses tests that ran. `missingNamedTests` (`verify/namedtests.go`, the `runSelectorRe` loop) strips `^ $ ( )` from a `go test -run` selector and takes each alternative as an exact test name. Go treats the selector as an unanchored regular expression, so with `-run 'TestRunFailure|TestAuthStatusFailure'` the gate reports `TestRunFailure: did not run` although `TestRunFailureNamesExitStatus` ran.

Only the matching of names taken from a `-run` selector changes. The exact-name matching of selector names is replaced, with no option or fallback. Change only `verify/namedtests.go` and its tests (`verify/named_feedback_test.go`).

## Decisions
- The gate refuses only tests that do not exist before the Build. (source: request)
- A name taken from a `-run` selector counts as run when a test that ran matches its alternative as Go matches `-run`: unanchored on the top-level test name, never on a subtest name, with `^` and `$` honoured, including around a group such as `^(TestA|TestB)$`. (source: request)
- When the only matching tests were skipped, the name is reported as `skipped`, as an exact name is today; a matching test that ran without being skipped makes the name count as run. (source: request)
- Test names given as step arguments stay exact, also when a `-run` selector in the same failure message names the same test. (source: request)
- Which names are taken from a selector, how a report line is worded and when a selector is read at all stay as they are; only the matching of a selector name against the test rows changes. (evidence: verify/namedtests.go) (source: request)
- A name that several selectors of one message ask for counts as run when a test matches any of those alternatives. (assumption: the lenient reading is wanted for one name repeated under different anchors) (source: request)
- Change only `verify/namedtests.go` and its tests. (source: request)

## Source comparison
- Reproducing example (`TestRunFailure` against `TestRunFailureNamesExitStatus`): covered in kind by case 1 of the probe, with the names `TestPear` and `TestPearTree`.
- Case 1: selector `TestPear`, output shows `TestPearTree` ran: nothing is reported.
- Case 2: selector `^TestPear$`, same output: `TestPear` did not run.
- Case 3: selector `^(TestPear|TestPlum)$`, output shows `TestPearTree` and `TestPlum` ran: only `TestPear` did not run.
- Case 4: selector `TestFig|TestPear`, output shows `TestPearTree` ran: only `TestFig` did not run.
- Case 5: step argument `TestPear`, output shows `TestPearTree` ran: `TestPear` did not run. The probe runs it with and without a selector in the output.
- Case 6: selector `TestPear`, output shows only `TestPearTree`, skipped: the block says `TestPear: skipped` and `unwritten` is empty.
- The step adds the probe with `go test -overlay`, runs `go test -v -count=1 -overlay=<file> -run '^TestNamedSelectorProbe$' ./verify` and requires its `--- PASS` line. The probe's failure messages name only the case number. Fixture names appear only in the probe file.

## Proof size
A probe test is needed because `missingNamedTests` is unexported and no existing step calls it with these inputs. The probe is kept as a `.go.txt` file so the ordinary `go build`, `go vet` and `go test` runs do not compile it outside package `verify`; the step copies it to a temporary file and overlays it.

## Tests
- A selector name is satisfied by a ran test it matches unanchored, unless `^` or `$` forbid it: add cases to `verify/named_feedback_test.go` (unit)
- Anchors around a group apply to each of its alternatives: add a case to `verify/named_feedback_test.go` (unit)
- A step argument name stays exact: add a case to `verify/named_feedback_test.go` (unit)
- A selector name whose only matching tests were skipped is reported as skipped and is not unwritten: add a case to `verify/named_feedback_test.go` (unit)

## Feasibility
- none
