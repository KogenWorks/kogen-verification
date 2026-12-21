package verify

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func ts(sec int64, ms int) string {
	return `{"seconds":` + itoa(int(sec)) + `,"nanos":` + itoa(ms*1_000_000) + `}`
}

func partialReport(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.ndjson")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// stepMessages are the messages of a test case whose steps (ids s1..) wait the given
// milliseconds; the last one has no testStepFinished when running is set.
func stepMessages(waits []int, running bool) []string {
	var steps []string
	var pickleSteps []string
	var ast []string
	for i := range waits {
		n := itoa(i + 1)
		ast = append(ast, `{"id":"a`+n+`","keyword":"Given ","location":{"line":`+itoa(i+3)+`}}`)
		pickleSteps = append(pickleSteps, `{"id":"ps`+n+`","text":"wait `+n+`","astNodeIds":["a`+n+`"]}`)
		steps = append(steps, `{"id":"s`+n+`","pickleStepId":"ps`+n+`"}`)
	}
	steps = append(steps, `{"id":"h1","hookId":"hk1"}`)
	out := []string{
		`{"meta":{}}`,
		`{"gherkinDocument":{"feature":{"children":[{"scenario":{"id":"sc","location":{"line":2},"steps":[` + strings.Join(ast, ",") + `]}}]}}}`,
		`{"pickle":{"id":"p1","steps":[` + strings.Join(pickleSteps, ",") + `]}}`,
		`{"hook":{"id":"hk1","sourceReference":{"uri":"features/steps/x.js","location":{"line":7}}}}`,
		`{"hook":{"id":"hk2","sourceReference":{"uri":"features/steps/y.js","location":{"line":2}}}}`,
		`{"testCase":{"id":"tc1","pickleId":"p1","testSteps":[` + strings.Join(steps, ",") + `]}}`,
		`{"testRunHookStarted":{"id":"rh1","hookId":"hk2","timestamp":` + ts(100, 0) + `}}`,
		`{"testRunHookFinished":{"testRunHookStartedId":"rh1","result":{"duration":{"seconds":1,"nanos":500000000}}}}`,
		`{"testCaseStarted":{"id":"c1","testCaseId":"tc1"}}`,
	}
	at := int64(101)
	for i, ms := range waits {
		n := itoa(i + 1)
		out = append(out, `{"testStepStarted":{"testCaseStartedId":"c1","testStepId":"s`+n+`","timestamp":`+ts(at, 0)+`}}`)
		if running && i == len(waits)-1 {
			break
		}
		out = append(out, `{"testStepFinished":{"testCaseStartedId":"c1","testStepId":"s`+n+`","testStepResult":{"duration":{"seconds":`+itoa(ms/1000)+`,"nanos":`+itoa(ms%1000*1_000_000)+`}}}}`)
		at++
	}
	return out
}

func TestReadStepTimes(t *testing.T) {
	t.Parallel()
	endedAt := time.Unix(110, 0).UTC().Format(time.RFC3339Nano)
	t.Run("slowest first, labels, still running, cap of five", func(t *testing.T) {
		lines := append(stepMessages([]int{3000, 0, 800, 200, 0, 60000}, true), `{"testStepSta`)
		got := stepTimeLines(readStepTimes(partialReport(t, lines...), endedAt))
		want := []string{
			"Slowest Cucumber steps before the stop (from its report, slowest first):",
			"  4.0s, still running when stopped: acceptance.feature line 8: Given wait 6",
			"  3.0s: acceptance.feature line 3: Given wait 1",
			"  1.5s: a hook at features/steps/y.js line 2",
			"  0.8s: acceptance.feature line 5: Given wait 3",
			"  0.2s: acceptance.feature line 6: Given wait 4",
		}
		if !slices.Equal(got, want) {
			t.Fatalf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})
	t.Run("a started step after the end never goes below zero, test-step hooks and unresolved steps are labeled", func(t *testing.T) {
		lines := []string{
			`{"hook":{"id":"hk1"}}`,
			`{"testCase":{"id":"tc1","testSteps":[{"id":"s1","hookId":"hk1"}]}}`,
			`{"testCaseStarted":{"id":"c1","testCaseId":"tc1"}}`,
			`{"testStepStarted":{"testCaseStartedId":"c1","testStepId":"s1","timestamp":` + ts(500, 0) + `}}`,
			`{"testStepFinished":{"testCaseStartedId":"c1","testStepId":"s1","testStepResult":{"duration":{"seconds":2,"nanos":0}}}}`,
			`{"testStepStarted":{"testCaseStartedId":"c1","testStepId":"zz","timestamp":` + ts(500, 0) + `}}`,
		}
		got := stepTimeLines(readStepTimes(partialReport(t, lines...), endedAt))
		want := []string{
			"Slowest Cucumber steps before the stop (from its report, slowest first):",
			"  2.0s: a hook (location not reported)",
			"  0.0s, still running when stopped: a step (location not reported)",
		}
		if !slices.Equal(got, want) {
			t.Fatalf("lines = %q, want %q", got, want)
		}
	})
	t.Run("equal wall times keep the order of first appearance (the hook is slower)", func(t *testing.T) {
		got := readStepTimes(partialReport(t, stepMessages([]int{500, 500}, false)...), endedAt)
		if len(got) != 3 || got[0].label != "a hook at features/steps/y.js line 2" || got[1].label != "acceptance.feature line 3: Given wait 1" || got[2].label != "acceptance.feature line 4: Given wait 2" {
			t.Fatalf("entries = %+v", got)
		}
	})
	t.Run("no report or no timed entry says so", func(t *testing.T) {
		want := []string{"Its Cucumber report recorded no step times before the stop."}
		for name, path := range map[string]string{
			"missing": filepath.Join(t.TempDir(), "none.ndjson"),
			"meta":    partialReport(t, `{"meta":{}}`, `{"source":{}}`, `not json`, `[1]`, `{"testCaseSta`),
		} {
			if got := stepTimeLines(readStepTimes(path, endedAt)); !slices.Equal(got, want) {
				t.Errorf("%s: lines = %q", name, got)
			}
		}
	})
}

func TestApprovalAcceptanceTimeoutLines(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	s := sys.NewWith(os.Environ(), root)
	report := filepath.Join(root, "report.ndjson")
	feature := filepath.Join(root, ".kogen/intents/demo")
	if err := os.MkdirAll(feature, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(feature, "acceptance.feature"), []byte("Feature: F\n  Scenario: S\n    Given x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, command string
		want          []string
	}{
		{"no report", "echo out-marker; sleep 30", []string{"Its Cucumber report recorded no step times before the stop."}},
		{"report with a step", `printf '%s\n' '{"hook":{"id":"h"}}' '{"testRunHookStarted":{"id":"r","hookId":"h","timestamp":{"seconds":1,"nanos":0}}}' > "$KOGEN_ACCEPTANCE_REPORT"; sleep 30`,
			[]string{"Slowest Cucumber steps before the stop (from its report, slowest first):"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := NewAttempt(root, "demo", nil)
			a.timeout = 1500 * time.Millisecond
			a.Plan("acceptance")
			_, err := RunAcceptance(a.Into(context.Background()), s, root, Tools{}, "demo", c.command, report, nil, nil)
			e, ok := sys.AsError(a.Refuse(err))
			if !ok || e.Reason != "step_timeout" {
				t.Fatalf("refusal = %v", e)
			}
			steps := slices.Index(e.Lines, "Steps that ran, with wall time (each step has its own 1s limit):")
			if steps < 0 {
				steps = slices.IndexFunc(e.Lines, func(l string) bool { return strings.HasPrefix(l, "Steps that ran, with wall time") })
			}
			first := slices.Index(e.Lines, c.want[0])
			if first < 0 || steps < 0 || first >= steps || slices.Index(e.Lines, "Command: "+c.command) >= first {
				t.Fatalf("lines = %q", e.Lines)
			}
			if c.name == "no report" && e.Lines[steps-1] != c.want[0] {
				t.Fatalf("the line is not right before the steps that ran: %q", e.Lines)
			}
		})
	}
}

func TestShapeTimeoutKeepsFirstRecordedFailure(t *testing.T) {
	p := newProj(t)
	p.Config.Acceptance.Run = `printf '%s\n' '{"testStepFinished":{"testStepResult":{"status":"FAILED","message":"waiting for networkidle password=private-example"}}}' '{"testStepFinished":{"testStepResult":{"status":"FAILED","message":"later error"}}}' '{"truncated":' > "$KOGEN_ACCEPTANCE_REPORT"; echo .F--; sleep 30`
	_, restore := ContractShapeAcceptanceDeadline(time.Second)
	defer restore()
	r := p.readiness()
	r.BoundShapeAcceptance = true
	s, _ := p.session()
	_, err := r.Check(context.Background(), s, fixtureSlug)
	e, ok := sys.AsError(err)
	if !ok || e.Reason != "not_ready" {
		t.Fatalf("expected timeout refusal, got %v", err)
	}
	text := strings.Join(e.Lines, "\n")
	if !strings.Contains(text, "waiting for networkidle password=[REDACTED]") || strings.Contains(text, "private-example") || strings.Contains(text, "later error") {
		t.Fatalf("wrong timeout evidence %q", text)
	}
}

func TestBuildAcceptanceDeadlineDefault(t *testing.T) {
	if buildAcceptanceDeadline != 30*time.Minute {
		t.Fatalf("got buildAcceptanceDeadline = %v, want %v", buildAcceptanceDeadline, 30*time.Minute)
	}
}

func TestBuildAcceptanceTimeout(t *testing.T) {
	cases := []struct {
		name         string
		setupRun     func(t *testing.T, p *proj, pidFile string) string
		wantContains []string
		checkChild   bool
	}{
		{
			name: "partial report with failed scenario and child process",
			setupRun: func(t *testing.T, p *proj, pidFile string) string {
				t.Helper()
				featureText := "Feature: Cards\n  Scenario: Cards section\n    Then the cards load\n"
				expected, err := project.ParseGherkin(featureText)
				if err != nil {
					t.Fatal(err)
				}
				reportPath := writeReport(t, p.Aux, "cards.ndjson", simpleMessages(
					project.FeaturePath(fixtureSlug),
					expected,
					reportOpts{results: []obj{{"status": "FAILED", "message": "card count mismatch"}}},
				))
				return fmt.Sprintf(
					`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600 & echo $! > %s; sleep 600`,
					shellQuote(reportPath),
					shellQuote(pidFile),
				)
			},
			wantContains: []string{"acceptance timed out", "the default", "set acceptance.timeout in .kogen/project.yaml", "Cards section", "card count mismatch"},
			checkChild:   true,
		},
		{
			name: "silent command without report",
			setupRun: func(t *testing.T, _ *proj, _ string) string {
				t.Helper()
				return "sleep 600"
			},
			wantContains: []string{"acceptance timed out", "the default", "set acceptance.timeout in .kogen/project.yaml", "wrote no output"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newProj(t)
			pidFile := filepath.Join(p.Aux, "child.pid")
			p.Config.Acceptance.Run = tc.setupRun(t, p, pidFile)

			old := buildAcceptanceDeadline
			buildAcceptanceDeadline = 300 * time.Millisecond
			defer func() { buildAcceptanceDeadline = old }()

			s, _ := p.session()
			in := p.input(1)
			in.RunDir = filepath.Join(p.Aux, "run")
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			began := time.Now()
			pass, err := Verify(ctx, s, in)
			elapsed := time.Since(began)

			if err != nil {
				t.Fatalf("got err = %v, want nil", err)
			}
			if elapsed >= 10*time.Second {
				t.Fatalf("got elapsed = %v, want < 10s", elapsed)
			}
			if pass.Green {
				t.Fatalf("got pass.Green = true, want false")
			}
			if !slices.Equal(pass.Failing, []string{"acceptance"}) {
				t.Fatalf("got pass.Failing = %v, want [acceptance]", pass.Failing)
			}
			fb := pass.Feedback(p.Config.Acceptance.Run, "")
			for _, want := range tc.wantContains {
				if !strings.Contains(fb, want) {
					t.Errorf("feedback missing %q:\n%s", want, fb)
				}
			}
			if tc.checkChild {
				raw, rerr := os.ReadFile(pidFile)
				if rerr != nil {
					t.Fatalf("read child pid: %v", rerr)
				}
				pid, perr := strconv.Atoi(strings.TrimSpace(string(raw)))
				if perr != nil || pid <= 0 {
					t.Fatalf("got child pid = %q (%v), want positive integer", strings.TrimSpace(string(raw)), perr)
				}
				if syscall.Kill(pid, 0) != syscall.ESRCH {
					t.Fatalf("child process %d is still alive after Verify returned", pid)
				}
			}
		})
	}
}

func TestBuildAcceptanceConfiguredLimit(t *testing.T) {
	cases := []struct {
		name            string
		defaultLimit    time.Duration
		timeout         time.Duration
		timeoutExplicit bool
		setupRun        func(t *testing.T, p *proj) string
		wantGreen       bool
		wantFailing     []string
		wantContains    []string
	}{
		{
			name:            "explicit duration bounds Verify and names acceptance.timeout",
			defaultLimit:    30 * time.Minute,
			timeout:         300 * time.Millisecond,
			timeoutExplicit: true,
			setupRun: func(t *testing.T, p *proj) string {
				t.Helper()
				featureText := "Feature: Cards\n  Scenario: Cards section\n    Then the cards load\n"
				expected, err := project.ParseGherkin(featureText)
				if err != nil {
					t.Fatal(err)
				}
				reportPath := writeReport(t, p.Aux, "cards.ndjson", simpleMessages(
					project.FeaturePath(fixtureSlug),
					expected,
					reportOpts{results: []obj{{"status": "FAILED", "message": "card count mismatch"}}},
				))
				return fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`, shellQuote(reportPath))
			},
			wantGreen:    false,
			wantFailing:  []string{"acceptance"},
			wantContains: []string{"limit 300ms, from acceptance.timeout", "Cards section", "card count mismatch"},
		},
		{
			name:            "unset setting uses buildAcceptanceDeadline and names default",
			defaultLimit:    300 * time.Millisecond,
			timeout:         project.DefaultAcceptanceTimeout,
			timeoutExplicit: false,
			setupRun: func(t *testing.T, _ *proj) string {
				t.Helper()
				return "sleep 600"
			},
			wantGreen:    false,
			wantFailing:  []string{"acceptance"},
			wantContains: []string{"limit 300ms, the default; set acceptance.timeout in .kogen/project.yaml to raise it, or none to remove it"},
		},
		{
			name:            "explicit none removes the limit",
			defaultLimit:    300 * time.Millisecond,
			timeout:         0,
			timeoutExplicit: true,
			setupRun: func(t *testing.T, p *proj) string {
				t.Helper()
				return fmt.Sprintf(`sleep 1; cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green))
			},
			wantGreen:   true,
			wantFailing: []string{},
		},
		{
			name:            "explicit duration replaces shorter default",
			defaultLimit:    300 * time.Millisecond,
			timeout:         5 * time.Second,
			timeoutExplicit: true,
			setupRun: func(t *testing.T, p *proj) string {
				t.Helper()
				return fmt.Sprintf(`sleep 1; cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green))
			},
			wantGreen:   true,
			wantFailing: []string{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newProj(t)
			p.Config.Acceptance.Run = tc.setupRun(t, p)
			p.Config.Acceptance.Timeout = tc.timeout
			p.Config.Acceptance.TimeoutExplicit = tc.timeoutExplicit

			old := buildAcceptanceDeadline
			buildAcceptanceDeadline = tc.defaultLimit
			defer func() { buildAcceptanceDeadline = old }()

			s, _ := p.session()
			in := p.input(1)
			in.RunDir = filepath.Join(p.Aux, "run")
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			began := time.Now()
			pass, err := Verify(ctx, s, in)
			elapsed := time.Since(began)

			if err != nil {
				t.Fatalf("got err = %v, want nil", err)
			}
			if elapsed >= 10*time.Second {
				t.Fatalf("got elapsed = %v, want < 10s", elapsed)
			}
			if pass.Green != tc.wantGreen {
				t.Fatalf("got pass.Green = %v, want %v (feedback: %s)", pass.Green, tc.wantGreen, pass.Feedback(p.Config.Acceptance.Run, ""))
			}
			if !slices.Equal(pass.Failing, tc.wantFailing) {
				t.Fatalf("got pass.Failing = %v, want %v", pass.Failing, tc.wantFailing)
			}
			fb := pass.Feedback(p.Config.Acceptance.Run, "")
			for _, want := range tc.wantContains {
				if !strings.Contains(fb, want) {
					t.Errorf("feedback missing %q:\n%s", want, fb)
				}
			}
		})
	}
}

func TestResolveAcceptanceLimit(t *testing.T) {
	cases := []struct {
		name string
		cfg  *project.Config
		want acceptanceLimit
	}{
		{
			name: "nil config uses buildAcceptanceDeadline",
			cfg:  nil,
			want: acceptanceLimit{timeout: 30 * time.Minute, explicit: false},
		},
		{
			name: "nil acceptance uses buildAcceptanceDeadline",
			cfg:  &project.Config{},
			want: acceptanceLimit{timeout: 30 * time.Minute, explicit: false},
		},
		{
			name: "unset acceptance timeout uses buildAcceptanceDeadline",
			cfg:  &project.Config{Acceptance: &project.Acceptance{Timeout: 5 * time.Second, TimeoutExplicit: false}},
			want: acceptanceLimit{timeout: 30 * time.Minute, explicit: false},
		},
		{
			name: "explicit duration replaces buildAcceptanceDeadline",
			cfg:  &project.Config{Acceptance: &project.Acceptance{Timeout: 5 * time.Second, TimeoutExplicit: true}},
			want: acceptanceLimit{timeout: 5 * time.Second, explicit: true},
		},
		{
			name: "explicit none sets zero timeout",
			cfg:  &project.Config{Acceptance: &project.Acceptance{Timeout: 0, TimeoutExplicit: true}},
			want: acceptanceLimit{timeout: 0, explicit: true},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveAcceptanceLimit(tc.cfg); got != tc.want {
				t.Fatalf("got resolveAcceptanceLimit() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestTimedOutAcceptanceFeedbackFormat(t *testing.T) {
	featureText := "Feature: Cards\n  Scenario: Cards section\n    Then the cards load\n"
	expected, err := project.ParseGherkin(featureText)
	if err != nil {
		t.Fatal(err)
	}
	report := writeReport(t, t.TempDir(), "cards.ndjson", simpleMessages(
		project.FeaturePath(fixtureSlug),
		expected,
		reportOpts{results: []obj{{"status": "FAILED", "message": "card count mismatch"}}},
	))
	cases := []struct {
		name         string
		lim          acceptanceLimit
		wantHeadline string
	}{
		{
			name:         "default limit names acceptance.timeout guidance",
			lim:          acceptanceLimit{timeout: 30 * time.Minute, explicit: false},
			wantHeadline: "acceptance timed out after 1800.0s (limit 30m0s, the default; set acceptance.timeout in .kogen/project.yaml to raise it, or none to remove it) and was stopped with its process group",
		},
		{
			name:         "explicit limit names acceptance.timeout",
			lim:          acceptanceLimit{timeout: 15 * time.Second, explicit: true},
			wantHeadline: "acceptance timed out after 15.0s (limit 15s, from acceptance.timeout) and was stopped with its process group",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wallMS := tc.lim.timeout.Milliseconds()
			acc := timedOutAcceptance(report, sys.Result{Status: 1, Output: "partial progress line"}, wallMS, "2026-12-21T15:30:00Z", nil, tc.lim)
			if len(acc.Problems) != 1 {
				t.Fatalf("got %d problems, want 1: %v", len(acc.Problems), acc.Problems)
			}
			got := acc.Problems[0]
			firstLine, _, _ := strings.Cut(got, "\n")
			if firstLine != tc.wantHeadline {
				t.Fatalf("got headline = %q, want %q", firstLine, tc.wantHeadline)
			}
			for _, want := range []string{
				"Last started scenario: Cards section",
				"First failure recorded before the timeout:",
				"card count mismatch",
				"Its output before it was stopped (stdout and stderr, secrets masked):",
				"partial progress line",
			} {
				if !strings.Contains(got, want) {
					t.Errorf("feedback missing %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestBuildAcceptanceMaintainedFeatureUsesConfiguredLimit(t *testing.T) {
	p := newProj(t)
	maintainedPath := "spec/maintained.feature"
	featureText := "Feature: Maintained\n  Scenario: Maintained check\n    Then it holds\n"
	p.write(maintainedPath, featureText)
	p.commit("add maintained feature")

	p.Config.Acceptance.Run = fmt.Sprintf(
		`if [ "$KOGEN_ACCEPTANCE_FEATURES" = %s ]; then sleep 600; else cp %s "$KOGEN_ACCEPTANCE_REPORT"; fi`,
		shellQuote(maintainedPath),
		shellQuote(p.Green),
	)
	p.Config.Acceptance.Timeout = 300 * time.Millisecond
	p.Config.Acceptance.TimeoutExplicit = true

	s, _ := p.session()
	in := p.input(1)
	in.MaintainedFeatures = []string{maintainedPath}
	in.RunDir = filepath.Join(p.Aux, "run")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	began := time.Now()
	pass, err := Verify(ctx, s, in)
	elapsed := time.Since(began)

	if err != nil {
		t.Fatalf("got err = %v, want nil", err)
	}
	if elapsed >= 10*time.Second {
		t.Fatalf("got elapsed = %v, want < 10s", elapsed)
	}
	if pass.Green {
		t.Fatalf("got pass.Green = true, want false")
	}
	if len(pass.MaintainedFeatures) != 1 || pass.MaintainedFeatures[0].Result == nil {
		t.Fatalf("got maintained features = %+v, want 1 result", pass.MaintainedFeatures)
	}
	probs := strings.Join(pass.MaintainedFeatures[0].Result.Problems, "\n")
	if !strings.Contains(probs, "limit 300ms, from acceptance.timeout") {
		t.Fatalf("got maintained feature problems = %q, want %q", probs, "limit 300ms, from acceptance.timeout")
	}
}
