Feature: Redaction leaves short values alone

  This feature covers which environment and saved login values the diagnostic redactor takes for secrets.

  Scenario: A short environment value is not a known secret
    Given redaction-leaves-short-values-alone: the environment entry "KEYTIMEOUT=1"
    And redaction-leaves-short-values-alone: no home directory
    When redaction-leaves-short-values-alone: redacting "exit 17 with all scenarios passed"
    Then redaction-leaves-short-values-alone: the result is "exit 17 with all scenarios passed"

  Scenario: The minimum length is 8 bytes
    Given redaction-leaves-short-values-alone: the environment entry "A_TOKEN=abcdefg"
    And redaction-leaves-short-values-alone: the environment entry "B_TOKEN=hijklmno"
    And redaction-leaves-short-values-alone: no home directory
    When redaction-leaves-short-values-alone: redacting "abcdefg hijklmno"
    Then redaction-leaves-short-values-alone: the result is "abcdefg [REDACTED]"

  Scenario: A short saved login value is not a known secret
    Given redaction-leaves-short-values-alone: a saved login file holding auth_mode "oauth" and api_key "made-up-long-value"
    When redaction-leaves-short-values-alone: redacting "the oauth scenario passed"
    Then redaction-leaves-short-values-alone: the result is "the oauth scenario passed"
    When redaction-leaves-short-values-alone: redacting "made-up-long-value"
    Then redaction-leaves-short-values-alone: the result is "[REDACTED]"
