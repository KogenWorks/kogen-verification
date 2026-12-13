# Mask escaped-quote secret values whole

Slug: mask-complete-quoted-diagnostic-values
Model: not applicable — Redact is a pure function of its input text and keeps no state
Acceptance:
- .kogen/intents/mask-complete-quoted-diagnostic-values/acceptance.feature
- features/steps/mask-complete-quoted-diagnostic-values__steps.js
- features/steps/mask-complete-quoted-diagnostic-values__driver/main.go

On the current tree `Redactor.Redact` in `verify/redact.go` ends a double-quoted secret value at an escaped quote, so the rest of the value (for example `fixtureTail`) stays visible in diagnostic text. The double-quoted value recognition is repaired for the two existing rules that have it: named assignments and JSON-style fields (`name="value"`, `name: "value"`, `"name": "value"`), and long options (`--name "value"`). An escaped quote belongs to the value. A quote closes the value when it is preceded by no backslash or by an even number of consecutive backslashes; an odd number escapes it. When the closing quote is missing at end of input, the entire recognized value up to the end of the input is masked. Spacing, safe trailing text, ordinary nonsecret fields, single-quoted values and bare values keep the results of the existing rules. Secret names, auth detection, CLI options, environment loading and dependencies do not change, and no comments, fallbacks or options are added. Regression tests in the existing package cover the cases, and `TestRedactorMasksKnownAndLabeledSecrets` keeps passing unchanged.

## Decisions
- Double-quoted values in assignment, JSON-style field and long option matching share one recognition in which a backslash escapes the next character, so an escaped quote belongs to the value and an even run of backslashes before a quote lets it close (decision: D1, round 1) (evidence: verify/redact.go) (source: request)
- A double-quoted value whose closing quote is missing at end of input is masked entirely up to the end of the input (decision: D2, round 1) (evidence: verify/redact.go) (source: request)
- Single-quoted values, bare values, secret names, Authorization and Bearer rules, spacing and trailing text stay as the existing rules produce them (decision: D3, round 1) (constraint: no changes to secret names, auth detection, CLI options, environment loading or dependencies) (evidence: verify/redact.go; verify/redact_test.go) (source: request)
- Acceptance drives the real `verify.NewRedactor(nil, "").Redact` through a small Go driver built once on first use and run asynchronously with stdin as the input and exact output comparison; async steps use `{ timeout: -1 }` and child processes get no deadline; only synthetic fixtures, no network or credentials (decision: D4, round 1) (constraint: no mocking of redaction) (evidence: verify/redact.go) (source: request)
- The package regression tests are added to `verify/redact_test.go` as a new test function beside `TestRedactorMasksKnownAndLabeledSecrets`, which stays unchanged (decision: D5, round 1) (evidence: verify/redact_test.go) (source: request)

## Source comparison
- Request item 1 (repair recognition for assignments, JSON-style fields, long options; escaped quote belongs to the value; even backslashes close; missing closing quote at EOF masks the whole value): addressed by decisions D1 and D2 and by the acceptance scenarios on the JSON-style field, the long option, the missing closing quote, and the odd and even runs of backslashes.
- Request item 2 (exact outputs `{"client_secret": [REDACTED], "ok": 1}`, `tool --token [REDACTED] next`, `password=[REDACTED]`; spacing, safe trailing text, ordinary fields, single-quoted and bare values unchanged): addressed verbatim by the first three scenarios and by the scenario on ordinary values.
- Request item 3 (package regression tests, `TestRedactorMasksKnownAndLabeledSecrets` still passing, no changes to secret names, auth detection, CLI options, environment loading or dependencies): addressed by the Tests section and decision D3.
- Request constraints (synthetic fixtures only, real production functions, exact assertions, no mocking, no provider or network, every acceptance helper declared, `{timeout:-1}` for async steps, no child deadlines, no shared default changes): addressed by decision D4 and the Acceptance list; nothing else is added.

## Tests
- An escaped quote in a JSON-style field value belongs to the value: a new test function in `verify/redact_test.go` asserting `{"client_secret": "abc\"fixtureTail", "ok": 1}` becomes `{"client_secret": [REDACTED], "ok": 1}` (unit)
- An escaped quote in a long option value belongs to the value: the same test function asserting `tool --token "abc\"fixtureTail" next` becomes `tool --token [REDACTED] next` (unit)
- A missing closing quote at end of input masks the whole value: the same test function asserting `password="abc\"fixtureTail` becomes `password=[REDACTED]` (unit)
- Odd and even runs of backslashes before a quote: the same test function with an odd run that escapes the quote and an even run that lets it close (unit)
- Single-quoted, bare and ordinary nonsecret values and spacing are unchanged: `TestRedactorMasksKnownAndLabeledSecrets` (existing)
- The requested behavior through the real `Redact` entry point: the scenarios of `acceptance.feature` through the Go driver (scenario)

## Feasibility
- none
