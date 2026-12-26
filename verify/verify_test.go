package verify

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func TestPassRedactsSecretsInProgressAndCommandEventsButRecordsTheConfiguredCommands(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	const setup, check = "true --token abc123", "true password=abc12345"
	p.Config.Setup = []string{setup}
	p.Config.Checks = []project.Check{{Name: "lint", Run: check}}
	s, stderr := p.session()
	log, ev := &memLog{}, newEvidence()
	in := p.input(1)
	in.RunDir, in.Log, in.Evidence = filepath.Join(p.Aux, "run"), log, ev
	pass, err := Run(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "kogen: running setup-1: true --token [REDACTED]\n") || strings.Contains(stderr.String(), "abc123") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	commands := map[string]any{}
	for _, e := range log.named("command") {
		commands[e["name"].(string)] = e["command"]
	}
	eq(t, "setup event", commands["setup-1"], any("true --token [REDACTED]"))
	eq(t, "check event", commands["lint"], any("true password=[REDACTED]"))
	eq(t, "setup record", pass.Setup[0].Command, setup)
	eq(t, "check record", pass.Checks[0].Command, check)
	if !pass.Complete(p.Config, mustScenarios(t), nil) {
		t.Fatal("pass is complete")
	}
}

func TestPassRedactsCheckOutputInRecordAndLog(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	const check = "echo password=abc12345; exit 1"
	p.Config.Checks = []project.Check{{Name: "lint", Run: check}}
	s, _ := p.session()
	log, ev := &memLog{}, newEvidence()
	in := p.input(1)
	in.RunDir, in.Log, in.Evidence = filepath.Join(p.Aux, "run"), log, ev
	pass, err := Run(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "record output", pass.Checks[0].Output, "password=[REDACTED]\n")
	eq(t, "record command", pass.Checks[0].Command, check)
	var out any
	for _, e := range log.named("command_result") {
		if e["name"] == "lint" {
			out = e["output"]
		}
	}
	eq(t, "event output", out, any("password=[REDACTED]\n"))
	eqSlice(t, "failing", pass.Failing, []string{"lint"})
}

