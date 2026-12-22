# Keep captures beside the acceptance report

Slug: kept-captures-stay-in-the-run-folder
Model: not applicable — the change only picks the folder the kept copies are written to; it adds no state, transition or retry
Acceptance:
- .kogen/intents/kept-captures-stay-in-the-run-folder/acceptance.feature
- features/steps/kept-captures-stay-in-the-run-folder__steps.js
- features/steps/kept-captures-stay-in-the-run-folder__driver/testdata/driver.go

The kept copies of an acceptance run's screen captures go in the folder that holds the acceptance report, whether or not that folder is inside the checkout. The recorded path names that file. Each run keeps its own subfolder, so a later pass of the same Build overwrites nothing. This holds for a run that ends by itself and for a run stopped at the acceptance time limit.

Today `runFeature` in `verify/run.go` uses the one answer of `captureBaseDir` in `verify/capture.go` for two folders: the one the acceptance command writes to and the one for the kept copies. In a Build the run folder is inside the checkout, so both land in the system temp folder. This change replaces that for the kept copies only and leaves no kept copy in the system temp folder. The comment on `captureBaseDir` must then describe only the folder the command writes to.

Unchanged:
- `KOGEN_CAPTURE_DIR` is still a fresh empty folder outside the checkout and outside the scratch copy, and is still removed after the run.
- Which files are kept or ignored, and the recorded name, hash, size and tree.
- A Verify without a run folder still removes its temporary report folder with everything in it.
- The candidate tree and a green result: the kept files lie beside the report, which is already outside the candidate.
- Every scenario of the earlier Intent acceptance-keeps-screen-captures stays true. Its runs use a run folder outside the checkout.

## Decisions
- Write the kept copies in the folder that holds the acceptance report, whether or not that folder is inside the checkout, and record the path of that file (decision: D1, round 1) (constraint: The rule holds both for a run that ends by itself and for a run stopped at the acceptance time limit) (constraint: No kept copy is left in the system temp folder when Verify has a run folder) (evidence: verify/run.go; verify/capture.go) (source: request)
- Each run keeps its own subfolder, so a later pass of the same Build overwrites nothing (decision: D2, round 1) (evidence: verify/capture.go) (source: request)
- Leave the choice of the KOGEN_CAPTURE_DIR folder as it is: outside the checkout and the scratch copy, fresh, empty and removed after the run (decision: D3, round 1) (evidence: verify/capture.go; verify/run.go; verify/capture_test.go) (source: request)

## Proof size
`verify` is a Go library package without a program that runs `Verify`, and no existing step or fixture runs it with a run folder inside the checkout. One small Go driver does that for all scenarios. The step file builds it once per run and reports what the driver saw.

## Source comparison
- Addressed: acceptance item 1, in scenario "The kept copy is in the run folder", which also covers the unchanged KOGEN_CAPTURE_DIR and the green result.
- Addressed: acceptance item 2, in scenario "The system temp folder holds no kept copy", which also covers the unchanged Verify without a run folder.
- Addressed: acceptance item 3, in scenario "A run stopped at the acceptance time limit keeps its copy in the run folder".
- Addressed: acceptance item 4, in scenario "Two passes on two trees keep two files in the run folder".
- Addressed: the request asks for each case as a Go test in the verify package; the Tests section lists them for the Build.
- Unchanged: the scenarios of the earlier Intent acceptance-keeps-screen-captures; none of them asserts the replaced behavior.

## Tests
- With a run folder inside the checkout, the recorded path is inside the run folder and the file has the bytes the command wrote: add a Go test in verify/capture_test.go that runs Verify (regression)
- With a run folder inside the checkout, the system temp folder gets no captures- entry: add a Go test in verify/capture_test.go with its own temp folder (regression)
- A run stopped at the acceptance time limit keeps its copy inside the run folder: add a Go test in verify/capture_test.go (regression)
- Two passes with the same run folder on two trees keep two files, and each record names its own file and tree: add a Go test in verify/capture_test.go (regression)
- KOGEN_CAPTURE_DIR stays outside the checkout and is removed after the run: TestVerifyCaptureDirPlacementAndFallback in verify/capture_test.go (existing)
- A Verify without a run folder removes its temporary report folder with the kept copies: the second half of scenario "The system temp folder holds no kept copy" (scenario)

## Feasibility
- none
