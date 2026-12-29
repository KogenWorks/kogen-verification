package spec

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/prereq"
	"github.com/KogenAI/kogen-verification/verify"
)

type parsedStep struct {
	keyword string
	text    string
	line    int
}

type parsedScenario struct {
	file  string
	name  string
	line  int
	steps []parsedStep
}

func parseFeatures(dir string) ([]parsedScenario, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".feature") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("no .feature files in %s", dir)
	}
	var all []parsedScenario
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		scs, err := parseFeatureText(name, string(raw))
		if err != nil {
			return nil, err
		}
		all = append(all, scs...)
	}
	return all, nil
}

func parseFeatureText(file, text string) ([]parsedScenario, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	seenFeature := false
	var scenarios []parsedScenario
	var cur *parsedScenario
	var curHasThen bool
	flush := func() error {
		if cur == nil {
			return nil
		}
		if len(cur.steps) == 0 {
			return fmt.Errorf("%s:%d: scenario %q has no steps", file, cur.line, cur.name)
		}
		if !curHasThen {
			return fmt.Errorf("%s:%d: scenario %q has no Then step", file, cur.line, cur.name)
		}
		scenarios = append(scenarios, *cur)
		cur = nil
		curHasThen = false
		return nil
	}
	for i, raw := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !seenFeature {
			if rest, ok := strings.CutPrefix(trimmed, "Feature:"); ok && strings.TrimSpace(rest) != "" {
				seenFeature = true
				continue
			}
			return nil, fmt.Errorf("%s:%d: unexpected line before Feature: %q", file, lineNo, trimmed)
		}
		if rest, ok := strings.CutPrefix(trimmed, "Scenario:"); ok {
			if err := flush(); err != nil {
				return nil, err
			}
			name := strings.TrimSpace(rest)
			if name == "" {
				return nil, fmt.Errorf("%s:%d: empty Scenario name", file, lineNo)
			}
			cur = &parsedScenario{file: file, name: name, line: lineNo}
			continue
		}
		if cur == nil {
			return nil, fmt.Errorf("%s:%d: unexpected line before Scenario: %q", file, lineNo, trimmed)
		}
		kw := ""
		rest := ""
		for _, cand := range []string{"Given ", "When ", "Then ", "And ", "But "} {
			if r, ok := strings.CutPrefix(trimmed, cand); ok {
				kw = strings.TrimSpace(cand)
				rest = strings.TrimSpace(r)
				break
			}
		}
		if kw == "" || rest == "" {
			return nil, fmt.Errorf("%s:%d: invalid step line %q", file, lineNo, trimmed)
		}
		if kw == "Then" {
			curHasThen = true
		}
		cur.steps = append(cur.steps, parsedStep{keyword: kw, text: rest, line: lineNo})
	}
	if !seenFeature {
		return nil, fmt.Errorf("%s: missing Feature header", file)
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if len(scenarios) == 0 {
		return nil, fmt.Errorf("%s: no scenarios", file)
	}
	return scenarios, nil
}

const slug = "demo"

const simpleFeature = "Feature: Demo\n  Scenario: Works\n    Then the demo succeeds\n"

type repoFixture struct {
	t          *testing.T
	root       string
	aux        string
	callerHome string
	callerTmp  string
	repo       *git.Repo
	env        []string
	config     *project.Config
	intent     *project.Intent
	green      string
	red        string
}

func cleanEnv(t *testing.T) (env []string, home, tmp string) {
	t.Helper()
	home = t.TempDir()
	tmp = t.TempDir()
	env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"TMPDIR=" + tmp,
		"LANG=C",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
	}
	return env, home, tmp
}

func runGit(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *repoFixture) write(rel, content string) {
	f.t.Helper()
	full := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *repoFixture) commit(msg string) {
	f.t.Helper()
	runGit(f.t, f.root, f.env, "add", "-A")
	runGit(f.t, f.root, f.env, "-c", "commit.gpgsign=false", "commit", "-m", msg)
}

func (f *repoFixture) head() string {
	return runGit(f.t, f.root, f.env, "rev-parse", "HEAD")
}

func (f *repoFixture) session() *sys.Session {
	return sys.NewWith(slices.Clone(f.env), f.root)
}

func (f *repoFixture) input(n int) verify.Input {
	return verify.Input{
		Root:   f.root,
		Repo:   f.repo,
		Config: f.config,
		Intent: f.intent,
		Start:  f.head(),
		N:      n,
	}
}

func intentText(acceptanceExtra []string, feasibility string) string {
	if feasibility == "" {
		feasibility = "- none"
	}
	var acc strings.Builder
	acc.WriteString("- " + project.FeaturePath(slug) + "\n")
	for _, p := range acceptanceExtra {
		acc.WriteString("- " + p + "\n")
	}
	return "# Demo intent\n\nSlug: " + slug + "\nModel: not applicable — none\nAcceptance:\n" + acc.String() +
		"\nDemo body.\n\n## Decisions\n- Keep demo simple. (source: request)\n\n## Source comparison\n- Addressed: demo.\n\n## Tests\n- none: demo\n\n## Feasibility\n" + feasibility + "\n"
}

func newRepoFixture(t *testing.T, withFeature bool) *repoFixture {
	t.Helper()
	root := t.TempDir()
	aux := t.TempDir()
	env, home, tmp := cleanEnv(t)
	runGit(t, root, env, "init", "--quiet", "-b", "main")
	runGit(t, root, env, "config", "user.name", "Spec")
	runGit(t, root, env, "config", "user.email", "spec@example.test")
	runGit(t, root, env, "config", "commit.gpgsign", "false")
	f := &repoFixture{t: t, root: root, aux: aux, callerHome: home, callerTmp: tmp, env: env, repo: git.New(root, env)}
	f.write(".gitignore", ".kogen/local/\n")
	f.write("app.txt", "ok\n")
	f.write(".kogen/project.yaml", "version: 1\ncommands:\n  acceptance:\n    run: 'true'\n")
	if withFeature {
		f.write(project.IntentMDPath(slug), intentText(nil, ""))
		f.write(project.FeaturePath(slug), simpleFeature)
		expected, err := project.ParseGherkin(simpleFeature)
		if err != nil {
			t.Fatal(err)
		}
		f.green = writeNDJSON(t, aux, "green.ndjson", buildReport(project.FeaturePath(slug), expected, reportSpec{}))
		f.red = writeNDJSON(t, aux, "red.ndjson", buildReport(project.FeaturePath(slug), expected, reportSpec{stepStatus: "FAILED", stepMessage: "assertion boom"}))
		f.config = &project.Config{Acceptance: &project.Acceptance{Run: fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shQuote(f.green))}}
	} else {
		f.config = &project.Config{Acceptance: &project.Acceptance{Run: "exit 1"}}
	}
	f.commit("base")
	if withFeature {
		intent, _, err := project.CheckIntent(root, slug, nil)
		if err != nil {
			t.Fatal(err)
		}
		f.intent = intent
	}
	return f
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

type reportSpec struct {
	stepStatus      string
	stepMessage     string
	stepType        string
	repeat          int
	unfinished      bool
	skipScenarios   int
	extraURI        string
	hookFailure     bool
	hookType        string
	secondUndefined bool
	secondAmbiguous bool
	dropStep        bool
	stepArgs        []string
	stepDefURI      string
	stepDefLine     int
}

func buildReport(feature string, scenarios []project.Scenario, sp reportSpec) []map[string]any {
	var children []any
	type ids struct {
		nodes []any
		steps []string
	}
	allIDs := make([]ids, len(scenarios))
	outlineIdx := map[int]int{}
	outlineNodes := map[int]map[string]any{}
	outlineSteps := map[int][]string{}
	for i, sc := range scenarios {
		if sc.Outline != nil {
			olLine := sc.Outline.Line
			if _, ok := outlineIdx[olLine]; !ok {
				sid := fmt.Sprintf("ast-ol-%d", olLine)
				var stList []any
				var stIDs []string
				for j, st := range sc.Steps {
					id := fmt.Sprintf("ast-olst-%d-%d", olLine, j+1)
					stIDs = append(stIDs, id)
					stList = append(stList, map[string]any{"id": id, "location": map[string]any{"line": st.Line}, "keyword": st.Keyword})
				}
				ex := map[string]any{"id": fmt.Sprintf("ast-ex-%d", olLine), "tableBody": []any{}}
				node := map[string]any{"id": sid, "location": map[string]any{"line": olLine}, "steps": stList, "examples": []any{ex}}
				outlineIdx[olLine] = len(children)
				outlineNodes[olLine] = node
				outlineSteps[olLine] = stIDs
				children = append(children, map[string]any{"scenario": node})
			}
			node := outlineNodes[olLine]
			ex := node["examples"].([]any)[0].(map[string]any)
			rowID := fmt.Sprintf("ast-row-%d", i+1)
			ex["tableBody"] = append(ex["tableBody"].([]any), map[string]any{"id": rowID, "location": map[string]any{"line": sc.Line}})
			allIDs[i] = ids{nodes: []any{node["id"], rowID}, steps: outlineSteps[olLine]}
			continue
		}
		sid := fmt.Sprintf("ast-sc-%d", i+1)
		var stList []any
		var stIDs []string
		for j, st := range sc.Steps {
			id := fmt.Sprintf("ast-st-%d-%d", i+1, j+1)
			stIDs = append(stIDs, id)
			stList = append(stList, map[string]any{"id": id, "location": map[string]any{"line": st.Line}, "keyword": st.Keyword})
		}
		allIDs[i] = ids{nodes: []any{sid}, steps: stIDs}
		children = append(children, map[string]any{"scenario": map[string]any{"id": sid, "location": map[string]any{"line": sc.Line}, "steps": stList, "examples": []any{}}})
	}
	msgs := []map[string]any{
		{"gherkinDocument": map[string]any{"uri": feature, "feature": map[string]any{"children": children}}},
	}
	if sp.stepDefURI != "" {
		msgs = append(msgs, map[string]any{"stepDefinition": map[string]any{
			"id":              "def-1",
			"sourceReference": map[string]any{"uri": sp.stepDefURI, "location": map[string]any{"line": sp.stepDefLine}},
		}})
	}
	if sp.hookFailure {
		ht := sp.hookType
		if ht == "" {
			ht = "BEFORE_TEST_RUN"
		}
		msgs = append(msgs,
			map[string]any{"hook": map[string]any{"id": "rh-1", "type": ht, "sourceReference": map[string]any{"uri": "features/steps/h.js", "location": map[string]any{"line": 3}}}},
			map[string]any{"testRunHookStarted": map[string]any{"id": "rhs-1", "hookId": "rh-1"}},
			map[string]any{"testRunHookFinished": map[string]any{"testRunHookStartedId": "rhs-1", "result": map[string]any{"status": "FAILED", "message": "run-hook exploded"}}},
		)
	}
	repeat := max(1, sp.repeat)
	for i, sc := range scenarios {
		if i < sp.skipScenarios {
			continue
		}
		for c := 1; c <= repeat; c++ {
			pfx := fmt.Sprintf("c-%d-%d", i+1, c)
			var psteps, tsteps []any
			var results []map[string]any
			for j, st := range sc.Steps {
				if sp.dropStep && i == 0 && j == len(sc.Steps)-1 {
					continue
				}
				psid := fmt.Sprintf("%s-ps-%d", pfx, j+1)
				tsid := fmt.Sprintf("%s-ts-%d", pfx, j+1)
				stype := sp.stepType
				if stype == "" {
					stype = "Outcome"
					if strings.TrimSpace(st.Keyword) == "Given" {
						stype = "Context"
					} else if strings.TrimSpace(st.Keyword) == "When" {
						stype = "Action"
					}
				}
				psteps = append(psteps, map[string]any{"id": psid, "astNodeIds": []any{allIDs[i].steps[j]}, "text": st.Text, "type": stype})
				ts := map[string]any{"id": tsid, "pickleStepId": psid}
				if j == 0 && len(sp.stepArgs) > 0 {
					var argObjs []any
					for _, a := range sp.stepArgs {
						argObjs = append(argObjs, map[string]any{"group": map[string]any{"value": a}})
					}
					ts["stepMatchArgumentsLists"] = []any{map[string]any{"stepMatchArguments": argObjs}}
				}
				if j == 0 && sp.stepDefURI != "" {
					ts["stepDefinitionIds"] = []any{"def-1"}
				}
				tsteps = append(tsteps, ts)
				status := sp.stepStatus
				if status == "" {
					status = "PASSED"
				}
				if sp.secondUndefined && j == 1 {
					status = "UNDEFINED"
				}
				if sp.secondAmbiguous && j == 1 {
					status = "AMBIGUOUS"
				}
				res := map[string]any{"status": status}
				if sp.stepMessage != "" && status == "FAILED" {
					res["message"] = sp.stepMessage
				}
				results = append(results, map[string]any{"testStepFinished": map[string]any{"testCaseStartedId": pfx + "-started", "testStepId": tsid, "testStepResult": res}})
			}
			msgs = append(msgs,
				map[string]any{"pickle": map[string]any{"id": pfx + "-p", "uri": feature, "name": sc.Name, "astNodeIds": allIDs[i].nodes, "steps": psteps}},
				map[string]any{"testCase": map[string]any{"id": pfx + "-tc", "pickleId": pfx + "-p", "testSteps": tsteps}},
				map[string]any{"testCaseStarted": map[string]any{"id": pfx + "-started", "testCaseId": pfx + "-tc"}},
			)
			msgs = append(msgs, results...)
			if !sp.unfinished {
				msgs = append(msgs, map[string]any{"testCaseFinished": map[string]any{"testCaseStartedId": pfx + "-started", "willBeRetried": false}})
			}
		}
	}
	if sp.extraURI != "" {
		msgs = append(msgs,
			map[string]any{"gherkinDocument": map[string]any{"uri": sp.extraURI, "feature": map[string]any{"children": []any{
				map[string]any{"scenario": map[string]any{"id": "extra-sc", "location": map[string]any{"line": 2}, "steps": []any{
					map[string]any{"id": "extra-st", "location": map[string]any{"line": 3}, "keyword": "Then "},
				}, "examples": []any{}}},
			}}}},
			map[string]any{"pickle": map[string]any{"id": "extra-p", "uri": sp.extraURI, "name": "Extra", "astNodeIds": []any{"extra-sc"}, "steps": []any{
				map[string]any{"id": "extra-ps", "astNodeIds": []any{"extra-st"}, "text": "extra"},
			}}},
			map[string]any{"testCase": map[string]any{"id": "extra-tc", "pickleId": "extra-p", "testSteps": []any{
				map[string]any{"id": "extra-ts", "pickleStepId": "extra-ps"},
			}}},
			map[string]any{"testCaseStarted": map[string]any{"id": "extra-started", "testCaseId": "extra-tc"}},
			map[string]any{"testStepFinished": map[string]any{"testCaseStartedId": "extra-started", "testStepId": "extra-ts", "testStepResult": map[string]any{"status": "PASSED"}}},
			map[string]any{"testCaseFinished": map[string]any{"testCaseStartedId": "extra-started", "willBeRetried": false}},
		)
	}
	return msgs
}