func TestAcceptanceOutputRedactedInProblems(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	p.Config.Acceptance = &project.Acceptance{Run: "echo password=abc12345; exit 2"}
	s, _ := p.session()
	in := p.input(1)
	in.RunDir, in.Log, in.Evidence = filepath.Join(p.Aux, "run"), &memLog{}, newEvidence()
	pass, err := Run(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if pass.Acceptance == nil || len(pass.Acceptance.Problems) == 0 {
		t.Fatalf("acceptance = %+v", pass.Acceptance)
	}
	eq(t, "problem", pass.Acceptance.Problems[0], "report_missing: the acceptance command exited 2; its output:\npassword=[REDACTED]")
	if fb := pass.Feedback("run", ""); strings.Contains(fb, "abc12345") {
		t.Fatalf("feedback = %s", fb)
	}
}

func TestGreenPassRunsEveryItemInOrderOnTheCleanCandidate(t *testing.T) {
	tmp := isolateTmp(t)
	p := newProj(t)
	p.Config.Setup = []string{appendTo(p.trace("order"), "setup-1"), appendTo(p.trace("order"), "setup-2")}
	p.Config.Checks = []project.Check{
		{Name: "z-first", Run: appendTo(p.trace("order"), "z-first")},
		{Name: "a-later", Run: appendTo(p.trace("order"), "a-later") + "; echo checked"},
	}
	s, stderr := p.session()
	log, ev := &memLog{}, newEvidence()
	in := p.input(1)
	in.RunDir, in.Log, in.Evidence = filepath.Join(p.Aux, "run"), log, ev
	candidate, err := p.Repo.Tree(in.Start, nil)
	if err != nil {
		t.Fatal(err)
	}

	pass, err := Run(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green || !pass.Clean || pass.N != 1 || pass.Tree != candidate {
		t.Fatalf("pass = %+v", pass)
	}
	eqSlice(t, "order", p.ran("order"), []string{"setup-1", "setup-2", "z-first", "a-later"})
	eq(t, "setup count", len(pass.Setup), 2)
	eq(t, "setup name", pass.Setup[1].Name, "setup-2")
	eq(t, "check name", pass.Checks[1].Name, "a-later")
	eq(t, "check output", pass.Checks[1].Output, "checked\n")
	eq(t, "acceptance passed", pass.Acceptance.Passed, 2)
	eq(t, "model", pass.Model.State, "none")
	eqSlice(t, "not run", pass.NotRun, nil)
	eqSlice(t, "failing", pass.Failing, nil)
	eqSlice(t, "moved", pass.Moved, nil)
	if !pass.Complete(p.Config, mustScenarios(t), nil) || !pass.Valid() {
		t.Fatal("a green pass is complete evidence")
	}
	wantProgress := regexp.MustCompile("^" + regexp.QuoteMeta("kogen: verifying (pass 1)\nkogen: running setup-1: "+p.Config.Setup[0]+"\n") +
		`kogen: setup-1 passed \(\d+ s\)\n` + regexp.QuoteMeta("kogen: running setup-2: "+p.Config.Setup[1]+"\n") +
		`kogen: setup-2 passed \(\d+ s\)\nkogen: z-first passed \(\d+ s\)\nkogen: a-later passed \(\d+ s\)\n` +
		regexp.QuoteMeta("kogen: pass 1: all checks passed\n") + "$")
	if !wantProgress.MatchString(stderr.String()) {
		t.Fatalf("progress = %q", stderr.String())
	}
	eq(t, "setup evidence", ev.counts["setup"], 2)
	eq(t, "acceptance evidence", ev.counts["acceptance"], 1)
	if _, err := os.Stat(filepath.Join(in.RunDir, "acceptance-1.ndjson")); err != nil {
		t.Fatalf("the acceptance report stays in the run folder: %v", err)
	}
	passEvents := log.named("pass")
	if len(passEvents) != 1 || passEvents[0]["green"] != true || passEvents[0]["pass"] != 1 {
		t.Fatalf("pass events = %v", passEvents)
	}
	requireNoLeftovers(t, tmp)
	// The user's checkout is untouched.
	eq(t, "status", p.git("status", "--porcelain"), "")
}

func mustScenarios(t *testing.T) []project.Scenario {
	t.Helper()
	sc, err := project.ParseGherkin(fixtureFeature)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

// ExUnit: fail_fast_verification_test.exs, failed setup.
func TestFailedSetupRetainsEvidenceAndNamesLaterSetupAndGatesWithoutAnAbsentModel(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	first := appendTo(p.trace("setup-trace"), "setup-1") + "; if grep -qx red app.txt; then echo actual-setup-red; exit 23; fi"
	later := appendTo(p.trace("setup-trace"), "setup-2")
	p.Config.Setup = []string{first, later}
	p.Config.Checks = []project.Check{{Name: "z-first", Run: "true"}, {Name: "a-later", Run: "true"}}
	p.write("app.txt", "red\n")
	s, stderr := p.session()
	log := &memLog{}
	in := p.input(1)
	in.Log = log
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"setup-2", "acceptance", "z-first", "a-later"}
	eqSlice(t, "setup trace", p.ran("setup-trace"), []string{"setup-1"})
	if pass.Green || pass.Acceptance != nil || pass.Model.State != "none" || len(pass.Checks) != 0 {
		t.Fatalf("pass = %+v", pass)
	}
	if len(pass.Setup) != 1 || pass.Setup[0].Command != first || pass.Setup[0].Status != 23 || pass.Setup[0].Output != "actual-setup-red\n" {
		t.Fatalf("setup = %+v", pass.Setup)
	}
	eqSlice(t, "not run", pass.NotRun, names)
	eqSlice(t, "failing", pass.Failing, []string{"setup-1"})
	contains(t, "progress", stderr.String(), "kogen: pass 1: setup-1 (exit 23) failed; not run because an earlier item failed: setup-2, acceptance, z-first, a-later\n")
	events := log.named("pass")
	if len(events) != 1 || events[0]["green"] != false || !slices.Equal(events[0]["failing"].([]string), []string{"setup-1"}) ||
		!slices.Equal(events[0]["not_run"].([]string), names) {
		t.Fatalf("pass event = %v", events)
	}
	feedback := pass.Feedback(p.Config.Acceptance.Run, "")
	contains(t, "feedback", feedback, "actual-setup-red")
	contains(t, "feedback", feedback, "exit status 23")
	contains(t, "feedback", feedback, "not run because an earlier item failed: "+strings.Join(names, ", "))
	b, _ := json.Marshal(pass)
	contains(t, "record", string(b), `"acceptance":"not_run"`)
	contains(t, "record", string(b), `"model":"none"`)
	contains(t, "record", string(b), `"not_run":["setup-2","acceptance","z-first","a-later"]`)
}

func TestFirstRedItemStopsTheLaterOnesAndNamesThem(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(p *proj)
		fail  string
		notRn []string
	}{
		{"acceptance", func(p *proj) { p.write("app.txt", "red\n") }, "acceptance", []string{"model", "lint", "unit"}},
		{"check", func(p *proj) {
			p.Config.Checks = []project.Check{{Name: "lint", Run: "echo lint-bad; exit 3"}, {Name: "unit", Run: appendTo(p.trace("ran"), "unit")}}
		}, "lint", []string{"unit"}},
		{"later check", func(p *proj) {
			p.Config.Checks = []project.Check{{Name: "lint", Run: appendTo(p.trace("ran"), "lint")}, {Name: "unit", Run: "exit 4"}}
		}, "unit", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateTmp(t)
			p := newProj(t)
			p.Config.Checks = []project.Check{{Name: "lint", Run: appendTo(p.trace("ran"), "lint")}, {Name: "unit", Run: appendTo(p.trace("ran"), "unit")}}
			if tc.name == "acceptance" {
				p.setModel(project.ModelPath(fixtureSlug)+" invariants=X seed=1 samples=1 steps=1", map[string]string{project.ModelPath(fixtureSlug): "module m { val X = true }\n"})
			}
			tc.setup(p)
			s, _ := p.session()
			pass, err := Verify(context.Background(), s, p.input(1))
			if err != nil {
				t.Fatal(err)
			}
			if pass.Green {
				t.Fatal("red pass is not green")
			}
			eqSlice(t, "failing", pass.Failing, []string{tc.fail})
			if tc.name == "acceptance" {
				eqSlice(t, "not run", pass.NotRun, []string{"model", "lint", "unit"})
				eq(t, "model", pass.Model.State, "not_run")
				eqSlice(t, "ran", p.ran("ran"), nil)
				contains(t, "acceptance output", pass.Acceptance.Output, "actual-case-red")
			} else {
				eqSlice(t, "not run", pass.NotRun, tc.notRn)
			}
			if tc.name == "check" {
				eqSlice(t, "ran", p.ran("ran"), nil)
			}
		})
	}
}

