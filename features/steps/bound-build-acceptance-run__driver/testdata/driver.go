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

func TestBoundBuildAcceptanceRunDriver(t *testing.T) {
	outPath := os.Getenv("BBEAR_RESULT")
	if outPath == "" {
		t.Fatal("BBEAR_RESULT is required")
	}
	mode := os.Getenv("BBEAR_MODE")
	result := map[string]any{}

	switch mode {
	case "default":
		result["deadline_ns"] = int64(buildAcceptanceDeadline)
	case "report_sleep", "silent_sleep", "timely":
		deadlineMS, err := strconv.Atoi(os.Getenv("BBEAR_DEADLINE_MS"))
		if err != nil || deadlineMS <= 0 {
			t.Fatalf("BBEAR_DEADLINE_MS must be a positive integer: %q", os.Getenv("BBEAR_DEADLINE_MS"))
		}
		p := newProj(t)
		pidFile := filepath.Join(p.Aux, "child.pid")
		switch mode {
		case "report_sleep":
			scenario := os.Getenv("BBEAR_SCENARIO")
			failureMsg := os.Getenv("BBEAR_FAILURE_MSG")
			featureText := fmt.Sprintf("Feature: Cards\n  Scenario: %s\n    Then the cards load\n", scenario)
			expected, err := project.ParseGherkin(featureText)
			if err != nil {
				t.Fatal(err)
			}
			reportPath := writeReport(t, p.Aux, "cards.ndjson", simpleMessages(
				project.FeaturePath(fixtureSlug),
				expected,
				reportOpts{results: []obj{{"status": "FAILED", "message": failureMsg}}},
			))
			p.Config.Acceptance.Run = fmt.Sprintf(
				`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600 & echo $! > %s; sleep 600`,
				shellQuote(reportPath),
				shellQuote(pidFile),
			)
		case "silent_sleep":
			p.Config.Acceptance.Run = "sleep 600"
		}
		old := buildAcceptanceDeadline
		buildAcceptanceDeadline = time.Duration(deadlineMS) * time.Millisecond
		defer func() { buildAcceptanceDeadline = old }()

		s, _ := p.session()
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		began := time.Now()
		pass, verr := Verify(ctx, s, in)
		elapsedMS := time.Since(began).Milliseconds()

		errText := ""
		if verr != nil {
			errText = verr.Error()
		}
		result["elapsed_ms"] = elapsedMS
		result["err"] = errText
		result["green"] = pass.Green
		result["failing"] = pass.Failing
		result["feedback"] = pass.Feedback(p.Config.Acceptance.Run, "")
		if mode == "report_sleep" {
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
	default:
		t.Fatalf("unknown BBEAR_MODE: %q", mode)
	}

	b, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