func writeNDJSON(t *testing.T, dir, name string, msgs []map[string]any) string {
	t.Helper()
	var lines []string
	for _, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(b))
	}
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func makeValidPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fakeTools(t *testing.T) verify.Tools {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "@cucumber", "cucumber"), 0o755); err != nil {
		t.Fatal(err)
	}
	return verify.Tools{Node: "/bin/sh", Cucumber: dir}
}

type specLogger struct {
	mu     sync.Mutex
	events []map[string]any
}

func (l *specLogger) Log(ev map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, ev)
}

type world struct {
	suiteByIntent     verify.Pass
	t                 *testing.T
	f                 *repoFixture
	orderTrace        string
	pass              verify.Pass
	tamperedBaseline  verify.Pass
	cohortFailPass    verify.Pass
	cohortSpecPass    verify.Pass
	fixErrEarly       error
	fixErrLast        error
	intactErr         error
	fixTraceEarly     string
	fixTraceLast      string
	modelCacheHome    string
	modelCacheTools   verify.Tools
	modelCacheTrace   string
	modelCacheStarts2 int
	modelCacheStarts3 int
	modelCacheScope2  string
	outlineFeature    string
	outlineExpected   []project.Scenario
	cleanAcc          verify.Acceptance
	faultAccs         map[string]verify.Acceptance
	captureAcc        verify.Acceptance
	captureDirFile    string
	captureReportPath string
	validPNGBytes     []byte
	validPNGSHA       string
	redactor          *verify.Redactor
	redactedOut       string
	envCases          map[string]verify.CommandResult
	envGot            map[string]struct {
		line string
		ok   bool
	}
	diagAccs         map[string]verify.Acceptance
	feedbackOut      string
	readiness        *verify.Readiness
	readinessSetupAt string
	ready            *verify.Ready
	cachedAfterEdits map[string]*verify.Ready
	readinessErrs    []error
	feasErrs         []error
	feasObligations  []verify.Obligation
	feasValidBefore  bool
	feasValidAfter   bool
	feasMutateErrs   []error
	probeResult      verify.ProbeResult
	probeOverlayErrs []error
	requireToolsOk   error
	requireToolsMark string
	requireToolsErr  error
	requireToolsErrs map[string]error
	setupTrace       string
	setupSnapshots   []string
	setupFailErr     error
	stepIntent       *project.Intent
	stepOwn          []string
	stepItems        []verify.StepItem
	stepNpxPass      string
	attemptRoot      string
	attemptRefusal   error
	attemptDirectErr error
	attemptPath      string
	attemptFolders   []string
	prereqEmptyDir   string
	prereqCustomDir  string
	prereqBlockDir   string
	prereqSymDir     string
	prereqBlockErr   error
	prereqSymErr     error
	cucumberDir      string
	cucumberGot      string
	cucumberFallback string
	cucumberWantFB   string
}

type stepFn func(*world)

func checkLeftOutCounts(t *testing.T) {
	t.Helper()
	block := func(i int) verify.CommandResult {
		fill := strings.Repeat(string(rune('a'+i%26)), 900)
		end := "end" + strings.Repeat(string(rune('A'+i%26)), 3)
		return verify.CommandResult{Name: fmt.Sprintf("c%02d", i), Command: "check", Status: 1, Output: fill + "\n" + end}
	}
	render := func(n int) string {
		var checks []verify.CommandResult
		var failing []string
		for i := 0; i < n; i++ {
			checks = append(checks, block(i))
			failing = append(failing, checks[i].Name)
		}
		twin := block(25)
		twin.Name = "twin"
		checks = append(checks, block(25), twin)
		return verify.Pass{N: 1, Clean: true, Checks: checks, Failing: append(failing, "c25", "twin")}.Feedback("accept", "finish")
	}
	one, two := render(1), render(2)
	full := len(one) + 23*(len(two)-len(one))
	got := render(24)
	cut := strings.LastIndex(got, "left out ")
	if cut < 0 {
		t.Fatalf("no left-out notice: %q", got[max(0, len(got)-80):])
	}
	kept := got[:strings.LastIndex(got[:cut], "\n")+1]
	items := 2
	for i := 0; i < 24; i++ {
		if !strings.Contains(kept, "end"+strings.Repeat(string(rune('A'+i)), 3)) {
			items++
		}
	}
	var n, b int
	if _, err := fmt.Sscanf(got[cut:], "left out %d items, %d bytes", &n, &b); err != nil || n != items || b != full-len(kept) {
		t.Fatalf("notice %q: want %d items, %d bytes (%v)", got[cut:], items, full-len(kept), err)
	}
}