func TestChangesWhileTheChecksRanMakeThePassNotGreen(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	p.write("tool.sh", "#!/bin/sh\n")
	p.commit("tool")
	checkout := shellQuote(filepath.Join(p.Root, "app.txt"))
	for _, tc := range []struct {
		name  string
		check string
		moved []string
	}{
		{"scratch input rewritten", "printf 'tampered\\n' > app.txt", []string{"app.txt"}},
		{"scratch input deleted", "rm tool.sh", []string{"tool.sh"}},
		{"scratch mode changed", "chmod 755 app.txt", []string{"app.txt"}},
		{"nonignored file added", "echo x > created.txt", []string{"created.txt"}},
		{"ignored output allowed", "mkdir -p build && echo x > build/out.txt", nil},
		{"checkout edited", "printf 'edited\\n' > " + checkout, []string{"app.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.write("app.txt", "green\n")
			p.git("checkout", "--", "app.txt")
			p.Config.Checks = []project.Check{{Name: "mutating", Run: tc.check}}
			s, stderr := p.session()
			pass, err := Verify(context.Background(), s, p.input(1))
			if err != nil {
				t.Fatal(err)
			}
			eqSlice(t, "moved", pass.Moved, tc.moved)
			eqSlice(t, "failing", pass.Failing, nil)
			eq(t, "green", pass.Green, len(tc.moved) == 0)
			if len(tc.moved) > 0 {
				contains(t, "progress", stderr.String(), "kogen: pass 1: files changed while the checks ran: "+strings.Join(tc.moved, ", "))
				contains(t, "feedback", pass.Feedback("", ""), "files changed while checks ran: "+strings.Join(tc.moved, ", "))
			}
			p.git("checkout", "--", ".")
			p.git("clean", "-fdq")
		})
	}
}

