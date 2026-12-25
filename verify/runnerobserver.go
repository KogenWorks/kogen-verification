package verify

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A step that observes a test runner is checked against the runner's real output on the
// unchanged tree. The failing step's message can show that the run passed despite the
// observer failing, tests were invalidated without running, or an anchored regular
// expression given as a literal -n/-i name filter made the run match nothing.

var (
	// minitestSummaryRe is minitest's summary line: "N runs" under the default reporter, "N tests"
	// under progress reporters.
	minitestSummaryRe = regexp.MustCompile(`\b(\d+) (runs|tests), (\d+) assertions, (\d+) failures, (\d+) errors, (\d+) skips\b`)
	// exunitSummaryRe includes optional counts of tests that did not run.
	exunitSummaryRe = regexp.MustCompile(`\b(\d+) tests?, (\d+) failures?(?:, \d+ (?:invalid|skipped|excluded))*\b`)
	// nameFilterRe is a name filter option of a "Run options:" line: a double-quoted value (as
	// minitest quotes values with `$`, spaces and similar) or the next run of non-whitespace.
	nameFilterRe = regexp.MustCompile(`(?:^|\s)(-n|-i|--name|--include)(?:\s+|=)(?:"([^"]*)"|(\S+))`)
	// expectedFailureHeaderRe matches a first non-blank line stating that a negative or
	// mutation test expected a failure or non-zero exit.
	expectedFailureHeaderRe = regexp.MustCompile(`(?i)\b(?:` + strings.Join([]string{
		`(?:did\s+not|didn't|does\s+not|doesn't|failed\s+to)\s+fail\b`,
		`expected\s+(?:(?:a|an|the)\s+)?(?:(?:test|command|run|guard|check|suite|step)\s+)?(?:to\s+fail\b|failure(?:[,:]|\s*$))`,
		`expected\s+(?:a\s+)?non-?zero\s+(?:exit|status)\b`,
		`expected\s+(?:exit(?:\s+(?:code|status))?|status)\s*!==?\s*0\b`,
		`expected\s+exit(?:\s+(?:code|status))?(?:\s*(?:={1,3}|:)\s*|\s+(?:(?:to\s+be|of)\s+)?)[0-9]*[1-9][0-9]*\b`,
		`(?:must|should)\s+(?:fail|have\s+failed|exit\s+non-?zero|not\s+pass)\b`,
		`(?:unexpectedly\s+passed|passed\s+unexpectedly)\b`,
	}, `|`) + `)`)
)

func expectsFailure(msg string) bool {
	for _, line := range strings.Split(msg, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return expectedFailureHeaderRe.MatchString(trimmed)
		}
	}
	return false
}

// runnerObserver is the runner-observer result of a failed step's message, or "" when the
// message shows neither a passing nor invalidated run, nor zero minitest runs
// with an anchored literal name filter. Passing runs are exempted when the first non-blank
// line states an expected failure or non-zero exit.
func runnerObserver(msg string) string {
	all := minitestSummaryRe.FindAllStringSubmatch(msg, -1)
	if len(all) == 0 {
		exunit := exunitSummaryRe.FindAllStringSubmatch(msg, -1)
		if len(exunit) == 0 {
			return ""
		}
		m := exunit[len(exunit)-1]
		tests, _ := strconv.Atoi(m[1])
		failures, _ := strconv.Atoi(m[2])
		if failures != 0 {
			return ""
		}
		invalid, skipped := 0, 0
		for _, suffix := range strings.Split(m[0], ", ")[2:] {
			fields := strings.Fields(suffix)
			count, _ := strconv.Atoi(fields[0])
			if fields[1] == "invalid" {
				invalid += count
			} else {
				skipped += count
			}
		}
		if invalid > 0 {
			return fmt.Sprintf("the test runner invalidated %d tests so they did not run: %s", invalid, m[0])
		}
		if tests > 0 && skipped == 0 {
			if expectsFailure(msg) {
				return ""
			}
			return "the step failed although the test runner reported a passing run: " + m[0]
		}
		return ""
	}
	m := all[len(all)-1]
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	runs, failures, errs, skips := n(1), n(4), n(5), n(6)
	summary := m[0]
	if runs >= 1 {
		if failures+errs+skips != 0 {
			return ""
		}
		if expectsFailure(msg) {
			return ""
		}
		return "the step failed although the test runner reported a passing run: " + summary
	}
	for _, line := range strings.Split(msg, "\n") {
		i := strings.Index(line, "Run options:")
		if i < 0 {
			continue
		}
		for _, f := range nameFilterRe.FindAllStringSubmatch(line[i:], -1) {
			value := f[2] + f[3]
			if !strings.HasPrefix(value, "^") && !strings.HasSuffix(value, "$") {
				continue
			}
			if len(value) >= 2 && strings.HasPrefix(value, "/") && strings.HasSuffix(value, "/") {
				continue
			}
			return fmt.Sprintf("the name filter %s %s is a regular expression that the runner matched as a literal test name, so nothing ran: %s", f[1], value, summary)
		}
	}
	return ""
}
