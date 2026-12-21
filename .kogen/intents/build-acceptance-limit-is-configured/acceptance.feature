Feature: Configure build acceptance run timeout
  This feature verifies that Build verification reads the acceptance wall-time limit from Input.Config.Acceptance, defaults to 30 minutes via buildAcceptanceDeadline when unset, replaces the default when an explicit duration is set, removes the limit when set to none, and names the limit source in timeout feedback.

  Scenario: Default build acceptance limit is 30 minutes when unset
    When build-acceptance-limit-is-configured: the uncontracted build acceptance deadline is read
    Then build-acceptance-limit-is-configured: the build acceptance deadline is 30 minutes

  Scenario: Explicit acceptance.timeout bounds Verify and names the setting in feedback
    When build-acceptance-limit-is-configured: Verify runs with an explicit 300 ms acceptance timeout and an acceptance command that copies a partial report for failed scenario "Cards section" with message "card count mismatch" and sleeps
    Then build-acceptance-limit-is-configured: Verify finishes in under 10 seconds without a runner error and Failing is "acceptance"
    And build-acceptance-limit-is-configured: the pass feedback contains "limit 300ms, from acceptance.timeout", "Cards section", and "card count mismatch"

  Scenario: Unset acceptance.timeout uses buildAcceptanceDeadline and names the default in feedback
    When build-acceptance-limit-is-configured: Verify runs with buildAcceptanceDeadline contracted to 300 ms, no explicit timeout setting, and a sleeping acceptance command
    Then build-acceptance-limit-is-configured: Verify finishes in under 10 seconds without a runner error and Failing is "acceptance"
    And build-acceptance-limit-is-configured: the pass feedback contains "the default" and "set acceptance.timeout in .kogen/project.yaml"

  Scenario: Explicit acceptance.timeout of none removes the limit
    When build-acceptance-limit-is-configured: Verify runs with buildAcceptanceDeadline contracted to 300 ms, an explicit timeout of none, and an acceptance command that sleeps 2 seconds before writing a passing report
    Then build-acceptance-limit-is-configured: Verify succeeds with a green pass

  Scenario: Explicit acceptance.timeout replaces the default
    When build-acceptance-limit-is-configured: Verify runs with buildAcceptanceDeadline contracted to 300 ms, an explicit 5 second timeout, and an acceptance command that sleeps 1 second before writing a passing report
    Then build-acceptance-limit-is-configured: Verify succeeds with a green pass