func TestFixersRunOnceInTheCheckoutBeforeThePass(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	p.Config.Fix = []string{appendTo(p.trace("fix"), "fix-1") + "; printf 'fixed\\n' > fixed.txt", appendTo(p.trace("fix"), "fix-2")}
	p.Config.Checks = []project.Check{{Name: "sees-fix", Run: "test -f fixed.txt"}}
	s, _ := p.session()
	log := &memLog{}
	in := p.input(1)
	in.Log = log
	pass, err := Run(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green {
		t.Fatalf("the fixer's output is part of the candidate: %+v", pass)
	}
	eqSlice(t, "fix trace", p.ran("fix"), []string{"fix-1", "fix-2"})
	eq(t, "fixed file in the checkout", p.read("fixed.txt"), "fixed\n")
	var names []string
	for _, e := range log.named("command") {
		names = append(names, e["name"].(string))
	}
	eqSlice(t, "logged commands", names, []string{"fix-1", "fix-2", "acceptance", "sees-fix"})
	for _, e := range log.named("command_result")[:2] {
		eq(t, "fix status", e["status"], 0)
	}
	cmds := log.named("command")
	eq(t, "check cwd is the scratch folder", strings.HasPrefix(cmds[3]["cwd"].(string), os.TempDir()) || strings.Contains(cmds[3]["cwd"].(string), "kogen-verify-"), true)
}

func TestBaselineGuardRunsAfterEachFixerAndAfterThePass(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failAt   int
		fix      []string
		wantCall int
	}{
		{"after the first fixer", 1, []string{"true", "true"}, 1},
		{"after the second fixer", 2, []string{"true", "true"}, 2},
		{"after the pass", 3, []string{"true", "true"}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := isolateTmp(t)
			p := newProj(t)
			p.Config.Fix = tc.fix
			s, _ := p.session()
			calls := 0
			refusal := sys.Fail("candidate", "baseline_changed", "the Build changed acceptance files: x", 1)
			log := &memLog{}
			in := p.input(1)
			in.Log = log
			in.Intact = func() error {
				calls++
				if calls == tc.failAt {
					return refusal
				}
				return nil
			}
			_, err := Run(context.Background(), s, in)
			if err != refusal {
				t.Fatalf("err = %v, want the guard's refusal", err)
			}
			eq(t, "guard calls", calls, tc.wantCall)
			if tc.failAt == 3 {
				aborted := requireAborted(t, log, "baseline_changed")
				eq(t, "item", aborted["item"], any(""))
				eqSlice(t, "completed", aborted["completed"].([]string), []string{"acceptance"})
			} else if got := log.named("pass_aborted"); len(got) != 0 {
				t.Fatalf("a fixer refusal logged %v", got)
			}
			requireNoLeftovers(t, tmp)
		})
	}
}

