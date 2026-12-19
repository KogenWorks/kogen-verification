Feature: EnvFailure reports a tool missing behind env as an environment failure
  This feature checks that Linux and macOS env missing-command lines are reported as environment failures while failing Go test logs and zero-status results are not.

  Scenario: Both forms of the env line are environment failures
    When env-missing-command-is-environment-failure-v2: EnvFailure receives status 127 and output "env: 'cargo': No such file or directory"
    Then env-missing-command-is-environment-failure-v2: its environment failure is true with line "env: 'cargo': No such file or directory"
    When env-missing-command-is-environment-failure-v2: EnvFailure receives status 127 and output "env: quint: No such file or directory"
    Then env-missing-command-is-environment-failure-v2: its environment failure is true with line "env: quint: No such file or directory"

  Scenario: A padded env line is returned trimmed
    When env-missing-command-is-environment-failure-v2: EnvFailure receives status 127 and output "main.go:3:1: syntax error\ncompiling ./pkg\n  env: 'mise': No such file or directory  \n"
    Then env-missing-command-is-environment-failure-v2: its environment failure is true with line "env: 'mise': No such file or directory"

  Scenario: A test's own log and a zero status do not count
    When env-missing-command-is-environment-failure-v2: EnvFailure receives status 1 and output "--- FAIL: TestHelper (0.00s)\n    env: cargo: No such file or directory\nFAIL\n"
    Then env-missing-command-is-environment-failure-v2: its environment failure is false with line ""
    When env-missing-command-is-environment-failure-v2: EnvFailure receives status 0 and output "env: cargo: No such file or directory"
    Then env-missing-command-is-environment-failure-v2: its environment failure is false with line ""
    When env-missing-command-is-environment-failure-v2: EnvFailure receives status 127 and output "env: cargo: No such file or directory"
    Then env-missing-command-is-environment-failure-v2: its environment failure is true with line "env: cargo: No such file or directory"
