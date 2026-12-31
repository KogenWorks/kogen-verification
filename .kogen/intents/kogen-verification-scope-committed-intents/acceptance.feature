# model: none — stateless filter over the added or modified paths of one Verify pass
Feature: Scope committed intent path refusal in Verify

  # Acceptance 1
  Scenario Outline: Verify keeps refusing intent paths that are not part of the Build
    When kogen-verification-scope-committed-intents: I run Verify on "<checkout>"
    Then kogen-verification-scope-committed-intents: Verify refuses exactly "<path>"

    Examples:
      | checkout                     | path                                 |
      | committed addition           | .kogen/intents/new/intent.md         |
      | committed modification       | .kogen/intents/old/intent.md         |
      | staged only addition         | .kogen/intents/staged-only/intent.md |
      | another intent while building | .kogen/intents/own-other/intent.md  |

  Scenario: Verify keeps passing beside an untouched historical intent
    When kogen-verification-scope-committed-intents: I run Verify on "clean change"
    Then kogen-verification-scope-committed-intents: Verify passes

  # Acceptance 2
  # `go build ./...`, `go vet ./...` and `sh test/suite.sh` of kogen main are not run here: they need
  # a kogen checkout and its dependencies outside this repository. These scenarios drive the Verify
  # calls of a kogen Build that the suite depends on.
  Scenario Outline: Verify passes the intent files a Build intentionally stages or commits
    When kogen-verification-scope-committed-intents: I run Verify on "<checkout>"
    Then kogen-verification-scope-committed-intents: Verify passes

    Examples:
      | checkout                                   |
      | the built intent committed                 |
      | the built intent staged                    |
      | the built intent uncommitted               |
      | an excluded intent staged by the caller    |
