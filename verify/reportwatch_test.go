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
)

func TestAcceptanceExitGraceDefault(t *testing.T) {
	if acceptanceExitGrace != 10*time.Second {
		t.Fatalf("got acceptanceExitGrace = %s, want %s", acceptanceExitGrace, 10*time.Second)
	}
}

func TestReportFinished(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cases := []struct {
		name    string
		content string
		missing bool
		empty   bool
		want    bool
	}{
		{
			name:    "complete passing report",
			content: "{\"meta\":{}}\n{\"testRunFinished\":{\"success\":true}}\n",
			want:    true,
		},
		{
			name:    "complete failing report",
			content: "{\"meta\":{}}\n{\"testRunFinished\":{\"success\":false}}\n",
			want:    true,
		},
		{
			name:    "missing testRunFinished",
			content: "{\"meta\":{}}\n{\"testCaseFinished\":{}}\n",
			want:    false,
		},
		{
			name:    "empty file",
			content: "",
			want:    false,
		},
		{
			name:    "whitespace only file",
			content: "   \n\t\n",
			want:    false,
		},
		{
			name:    "missing file",
			missing: true,
			want:    false,
		},
		{
			name:  "empty path",
			empty: true,
			want:  false,
		},
		{
			name:    "cut-off last line after testRunFinished",
			content: "{\"testRunFinished\":{\"success\":true}}\n{\"testRunFinished\":",
			want:    false,
		},
		{
			name:    "null JSON line after testRunFinished",
			content: "{\"testRunFinished\":{\"success\":true}}\nnull\n",
			want:    false,
		},
		{
			name:    "testRunFinished with null value",
			content: "{\"testRunFinished\":null}\n",
			want:    false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var path string
			switch {
			case tc.empty:
				path = ""
			case tc.missing:
				path = filepath.Join(dir, "does-not-exist.ndjson")
			default:
				path = filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".ndjson")
				if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := reportFinished(path); got != tc.want {
				t.Fatalf("got reportFinished() = %t, want %t", got, tc.want)
			}
		})
	}
}

func contractAcceptanceGrace(t *testing.T, d time.Duration) {
	t.Helper()
	old := acceptanceExitGrace
	acceptanceExitGrace = d
	t.Cleanup(func() { acceptanceExitGrace = old })
}

func contractBuildDeadline(t *testing.T, d time.Duration) {
	t.Helper()
	old := buildAcceptanceDeadline
	buildAcceptanceDeadline = d
	t.Cleanup(func() { buildAcceptanceDeadline = old })
}

func assertChildStopped(t *testing.T, pidFile string) {
	t.Helper()
	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil || pid <= 0 {
		t.Fatalf("got invalid child pid %q (err=%v)", string(pidBytes), err)
	}
	if syscall.Kill(pid, 0) != syscall.ESRCH {
		t.Fatalf("child process %d still alive after Verify returned", pid)
	}
}

const leftAliveLine = "acceptance command did not exit after its run finished: something it started is still open (a connection, a child process or a timer); close it in the step files or the driver"

