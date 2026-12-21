Feature: Keep acceptance screen captures in run custody
  This feature verifies that the acceptance runner sets KOGEN_CAPTURE_DIR to a fresh empty directory outside the checkout next to KOGEN_ACCEPTANCE_REPORT, keeps regular PNG files left directly in it in per-run private custody with name, sha256, byte size and candidate tree identity in the acceptance record, lists non-PNG and subdirectory files as ignored with a reason without keeping them, isolates runs across changed trees, and adds no capture field when no capture is saved.

  Scenario: Regular PNG capture is kept in custody with hash, size and candidate tree
    When acceptance-keeps-screen-captures: Verify runs with an acceptance step that writes valid PNG "shot.png" into KOGEN_CAPTURE_DIR
    Then acceptance-keeps-screen-captures: the acceptance pass succeeds
    And acceptance-keeps-screen-captures: the acceptance record lists "shot.png" with its sha256, byte size and the run's candidate tree identity
    And acceptance-keeps-screen-captures: the bytes of "shot.png" are kept in custody outside the checkout

  Scenario: Non-PNG and subdirectory files are listed as ignored and not kept
    When acceptance-keeps-screen-captures: Verify runs with an acceptance step that writes "notes.txt" and "sub/nested.png" into KOGEN_CAPTURE_DIR
    Then acceptance-keeps-screen-captures: the acceptance pass succeeds
    And acceptance-keeps-screen-captures: the acceptance record lists "notes.txt" as ignored with a reason and not kept in custody
    And acceptance-keeps-screen-captures: the acceptance record lists "sub/nested.png" as ignored with a reason and not kept in custody

  Scenario: Second run on a changed tree does not reuse earlier captures
    When acceptance-keeps-screen-captures: Verify runs once writing "shot.png" and then runs again on a changed tree writing nothing
    Then acceptance-keeps-screen-captures: the second run's acceptance record lists no capture
    And acceptance-keeps-screen-captures: the first run's record and kept "shot.png" remain unchanged

  Scenario: Run ignoring KOGEN_CAPTURE_DIR produces a record with no capture field
    When acceptance-keeps-screen-captures: Verify runs with an acceptance step that ignores KOGEN_CAPTURE_DIR
    Then acceptance-keeps-screen-captures: the acceptance pass succeeds
    And acceptance-keeps-screen-captures: the acceptance record has no capture field

  Scenario: KOGEN_CAPTURE_DIR is a fresh empty directory outside the checkout next to KOGEN_ACCEPTANCE_REPORT
    When acceptance-keeps-screen-captures: Verify runs with an acceptance step that records KOGEN_CAPTURE_DIR and KOGEN_ACCEPTANCE_REPORT
    Then acceptance-keeps-screen-captures: the acceptance pass succeeds
    And acceptance-keeps-screen-captures: KOGEN_CAPTURE_DIR is an empty directory next to KOGEN_ACCEPTANCE_REPORT and outside the checkout
