package verify

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func TestParallelGroupBoundaries(t *testing.T) {
	t.Parallel()
	s := sys.NewWith(nil, ".")
	items := []item{
		{kind: "check", command: "go build ./..."},
		{kind: "check", command: "go vet ./..."},
		{kind: "check", command: "go build ./...", parallelGroup: "one"},
		{kind: "check", command: "mix test", parallelGroup: "one"},
		{kind: "check", command: "mix credo", parallelGroup: "two"},
		{kind: "check", command: "go vet ./...", parallelGroup: "two"},
		{kind: "check", command: "go build ./..."},
		{kind: "check", command: "mix test"},
		{kind: "check", command: "mix credo"},
	}
	for start, want := range map[int]int{0: 2, 2: 4, 4: 6, 6: 7, 7: 8, 8: 9} {
		if got := cohortEnd(items, start, s); got != want {
			t.Errorf("start %d: got end %d, want %d", start, got, want)
		}
	}
}

func TestParallelGroupOverlapAndEvidence(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.write("suite/one.feature", fixtureFeature)
	p.write("suite/two.feature", fixtureFeature)
	// The first command cannot finish until the second starts. Both must
	// publish distinct coverage reports and join before the final check.
	cfg, err := project.ParseConfig(`version: 1
commands:
  setup:
    - 'mkdir -p build'
  checks:
    - name: first
      parallel_group: quality
      run: 'test -f build/accepted || exit 5; while ! test -f build/ready; do sleep .05; done; echo "{\"executed_features\":[\"suite/one.feature\"]}" > "$KOGEN_CHECK_REPORT"; touch build/done'
    - name: second
      parallel_group: quality
      run: 'echo "{\"executed_features\":[\"suite/two.feature\"]}" > "$KOGEN_CHECK_REPORT"; touch build/ready'
    - name: tail
      run: 'test -f build/done'
`, project.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Acceptance = p.Config.Acceptance
	cfg.Acceptance.Run = "touch build/accepted || exit 6; " + cfg.Acceptance.Run
	p.Config = cfg
	in := p.input(1)
	in.AcceptanceSuite = &AcceptanceSuite{Location: "suite", RequireFullCoverage: true}
	s, _ := p.session()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pass, err := Verify(ctx, s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Complete(cfg, mustScenarios(t), nil) || len(pass.UncoveredAcceptance) != 0 || len(pass.Setup) != 1 {
		t.Fatalf("incomplete grouped pass: %+v", pass)
	}
}

func TestParallelGroupCancellationAndTail(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.Config.Checks = []project.Check{
		{Name: "first", Run: "while ! test -f build/ready; do sleep .05; done; exit 17", ParallelGroup: "one"},
		{Name: "second", Run: "mkdir -p build && touch build/ready && exec sleep 60", ParallelGroup: "one"},
		{Name: "tail", Run: appendTo(p.trace("tail"), "ran")},
	}
	s, _ := p.session()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pass, err := Verify(ctx, s, p.input(1))
	if err != nil {
		t.Fatal(err)
	}
	if pass.Green || len(pass.Checks) != 1 || pass.Checks[0].Status != 17 || !slices.Equal(pass.Failing, []string{"first"}) ||
		len(pass.Cancelled) != 1 || pass.Cancelled[0].Name != "second" || pass.Cancelled[0].Status != -1 ||
		!slices.Equal(pass.NotRun, []string{"tail"}) || len(p.ran("tail")) != 0 {
		t.Fatalf("failed group: %+v", pass)
	}
}

func TestParallelGroupMutationsStayRed(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.Config.Checks = []project.Check{
		{Name: "one", Run: "echo changed > app.txt", ParallelGroup: "quality"},
		{Name: "two", Run: "true", ParallelGroup: "quality"},
	}
	in := p.input(1)
	intact := false
	in.Intact = func() error { intact = true; return nil }
	s, _ := p.session()
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !intact || pass.Green || !slices.Equal(pass.Moved, []string{"app.txt"}) {
		t.Fatalf("intact=%v pass=%+v", intact, pass)
	}
}

func TestParallelGroupHonorsSerialPasses(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"dependency", "retry", "approval", "stage"} {
		t.Run(mode, func(t *testing.T) {
			p := newProj(t)
			p.Config.Checks = []project.Check{
				{Name: "one", Run: "exit 17", ParallelGroup: "quality"},
				{Name: "two", Run: "true", ParallelGroup: "quality"},
			}
			ctx := context.Background()
			in := p.input(2)
			first, second := "one", "two"
			switch mode {
			case "dependency":
				in.Dependencies = map[string][]string{"two": {"one"}}
			case "retry":
				in.PreviousRed = []string{"two"}
				in.Config.Checks[0].Run, in.Config.Checks[1].Run = "true", "exit 17"
				first, second = "two", "one"
			case "approval":
				ctx = NewAttempt(p.Root, fixtureSlug, nil).Into(ctx)
			case "stage":
				in.Stage = &Stage{ID: "partial", Checks: []string{"exit 17", "true"}}
				first, second = "stage-partial-1", "stage-partial-2"
			}
			s, _ := p.session()
			pass, err := Verify(ctx, s, in)
			if err != nil {
				t.Fatal(err)
			}
			if pass.Green || len(pass.Checks) != 1 || pass.Checks[0].Name != first || pass.Checks[0].Status != 17 ||
				!slices.Contains(pass.NotRun, second) || len(pass.Cancelled)+len(pass.Speculative) != 0 {
				t.Fatalf("%s: %+v", mode, pass)
			}
		})
	}
}
