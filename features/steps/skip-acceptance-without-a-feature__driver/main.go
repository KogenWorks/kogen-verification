package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

type output struct {
	MissingInputField     bool     `json:"missing_input_field"`
	Panicked              bool     `json:"panicked"`
	Panic                 string   `json:"panic,omitempty"`
	Err                   string   `json:"err,omitempty"`
	Green                 bool     `json:"green"`
	Clean                 bool     `json:"clean"`
	Complete              bool     `json:"complete"`
	Valid                 bool     `json:"valid"`
	Failing               []string `json:"failing,omitempty"`
	AcceptanceNil         bool     `json:"acceptance_nil"`
	AcceptanceStatus      int      `json:"acceptance_status"`
	AcceptancePassed      int      `json:"acceptance_passed"`
	AcceptanceFailed      int      `json:"acceptance_failed"`
	AcceptanceScenarios   int      `json:"acceptance_scenarios"`
	AcceptanceProblems    int      `json:"acceptance_problems"`
	HasPassScenarioless   bool     `json:"has_pass_scenarioless"`
	PassScenarioless      bool     `json:"pass_scenarioless"`
	JSONHasScenarioless   bool     `json:"json_has_scenarioless"`
	JSONScenarioless      bool     `json:"json_scenarioless"`
	RoundtripScenarioless bool     `json:"roundtrip_scenarioless"`
	ChecksLine            string   `json:"checks_line"`
	ZeroChecksLine        string   `json:"zero_checks_line,omitempty"`
	Trace                 []string `json:"trace,omitempty"`
	MaintainedModelsOK    bool     `json:"maintained_models_ok"`
	MaintainedFeaturesOK  bool     `json:"maintained_features_ok"`
	SpecUpdateNotUpdated  bool     `json:"spec_update_not_updated"`
	UncoveredNil          bool     `json:"uncovered_nil"`
	UncoveredCountNil     bool     `json:"uncovered_count_nil"`
	JSONHasUncovered      bool     `json:"json_has_uncovered"`
	UncoveredAcceptance   []string `json:"uncovered_acceptance,omitempty"`
}

func main() {
	mode := flag.String("mode", "", "scenarioless, suite, or normal")
	flag.Parse()

	res := run(*mode)
	b, err := json.Marshal(res)
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal output: %v\n", err)
		os.Exit(2)
	}
	fmt.Println(string(b))
}

func testEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	return append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
}

func mustGit(dir string, env []string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %s: %v\n%s", strings.Join(args, " "), err, out))
	}
	return string(out)
}

func writeFile(root, rel, content string) {
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		panic(err)
	}
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func appendCmd(trace, label string) string {
	return fmt.Sprintf("printf '%%s\\n' %s >> %s", shellQuote(label), shellQuote(trace))
}

