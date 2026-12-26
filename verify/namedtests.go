package verify

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A step that requires named tests to have run (acceptance helpers that run `go test -json`
// for a test id given as a step argument) reports a bare assertion when they did not, such as
// "must run exactly once: 0 !== 1". Feedback for such a failed step also names the required
// ids, the command or package the acceptance ran them in and the step definition, derived
// from the step's arguments and the run's own output rather than the assertion's wording. A
// `-run` flag in a failure that shows no Go test output is only quoted text and requires nothing.
// An id from a step argument is exact; an id from a `-run` selector is matched as Go matches its
// alternative: unanchored on top-level test names unless `^` or `$` say otherwise.

// stepDefinition is where a step definition is declared, as the report gives it.
type stepDefinition struct {
	uri  string
	line int
}

var (
	testIDRe      = regexp.MustCompile(`^(Test|Fuzz|Example)([^a-z]\w*)?$`)
	packageArgRe  = regexp.MustCompile(`^(\.{1,2}(/\S*)?|[\w.-]+(/[\w.-]+)+)$`)
	runSelectorRe = regexp.MustCompile(`-run[= ]\s*(?:'([^']*)'|"([^"]*)"|(\S+))`)
	verboseRowRe  = regexp.MustCompile(`^\s*(?:=== (RUN)\s+|--- (SKIP|PASS|FAIL):\s+)(\S+)`)
	goTestCommand = regexp.MustCompile(`go test\b[^;\n"]*`)
	// packageRowRe is a package result line as Go prints it: "ok" or "FAIL", padding, a tab
	// and the package. It is output of a test run but not a test row.
	packageRowRe  = regexp.MustCompile(`(?m)^(?:ok|FAIL) *\t\S`)
	selectorPunct = strings.NewReplacer("^", "", "$", "", "(", "", ")", "")
	// groupRe is an innermost group of a selector with the anchors around it.
	groupRe = regexp.MustCompile(`(\^?)\(([^()]*)\)(\$?)`)
)

const maxNamedReason = 16

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

// goRows is what a `go test` run's output, as embedded in a failure message, shows.
type goRows struct {
	runs, skips map[string]int  // verbose rows count a subtest under its top-level test
	skipped     map[string]bool // tests that were skipped themselves, not only a subtest
	finished    map[string]bool // tests with a pass or fail row of their own
	packages    []string
	noTests     bool
	seen        bool // any recognized Go test row
}

func parseGoRows(msg string) goRows {
	g := goRows{runs: map[string]int{}, skips: map[string]int{}, skipped: map[string]bool{}, finished: map[string]bool{}}
	for _, line := range strings.Split(msg, "\n") {
		g.noTests = g.noTests || strings.Contains(line, "no tests to run")
		if m := verboseRowRe.FindStringSubmatch(line); m != nil {
			id, _, _ := strings.Cut(m[3], "/")
			g.seen = true
			switch {
			case m[1] == "RUN":
				g.runs[id]++
			case m[2] == "SKIP":
				g.skips[id]++
				g.skipped[m[3]] = true
			default:
				g.finished[m[3]] = true
				g.runs[id] = max(g.runs[id], 1)
			}
		}
		// Helpers may print selected outcomes as a JSON array after a label,
		// followed by a bounded excerpt of stdout. Read complete event objects
		// there too; the excerpt may omit a completed test's run event.
		for {
			start := strings.IndexByte(line, '{')
			if start < 0 {
				break
			}
			line = line[start:]
			var row struct {
				Action, Package, Test, Output string
			}
			dec := json.NewDecoder(strings.NewReader(line))
			if dec.Decode(&row) != nil {
				line = line[1:]
				continue
			}
			line = line[dec.InputOffset():]
			if row.Action == "" || row.Package == "" {
				continue
			}
			g.seen = true
			if row.Package != "" && !slices.Contains(g.packages, row.Package) {
				g.packages = append(g.packages, row.Package)
			}
			g.noTests = g.noTests || strings.Contains(row.Output, "no tests to run")
			switch {
			case row.Test == "":
			case row.Action == "run":
				g.runs[row.Test]++
			case row.Action == "pass" || row.Action == "fail":
				g.finished[row.Test] = true
				g.runs[row.Test] = max(g.runs[row.Test], 1)
			case row.Action == "skip":
				g.skips[row.Test]++
				g.skipped[row.Test] = true
			}
		}
	}
	return g
}

// matching reports how the top-level tests that match any of the patterns went: ran when one
// of them was not skipped, or also passed or failed (the same name in another package or
// run), else skipped when there was one.
func (g goRows) matching(patterns []*regexp.Regexp) (ran, skipped bool) {
	for _, rows := range []map[string]int{g.runs, g.skips} {
		for test := range rows {
			if strings.Contains(test, "/") || !slices.ContainsFunc(patterns, func(p *regexp.Regexp) bool { return p.MatchString(test) }) {
				continue
			}
			if !g.skipped[test] || g.finished[test] {
				return true, false
			}
			skipped = true
		}
	}
	return false, skipped
}

// expandGroups removes the groups of a `-run` selector, giving the anchors around a group to
// each of its alternatives: "^(TestA|TestB)$" becomes "^TestA$|^TestB$".
func expandGroups(sel string) string {
	for groupRe.MatchString(sel) {
		sel = groupRe.ReplaceAllStringFunc(sel, func(group string) string {
			m := groupRe.FindStringSubmatch(group)
			return m[1] + strings.ReplaceAll(m[2], "|", m[3]+"|"+m[1]) + m[3]
		})
	}
	return sel
}

// failureMessage is the failure message of the worst step result: its message, else its
// exception's message.
func failureMessage(bad *stepResult) string {
	msg := str0(get(bad.result, "message"))
	if msg == "" {
		msg = str0(get(bad.result, "exception", "message"))
	}
	return msg
}

// missingNamedTests is the feedback block for a failed step whose required tests did not run,
// or "" when the step names no tests or they all ran. The ids come from the step's arguments
// and, when the failure message also shows Go test output (a verbose test row, a JSON test
// event, the no-tests-to-run notice or a package result line), from its `-run` selectors.
// unwritten is the lines of the tests that did not run at all (`<id>: did not run (<why>)`),
// without those of tests that exist but were skipped.
func missingNamedTests(tc jmap, results []stepResult, defs map[string]stepDefinition) (block string, unwritten []string) {
	_, bad := worstStep(results)
	if bad == nil {
		return "", nil
	}
	msg := failureMessage(bad)
	var step jmap
	for _, ts := range list(get(tc, "testSteps")) {
		if m, ok := ts.(jmap); ok && m["id"] == bad.step {
			step = m
			break
		}
	}
	var ids, packages []string
	for _, l := range list(get(step, "stepMatchArgumentsLists")) {
		for _, a := range list(get(l, "stepMatchArguments")) {
			v, ok := get(a, "group", "value").(string)
			if !ok {
				continue
			}
			v = strings.Trim(v, `"'`)
			switch {
			case testIDRe.MatchString(v):
				if !slices.Contains(ids, v) {
					ids = append(ids, v)
				}
			case packageArgRe.MatchString(v):
				if !slices.Contains(packages, v) {
					packages = append(packages, v)
				}
			}
		}
	}
	rows := parseGoRows(msg)
	exact := slices.Clone(ids)
	selected := map[string][]*regexp.Regexp{}
	if rows.seen || rows.noTests || packageRowRe.MatchString(msg) {
		for _, m := range runSelectorRe.FindAllStringSubmatch(msg, -1) {
			for _, alt := range strings.Split(expandGroups(m[1]+m[2]+m[3]), "|") {
				alt, _, _ = strings.Cut(alt, "/")
				id := selectorPunct.Replace(alt)
				if !testIDRe.MatchString(id) {
					continue
				}
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
				// A ")" left after expandGroups closes the text around the selector, as in
				// "(go test -run TestA)". An alternative that Go cannot compile selects no test.
				if p, err := regexp.Compile(strings.TrimRight(alt, ")")); err == nil {
					selected[id] = append(selected[id], p)
				}
			}
		}
	}
	// A test-like argument alone ("Example", "TestUser") is not a required test: the step must
	// also name a package or its failure must show a go test run.
	ran := len(packages) > 0 || rows.seen || rows.noTests || goTestCommand.MatchString(msg) || runSelectorRe.MatchString(msg)
	if len(ids) == 0 || !ran {
		return "", nil
	}
	var lines []string
	for _, id := range ids {
		didRun, skipped := rows.runs[id] > 0, rows.skips[id] > 0
		if !slices.Contains(exact, id) {
			didRun, skipped = rows.matching(selected[id])
		}
		switch {
		case skipped:
			lines = append(lines, id+": skipped")
		case didRun:
		case rows.noTests:
			lines = append(lines, id+": did not run (no tests to run)")
		case rows.seen:
			lines = append(lines, id+": did not run (no run of it in the go test output)")
		default:
			lines = append(lines, id+": did not run (the failure shows no run of it)")
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	for _, l := range lines {
		if strings.Contains(l, ": did not run (") {
			unwritten = append(unwritten, l)
		}
	}
	if len(lines) > maxNamedReason {
		lines = append(lines[:maxNamedReason], fmt.Sprintf("[... %d more required tests omitted ...]", len(lines)-maxNamedReason))
	}
	ranIn := slices.Clone(packages)
	if c := strings.TrimSpace(goTestCommand.FindString(msg)); c != "" {
		ranIn = append([]string{c}, ranIn...)
	}
	for _, p := range rows.packages {
		ranIn = append(ranIn, "package "+p)
	}
	where := "not reported"
	if len(ranIn) > 0 {
		where = strings.Join(ranIn, "; ")
	}
	def := "not reported"
	if refs := list(get(step, "stepDefinitionIds")); len(refs) == 1 {
		if d, ok := defs[str0(refs[0])]; ok && d.uri != "" {
			def = fmt.Sprintf("%s line %d", d.uri, d.line)
		}
	}
	return "\nrequired tests that did not run (from the step's arguments and the acceptance output):\n  " +
		strings.Join(lines, "\n  ") + "\nacceptance ran them in: " + where + "\nstep definition: " + def, unwritten
}
