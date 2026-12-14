package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestRunHookFailureBeforeMissingScenarios(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "events")
	report := `{"hook":{"id":"h","type":"BEFORE_TEST_RUN","sourceReference":{"uri":"steps.js","location":{"line":109}}}}
{"testRunHookStarted":{"id":"r","hookId":"h"}}
{"testRunHookFinished":{"testRunHookStartedId":"r","result":{"status":"FAILED","message":"migration failed password=example-value"}}}
{"testRunHookFinished":{"result":{"status":"PASSED"}}}
`
	if err := os.WriteFile(file, []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	a := Account(dir, "acceptance.feature", []project.Scenario{{Name: "Visit", Line: 3}}, file, 1, "")
	got := strings.Join(dryRunProblems(a), "\n")
	if !strings.Contains(got, "BeforeAll") || !strings.Contains(got, "steps.js line 109") || !strings.Contains(got, "migration failed") || strings.Contains(got, "example-value") {
		t.Fatalf("wrong feedback %q", got)
	}
	if a.Scenarios[0].Status != "missing" || a.Failed != 0 || a.Passed != 0 {
		t.Fatal("hook counted as a scenario")
	}
}
func TestRunHookAfterAllBlocksEvenOnZeroExit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "events")
	report := `{"hook":{"id":"h","type":"AFTER_TEST_RUN"}}
{"testRunHookStarted":{"id":"r","hookId":"h"}}
{"testRunHookFinished":{"testRunHookStartedId":"r","result":{"status":"FAILED","exception":{"message":"cleanup failed"}}}}
`
	if err := os.WriteFile(file, []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	a := Account(dir, "acceptance.feature", nil, file, 0, "")
	got := strings.Join(dryRunProblems(a), "\n")
	if !strings.Contains(got, "AfterAll") || !strings.Contains(got, "cleanup failed") {
		t.Fatalf("wrong feedback %q", got)
	}
}

func TestRunHookWithoutLocationMasksKnownValues(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "events")
	if err := os.WriteFile(file, []byte(`{"testRunHookFinished":{"result":{"status":"FAILED","message":"bad example-value"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	a := accountRun(dir, "acceptance.feature", nil, file, 1, "", &Attempt{Redactor: NewRedactor([]string{"API_TOKEN=example-value"}, "")})
	eq(t, "hook diagnostic", strings.Join(dryRunProblems(a), "\n"), "report_hook_failed: run hook failed\nbad [REDACTED]")
}
