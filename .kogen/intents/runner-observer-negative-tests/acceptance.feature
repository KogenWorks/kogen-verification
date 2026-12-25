Feature: Exempt negative tests from passing-run runner observer refusals
  This feature checks the runner-observer result that verify.Account attaches to failed steps whose messages contain passing ExUnit or Minitest summaries, invalidated ExUnit runs, or zero-run anchored literal Minitest name filters.

  Scenario: Passing ExUnit summaries with expected-failure headers are exempt
    When runner-observer-negative-tests: steps fail with these messages:
      | message |
      | AssertionError: guard did not fail\nFinished in 0.1 seconds\n9 tests, 0 failures\n |
      | AssertionError: check doesn't fail\n9 tests, 0 failures\n |
      | command FAILED TO FAIL\n9 tests, 0 failures\n |
      | \n\nExpected a test to fail\nFinished in 0.1 seconds\n9 tests, 0 failures\n |
      | expected guard failure, got exit 0\n9 tests, 0 failures\n |
      | expected failure:\n9 tests, 0 failures\n |
      | Expected failure\n9 tests, 0 failures\n |
      | Expected non-zero exit\n9 tests, 0 failures\n |
      | Expected exit code != 0\n9 tests, 0 failures\n |
      | Expected status !== 0\n9 tests, 0 failures\n |
      | Expected exit status 1\n9 tests, 0 failures\n |
      | Suite must fail\n9 tests, 0 failures\n |
      | Check should have failed\n9 tests, 0 failures\n |
      | Command should exit non-zero\n9 tests, 0 failures\n |
      | Guard must not pass\n9 tests, 0 failures\n |
      | Test unexpectedly passed\n9 tests, 0 failures\n |
      | Guard passed unexpectedly\n9 tests, 0 failures\n |
    Then runner-observer-negative-tests: every runner-observer result is empty

  Scenario: Passing Minitest summaries with expected-failure headers are exempt
    When runner-observer-negative-tests: steps fail with these messages:
      | message |
      | AssertionError: guard didn't fail\nRun options: --seed 1\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
      | test does not fail\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
      | Expected command to fail\n2 tests, 4 assertions, 0 failures, 0 errors, 0 skips\n |
      | expected non-zero status\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
      | expected exit != 0\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
      | expected exit code 2\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
      | test should not pass\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
      | suite passed unexpectedly\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
    Then runner-observer-negative-tests: every runner-observer result is empty

  Scenario: Broken positive observers and non-exempt wordings stay refused
    When runner-observer-negative-tests: steps fail with these messages:
      | message |
      | Required test; exit 0\nFinished in 0.1 seconds\n9 tests, 0 failures\n |
      | Expected failure count 2, got 0\n9 tests, 0 failures\n |
      | Expected non-zero number of tests\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
      | Expected HTTP status 200\n9 tests, 0 failures\n |
      | Expected status 404\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
      | Expected failing test should now pass\n9 tests, 0 failures\n |
      | AssertionError: 0 !== 0\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
    Then runner-observer-negative-tests: every runner-observer result reports a passing run

  Scenario: Exempt wording only in later lines does not exempt a passing run
    When runner-observer-negative-tests: steps fail with these messages:
      | message |
      | Required test; exit 0\nAssertionError: guard did not fail\nFinished in 0.1 seconds\n9 tests, 0 failures\n |
      | Output mismatch\nExpected non-zero exit\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n |
    Then runner-observer-negative-tests: every runner-observer result reports a passing run

  Scenario: Invalidated ExUnit runs and zero-run anchored Minitest filters are never exempt
    When runner-observer-negative-tests: steps fail with these messages:
      | message |
      | Expected test to fail\nFinished in 0.1 seconds\n5 tests, 0 failures, 3 invalid\n |
      | Expected non-zero exit\nRun options: -n "^test_a$" --seed 4242\n0 runs, 0 assertions, 0 failures, 0 errors, 0 skips\n |
    Then runner-observer-negative-tests: the runner-observer result for message 1 reports "invalidated 3 tests"
    And runner-observer-negative-tests: the runner-observer result for message 2 reports "matched as a literal test name"
