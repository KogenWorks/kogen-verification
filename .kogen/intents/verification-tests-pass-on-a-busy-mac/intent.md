# Keep verification tests passing on a busy Mac

Slug: verification-tests-pass-on-a-busy-mac
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Keep verification tests passing on a busy Mac

Slug: verification-tests-pass-on-a-busy-mac

### Problem
On a loaded Mac the go-test check fails on main before any change: TestSuccessfulSpeculationRetained and TestParallelGroupOverlapAndEvidence give up with "context deadline exceeded" after 10 and 15 seconds. Both Macs then stop building the repository (30 December).

### Need
The verification tests give the same verdict on a busy Mac as on a quiet one. Tests proving that work runs side by side still fail when it runs one after another. No test is removed or skipped. A stuck test still ends with a failure naming it. Tests that check a time limit itself still check it.

### Acceptance
1. Both named tests pass when each step they wait for takes 30 seconds longer than usual.
2. Every other verification test that limits how long real work may take passes with the same delay.
