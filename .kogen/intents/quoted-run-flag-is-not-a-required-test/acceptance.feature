Feature: Quoted run flags are not required tests
  This feature checks which run flags in the message of a failed step make a test required.
  No step here has an argument that names a test unless its sentence says so.

  Scenario: A quoted line with a run flag requires no test
    Then quoted-run-flag-is-not-a-required-test: a failed step with this message has no feedback block and no unwritten test
      """
      expected the line "To check one tree, run go test ./orchard -run TestPear -count=1" exactly once
      """

  Scenario: A quoted document with alternative tests requires none
    Then quoted-run-flag-is-not-a-required-test: a failed step with this message has no feedback block and no unwritten test
      """
      expected the document:
      # Orchard guide
      FAIL means a tree needs care.
      ok to prune in winter.
      To check one tree, run go test ./orchard -run 'TestPear|TestPlum' -count=1
      FAIL
      """

  Scenario: Only Go test output makes a flagged test required
    Then quoted-run-flag-is-not-a-required-test: a failed step with this message reports only the unwritten test "TestPear: did not run (the failure shows no run of it)"
      """
      go test ./orchard -run TestPear -count=1
      ok  	example.com/farm/orchard	0.012s
      """
    And quoted-run-flag-is-not-a-required-test: a failed step with this message reports only the unwritten test "TestPear: did not run (the failure shows no run of it)"
      """
      go test ./orchard -run TestPear -count=1
      FAIL	orchard [build failed]
      """
    And quoted-run-flag-is-not-a-required-test: a failed step with this message reports only the unwritten test "TestPear: did not run (no run of it in the go test output)"
      """
      go test ./orchard -run TestPear -count=1
      === RUN   TestPlum
      --- PASS: TestPlum (0.00s)
      """
    And quoted-run-flag-is-not-a-required-test: a failed step with this message reports only the unwritten test "TestPear: did not run (no run of it in the go test output)"
      """
      go test ./orchard -run TestPear -count=1
      {"Action":"pass","Package":"example.com/farm/orchard","Test":"TestPlum"}
      """
    And quoted-run-flag-is-not-a-required-test: a failed step with this message reports only the unwritten test "TestPear: did not run (no tests to run)"
      """
      go test ./orchard -run TestPear -count=1
      testing: warning: no tests to run
      """
    And quoted-run-flag-is-not-a-required-test: a failed step with this message has no feedback block and no unwritten test
      """
      go test ./orchard -run TestPear -count=1
      """

  Scenario: A test named by a step argument is required as before
    Then quoted-run-flag-is-not-a-required-test: a failed step that names TestWanted with this message has no feedback block and no unwritten test
      """
      ok  	example.com/farm/orchard	0.012s
      """
    And quoted-run-flag-is-not-a-required-test: a failed step that names TestWanted with this message reports only the unwritten test "TestWanted: did not run (the failure shows no run of it)"
      """
      expected the line "To check one tree, run go test ./orchard -run TestPear -count=1" exactly once
      """
