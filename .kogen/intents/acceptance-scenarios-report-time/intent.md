# Report scenario times and timeout limits in logs

Slug: acceptance-scenarios-report-time
Model: not applicable — adding timing fields to two existing log events introduces no new state transitions or protocol states
Acceptance:
- .kogen/intents/acceptance-scenarios-report-time/acceptance.feature
- features/steps/acceptance-scenarios-report-time__steps.js

Add per-scenario timing to acceptance `command_result` log events and timeout limit/elapsed timing to timeout `pass_aborted` log events without changing any other record or event shape.

1. Every `command_result` event for the step named `acceptance` logged by `runFeature` in `verify/run.go` gains `scenarios_ms`: a JSON array, in report order (the order `testCaseStarted` messages appear in the Cucumber Messages report, skipping retried cases), of objects `{"name": <string>, "status": <string>, "ms": <int|null>}`. `status` is the scenario's existing status word from `reportCase` (`passed`, `failed`, `report_invalid`, and so on). `ms` is the nonnegative integer millisecond difference between the scenario's `testCaseStarted` and `testCaseFinished` timestamps, or `null` when either timestamp or `testCaseFinished` is absent. Each example row of a scenario outline produces its own entry. `scenarios_ms` is written on every pass that runs acceptance, including failed passes (an empty array when the report is missing or invalid).
2. Every `pass_aborted` event with `cause` `"timeout"` logged by `Verify` in `verify/run.go` gains integer `limit_ms` (the limit in milliseconds that applied to the stopped item: the step bound for `*stepTimeout`, or the remaining context deadline from item start for `context.DeadlineExceeded`) and integer `item_wall_ms` (how many milliseconds that item had run). Normal `pass` events and non-timeout `pass_aborted` events do not gain `limit_ms` or `item_wall_ms`.
3. All new keys end in `_ms` so existing event comparisons that mask `*_ms` remain valid. No new event name is added and no key without `_ms` is added.
4. Unchanged: `Pass`, `Acceptance` and `ScenarioResult` values and their JSON, refusal texts (including acceptance timeout refusals built from `buildAcceptanceDeadline`), readiness records, `attempt.json`, and `acceptance-<n>.ndjson`.

## Proof size
A hand-written Go test driver embedded in `features/steps/acceptance-scenarios-report-time__steps.js` (compiled into the `verify` test binary via `go test -c -overlay`) is required because no existing CLI command or step helper in this repository invokes `verify.Verify` with a scripted acceptance report and exposes the in-memory `Input.Log` events and `Pass` JSON.

## Decisions
- Report acceptance scenario timings in command_result under scenarios_ms as an array of {name, status, ms} objects in report order, using reportCase status words and integer milliseconds >= 0 or null when start or finish timestamps are absent. (decision: D1, round 1) (constraint: Every acceptance command_result includes scenarios_ms (empty array when no valid report exists), including on failed passes) (constraint: Pass, Acceptance and ScenarioResult JSON shapes remain unchanged) (evidence: verify/report.go; verify/run.go; verify/steptimes.go) (source: request)
- Add integer limit_ms and item_wall_ms to pass_aborted only when cause is timeout, using stepTimeout's bound and step duration or the context deadline and item elapsed time, and never to pass or non-timeout pass_aborted events. (decision: D2, round 1) (constraint: pass_aborted with cause timeout includes integer limit_ms and item_wall_ms) (constraint: pass events and non-timeout pass_aborted events omit limit_ms and item_wall_ms) (evidence: verify/run.go; verify/attempt.go; verify/verify_test.go) (source: request)
- Keep earlier Intent acceptance files unchanged because their whole-event comparisons already mask every *_ms key, and update verify/verify_test.go requireAborted to expect limit_ms and item_wall_ms when cause is timeout. (decision: D3, round 1) (constraint: No earlier Intent file is edited or retired) (constraint: All new event keys end in _ms) (evidence: features/steps/k-verify-check-wall-ms__steps.js; features/steps/k-verify-pass-end-event-on-error__steps.js; features/steps/k-verify-readiness-setup-wall-ms__steps.js; verify/verify_test.go) (source: request)

## Source comparison
- Addressed: Need bullet 1 (`scenarios_ms` in report order with `name`, `status`, `ms` >= 0 or `null`, untimed scenarios as `null`, outline examples as separate entries, written also on failure) in outcome item 1 and scenarios 1, 2, 3 and 5.
- Addressed: Need bullet 2 (`limit_ms` and `item_wall_ms` on `pass_aborted` with `cause` timeout) in outcome item 2 and scenario 4.
- Addressed: Need bullet 3 (both new keys end in `_ms`, no new event name, no non-`_ms` key) in outcome item 3 and verified against earlier step files `k-verify-check-wall-ms__steps.js`, `fix-k-verify-check-wall-ms__steps.js`, `k-verify-pass-end-event-on-error__steps.js`, `k-verify-readiness-setup-wall-ms__steps.js`, `verify-pass-lines-serial-elapsed__steps.js`, `verify-pass-lines-cohort-elapsed__steps.js`, `verify-pass-output-redacts-labelled-secrets__steps.js` and `sweep_steps_observer.js`.
- Addressed: Need bullet 4 (unchanged `Pass`, `Acceptance`, `ScenarioResult` JSON, refusal texts built from `buildAcceptanceDeadline`, readiness record, `attempt.json`, `acceptance-<n>.ndjson`) in outcome item 4 and scenario 1.
- Addressed: Acceptance bullets 1 through 5 (including literal scenario names `Add item`, `Remove item`, `Empty cart` with durations 2100, 400, 9800 ms; failed scenario and 2-row outline; missing finish instant as `null`; 1000 ms timeout limit with `limit_ms` 1000 and `item_wall_ms` >= 1000; non-timeout pass omitting `limit_ms` and `item_wall_ms`) in `acceptance.feature` and `## Tests`.
- No requested behavior is omitted or superseded.

## Tests
- Acceptance command_result logs scenarios_ms in report order with name, status and nonnegative integer ms from start and finish instants: new Go test in verify/ calling verify.Verify with a scripted acceptance report and memLog (integration)
- Failed scenarios and scenario outline example rows each appear in scenarios_ms with their status and ms: new Go test in verify/ covering a failed scenario and a multi-row scenario outline (integration)
- Scenarios missing a finish instant or missing both instants appear in scenarios_ms with ms null: new Go test in verify/ covering untimed and unfinished scenarios (integration)
- Timeout pass_aborted events include integer limit_ms and item_wall_ms while pass and non-timeout pass_aborted events omit them: update requireAborted in verify/verify_test.go and add a Go test in verify/ for timed-out and non-timed-out passes (integration)
- Pass, Acceptance and ScenarioResult JSON and existing masked event comparisons stay unchanged: existing tests in verify/ and earlier Intent suites (existing)

## Feasibility
- evidence: {"id":"scenario-time-observer","kind":"observer","inputs":["features/steps/acceptance-scenarios-report-time__steps.js"],"observers":["features/steps/acceptance-scenarios-report-time__steps.js"],"checks":[{"name":"good","command":"node features/steps/acceptance-scenarios-report-time__steps.js good","exit":0,"output":"good controls accepted\n"},{"name":"bad","command":"node features/steps/acceptance-scenarios-report-time__steps.js bad","exit":1,"output":"bad controls rejected\n"}]}
