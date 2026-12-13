Feature: EnvFailure recognizes an exhausted disk quota as a host failure
  This feature checks that a nonzero check result carrying a disk quota exceeded diagnostic is reported as a host failure with its whole line, in output order, and that look-alike text is not.

  Scenario: Go compiler quota failure keeps its whole line
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "# example.com/m\ncompile: writing output: write $WORK/b132/_pkg_.a: disk quota exceeded\nFAIL\texample.com/m [build failed]\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "compile: writing output: write $WORK/b132/_pkg_.a: disk quota exceeded"

  Scenario: Standalone diagnostic in any letter case
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "building\n  Disk Quota Exceeded  \n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "Disk Quota Exceeded"

  Scenario: Colon-suffixed diagnostic in capitals
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "cp: error writing out.bin: DISK QUOTA EXCEEDED\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "cp: error writing out.bin: DISK QUOTA EXCEEDED"

  Scenario: Bare EDQUOT
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "building\n  EDQUOT  \n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "EDQUOT"

  Scenario: npm code EDQUOT
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "npm ERR! code EDQUOT\nnpm ERR! A complete log of this run can be found in: /x/_logs/1.log\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "npm ERR! code EDQUOT"

  Scenario: Quota line before disk full
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "write /a: disk quota exceeded\nwrite /b: no space left on device\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "write /a: disk quota exceeded"

  Scenario: Disk full before quota line
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "write /b: no space left on device\nwrite /a: disk quota exceeded\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "write /b: no space left on device"

  Scenario: Timeout before quota line
    When classify-disk-quota-as-host-failure: EnvFailure receives status 2 and output "panic: test timed out after 1s\nwrite /a: disk quota exceeded\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "panic: test timed out after 1s"

  Scenario: Quota line before timeout
    When classify-disk-quota-as-host-failure: EnvFailure receives status 2 and output "write /a: disk quota exceeded\npanic: test timed out after 1s\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "write /a: disk quota exceeded"

  Scenario: Zero status
    When classify-disk-quota-as-host-failure: EnvFailure receives status 0 and output "write /a: disk quota exceeded\nEDQUOT\n"
    Then classify-disk-quota-as-host-failure: its environment failure is false with line ""

  Scenario: Quota text logged inside a failing test
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "--- FAIL: TestX (0.00s)\n    x_test.go:9: write /a: disk quota exceeded\nFAIL\n"
    Then classify-disk-quota-as-host-failure: its environment failure is false with line ""

  Scenario: Quota line after a failed test block
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "--- FAIL: TestX (0.00s)\n    x_test.go:9: write /a: disk quota exceeded\nFAIL\nwrite $WORK/b1/_pkg_.a: disk quota exceeded\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "write $WORK/b1/_pkg_.a: disk quota exceeded"

  Scenario: CRLF line endings
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "# example.com/m\r\nwrite /a: disk quota exceeded\r\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "write /a: disk quota exceeded"

  Scenario: Disk full still recognized
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "write /x: no space left on device\n"
    Then classify-disk-quota-as-host-failure: its environment failure is true with line "write /x: no space left on device"

  Scenario: Longer code EDQUOTED
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "EDQUOTED\nnpm ERR! code EDQUOTED\n"
    Then classify-disk-quota-as-host-failure: its environment failure is false with line ""

  Scenario: User quota
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "user quota exceeded\n"
    Then classify-disk-quota-as-host-failure: its environment failure is false with line ""

  Scenario: Prose containing the phrase
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "expected disk quota exceeded in text\n"
    Then classify-disk-quota-as-host-failure: its environment failure is false with line ""

  Scenario: Prose ending with the phrase
    When classify-disk-quota-as-host-failure: EnvFailure receives status 1 and output "expected disk quota exceeded\n"
    Then classify-disk-quota-as-host-failure: its environment failure is false with line ""
