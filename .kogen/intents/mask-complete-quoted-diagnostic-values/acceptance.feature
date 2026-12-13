Feature: Quoted secret values are masked whole

  This feature covers how the diagnostic redactor masks double-quoted secret values that contain escaped quotes.

  Scenario: An escaped quote in a JSON-style field belongs to the value
    Given mask-complete-quoted-diagnostic-values: the diagnostic text
      """
      {"client_secret": "abc\"fixtureTail", "ok": 1}
      """
    When mask-complete-quoted-diagnostic-values: it is redacted with an empty environment and no home directory
    Then mask-complete-quoted-diagnostic-values: the redacted text is exactly:
      """
      {"client_secret": [REDACTED], "ok": 1}
      """

  Scenario: An escaped quote in a long option value belongs to the value
    Given mask-complete-quoted-diagnostic-values: the diagnostic text
      """
      tool --token "abc\"fixtureTail" next
      """
    When mask-complete-quoted-diagnostic-values: it is redacted with an empty environment and no home directory
    Then mask-complete-quoted-diagnostic-values: the redacted text is exactly:
      """
      tool --token [REDACTED] next
      """

  Scenario: A missing closing quote at end of input masks the whole value
    Given mask-complete-quoted-diagnostic-values: the diagnostic text
      """
      password="abc\"fixtureTail
      """
    When mask-complete-quoted-diagnostic-values: it is redacted with an empty environment and no home directory
    Then mask-complete-quoted-diagnostic-values: the redacted text is exactly:
      """
      password=[REDACTED]
      """

  Scenario: An odd run of backslashes before a quote escapes it
    Given mask-complete-quoted-diagnostic-values: the diagnostic text
      """
      password="abc\\\"fixtureTail" next
      """
    When mask-complete-quoted-diagnostic-values: it is redacted with an empty environment and no home directory
    Then mask-complete-quoted-diagnostic-values: the redacted text is exactly:
      """
      password=[REDACTED] next
      """

  Scenario: An even run of backslashes before a quote lets it close
    Given mask-complete-quoted-diagnostic-values: the diagnostic text
      """
      password="abc\\" next fixtureTail
      """
    When mask-complete-quoted-diagnostic-values: it is redacted with an empty environment and no home directory
    Then mask-complete-quoted-diagnostic-values: the redacted text is exactly:
      """
      password=[REDACTED] next fixtureTail
      """

  Scenario: Ordinary values keep their spacing and trailing text
    Given mask-complete-quoted-diagnostic-values: the diagnostic text
      """
      api_key='abc"d' note="plain" name: bare  password:   hunter2  tail
      """
    When mask-complete-quoted-diagnostic-values: it is redacted with an empty environment and no home directory
    Then mask-complete-quoted-diagnostic-values: the redacted text is exactly:
      """
      api_key=[REDACTED] note="plain" name: bare  password:   [REDACTED]  tail
      """
