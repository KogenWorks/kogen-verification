Feature: Verification passes and scheduling

  Scenario: Clean pass runs in scratch, stops on failure, and catches mutations
    Given a verification repository with one passing acceptance scenario
    When a verification pass runs with checks "ok-1", "fail-2", and "after-3"
    Then the pass is not green and failing is "fail-2"
    And the pass not_run list is "after-3"
    And the caller checkout has no marker written by checks
    When a verification pass runs with one check that mutates "app.txt"
    Then the pass is not green and moved contains "app.txt"

  Scenario: Scenarioless whole pass skips acceptance and runs checks
    Given a verification repository without an Intent feature file
    When a scenarioless verification pass runs with a failing acceptance command and passing check "lint"
    Then the pass is green and scenarioless is true
    And the pass acceptance has status 0 and 0 scenarios
    And the pass checks line omits "acceptance" and includes "lint"
    And the pass completes for the configured checks without scenarios

  Scenario: Stage pass runs only stage checks and fails whole completeness
    Given a verification repository with one passing acceptance scenario
    When a stage verification pass "m1" runs with setup, stage check "true", failing acceptance, and project check "project-check"
    Then the pass is green, ran setup, skipped acceptance, and executed check names are "stage-m1-1"
    And the pass does not complete for the whole project configuration
    When a green whole pass runs and then has tampered setup, scenarios, model, moved file, not_run, or missing check
    Then Pass.Complete rejects every tampered pass

  Scenario: Previously-red check pulls its dependency closure forward
    Given a verification repository with one passing acceptance scenario
    When a verification pass runs checks "a", "b", "c", "d" with "d" previously red depending transitively on "c" and "b"
    Then the pass is green
    And the pass pulled forward "d"
    And the pass execution order places "b", "c", "d" in order before "a"
    And the pass completes for the configured checks

  Scenario: Parallel group overlaps checks and cancels or retains later work on earlier failure
    Given a verification repository with one passing acceptance scenario
    When a verification pass runs parallel group "g" where "first" and "second" overlap and pass
    Then the pass is green and executed check names are "first, second"
    When a verification pass runs parallel group "g" where "first" fails while "second" is running or already finished
    Then the pass is not green and failing is "first"
    And the pass records "second" in cancelled when still running and in speculative when already finished
    And Pass.Complete rejects the cohort failure passes

  Scenario: Maintained spec tracking flags implementation edits without spec updates
    Given a verification repository with maintained spec "spec/app.md" and implementation "src/app.go"
    When no implementation path changes and a pass runs with RequireUpdate true
    Then the pass is green and specs_not_updated is false
    When "src/app.go" changes alone and a pass runs with RequireUpdate true
    Then the pass is not green and specs_not_updated is true
    And the pass failing list and feedback include the spec update notice
    When "spec/app.md" also changes and a pass runs with RequireUpdate true
    Then the pass is green and specs_not_updated is false

  Scenario: Fixer calls Intact after each fixer and stops immediately on a violation
    Given a verification repository with two fixers for earlier and last-fixer Intact checks
    When verify.Fix runs with an earlier Intact error and with a last-fixer Intact error
    Then verify.Fix returns the Intact error in both cases
    And the second fixer runs in order only when the first Intact check passes

  Scenario: Host Quint model cache reuses passed models across Builds and catches changes
    Given a verification repository with a stand-in Quint model and isolated host cache
    When two separate Builds verify the unchanged model and a third Build edits an imported model file
    Then the second Build reuses the host cache with zero Quint starts
    And the third Build runs Quint again on the changed import
