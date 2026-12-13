# Read complete step check input

Slug: read-complete-step-check-input
Model: not applicable — the change reads one input packet to its end and keeps a stateless result
Acceptance:
- .kogen/intents/read-complete-step-check-input/acceptance.feature
- features/steps/read-complete-step-check-input__steps.js
- features/steps/read-complete-step-check-input__driver/main.go

The step self-check of `verify/stepcheck.go` (`stepScript`, run by `RunStepScript`) failed on two MacBook Pro Shaping runs before loading any step file: `readFileSync(0)` raised EAGAIN at `[eval]:5`. Studio Lab verification-step-input-20261213 r1 reproduced it on Verification 05aca22 twice; a streaming read passed 4 of 4 twice against 2 of 4. The self-check now reads the complete UTF-8 JSON packet through EOF even when a nonblocking pipe delivers it in pieces and a piece ends inside a multibyte character. The packet is `{"files":[...],"texts":[...],"resultPrefix":"..."}`. Nothing else changes: the protected `resultPrefix`, exactly one result, the loads, definitions and step matches (including unmatched phrases and broken step files), the malformed packet errors and the caller cancellation stay as they are. Production scope is `verify/stepcheck.go`; the acceptance files only exercise it.

## Decisions
- The self-check reads the complete UTF-8 JSON packet through EOF, including when a nonblocking pipe splits a multibyte character. (evidence: verify/stepcheck.go) (source: request)
- The protected `resultPrefix` stays in the packet and the self-check emits exactly one result line carrying it; loads, definitions and step matches, including unmatched phrases and broken step files, keep their current values. (evidence: verify/stepcheck.go; verify/stepcheck_test.go) (source: request)
- A malformed packet still fails the self-check with an error that RunStepScript reports as the load error of the step files, and caller cancellation is still returned as the context error. (evidence: verify/stepcheck.go) (source: request)
- Acceptance runs real Node and Cucumber offline through `RunStepScript`: a Go helper stands in for the Node command, starts the real Node with a nonblocking stdin pipe, and delivers the packet whole or split inside a multibyte character; the second part of a split packet is written only after the first part has left the pipe, and the self-check itself has no sleep or retry. (evidence: README.md; verify/stepcheck.go; features/steps/step-selfcheck-result-channel__steps.js) (assumption: the helper reads the unread byte count of the pipe with ioctl FIONREAD, with a Linux and a macOS request number, and was observed only on Linux) (source: request)
- Every helper is declared in Acceptance; {timeout:-1} on every asynchronous Cucumber step and hook including Promise returns and setup/cleanup, and no child process has a deadline of its own. The 120-second per-step approval limit of the acceptance run is a separate open limit of the repository and does not replace this. (evidence: README.md; features/steps/step-selfcheck-result-channel__steps.js) (source: request)
- No comments, fallbacks, options or settings are added, and the Go side of RunStepScript keeps its signature. (evidence: verify/stepcheck.go) (source: request)
- The step self-check reads the complete UTF-8 JSON packet through EOF, including when a nonblocking pipe splits a multibyte character. (decision: D1, round 1) (evidence: verify/stepcheck.go) (source: request)
- The protected resultPrefix stays in the packet and exactly one result line carries it; loads, definitions and step matches keep their current values. (decision: D2, round 1) (evidence: verify/stepcheck.go; verify/stepcheck_test.go) (source: request)
- Malformed packet errors still surface as load errors of the step files and caller cancellation is still returned as the context error. (decision: D3, round 1) (evidence: verify/stepcheck.go) (source: request)
- Acceptance uses a Go helper that stands in for the Node command, starts real Node with a nonblocking stdin pipe, and delivers the packet whole or split inside a multibyte character, writing the second part after the first has left the pipe. (decision: D4, round 1) (evidence: README.md; verify/stepcheck.go; features/steps/step-selfcheck-result-channel__steps.js) (assumption: The helper reads the unread byte count of the pipe with ioctl FIONREAD (Linux and macOS request numbers) and was observed only on Linux.) (source: request)
- Every helper is declared in Acceptance; every asynchronous Cucumber step uses {timeout:-1}; no child process has a deadline. (decision: D5, round 1) (evidence: README.md) (source: request)
- No comments, fallbacks, options or settings are added. (decision: D6, round 1) (evidence: verify/stepcheck.go) (source: request)
- {timeout:-1} on every asynchronous Cucumber step and hook including Promise returns and setup/cleanup; no child process has a deadline. (decision: D7, round 1) (constraint: The 120-second per-step approval limit of the acceptance run is a separate open limit of the repository and does not replace this.) (evidence: README.md; features/steps/step-selfcheck-result-channel__steps.js) (source: request)

## Source comparison
- Addressed: reading the complete UTF-8 packet through EOF with a split multibyte character is the scenario "Read a packet split inside a multibyte character"; the whole packet is "Read a whole packet".
- Addressed: the protected resultPrefix, exactly one result and unchanged loads, definitions and step matches including unmatched phrases and broken step files are asserted in all four result scenarios, whole and split, valid and broken step file.
- Addressed: malformed packet errors are "Report a malformed packet"; caller cancellation is "Observe the cancellation of the caller".
- Addressed: real Node and Cucumber offline, deterministic split synchronization, helpers declared in Acceptance, {timeout:-1} on every asynchronous Cucumber step and hook including Promise returns and setup/cleanup, and no child deadlines are properties of the declared step file and helper.
- Omitted: the Room decisions quoted by the request (modules before library, no AGENTS.md or GEMINI.md, no hard limits) add no behavior here; the change adds no limit.
- Conflicting: none.

## Tests
- Complete packet read, whole and split inside a multibyte character: scenarios "Read a whole packet" and "Read a packet split inside a multibyte character" (regression)
- Unchanged results for a broken step file and unmatched phrases: scenarios "Keep a broken step file in a whole packet" and "Keep a broken step file in a split packet" (regression)
- Malformed packet error: scenario "Report a malformed packet" (scenario)
- Caller cancellation: scenario "Observe the cancellation of the caller" (scenario)
- Definition policy and the normal result channel: TestStepItems, TestExitWrapper and TestRunStepScriptResultChannel in verify/stepcheck_test.go stay unchanged (existing)

## Feasibility
- On the unchanged tree, the helper with a split packet in a nonblocking pipe reproduced the reported failure through RunStepScript: Node raised `Error: EAGAIN: resource temporarily unavailable, read at Object.readFileSync` and loaded was false. With a stream read of stdin the whole, split, broken, malformed and canceled cases all returned the expected observations in a scratch copy on Linux. The observer controls below run the final step file on that real good output and that real bad output.
- evidence: {"id":"packet-observer","kind":"observer","inputs":[".kogen/intents/read-complete-step-check-input/observer-good.json",".kogen/intents/read-complete-step-check-input/observer-bad.json","features/steps/read-complete-step-check-input__driver/main.go"],"observers":["features/steps/read-complete-step-check-input__steps.js"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/read-complete-step-check-input__steps.js good","exit":0,"output":"observer accepted\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/read-complete-step-check-input__steps.js bad","exit":1,"output":"observer rejected\n"}]}