func buildSteps() map[string]stepFn {
	return map[string]stepFn{
		`a verification repository with one passing acceptance scenario`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
		},
		`a verification pass runs with checks "ok-1", "fail-2", and "after-3"`: func(w *world) {
			w.orderTrace = filepath.Join(w.f.aux, "clean-order.txt")
			w.f.config.Setup = []string{fmt.Sprintf("printf 'setup-a\\n' >> %s", shQuote(w.orderTrace)), fmt.Sprintf("printf 'setup-b\\n' >> %s", shQuote(w.orderTrace))}
			w.f.config.Acceptance = &project.Acceptance{Run: fmt.Sprintf(`printf 'acceptance\n' >> %s && cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shQuote(w.orderTrace), shQuote(w.f.green))}
			w.f.config.Checks = []project.Check{
				{Name: "ok-1", Run: fmt.Sprintf("printf 'ok-1\\n' >> %s && touch check-marker.txt", shQuote(w.orderTrace))},
				{Name: "fail-2", Run: fmt.Sprintf("printf 'fail-2\\n' >> %s; echo boom; exit 7", shQuote(w.orderTrace))},
				{Name: "after-3", Run: fmt.Sprintf("printf 'after-3\\n' >> %s", shQuote(w.orderTrace))},
			}
			p, err := verify.Verify(context.Background(), w.f.session(), w.f.input(1))
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is not green and failing is "fail-2"`: func(w *world) {
			if w.pass.Green {
				w.t.Fatal("expected pass not green")
			}
			if !slices.Equal(w.pass.Failing, []string{"fail-2"}) {
				w.t.Fatalf("failing=%v want [fail-2]", w.pass.Failing)
			}
			b, err := os.ReadFile(w.orderTrace)
			if err != nil || string(b) != "setup-a\nsetup-b\nacceptance\nok-1\nfail-2\n" {
				w.t.Fatalf("orderTrace=%q err=%v", string(b), err)
			}
		},
		`the pass not_run list is "after-3"`: func(w *world) {
			if !slices.Equal(w.pass.NotRun, []string{"after-3"}) {
				w.t.Fatalf("not_run=%v want [after-3]", w.pass.NotRun)
			}
		},
		`the caller checkout has no marker written by checks`: func(w *world) {
			if _, err := os.Stat(filepath.Join(w.f.root, "check-marker.txt")); !os.IsNotExist(err) {
				w.t.Fatalf("marker leaked into caller checkout: %v", err)
			}
		},
		`a verification pass runs with one check that mutates "app.txt"`: func(w *world) {
			w.f.config.Checks = []project.Check{
				{Name: "mutator", Run: "printf 'mutated\n' > app.txt"},
			}
			p, err := verify.Verify(context.Background(), w.f.session(), w.f.input(2))
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is not green and moved contains "app.txt"`: func(w *world) {
			if w.pass.Green {
				w.t.Fatal("expected mutated pass not green")
			}
			if !slices.Contains(w.pass.Moved, "app.txt") {
				w.t.Fatalf("moved=%v want app.txt", w.pass.Moved)
			}
		},
		`a verification repository without an Intent feature file`: func(w *world) {
			w.f = newRepoFixture(w.t, false)
		},
		`a scenarioless verification pass runs with a failing acceptance command and passing check "lint"`: func(w *world) {
			w.f.config.Acceptance = &project.Acceptance{Run: "exit 1"}
			w.f.config.Checks = []project.Check{{Name: "lint", Run: "true"}}
			in := w.f.input(1)
			in.Scenarioless = true
			in.AcceptanceSuite = &verify.AcceptanceSuite{Location: "nonexistent-suite/", RequireFullCoverage: true}
			p, err := verify.Verify(context.Background(), w.f.session(), in)
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is green and scenarioless is true`: func(w *world) {
			if !w.pass.Green || !w.pass.Scenarioless {
				w.t.Fatalf("green=%v scenarioless=%v failing=%v", w.pass.Green, w.pass.Scenarioless, w.pass.Failing)
			}
		},
		`the pass acceptance has status 0 and 0 scenarios`: func(w *world) {
			if w.pass.Acceptance == nil || w.pass.Acceptance.Status != 0 || w.pass.Acceptance.Passed != 0 || w.pass.Acceptance.Failed != 0 || len(w.pass.Acceptance.Scenarios) != 0 {
				w.t.Fatalf("unexpected acceptance: %#v", w.pass.Acceptance)
			}
		},
		`the pass checks line omits "acceptance" and includes "lint"`: func(w *world) {
			got := w.pass.ChecksLine()
			if strings.Contains(got, "acceptance") || !strings.Contains(got, "lint") {
				w.t.Fatalf("ChecksLine=%q", got)
			}
			if len(w.pass.Checks) != 1 || w.pass.Checks[0].Name != "lint" || w.pass.Checks[0].Status != 0 {
				w.t.Fatalf("checks=%#v", w.pass.Checks)
			}
		},
		`the pass completes for the configured checks without scenarios`: func(w *world) {
			if !w.pass.Complete(w.f.config, nil, nil) {
				w.t.Fatal("expected scenarioless pass to be Complete")
			}
		},
		`a stage verification pass "m1" runs with setup, stage check "true", failing acceptance, and project check "project-check"`: func(w *world) {
			w.f.config.Setup = []string{"true"}
			w.f.config.Acceptance = &project.Acceptance{Run: "exit 1"}
			w.f.config.Checks = []project.Check{{Name: "project-check", Run: "exit 1"}}
			in := w.f.input(1)
			in.Stage = &verify.Stage{ID: "m1", Checks: []string{"true"}}
			p, err := verify.Verify(context.Background(), w.f.session(), in)
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is green, ran setup, skipped acceptance, and executed check names are "stage-m1-1"`: func(w *world) {
			if !w.pass.Green {
				w.t.Fatalf("stage pass not green: %v", w.pass.Failing)
			}
			if len(w.pass.Setup) != 1 || w.pass.Setup[0].Status != 0 || w.pass.Acceptance != nil || len(w.pass.Checks) != 1 || w.pass.Checks[0].Name != "stage-m1-1" {
				w.t.Fatalf("stage pass setup=%#v acc=%#v checks=%#v", w.pass.Setup, w.pass.Acceptance, w.pass.Checks)
			}
		},
		`the pass does not complete for the whole project configuration`: func(w *world) {
			expected, err := project.ParseGherkin(simpleFeature)
			if err != nil {
				w.t.Fatal(err)
			}
			if w.pass.Complete(w.f.config, expected, nil) {
				w.t.Fatal("stage pass must not satisfy Pass.Complete")
			}
		},
		`a green whole pass runs and then has tampered setup, scenarios, model, moved file, not_run, or missing check`: func(w *world) {
			w.f.config.Setup = []string{"true"}
			w.f.config.Acceptance = &project.Acceptance{Run: fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shQuote(w.f.green))}
			w.f.config.Checks = []project.Check{{Name: "one", Run: "true"}, {Name: "two", Run: "true"}}
			p, err := verify.Verify(context.Background(), w.f.session(), w.f.input(2))
			if err != nil {
				w.t.Fatal(err)
			}
			expected, err := project.ParseGherkin(simpleFeature)
			if err != nil {
				w.t.Fatal(err)
			}
			if !p.Complete(w.f.config, expected, nil) {
				w.t.Fatal("baseline green pass did not complete")
			}
			if cl := p.ChecksLine(); !strings.Contains(cl, "acceptance 1/1") {
				w.t.Fatalf("ChecksLine=%q missing acceptance 1/1", cl)
			}
			w.tamperedBaseline = p
		},
		`Pass.Complete rejects every tampered pass`: func(w *world) {
			expected, err := project.ParseGherkin(simpleFeature)
			if err != nil {
				w.t.Fatal(err)
			}
			p := w.tamperedBaseline
			notClean := p
			notClean.Clean = false
			if notClean.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass with Clean=false")
			}
			notGreen := p
			notGreen.Green = false
			if notGreen.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass with Green=false")
			}
			hasFailing := p
			hasFailing.Failing = []string{"one"}
			if hasFailing.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass with Failing")
			}
			noSetup := p
			noSetup.Setup = nil
			if noSetup.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass missing setup")
			}
			if p.Complete(w.f.config, nil, nil) {
				w.t.Fatal("Complete accepted pass with mismatched expected scenarios")
			}
			if p.Complete(w.f.config, expected, &project.ModelSpec{Path: "m.qnt"}) {
				w.t.Fatal("Complete accepted pass with mismatched model state")
			}
			moved := p
			moved.Moved = []string{"app.txt"}
			if moved.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass with Moved")
			}
			notRun := p
			notRun.NotRun = []string{"two"}
			if notRun.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass with NotRun")
			}
			extra := p
			acc := *p.Acceptance
			acc.Scenarios = append(slices.Clone(acc.Scenarios), acc.Scenarios[0])
			extra.Acceptance = &acc
			if extra.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass with an extra scenario")
			}
			failed := p
			failedAcc := *p.Acceptance
			failedAcc.Scenarios = slices.Clone(failedAcc.Scenarios)
			failedAcc.Scenarios[0].Status = "failed"
			failed.Acceptance = &failedAcc
			if failed.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass with a failed scenario")
			}
			miss := p
			miss.Checks = p.Checks[:1]
			if miss.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted pass with missing check")
			}
		},
		`a verification pass runs checks "a", "b", "c", "d" with "d" previously red depending transitively on "c" and "b"`: func(w *world) {
			w.orderTrace = filepath.Join(w.f.aux, "order.txt")
			w.f.config.Setup = []string{fmt.Sprintf("printf 'setup\\n' >> %s", shQuote(w.orderTrace))}
			w.f.config.Checks = []project.Check{
				{Name: "a", Run: fmt.Sprintf("printf 'a\\n' >> %s", shQuote(w.orderTrace))},
				{Name: "b", Run: fmt.Sprintf("printf 'b\\n' >> %s", shQuote(w.orderTrace))},
				{Name: "c", Run: fmt.Sprintf("printf 'c\\n' >> %s", shQuote(w.orderTrace))},
				{Name: "d", Run: fmt.Sprintf("printf 'd\\n' >> %s", shQuote(w.orderTrace))},
			}
			in := w.f.input(1)
			in.PreviousRed = []string{"d"}
			in.Dependencies = map[string][]string{"d": {"c"}, "c": {"b"}}
			p, err := verify.Verify(context.Background(), w.f.session(), in)
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is green`: func(w *world) {
			if !w.pass.Green {
				w.t.Fatalf("expected green pass, failing=%v moved=%v not_run=%v", w.pass.Failing, w.pass.Moved, w.pass.NotRun)
			}
		},
		`the pass pulled forward "d"`: func(w *world) {
			if !slices.Contains(w.pass.PulledForward, "d") {
				w.t.Fatalf("PulledForward=%v want d", w.pass.PulledForward)
			}
		},
		`the pass execution order places "b", "c", "d" in order before "a"`: func(w *world) {
			ib := slices.Index(w.pass.ExecutionOrder, "b")
			ic := slices.Index(w.pass.ExecutionOrder, "c")
			id := slices.Index(w.pass.ExecutionOrder, "d")
			ia := slices.Index(w.pass.ExecutionOrder, "a")
			is := slices.Index(w.pass.ExecutionOrder, "setup-1")
			if is < 0 || ib < 0 || ic < 0 || id < 0 || ia < 0 || !(is < ib && ib < ic && ic < id && id < ia) {
				w.t.Fatalf("ExecutionOrder=%v", w.pass.ExecutionOrder)
			}
			b, err := os.ReadFile(w.orderTrace)
			if err != nil || string(b) != "setup\nb\nc\nd\na\n" {
				w.t.Fatalf("orderTrace=%q err=%v", string(b), err)
			}
		},
		`the pass completes for the configured checks`: func(w *world) {
			expected, err := project.ParseGherkin(simpleFeature)
			if err != nil {
				w.t.Fatal(err)
			}
			if !w.pass.Complete(w.f.config, expected, nil) {
				w.t.Fatal("expected reordered pass to satisfy Complete")
			}
			swapped := w.pass
			swapped.Checks = slices.Clone(w.pass.Checks)
			swapped.Checks[0], swapped.Checks[1] = swapped.Checks[1], swapped.Checks[0]
			if swapped.Complete(w.f.config, expected, nil) {
				w.t.Fatal("Complete accepted reordered checks out of ExecutionOrder")
			}
		},
		`a verification pass runs parallel group "g" where "first" and "second" overlap and pass`: func(w *world) {
			m1 := filepath.Join(w.f.aux, "m1")
			m2 := filepath.Join(w.f.aux, "m2")
			c1 := fmt.Sprintf("touch %s; i=0; while [ ! -f %s ] && [ $i -lt 200 ]; do sleep 0.01; i=$((i+1)); done; test -f %s && sleep 0.05", shQuote(m1), shQuote(m2), shQuote(m2))
			c2 := fmt.Sprintf("touch %s; i=0; while [ ! -f %s ] && [ $i -lt 200 ]; do sleep 0.01; i=$((i+1)); done; test -f %s", shQuote(m2), shQuote(m1), shQuote(m1))
			w.f.config.Checks = []project.Check{
				{Name: "first", Run: c1, ParallelGroup: "g"},
				{Name: "second", Run: c2, ParallelGroup: "g"},
			}
			p, err := verify.Verify(context.Background(), w.f.session(), w.f.input(1))
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is green and executed check names are "first, second"`: func(w *world) {
			if !w.pass.Green {
				w.t.Fatalf("parallel pass not green: failing=%v", w.pass.Failing)
			}
			var got []string
			for _, c := range w.pass.Checks {
				got = append(got, c.Name)
			}
			if !slices.Equal(got, []string{"first", "second"}) {
				w.t.Fatalf("checks=%v want [first second]", got)
			}
		},
		`a verification pass runs parallel group "g" where "first" fails while "second" is running or already finished`: func(w *world) {
			started := filepath.Join(w.f.aux, "second-started")
			c1 := fmt.Sprintf("i=0; while [ ! -f %s ] && [ $i -lt 200 ]; do sleep 0.01; i=$((i+1)); done; exit 1", shQuote(started))
			c2 := fmt.Sprintf("touch %s; sleep 5", shQuote(started))
			w.f.config.Checks = []project.Check{
				{Name: "first", Run: c1, ParallelGroup: "g"},
				{Name: "second", Run: c2, ParallelGroup: "g"},
				{Name: "after", Run: "true"},
			}
			p, err := verify.Verify(context.Background(), w.f.session(), w.f.input(2))
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
			w.cohortFailPass = p

			finished := filepath.Join(w.f.aux, "second-done")
			s1 := fmt.Sprintf("i=0; while [ ! -f %s ] && [ $i -lt 200 ]; do sleep 0.01; i=$((i+1)); done; sleep 0.05; exit 1", shQuote(finished))
			s2 := fmt.Sprintf("touch %s", shQuote(finished))
			w.f.config.Checks = []project.Check{
				{Name: "first", Run: s1, ParallelGroup: "g"},
				{Name: "second", Run: s2, ParallelGroup: "g"},
				{Name: "after", Run: "true"},
			}
			sp, err := verify.Verify(context.Background(), w.f.session(), w.f.input(3))
			if err != nil {
				w.t.Fatal(err)
			}
			w.cohortSpecPass = sp
		},
		`the pass is not green and failing is "first"`: func(w *world) {
			if w.pass.Green || w.cohortSpecPass.Green {
				w.t.Fatal("expected cohort passes not green")
			}
			if !slices.Equal(w.pass.Failing, []string{"first"}) || !slices.Equal(w.cohortSpecPass.Failing, []string{"first"}) {
				w.t.Fatalf("failing=%v / %v want [first]", w.pass.Failing, w.cohortSpecPass.Failing)
			}
			if !slices.Equal(w.pass.NotRun, []string{"after"}) || !slices.Equal(w.cohortSpecPass.NotRun, []string{"after"}) {
				w.t.Fatalf("not_run=%v / %v want [after]", w.pass.NotRun, w.cohortSpecPass.NotRun)
			}
		},
		`the pass records "second" in cancelled when still running and in speculative when already finished`: func(w *world) {
			hasName := func(list []verify.CommandResult, name string) bool {
				for _, r := range list {
					if r.Name == name {
						return true
					}
				}
				return false
			}
			if !hasName(w.cohortFailPass.Cancelled, "second") {
				w.t.Fatalf("second missing from cancelled=%v speculative=%v", w.cohortFailPass.Cancelled, w.cohortFailPass.Speculative)
			}
			if !hasName(w.cohortSpecPass.Speculative, "second") {
				w.t.Fatalf("second missing from speculative=%v cancelled=%v", w.cohortSpecPass.Speculative, w.cohortSpecPass.Cancelled)
			}
		},
		`Pass.Complete rejects the cohort failure passes`: func(w *world) {
			expected, err := project.ParseGherkin(simpleFeature)
			if err != nil {
				w.t.Fatal(err)
			}
			for name, base := range map[string]verify.Pass{"cancelled": w.cohortFailPass, "speculative": w.cohortSpecPass} {
				fakeGreen := base
				fakeGreen.Green = true
				fakeGreen.Failing = nil
				fakeGreen.NotRun = nil
				fakeGreen.Checks = []verify.CommandResult{
					{Name: "first", Command: w.f.config.Checks[0].Run, Status: 0},
					{Name: "second", Command: w.f.config.Checks[1].Run, Status: 0},
					{Name: "after", Command: w.f.config.Checks[2].Run, Status: 0},
				}
				if fakeGreen.Complete(w.f.config, expected, nil) {
					w.t.Fatalf("Complete accepted pass with %s work", name)
				}
			}
		},
		`a verification repository with maintained spec "spec/app.md" and implementation "src/app.go"`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.f.write("spec/app.md", "v1\n")
			w.f.write("src/app.go", "package app\n")
			w.f.commit("add spec and impl")
		},
		`no implementation path changes and a pass runs with RequireUpdate true`: func(w *world) {
			w.f.write("notes.txt", "doc\n")
			in := w.f.input(1)
			in.MaintainedSpecs = &verify.MaintainedSpecs{
				Specs:          []string{"spec/app.md"},
				Implementation: []string{"src/app.go"},
				RequireUpdate:  true,
			}
			p, err := verify.Verify(context.Background(), w.f.session(), in)
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`"src/app.go" changes alone and a pass runs with RequireUpdate true`: func(w *world) {
			w.f.write("src/app.go", "package app\nvar x = 1\n")
			inOpt := w.f.input(2)
			inOpt.MaintainedSpecs = &verify.MaintainedSpecs{
				Specs:          []string{"spec/app.md"},
				Implementation: []string{"src/app.go"},
				RequireUpdate:  false,
			}
			pOpt, err := verify.Verify(context.Background(), w.f.session(), inOpt)
			if err != nil {
				w.t.Fatal(err)
			}
			if !pOpt.Green || pOpt.SpecUpdate == nil || !pOpt.SpecUpdate.SpecsNotUpdated {
				w.t.Fatalf("optional RequireUpdate=false: green=%v specUpdate=%#v", pOpt.Green, pOpt.SpecUpdate)
			}
			in := w.f.input(3)
			in.MaintainedSpecs = &verify.MaintainedSpecs{
				Specs:          []string{"spec/app.md"},
				Implementation: []string{"src/app.go"},
				RequireUpdate:  true,
			}
			p, err := verify.Verify(context.Background(), w.f.session(), in)
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is not green and specs_not_updated is true`: func(w *world) {
			if w.pass.Green || w.pass.SpecUpdate == nil || !w.pass.SpecUpdate.SpecsNotUpdated {
				w.t.Fatalf("green=%v specUpdate=%#v", w.pass.Green, w.pass.SpecUpdate)
			}
		},
		`the pass failing list and feedback include the spec update notice`: func(w *world) {
			notice := w.pass.SpecUpdate.Notice()
			if notice == "" || !slices.Contains(w.pass.Failing, notice) {
				w.t.Fatalf("failing=%v missing notice %q", w.pass.Failing, notice)
			}
			fb := w.pass.Feedback("accept", "finish")
			if !strings.Contains(fb, notice) {
				w.t.Fatalf("feedback missing notice %q:\n%s", notice, fb)
			}
		},
		`"spec/app.md" also changes and a pass runs with RequireUpdate true`: func(w *world) {
			w.f.write("spec/app.md", "v2\n")
			in := w.f.input(4)
			in.MaintainedSpecs = &verify.MaintainedSpecs{
				Specs:          []string{"spec/app.md"},
				Implementation: []string{"src/app.go"},
				RequireUpdate:  true,
			}
			p, err := verify.Verify(context.Background(), w.f.session(), in)
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is green and specs_not_updated is false`: func(w *world) {
			if !w.pass.Green || w.pass.SpecUpdate == nil || w.pass.SpecUpdate.SpecsNotUpdated {
				w.t.Fatalf("green=%v specUpdate=%#v failing=%v", w.pass.Green, w.pass.SpecUpdate, w.pass.Failing)
			}
		},
		`a verification repository with two fixers for earlier and last-fixer Intact checks`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.fixTraceEarly = filepath.Join(w.f.aux, "fix-early.log")
			w.fixTraceLast = filepath.Join(w.f.aux, "fix-last.log")
			w.intactErr = sys.Fail("candidate", "baseline_changed", "protected file changed", 1)
		},
		`verify.Fix runs with an earlier Intact error and with a last-fixer Intact error`: func(w *world) {
			w.f.config.Fix = []string{
				fmt.Sprintf("printf '1\\n' >> %s && printf 'in-checkout\\n' > fix-cwd.txt", shQuote(w.fixTraceEarly)),
				fmt.Sprintf("printf '2\\n' >> %s", shQuote(w.fixTraceEarly)),
			}
			in1 := w.f.input(1)
			in1.Intact = func() error { return w.intactErr }
			w.fixErrEarly = verify.Fix(context.Background(), w.f.session(), in1)

			w.f.config.Fix = []string{
				fmt.Sprintf("printf '1\\n' >> %s", shQuote(w.fixTraceLast)),
				fmt.Sprintf("printf '2\\n' >> %s", shQuote(w.fixTraceLast)),
			}
			calls := 0
			in2 := w.f.input(2)
			in2.Intact = func() error {
				calls++
				if calls == 2 {
					return w.intactErr
				}
				return nil
			}
			w.fixErrLast = verify.Fix(context.Background(), w.f.session(), in2)
		},
		`verify.Fix returns the Intact error in both cases`: func(w *world) {
			if !errors.Is(w.fixErrEarly, w.intactErr) {
				w.t.Fatalf("fixErrEarly=%v want %v", w.fixErrEarly, w.intactErr)
			}
			if !errors.Is(w.fixErrLast, w.intactErr) {
				w.t.Fatalf("fixErrLast=%v want %v", w.fixErrLast, w.intactErr)
			}
			cwdMark, err := os.ReadFile(filepath.Join(w.f.root, "fix-cwd.txt"))
			if err != nil || string(cwdMark) != "in-checkout\n" {
				w.t.Fatalf("fixer did not run in checkout: %q err=%v", string(cwdMark), err)
			}
		},
		`the second fixer runs in order only when the first Intact check passes`: func(w *world) {
			b1, err := os.ReadFile(w.fixTraceEarly)
			if err != nil || string(b1) != "1\n" {
				w.t.Fatalf("early fix trace=%q err=%v want 1", string(b1), err)
			}
			b2, err := os.ReadFile(w.fixTraceLast)
			if err != nil || string(b2) != "1\n2\n" {
				w.t.Fatalf("last fix trace=%q err=%v want 1 then 2", string(b2), err)
			}
		},
		`a verification repository with a stand-in Quint model and isolated host cache`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.modelCacheHome = w.t.TempDir()
			w.modelCacheTrace = filepath.Join(w.f.aux, "quint-starts")
			toolsDir := w.t.TempDir()
			lib := filepath.Join(toolsDir, "node_modules")
			node := filepath.Join(toolsDir, "node")
			quint := filepath.Join(lib, "@informalsystems/quint/dist/src/cli.js")
			for path, content := range map[string]string{
				node: "#!/bin/sh\nif [ \"$1\" = --version ]; then echo v24.0.0; exit 0; fi\nexec /bin/sh \"$@\"\n",
				filepath.Join(lib, "@informalsystems/quint/package.json"): `{"name":"@informalsystems/quint"}`,
				quint: fmt.Sprintf("echo \"$2\" >> '%s'\nexit 0\n", w.modelCacheTrace),
			} {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					w.t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
					w.t.Fatal(err)
				}
			}
			w.modelCacheTools = verify.Tools{Node: node, Quint: quint}
			w.f.write("specs/types.qnt", "module types {}\n")
			w.f.write("specs/alpha.qnt", "module alpha {\n  import types.* from \"./types\"\n}\n")
			w.f.commit("add model")
		},
		`two separate Builds verify the unchanged model and a third Build edits an imported model file`: func(w *world) {
			env := append(slices.Clone(w.f.env), "HOME="+w.modelCacheHome)
			runPass := func() (int, string) {
				_ = os.Remove(w.modelCacheTrace)
				log := &specLogger{}
				in := w.f.input(1)
				in.RunDir = w.t.TempDir()
				in.Tools = w.modelCacheTools
				in.Log = log
				in.MaintainedModels = []project.ModelSpec{{Path: "specs/alpha.qnt", Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"}}
				p, err := verify.Verify(context.Background(), sys.NewWith(env, w.f.root), in)
				if err != nil || !p.Green {
					w.t.Fatalf("verify pass failed: green=%v err=%v", p.Green, err)
				}
				starts := 0
				if raw, err := os.ReadFile(w.modelCacheTrace); err == nil {
					starts = len(strings.Fields(string(raw)))
				}
				scope := ""
				for _, ev := range log.events {
					if ev["event"] == "model_reused" {
						scope, _ = ev["scope"].(string)
					}
				}
				return starts, scope
			}
			starts1, _ := runPass()
			if starts1 == 0 {
				w.t.Fatal("first Build did not start Quint")
			}
			w.modelCacheStarts2, w.modelCacheScope2 = runPass()
			w.f.write("specs/types.qnt", "module types { val X = 1 }\n")
			w.modelCacheStarts3, _ = runPass()
		},
		`the second Build reuses the host cache with zero Quint starts`: func(w *world) {
			if w.modelCacheStarts2 != 0 || w.modelCacheScope2 != "host" {
				w.t.Fatalf("second Build starts=%d scope=%q, want 0 and host", w.modelCacheStarts2, w.modelCacheScope2)
			}
		},
		`the third Build runs Quint again on the changed import`: func(w *world) {
			if w.modelCacheStarts3 == 0 {
				w.t.Fatal("third Build did not run Quint after imported file changed")
			}
		},
		`a feature with an expanded outline and a regular scenario`: func(w *world) {
			w.outlineFeature = "Feature: Outlines\n" +
				"  Scenario Outline: Pair\n" +
				"    Given value <v>\n" +
				"    Then output <v>\n" +
				"    Examples:\n" +
				"      | v |\n" +
				"      | a |\n" +
				"      | b |\n" +
				"  Scenario: Single\n" +
				"    Given ready\n" +
				"    Then done\n"
			exp, err := project.ParseGherkin(w.outlineFeature)
			if err != nil {
				w.t.Fatal(err)
			}
			w.outlineExpected = exp
		},
		`Account checks a clean report matching every expected scenario`: func(w *world) {
			dir := w.t.TempDir()
			rep := writeNDJSON(w.t, dir, "clean.ndjson", buildReport("features/test.feature", w.outlineExpected, reportSpec{}))
			w.cleanAcc = verify.Account(dir, "features/test.feature", w.outlineExpected, rep, 0, "")
		},
		`accounting reports 0 problems and 3 passed scenarios`: func(w *world) {
			if len(w.cleanAcc.Problems) != 0 || w.cleanAcc.Passed != 3 || w.cleanAcc.Failed != 0 {
				w.t.Fatalf("cleanAcc=%#v", w.cleanAcc)
			}
		},
		`Account checks reports with missing, duplicate, unexpected, incomplete, nonzero-exit, failed-hook, and undefined-step faults`: func(w *world) {
			dir := w.t.TempDir()
			w.faultAccs = map[string]verify.Acceptance{}
			runCase := func(name string, sp reportSpec, exit int) {
				rep := writeNDJSON(w.t, dir, name+".ndjson", buildReport("features/test.feature", w.outlineExpected, sp))
				w.faultAccs[name] = verify.Account(dir, "features/test.feature", w.outlineExpected, rep, exit, "err-out")
			}
			other := writeNDJSON(w.t, dir, "other.ndjson", buildReport("features/other.feature", w.outlineExpected, reportSpec{}))
			w.faultAccs["other_feature"] = verify.Account(dir, "features/test.feature", w.outlineExpected, other, 0, "err-out")
			runCase("missing", reportSpec{skipScenarios: 1}, 0)
			runCase("duplicate", reportSpec{repeat: 2}, 0)
			runCase("unexpected", reportSpec{extraURI: "features/extra.feature"}, 0)
			runCase("incomplete", reportSpec{unfinished: true}, 0)
			runCase("step_coverage", reportSpec{dropStep: true}, 0)
			runCase("nonzero", reportSpec{}, 2)
			runCase("hook", reportSpec{hookFailure: true, hookType: "BEFORE_TEST_RUN"}, 0)
			runCase("after_hook", reportSpec{hookFailure: true, hookType: "AFTER_TEST_RUN"}, 0)
			runCase("undefined", reportSpec{stepStatus: "FAILED", stepMessage: "boom", secondUndefined: true}, 1)
			runCase("ambiguous", reportSpec{stepStatus: "FAILED", stepMessage: "boom", secondAmbiguous: true}, 1)
		},
		`every accounting fault produces a problem`: func(w *world) {
			for name, acc := range w.faultAccs {
				if len(acc.Problems) == 0 {
					w.t.Fatalf("fault %q produced no problems", name)
				}
			}
			if w.faultAccs["missing"].Scenarios[0].Status != "missing" {
				w.t.Fatalf("missing status=%q", w.faultAccs["missing"].Scenarios[0].Status)
			}
			if w.faultAccs["other_feature"].Scenarios[0].Status != "missing" {
				w.t.Fatalf("other feature status=%q", w.faultAccs["other_feature"].Scenarios[0].Status)
			}
			if w.faultAccs["duplicate"].Scenarios[0].Status != "duplicate" {
				w.t.Fatalf("duplicate status=%q", w.faultAccs["duplicate"].Scenarios[0].Status)
			}
			if w.faultAccs["incomplete"].Scenarios[0].Status != "report_invalid" {
				w.t.Fatalf("incomplete status=%q", w.faultAccs["incomplete"].Scenarios[0].Status)
			}
			if w.faultAccs["step_coverage"].Scenarios[0].Status != "report_invalid" {
				w.t.Fatalf("step_coverage status=%q", w.faultAccs["step_coverage"].Scenarios[0].Status)
			}
			if !strings.Contains(w.faultAccs["hook"].Problems[0], "run-hook exploded") || !strings.Contains(w.faultAccs["after_hook"].Problems[0], "run-hook exploded") {
				w.t.Fatalf("hook problems=%v / %v", w.faultAccs["hook"].Problems, w.faultAccs["after_hook"].Problems)
			}
		},
		`the undefined step stays recorded in BindingProblems despite a prior failure`: func(w *world) {
			if len(w.faultAccs["undefined"].BindingProblems) == 0 {
				w.t.Fatalf("expected BindingProblems for undefined step, got %#v", w.faultAccs["undefined"])
			}
			if len(w.faultAccs["ambiguous"].BindingProblems) == 0 {
				w.t.Fatalf("expected BindingProblems for ambiguous step, got %#v", w.faultAccs["ambiguous"])
			}
		},
		`RunAcceptance runs a command writing valid PNG, invalid PNG, text file, symlink, and nested PNG into KOGEN_CAPTURE_DIR`: func(w *world) {
			w.validPNGBytes = makeValidPNG(w.t)
			sum := sha256.Sum256(w.validPNGBytes)
			w.validPNGSHA = hex.EncodeToString(sum[:])
			srcPNG := filepath.Join(w.f.aux, "good.png")
			if err := os.WriteFile(srcPNG, w.validPNGBytes, 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.captureDirFile = filepath.Join(w.f.aux, "capdir.txt")
			cmd := fmt.Sprintf(
				`printf '%%s' "$KOGEN_CAPTURE_DIR" > %s && cp %s "$KOGEN_ACCEPTANCE_REPORT" && cp %s "$KOGEN_CAPTURE_DIR/screen.png" && printf 'not-a-png' > "$KOGEN_CAPTURE_DIR/bad.png" && printf 'txt' > "$KOGEN_CAPTURE_DIR/notes.txt" && ln -s %s "$KOGEN_CAPTURE_DIR/link.png" && mkdir -p "$KOGEN_CAPTURE_DIR/sub" && cp %s "$KOGEN_CAPTURE_DIR/sub/nested.png" && cp %s "$KOGEN_CAPTURE_DIR/shot.txt"`,
				shQuote(w.captureDirFile), shQuote(w.f.green), shQuote(srcPNG), shQuote(srcPNG), shQuote(srcPNG), shQuote(srcPNG),
			)
			w.captureReportPath = filepath.Join(w.f.aux, "run-dir", "acceptance-1.ndjson")
			acc, err := verify.RunAcceptance(context.Background(), w.f.session(), w.f.root, verify.Tools{}, slug, cmd, w.captureReportPath, nil, nil)
			if err != nil {
				w.t.Fatal(err)
			}
			w.captureAcc = acc
			next, err := verify.RunAcceptance(context.Background(), w.f.session(), w.f.root, verify.Tools{}, slug, fmt.Sprintf(`printf '%%s' "$KOGEN_CAPTURE_DIR" > %s && cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shQuote(w.captureDirFile+".next"), shQuote(w.f.green)), w.captureReportPath, nil, nil)
			if err != nil {
				w.t.Fatal(err)
			}
			first, errFirst := os.ReadFile(w.captureDirFile)
			second, errSecond := os.ReadFile(w.captureDirFile + ".next")
			if errFirst != nil || errSecond != nil || string(first) == string(second) || next.Captures != nil {
				w.t.Fatalf("KOGEN_CAPTURE_DIR not fresh: %#v", next.Captures)
			}
		},
		`Captures.Kept contains only the valid PNG with matching SHA256 and size inside custody outside the checkout`: func(w *world) {
			capDirB, err := os.ReadFile(w.captureDirFile)
			if err != nil || len(capDirB) == 0 {
				w.t.Fatalf("KOGEN_CAPTURE_DIR missing: err=%v", err)
			}
			if strings.HasPrefix(string(capDirB), w.f.root+string(filepath.Separator)) || string(capDirB) == w.f.root {
				w.t.Fatalf("KOGEN_CAPTURE_DIR %q inside checkout %q", string(capDirB), w.f.root)
			}
			if w.captureAcc.Captures == nil || len(w.captureAcc.Captures.Kept) != 1 {
				w.t.Fatalf("captures=%#v", w.captureAcc.Captures)
			}
			k := w.captureAcc.Captures.Kept[0]
			if k.Name != "screen.png" || k.SHA256 != w.validPNGSHA || k.Size != int64(len(w.validPNGBytes)) {
				w.t.Fatalf("kept=%#v", k)
			}
			if strings.HasPrefix(k.Path, w.f.root+string(filepath.Separator)) {
				w.t.Fatalf("custody path %q inside checkout %q", k.Path, w.f.root)
			}
			custodyDir := filepath.Dir(k.Path)
			if filepath.Dir(custodyDir) != filepath.Dir(w.captureReportPath) {
				w.t.Fatalf("custody dir %q not beside report %q", custodyDir, w.captureReportPath)
			}
			if fi, err := os.Stat(k.Path); err != nil || fi.Mode().Perm()&0o077 != 0 {
				w.t.Fatalf("custody file perms: err=%v mode=%v", err, fi)
			}
			if dfi, err := os.Stat(custodyDir); err != nil || dfi.Mode().Perm()&0o077 != 0 {
				w.t.Fatalf("custody dir perms: err=%v mode=%v", err, dfi)
			}
			got, err := os.ReadFile(k.Path)
			if err != nil || !bytes.Equal(got, w.validPNGBytes) {
				w.t.Fatalf("custody bytes mismatch: err=%v", err)
			}
			for _, excluded := range []string{"bad.png", "notes.txt", "link.png", "sub"} {
				if _, err := os.Lstat(filepath.Join(custodyDir, excluded)); !os.IsNotExist(err) {
					w.t.Fatalf("ignored capture %q copied into custody", excluded)
				}
			}
		},
		`Captures.Ignored records the invalid PNG, text file, symlink, and nested PNG`: func(w *world) {
			names := map[string]string{}
			for _, ig := range w.captureAcc.Captures.Ignored {
				names[ig.Name] = ig.Reason
			}
			for _, want := range []string{"bad.png", "notes.txt", "shot.txt", "link.png", "sub/nested.png"} {
				if _, ok := names[want]; !ok {
					w.t.Fatalf("missing ignored entry %q in %#v", want, names)
				}
			}
		},
		`a Redactor with 8-byte env secrets, a 7-byte env value, and a saved credential file`: func(w *world) {
			home := w.t.TempDir()
			credDir := filepath.Join(home, ".kogen", "credentials")
			if err := os.MkdirAll(credDir, 0o700); err != nil {
				w.t.Fatal(err)
			}
			cred := `{"access_token":"cred8sec","short_key":"tiny123","region":"northwest1"}`
			if err := os.WriteFile(filepath.Join(credDir, "p.json"), []byte(cred), 0o600); err != nil {
				w.t.Fatal(err)
			}
			env := []string{
				"MY_TOKEN=tok8byte",
				"MY_KEY=key8byte",
				"MY_PASSWORD=pwd8byte",
				"MY_SECRET=sec8byte",
				"my_token=lowr8byt",
				"SHORT_KEY=abc1234",
				"PUBLIC_ENV=pubvalue123",
			}
			w.redactor = verify.NewRedactor(env, home)
		},
		`Redact processes text containing those secrets, an Authorization header, a Bearer token, a labeled secret assignment, a secret option, and invalid UTF-8`: func(w *world) {
			raw := "t=tok8byte k=key8byte p=pwd8byte s=sec8byte cred=cred8sec short=abc1234 cshort=tiny123 pub=pubvalue123 Authorization: Basic dXNlcjpwYXNz Bearer tok_abcdef1234 db_password=labpass99 --api-token secretval99 passwd=labpw12345 low=lowr8byt where=northwest1 bad=\xff"
			w.redactedOut = w.redactor.Redact(raw)
		},
		`the 8-byte env secrets, credential secrets, Authorization value, Bearer token, labeled assignment, and secret option are masked as "[REDACTED]"`: func(w *world) {
			for _, leaked := range []string{"tok8byte", "key8byte", "pwd8byte", "sec8byte", "cred8sec", "dXNlcjpwYXNz", "tok_abcdef1234", "labpass99", "secretval99", "labpw12345", "lowr8byt"} {
				if strings.Contains(w.redactedOut, leaked) {
					w.t.Fatalf("secret %q leaked in %q", leaked, w.redactedOut)
				}
			}
			for _, want := range []string{
				"t=" + verify.Redacted,
				"k=" + verify.Redacted,
				"p=" + verify.Redacted,
				"s=" + verify.Redacted,
				"cred=" + verify.Redacted,
				"low=" + verify.Redacted,
				"db_password=" + verify.Redacted,
			} {
				if !strings.Contains(w.redactedOut, want) {
					w.t.Fatalf("missing %q in %q", want, w.redactedOut)
				}
			}
		},
		`the short env value and short credential value stay unmasked`: func(w *world) {
			if !strings.Contains(w.redactedOut, "short=abc1234") || !strings.Contains(w.redactedOut, "cshort=tiny123") || !strings.Contains(w.redactedOut, "where=northwest1") || !strings.Contains(w.redactedOut, "pub=pubvalue123") {
				w.t.Fatalf("short or non-secret values masked in %q", w.redactedOut)
			}
		},
		`invalid UTF-8 becomes U+FFFD`: func(w *world) {
			if !utf8.ValidString(w.redactedOut) || !strings.Contains(w.redactedOut, "\uFFFD") {
				w.t.Fatalf("invalid UTF-8 not replaced in %q", w.redactedOut)
			}
		},
		`check results for Go timeout panic, disk quota, memory exhaustion, DNS failure, shell/dash/env/launcher not found, multi-line failure, zero exit, and indented failure inside a Go test`: func(w *world) {
			w.envCases = map[string]verify.CommandResult{
				"timeout":          {Name: "t", Status: 2, Output: "panic: test timed out after 10m0s\n"},
				"quota":            {Name: "t", Status: 1, Output: "write out: disk quota exceeded\n"},
				"memory":           {Name: "t", Status: 1, Output: "fatal error: runtime: out of memory\n"},
				"dns":              {Name: "t", Status: 1, Output: "dial tcp: lookup proxy.golang.org: no such host\n"},
				"shell":            {Name: "t", Status: 127, Output: "sh: 1: cargo: command not found\n"},
				"dash":             {Name: "t", Status: 127, Output: "sh: 1: cargo: not found\n"},
				"env":              {Name: "t", Status: 127, Output: "env: 'cargo': No such file or directory\n"},
				"launcher":         {Name: "t", Status: 1, Output: `exec: "cargo": executable file not found in $PATH` + "\n"},
				"first_wins":       {Name: "t", Status: 1, Output: "ok line\nwrite out: disk quota exceeded\ndial tcp: lookup proxy.golang.org: no such host\n"},
				"files":            {Name: "t", Status: 1, Output: "open go.mod: too many open files\n"},
				"zero":             {Name: "t", Status: 0, Output: "no space left on device\n"},
				"ordinary":         {Name: "t", Status: 1, Output: "compile error: expected ';' at main.go:12\n"},
				"test_noise":       {Name: "t", Status: 1, Output: "--- FAIL: TestDemo (0.01s)\n    demo_test.go:10: no space left on device\nFAIL\n"},
				"indented_timeout": {Name: "t", Status: 1, Output: "--- FAIL: TestDemo (0.01s)\n    panic: test timed out after 5m0s\nFAIL\n"},
				"test_real_timout": {Name: "t", Status: 2, Output: "--- FAIL: TestDemo (0.01s)\npanic: test timed out after 5m0s\n"},
			}
		},
		`EnvFailure classifies each result`: func(w *world) {
			w.envGot = map[string]struct {
				line string
				ok   bool
			}{}
			for k, cr := range w.envCases {
				line, ok := verify.EnvFailure(cr)
				w.envGot[k] = struct {
					line string
					ok   bool
				}{line: line, ok: ok}
			}
		},
		`every real infrastructure failure is detected and the first matching line wins`: func(w *world) {
			for _, k := range []string{"timeout", "quota", "memory", "dns", "shell", "dash", "env", "launcher", "files"} {
				if !w.envGot[k].ok || w.envGot[k].line == "" {
					w.t.Fatalf("case %q not detected: %#v", k, w.envGot[k])
				}
			}
			if !w.envGot["first_wins"].ok || w.envGot["first_wins"].line != "write out: disk quota exceeded" {
				w.t.Fatalf("first_wins=%#v want disk quota line", w.envGot["first_wins"])
			}
		},
		`the zero-status check and non-timeout indented test failure return no match`: func(w *world) {
			for _, k := range []string{"zero", "ordinary", "test_noise", "indented_timeout"} {
				if w.envGot[k].ok {
					w.t.Fatalf("%s matched: %q", k, w.envGot[k].line)
				}
			}
		},
		`an unindented Go timeout panic inside a test block is still detected`: func(w *world) {
			if !w.envGot["test_real_timout"].ok {
				w.t.Fatal("unindented timeout panic inside test block was missed")
			}
		},
		`Cucumber reports for missing and skipped named Go tests, a quoted -run without Go output, passing Minitest and ExUnit summaries, an invalidated ExUnit summary, a literal regex filter, and negative tests expecting failure`: func(w *world) {
			dir := w.t.TempDir()
			feat := "Feature: Diag\n  Scenario: Check\n    Then verify output\n"
			exp, err := project.ParseGherkin(feat)
			if err != nil {
				w.t.Fatal(err)
			}
			w.diagAccs = map[string]verify.Acceptance{}
			add := func(name string, sp reportSpec) {
				rep := writeNDJSON(w.t, dir, name+".ndjson", buildReport("features/diag.feature", exp, sp))
				w.diagAccs[name] = verify.Account(dir, "features/diag.feature", exp, rep, 1, "")
			}
			add("missing_go", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "go test -v ./pkg -run ^TestFromFlag$\ntesting: warning: no tests to run\nPASS\nok  \tmod/pkg\t0.01s\n",
				stepArgs:    []string{"TestFromArg", "./pkg"},
				stepDefURI:  "features/steps/s.js",
				stepDefLine: 12,
			})
			add("skipped_go", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "=== RUN   TestSkipped\n--- SKIP: TestSkipped (0.00s)\nPASS\nok  \tmod/pkg\t0.01s\n",
				stepArgs:    []string{"TestSkipped", "./pkg"},
				stepDefURI:  "features/steps/s.js",
				stepDefLine: 20,
			})
			add("quoted_run", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "plain assertion failed: command text mentions -run ^TestQuoted$ without running go",
			})
			add("minitest_pass", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "assertion failed\n2 runs, 4 assertions, 0 failures, 0 errors, 0 skips",
			})
			add("exunit_pass", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "assertion failed\n2 tests, 0 failures",
			})
			add("exunit_invalid", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "exunit output\n3 tests, 0 failures, 1 invalid, 1 skipped",
			})
			add("minitest_regex", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "Run options: -n ^test_one$\n0 runs, 0 assertions, 0 failures, 0 errors, 0 skips",
			})
			add("minitest_unanchored", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "Run options: -n test_one\n0 runs, 0 assertions, 0 failures, 0 errors, 0 skips",
			})
			add("late_header", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "assertion failed\nexpected non-zero exit status from guard\n2 tests, 0 failures",
			})
			add("ran_go", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "=== RUN   TestRan\n--- FAIL: TestRan (0.01s)\n    x_test.go:5: boom\nFAIL\nFAIL\tmod/pkg\t0.01s\n",
				stepArgs:    []string{"TestRan", "./pkg"},
				stepDefURI:  "features/steps/s.js",
				stepDefLine: 24,
			})
			add("minitest_fail", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "assertion failed\n2 runs, 4 assertions, 1 failures, 0 errors, 0 skips",
			})
			add("exunit_fail", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "assertion failed\n2 tests, 1 failure",
			})
			add("negative_minitest", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "expected non-zero exit status from guard\n1 runs, 1 assertions, 0 failures, 0 errors, 0 skips",
			})
			add("negative_exunit", reportSpec{
				stepStatus:  "FAILED",
				stepMessage: "expected non-zero exit status from guard\n2 tests, 0 failures",
			})
		},
		`Account analyzes each report`: func(w *world) {
			if len(w.diagAccs) != 14 {
				w.t.Fatalf("expected 14 diagnostic reports, got %d", len(w.diagAccs))
			}
		},
		`missing Go tests populate Unwritten and feedback while skipped tests append diagnostics without Unwritten`: func(w *world) {
			acc := w.diagAccs["missing_go"]
			if len(acc.Scenarios) != 1 || len(acc.Scenarios[0].Unwritten) != 2 {
				w.t.Fatalf("missing_go unwritten=%#v", acc.Scenarios)
			}
			joined := strings.Join(acc.Scenarios[0].Unwritten, "\n")
			if !strings.Contains(joined, "TestFromArg") || !strings.Contains(joined, "TestFromFlag") {
				w.t.Fatalf("missing_go unwritten=%#v", acc.Scenarios[0].Unwritten)
			}
			for _, u := range acc.Scenarios[0].Unwritten {
				if !strings.Contains(acc.Problems[0], u) {
					w.t.Fatalf("missing_go problem=%q missing %q", acc.Problems[0], u)
				}
			}
			sk := w.diagAccs["skipped_go"]
			if len(sk.Scenarios[0].Unwritten) != 0 {
				w.t.Fatalf("skipped_go populated Unwritten=%#v", sk.Scenarios[0].Unwritten)
			}
			if !strings.Contains(sk.Problems[0], "TestSkipped") || strings.HasSuffix(strings.TrimSpace(sk.Problems[0]), "0.01s") {
				w.t.Fatalf("skipped_go missing appended diagnostic: %q", sk.Problems[0])
			}
			ran := w.diagAccs["ran_go"]
			if len(ran.Scenarios[0].Unwritten) != 0 || !strings.HasSuffix(strings.TrimSpace(ran.Problems[0]), "0.01s") {
				w.t.Fatalf("ran_go falsely flagged: unwritten=%v problem=%q", ran.Scenarios[0].Unwritten, ran.Problems[0])
			}
		},
		`the quoted -run without Go output produces no Unwritten entry or appended diagnostic`: func(w *world) {
			acc := w.diagAccs["quoted_run"]
			if len(acc.Scenarios[0].Unwritten) != 0 || !strings.HasSuffix(acc.Problems[0], "without running go") {
				w.t.Fatalf("quoted_run falsely flagged: %#v", acc)
			}
		},
		`the passing Minitest, passing ExUnit, invalidated ExUnit, and literal regex filter set RunnerObserver`: func(w *world) {
			for _, k := range []string{"minitest_pass", "exunit_pass", "exunit_invalid", "minitest_regex"} {
				if w.diagAccs[k].Scenarios[0].RunnerObserver == "" {
					w.t.Fatalf("%q had empty RunnerObserver", k)
				}
			}
		},
		`the negative tests expecting failure leave RunnerObserver empty`: func(w *world) {
			if w.diagAccs["late_header"].Scenarios[0].RunnerObserver == "" || w.diagAccs["minitest_unanchored"].Scenarios[0].RunnerObserver != "" {
				w.t.Fatalf("late header=%q unanchored=%q", w.diagAccs["late_header"].Scenarios[0].RunnerObserver, w.diagAccs["minitest_unanchored"].Scenarios[0].RunnerObserver)
			}
			for _, k := range []string{"negative_minitest", "negative_exunit", "minitest_fail", "exunit_fail"} {
				if got := w.diagAccs[k].Scenarios[0].RunnerObserver; got != "" {
					w.t.Fatalf("%s RunnerObserver=%q want empty", k, got)
				}
			}
		},
		`a red pass with repeated identical scenario failures, a secret-bearing check output, a not_run check, and oversized output`: func(w *world) {
			bigLine := strings.Repeat("x", 900)
			var bigLines []string
			for i := 0; i < 30; i++ {
				bigLines = append(bigLines, fmt.Sprintf("row-%02d %s", i, bigLine))
			}
			w.pass = verify.Pass{
				N:     1,
				Clean: true,
				Acceptance: &verify.Acceptance{
					Status: 1,
					Scenarios: []verify.ScenarioResult{
						{Name: "S1", Line: 2, Status: "failed"},
						{Name: "S2", Line: 5, Status: "failed"},
					},
					Problems: []string{
						"failed: S1 (line 2): S1 failed at line 3\nsame error",
						"failed: S2 (line 5): S2 failed at line 6\nsame error",
					},
				},
				Checks: []verify.CommandResult{
					{Name: "lint", Command: "check --api-token supersecret999", Status: 1, Output: "Bearer rawtok123456\n" + strings.Join(bigLines, "\n")},
				},
				NotRun:  []string{"test"},
				Failing: []string{"acceptance", "lint"},
			}
		},
		`Pass.Feedback renders the message`: func(w *world) {
			w.feedbackOut = w.pass.Feedback("accept --token hideMe999", "finish")
		},
		`identical failures are grouped into one entry`: func(w *world) {
			if strings.Count(w.feedbackOut, "same error") != 1 || !strings.Contains(w.feedbackOut, "S1") || !strings.Contains(w.feedbackOut, "S2") {
				w.t.Fatalf("expected grouped scenario notice in:\n%s", w.feedbackOut)
			}
			pChecks := w.pass
			pChecks.Checks = []verify.CommandResult{
				{Name: "lint-a", Command: "check", Status: 1, Output: "lint-a failed at line 4\nidentical check failure"},
				{Name: "lint-b", Command: "check", Status: 1, Output: "lint-b failed at line 9\nidentical check failure"},
			}
			fbChecks := pChecks.Feedback("accept", "finish")
			if strings.Count(fbChecks, "identical check failure") != 1 || !strings.Contains(fbChecks, "lint-a") || !strings.Contains(fbChecks, "lint-b") {
				w.t.Fatalf("expected grouped check notice in:\n%s", fbChecks)
			}
		},
		`the secret is masked and the not_run notice is present`: func(w *world) {
			for _, leaked := range []string{"supersecret999", "rawtok123456", "hideMe999"} {
				if strings.Contains(w.feedbackOut, leaked) {
					w.t.Fatalf("secret %q leaked in feedback", leaked)
				}
			}
			pSmall := w.pass
			pSmall.Checks = []verify.CommandResult{{Name: "lint", Command: "check --api-token supersecret999", Status: 1, Output: "Bearer rawtok123456"}}
			fbSmall := pSmall.Feedback("accept", "finish")
			pRan := pSmall
			pRan.NotRun = nil
			if pRan.Feedback("accept", "finish") == fbSmall || !strings.Contains(fbSmall, "test") {
				w.t.Fatalf("missing not_run notice in:\n%s", fbSmall)
			}
			if strings.Contains(fbSmall, "supersecret999") || strings.Contains(fbSmall, "rawtok123456") {
				w.t.Fatalf("secret leaked in small feedback")
			}
		},
		`the rendered feedback is at most 16384 bytes and ends with a left-out notice`: func(w *world) {
			checkLeftOutCounts(w.t)
			medPass := verify.Pass{
				N:       1,
				Clean:   true,
				Checks:  []verify.CommandResult{{Name: "med", Command: "check", Status: 1, Output: strings.Repeat("m", 8000) + "\nmed-tail"}},
				Failing: []string{"med"},
			}
			medOut := medPass.Feedback("accept", "finish")
			if len(medOut) <= 5000 || len(medOut) > 16384 || strings.Contains(medOut, "left out ") || !strings.Contains(medOut, "med-tail") {
				w.t.Fatalf("medium feedback truncated early: len=%d tail=%q", len(medOut), medOut[max(0, len(medOut)-80):])
			}
			if len(w.feedbackOut) > 16384 {
				w.t.Fatalf("feedback length=%d > 16384", len(w.feedbackOut))
			}
			if !strings.Contains(w.feedbackOut, "left out ") || !strings.HasSuffix(w.feedbackOut, " bytes") {
				w.t.Fatalf("expected trailing left-out notice, got tail: %q", w.feedbackOut[max(0, len(w.feedbackOut)-80):])
			}
			wantRowLen := len("  row-00 ") + 900
			for _, line := range strings.Split(w.feedbackOut, "\n") {
				if strings.HasPrefix(line, "  row-") && len(line) != wantRowLen {
					w.t.Fatalf("feedback split a line mid-content: len=%d want %d", len(line), wantRowLen)
				}
			}
		},
		`a verification repository with two suite features "suite/a.feature" and "suite/b.feature"`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.f.write("suite/a.feature", simpleFeature)
			w.f.write("suite/b.feature", simpleFeature)
			w.f.commit("add suite")
		},
		`a pass executes "suite/a.feature" via check report with RequireFullCoverage true`: func(w *world) {
			w.f.config.Checks = []project.Check{
				{Name: "cov", Run: `printf '{"executed_features":["suite/a.feature"]}\n' > "$KOGEN_CHECK_REPORT"`},
			}
			inOpt := w.f.input(1)
			inOpt.AcceptanceSuite = &verify.AcceptanceSuite{Location: "suite", RequireFullCoverage: false}
			pOpt, err := verify.Verify(context.Background(), w.f.session(), inOpt)
			if err != nil {
				w.t.Fatal(err)
			}
			if !pOpt.Green || !slices.Equal(pOpt.UncoveredAcceptance, []string{"suite/b.feature"}) {
				w.t.Fatalf("RequireFullCoverage=false: green=%v uncovered=%v", pOpt.Green, pOpt.UncoveredAcceptance)
			}
			in := w.f.input(2)
			in.AcceptanceSuite = &verify.AcceptanceSuite{Location: "suite", RequireFullCoverage: true}
			p, err := verify.Verify(context.Background(), w.f.session(), in)
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
		},
		`the pass is not green and UncoveredAcceptance is "suite/b.feature"`: func(w *world) {
			if w.pass.Green || !slices.Equal(w.pass.UncoveredAcceptance, []string{"suite/b.feature"}) {
				w.t.Fatalf("green=%v uncovered=%v", w.pass.Green, w.pass.UncoveredAcceptance)
			}
		},
		`a pass executes both suite features via acceptance and check report with RequireFullCoverage true`: func(w *world) {
			exp, err := project.ParseGherkin(simpleFeature)
			if err != nil {
				w.t.Fatal(err)
			}
			repB := writeNDJSON(w.t, w.f.aux, "suite-b.ndjson", buildReport("suite/b.feature", exp, reportSpec{}))
			accCmd := fmt.Sprintf(`if [ "$KOGEN_ACCEPTANCE_FEATURES" = "suite/b.feature" ]; then cp %s "$KOGEN_ACCEPTANCE_REPORT"; else cp %s "$KOGEN_ACCEPTANCE_REPORT"; fi`, shQuote(repB), shQuote(w.f.green))
			w.f.config.Acceptance = &project.Acceptance{Run: accCmd}
			w.f.config.Checks = []project.Check{
				{Name: "cov", Run: `printf '{"executed_features":["suite/a.feature"]}\n' > "$KOGEN_CHECK_REPORT"`},
			}
			in := w.f.input(2)
			in.MaintainedFeatures = []string{"suite/b.feature"}
			in.AcceptanceSuite = &verify.AcceptanceSuite{Location: "suite", RequireFullCoverage: true}
			p, err := verify.Verify(context.Background(), w.f.session(), in)
			if err != nil {
				w.t.Fatal(err)
			}
			w.pass = p
			one := filepath.Join(w.f.aux, "both.ndjson")
			raw, err := os.ReadFile(w.f.green)
			if err != nil {
				w.t.Fatal(err)
			}
			rawB, err := os.ReadFile(repB)
			if err != nil {
				w.t.Fatal(err)
			}
			if err := os.WriteFile(one, append(raw, rawB...), 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.f.config.Acceptance = &project.Acceptance{Run: fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shQuote(one))}
			only := w.f.input(3)
			only.AcceptanceSuite = &verify.AcceptanceSuite{Location: "suite"}
			p, err = verify.Verify(context.Background(), w.f.session(), only)
			if err != nil {
				w.t.Fatal(err)
			}
			w.suiteByIntent = p
		},
		`the pass is green and UncoveredAcceptance is empty`: func(w *world) {
			if !w.pass.Green || len(w.pass.UncoveredAcceptance) != 0 {
				w.t.Fatalf("green=%v uncovered=%v failing=%v", w.pass.Green, w.pass.UncoveredAcceptance, w.pass.Failing)
			}
			if !slices.Equal(w.suiteByIntent.UncoveredAcceptance, []string{"suite/a.feature"}) {
				w.t.Fatalf("Intent acceptance coverage lost: uncovered=%v", w.suiteByIntent.UncoveredAcceptance)
			}
		},
		`a verification repository with an Intent whose dry run fails an assertion cleanly`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.f.write("features/steps/base.js", "// base\n")
			w.f.commit("add step dir")
			w.readinessSetupAt = filepath.Join(w.f.aux, "readiness-setup-pwd.txt")
			w.f.config.Setup = []string{fmt.Sprintf(`printf '%%s' "$PWD" > %s`, shQuote(w.readinessSetupAt))}
			w.f.config.Acceptance = &project.Acceptance{
				Run:      fmt.Sprintf(`test -s %s && cp %s "$KOGEN_ACCEPTANCE_REPORT"; exit 1`, shQuote(w.readinessSetupAt), shQuote(w.f.red)),
				StepsDir: "features/steps",
			}
			w.readiness = &verify.Readiness{
				Root:   w.f.root,
				Repo:   w.f.repo,
				Config: w.f.config,
				Tools:  fakeTools(w.t),
			}
		},
		`Readiness.Check runs`: func(w *world) {
			r, err := w.readiness.Check(context.Background(), w.f.session(), slug)
			if err != nil {
				w.t.Fatalf("Readiness.Check failed: %v", err)
			}
			w.ready = r
		},
		`readiness succeeds with Failures true and Cached returns the published record`: func(w *world) {
			if w.ready == nil || !w.ready.Failures() {
				w.t.Fatalf("ready=%#v want Failures=true", w.ready)
			}
			setupPWD, err := os.ReadFile(w.readinessSetupAt)
			if err != nil || len(setupPWD) == 0 || string(setupPWD) == w.f.root {
				w.t.Fatalf("readiness setup ran in %q err=%v want scratch != %q", string(setupPWD), err, w.f.root)
			}
			if _, err := os.Stat(filepath.Join(w.f.root, ".kogen/local/readiness", slug+".json")); err != nil {
				w.t.Fatalf("readiness record not published: %v", err)
			}
			cached := w.readiness.Cached(w.f.session(), slug)
			if cached == nil || cached.SHA256 != w.ready.SHA256 || !cached.Failures() {
				w.t.Fatalf("Cached=%#v want match for %s", cached, w.ready.SHA256)
			}
		},
		`a candidate file, HEAD, baseline file list, or baseline content changes`: func(w *world) {
			w.cachedAfterEdits = map[string]*verify.Ready{}
			origHead := w.f.head()

			w.f.write("app.txt", "candidate-edited\n")
			w.cachedAfterEdits["candidate"] = w.readiness.Cached(w.f.session(), slug)
			w.f.write("app.txt", "ok\n")
			if w.readiness.Cached(w.f.session(), slug) == nil {
				w.t.Fatal("Cached did not recover after reverting candidate edit")
			}

			runGit(w.t, w.f.root, w.f.env, "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "move head")
			w.cachedAfterEdits["head"] = w.readiness.Cached(w.f.session(), slug)
			runGit(w.t, w.f.root, w.f.env, "reset", "--hard", origHead)
			if w.readiness.Cached(w.f.session(), slug) == nil {
				w.t.Fatal("Cached did not recover after resetting HEAD")
			}

			extraStep := filepath.Join(w.f.root, "features/steps/extra.js")
			if err := os.WriteFile(extraStep, []byte(""), 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.cachedAfterEdits["baseline_files"] = w.readiness.Cached(w.f.session(), slug)
			_ = os.Remove(extraStep)
			if w.readiness.Cached(w.f.session(), slug) == nil {
				w.t.Fatal("Cached did not recover after removing extra baseline file")
			}

			recPath := filepath.Join(w.f.root, ".kogen/local/readiness", slug+".json")
			origRec, err := os.ReadFile(recPath)
			if err != nil {
				w.t.Fatal(err)
			}
			var recObj map[string]any
			if err := json.Unmarshal(origRec, &recObj); err != nil {
				w.t.Fatal(err)
			}
			recObj["baseline"] = []string{"tampered.txt"}
			tamperedRec, _ := json.Marshal(recObj)
			if err := os.WriteFile(recPath, tamperedRec, 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.cachedAfterEdits["baseline_list"] = w.readiness.Cached(w.f.session(), slug)
			if err := os.WriteFile(recPath, origRec, 0o644); err != nil {
				w.t.Fatal(err)
			}

			var shaObj map[string]any
			if err := json.Unmarshal(origRec, &shaObj); err != nil {
				w.t.Fatal(err)
			}
			shaObj["sha256"] = strings.Repeat("0", 64)
			tamperedSHA, _ := json.Marshal(shaObj)
			if err := os.WriteFile(recPath, tamperedSHA, 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.cachedAfterEdits["baseline_sha256"] = w.readiness.Cached(w.f.session(), slug)
			if err := os.WriteFile(recPath, origRec, 0o644); err != nil {
				w.t.Fatal(err)
			}

			w.f.write(".kogen/project.yaml", "version: 1\ncommands:\n  acceptance:\n    run: 'false'\n")
			w.cachedAfterEdits["baseline_contents"] = w.readiness.Cached(w.f.session(), slug)
		},
		`Readiness.Cached returns nil for every change`: func(w *world) {
			for k, v := range w.cachedAfterEdits {
				if v != nil {
					w.t.Fatalf("expected Cached nil after %s change, got %#v", k, v)
				}
			}
		},
		`the dry run instead has an undefined step, a setup failure, or mutates a candidate file`: func(w *world) {
			exp, err := project.ParseGherkin(simpleFeature)
			if err != nil {
				w.t.Fatal(err)
			}
			undefRep := writeNDJSON(w.t, w.f.aux, "undef.ndjson", buildReport(project.FeaturePath(slug), exp, reportSpec{stepStatus: "UNDEFINED"}))
			setupFailRep := writeNDJSON(w.t, w.f.aux, "setupfail.ndjson", buildReport(project.FeaturePath(slug), exp, reportSpec{stepStatus: "FAILED", stepType: "Context", stepMessage: "broken fixture"}))
			w.readinessErrs = nil
			for _, cmd := range []string{
				fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; exit 1`, shQuote(undefRep)),
				fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; exit 1`, shQuote(setupFailRep)),
				fmt.Sprintf(`printf 'changed\n' > app.txt; cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shQuote(w.f.green)),
			} {
				r := &verify.Readiness{
					Root:   w.f.root,
					Repo:   w.f.repo,
					Config: &project.Config{Acceptance: &project.Acceptance{Run: cmd}},
					Tools:  fakeTools(w.t),
				}
				_, err := r.Check(context.Background(), w.f.session(), slug)
				w.readinessErrs = append(w.readinessErrs, err)
				if _, statErr := os.Stat(filepath.Join(w.f.root, ".kogen/local/readiness", slug+".json")); !os.IsNotExist(statErr) {
					w.t.Fatalf("readiness published file despite refusal: %v", statErr)
				}
			}
		},
		`Readiness.Check refuses with intent/not_ready`: func(w *world) {
			for i, err := range w.readinessErrs {
				e, ok := sys.AsError(err)
				if !ok || e.Class != "intent" || e.Reason != "not_ready" {
					w.t.Fatalf("case %d: err=%v want intent/not_ready", i, err)
				}
			}
		},
		`a verification repository with capability and observer feasibility declarations`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.f.write("probe-input.txt", "alpha\n")
			w.f.write("features/steps/obs.sh", "if [ \"$1\" = good ]; then echo ok; exit 0; else echo nope; exit 1; fi\n")
			feas := `- evidence: {"id":"cap1","kind":"capability","inputs":["probe-input.txt"],"observers":[],"checks":[{"name":"support","command":"cat probe-input.txt","exit":0,"output":"alpha\n"}]}` + "\n" +
				`- evidence: {"id":"obs1","kind":"observer","inputs":["probe-input.txt"],"observers":["features/steps/obs.sh"],"checks":[{"name":"good","command":"sh features/steps/obs.sh good","exit":0,"output":"ok\n"},{"name":"bad","command":"sh features/steps/obs.sh bad","exit":1,"output":"nope\n"}]}`
			w.f.write(project.IntentMDPath(slug), intentText([]string{"features/steps/obs.sh"}, feas))
			w.f.commit("add feasibility")
			intent, _, err := project.CheckIntent(w.f.root, slug, nil)
			if err != nil {
				w.t.Fatal(err)
			}
			w.f.intent = intent
		},
		`Declarations validates invalid IDs, paths, capability observers, observer paths, and observer exit codes`: func(w *world) {
			cases := []*project.Intent{
				{
					Slug:       slug,
					Acceptance: []string{"features/steps/obs.sh"},
					Feasibility: []string{
						`- evidence: {"id":"o1","kind":"observer","inputs":[],"observers":["features/steps/obs.sh"],"checks":[{"name":"good","command":"true","exit":0,"output":""},{"name":"bad","command":"true","exit":0,"output":""}]}`,
					},
				},
				{
					Slug:       slug,
					Acceptance: []string{"features/steps/obs.sh"},
					Feasibility: []string{
						`- evidence: {"id":"o2","kind":"observer","inputs":[],"observers":["features/steps/obs.sh"],"checks":[{"name":"good","command":"false","exit":1,"output":""},{"name":"bad","command":"false","exit":1,"output":""}]}`,
					},
				},
				{
					Slug: slug,
					Feasibility: []string{
						`- evidence: {"id":"dup","kind":"capability","inputs":[],"observers":[],"checks":[{"name":"support","command":"true","exit":0,"output":""}]}`,
						`- evidence: {"id":"dup","kind":"capability","inputs":[],"observers":[],"checks":[{"name":"support","command":"true","exit":0,"output":""}]}`,
					},
				},
				{
					Slug:       slug,
					Acceptance: []string{"features/steps/obs.sh"},
					Feasibility: []string{
						`- evidence: {"id":"cap-obs","kind":"capability","inputs":[],"observers":["features/steps/obs.sh"],"checks":[{"name":"support","command":"true","exit":0,"output":""}]}`,
					},
				},
				{
					Slug: slug,
					Feasibility: []string{
						`- evidence: {"id":"cap-name","kind":"capability","inputs":[],"observers":[],"checks":[{"name":"other","command":"true","exit":0,"output":""}]}`,
					},
				},
				{
					Slug:       slug,
					Acceptance: []string{"features/steps/obs.sh"},
					Feasibility: []string{
						`- evidence: {"id":"obs-outside","kind":"observer","inputs":[],"observers":["probe-input.txt"],"checks":[{"name":"good","command":"true","exit":0,"output":""},{"name":"bad","command":"false","exit":1,"output":""}]}`,
					},
				},
				{
					Slug: slug,
					Feasibility: []string{
						`- evidence: {"id":"esc","kind":"capability","inputs":["../outside.txt"],"observers":[],"checks":[{"name":"support","command":"true","exit":0,"output":""}]}`,
					},
				},
				{
					Slug: slug,
					Feasibility: []string{
						`- evidence: {"id":"abs","kind":"capability","inputs":["/etc/hosts"],"observers":[],"checks":[{"name":"support","command":"true","exit":0,"output":""}]}`,
					},
				},
				{
					Slug: slug,
					Feasibility: []string{
						`- evidence: {"id":"two","kind":"capability","inputs":[],"observers":[],"checks":[{"name":"support","command":"true","exit":0,"output":""},{"name":"support","command":"true","exit":0,"output":""}]}`,
					},
				},
				{
					Slug:       slug,
					Acceptance: []string{"features/steps/obs.sh"},
					Feasibility: []string{
						`- evidence: {"id":"one-check","kind":"observer","inputs":[],"observers":["features/steps/obs.sh"],"checks":[{"name":"good","command":"true","exit":0,"output":""}]}`,
					},
				},
			}
			w.feasErrs = nil
			for _, c := range cases {
				_, err := verify.Declarations(c)
				w.feasErrs = append(w.feasErrs, err)
			}
		},
		`Declarations refuses them with intent/not_ready`: func(w *world) {
			for i, err := range w.feasErrs {
				e, ok := sys.AsError(err)
				if !ok || e.Class != "intent" || e.Reason != "not_ready" {
					w.t.Fatalf("invalid declaration %d: err=%v want intent/not_ready", i, err)
				}
			}
		},
		`Execute runs valid capability and observer declarations`: func(w *world) {
			obs, err := verify.Execute(context.Background(), w.f.session(), verify.Tools{}, w.f.root, w.f.intent, w.f.root, nil)
			if err != nil {
				w.t.Fatalf("Execute failed: %v", err)
			}
			w.feasObligations = obs
			w.feasValidBefore = verify.Valid(w.f.root, w.f.intent, obs)
			w.f.write("probe-input.txt", "beta\n")
			w.feasValidAfter = verify.Valid(w.f.root, w.f.intent, obs)
			w.f.write("probe-input.txt", "alpha\n")
		},
		`Execute succeeds and appends to the feasibility ndjson log`: func(w *world) {
			if len(w.feasObligations) != 2 {
				w.t.Fatalf("obligations=%d want 2", len(w.feasObligations))
			}
			logPath := filepath.Join(w.f.root, ".kogen/local/readiness", slug+"-feasibility.ndjson")
			if _, err := verify.Execute(context.Background(), w.f.session(), verify.Tools{}, w.f.root, w.f.intent, w.f.root, nil); err != nil {
				w.t.Fatal(err)
			}
			if again, _ := os.ReadFile(logPath); strings.Count(string(again), "\n") != 2 {
				w.t.Fatalf("feasibility log not appended: %q", string(again))
			}
			dirIn := *w.f.intent
			dirIn.Feasibility = []string{`- evidence: {"id":"dir","kind":"capability","inputs":["features"],"observers":[],"checks":[{"name":"support","command":"true","exit":0,"output":""}]}`}
			if _, err := verify.Execute(context.Background(), w.f.session(), verify.Tools{}, w.f.root, &dirIn, w.f.root, nil); err == nil {
				w.t.Fatal("Execute accepted a directory input")
			}
			b, err := os.ReadFile(logPath)
			if err != nil || !strings.Contains(string(b), `"cap1"`) || !strings.Contains(string(b), `"obs1"`) {
				w.t.Fatalf("feasibility ndjson invalid: err=%v body=%q", err, string(b))
			}
		},
		`Valid returns true before editing a bound file and false after editing it`: func(w *world) {
			if !w.feasValidBefore || w.feasValidAfter {
				w.t.Fatalf("validBefore=%v validAfter=%v", w.feasValidBefore, w.feasValidAfter)
			}
		},
		`a check mutates a bound input file, mismatches exit or output, or uses a symlink input`: func(w *world) {
			if err := os.Symlink("probe-input.txt", filepath.Join(w.f.root, "probe-link.txt")); err != nil {
				w.t.Fatal(err)
			}
			mut := &project.Intent{
				Slug: slug,
				Feasibility: []string{
					`- evidence: {"id":"m1","kind":"capability","inputs":["probe-input.txt"],"observers":[],"checks":[{"name":"support","command":"printf 'x' > probe-input.txt; echo alpha","exit":0,"output":"alpha\n"}]}`,
				},
			}
			misOut := &project.Intent{
				Slug: slug,
				Feasibility: []string{
					`- evidence: {"id":"m2","kind":"capability","inputs":["probe-input.txt"],"observers":[],"checks":[{"name":"support","command":"echo wrong","exit":0,"output":"alpha\n"}]}`,
				},
			}
			misExit := &project.Intent{
				Slug: slug,
				Feasibility: []string{
					`- evidence: {"id":"m3","kind":"capability","inputs":["probe-input.txt"],"observers":[],"checks":[{"name":"support","command":"echo alpha; exit 2","exit":0,"output":"alpha\n"}]}`,
				},
			}
			w.f.write("real-dir/in.txt", "alpha\n")
			if err := os.Symlink("real-dir", filepath.Join(w.f.root, "link-dir")); err != nil {
				w.t.Fatal(err)
			}
			symDir := &project.Intent{
				Slug: slug,
				Feasibility: []string{
					`- evidence: {"id":"m5","kind":"capability","inputs":["link-dir/in.txt"],"observers":[],"checks":[{"name":"support","command":"echo alpha","exit":0,"output":"alpha\n"}]}`,
				},
			}
			symIn := &project.Intent{
				Slug: slug,
				Feasibility: []string{
					`- evidence: {"id":"m4","kind":"capability","inputs":["probe-link.txt"],"observers":[],"checks":[{"name":"support","command":"echo alpha","exit":0,"output":"alpha\n"}]}`,
				},
			}
			_, e1 := verify.Execute(context.Background(), w.f.session(), verify.Tools{}, w.f.root, mut, w.f.root, nil)
			_, e2 := verify.Execute(context.Background(), w.f.session(), verify.Tools{}, w.f.root, misOut, w.f.root, nil)
			_, e3 := verify.Execute(context.Background(), w.f.session(), verify.Tools{}, w.f.root, misExit, w.f.root, nil)
			_, e4 := verify.Execute(context.Background(), w.f.session(), verify.Tools{}, w.f.root, symIn, w.f.root, nil)
			_, e5 := verify.Execute(context.Background(), w.f.session(), verify.Tools{}, w.f.root, symDir, w.f.root, nil)
			w.feasMutateErrs = []error{e1, e2, e3, e4, e5}
		},
		`Execute refuses with intent/not_ready`: func(w *world) {
			for i, err := range w.feasMutateErrs {
				e, ok := sys.AsError(err)
				if !ok || e.Class != "intent" || e.Reason != "not_ready" {
					w.t.Fatalf("feasibility failure %d: err=%v want intent/not_ready", i, err)
				}
			}
		},
		`a verification repository with a secret caller env variable and an internal symlink`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.f.env = append(w.f.env, "CALLER_SECRET_TOKEN=super_secret_probe_token")
			if err := os.Symlink("app.txt", filepath.Join(w.f.root, "sym.txt")); err != nil {
				w.t.Fatal(err)
			}
		},
		`Probe.Run executes a command writing a file and printing its environment`: func(w *world) {
			res, err := (verify.Probe{
				Root:    w.f.root,
				Command: `printf 'scratch\n' > app.txt; test -n "$HOME" -a -d "$HOME" -a -n "$TMPDIR" -a -d "$TMPDIR" || exit 9; env`,
			}).Run(context.Background(), w.f.session())
			if err != nil {
				w.t.Fatal(err)
			}
			w.probeResult = res
		},
		`the source checkout is unchanged, probe sets private HOME and TMPDIR, and the probe environment omits the caller secret`: func(w *world) {
			if w.probeResult.Status != 0 {
				w.t.Fatalf("probe command exited %d: %s", w.probeResult.Status, w.probeResult.Output)
			}
			b, err := os.ReadFile(filepath.Join(w.f.root, "app.txt"))
			if err != nil || string(b) != "ok\n" {
				w.t.Fatalf("source checkout modified: %q err=%v", string(b), err)
			}
			if strings.Contains(w.probeResult.Output, "super_secret_probe_token") || strings.Contains(w.probeResult.Output, "CALLER_SECRET_TOKEN") {
				w.t.Fatalf("caller secret leaked into probe env")
			}
			var gotHome, gotTmp string
			for _, line := range strings.Split(w.probeResult.Output, "\n") {
				if v, ok := strings.CutPrefix(line, "HOME="); ok {
					gotHome = v
				}
				if v, ok := strings.CutPrefix(line, "TMPDIR="); ok {
					gotTmp = v
				}
			}
			if gotHome == "" || gotHome == w.f.callerHome || gotHome == w.f.root {
				w.t.Fatalf("probe HOME=%q callerHome=%q root=%q", gotHome, w.f.callerHome, w.f.root)
			}
			if gotTmp == "" || gotTmp == w.f.callerTmp || gotTmp == w.f.root || gotTmp == gotHome {
				w.t.Fatalf("probe TMPDIR=%q callerTmp=%q home=%q", gotTmp, w.f.callerTmp, gotHome)
			}
		},
		`Probe.Run receives an escaping path or a symlink target overlay`: func(w *world) {
			marker := filepath.Join(w.f.aux, "should-not-run")
			cmd := fmt.Sprintf("touch %s", shQuote(marker))
			_, e1 := (verify.Probe{Root: w.f.root, Command: cmd, Files: []verify.ProbeFile{{Path: "../escape.txt", Content: "x"}}}).Run(context.Background(), w.f.session())
			_, e2 := (verify.Probe{Root: w.f.root, Command: cmd, Files: []verify.ProbeFile{{Path: "sym.txt", Content: "x"}}}).Run(context.Background(), w.f.session())
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				w.t.Fatal("probe ran command despite invalid overlay")
			}
			w.probeOverlayErrs = []error{e1, e2}
		},
		`Probe.Run returns ProbeFileError without running the command`: func(w *world) {
			for i, err := range w.probeOverlayErrs {
				var pfe *verify.ProbeFileError
				if !errors.As(err, &pfe) || len(pfe.Problems) == 0 {
					w.t.Fatalf("overlay %d: err=%v want *ProbeFileError", i, err)
				}
			}
		},
		`a verification repository whose configured checks use env assignments, subshells, and a missing program`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.requireToolsMark = filepath.Join(w.f.aux, "should-not-execute")
		},
		`RequireTools checks valid and missing configurations`: func(w *world) {
			validCfg := &project.Config{
				Checks: []project.Check{
					{Name: "env-valid", Run: fmt.Sprintf("FOO=1 touch %s", shQuote(w.requireToolsMark))},
					{Name: "env-group", Run: fmt.Sprintf("(touch %s)", shQuote(w.requireToolsMark))},
				},
			}
			w.requireToolsOk = verify.RequireTools(w.f.session(), verify.Tools{}, w.f.root, validCfg, true)
			w.f.config.Checks = []project.Check{
				{Name: "env-subshell", Run: "FOO=1 (definitely_missing_kogen_tool_xyz --check)"},
			}
			w.requireToolsErr = verify.RequireTools(w.f.session(), verify.Tools{}, w.f.root, w.f.config, true)
			w.requireToolsErrs = map[string]error{
				"commands.setup[0]":       verify.RequireTools(w.f.session(), verify.Tools{}, w.f.root, &project.Config{Setup: []string{"definitely_missing_setup_tool_xyz"}}, true),
				"commands.fix[0]":         verify.RequireTools(w.f.session(), verify.Tools{}, w.f.root, &project.Config{Fix: []string{"definitely_missing_fix_tool_xyz"}}, true),
				"commands.acceptance.run": verify.RequireTools(w.f.session(), verify.Tools{}, w.f.root, &project.Config{Acceptance: &project.Acceptance{Run: "definitely_missing_acc_tool_xyz"}}, true),
			}
		},
		`RequireTools accepts valid commands without executing them and refuses missing programs with environment/tool_missing exit 3 naming the check key`: func(w *world) {
			if w.requireToolsOk != nil {
				w.t.Fatalf("RequireTools rejected valid env/subshell command: %v", w.requireToolsOk)
			}
			if _, err := os.Stat(w.requireToolsMark); !os.IsNotExist(err) {
				w.t.Fatal("RequireTools executed configured command")
			}
			e, ok := sys.AsError(w.requireToolsErr)
			if !ok || e.Class != "environment" || e.Reason != "tool_missing" || e.Exit != 3 {
				w.t.Fatalf("err=%v want environment/tool_missing exit 3", w.requireToolsErr)
			}
			joined := strings.Join(e.Lines, "\n")
			if !strings.Contains(joined, "env-subshell") || !strings.Contains(joined, "definitely_missing_kogen_tool_xyz") {
				w.t.Fatalf("lines=%v missing check key or program", e.Lines)
			}
			for key, err := range w.requireToolsErrs {
				ce, ok := sys.AsError(err)
				if !ok || ce.Class != "environment" || ce.Reason != "tool_missing" || ce.Exit != 3 {
					w.t.Fatalf("%s: err=%v want environment/tool_missing exit 3", key, err)
				}
				if !strings.Contains(strings.Join(ce.Lines, "\n"), key) {
					w.t.Fatalf("%s: lines=%v missing key", key, ce.Lines)
				}
			}
		},
		`Readiness.Setup runs in order with reuse true, after .kogen and source edits, and with reuse false`: func(w *world) {
			w.setupTrace = filepath.Join(w.f.aux, "setup-count.txt")
			r := &verify.Readiness{
				Root: w.f.root,
				Repo: w.f.repo,
				Config: &project.Config{Setup: []string{
					fmt.Sprintf("printf '1\\n' >> %s", shQuote(w.setupTrace)),
					fmt.Sprintf("printf '2\\n' >> %s", shQuote(w.setupTrace)),
				}},
			}
			snap := func() {
				b, err := os.ReadFile(w.setupTrace)
				if err != nil {
					w.t.Fatal(err)
				}
				w.setupSnapshots = append(w.setupSnapshots, string(b))
			}
			if err := r.Setup(context.Background(), w.f.session(), w.f.root, true); err != nil {
				w.t.Fatal(err)
			}
			snap()
			if err := r.Setup(context.Background(), w.f.session(), w.f.root, true); err != nil {
				w.t.Fatal(err)
			}
			snap()
			w.f.write(".kogen/ignored-by-setup.txt", "kogen-only\n")
			if err := r.Setup(context.Background(), w.f.session(), w.f.root, true); err != nil {
				w.t.Fatal(err)
			}
			snap()
			w.f.write("app.txt", "changed-source\n")
			if err := r.Setup(context.Background(), w.f.session(), w.f.root, true); err != nil {
				w.t.Fatal(err)
			}
			snap()
			if err := r.Setup(context.Background(), w.f.session(), w.f.root, false); err != nil {
				w.t.Fatal(err)
			}
			snap()
		},
		`setup skips unchanged non-.kogen state and reruns after source edits or when reuse is false`: func(w *world) {
			want := []string{
				"1\n2\n",
				"1\n2\n",
				"1\n2\n",
				"1\n2\n1\n2\n",
				"1\n2\n1\n2\n1\n2\n",
			}
			if !slices.Equal(w.setupSnapshots, want) {
				w.t.Fatalf("setup snapshots=%q want %q", w.setupSnapshots, want)
			}
		},
		`Readiness.Setup runs a failing setup command`: func(w *world) {
			r := &verify.Readiness{
				Root:   w.f.root,
				Repo:   w.f.repo,
				Config: &project.Config{Setup: []string{"echo setup-boom; exit 4"}},
			}
			w.setupFailErr = r.Setup(context.Background(), w.f.session(), w.f.root, false)
		},
		`Readiness.Setup refuses with environment/setup_failed exit 3`: func(w *world) {
			e, ok := sys.AsError(w.setupFailErr)
			if !ok || e.Class != "environment" || e.Reason != "setup_failed" || e.Exit != 3 {
				w.t.Fatalf("err=%v want environment/setup_failed exit 3", w.setupFailErr)
			}
		},
		`an Intent listing JS step files and a non-JS helper`: func(w *world) {
			w.stepIntent = &project.Intent{
				Slug: slug,
				Acceptance: []string{
					project.FeaturePath(slug),
					"features/steps/a.js",
					"features/steps/driver/main.go",
					"other/outside.js",
				},
			}
		},
		`OwnStepFiles and StepItems evaluate missing steps, ambiguous steps, unused definitions, and go run or npx wrappers`: func(w *world) {
			w.stepOwn = verify.OwnStepFiles(w.stepIntent)
			raw := verify.StepRaw{
				Loads: []verify.StepLoad{{File: "features/steps/a.js", Error: ""}},
				Defs: []verify.StepDef{
					{File: "features/steps/a.js", Pattern: "used", Body: `function() { const r = spawnSync('go run ./cmd'); assert.equal(r.status, 0); }`, Used: true},
					{File: "features/steps/a.js", Pattern: "unused", Body: `function() {}`, Used: false},
				},
				Steps: []verify.StepText{
					{Text: "valid step", Count: 1},
					{Text: "missing step", Count: 0},
					{Text: "ambiguous step", Count: 2},
				},
			}
			w.stepItems = verify.StepItems(w.stepOwn, raw)
			w.stepNpxPass = verify.ExitWrapper(`function() { const r = run('npx -- tool'); return r.exit; }`)
		},
		`OwnStepFiles returns only the JS step files`: func(w *world) {
			if !slices.Equal(w.stepOwn, []string{"features/steps/a.js"}) {
				w.t.Fatalf("own=%v", w.stepOwn)
			}
		},
		`missing steps, ambiguous steps, and unguarded exit wrappers have OK false`: func(w *world) {
			byTarget := map[string]verify.StepItem{}
			for _, it := range w.stepItems {
				byTarget[it.Check+":"+it.Target] = it
			}
			if it, ok := byTarget["steps:valid step"]; !ok || !it.OK {
				w.t.Fatalf("valid step=%#v want OK=true", it)
			}
			for _, key := range []string{"steps:missing step", "steps:ambiguous step", "exit_code:features/steps/a.js"} {
				it, ok := byTarget[key]
				if !ok || it.OK {
					w.t.Fatalf("item %q=%#v want OK=false", key, it)
				}
			}
			if verify.ExitWrapper(`function() { const r = run('npx tool'); return r.status; }`) != "npx" {
				w.t.Fatal("expected npx wrapper detection")
			}
			if verify.ExitWrapper(`function() { const r = run('npm run test'); return r.exit; }`) != "npm run" {
				w.t.Fatal("expected npm run wrapper detection")
			}
		},
		`npx with "--" passthrough has no wrapper defect`: func(w *world) {
			if w.stepNpxPass != "" {
				w.t.Fatalf("expected empty wrapper for npx --, got %q", w.stepNpxPass)
			}
		},
		`unused definitions stay OK true with Warning true`: func(w *world) {
			found := false
			for _, it := range w.stepItems {
				if it.Check == "definitions" && it.Target == "unused" {
					found = true
					if !it.OK || !it.Warning || it.Detail != verify.UnusedDefinition {
						w.t.Fatalf("unused def item=%#v", it)
					}
				}
			}
			if !found {
				w.t.Fatal("unused definition item missing")
			}
		},
		`a repository with 22 historical attempt folders mixing passed and refused outcomes`: func(w *world) {
			w.f = newRepoFixture(w.t, true)
			w.attemptRoot = w.f.root
			base := filepath.Join(w.attemptRoot, ".kogen/local/readiness/attempts")
			if err := os.MkdirAll(base, 0o700); err != nil {
				w.t.Fatal(err)
			}
			t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			for i := 0; i < 22; i++ {
				outcome := "refused"
				if i == 5 || i == 6 {
					outcome = "passed"
				}
				name := fmt.Sprintf("hist-%02d-%s", i, outcome)
				dir := filepath.Join(base, name)
				if err := os.MkdirAll(dir, 0o700); err != nil {
					w.t.Fatal(err)
				}
				rec := map[string]any{
					"version":    1,
					"outcome":    outcome,
					"started_at": t0.Add(time.Duration(i) * time.Minute).Format(time.RFC3339),
				}
				b, err := json.Marshal(rec)
				if err != nil {
					w.t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "attempt.json"), b, 0o600); err != nil {
					w.t.Fatal(err)
				}
			}
		},
		`Attempt.Refuse records a new refused attempt containing a secret and unreached planned step`: func(w *world) {
			w.f.config.Setup = []string{"echo leaked=attemptsecret999; exit 5", "true"}
			red := verify.NewRedactor([]string{"API_SECRET=attemptsecret999"}, "")
			att := verify.NewAttempt(w.attemptRoot, slug, red)
			r := &verify.Readiness{
				Root:    w.f.root,
				Repo:    w.f.repo,
				Config:  w.f.config,
				Tools:   fakeTools(w.t),
				Attempt: att,
			}
			_, w.attemptRefusal = r.Check(context.Background(), w.f.session(), slug)
			e, ok := sys.AsError(w.attemptRefusal)
			if !ok {
				w.t.Fatalf("expected sys.Error refusal, got %v", w.attemptRefusal)
			}
			if strings.Contains(strings.Join(e.Lines, "\n"), "attemptsecret999") {
				w.t.Fatal("secret leaked in refusal lines")
			}
			attemptsDir := filepath.Join(w.attemptRoot, ".kogen/local/readiness/attempts")
			entries, err := os.ReadDir(attemptsDir)
			if err != nil {
				w.t.Fatal(err)
			}
			for _, ent := range entries {
				if ent.IsDir() {
					w.attemptFolders = append(w.attemptFolders, ent.Name())
					if !strings.HasPrefix(ent.Name(), "hist-") {
						w.attemptPath = filepath.Join(attemptsDir, ent.Name(), "attempt.json")
					}
				}
			}
			rawRef := sys.Fail("intent", "not_ready", "detail with attemptsecret999", 1)
			rawRef.Lines = []string{"line with attemptsecret999"}
			w.attemptDirectErr = att.Refuse(rawRef)
		},
		`the retained attempt.json has private permissions, redacts the secret, and lists the unreached step in NotRun`: func(w *world) {
			de, ok := sys.AsError(w.attemptDirectErr)
			if !ok || strings.Contains(de.Detail, "attemptsecret999") || strings.Contains(strings.Join(de.Lines, "\n"), "attemptsecret999") || !strings.Contains(de.Detail, verify.Redacted) || !strings.Contains(strings.Join(de.Lines, "\n"), verify.Redacted) {
				w.t.Fatalf("Attempt.Refuse did not redact direct refusal: %#v", w.attemptDirectErr)
			}
			if w.attemptPath == "" {
				w.t.Fatalf("new attempt folder missing: %v", w.attemptFolders)
			}
			fi, err := os.Stat(w.attemptPath)
			if err != nil {
				w.t.Fatal(err)
			}
			if fi.Mode().Perm()&0o077 != 0 {
				w.t.Fatalf("attempt.json mode=%o not private", fi.Mode().Perm())
			}
			dfi, err := os.Stat(filepath.Dir(w.attemptPath))
			if err != nil {
				w.t.Fatal(err)
			}
			if dfi.Mode().Perm()&0o077 != 0 {
				w.t.Fatalf("attempt dir mode=%o not private", dfi.Mode().Perm())
			}
			raw, err := os.ReadFile(w.attemptPath)
			if err != nil {
				w.t.Fatal(err)
			}
			if strings.Contains(string(raw), "attemptsecret999") {
				w.t.Fatalf("secret leaked in attempt.json")
			}
			var rec struct {
				NotRun []string `json:"not_run"`
			}
			if err := json.Unmarshal(raw, &rec); err != nil {
				w.t.Fatal(err)
			}
			if !slices.Contains(rec.NotRun, "setup-2") || !slices.Contains(rec.NotRun, "acceptance") {
				w.t.Fatalf("NotRun=%v want setup-2 and acceptance", rec.NotRun)
			}
		},
		`pruning leaves 20 attempt folders removing oldest passed attempts first, then oldest refused attempts, and keeping the newest refusal`: func(w *world) {
			if len(w.attemptFolders) != 20 {
				w.t.Fatalf("attempt folders=%d want 20: %v", len(w.attemptFolders), w.attemptFolders)
			}
			for _, gone := range []string{"hist-05-passed", "hist-06-passed", "hist-00-refused"} {
				if slices.Contains(w.attemptFolders, gone) {
					w.t.Fatalf("expected old folder %q pruned", gone)
				}
			}
			for _, kept := range []string{"hist-01-refused", "hist-02-refused"} {
				if !slices.Contains(w.attemptFolders, kept) {
					w.t.Fatalf("refused folder %q pruned before newer passed attempts: %v", kept, w.attemptFolders)
				}
			}
			newestDir := filepath.Base(filepath.Dir(w.attemptPath))
			if !slices.Contains(w.attemptFolders, newestDir) {
				w.t.Fatalf("newest refusal %q missing from %v", newestDir, w.attemptFolders)
			}
		},
		`an empty workspace directory and a directory containing an existing custom package.json`: func(w *world) {
			w.prereqEmptyDir = w.t.TempDir()
			w.prereqCustomDir = w.t.TempDir()
			customPkg := filepath.Join(w.prereqCustomDir, "testdata", "tools", "cucumber", "package.json")
			if err := os.MkdirAll(filepath.Dir(customPkg), 0o755); err != nil {
				w.t.Fatal(err)
			}
			if err := os.WriteFile(customPkg, []byte(`{"custom":true}`), 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.prereqBlockDir = w.t.TempDir()
			if err := os.MkdirAll(filepath.Join(w.prereqBlockDir, "testdata", "tools", "cucumber", "package.json"), 0o755); err != nil {
				w.t.Fatal(err)
			}
			w.prereqSymDir = w.t.TempDir()
			symDir := filepath.Join(w.prereqSymDir, "testdata", "tools", "cucumber")
			if err := os.MkdirAll(symDir, 0o755); err != nil {
				w.t.Fatal(err)
			}
			if err := os.Symlink(customPkg, filepath.Join(symDir, "package.json")); err != nil {
				w.t.Fatal(err)
			}
		},
		`prereq.WriteMissing runs for cucumber on empty, custom, directory-blocked, and symlink-blocked targets`: func(w *world) {
			if err := prereq.WriteMissing(w.prereqEmptyDir, "cucumber"); err != nil {
				w.t.Fatal(err)
			}
			if err := prereq.WriteMissing(w.prereqCustomDir, "cucumber"); err != nil {
				w.t.Fatal(err)
			}
			w.prereqBlockErr = prereq.WriteMissing(w.prereqBlockDir, "cucumber")
			w.prereqSymErr = prereq.WriteMissing(w.prereqSymDir, "cucumber")
		},
		`the empty directory receives pinned package.json and package-lock.json`: func(w *world) {
			for _, name := range []string{"package.json", "package-lock.json"} {
				b, err := os.ReadFile(filepath.Join(w.prereqEmptyDir, "testdata", "tools", "cucumber", name))
				if err != nil || len(b) == 0 {
					w.t.Fatalf("missing pinned %s: err=%v", name, err)
				}
			}
		},
		`the existing custom package.json is preserved unchanged`: func(w *world) {
			b, err := os.ReadFile(filepath.Join(w.prereqCustomDir, "testdata", "tools", "cucumber", "package.json"))
			if err != nil || string(b) != `{"custom":true}` {
				w.t.Fatalf("custom package.json overwritten: %q err=%v", string(b), err)
			}
			lockB, err := os.ReadFile(filepath.Join(w.prereqCustomDir, "testdata", "tools", "cucumber", "package-lock.json"))
			if err != nil || len(lockB) == 0 {
				w.t.Fatalf("missing pinned package-lock.json beside custom package.json: err=%v", err)
			}
		},
		`both non-regular targets return an error`: func(w *world) {
			if w.prereqBlockErr == nil {
				w.t.Fatal("expected error for directory package.json target")
			}
			if w.prereqSymErr == nil {
				w.t.Fatal("expected error for symlink package.json target")
			}
		},
		`KOGEN_CUCUMBER points to a directory with @cucumber/cucumber/bin/cucumber.js`: func(w *world) {
			dir := w.t.TempDir()
			bin := filepath.Join(dir, "@cucumber", "cucumber", "bin", "cucumber.js")
			if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
				w.t.Fatal(err)
			}
			if err := os.WriteFile(bin, []byte(""), 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.cucumberDir = dir
			w.t.Setenv("KOGEN_CUCUMBER", dir)
			w.cucumberGot = prereq.Cucumber(w.t)

			modDir := w.t.TempDir()
			if err := os.WriteFile(filepath.Join(modDir, "go.mod"), []byte("module example.test/m\n"), 0o644); err != nil {
				w.t.Fatal(err)
			}
			localMod := filepath.Join(modDir, "testdata", "tools", "cucumber", "node_modules")
			localBin := filepath.Join(localMod, "@cucumber", "cucumber", "bin", "cucumber.js")
			if err := os.MkdirAll(filepath.Dir(localBin), 0o755); err != nil {
				w.t.Fatal(err)
			}
			if err := os.WriteFile(localBin, []byte(""), 0o644); err != nil {
				w.t.Fatal(err)
			}
			w.t.Chdir(modDir)
			w.t.Setenv("KOGEN_CUCUMBER", w.t.TempDir())
			w.cucumberFallback = prereq.Cucumber(w.t)
			w.cucumberWantFB = localMod
		},
		`prereq.Cucumber returns KOGEN_CUCUMBER directly`: func(w *world) {
			if w.cucumberGot != w.cucumberDir {
				w.t.Fatalf("Cucumber=%q want %q", w.cucumberGot, w.cucumberDir)
			}
			gotReal, err1 := filepath.EvalSymlinks(w.cucumberFallback)
			wantReal, err2 := filepath.EvalSymlinks(w.cucumberWantFB)
			if err1 != nil || err2 != nil || gotReal != wantReal {
				w.t.Fatalf("Cucumber fallback=%q (%v) want %q (%v)", w.cucumberFallback, err1, w.cucumberWantFB, err2)
			}
		},
	}
}

func TestLivingSpec(t *testing.T) {
	scenarios, err := parseFeatures("features")
	if err != nil {
		t.Fatal(err)
	}
	bindings := buildSteps()
	var mu sync.Mutex
	used := map[string]bool{}
	t.Run("scenarios", func(t *testing.T) {
		for _, sc := range scenarios {
			sc := sc
			usesEnv := sc.name == "Prerequisite helper writes missing pinned files safely and respects KOGEN_CUCUMBER"
			t.Run(sc.file+"/"+sc.name, func(t *testing.T) {
				if !usesEnv {
					t.Parallel()
				}
				w := &world{t: t}
				for _, st := range sc.steps {
					fn, ok := bindings[st.text]
					if !ok {
						t.Fatalf("%s:%d: unbound step %q", sc.file, st.line, st.text)
					}
					mu.Lock()
					used[st.text] = true
					mu.Unlock()
					fn(w)
				}
			})
		}
	})
	for text := range bindings {
		if !used[text] {
			t.Errorf("unused step binding: %q", text)
		}
	}
}
