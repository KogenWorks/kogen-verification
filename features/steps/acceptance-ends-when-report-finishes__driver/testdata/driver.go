package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestAcceptanceEndsWhenReportFinishesDriver(t *testing.T) {
	outPath := os.Getenv("AEWRF_RESULT")
	if outPath == "" {
		t.Fatal("AEWRF_RESULT is required")
	}
	mode := os.Getenv("AEWRF_MODE")
	result := map[string]any{}

	switch mode {
	case "default":
		result["grace_ns"] = int64(acceptanceExitGrace)
	case "passing_sleep", "failing_sleep", "attempt_passing_sleep", "no_finished_sleep", "cutoff_sleep":
		graceMS, err := strconv.Atoi(os.Getenv("AEWRF_GRACE_MS"))
		if err != nil || graceMS <= 0 {
			t.Fatalf("AEWRF_GRACE_MS must be a positive integer: %q", os.Getenv("AEWRF_GRACE_MS"))
		}
		p := newProj(t)
		pidFile := filepath.Join(p.Aux, "child.pid")
		recordChild := mode == "passing_sleep" || mode == "failing_sleep"

		var featureText string
		var reportPath string
		switch mode {
		case "passing_sleep", "attempt_passing_sleep":
			featureText = "Feature: Pass\n  Scenario: Single passing scenario\n    Then it succeeds\n"
			p.write(project.FeaturePath(fixtureSlug), featureText)
			p.commit("set single passing scenario")
			expected, err := project.ParseGherkin(featureText)
			if err != nil {
				t.Fatal(err)
			}
			events := append(
				simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{}),
				obj{"testRunFinished": obj{"success": true}},
			)
			reportPath = writeReport(t, p.Aux, "pass.ndjson", events)
		case "failing_sleep":
			scenario := os.Getenv("AEWRF_SCENARIO")
			featureText = fmt.Sprintf("Feature: Cards\n  Scenario: %s\n    Then the cards load\n", scenario)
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
			reportPath = writeReport(t, p.Aux, "fail.ndjson", events)
		case "no_finished_sleep":
			featureText = "Feature: Pass\n  Scenario: Single passing scenario\n    Then it succeeds\n"
			p.write(project.FeaturePath(fixtureSlug), featureText)
			p.commit("set no_finished scenario")
			expected, err := project.ParseGherkin(featureText)
			if err != nil {
				t.Fatal(err)
			}
			events := simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{})
			reportPath = writeReport(t, p.Aux, "nofinished.ndjson", events)
		case "cutoff_sleep":
			featureText = "Feature: Pass\n  Scenario: Single passing scenario\n    Then it succeeds\n"
			p.write(project.FeaturePath(fixtureSlug), featureText)
			p.commit("set cutoff scenario")
			expected, err := project.ParseGherkin(featureText)
			if err != nil {
				t.Fatal(err)
			}
			events := append(
				simpleMessages(project.FeaturePath(fixtureSlug), expected, reportOpts{}),
				obj{"testRunFinished": obj{"success": true}},
			)
			reportPath = filepath.Join(p.Aux, "cutoff.ndjson")
			raw := strings.Join(reportLines(events), "\n") + "\n{\"testRunFinished\":"
			if err := os.WriteFile(reportPath, []byte(raw), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		if recordChild {
			p.Config.Acceptance.Run = fmt.Sprintf(
				`sleep 600 & echo $! > %s; cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`,
				shellQuote(pidFile),
				shellQuote(reportPath),
			)
		} else {
			p.Config.Acceptance.Run = fmt.Sprintf(
				`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`,
				shellQuote(reportPath),
			)
		}

		oldGrace := acceptanceExitGrace
		acceptanceExitGrace = time.Duration(graceMS) * time.Millisecond
		defer func() { acceptanceExitGrace = oldGrace }()

		if mode == "no_finished_sleep" || mode == "cutoff_sleep" {
			deadlineMS, err := strconv.Atoi(os.Getenv("AEWRF_DEADLINE_MS"))
			if err != nil || deadlineMS <= 0 {
				t.Fatalf("AEWRF_DEADLINE_MS must be a positive integer: %q", os.Getenv("AEWRF_DEADLINE_MS"))
			}
			oldDeadline := buildAcceptanceDeadline
			buildAcceptanceDeadline = time.Duration(deadlineMS) * time.Millisecond
			defer func() { buildAcceptanceDeadline = oldDeadline }()
		}

		s, _ := p.session()
		log := &memLog{}
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		in.Log = log

		timeout := 6 * time.Second
		if mode == "no_finished_sleep" || mode == "cutoff_sleep" || mode == "attempt_passing_sleep" {
			timeout = 10 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		var attempt *Attempt
		if mode == "attempt_passing_sleep" {
			stepBoundMS, err := strconv.Atoi(os.Getenv("AEWRF_STEP_BOUND_MS"))
			if err != nil || stepBoundMS <= 0 {
				t.Fatalf("AEWRF_STEP_BOUND_MS must be a positive integer: %q", os.Getenv("AEWRF_STEP_BOUND_MS"))
			}
			attempt = NewAttempt(p.Root, fixtureSlug, nil)
			attempt.timeout = time.Duration(stepBoundMS) * time.Millisecond
			ctx = attempt.Into(ctx)
		}

		pass, verr := Verify(ctx, s, in)
		errText := ""
		if verr != nil {
			errText = verr.Error()
		}
		result["err"] = errText
		result["green"] = pass.Green
		result["failing"] = pass.Failing
		result["feedback"] = pass.Feedback(p.Config.Acceptance.Run, "")
		result["has_acceptance"] = pass.Acceptance != nil
		if pass.Acceptance != nil {
			result["acceptance_status"] = pass.Acceptance.Status
		}
		result["complete_events"] = log.named("acceptance_report_complete")

		if recordChild {
			pid := 0
			alive := false
			if b, rerr := os.ReadFile(pidFile); rerr == nil {
				pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
				if pid > 0 {
					alive = syscall.Kill(pid, 0) != syscall.ESRCH
				}
			}
			result["pid"] = pid
			result["child_alive"] = alive
		}
		if attempt != nil {
			attempt.mu.Lock()
			for _, st := range attempt.steps {
				if st.Name == "acceptance" {
					result["attempt_step_status"] = st.Status
					result["attempt_step_timed_out"] = st.TimedOut
				}
			}
			attempt.mu.Unlock()
		}
	default:
		t.Fatalf("unknown AEWRF_MODE: %q", mode)
	}

	b, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
