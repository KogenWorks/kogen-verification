Feature: Acceptance accounting and diagnostics

  Scenario: Cucumber Messages accounting catches missing, duplicate, unexpected, hook, exit, and binding problems
    Given a feature with an expanded outline and a regular scenario
    When Account checks a clean report matching every expected scenario
    Then accounting reports 0 problems and 3 passed scenarios
    When Account checks reports with missing, duplicate, unexpected, incomplete, nonzero-exit, failed-hook, and undefined-step faults
    Then every accounting fault produces a problem
    And the undefined step stays recorded in BindingProblems despite a prior failure

  Scenario: Acceptance screen captures keep only top-level valid PNG files in private custody
    Given a verification repository with one passing acceptance scenario
    When RunAcceptance runs a command writing valid PNG, invalid PNG, text file, symlink, and nested PNG into KOGEN_CAPTURE_DIR
    Then Captures.Kept contains only the valid PNG with matching SHA256 and size inside custody outside the checkout
    And Captures.Ignored records the invalid PNG, text file, symlink, and nested PNG

  Scenario: Secret redactor masks env secrets, credentials, headers, and labeled values while leaving short values alone
    Given a Redactor with 8-byte env secrets, a 7-byte env value, and a saved credential file
    When Redact processes text containing those secrets, an Authorization header, a Bearer token, a labeled secret assignment, a secret option, and invalid UTF-8
    Then the 8-byte env secrets, credential secrets, Authorization value, Bearer token, labeled assignment, and secret option are masked as "[REDACTED]"
    And the short env value and short credential value stay unmasked
    And invalid UTF-8 becomes U+FFFD

  Scenario: Environment failure classification detects infra lines and ignores test-body noise
    Given check results for Go timeout panic, disk quota, memory exhaustion, DNS failure, shell/dash/env/launcher not found, multi-line failure, zero exit, and indented failure inside a Go test
    When EnvFailure classifies each result
    Then every real infrastructure failure is detected and the first matching line wins
    And the zero-status check and non-timeout indented test failure return no match
    And an unindented Go timeout panic inside a test block is still detected

  Scenario: Named-test and runner-observer diagnostics identify unwired tests and exempt negative tests
    Given Cucumber reports for missing and skipped named Go tests, a quoted -run without Go output, passing Minitest and ExUnit summaries, an invalidated ExUnit summary, a literal regex filter, and negative tests expecting failure
    When Account analyzes each report
    Then missing Go tests populate Unwritten and feedback while skipped tests append diagnostics without Unwritten
    And the quoted -run without Go output produces no Unwritten entry or appended diagnostic
    And the passing Minitest, passing ExUnit, invalidated ExUnit, and literal regex filter set RunnerObserver
    And the negative tests expecting failure leave RunnerObserver empty

  Scenario: Repair feedback groups identical failures, masks secrets, and enforces the 16 KiB bound
    Given a red pass with repeated identical scenario failures, a secret-bearing check output, a not_run check, and oversized output
    When Pass.Feedback renders the message
    Then identical failures are grouped into one entry
    And the secret is masked and the not_run notice is present
    And the rendered feedback is at most 16384 bytes and ends with a left-out notice

  Scenario: Acceptance suite coverage tracks executed features across acceptance and check reports
    Given a verification repository with two suite features "suite/a.feature" and "suite/b.feature"
    When a pass executes "suite/a.feature" via check report with RequireFullCoverage true
    Then the pass is not green and UncoveredAcceptance is "suite/b.feature"
    When a pass executes both suite features via acceptance and check report with RequireFullCoverage true
    Then the pass is green and UncoveredAcceptance is empty
