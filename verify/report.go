package verify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
)

// StepRecord is one Gherkin step as recorded with its scenario.
type StepRecord struct {
	Keyword string `json:"keyword"`
	Text    string `json:"text"`
	Line    int    `json:"line"`
}

// ScenarioResult is an expected scenario (one per Scenario, one per Examples row) with the
// status and failure detail the report gave it. Status is passed, failed, undefined,
// pending, skipped, ambiguous, unknown, missing, duplicate, report_missing or report_invalid.
type ScenarioResult struct {
	Name             string       `json:"name"`
	Line             int          `json:"line"`
	Tags             []string     `json:"tags"`
	Steps            []StepRecord `json:"steps"`
	UnexercisedSteps []StepRecord `json:"unexercised_steps"`
	OutlineName      *string      `json:"outline_name,omitempty"`
	OutlineLine      *int         `json:"outline_line,omitempty"`
	OutlineExamples  *int         `json:"outline_examples,omitempty"`
	Status           string       `json:"status"`
	Detail           *string      `json:"detail"`
	// Phase is the phase of a failed scenario's first failed test step: setup, action,
	// assertion or teardown. It is empty for every other status.
	Phase string `json:"phase,omitempty"`
	// Unwritten is the failing step's required tests that did not run at all, as the named-test
	// analysis words them (`<id>: did not run (<why>)`). It is never serialized.
	Unwritten []string `json:"-"`
	// RunnerObserver is the runner-observer analysis of the failing step's message (see
	// runnerObserver), "" when it has none. It is never serialized.
	RunnerObserver string `json:"-"`
	// SetupFailure is the failure detail of a setup failure that the missing feature does not
	// explain (hook name, step location and message), "" when there is none. It is never serialized.
	SetupFailure string `json:"-"`
}

// ScenarioRecord is the scenario as the readiness record holds it, without a result: the
// shape Kogen's Gherkin reader gives it.
func ScenarioRecord(s project.Scenario) ScenarioResult {
	r := ScenarioResult{Name: s.Name, Line: s.Line, Tags: s.Tags, Steps: []StepRecord{}}
	if r.Tags == nil {
		r.Tags = []string{}
	}
	for _, st := range s.Steps {
		r.Steps = append(r.Steps, StepRecord{Keyword: st.Keyword, Text: st.Text, Line: st.Line})
	}
	if o := s.Outline; o != nil {
		r.OutlineName, r.OutlineLine, r.OutlineExamples = &o.Name, &o.Line, &o.Examples
	}
	return r
}

func withResult(s project.Scenario, status string, detail *string) ScenarioResult {
	r := ScenarioRecord(s)
	r.Status, r.Detail = status, detail
	return r
}

// Acceptance is the result of one acceptance run (VER-4): the command's exit status and
// output, the expected scenarios with their statuses and every problem found. Problems is
// empty only when the command exited 0 and every expected scenario passed exactly once in a
// finished test case with nothing else present. BindingProblems keeps undefined and
// ambiguous steps whatever the scenario's own status.
type Acceptance struct {
	Status          int                 `json:"status"`
	Output          string              `json:"output"`
	Scenarios       []ScenarioResult    `json:"scenarios"`
	Problems        []string            `json:"problems"`
	BindingProblems []string            `json:"binding_problems"`
	Passed          int                 `json:"passed"`
	Failed          int                 `json:"failed"`
	Captures        *AcceptanceCaptures `json:"captures,omitempty"`
}

// Account is the VER-4 accounting of one acceptance run: the expected scenarios of feature
// (relative to root) against the Cucumber Messages report at report and the command's exit
// status and output.
func Account(root, feature string, expected []project.Scenario, report string, status int, output string) Acceptance {
	return accountRun(root, feature, expected, report, status, output, nil)
}

