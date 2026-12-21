Feature: Bound build acceptance runs with a deadline
  This feature verifies that Build verification bounds the acceptance command with buildAcceptanceDeadline (20 minutes by default), stops its process group when the limit passes, and returns a failed acceptance pass with scenario, failure, and output feedback instead of a runner error.

  Scenario: Default build acceptance deadline is 20 minutes
    When bound-build-acceptance-run: the uncontracted build acceptance deadline is read
    Then bound-build-acceptance-run: the build acceptance deadline is 20 minutes

  Scenario: Timed-out build acceptance fails the pass with scenario and failure feedback and stops child processes
    When bound-build-acceptance-run: Verify runs with a 300 ms deadline and an acceptance command that records a child pid, writes a report ending in failed scenario "Cards section" with message "card count mismatch", and sleeps
    Then bound-build-acceptance-run: Verify finishes in under 10 seconds without a runner error and Failing is "acceptance"
    And bound-build-acceptance-run: the pass feedback contains "acceptance timed out", "Cards section", and "card count mismatch"
    And bound-build-acceptance-run: the recorded child process is no longer alive

  Scenario: Silent timed-out build acceptance reports no output
    When bound-build-acceptance-run: Verify runs with a 300 ms deadline and a silent acceptance command that sleeps without writing a report
    Then bound-build-acceptance-run: Verify finishes in under 10 seconds without a runner error and Failing is "acceptance"
    And bound-build-acceptance-run: the pass feedback contains "acceptance timed out" and "wrote no output"

  Scenario: Timely build acceptance is accounted as before
    When bound-build-acceptance-run: Verify runs with a 5000 ms deadline and a passing acceptance command
    Then bound-build-acceptance-run: Verify succeeds with a green pass
