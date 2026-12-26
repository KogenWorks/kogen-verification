Feature: The gate matches run selectors as Go does
  This feature stops the gate from reporting a test that did run.

  Scenario: A selector name is matched as Go matches it
    The outcomes, by case number of the probe:
    1. a name that a ran test matches without anchors is not reported;
    2. the same name anchored at both ends did not run;
    3. anchors around a group hold for each alternative, so only the unmatched one did not run;
    4. of two unanchored alternatives only the unmatched one did not run;
    5. a name given as a step argument stays exact and did not run;
    6. a name whose only matching test was skipped is reported as skipped and is not unwritten.
    Then named-test-gate-run-prefix: the selector probe passes in package verify
