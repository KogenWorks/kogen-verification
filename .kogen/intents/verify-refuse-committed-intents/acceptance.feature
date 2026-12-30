Feature: Refuse committed intent paths in Verify
  This feature verifies that Verify refuses candidate commits and staged index changes that add or modify paths under .kogen/intents/, names each offending path, and continues to pass when only non-intent files change alongside untouched historical .kogen/intents/ files.

  Scenario: Verify rejects a candidate commit that adds an intent path
    When verify-refuse-committed-intents: I run Verify on mode "add-intent"
    Then verify-refuse-committed-intents: Verify fails and reports ".kogen/intents/new/intent.md"

  Scenario: Verify rejects a candidate commit that modifies an intent path
    When verify-refuse-committed-intents: I run Verify on mode "modify-intent"
    Then verify-refuse-committed-intents: Verify fails and reports ".kogen/intents/old/intent.md"

  Scenario: Verify rejects a staged-only intent path
    When verify-refuse-committed-intents: I run Verify on mode "staged-only-intent"
    Then verify-refuse-committed-intents: Verify fails and reports ".kogen/intents/staged-only/intent.md"

  Scenario: Verify passes when only non-intent files change alongside historical intent files
    When verify-refuse-committed-intents: I run Verify on mode "clean-with-historical"
    Then verify-refuse-committed-intents: Verify passes
