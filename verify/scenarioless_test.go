package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestScenariolessPassRunsNoAcceptanceAndStillRunsChecks(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	if err := os.Remove(filepath.Join(p.Root, project.FeaturePath(fixtureSlug))); err != nil {
		t.Fatal(err)
	}
	p.write("docs/spec.md", "spec\n")
	p.write("kept.qnt", "module kept {}\n")
	p.write("spec/kept.feature", fixtureFeature)
	p.commit("scenarioless baseline")
	p.write("app.txt", "changed\n")

	keptExpected, err := project.ParseGherkin(fixtureFeature)
	if err != nil {
		t.Fatal(err)
	}
	keptReport := writeReport(t, p.Aux, "kept.ndjson", simpleMessages("spec/kept.feature", keptExpected, reportOpts{}))

	trace := p.trace("trace")
	nodeStub := filepath.Join(p.Aux, "node")
	if err := os.WriteFile(nodeStub, []byte("#!/bin/sh\n"+appendTo(trace, "maintained-model")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	accCmd := fmt.Sprintf(
		`if test "$KOGEN_ACCEPTANCE_FEATURES" = "spec/kept.feature"; then cp %s "$KOGEN_ACCEPTANCE_REPORT"; %s; else %s; exit 1; fi`,
		shellQuote(keptReport),
		appendTo(trace, "maintained-feature"),
		appendTo(trace, "intent-acceptance"),
	)
	p.Config = &project.Config{
		Fix:        []string{appendTo(trace, "fix-1")},
		Setup:      []string{appendTo(trace, "setup-1")},
		Acceptance: &project.Acceptance{Run: accCmd},
		Checks:     []project.Check{{Name: "lint", Run: appendTo(trace, "lint")}},
	}
	in := p.input(1)
	in.Scenarioless = true
	in.MaintainedModels = []project.ModelSpec{{Path: "kept.qnt"}}
	in.MaintainedFeatures = []string{"spec/kept.feature"}
	in.MaintainedSpecs = &MaintainedSpecs{Specs: []string{"docs/spec.md"}, Implementation: []string{"app.txt"}}
	in.Tools = Tools{Node: nodeStub, Quint: "quint"}

	s, _ := p.session()
	pass, err := Run(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green || !pass.Clean || !pass.Valid() || !pass.Complete(p.Config, nil, nil) {
		t.Fatalf("got green=%v clean=%v valid=%v complete=%v failing=%v, want all true", pass.Green, pass.Clean, pass.Valid(), pass.Complete(p.Config, nil, nil), pass.Failing)
	}
	if !pass.Scenarioless {
		t.Fatalf("got pass.Scenarioless=false, want true")
	}
	if pass.Acceptance == nil {
		t.Fatal("got pass.Acceptance=nil, want non-nil zero-scenario acceptance")
	}
	if pass.Acceptance.Status != 0 || pass.Acceptance.Passed != 0 || pass.Acceptance.Failed != 0 {
		t.Fatalf("got acceptance status/passed/failed=%d/%d/%d, want 0/0/0", pass.Acceptance.Status, pass.Acceptance.Passed, pass.Acceptance.Failed)
	}
	if pass.Acceptance.Scenarios == nil || len(pass.Acceptance.Scenarios) != 0 {
		t.Fatalf("got acceptance.Scenarios=%#v, want empty non-nil slice", pass.Acceptance.Scenarios)
	}
	if pass.Acceptance.Problems == nil || len(pass.Acceptance.Problems) != 0 {
		t.Fatalf("got acceptance.Problems=%#v, want empty non-nil slice", pass.Acceptance.Problems)
	}
	if pass.Acceptance.BindingProblems == nil || len(pass.Acceptance.BindingProblems) != 0 {
		t.Fatalf("got acceptance.BindingProblems=%#v, want empty non-nil slice", pass.Acceptance.BindingProblems)
	}
	if got, want := pass.ChecksLine(), "model not applicable, lint passed"; got != want {
		t.Fatalf("got ChecksLine()=%q, want %q", got, want)
	}
	ran := p.ran("trace")
	if slices.Contains(ran, "intent-acceptance") {
		t.Fatalf("got intent-acceptance in trace %v, want skipped", ran)
	}
	for _, wantItem := range []string{"fix-1", "setup-1", "maintained-model", "maintained-feature", "lint"} {
		if !slices.Contains(ran, wantItem) {
			t.Fatalf("got trace %v, want %q present", ran, wantItem)
		}
	}
	if len(pass.MaintainedModels) != 1 || pass.MaintainedModels[0].Result.State != "ok" {
		t.Fatalf("got MaintainedModels=%#v, want 1 ok result", pass.MaintainedModels)
	}
	if len(pass.MaintainedFeatures) != 1 || pass.MaintainedFeatures[0].Result == nil || pass.MaintainedFeatures[0].Result.Passed != len(keptExpected) {
		t.Fatalf("got MaintainedFeatures=%#v, want 1 passed result with %d scenarios", pass.MaintainedFeatures, len(keptExpected))
	}
	if pass.SpecUpdate == nil || !pass.SpecUpdate.SpecsNotUpdated {
		t.Fatalf("got SpecUpdate=%#v, want SpecsNotUpdated=true", pass.SpecUpdate)
	}

	raw, err := json.Marshal(pass)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if got := string(fields["scenarioless"]); got != "true" {
		t.Fatalf("got JSON scenarioless=%q, want %q", got, "true")
	}
	var decoded Pass
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.Scenarioless {
		t.Fatalf("got decoded.Scenarioless=false, want true")
	}
}

func TestScenariolessPassWithAcceptanceSuiteDoesNotPanic(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.write("suite/uncovered.feature", fixtureFeature)
	p.commit("suite")
	p.Config = &project.Config{
		Acceptance: &project.Acceptance{Run: "exit 1"},
		Checks:     []project.Check{{Name: "lint", Run: "true"}},
	}
	in := p.input(1)
	in.Scenarioless = true
	in.AcceptanceSuite = &AcceptanceSuite{Location: "suite/", RequireFullCoverage: true}

	s, _ := p.session()
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green {
		t.Fatalf("got green=false failing=%v, want green=true", pass.Failing)
	}
	if pass.UncoveredAcceptance != nil || pass.UncoveredAcceptanceCount != nil {
		t.Fatalf("got uncovered=%#v count=%#v, want nil/nil", pass.UncoveredAcceptance, pass.UncoveredAcceptanceCount)
	}
	raw, err := json.Marshal(pass)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["uncovered_acceptance"]; ok {
		t.Fatalf("got uncovered_acceptance in JSON %s, want omitted", raw)
	}
}

func TestOnlyAScenariolessInputSkipsAcceptance(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.write("suite/uncovered.feature", fixtureFeature)
	p.commit("suite")
	trace := p.trace("trace")
	p.Config = &project.Config{
		Acceptance: &project.Acceptance{Run: fmt.Sprintf(`%s; cp %s "$KOGEN_ACCEPTANCE_REPORT"`, appendTo(trace, "intent-acceptance"), shellQuote(p.Green))},
		Checks:     []project.Check{{Name: "lint", Run: "true"}},
	}
	in := p.input(1)
	in.Scenarioless = false
	in.AcceptanceSuite = &AcceptanceSuite{Location: "suite/"}

	s, _ := p.session()
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green {
		t.Fatalf("got green=false failing=%v, want green=true", pass.Failing)
	}
	if !slices.Contains(p.ran("trace"), "intent-acceptance") {
		t.Fatalf("got trace=%v, want intent-acceptance to run", p.ran("trace"))
	}
	if pass.Scenarioless {
		t.Fatalf("got pass.Scenarioless=true, want false")
	}
	wantUncovered := []string{"suite/uncovered.feature"}
	if !reflect.DeepEqual(pass.UncoveredAcceptance, wantUncovered) {
		t.Fatalf("got UncoveredAcceptance=%#v, want %#v", pass.UncoveredAcceptance, wantUncovered)
	}
	raw, err := json.Marshal(pass)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["scenarioless"]; ok {
		t.Fatalf("got scenarioless in JSON %s, want omitted", raw)
	}
	zeroPass := Pass{
		Acceptance: &Acceptance{Scenarios: []ScenarioResult{}},
		Model:      ModelNone,
		Checks:     []CommandResult{{Name: "lint"}},
	}
	if got, want := zeroPass.ChecksLine(), "acceptance 0/0, model not applicable, lint passed"; got != want {
		t.Fatalf("got ChecksLine()=%q, want %q", got, want)
	}
}
