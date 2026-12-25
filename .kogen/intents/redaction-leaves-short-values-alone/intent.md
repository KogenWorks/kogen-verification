# Leave short values unmasked in diagnostics

Slug: redaction-leaves-short-values-alone
Model: not applicable — NewRedactor builds a text masker once and redacting changes no state
Acceptance:
- .kogen/intents/redaction-leaves-short-values-alone/acceptance.feature
- features/steps/redaction-leaves-short-values-alone__steps.js
- features/steps/redaction-leaves-short-values-alone__driver/main.go

`NewRedactor` in `verify/redact.go` takes the value of every nonempty environment variable and saved login field with a secret-like name as a secret, whatever its length. Short settings and words are then masked everywhere in diagnostic text, which people, models and Kogen's own comparisons read.

A value becomes a known secret only when it is at least 8 bytes long. The type comment in `verify/redact.go` that lists what is recognized states the 8 byte minimum. This replaces the nonempty rule.

## Decisions
- `NewRedactor` adds a value to the known secrets only when it is at least 8 bytes long; the one rule covers environment values and saved login values (decision: D4, round 1) (constraint: Do not add a list of harmless names or values, or a new pattern) (evidence: verify/redact.go) (revises: D1 because the request fixes the minimum and the one rule but not how the code writes the number) (source: request)
- Which variable names and login field names count, longest-first replacement and the four labeled masking patterns keep their current rules, and a real secret shorter than 8 bytes that appears without a label is no longer masked, on purpose (decision: D2, round 1) (evidence: verify/redact.go) (source: request)
- In `TestRedactorMasksKnownAndLabeledSecrets` change exactly the SHORT_KEY expectation so the text stays as written; this one expectation is the exception to what the earlier Intent mask-complete-quoted-diagnostic-values records about that test (decision: D3, round 1) (evidence: verify/redact_test.go) (source: request)

## Source comparison
- The 8 byte minimum for environment values and saved login values: D4 and every acceptance scenario.
- The type comment states the minimum: the outcome prose above.
- Unchanged names, field names, replacement order and labeled patterns (Authorization values, Bearer values of at least 6 characters, labeled assignments and long options): D2.
- A short unlabeled secret is given up: D2.
- No list of harmless names or values and no new pattern: D4.
- The one changed test expectation, with earlier Intents otherwise history and the unit tests green: D3 and the Tests section.
- The three acceptance examples of the request, with their literal inputs and results: the three scenarios of acceptance.feature. The last scenario also pins that the long saved value stays masked.

## Tests
- A value shorter than 8 bytes from the environment or a saved login file is not a known secret, and a value of 8 bytes is one: a new test function in `verify/redact_test.go` covering both sources and both sides of the boundary (unit)
- The short environment value is no longer expected to be masked: change only the SHORT_KEY expectation of `TestRedactorMasksKnownAndLabeledSecrets` in `verify/redact_test.go` (unit)
- Long known values and labeled secrets are still masked: `TestRedactorMasksKnownAndLabeledSecrets`, `TestRedactorMasksCompleteQuotedValues` and `TestRedactionPrecedesTheBounds` (existing)
- The requested behavior through the real `NewRedactor` and `Redact` entry points: the scenarios of acceptance.feature (scenario)

## Proof size
The scenarios need a small Go driver because no existing step or fixture passes an environment or a home directory to `NewRedactor`; the driver of an earlier Intent passes neither.

## Feasibility
- none
