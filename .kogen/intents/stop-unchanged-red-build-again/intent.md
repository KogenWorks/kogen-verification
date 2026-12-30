# Stop an unchanged red Build after three passes

Slug: stop-unchanged-red-build-again
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop an unchanged red Build after three passes

Slug: stop-unchanged-red-build-again

### Problem
With kogen-verification main a Claude Code Build whose check always fails the same way never stops: on 30 December the release's test Build passed 2,500 red passes in 55 minutes. Before, it stopped after 3 rounds (scenario "Identical red passes"). Cause: since "Keep the error in long failed-check feedback", the feedback prints "full output: <path>", the path carries the pass number, and Kogen Build compares that feedback to find identical passes, so none match.

### Need
Two passes with the same failures give the same feedback text, so the Build stops again. The builder can still read the full output.

### Acceptance
1. Two passes in one run with the same failures, differing only in pass number, give identical feedback.
2. The feedback still leads to the full output of a long failed check.