func TestInterruptStopsThePassAndRemovesTheScratchFolder(t *testing.T) {
	tmp := isolateTmp(t)
	p := newProj(t)
	p.Config.Checks = []project.Check{{Name: "slow", Run: "touch '" + p.trace("started") + "'; sleep 30"}, {Name: "after", Run: appendTo(p.trace("after"), "after")}}
	s, _ := p.session()
	go func() {
		for i := 0; i < 400; i++ {
			if _, err := os.Stat(p.trace("started")); err == nil {
				s.Interrupt("SIGINT")
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	}()
	start := time.Now()
	log := &memLog{}
	in := p.input(1)
	in.Log = log
	_, err := Verify(context.Background(), s, in)
	var intr *sys.Interrupted
	if !errors.As(err, &intr) || intr.Signal != "SIGINT" {
		t.Fatalf("err = %v, want an interrupt", err)
	}
	if time.Since(start) > 20*time.Second {
		t.Fatal("the interrupt did not stop the command")
	}
	eqSlice(t, "later check", p.ran("after"), nil)
	aborted := requireAborted(t, log, "cancelled")
	eq(t, "item", aborted["item"], any("slow"))
	eqSlice(t, "completed", aborted["completed"].([]string), []string{"acceptance"})
	requireNoLeftovers(t, tmp)
}

// requireAborted checks that the pass ended with exactly one pass_aborted event, as its last
// event, with the exact keys and the cause, and returns it.
func requireAborted(t *testing.T, log *memLog, cause string) map[string]any {
	t.Helper()
	got := log.named("pass_aborted")
	if len(got) != 1 || len(log.named("pass")) != 0 {
		t.Fatalf("pass_aborted = %v, pass = %v", got, log.named("pass"))
	}
	if last := log.events[len(log.events)-1]; last["event"] != "pass_aborted" {
		t.Fatalf("last event = %v", last)
	}
	e := got[0]
	keys := []string{}
	for k := range e {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	want := []string{"cause", "checks_wall_ms", "completed", "event", "item", "pass"}
	if cause == "timeout" {
		want = []string{"cause", "checks_wall_ms", "completed", "event", "item", "item_wall_ms", "limit_ms", "pass"}
		for _, k := range []string{"limit_ms", "item_wall_ms"} {
			if _, ok := e[k].(int64); !ok {
				t.Fatalf("%s = %T", k, e[k])
			}
		}
	}
	eqSlice(t, "keys", keys, want)
	eq(t, "cause", e["cause"], any(cause))
	eq(t, "pass", e["pass"], any(1))
	if _, ok := e["checks_wall_ms"].(int64); !ok {
		t.Fatalf("checks_wall_ms = %T", e["checks_wall_ms"])
	}
	return e
}

func TestRunnerErrorLogsPassAbortedWithTheItemAndTheFinishedItems(t *testing.T) {
	tmp := isolateTmp(t)
	p := newProj(t)
	p.Config.Setup = []string{"true"}
	p.Intent.Slug = "missing-feature"
	s, _ := p.session()
	log := &memLog{}
	in := p.input(1)
	in.Log = log
	pass, err := Verify(context.Background(), s, in)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
	eq(t, "pass", pass.N, 0)
	aborted := requireAborted(t, log, "runner_error")
	eq(t, "item", aborted["item"], any("acceptance"))
	eqSlice(t, "completed", aborted["completed"].([]string), []string{"setup-1"})
	requireNoLeftovers(t, tmp)
}

func TestTreeReadFailureLogsPassAbortedBeforeAnyItem(t *testing.T) {
	tmp := isolateTmp(t)
	p := newProj(t)
	s, _ := p.session()
	log := &memLog{}
	in := p.input(1)
	in.Start = strings.Repeat("0", 40)
	in.Log = log
	if _, err := Verify(context.Background(), s, in); err == nil {
		t.Fatal("no error")
	}
	aborted := requireAborted(t, log, "tree_error")
	eq(t, "item", aborted["item"], any(""))
	eqSlice(t, "completed", aborted["completed"].([]string), []string{})
	eq(t, "wall", aborted["checks_wall_ms"], any(int64(0)))
	requireNoLeftovers(t, tmp)
}

func TestMissingDeclaredSpecificationLogsPassAbortedOther(t *testing.T) {
	tmp := isolateTmp(t)
	p := newProj(t)
	s, _ := p.session()
	log := &memLog{}
	in := p.input(1)
	in.Log = log
	in.MaintainedSpecs = &MaintainedSpecs{Specs: []string{"docs/missing-spec.md"}}
	if _, err := Verify(context.Background(), s, in); err == nil {
		t.Fatal("no error")
	}
	aborted := requireAborted(t, log, "other")
	eq(t, "item", aborted["item"], any(""))
	eqSlice(t, "completed", aborted["completed"].([]string), []string{})
	requireNoLeftovers(t, tmp)
}

func TestCommandsGetTheCallersEnvironmentTheToolsAndTheAcceptancePaths(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	p.Env = append(p.Env, "KOGEN_TEST_CALLER=caller-value")
	envFile := p.trace("env")
	dump := `{ echo "caller=$KOGEN_TEST_CALLER"; echo "node=$KOGEN_NODE"; echo "quint=$KOGEN_QUINT"; echo "cucumber=$KOGEN_CUCUMBER"; echo "cwd=$(pwd)"; } >> ` + shellQuote(envFile)
	p.Config.Setup = []string{dump}
	p.Config.Acceptance.Run = `{ echo "features=$KOGEN_ACCEPTANCE_FEATURES"; echo "report=$KOGEN_ACCEPTANCE_REPORT"; echo "cwd=$(pwd)"; } >> ` + shellQuote(envFile) + "; " + p.Config.Acceptance.Run
	p.Config.Checks = []project.Check{{Name: "env", Run: dump}}
	s, _ := p.session()
	s.Env = p.Env
	in := p.input(4)
	in.Tools = Tools{Node: "/n/node", Quint: "/q/cli.js", Cucumber: "/c/node_modules"}
	in.RunDir = filepath.Join(p.Aux, "run")
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green {
		t.Fatalf("pass = %+v", pass)
	}
	b, _ := os.ReadFile(envFile)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	contains(t, "env", lines[0], "caller=caller-value")
	for i, want := range []string{"node=/n/node", "quint=/q/cli.js", "cucumber=/c/node_modules"} {
		eq(t, "tool env", lines[1+i], want)
	}
	cwd := strings.TrimPrefix(lines[4], "cwd=")
	if cwd == p.Root || !strings.Contains(cwd, "kogen-verify-") {
		t.Fatalf("setup ran in %q, want a kogen-verify-* scratch folder", cwd)
	}
	eq(t, "features", lines[5], "features="+project.FeaturePath(fixtureSlug))
	eq(t, "report", lines[6], "report="+filepath.Join(in.RunDir, "acceptance-4.ndjson"))
	eq(t, "acceptance cwd", lines[7], "cwd="+cwd)
}

func TestExcludedIntentFoldersAndWorkspaceArtifactsStayOutOfTheCandidate(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	// Another uncommitted Intent, an ignored build output and a tracked-but-ignored input.
	p.write(".kogen/intents/other/intent.md", "# other\n")
	p.write("build/undeclared.sh", "workspace only\n")
	p.write("new.txt", "new candidate\n")
	p.Config.Checks = []project.Check{{Name: "inputs", Run: `test ! -e .kogen/intents/other && test -f new.txt && test "$(git status --porcelain)" = "" && git show HEAD:new.txt`}}
	s, _ := p.session()
	in := p.input(1)
	in.Excluded = []string{".kogen/intents/other"}
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green || pass.Checks[0].Output != "new candidate\n" {
		t.Fatalf("pass = %+v", pass)
	}
}

// ExUnit: clean_snapshot_test.exs, declared Git commands in a verification pass.
func TestDeclaredGitCommandsSeeTheExactCleanInputsInAPass(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	p.write("app.sh", "printf 'before\\n'\n")
	p.write("build/tracked.txt", "tracked ignored input\n")
	p.git("add", "-f", "build/tracked.txt")
	p.commit("baseline")
	p.write("app.sh", "printf 'candidate\\n'\n")
	if err := os.Chmod(filepath.Join(p.Root, "app.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.write("new.txt", "new candidate\n")
	if err := os.Symlink("new.txt", filepath.Join(p.Root, "link")); err != nil {
		t.Fatal(err)
	}
	p.write("build/undeclared.sh", "workspace only\n")
	p.Config.Checks = []project.Check{
		{Name: "show", Run: `git show HEAD:app.sh; git show HEAD:link; echo; git ls-files --error-unmatch new.txt; test -x app.sh; test -f build/tracked.txt`},
		{Name: "clean", Run: `test -z "$(git status --porcelain)"`},
	}
	s, _ := p.session()
	pass, err := Verify(context.Background(), s, p.input(1))
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green {
		t.Fatalf("pass = %+v", pass)
	}
	eq(t, "show output", pass.Checks[0].Output, "printf 'candidate\\n'\nnew.txt\nnew.txt\n")
	candidate, err := p.Repo.Tree(p.head(), nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "tree is the candidate", pass.Tree, candidate)
}

func TestAFixerThatExitsNonzeroDoesNotStopThePass(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	p.Config.Fix = []string{"echo fixer-noise; exit 9"}
	s, _ := p.session()
	log := &memLog{}
	in := p.input(1)
	in.Log = log
	pass, err := Run(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green {
		t.Fatalf("pass = %+v", pass)
	}
	results := log.named("command_result")
	eq(t, "fixer status is logged", results[0]["status"], 9)
	eq(t, "fixer output is logged", results[0]["output"], "fixer-noise\n")
}

func TestACancelledContextStopsBeforeAnyCommandAndLeavesNothingBehind(t *testing.T) {
	tmp := isolateTmp(t)
	p := newProj(t)
	p.Config.Setup = []string{appendTo(p.trace("ran"), "setup")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s, _ := p.session()
	_, err := Verify(ctx, s, p.input(1))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	eqSlice(t, "ran", p.ran("ran"), nil)
	requireNoLeftovers(t, tmp)
}

func TestMaintainedModelsFirstRedAndStage(t *testing.T) {
	for _, mode := range []string{"acceptance", "model", "maintained", "stage"} {
		t.Run(mode, func(t *testing.T) {
			p := newProj(t)
			p.write("own.qnt", "module own {}\n")
			p.write("first.qnt", "module first { run ExampleTest = true }\n")
			p.write("later.qnt", "module later {}\n")
			if mode == "acceptance" {
				p.write("app.txt", "red\n")
			}
			trace := p.trace("models")
			tool := filepath.Join(p.Aux, "node")
			script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + shellQuote(trace) + "\n"
			if mode == "model" {
				script += "case \"$*\" in *own.qnt*) echo own-error; exit 1;; esac\n"
			}
			if mode == "maintained" {
				script += "case \"$*\" in *first.qnt*) echo maintained-error; exit 1;; esac\n"
			}
			if err := os.WriteFile(tool, []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			in := p.input(1)
			in.Intent.Model = &project.ModelSpec{Path: "own.qnt"}
			in.MaintainedFeatures = []string{"spec/unused.feature"}
			in.MaintainedModels = []project.ModelSpec{{Path: "first.qnt", Invariants: []string{"X"}, Seed: "1", Samples: "2", Steps: "3"}, {Path: "later.qnt"}}
			in.Tools.Node, in.Tools.Quint = tool, "quint"
			p.Config.Checks = []project.Check{{Name: "after", Run: "true"}}
			if mode == "stage" {
				in.Stage = &Stage{ID: "one", Checks: []string{"true"}}
			}
			s, _ := p.session()
			pass, err := Verify(context.Background(), s, in)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "acceptance":
				eqSlice(t, "not run", pass.NotRun, []string{"model", "first.qnt", "later.qnt", "spec/unused.feature", "after"})
			case "model":
				eqSlice(t, "not run", pass.NotRun, []string{"first.qnt", "later.qnt", "spec/unused.feature", "after"})
			case "maintained":
				eqSlice(t, "failing", pass.Failing, []string{"first.qnt"})
				eqSlice(t, "not run", pass.NotRun, []string{"later.qnt", "spec/unused.feature", "after"})
				contains(t, "feedback", pass.Feedback("", ""), "first.qnt")
				contains(t, "feedback", pass.Feedback("", ""), "maintained-error")
				calls, _ := os.ReadFile(trace)
				contains(t, "detected tests", string(calls), "quint test first.qnt --backend typescript --match Test")
				if len(pass.MaintainedModels) != 2 || pass.MaintainedModels[0].Result.State != "failed" || pass.MaintainedModels[1].Result.State != "not_run" {
					t.Fatalf("outcomes: %+v", pass.MaintainedModels)
				}
				b, err := json.Marshal(pass)
				if err != nil {
					t.Fatal(err)
				}
				var decoded Pass
				if err := json.Unmarshal(b, &decoded); err != nil {
					t.Fatal(err)
				}
				if len(decoded.MaintainedModels) != 2 || decoded.MaintainedModels[0].Path != "first.qnt" || decoded.MaintainedModels[0].Result.State != "failed" {
					t.Fatalf("round trip: %+v", decoded.MaintainedModels)
				}
			case "stage":
				if !pass.Green || pass.Acceptance != nil || len(pass.MaintainedModels) != 0 || len(pass.MaintainedFeatures) != 0 {
					t.Fatalf("stage: %+v", pass)
				}
				if _, err := os.Stat(trace); !os.IsNotExist(err) {
					t.Fatalf("model ran: %v", err)
				}
			}
		})
	}
}

func TestSerialPassPrintsALineWhenEachCommandEnds(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	p.Config.Setup = []string{"true"}
	p.Config.Checks = []project.Check{{Name: "ca", Run: "true"}, {Name: "cb", Run: "exit 3"}, {Name: "cc", Run: "true"}}
	s, stderr := p.session()
	in := p.input(1)
	in.RunDir, in.Log, in.Evidence = filepath.Join(p.Aux, "run"), &memLog{}, newEvidence()
	if _, err := Run(context.Background(), s, in); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(stderr.String(), "\n") {
		if strings.HasPrefix(l, "kogen: running ") || regexp.MustCompile(`^kogen: \S+ (passed|failed, exit \d+) \(\d+ s\)$`).MatchString(l) {
			lines = append(lines, regexp.MustCompile(` \(\d+ s\)$`).ReplaceAllString(l, ""))
		}
	}
	eqSlice(t, "end lines", lines, []string{"kogen: running setup-1: true", "kogen: setup-1 passed", "kogen: ca passed", "kogen: cb failed, exit 3"})
	if strings.Contains(stderr.String(), "kogen: cc ") {
		t.Fatalf("cc never ran: %q", stderr.String())
	}
}

func TestPassCheckReadsTheBaseRevisionThroughTheMergeBase(t *testing.T) {
	isolateTmp(t)
	p := newProj(t)
	p.git("branch", "-M", "main")
	p.write("mix.lock", "base\n")
	p.commit("lock at base")
	p.write("mix.lock", "candidate\n") // uncommitted: the candidate tree differs from the base commit
	out := p.trace("lock")
	p.Config.Checks = []project.Check{{Name: "lock", Run: `git show "$(git merge-base HEAD main)":mix.lock > ` + shellQuote(out) + `; test "$(cat mix.lock)" = candidate`}}
	s, _ := p.session()
	pass, err := Run(context.Background(), s, p.input(1))
	if err != nil {
		t.Fatal(err)
	}
	if len(pass.Failing) != 0 {
		t.Fatalf("failing = %v, checks = %+v", pass.Failing, pass.Checks)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "base lock read in the scratch copy", string(got), "base\n")
}

func TestScenariolessPassRunsNoAcceptanceAndStillRunsChecks(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.Config.Acceptance.Run = appendTo(p.trace("acceptance"), "ran")
	p.Config.Checks = []project.Check{{Name: "tidy", Run: "true"}}
	in := p.input(1)
	in.Scenarioless = true
	s, _ := p.session()
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green || !pass.Complete(p.Config, []project.Scenario{}, nil) {
		t.Fatalf("scenario-less pass: %+v", pass)
	}
	if ran := p.ran("acceptance"); len(ran) != 0 {
		t.Fatalf("acceptance ran: %v", ran)
	}
}

func TestScenariolessPassWithAcceptanceSuiteDoesNotPanic(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.write("suite/demo.feature", "Feature: Demo\n")
	p.Config.Checks = []project.Check{{Name: "tidy", Run: "true"}}
	in := p.input(1)
	in.Scenarioless = true
	in.AcceptanceSuite = &AcceptanceSuite{Location: "suite/", RequireFullCoverage: true}
	s, _ := p.session()
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green || pass.UncoveredAcceptanceCount != nil {
		t.Fatalf("scenarioless pass with acceptance suite: %+v", pass)
	}
}

func TestOnlyAScenariolessInputSkipsAcceptance(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.Config.Acceptance.Run = appendTo(p.trace("acceptance"), "ran")
	s, _ := p.session()
	pass, err := Verify(context.Background(), s, p.input(1))
	if err != nil {
		t.Fatal(err)
	}
	if ran := p.ran("acceptance"); len(ran) == 0 || pass.Scenarioless || !strings.HasPrefix(pass.ChecksLine(), "acceptance ") {
		t.Fatalf("acceptance ran %v, checks line %q", ran, pass.ChecksLine())
	}
}
