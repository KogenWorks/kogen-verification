# Reuse passed model checks within a Build

Slug: unchanged-model-checks-are-not-repeated
Model: not applicable — one remembered result per model, with no interacting rules
Acceptance:
- .kogen/intents/unchanged-model-checks-are-not-repeated/acceptance.feature
- features/steps/unchanged-model-checks-are-not-repeated__steps.js
- features/steps/unchanged-model-checks-are-not-repeated__observer.js
- features/steps/unchanged-model-checks-are-not-repeated__driver/main.go

A verification pass of a Build no longer starts `quint` for a model check that already passed in the same Build while everything that decides its result is unchanged. Today `CheckModel` in `verify/model.go` builds the step list and runs each step, and looks up no earlier result. The reuse belongs to the verification pass around it. No caller of package `verify` has to change.

Add a Go test in package verify on a small fixture project with two maintained models and a stand-in Quint that counts its starts, with no network and no model service.

## Decisions
- Within one Build, a model check that passed is not run again while everything that decides its result is the same: the content of the model file and of every file it imports, the declared invariants, seed, sample count and step count, and the Quint tool and the Node that runs it. This covers the Intent's model and every maintained model, and the later pass records the earlier result as passed. (decision: D1, round 1) (evidence: verify/run.go) (source: request)
- A Build is its run folder, Input.RunDir: passed checks are remembered there, another run folder starts with none, and a pass without a run folder reuses nothing. (decision: D2, round 1) (evidence: verify/run.go) (assumption: that Kogen gives all passes of one Build one run folder was read in build/build.go of the kogen-build checkout beside this repository, which is not evidence of this repository) (source: request)
- A failed, timed-out or interrupted model check is never reused. (decision: D3, round 1) (constraint: a check is remembered only after CheckModel returned ok without an error) (evidence: verify/model.go; verify/run.go) (source: request)
- When in doubt which files decide a result, the check runs. (decision: D4, round 1) (constraint: imports are every string after from in the model and in each imported file, outside comments, resolved from the importing file's folder with .qnt appended, through every level) (constraint: a model with an imported file that cannot be read is run) (evidence: verify/model.go) (assumption: the import rule was read in the parser of the installed Quint 0.34.0, dist/src/parsing/quintParserFrontend.js under testdata/tools/quint, which is not tracked) (source: request)
- Unchanged: which models are checked, the first pass of a Build, the order of the pass, every other command, and what Shape and approval do. (decision: D7, round 1) (constraint: CheckModel in verify/model.go keeps running every step, so readiness, which calls it, reuses nothing) (evidence: verify/readiness.go; verify/model.go) (source: request)
- The Quint tool is the same only while the files it runs from are the same, its own and those of the packages it depends on, and Node is the same only while the Node program is; when this is not certain, the check runs. (decision: D8, round 1) (evidence: verify/env.go) (revises: D5 because the request names the Quint tool and the Node that runs it and no way to identify them, while env.go records them only as the paths of cli.js and the node executable) (source: request)
- A reused check starts no Quint, and the log says for each reused model, named by its file, that its result was reused and from which pass: the pass that ran Quint for that result. (decision: D9, round 1) (evidence: verify/model.go; verify/run.go) (revises: D6 because the request asks only to log the reuse and its pass and names no event or key) (source: request)

## Proof size
No existing step runs several passes of one Build against a Quint that counts its starts, so a driver program does. Its comparison is a separate file so that it has its own accepting and rejecting controls.

## Source comparison
- Addressed: a later pass after a program source change starts no Quint, reports both models as passed and logs the reuse with its pass (first scenario).
- Addressed: a changed model file, a directly or indirectly imported file, invariants, seed, sample count or step count checks that model only (second scenario).
- Addressed: a changed Quint tool or Node checks both models again (third scenario).
- Addressed: the first pass of a Build starts Quint for both models after an earlier Build passed the same files (first scenario), and a failed model is checked again (fourth scenario).
- Addressed: an interrupted check is not reused (fourth scenario). A timed-out check ends in the same error path and follows the same rule (D3).
- Omitted: the phone app timings are motivation, not a requirement.

## Tests
- A passed model check is reused by later passes of the same Build, reported as passed and logged with the pass that ran it: Go test in package verify with two maintained models and a stand-in Quint that counts starts (integration)
- A change to a model file, to a file it imports directly or through another import, or to its invariants, seed, sample count or step count checks that model only: the same Go test (integration)
- A change to the Quint tool or to Node checks both models again: the same Go test (integration)
- A failed, timed-out or interrupted model check is never reused: the same Go test (integration)
- When in doubt which files decide a result, the check runs: the same Go test with an import that cannot be read (integration)
- The first pass of a Build starts Quint for every model, also when an earlier Build passed the same files: the same Go test (integration)
- CheckModel runs every step of a model check it is given: the existing tests in verify/model_test.go (existing)
- none: no record-count scenario, because each model that changed needs its own Quint run, and a pass with unchanged models starts no Quint however many models there are

## Feasibility
- evidence: {"id":"observer","kind":"observer","inputs":["features/steps/unchanged-model-checks-are-not-repeated__observer.js"],"observers":["features/steps/unchanged-model-checks-are-not-repeated__observer.js"],"checks":[{"name":"good","command":"node features/steps/unchanged-model-checks-are-not-repeated__observer.js good","exit":0,"output":"accepted\n"},{"name":"bad","command":"node features/steps/unchanged-model-checks-are-not-repeated__observer.js bad","exit":1,"output":"rejected\n"}]}
