Feature: Living specification checked by every build
  This feature verifies that kogen-verification provides a living behavioral specification under spec/ and runs it on every build via .kogen/project.yaml.

  Scenario: Executable living spec script runs all 21 scenarios
    Given living-spec-checked-by-every-build: the repository checkout is ready
    Then living-spec-checked-by-every-build: the living spec script "spec/check.sh" is executable, the three feature files hold 21 scenarios, and running it succeeds

  Scenario: Living spec README explains why no separate Quint model runs
    Given living-spec-checked-by-every-build: the repository checkout is ready
    Then living-spec-checked-by-every-build: "spec/README.md" documents why no separate Quint model is run

  Scenario: Living spec prose topic files exist
    Given living-spec-checked-by-every-build: the repository checkout is ready
    Then living-spec-checked-by-every-build: the three prose topic files exist under "spec/prose/"

  Scenario: Native Go spec runner is formatted and passes go vet
    Given living-spec-checked-by-every-build: the repository checkout is ready
    Then living-spec-checked-by-every-build: "spec/spec_test.go" exists, is gofmt-formatted, and passes go vet

  Scenario: Project configuration registers the spec check
    Given living-spec-checked-by-every-build: the repository checkout is ready
    Then living-spec-checked-by-every-build: ".kogen/project.yaml" registers the "spec" check running "sh spec/check.sh"