func accountRun(root, feature string, expected []project.Scenario, report string, status int, output string, attempt *Attempt) Acceptance {
	base := Acceptance{Status: status, Output: output, Scenarios: []ScenarioResult{}, Problems: []string{}, BindingProblems: []string{}}
	cases, problem, hook := readReport(root, report)
	if problem != "" {
		base.Problems = []string{problem + ": the acceptance command exited " + itoa(status) + "; its output:\n" + Diagnostic(output)}
		for _, e := range expected {
			base.Scenarios = append(base.Scenarios, withResult(e, problem, nil))
		}
		return base
	}
	var mine []reportCase
	for _, c := range cases {
		if c.uri == feature {
			mine = append(mine, c)
		}
	}
	var scenProblems, unexpected []string
	for _, e := range expected {
		var hits []reportCase
		for _, c := range mine {
			if c.hasLine && c.line == e.Line {
				hits = append(hits, c)
			}
		}
		var r ScenarioResult
		var named string
		switch len(hits) {
		case 0:
			r = withResult(e, "missing", nil)
		case 1:
			r = withResult(e, hits[0].status, hits[0].detail)
			if hits[0].status != "report_invalid" && !coverageMatches(e, hits[0].coverage) {
				r = withResult(e, "report_invalid", nil)
			}
			if r.Status != "report_invalid" {
				r.UnexercisedSteps = hits[0].unexercised
				r.Unwritten = hits[0].unwritten
				r.RunnerObserver = hits[0].runnerObserver
				r.Phase = hits[0].phase
				r.SetupFailure = hits[0].setupFailure
				named = hits[0].named
			}
		default:
			r = withResult(e, "duplicate", nil)
		}
		base.Scenarios = append(base.Scenarios, r)
		if r.Status != "passed" {
			scenProblems = append(scenProblems, fmt.Sprintf("%s: %s (line %d)", r.Status, r.Name, r.Line)+detailSuffix(r.Detail)+named)
		}
		switch r.Status {
		case "passed":
			base.Passed++
		case "failed":
			base.Failed++
		}
	}
	for _, c := range cases {
		known := c.uri == feature && c.hasLine && slices.ContainsFunc(expected, func(e project.Scenario) bool { return e.Line == c.line })
		if !known {
			line := ""
			if c.hasLine {
				line = itoa(c.line)
			}
			unexpected = append(unexpected, fmt.Sprintf("unexpected: %s line %s (%s)", c.uri, line, c.name))
		}
	}
	switch {
	case len(scenProblems)+len(unexpected) > 0:
		base.Problems = append(scenProblems, unexpected...)
	case status != 0:
		base.Problems = []string{fmt.Sprintf("exit %d with all scenarios passed", status)}
	}
	if hook != "" {
		base.Problems = append([]string{"report_hook_failed: " + Diagnostic(attempt.Redact(hook))}, base.Problems...)
	}
	for _, c := range cases {
		for _, p := range c.binding {
			if !slices.Contains(base.BindingProblems, p) {
				base.BindingProblems = append(base.BindingProblems, p)
			}
		}
	}
	return base
}

func detailSuffix(d *string) string {
	if d == nil {
		return ""
	}
	return "\n" + *d
}

// reportCase is one test case of the report: its feature path, scenario line (the Examples
// row for outlines), name and final status.
type reportCase struct {
	coverage    []StepRecord
	uri         string
	line        int
	hasLine     bool
	name        string
	status      string
	detail      *string
	binding     []string
	unexercised []StepRecord
	named       string // the missing required tests of the failed step, as feedback text
	unwritten   []string
	// runnerObserver is the failed step's runner-observer result, "" when it has none.
	runnerObserver string
	phase          string
	setupFailure   string
	// seq is the position of the case's testCaseStarted message in the report; ms is its
	// start-to-finish time, nil when either instant is absent.
	seq int
	ms  *int64
}

type jmap = map[string]any

// invalid is the panic value of a report that cannot be read; Elixir's accounting rescues
// every failure of this kind into report_invalid.
type invalid struct{}

func fail() { panic(invalid{}) }

// get is Elixir's Access on JSON values: a missing key or a non-object gives nil.
func get(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(jmap)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	}
	return true
}

func str(v any) string {
	s, ok := v.(string)
	if !ok {
		fail()
	}
	return s
}

func list(v any) []any {
	if v == nil {
		return nil
	}
	l, ok := v.([]any)
	if !ok {
		fail()
	}
	return l
}

func lineOf(v any) int {
	f, ok := v.(float64)
	if !ok {
		fail()
	}
	return int(f)
}

type astNode struct {
	line    int
	keyword string
	step    bool
}

