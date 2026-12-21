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

func TestFinishedRunLeftAliveFailsWithCauseDriver(t *testing.T) {
	outPath := os.Getenv("FRLA_RESULT")
	if outPath == "" {
		t.Fatal("FRLA_RESULT is required")
	}
	mode := os.Getenv("FRLA_MODE")
	graceMS, err := strconv.Atoi(os.Getenv("FRLA_GRACE_MS"))
	if err != nil || graceMS <= 0 {
		t.Fatalf("FRLA_GRACE_MS must be a positive integer: %q", os.Getenv("FRLA_GRACE_MS"))
	}

	p := newProj(t)
	pidFile := filepath.Join(p.Aux, "child.pid")
	recordChild := mode == "passing_sleep"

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
		scenario := os.Getenv("FRLA_SCENARIO")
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
	default:
		t.Fatalf("unknown FRLA_MODE: %q", mode)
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
	t.Cleanup(func() { acceptanceExitGrace = oldGrace })

	s, _ := p.session()
	log := &memLog{}
	in := p.input(1)
	in.RunDir = filepath.Join(p.Aux, "run")
	in.Log = log

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var attempt *Attempt
	if mode == "attempt_passing_sleep" {
		stepBoundMS, err := strconv.Atoi(os.Getenv("FRLA_STEP_BOUND_MS"))
		if err != nil || stepBoundMS <= 0 {
			t.Fatalf("FRLA_STEP_BOUND_MS must be a positive integer: %q", os.Getenv("FRLA_STEP_BOUND_MS"))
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
	result := map[string]any{
		"err":             errText,
		"failing":         pass.Failing,
		"feedback":        pass.Feedback(p.Config.Acceptance.Run, ""),
		"complete_events": log.named("acceptance_report_complete"),
	}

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

	b, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