func writePassingReport(path, uri, scenarioName, stepText string, scenarioLine, stepLine int) {
	lines := []any{
		map[string]any{"gherkinDocument": map[string]any{
			"uri": uri,
			"feature": map[string]any{
				"children": []any{
					map[string]any{"scenario": map[string]any{
						"id":       "sc-1",
						"location": map[string]any{"line": scenarioLine},
						"steps": []any{
							map[string]any{"id": "st-1", "location": map[string]any{"line": stepLine}, "keyword": "Then "},
						},
						"examples": []any{},
					}},
				},
			},
		}},
		map[string]any{"pickle": map[string]any{
			"id":         "p-1",
			"uri":        uri,
			"name":       scenarioName,
			"astNodeIds": []any{"sc-1"},
			"steps": []any{
				map[string]any{"id": "ps-1", "astNodeIds": []any{"st-1"}, "text": stepText},
			},
		}},
		map[string]any{"testCase": map[string]any{
			"id":       "tc-1",
			"pickleId": "p-1",
			"testSteps": []any{
				map[string]any{"id": "ts-1", "pickleStepId": "ps-1"},
			},
		}},
		map[string]any{"testCaseStarted": map[string]any{"id": "tcs-1", "testCaseId": "tc-1"}},
		map[string]any{"testStepFinished": map[string]any{
			"testCaseStartedId": "tcs-1",
			"testStepId":        "ts-1",
			"testStepResult":    map[string]any{"status": "PASSED"},
		}},
		map[string]any{"testCaseFinished": map[string]any{"testCaseStartedId": "tcs-1"}},
	}
	var sb strings.Builder
	for _, m := range lines {
		b, err := json.Marshal(m)
		if err != nil {
			panic(err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		panic(err)
	}
}

func setScenarioless(in *verify.Input, val bool) bool {
	f := reflect.ValueOf(in).Elem().FieldByName("Scenarioless")
	if !f.IsValid() || f.Kind() != reflect.Bool || !f.CanSet() {
		return false
	}
	f.SetBool(val)
	return true
}

func readPassScenarioless(p verify.Pass) (has bool, val bool) {
	f := reflect.ValueOf(p).FieldByName("Scenarioless")
	if !f.IsValid() || f.Kind() != reflect.Bool {
		return false, false
	}
	return true, f.Bool()
}

func run(mode string) (out output) {
	tmp, err := os.MkdirTemp("", "kogen-scenarioless-driver-")
	if err != nil {
		out.Err = err.Error()
		return out
	}
	defer os.RemoveAll(tmp)

	root := filepath.Join(tmp, "repo")
	aux := filepath.Join(tmp, "aux")
	hooks := filepath.Join(tmp, "hooks")
	for _, d := range []string{root, aux, hooks} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			out.Err = err.Error()
			return out
		}
	}
	env := testEnv()
	mustGit(root, env, "init", "-q")
	mustGit(root, env, "config", "user.name", "Test Author")
	mustGit(root, env, "config", "user.email", "fixture@example.invalid")
	mustGit(root, env, "config", "core.hooksPath", hooks)
	mustGit(root, env, "config", "commit.gpgsign", "false")
	writeFile(root, ".gitignore", ".kogen/local/\nbuild/\n")
	writeFile(root, "app.txt", "initial\n")

	trace := filepath.Join(aux, "trace.txt")
	var cfg *project.Config
	var in verify.Input
	useRun := false

	switch mode {
	case "scenarioless":
		writeFile(root, "docs/spec.md", "spec\n")
		writeFile(root, "kept.qnt", "module kept {}\n")
		writeFile(root, "spec/kept.feature", "Feature: Kept\n  Scenario: Still runs\n    Then it works\n")
		mustGit(root, env, "add", "-A")
		mustGit(root, env, "commit", "-qm", "baseline")
		writeFile(root, "app.txt", "changed\n")

		keptReport := filepath.Join(aux, "kept.ndjson")
		writePassingReport(keptReport, "spec/kept.feature", "Still runs", "it works", 2, 3)

		nodeStub := filepath.Join(aux, "node")
		nodeScript := "#!/bin/sh\n" + appendCmd(trace, "maintained-model") + "\n"
		if err := os.WriteFile(nodeStub, []byte(nodeScript), 0o755); err != nil {
			out.Err = err.Error()
			return out
		}

		accCmd := fmt.Sprintf(
			`if test "$KOGEN_ACCEPTANCE_FEATURES" = "spec/kept.feature"; then cp %s "$KOGEN_ACCEPTANCE_REPORT"; %s; else %s; exit 1; fi`,
			shellQuote(keptReport),
			appendCmd(trace, "maintained-feature"),
			appendCmd(trace, "intent-acceptance"),
		)
		cfg = &project.Config{
			Fix:        []string{appendCmd(trace, "fix-1")},
			Setup:      []string{appendCmd(trace, "setup-1")},
			Acceptance: &project.Acceptance{Run: accCmd},
			Checks:     []project.Check{{Name: "lint", Run: appendCmd(trace, "lint")}},
		}
		in = verify.Input{
			Root:               root,
			Repo:               git.New(root, env),
			Config:             cfg,
			Intent:             &project.Intent{Slug: "no-feature"},
			MaintainedModels:   []project.ModelSpec{{Path: "kept.qnt"}},
			MaintainedFeatures: []string{"spec/kept.feature"},
			MaintainedSpecs:    &verify.MaintainedSpecs{Specs: []string{"docs/spec.md"}, Implementation: []string{"app.txt"}},
			Start:              strings.TrimSpace(mustGit(root, env, "rev-parse", "HEAD")),
			N:                  1,
			RunDir:             filepath.Join(aux, "run"),
			Tools:              verify.Tools{Node: nodeStub, Quint: "quint"},
		}
		if !setScenarioless(&in, true) {
			out.MissingInputField = true
			return out
		}
		useRun = true

	case "suite":
		writeFile(root, "suite/uncovered.feature", "Feature: Uncovered\n  Scenario: Never run\n    Then it runs\n")
		mustGit(root, env, "add", "-A")
		mustGit(root, env, "commit", "-qm", "baseline")

		cfg = &project.Config{
			Acceptance: &project.Acceptance{Run: "exit 1"},
			Checks:     []project.Check{{Name: "lint", Run: "true"}},
		}
		in = verify.Input{
			Root:            root,
			Repo:            git.New(root, env),
			Config:          cfg,
			Intent:          &project.Intent{Slug: "no-feature"},
			AcceptanceSuite: &verify.AcceptanceSuite{Location: "suite/", RequireFullCoverage: true},
			Start:           strings.TrimSpace(mustGit(root, env, "rev-parse", "HEAD")),
			N:               1,
			RunDir:          filepath.Join(aux, "run"),
		}
		if !setScenarioless(&in, true) {
			out.MissingInputField = true
			return out
		}

	case "normal":
		writeFile(root, ".kogen/intents/normal/acceptance.feature", "Feature: Normal\n  Scenario: Runs\n    Then it runs\n")
		writeFile(root, "suite/uncovered.feature", "Feature: Uncovered\n  Scenario: Never run\n    Then it runs\n")
		mustGit(root, env, "add", "-A")
		mustGit(root, env, "commit", "-qm", "baseline")

		normalReport := filepath.Join(aux, "normal.ndjson")
		writePassingReport(normalReport, ".kogen/intents/normal/acceptance.feature", "Runs", "it runs", 2, 3)

		accCmd := fmt.Sprintf(`%s; cp %s "$KOGEN_ACCEPTANCE_REPORT"`, appendCmd(trace, "intent-acceptance"), shellQuote(normalReport))
		cfg = &project.Config{
			Acceptance: &project.Acceptance{Run: accCmd},
			Checks:     []project.Check{{Name: "lint", Run: "true"}},
		}
		in = verify.Input{
			Root:            root,
			Repo:            git.New(root, env),
			Config:          cfg,
			Intent:          &project.Intent{Slug: "normal"},
			AcceptanceSuite: &verify.AcceptanceSuite{Location: "suite/"},
			Start:           strings.TrimSpace(mustGit(root, env, "rev-parse", "HEAD")),
			N:               1,
			RunDir:          filepath.Join(aux, "run"),
		}
		if !setScenarioless(&in, false) {
			out.MissingInputField = true
			return out
		}

	default:
		out.Err = "unknown mode: " + mode
		return out
	}

	s := sys.NewWith(env, root)
	var sb strings.Builder
	s.Stderr = &sb

	var pass verify.Pass
	var runErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				out.Panicked = true
				out.Panic = fmt.Sprint(r)
			}
		}()
		if useRun {
			pass, runErr = verify.Run(context.Background(), s, in)
		} else {
			pass, runErr = verify.Verify(context.Background(), s, in)
		}
	}()
	if out.Panicked {
		return out
	}
	if runErr != nil {
		out.Err = runErr.Error()
		return out
	}

	out.Green = pass.Green
	out.Clean = pass.Clean
	out.Valid = pass.Valid()
	out.Complete = pass.Complete(cfg, nil, nil)
	out.Failing = pass.Failing
	out.ChecksLine = pass.ChecksLine()
	if pass.Acceptance == nil {
		out.AcceptanceNil = true
	} else {
		out.AcceptanceStatus = pass.Acceptance.Status
		out.AcceptancePassed = pass.Acceptance.Passed
		out.AcceptanceFailed = pass.Acceptance.Failed
		out.AcceptanceScenarios = len(pass.Acceptance.Scenarios)
		out.AcceptanceProblems = len(pass.Acceptance.Problems)
	}
	out.HasPassScenarioless, out.PassScenarioless = readPassScenarioless(pass)

	raw, err := json.Marshal(pass)
	if err != nil {
		out.Err = err.Error()
		return out
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		out.Err = err.Error()
		return out
	}
	if v, ok := fields["scenarioless"]; ok {
		out.JSONHasScenarioless = true
		var b bool
		_ = json.Unmarshal(v, &b)
		out.JSONScenarioless = b
	}
	var roundTrip verify.Pass
	if err := json.Unmarshal(raw, &roundTrip); err == nil {
		_, out.RoundtripScenarioless = readPassScenarioless(roundTrip)
	}

	if traceBytes, err := os.ReadFile(trace); err == nil {
		out.Trace = strings.Fields(string(traceBytes))
	}
	if len(pass.MaintainedModels) == 1 && pass.MaintainedModels[0].Result.State == "ok" {
		out.MaintainedModelsOK = true
	}
	if len(pass.MaintainedFeatures) == 1 && pass.MaintainedFeatures[0].Result != nil && pass.MaintainedFeatures[0].Result.Passed == 1 && len(pass.MaintainedFeatures[0].Result.Problems) == 0 {
		out.MaintainedFeaturesOK = true
	}
	if pass.SpecUpdate != nil && pass.SpecUpdate.SpecsNotUpdated {
		out.SpecUpdateNotUpdated = true
	}
	out.UncoveredNil = pass.UncoveredAcceptance == nil
	out.UncoveredCountNil = pass.UncoveredAcceptanceCount == nil
	_, out.JSONHasUncovered = fields["uncovered_acceptance"]
	out.UncoveredAcceptance = pass.UncoveredAcceptance

	if mode == "normal" {
		zeroPass := verify.Pass{
			Acceptance: &verify.Acceptance{Scenarios: []verify.ScenarioResult{}},
			Model:      verify.ModelNone,
			Checks:     []verify.CommandResult{{Name: "lint"}},
		}
		out.ZeroChecksLine = zeroPass.ChecksLine()
	}

	return out
}