func readReport(root, report string) (cases []reportCase, problem, hook string) {
	text, err := os.ReadFile(report)
	if err != nil {
		return nil, "report_missing", ""
	}
	var msgs []jmap
	for _, line := range strings.Split(string(text), "\n") {
		if line == "" {
			continue
		}
		var m any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			return nil, "report_invalid", ""
		}
		obj, ok := m.(jmap)
		if !ok {
			return nil, "report_invalid", ""
		}
		msgs = append(msgs, obj)
	}
	if len(msgs) == 0 {
		return nil, "report_invalid", ""
	}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(invalid); !ok {
				panic(r)
			}
			cases, problem = nil, "report_invalid"
		}
	}()
	cases, hook = accountCases(root, msgs)
	return cases, "", hook
}

// BeforeAll can fail before the first test case exists. AfterAll can fail
// after every case passes. Keep both independent of scenario accounting.
func runHookFailure(hook any, failure jmap) string {
	if failure == nil {
		return ""
	}
	where := "run hook"
	switch get(hook, "type") {
	case "BEFORE_TEST_RUN":
		where = "BeforeAll"
	case "AFTER_TEST_RUN":
		where = "AfterAll"
	}
	ref := get(hook, "sourceReference")
	if uri := str0(get(ref, "uri")); uri != "" {
		where += " at " + uri
		if line, ok := get(ref, "location", "line").(float64); ok {
			where += fmt.Sprintf(" line %d", int(line))
		}
	}
	msg := str0(get(failure, "result", "message"))
	if msg == "" {
		msg = str0(get(failure, "result", "exception", "message"))
	}
	return trimTrailing(where + " failed\n" + msg)
}

type stepResult struct {
	started, step string
	result        any
}

func accountCases(root string, msgs []jmap) ([]reportCase, string) {
	runHooks := map[string]string{}
	var failedHook jmap
	lines := map[string]astNode{}
	pickles, tcases, hooks := map[string]any{}, map[string]any{}, map[string]any{}
	started := map[string]string{}
	defs := map[string]stepDefinition{}
	retried, finished := map[string]bool{}, map[string]bool{}
	startMsg, finishMsg := map[string]jmap{}, map[string]jmap{}
	seqOf := map[string]int{}
	for _, m := range msgs {
		if d := m["gherkinDocument"]; d != nil {
			for k, v := range astLines(get(d, "feature", "children")) {
				lines[k] = v
			}
		}
	}
	for _, m := range msgs {
		if p, ok := m["pickle"].(jmap); ok {
			pickles[str(p["id"])] = p
		}
		if c, ok := m["testCase"].(jmap); ok {
			tcases[str(c["id"])] = c
		}
		if h, ok := m["hook"].(jmap); ok {
			hooks[str(h["id"])] = h
		}
		if h, ok := m["testRunHookStarted"].(jmap); ok {
			runHooks[str0(h["id"])] = str0(h["hookId"])
		}
		if f, ok := m["testRunHookFinished"].(jmap); ok && failedHook == nil && get(f, "result", "status") == "FAILED" {
			failedHook = f
		}
		if d, ok := m["stepDefinition"].(jmap); ok {
			if ref, ok := get(d, "sourceReference").(jmap); ok {
				defs[str(d["id"])] = stepDefinition{uri: str0(ref["uri"]), line: int(num(get(ref, "location", "line")))}
			}
		}
		if s, ok := m["testCaseStarted"].(jmap); ok {
			sid := str(s["id"])
			started[sid] = str(s["testCaseId"])
			startMsg[sid] = s
			if _, seen := seqOf[sid]; !seen {
				seqOf[sid] = len(seqOf)
			}
		}
		if f, ok := m["testCaseFinished"].(jmap); ok {
			if truthy(f["willBeRetried"]) {
				retried[str(f["testCaseStartedId"])] = true
			} else {
				finished[str(f["testCaseStartedId"])] = true
				finishMsg[str(f["testCaseStartedId"])] = f
			}
		}
	}
	var steps []stepResult
	for _, m := range msgs {
		if f, ok := m["testStepFinished"].(jmap); ok && !retried[str(f["testCaseStartedId"])] {
			steps = append(steps, stepResult{str(f["testCaseStartedId"]), str(f["testStepId"]), f["testStepResult"]})
		}
	}
	ids := make([]string, 0, len(started))
	for sid := range started {
		ids = append(ids, sid)
	}
	sort.Strings(ids)

	var out []reportCase
	for _, sid := range ids {
		if retried[sid] {
			continue
		}
		tc, _ := tcases[started[sid]].(jmap)
		pickle, _ := pickles[str(get(tc, "pickleId"))].(jmap)
		var mine []stepResult
		for _, s := range steps {
			if s.started == sid {
				mine = append(mine, s)
			}
		}
		complete := finished[sid]
		if complete {
			tsteps := list(get(tc, "testSteps"))
			if tsteps == nil {
				fail()
			}
			for _, ts := range tsteps {
				id := str(get(ts, "id"))
				if countResults(mine, id) != 1 {
					complete = false
				}
			}
		}
		coverage, valid := reportCoverage(tc, pickle, mine, lines)
		complete = complete && valid
		var status string
		var detail *string
		if complete {
			status, detail = caseStatus(tc, pickle, mine, lines, hooks)
		} else {
			d := "the report does not finish this scenario"
			status, detail = "report_invalid", &d
		}
		c := reportCase{name: str(get(pickle, "name")), status: status, detail: detail, coverage: coverage}
		c.uri = relativeTo(expandPath(str(get(pickle, "uri")), root), root)
		c.seq = seqOf[sid]
		if fm, ok := finishMsg[sid]; ok {
			t0, t1 := timestampOf(startMsg[sid]["timestamp"]), timestampOf(fm["timestamp"])
			if t0 != nil && t1 != nil {
				ms := max(t1.Sub(*t0).Milliseconds(), 0)
				c.ms = &ms
			}
		}
		nodeIDs := list(get(pickle, "astNodeIds"))
		if len(nodeIDs) == 0 {
			fail()
		}
		if n, ok := lines[str(nodeIDs[len(nodeIDs)-1])]; ok {
			c.line, c.hasLine = n.line, true
		}
		if complete {
			c.unexercised = skippedSteps(tc, pickle, mine, lines)
		}
		c.binding = bindingProblems(tc, pickle, mine, lines)
		if complete && status == "failed" {
			c.phase, c.setupFailure = failurePhase(tc, pickle, mine, lines, hooks)
			c.named, c.unwritten = missingNamedTests(tc, mine, defs)
			if _, bad := worstStep(mine); bad != nil {
				c.runnerObserver = runnerObserver(failureMessage(bad))
			}
		}
		out = append(out, c)
	}
	hookID := runHooks[str0(failedHook["testRunHookStartedId"])]
	return out, runHookFailure(hooks[hookID], failedHook)
}

