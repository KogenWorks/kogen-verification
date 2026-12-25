package verify

import "testing"

func TestRunnerObserver(t *testing.T) {
	t.Parallel()
	const (
		pass    = "1 runs, 7 assertions, 0 failures, 0 errors, 0 skips"
		passTst = "1 tests, 7 assertions, 0 failures, 0 errors, 0 skips"
		zero    = "0 runs, 0 assertions, 0 failures, 0 errors, 0 skips"
		passed  = "the step failed although the test runner reported a passing run: "
		literal = "is a regular expression that the runner matched as a literal test name, so nothing ran: "
	)
	for _, c := range []struct{ name, msg, want string }{
		{"runs wording", "Required test; exit 0\nRun options: -n test_a --seed 1\n\nFinished in 0.01s.\n" + pass + "\n", passed + pass},
		{"tests wording", "exit 0\n" + passTst + "\n", passed + passTst},
		{"last summary wins", "exit 0\n3 runs, 1 assertions, 1 failures, 0 errors, 0 skips\n" + pass, passed + pass},
		{"last summary wins with a failure", pass + "\n2 runs, 1 assertions, 1 failures, 0 errors, 0 skips", ""},
		{"line-anchored summary", "x\n" + pass + "\n", passed + pass},
		{"failure", "1 runs, 7 assertions, 1 failures, 0 errors, 0 skips", ""},
		{"error", "1 runs, 7 assertions, 0 failures, 1 errors, 0 skips", ""},
		{"skip", "1 runs, 7 assertions, 0 failures, 0 errors, 1 skips", ""},
		{"ExUnit passing", "Required test; exit 0\nFinished in 0.1 seconds\n12 tests, 0 failures\n", passed + "12 tests, 0 failures"},
		{"ExUnit invalid", "5 tests, 0 failures, 3 invalid", "the test runner invalidated 3 tests so they did not run: 5 tests, 0 failures, 3 invalid"},
		{"ExUnit last summary wins with singular failure", "7 tests, 1 failure\nRerun\n7 tests, 0 failures\n", passed + "7 tests, 0 failures"},
		{"ExUnit failing", "4 tests, 2 failures", ""},
		{"ExUnit skipped", "5 tests, 0 failures, 1 skipped", ""},
		{"ExUnit excluded", "5 tests, 0 failures, 1 excluded", ""},
		{"ExUnit zero tests", "0 tests, 0 failures", ""},
		{"no summary", "Error: command failed", ""},
		{"anchored -i, quoted", "Run options: -i \"^test_a$\" --seed 4242\n" + zero, "the name filter -i ^test_a$ " + literal + zero},
		{"anchored -n, quoted", "Run options: -n \"^test_a$\" --seed 4242\n" + zero, "the name filter -n ^test_a$ " + literal + zero},
		{"anchored -n, bare start", "Run options: -n ^test_a --seed 1\n" + zero, "the name filter -n ^test_a " + literal + zero},
		{"anchored --name=, bare end", "Run options: --name=test_a$ --seed 1\n" + zero, "the name filter --name test_a$ " + literal + zero},
		{"anchored --include", "Run options: --include \"^test_a$\"\n" + zero, "the name filter --include ^test_a$ " + literal + zero},
		{"first anchored filter wins", "Run options: -n test_plain -i \"^b$\" -n \"c$\"\n" + zero, "the name filter -i ^b$ " + literal + zero},
		{"plain name", "Run options: -n test_a --seed 1\n" + zero, ""},
		{"slash regular expression", "Run options: -n \"/^test_a$/\" --seed 1\n" + zero, ""},
		{"lone slash is a plain name", "Run options: -n / --seed 1\n" + zero, ""},
		{"filter outside the run options line", "bin/rails test -n ^test_a$\n" + zero, ""},
		{"option glued to another word", "Run options: --foo-n ^a$\n" + zero, ""},
	} {
		if got := runnerObserver(c.msg); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRunnerObserverNegativeTestsExemptAndBrokenPositiveRefused(t *testing.T) {
	t.Parallel()
	const (
		exunitPass   = "9 tests, 0 failures"
		minitestPass = "3 runs, 5 assertions, 0 failures, 0 errors, 0 skips"
		minitestTest = "2 tests, 4 assertions, 0 failures, 0 errors, 0 skips"
		minitestZero = "0 runs, 0 assertions, 0 failures, 0 errors, 0 skips"
		passed       = "the step failed although the test runner reported a passing run: "
		literal      = "is a regular expression that the runner matched as a literal test name, so nothing ran: "
	)
	for _, tc := range []struct{ name, msg, want string }{
		// Exempt ExUnit wordings
		{"ExUnit did not fail", "AssertionError: guard did not fail\nFinished in 0.1 seconds\n" + exunitPass + "\n", ""},
		{"ExUnit doesn't fail", "AssertionError: check doesn't fail\n" + exunitPass + "\n", ""},
		{"ExUnit failed to fail uppercase", "command FAILED TO FAIL\n" + exunitPass + "\n", ""},
		{"ExUnit leading blank lines expected a test to fail", "\n\nExpected a test to fail\nFinished in 0.1 seconds\n" + exunitPass + "\n", ""},
		{"ExUnit expected guard failure comma", "expected guard failure, got exit 0\n" + exunitPass + "\n", ""},
		{"ExUnit expected failure colon", "expected failure:\n" + exunitPass + "\n", ""},
		{"ExUnit expected failure eol", "Expected failure\n" + exunitPass + "\n", ""},
		{"ExUnit expected non-zero exit", "Expected non-zero exit\n" + exunitPass + "\n", ""},
		{"ExUnit expected a nonzero exit", "Expected a nonzero exit\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit code != 0", "Expected exit code != 0\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit != 0 without spaces", "Expected exit!=0\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit code !== 0 without spaces", "Expected exit code!==0\n" + exunitPass + "\n", ""},
		{"ExUnit expected status !== 0", "Expected status !== 0\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit status 1", "Expected exit status 1\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit code colon 1", "Expected exit code: 1\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit code equals 1", "Expected exit code = 1\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit code tight equals 2", "Expected exit code=2\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit status colon 2", "Expected exit status: 2\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit status strict equals 2", "Expected exit status === 2\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit to be 1", "Expected exit to be 1\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit of 1", "Expected exit of 1\n" + exunitPass + "\n", ""},
		{"ExUnit expected exit code 0 stays refused", "Expected exit code 0\n" + exunitPass + "\n", passed + exunitPass},
		{"ExUnit expected exit code colon 0 stays refused", "Expected exit code: 0\n" + exunitPass + "\n", passed + exunitPass},
		{"ExUnit must fail", "Suite must fail\n" + exunitPass + "\n", ""},
		{"ExUnit should have failed", "Check should have failed\n" + exunitPass + "\n", ""},
		{"ExUnit should exit non-zero", "Command should exit non-zero\n" + exunitPass + "\n", ""},
		{"ExUnit should exit nonzero", "Command should exit nonzero\n" + exunitPass + "\n", ""},
		{"ExUnit must not pass", "Guard must not pass\n" + exunitPass + "\n", ""},
		{"ExUnit unexpectedly passed", "Test unexpectedly passed\n" + exunitPass + "\n", ""},
		{"ExUnit passed unexpectedly", "Guard passed unexpectedly\n" + exunitPass + "\n", ""},
		// Exempt Minitest wordings
		{"Minitest didn't fail", "AssertionError: guard didn't fail\nRun options: --seed 1\n" + minitestPass + "\n", ""},
		{"Minitest does not fail", "test does not fail\n" + minitestPass + "\n", ""},
		{"Minitest expected command to fail", "Expected command to fail\n" + minitestTest + "\n", ""},
		{"Minitest expected non-zero status", "expected non-zero status\n" + minitestPass + "\n", ""},
		{"Minitest expected exit != 0", "expected exit != 0\n" + minitestPass + "\n", ""},
		{"Minitest expected exit code 2", "expected exit code 2\n" + minitestPass + "\n", ""},
		{"Minitest should not pass", "test should not pass\n" + minitestPass + "\n", ""},
		{"Minitest suite passed unexpectedly", "suite passed unexpectedly\n" + minitestPass + "\n", ""},
		// Refused broken positive observers and non-exempt wordings
		{"ExUnit broken positive", "Required test; exit 0\nFinished in 0.1 seconds\n" + exunitPass + "\n", passed + exunitPass},
		{"ExUnit expected failure count", "Expected failure count 2, got 0\n" + exunitPass + "\n", passed + exunitPass},
		{"Minitest expected non-zero number of tests", "Expected non-zero number of tests\n" + minitestPass + "\n", passed + minitestPass},
		{"ExUnit expected HTTP status 200", "Expected HTTP status 200\n" + exunitPass + "\n", passed + exunitPass},
		{"Minitest expected status 404", "Expected status 404\n" + minitestPass + "\n", passed + minitestPass},
		{"ExUnit expected failing test should now pass", "Expected failing test should now pass\n" + exunitPass + "\n", passed + exunitPass},
		{"Minitest bare strict unequal to zero", "AssertionError: 0 !== 0\n" + minitestPass + "\n", passed + minitestPass},
		// Exempt wording only in later lines
		{"ExUnit exempt wording only in later line", "Required test; exit 0\nAssertionError: guard did not fail\nFinished in 0.1 seconds\n" + exunitPass + "\n", passed + exunitPass},
		{"Minitest exempt wording only in later line", "Output mismatch\nExpected non-zero exit\n" + minitestPass + "\n", passed + minitestPass},
		// Never exempt: invalidated ExUnit and zero-run anchored Minitest name filter
		{"ExUnit invalidated never exempt", "Expected test to fail\nFinished in 0.1 seconds\n5 tests, 0 failures, 3 invalid\n", "the test runner invalidated 3 tests so they did not run: 5 tests, 0 failures, 3 invalid"},
		{"Minitest anchored filter never exempt", "Expected non-zero exit\nRun options: -n \"^test_a$\" --seed 4242\n" + minitestZero + "\n", "the name filter -n ^test_a$ " + literal + minitestZero},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := runnerObserver(tc.msg); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
