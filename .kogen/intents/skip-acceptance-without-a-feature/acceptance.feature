Feature: Skip acceptance on scenarioless whole passes
  This feature verifies that a whole verification pass with Scenarioless set skips the Intent's acceptance command and acceptance suite coverage, records passed zero-scenario acceptance and scenarioless on the pass record, omits the acceptance part from the checks line, and keeps all other verification items and non-scenarioless behavior unchanged.

  Scenario: Scenarioless whole pass skips acceptance and runs the other verification items
    Given skip-acceptance-without-a-feature: a repository without an Intent acceptance feature and with fixers, setup, a maintained model, a maintained feature, a check and a maintained specification
    When skip-acceptance-without-a-feature: a whole verification pass runs with Scenarioless set
    Then skip-acceptance-without-a-feature: the pass is green without running the acceptance command
    And skip-acceptance-without-a-feature: acceptance is recorded as passed with zero scenarios
    And skip-acceptance-without-a-feature: the pass record carries scenarioless and round-trips through JSON
    And skip-acceptance-without-a-feature: the checks line is "model not applicable, lint passed"
    And skip-acceptance-without-a-feature: fixers, setup, maintained model, maintained feature, configured checks and maintained specification ran as before

  Scenario: Scenarioless whole pass skips acceptance suite coverage without panicking
    Given skip-acceptance-without-a-feature: a repository with an acceptance suite requiring full coverage and an uncovered feature
    When skip-acceptance-without-a-feature: a whole verification pass runs with Scenarioless set and the acceptance suite configured
    Then skip-acceptance-without-a-feature: the pass completes without panicking
    And skip-acceptance-without-a-feature: the pass is green with acceptance suite coverage skipped

  Scenario: Non-scenarioless pass keeps acceptance execution, pass record, and checks line unchanged
    Given skip-acceptance-without-a-feature: a repository with an acceptance feature and an acceptance suite
    When skip-acceptance-without-a-feature: a whole verification pass runs without Scenarioless set
    Then skip-acceptance-without-a-feature: the acceptance command runs
    And skip-acceptance-without-a-feature: the pass record omits scenarioless
    And skip-acceptance-without-a-feature: the zero-scenario non-scenarioless checks line is "acceptance 0/0, model not applicable, lint passed"
