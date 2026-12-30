# Keep the error in long failed-check feedback

Slug: check-feedback-keeps-the-error
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Keep the error in long failed-check feedback

Slug: check-feedback-keeps-the-error

### Problem

When a project check fails during a Build, the repair note handed to the building agent holds only the last 60 lines of that check's output. When the reason is printed early in a long output, the agent never gets it. A Go test timeout prints "panic: test timed out after 10m0s" and the names of the running tests at the top, then thousands of lines of goroutine dumps: the note shows only dumps and the final FAIL line. In 100 retained long logs of failed checks, the lines naming the first failure were missing from that note in 68. The note also names no place where the rest of the output can be read.

### Need

For a failed check, the agent gets the lines that say what failed, and can read everything else.

- An output that fits the space one check has in the note is shown whole.
- A longer output shows the lines that report a failure (such as a panic or test timeout with the running tests' names, a failed test name, a compiler or linter error with file and line) with a few lines around them, and the end of the output. Such lines near the very top are kept too. When there are more than fit, the first ones and the last ones are kept.
- When no such line is recognised, the note shows the beginning and the end of the output.
- Omitted parts are marked with how many lines are missing, and these marks count toward the note's size limit.
- The note names a file holding the whole output of that check, with secrets masked, that the repairing agent can open.
- The choice of lines follows fixed rules; no model reads or rewrites the output.

What stays: a short output is shown whole, the check's name, command and exit status are shown as now, every failed check is still listed, the whole note stays within its present size limit, passing and failing are decided as now, and the run record keeps what it keeps now.

### Acceptance

1. A check prints "panic: test timed out after 10m0s" and a running test's name, then 3,000 more lines, and fails: the repair note contains both.
2. A check prints a compiler error with file and line, then 200 lines of other text, and fails: the repair note contains the error.
3. A check prints 500 lines with no recognised failure line and fails: the note contains the first and the last lines and says how many are omitted.
4. For each of these, the note names a file whose contents are the check's whole output with secrets masked, and the agent can read it from where it works.
5. A check prints 200 short lines and fails: the note shows all of them.
6. Two checks fail with long output: both are listed with their exit status, and the note is within its size limit.
