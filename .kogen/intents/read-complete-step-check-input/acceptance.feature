Feature: Read the complete step check input
  This feature runs RunStepScript with real Node and Cucumber, offline, and
  delivers the input packet to Node through a nonblocking pipe, whole or split
  inside a multibyte character.

  Scenario: Read a whole packet
    Given read-complete-step-check-input: a step file with source
      """javascript
      const { Given } = require('@cucumber/cucumber');
      Given('résumé ✓ step', function () {});
      """
    And read-complete-step-check-input: the step texts
      """json
      ["résumé ✓ step", "unmatched ✓ phrase"]
      """
    And read-complete-step-check-input: the packet is delivered whole
    Then read-complete-step-check-input: RunStepScript returns loaded true and one result
      """json
      {"loads":[{"file":"candidate.js","error":""}],"defs":[{"file":"candidate.js","pattern":"résumé ✓ step","used":true}],"steps":[{"text":"résumé ✓ step","count":1},{"text":"unmatched ✓ phrase","count":0}]}
      """

  Scenario: Read a packet split inside a multibyte character
    Given read-complete-step-check-input: a step file with source
      """javascript
      const { Given } = require('@cucumber/cucumber');
      Given('résumé ✓ step', function () {});
      """
    And read-complete-step-check-input: the step texts
      """json
      ["résumé ✓ step", "unmatched ✓ phrase"]
      """
    And read-complete-step-check-input: the packet is delivered split
    Then read-complete-step-check-input: RunStepScript returns loaded true and one result
      """json
      {"loads":[{"file":"candidate.js","error":""}],"defs":[{"file":"candidate.js","pattern":"résumé ✓ step","used":true}],"steps":[{"text":"résumé ✓ step","count":1},{"text":"unmatched ✓ phrase","count":0}]}
      """

  Scenario: Keep a broken step file in a whole packet
    Given read-complete-step-check-input: a step file with source
      """javascript
      const { Given } = require('@cucumber/cucumber');
      Given('résumé ✓ step', function () {});
      throw new Error('broken on load');
      """
    And read-complete-step-check-input: the step texts
      """json
      ["résumé ✓ step", "unmatched ✓ phrase"]
      """
    And read-complete-step-check-input: the packet is delivered whole
    Then read-complete-step-check-input: RunStepScript returns loaded true and one result
      """json
      {"loads":[{"file":"candidate.js","error":"Error: broken on load"}],"defs":[{"file":"candidate.js","pattern":"résumé ✓ step","used":true}],"steps":[{"text":"résumé ✓ step","count":1},{"text":"unmatched ✓ phrase","count":0}]}
      """

  Scenario: Keep a broken step file in a split packet
    Given read-complete-step-check-input: a step file with source
      """javascript
      const { Given } = require('@cucumber/cucumber');
      Given('résumé ✓ step', function () {});
      throw new Error('broken on load');
      """
    And read-complete-step-check-input: the step texts
      """json
      ["résumé ✓ step", "unmatched ✓ phrase"]
      """
    And read-complete-step-check-input: the packet is delivered split
    Then read-complete-step-check-input: RunStepScript returns loaded true and one result
      """json
      {"loads":[{"file":"candidate.js","error":"Error: broken on load"}],"defs":[{"file":"candidate.js","pattern":"résumé ✓ step","used":true}],"steps":[{"text":"résumé ✓ step","count":1},{"text":"unmatched ✓ phrase","count":0}]}
      """

  Scenario: Report a malformed packet
    Given read-complete-step-check-input: a step file with source
      """javascript
      const { Given } = require('@cucumber/cucumber');
      Given('résumé ✓ step', function () {});
      """
    And read-complete-step-check-input: the step texts
      """json
      ["résumé ✓ step"]
      """
    And read-complete-step-check-input: the packet is delivered malformed
    Then read-complete-step-check-input: RunStepScript returns loaded false with a load error for the step file

  Scenario: Observe the cancellation of the caller
    Given read-complete-step-check-input: a step file with source
      """javascript
      const { Given } = require('@cucumber/cucumber');
      Given('résumé ✓ step', function () {});
      """
    And read-complete-step-check-input: the step texts
      """json
      ["résumé ✓ step"]
      """
    And read-complete-step-check-input: the packet is never completed
    Then read-complete-step-check-input: RunStepScript returns the cancellation of the caller