// failurePhase classifies a failed case by its first FAILED test step, using Cucumber's
// test-step identity (hook position) and Gherkin step type, not stack frames. It returns the
// phase and, for a setup failure that the missing feature does not explain, the failure detail.
func failurePhase(tc, pickle jmap, results []stepResult, lines map[string]astNode, hooks map[string]any) (phase, setupFailure string) {
	afterStep := false
	for _, ts := range list(get(tc, "testSteps")) {
		var result any
		for _, r := range results {
			if get(ts, "id") == r.step {
				result = r.result
				break
			}
		}
		failed := str0(get(result, "status")) == "FAILED"
		if hookID := get(ts, "hookId"); hookID != nil {
			if !failed {
				continue
			}
			if afterStep {
				return "teardown", ""
			}
			if missingFunction(result) {
				return "setup", ""
			}
			detail := stepDetail(tc, pickle, str(get(ts, "id")), result, lines, hooks)
			if name := str0(get(hooks[str(hookID)], "name")); name != "" {
				detail = "hook " + name + ": " + detail
			}
			return "setup", detail
		}
		afterStep = true
		if !failed {
			continue
		}
		var kind string
		for _, ps := range list(get(pickle, "steps")) {
			if get(ps, "id") == get(ts, "pickleStepId") {
				kind = str0(get(ps, "type"))
				break
			}
		}
		switch kind {
		case "Context":
			if missingFunction(result) {
				return "setup", ""
			}
			return "setup", stepDetail(tc, pickle, str(get(ts, "id")), result, lines, hooks)
		case "Action":
			return "action", ""
		}
		return "assertion", ""
	}
	return "", ""
}

// missingFunction is whether a failed result is Node's report of calling a function the
// feature has not added yet: a TypeError whose message ends with " is not a function".
func missingFunction(result any) bool {
	if str0(get(result, "exception", "type")) != "TypeError" {
		return false
	}
	first, _, _ := strings.Cut(str0(get(result, "exception", "message")), "\n")
	return strings.HasSuffix(first, " is not a function")
}

func countResults(results []stepResult, id string) int {
	n := 0
	for _, r := range results {
		if r.step == id {
			n++
		}
	}
	return n
}

