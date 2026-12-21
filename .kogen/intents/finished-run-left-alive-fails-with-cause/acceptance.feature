Feature: Fail acceptance when a finished run stays alive
  This feature verifies that when Verification ends a lingering acceptance command after acceptanceExitGrace, the acceptance pass fails with the fixed left-alive cause line before any scenario failure from the report, approval attempts record the acceptance step as failed rather than passed or timed_out, and the process-group stop and acceptance_report_complete event remain intact.

  Scenario: Passing acceptance command left alive after testRunFinished fails with cause
    When finished-run-left-alive-fails-with-cause: Verify runs with a 200 ms grace and a passing acceptance command ending in testRunFinished that records a child pid and sleeps
    Then finished-run-left-alive-fails-with-cause: Verify returns without a runner error and Failing is "acceptance"
    And finished-run-left-alive-fails-with-cause: the pass feedback contains "acceptance command did not exit after its run finished: something it started is still open (a connection, a child process or a timer); close it in the step files or the driver"
    And finished-run-left-alive-fails-with-cause: the recorded child process is no longer alive
    And finished-run-left-alive-fails-with-cause: the run log holds 1 "acceptance_report_complete" event with grace_ms 200

  Scenario: Failing acceptance command left alive after testRunFinished reports the cause before the scenario failure
    When finished-run-left-alive-fails-with-cause: Verify runs with a 200 ms grace and a failing acceptance command for scenario "Cards section" ending in testRunFinished that sleeps
    Then finished-run-left-alive-fails-with-cause: Verify returns without a runner error and Failing is "acceptance"
    And finished-run-left-alive-fails-with-cause: the pass feedback contains "acceptance command did not exit after its run finished: something it started is still open (a connection, a child process or a timer); close it in the step files or the driver" before "Cards section" and does not contain "acceptance timed out"

  Scenario: Approval attempt records a failed acceptance step when stopped after testRunFinished
    When finished-run-left-alive-fails-with-cause: Verify runs under an Attempt with a 5000 ms step bound, a 200 ms grace, and a passing acceptance command ending in testRunFinished that sleeps
    Then finished-run-left-alive-fails-with-cause: the attempt records the acceptance step as "failed" with timed_out false
