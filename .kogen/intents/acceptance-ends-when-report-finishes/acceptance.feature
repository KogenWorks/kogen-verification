Feature: End acceptance runs when report finishes
  This feature verifies that Verification watches KOGEN_ACCEPTANCE_REPORT for a complete testRunFinished record, stops a lingering acceptance process group after acceptanceExitGrace, logs acceptance_report_complete, fails the acceptance pass and attempt step with the left-alive cause while keeping scenario failures from the report, and does not stop runs whose report lacks testRunFinished or has a cut-off last line.

  Scenario: Default acceptance exit grace is 10 seconds
    When acceptance-ends-when-report-finishes: the uncontracted acceptance exit grace is read
    Then acceptance-ends-when-report-finishes: the acceptance exit grace is 10 seconds

  Scenario: Passing acceptance command that stays alive after testRunFinished ends after grace
    When acceptance-ends-when-report-finishes: Verify runs with a 200 ms grace and a passing acceptance command ending in testRunFinished that records a child pid and sleeps
    Then acceptance-ends-when-report-finishes: Verify finishes without a runner error and Failing is "acceptance"
    And acceptance-ends-when-report-finishes: the pass feedback contains "acceptance command did not exit after its run finished: something it started is still open (a connection, a child process or a timer); close it in the step files or the driver" and does not contain "acceptance timed out"
    And acceptance-ends-when-report-finishes: the recorded child process is no longer alive
    And acceptance-ends-when-report-finishes: the run log holds 1 "acceptance_report_complete" event with grace_ms 200

  Scenario: Failing acceptance command that stays alive after testRunFinished reports the scenario failure
    When acceptance-ends-when-report-finishes: Verify runs with a 200 ms grace and a failing acceptance command for scenario "Cards section" ending in testRunFinished that records a child pid and sleeps
    Then acceptance-ends-when-report-finishes: Verify finishes without a runner error and Failing is "acceptance"
    And acceptance-ends-when-report-finishes: the pass feedback contains "Cards section" and does not contain "acceptance timed out"
    And acceptance-ends-when-report-finishes: the recorded child process is no longer alive

  Scenario: Approval attempt records a failed acceptance step when stopped after testRunFinished
    When acceptance-ends-when-report-finishes: Verify runs under an Attempt with a 5000 ms step bound, a 200 ms grace, and a passing acceptance command ending in testRunFinished that sleeps
    Then acceptance-ends-when-report-finishes: the attempt records the acceptance step as "failed" rather than "timed_out"

  Scenario: Acceptance report without testRunFinished is not ended after grace
    When acceptance-ends-when-report-finishes: Verify runs with a 200 ms grace, a 3000 ms build acceptance deadline, and an acceptance command whose report has no testRunFinished and sleeps
    Then acceptance-ends-when-report-finishes: the pass feedback contains "acceptance timed out" and the run log holds no "acceptance_report_complete" event

  Scenario: Acceptance report with a cut-off last line is not ended after grace
    When acceptance-ends-when-report-finishes: Verify runs with a 200 ms grace, a 1500 ms build acceptance deadline, and an acceptance command whose report has a cut-off last line and sleeps
    Then acceptance-ends-when-report-finishes: the pass feedback contains "acceptance timed out" and the run log holds no "acceptance_report_complete" event