// Each assertion must form a one-to-one chain from source to pickle to test step.
func reportCoverage(tc, pickle jmap, results []stepResult, lines map[string]astNode) ([]StepRecord, bool) {
	ps := map[string]bool{}
	seenSource := map[string]bool{}
	var coverage []StepRecord
	for _, p := range list(get(pickle, "steps")) {
		id := str(get(p, "id"))
		ids := list(get(p, "astNodeIds"))
		if ps[id] || len(ids) == 0 {
			return nil, false
		}
		source := str(ids[0])
		node, ok := lines[source]
		if !ok || !node.step || seenSource[source] {
			return nil, false
		}
		seenSource[source] = true
		ps[id] = true
		coverage = append(coverage, StepRecord{Line: node.line, Keyword: node.keyword, Text: str(get(p, "text"))})
	}
	seen := map[string]bool{}
	testIDs := map[string]bool{}
	for _, ts := range list(get(tc, "testSteps")) {
		id := str(get(ts, "id"))
		if testIDs[id] {
			return nil, false
		}
		testIDs[id] = true
		if v := get(ts, "pickleStepId"); v != nil {
			p := str(v)
			if !ps[p] || seen[p] {
				return nil, false
			}
			seen[p] = true
		} else if get(ts, "hookId") == nil {
			return nil, false
		}
	}
	if len(seen) != len(ps) || len(results) != len(testIDs) {
		return nil, false
	}
	return coverage, true
}

func coverageMatches(expected project.Scenario, got []StepRecord) bool {
	if len(expected.Steps) != len(got) {
		return false
	}
	for i, s := range expected.Steps {
		if s.Line != got[i].Line || s.Keyword != got[i].Keyword || s.Text != got[i].Text {
			return false
		}
	}
	return true
}

func expandPath(p, root string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	return filepath.Clean(p)
}

func relativeTo(p, root string) string {
	root = filepath.Clean(root)
	if rel, ok := strings.CutPrefix(p, root+"/"); ok {
		return rel
	}
	if p == root {
		return "."
	}
	return p
}

// astLines maps AST node ids to the line (and, for steps, keyword) of scenarios, Examples
// rows and steps.
func astLines(children any) map[string]astNode {
	out := map[string]astNode{}
	var walk func(children any)
	walk = func(children any) {
		for _, ch := range list(children) {
			if rule := get(ch, "rule"); truthy(rule) {
				walk(get(rule, "children"))
				continue
			}
			node := get(ch, "scenario")
			if !truthy(node) {
				node = get(ch, "background")
			}
			if !truthy(node) {
				continue
			}
			out[str(get(node, "id"))] = astNode{line: lineOf(get(node, "location", "line"))}
			for _, ex := range list(get(node, "examples")) {
				for _, row := range list(get(ex, "tableBody")) {
					out[str(get(row, "id"))] = astNode{line: lineOf(get(row, "location", "line"))}
				}
			}
			for _, st := range list(get(node, "steps")) {
				out[str(get(st, "id"))] = astNode{line: lineOf(get(st, "location", "line")), keyword: str(get(st, "keyword")), step: true}
			}
		}
	}
	walk(children)
	return out
}

var statusOrder = []string{"UNKNOWN", "PASSED", "SKIPPED", "PENDING", "UNDEFINED", "AMBIGUOUS", "FAILED"}

func rank(status string) int {
	if i := slices.Index(statusOrder, status); i >= 0 {
		return i
	}
	return len(statusOrder)
}

// worstStep is the worst status among a case's step results and the first step with it.
func worstStep(results []stepResult) (string, *stepResult) {
	worst := "UNKNOWN"
	for i, r := range results {
		st := str(get(r.result, "status"))
		if i == 0 || rank(st) > rank(worst) {
			worst = st
		}
	}
	for i := range results {
		if str(get(results[i].result, "status")) == worst {
			return worst, &results[i]
		}
	}
	return worst, nil
}

func caseStatus(tc, pickle jmap, results []stepResult, lines map[string]astNode, hooks map[string]any) (string, *string) {
	worst, bad := worstStep(results)
	var detail *string
	if worst != "PASSED" && bad != nil {
		d := stepDetail(tc, pickle, bad.step, bad.result, lines, hooks)
		detail = &d
	}
	return strings.ToLower(worst), detail
}

