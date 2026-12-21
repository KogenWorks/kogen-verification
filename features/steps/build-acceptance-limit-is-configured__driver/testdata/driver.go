package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestBuildAcceptanceLimitIsConfiguredDriver(t *testing.T) {
	outPath := os.Getenv("BALIC_RESULT")
	if outPath == "" {
		t.Fatal("BALIC_RESULT is required")
	}
	mode := os.Getenv("BALIC_MODE")
	result := map[string]any{}

	switch mode {
	case "default":
		result["deadline_ns"] = int64(buildAcceptanceDeadline)
	case "explicit_timeout", "default_timeout", "none_timeout", "explicit_replaces_default":
		p := newProj(t)
		switch mode {
		case "explicit_timeout":
			explicitMS, err := strconv.Atoi(os.Getenv("BALIC_EXPLICIT_MS"))
			if err != nil || explicitMS <= 0 {
				t.Fatalf("BALIC_EXPLICIT_MS must be a positive integer: %q", os.Getenv("BALIC_EXPLICIT_MS"))
			}
			scenario := os.Getenv("BALIC_SCENARIO")
			failureMsg := os.Getenv("BALIC_FAILURE_MSG")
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
			p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"; sleep 600`, shellQuote(reportPath))
			p.Config.Acceptance.Timeout = time.Duration(explicitMS) * time.Millisecond
			p.Config.Acceptance.TimeoutExplicit = true
		case "default_timeout":
			defaultMS, err := strconv.Atoi(os.Getenv("BALIC_DEFAULT_MS"))
			if err != nil || defaultMS <= 0 {
				t.Fatalf("BALIC_DEFAULT_MS must be a positive integer: %q", os.Getenv("BALIC_DEFAULT_MS"))
			}
			old := buildAcceptanceDeadline
			buildAcceptanceDeadline = time.Duration(defaultMS) * time.Millisecond
			defer func() { buildAcceptanceDeadline = old }()

			p.Config.Acceptance.Run = "sleep 600"
			p.Config.Acceptance.Timeout = project.DefaultAcceptanceTimeout
			p.Config.Acceptance.TimeoutExplicit = false
		case "none_timeout":
			defaultMS, err := strconv.Atoi(os.Getenv("BALIC_DEFAULT_MS"))
			if err != nil || defaultMS <= 0 {
				t.Fatalf("BALIC_DEFAULT_MS must be a positive integer: %q", os.Getenv("BALIC_DEFAULT_MS"))
			}
			sleepSecs, err := strconv.Atoi(os.Getenv("BALIC_SLEEP_SECS"))
			if err != nil || sleepSecs <= 0 {
				t.Fatalf("BALIC_SLEEP_SECS must be a positive integer: %q", os.Getenv("BALIC_SLEEP_SECS"))
			}
			old := buildAcceptanceDeadline
			buildAcceptanceDeadline = time.Duration(defaultMS) * time.Millisecond
			defer func() { buildAcceptanceDeadline = old }()

			p.Config.Acceptance.Run = fmt.Sprintf(`sleep %d; cp %s "$KOGEN_ACCEPTANCE_REPORT"`, sleepSecs, shellQuote(p.Green))
			p.Config.Acceptance.Timeout = 0
			p.Config.Acceptance.TimeoutExplicit = true
		case "explicit_replaces_default":
			defaultMS, err := strconv.Atoi(os.Getenv("BALIC_DEFAULT_MS"))
			if err != nil || defaultMS <= 0 {
				t.Fatalf("BALIC_DEFAULT_MS must be a positive integer: %q", os.Getenv("BALIC_DEFAULT_MS"))
			}
			explicitMS, err := strconv.Atoi(os.Getenv("BALIC_EXPLICIT_MS"))
			if err != nil || explicitMS <= 0 {
				t.Fatalf("BALIC_EXPLICIT_MS must be a positive integer: %q", os.Getenv("BALIC_EXPLICIT_MS"))
			}
			sleepSecs, err := strconv.Atoi(os.Getenv("BALIC_SLEEP_SECS"))
			if err != nil || sleepSecs <= 0 {
				t.Fatalf("BALIC_SLEEP_SECS must be a positive integer: %q", os.Getenv("BALIC_SLEEP_SECS"))
			}
			old := buildAcceptanceDeadline
			buildAcceptanceDeadline = time.Duration(defaultMS) * time.Millisecond
			defer func() { buildAcceptanceDeadline = old }()

			p.Config.Acceptance.Run = fmt.Sprintf(`sleep %d; cp %s "$KOGEN_ACCEPTANCE_REPORT"`, sleepSecs, shellQuote(p.Green))
			p.Config.Acceptance.Timeout = time.Duration(explicitMS) * time.Millisecond
			p.Config.Acceptance.TimeoutExplicit = true
		}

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
	default:
		t.Fatalf("unknown BALIC_MODE: %q", mode)
	}

	b, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
