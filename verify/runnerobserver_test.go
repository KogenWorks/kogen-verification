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
		{"broken positive failure count", "AssertionError [ERR_ASSERTION]: expected failure count 0, got undefined\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive non-zero test count", "AssertionError [ERR_ASSERTION]: expected a non-zero number of tests, got 0\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive unequal to zero", "AssertionError [ERR_ASSERTION]: Expected \"actual\" to be strictly unequal to:\n\n0\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive HTTP status", "AssertionError [ERR_ASSERTION]: expected status 200, got 500\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive failing test now passing", "AssertionError [ERR_ASSERTION]: expected failing test test_x to pass after the fix: exit 0\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
	} {
		if got := runnerObserver(c.msg); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRunnerObserverNegativeTestsExemptAndBrokenPositiveRefused(t *testing.T) {
	t.Parallel()
	const passed = "the step failed although the test runner reported a passing run: "
	for _, c := range []struct{ name, msg, want string }{
		{"ExUnit did not fail", "AssertionError [ERR_ASSERTION]: A spare that cannot be moved did not fail the run: status 0\nFinished in 0.4s\n9 tests, 0 failures\n", ""},
		{"ExUnit expected a test failure", "AssertionError [ERR_ASSERTION]: Daemon startup failure test with a refused link: expected a test failure, got status 0\nFinished in 1.2s\n22 tests, 0 failures\n", ""},
		{"ExUnit singular expected a test failure", "AssertionError [ERR_ASSERTION]: With a clone flag planted in the copy: expected a test failure, got status 0\nFinished in 0.1s\n1 test, 0 failures\n", ""},
		{"Minitest expected non-zero exit", "AssertionError [ERR_ASSERTION]: Mutated model guard: expected non-zero exit, got status 0\nRun options: -n test_guard --seed 123\n3 runs, 5 assertions, 0 failures, 0 errors, 0 skips\n", ""},
		{"Minitest unexpectedly passed", "AssertionError [ERR_ASSERTION]: Guard test on broken fixture unexpectedly passed (exit 0)\nRun options: -n test_guard --seed 42\n1 tests, 2 assertions, 0 failures, 0 errors, 0 skips\n", ""},
		{"ExUnit invalid still refused on negative assertion", "AssertionError [ERR_ASSERTION]: expected a test failure, got status 0\n5 tests, 0 failures, 3 invalid\n", "the test runner invalidated 3 tests so they did not run: 5 tests, 0 failures, 3 invalid"},
		{"Minitest anchored filter still refused on negative assertion", "AssertionError [ERR_ASSERTION]: expected non-zero exit\nRun options: -n \"^test_a$\" --seed 1\n0 runs, 0 assertions, 0 failures, 0 errors, 0 skips\n", "the name filter -n ^test_a$ is a regular expression that the runner matched as a literal test name, so nothing ran: 0 runs, 0 assertions, 0 failures, 0 errors, 0 skips"},
		{"broken positive Minitest progress wording", "AssertionError [ERR_ASSERTION]: Required test; bin/rails test test/models/widget_test.rb -n test_widget_passes; exit 0\nRun options: -n test_widget_passes --seed 4242\n1 tests, 7 assertions, 0 failures, 0 errors, 0 skips\n", passed + "1 tests, 7 assertions, 0 failures, 0 errors, 0 skips"},
		{"broken positive ExUnit wrong regex with 0 failures", "AssertionError [ERR_ASSERTION]: expected \"12 tests, 0 failures\" to match /\\d+ tests, 0 failures, 0 errors/\nFinished in 0.1s\n12 tests, 0 failures\n", passed + "12 tests, 0 failures"},
		{"broken positive ExUnit singular summary", "AssertionError [ERR_ASSERTION]: required test \"daemon startup failure test\" failed: exit 0\nFinished in 0.05s\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive with negative text only in runner output", "AssertionError [ERR_ASSERTION]: Required test; exit 0\nMyTest\n  * test expected a test failure when invalid (0.1ms)\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive failure count", "AssertionError [ERR_ASSERTION]: expected failure count 0, got undefined\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive non-zero test count", "AssertionError [ERR_ASSERTION]: expected a non-zero number of tests, got 0\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive unequal to zero", "AssertionError [ERR_ASSERTION]: Expected \"actual\" to be strictly unequal to:\n\n0\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive HTTP status", "AssertionError [ERR_ASSERTION]: expected status 200, got 500\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
		{"broken positive failing test now passing", "AssertionError [ERR_ASSERTION]: expected failing test test_x to pass after the fix: exit 0\n1 test, 0 failures\n", passed + "1 test, 0 failures"},
	} {
		if got := runnerObserver(c.msg); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