func stepDetail(tc, pickle jmap, stepID string, result any, lines map[string]astNode, hooks map[string]any) string {
	var step any
	for _, ts := range list(get(tc, "testSteps")) {
		if get(ts, "id") == stepID {
			step = ts
			break
		}
	}
	pickleStepID := get(step, "pickleStepId")
	var pstep any
	for _, ps := range list(get(pickle, "steps")) {
		if get(ps, "id") == pickleStepID {
			pstep = ps
			break
		}
	}
	var where string
	var node astNode
	var found bool
	if pstep != nil {
		ids := list(get(pstep, "astNodeIds"))
		if len(ids) == 0 {
			fail()
		}
		node, found = lines[str(ids[0])]
	}
	if found && node.step {
		where = fmt.Sprintf("acceptance.feature line %d: %s %s", node.line, strings.TrimSpace(node.keyword), str(get(pstep, "text")))
	} else if ref, ok := get(hooks[str0(get(step, "hookId"))], "sourceReference").(jmap); ok && get(ref, "uri") != nil && get(ref, "location", "line") != nil {
		where = fmt.Sprintf("a hook at %s line %d", str(ref["uri"]), lineOf(get(ref, "location", "line")))
	} else {
		where = "a hook (location not reported)"
	}
	msg := ""
	if m := get(result, "message"); truthy(m) {
		msg = str(m)
	} else if m := get(result, "exception", "message"); truthy(m) {
		msg = str(m)
	}
	msg = MessageExcerpt(msg)
	return Cut(trimTrailing(where + "\n" + msg))
}

// maxMessageLines bounds a failed step's message: whole up to this many lines, else the first
// line and the last lines, with the cut marked. A failing assertion and its file:line come at
// the end of a test failure, so the tail matters more than the middle.
const maxMessageLines = 200

// MessageExcerpt keeps the first line and the tail of a long message, never more than
// maxMessageLines lines plus the marker.
func MessageExcerpt(msg string) string {
	lines := strings.Split(msg, "\n")
	if len(lines) <= maxMessageLines {
		return msg
	}
	keep := maxMessageLines - 2
	out := []string{lines[0], fmt.Sprintf("[... %d lines omitted ...]", len(lines)-1-keep)}
	return strings.Join(append(out, lines[len(lines)-keep:]...), "\n")
}

func str0(v any) string {
	s, _ := v.(string)
	return s
}

var whereRe = regexp.MustCompile(`^(acceptance\.feature line \d+): `)

// bindingProblems: binding evidence must survive a failed assertion in the same scenario.
// Ordinary skipped steps after that assertion are allowed at readiness; missing or ambiguous
// bindings are not.
func bindingProblems(tc, pickle jmap, results []stepResult, lines map[string]astNode) []string {
	var out []string
	for _, r := range results {
		st := str(get(r.result, "status"))
		if st != "UNDEFINED" && st != "AMBIGUOUS" {
			continue
		}
		where, _, _ := strings.Cut(stepDetail(tc, pickle, r.step, r.result, lines, nil), "\n")
		where = whereRe.ReplaceAllString(where, "${1}: "+strings.ToLower(st)+" step: ")
		if !slices.Contains(out, where) {
			out = append(out, where)
		}
	}
	return out
}

// skippedSteps projects actual final results in test-case order, never a static tail.
func skippedSteps(tc, pickle jmap, results []stepResult, lines map[string]astNode) []StepRecord {
	out := []StepRecord{}
	testSteps := list(get(tc, "testSteps"))
	if len(results) != len(testSteps) {
		return nil
	}
	for _, ts := range testSteps {
		var matches []stepResult
		for _, r := range results {
			if r.step == get(ts, "id") {
				matches = append(matches, r)
			}
		}
		if len(matches) != 1 {
			return nil
		}
		if get(ts, "pickleStepId") == nil {
			continue
		}
		if str(get(matches[0].result, "status")) != "SKIPPED" {
			continue
		}
		var found bool
		for _, ps := range list(get(pickle, "steps")) {
			if get(ps, "id") != get(ts, "pickleStepId") {
				continue
			}
			ids := list(get(ps, "astNodeIds"))
			if len(ids) == 0 {
				return nil
			}
			node, ok := lines[str(ids[0])]
			if !ok || !node.step {
				return nil
			}
			out = append(out, StepRecord{Keyword: node.keyword, Text: str(get(ps, "text")), Line: node.line})
			found = true
		}
		if !found {
			return nil
		}
	}
	return out
}