func TestAcceptanceReportWatch(t *testing.T) {
	t.Run("passing report stopped after grace fails with the left-alive cause", func(t *testing.T) {
		p := newProj(t)
		featureText := "Feature: Pass\n  Scenario: Single passing scenario\n    Then it succeeds\n"
		p.write(project.FeaturePath(fixtureSlug), featureText)
		p.commit("set passing scenario")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		events := append(
			simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{}),
			obj{"testRunFinished": obj{"success": true}},
		)
		reportPath := writeReport(t, p.Aux, "pass.ndjson", events)
		pidFile := filepath.Join(p.Aux, "child.pid")
		p.Config.Acceptance.Run = fmt.Sprintf(
			`sleep 600 & echo $! > %s; cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`,
			shellQuote(pidFile),
			shellQuote(reportPath),
		)

		contractAcceptanceGrace(t, 100*time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = log

		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("got Verify err = %v, want nil", err)
		}
		if !slices.Equal(pass.Failing, []string{"acceptance"}) {
			t.Fatalf("got Failing = %v, want [acceptance]", pass.Failing)
		}
		if fb := pass.Feedback(p.Config.Acceptance.Run, ""); !strings.Contains(fb, leftAliveLine) {
			t.Fatalf("got feedback %q, want it to contain %q", fb, leftAliveLine)
		}
		assertChildStopped(t, pidFile)
		complete := log.named("acceptance_report_complete")
		if len(complete) != 1 || complete[0]["grace_ms"] != int64(100) {
			t.Fatalf("got acceptance_report_complete events = %v, want 1 with grace_ms 100", complete)
		}
	})

	t.Run("failing report stopped after grace yields scenario failure without timeout", func(t *testing.T) {
		p := newProj(t)
		featureText := "Feature: Cards\n  Scenario: Cards section\n    Then the cards load\n"
		p.write(project.FeaturePath(fixtureSlug), featureText)
		p.commit("set failing scenario")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		events := append(
			simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{results: []obj{{"status": "FAILED", "message": "card count mismatch"}}}),
			obj{"testRunFinished": obj{"success": false}},
		)
		reportPath := writeReport(t, p.Aux, "fail.ndjson", events)
		pidFile := filepath.Join(p.Aux, "child.pid")
		p.Config.Acceptance.Run = fmt.Sprintf(
			`sleep 600 & echo $! > %s; cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`,
			shellQuote(pidFile),
			shellQuote(reportPath),
		)

		contractAcceptanceGrace(t, 100*time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = log

		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("got Verify err = %v, want nil", err)
		}
		if !slices.Equal(pass.Failing, []string{"acceptance"}) {
			t.Fatalf("got Failing = %v, want [acceptance]", pass.Failing)
		}
		fb := pass.Feedback(p.Config.Acceptance.Run, "")
		if i, j := strings.Index(fb, leftAliveLine), strings.Index(fb, "Cards section"); i < 0 || j < i || strings.Contains(fb, "acceptance timed out") {
			t.Fatalf("unexpected feedback:\n%s", fb)
		}
		assertChildStopped(t, pidFile)
	})

	t.Run("passing report stopped after grace under Attempt records failed", func(t *testing.T) {
		p := newProj(t)
		featureText := "Feature: Pass\n  Scenario: Single passing scenario\n    Then it succeeds\n"
		p.write(project.FeaturePath(fixtureSlug), featureText)
		p.commit("set passing scenario")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		events := append(
			simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{}),
			obj{"testRunFinished": obj{"success": true}},
		)
		reportPath := writeReport(t, p.Aux, "pass.ndjson", events)
		p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`, shellQuote(reportPath))

		contractAcceptanceGrace(t, 100*time.Millisecond)
		attempt := NewAttempt(p.Root, fixtureSlug, nil)
		attempt.timeout = 5 * time.Second
		ctx, cancel := context.WithTimeout(attempt.Into(context.Background()), 10*time.Second)
		defer cancel()
		s, _ := p.session()
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = &memLog{}

		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("got Verify err = %v, want nil", err)
		}
		if !slices.Equal(pass.Failing, []string{"acceptance"}) {
			t.Fatalf("got Failing = %v, want [acceptance]", pass.Failing)
		}
		var step *AttemptStep
		attempt.mu.Lock()
		for _, st := range attempt.steps {
			if st.Name == "acceptance" {
				step = st
			}
		}
		attempt.mu.Unlock()
		if step == nil || step.Status != "failed" || step.TimedOut {
			t.Fatalf("got attempt step = %+v, want status=\"failed\" timed_out=false", step)
		}
	})

	t.Run("failing report stopped after grace under Attempt records failed", func(t *testing.T) {
		p := newProj(t)
		featureText := "Feature: Cards\n  Scenario: Cards section\n    Then the cards load\n"
		p.write(project.FeaturePath(fixtureSlug), featureText)
		p.commit("set failing scenario")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		events := append(
			simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{results: []obj{{"status": "FAILED", "message": "card count mismatch"}}}),
			obj{"testRunFinished": obj{"success": false}},
		)
		reportPath := writeReport(t, p.Aux, "fail.ndjson", events)
		pidFile := filepath.Join(p.Aux, "child.pid")
		p.Config.Acceptance.Run = fmt.Sprintf(
			`echo "runner diagnostic"; sleep 600 & echo $! > %s; cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`,
			shellQuote(pidFile),
			shellQuote(reportPath),
		)

		contractAcceptanceGrace(t, 100*time.Millisecond)
		attempt := NewAttempt(p.Root, fixtureSlug, nil)
		attempt.timeout = 5 * time.Second
		ctx, cancel := context.WithTimeout(attempt.Into(context.Background()), 10*time.Second)
		defer cancel()
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = log

		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("got Verify err = %v, want nil", err)
		}
		if !slices.Equal(pass.Failing, []string{"acceptance"}) {
			t.Fatalf("got Failing = %v, want [acceptance]", pass.Failing)
		}
		fb := pass.Feedback(p.Config.Acceptance.Run, "")
		if i, j := strings.Index(fb, leftAliveLine), strings.Index(fb, "Cards section"); i < 0 || j < i || strings.Contains(fb, "acceptance timed out") {
			t.Fatalf("unexpected feedback:\n%s", fb)
		}
		complete := log.named("acceptance_report_complete")
		if len(complete) != 1 || complete[0]["grace_ms"] != int64(100) {
			t.Fatalf("got acceptance_report_complete events = %v, want 1 with grace_ms 100", complete)
		}
		pidBytes, err := os.ReadFile(pidFile)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
		if err != nil || pid <= 0 {
			t.Fatalf("got invalid child pid %q (err=%v)", string(pidBytes), err)
		}
		if syscall.Kill(pid, 0) != syscall.ESRCH {
			t.Fatalf("child process %d still alive after Verify returned", pid)
		}
		var step *AttemptStep
		attempt.mu.Lock()
		for _, st := range attempt.steps {
			if st.Name == "acceptance" {
				step = st
			}
		}
		attempt.mu.Unlock()
		if step == nil {
			t.Fatal("missing acceptance step in attempt")
		}
		if step.Status != "failed" || step.TimedOut {
			t.Fatalf("got attempt step status=%q timed_out=%t, want status=\"failed\" timed_out=false", step.Status, step.TimedOut)
		}
		if !strings.Contains(step.Output, "runner diagnostic") {
			t.Fatalf("got attempt step output=%q, want it to contain %q", step.Output, "runner diagnostic")
		}
	})

	t.Run("missing scenario report stopped after grace fails without timeout", func(t *testing.T) {
		p := newProj(t)
		featureText := "Feature: Pass\n  Scenario: Single scenario\n    Then it succeeds\n"
		p.write(project.FeaturePath(fixtureSlug), featureText)
		p.commit("set single scenario")
		reportPath := writeReport(t, p.Aux, "missing.ndjson", []obj{
			{"meta": obj{}},
			{"testRunFinished": obj{"success": true}},
		})
		p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`, shellQuote(reportPath))

		contractAcceptanceGrace(t, 100*time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = log

		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("got Verify err = %v, want nil", err)
		}
		if !slices.Equal(pass.Failing, []string{"acceptance"}) {
			t.Fatalf("got Failing = %v, want [acceptance]", pass.Failing)
		}
		fb := pass.Feedback(p.Config.Acceptance.Run, "")
		if !strings.Contains(fb, "missing: Single scenario") || strings.Contains(fb, "acceptance timed out") {
			t.Fatalf("unexpected feedback:\n%s", fb)
		}
		complete := log.named("acceptance_report_complete")
		if len(complete) != 1 || complete[0]["grace_ms"] != int64(100) {
			t.Fatalf("got acceptance_report_complete events = %v, want 1 with grace_ms 100", complete)
		}
	})

	t.Run("command exiting non-zero within grace keeps exit status and logs no event", func(t *testing.T) {
		p := newProj(t)
		featureText := "Feature: Pass\n  Scenario: Single passing scenario\n    Then it succeeds\n"
		p.write(project.FeaturePath(fixtureSlug), featureText)
		p.commit("set passing scenario")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		events := append(
			simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{}),
			obj{"testRunFinished": obj{"success": true}},
		)
		reportPath := writeReport(t, p.Aux, "pass.ndjson", events)
		p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; exit 3`, shellQuote(reportPath))

		contractAcceptanceGrace(t, 2*time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = log

		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("got Verify err = %v, want nil", err)
		}
		if !slices.Equal(pass.Failing, []string{"acceptance"}) {
			t.Fatalf("got Failing = %v, want [acceptance]", pass.Failing)
		}
		if pass.Acceptance == nil || pass.Acceptance.Status != 3 {
			t.Fatalf("got acceptance status = %v, want 3", pass.Acceptance)
		}
		fb := pass.Feedback(p.Config.Acceptance.Run, "")
		if !strings.Contains(fb, "exit 3 with all scenarios passed") {
			t.Fatalf("unexpected feedback:\n%s", fb)
		}
		if complete := log.named("acceptance_report_complete"); len(complete) != 0 {
			t.Fatalf("got acceptance_report_complete events = %v, want none", complete)
		}
	})

	t.Run("report without testRunFinished times out without event", func(t *testing.T) {
		p := newProj(t)
		featureText := "Feature: Pass\n  Scenario: Single passing scenario\n    Then it succeeds\n"
		p.write(project.FeaturePath(fixtureSlug), featureText)
		p.commit("set passing scenario")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		reportPath := writeReport(t, p.Aux, "nofinished.ndjson", simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{}))
		p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`, shellQuote(reportPath))

		contractAcceptanceGrace(t, 100*time.Millisecond)
		contractBuildDeadline(t, 450*time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = log

		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("got Verify err = %v, want nil", err)
		}
		if fb := pass.Feedback(p.Config.Acceptance.Run, ""); !strings.Contains(fb, "acceptance timed out") {
			t.Fatalf("expected timeout feedback, got:\n%s", fb)
		}
		if complete := log.named("acceptance_report_complete"); len(complete) != 0 {
			t.Fatalf("got acceptance_report_complete events = %v, want none", complete)
		}
	})

	t.Run("report with cut-off last line times out without event", func(t *testing.T) {
		p := newProj(t)
		featureText := "Feature: Pass\n  Scenario: Single passing scenario\n    Then it succeeds\n"
		p.write(project.FeaturePath(fixtureSlug), featureText)
		p.commit("set passing scenario")
		expected, err := project.ParseGherkin(featureText)
		if err != nil {
			t.Fatal(err)
		}
		events := append(
			simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{}),
			obj{"testRunFinished": obj{"success": true}},
		)
		reportPath := filepath.Join(p.Aux, "cutoff.ndjson")
		raw := strings.Join(reportLines(events), "\n") + "\n{\"testRunFinished\":"
		if err := os.WriteFile(reportPath, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`, shellQuote(reportPath))

		contractAcceptanceGrace(t, 100*time.Millisecond)
		contractBuildDeadline(t, 450*time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = log

		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("got Verify err = %v, want nil", err)
		}
		if fb := pass.Feedback(p.Config.Acceptance.Run, ""); !strings.Contains(fb, "acceptance timed out") {
			t.Fatalf("expected timeout feedback, got:\n%s", fb)
		}
		if complete := log.named("acceptance_report_complete"); len(complete) != 0 {
			t.Fatalf("got acceptance_report_complete events = %v, want none", complete)
		}
	})
}
