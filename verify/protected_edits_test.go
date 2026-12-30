package verify

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

const (
	protectedStartConfig = `version: 1
commands:
  checks:
    - name: unit
      run: 'sh scripts/check.sh'
    - name: lint
      run: 'test -f package.json'
  acceptance:
    run: 'sh accept.sh'
protect:
  - 'package.json'
  - 'package-lock.json'
  - 'go.mod'
  - 'go.sum'
  - 'scripts/'
`
	protectedStartManifest = `{"name":"fixture","version":"1.0.0","scripts":{"check":"node check.js"}}`
	protectedStartLock     = `{"name":"fixture","version":"1.0.0","lockfileVersion":3,"packages":{"":{"name":"fixture","version":"1.0.0"}}}`
	protectedStartGoMod    = "module example.com/fixture\n\ngo 1.27.2\n"
	protectedStartScript   = "#!/bin/sh\nset -e\ntest -f app.txt\n"

	addedDependencyManifest = `{"name":"fixture","version":"1.0.0","scripts":{"check":"node check.js"},"dependencies":{"left-pad":"1.3.0"}}`
	addedDependencyLock     = `{"name":"fixture","version":"1.0.0","lockfileVersion":3,"packages":{"":{"name":"fixture","version":"1.0.0","dependencies":{"left-pad":"1.3.0"}},"node_modules/left-pad":{"version":"1.3.0","resolved":"https://registry.npmjs.org/left-pad/-/left-pad-1.3.0.tgz","integrity":"sha512-XI5MPzVNApjAyhQzphX8BkmKsKUxD4LdyK24iZeQGinBN9yTQT3bFlCBy/aVx2HrNcqQGsdot8ghrjyrvMCoEA=="}}}`
)

func newProtectedProj(t *testing.T) *proj {
	t.Helper()
	p := newProj(t)
	p.write("accept.sh", p.Config.Acceptance.Run+"\n")
	p.write(project.ConfigPath, protectedStartConfig)
	p.write("package.json", protectedStartManifest)
	p.write("package-lock.json", protectedStartLock)
	p.write("go.mod", protectedStartGoMod)
	p.write("go.sum", "")
	p.write("scripts/check.sh", protectedStartScript)
	if err := os.Chmod(filepath.Join(p.Root, "scripts/check.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.commit("protected baseline")
	config, err := project.ParseConfig(protectedStartConfig, project.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	p.Config = config
	return p
}

func (p *proj) protectedInput(allowed ...string) Input {
	in := p.input(1)
	for _, path := range allowed {
		in.AllowedProtected = append(in.AllowedProtected, project.ProtectedEdit{Path: path, Reason: "add the left-pad dependency"})
	}
	return in
}

var verifyEntryPoints = []struct {
	name string
	run  func(context.Context, *sys.Session, Input) (Pass, error)
}{{"Verify", Verify}, {"Run", Run}}

func TestVerifyAllowedProtectedEditsIntegrity(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		writes   map[string]string
		allowed  []string
		problems []string
	}{
		{
			name:    "dependency addition with regenerated lockfile",
			writes:  map[string]string{"package.json": addedDependencyManifest, "package-lock.json": addedDependencyLock},
			allowed: []string{"package.json", "package-lock.json"},
		},
		{
			name:     "weakened package script",
			writes:   map[string]string{"package.json": `{"name":"fixture","version":"1.0.0","scripts":{"check":"true"}}`},
			allowed:  []string{"package.json"},
			problems: []string{"package.json: scripts.check must keep its value", `package.json: scripts.check: command "true" does nothing`},
		},
		{
			name: "weakened and dropped check commands",
			writes: map[string]string{project.ConfigPath: strings.Replace(
				strings.Replace(protectedStartConfig, "'sh scripts/check.sh'", "'sh scripts/check.sh || true'", 1),
				"    - name: lint\n      run: 'test -f package.json'\n", "", 1)},
			allowed: []string{project.ConfigPath},
			problems: []string{
				project.ConfigPath + ": check unit must keep its name and command",
				project.ConfigPath + ": check lint must keep its name and command",
				project.ConfigPath + `: check unit: command "sh scripts/check.sh || true" swallows errors`,
			},
		},
		{
			name: "invalid go.sum and unauthorized replace",
			writes: map[string]string{
				"go.mod": protectedStartGoMod + "\nreplace example.com/dep => ./dep\n",
				"go.sum": "example.com/dep v1.0.0 nothash\n",
			},
			allowed: []string{"go.mod", "go.sum"},
			problems: []string{
				"go.mod: replace directives must stay equal",
				"go.sum: line 1 is not `<module> <version> h1:<hash>`",
			},
		},
		{
			name:     "weakened executable check script",
			writes:   map[string]string{"scripts/check.sh": "#!/bin/sh\nexit 0\n"},
			allowed:  []string{"scripts/check.sh"},
			problems: []string{"scripts/check.sh: check script runs no command", "scripts/check.sh: check script gains exit 0", "scripts/check.sh: check script loses set -e"},
		},
	}
	for _, tc := range cases {
		for _, entry := range verifyEntryPoints {
			t.Run(tc.name+"/"+entry.name, func(t *testing.T) {
				t.Parallel()
				p := newProtectedProj(t)
				for path, text := range tc.writes {
					p.write(path, text)
				}
				s, _ := p.session()
				pass, err := entry.run(context.Background(), s, p.protectedInput(tc.allowed...))
				if err != nil {
					t.Fatal(err)
				}
				if tc.problems == nil {
					if !pass.Green || !slices.Equal(resultNames(pass.Checks), []string{"unit", "lint"}) {
						t.Fatalf("got green=%v checks=%v failing=%v, want green unit and lint", pass.Green, resultNames(pass.Checks), pass.Failing)
					}
					return
				}
				if pass.Green || !slices.Equal(pass.Failing, []string{"protected-edit-integrity"}) {
					t.Fatalf("got green=%v failing=%v, want red protected-edit-integrity", pass.Green, pass.Failing)
				}
				if len(pass.Checks) != 1 || pass.Checks[0].Status != 1 {
					t.Fatalf("got checks=%+v, want one result with status 1", pass.Checks)
				}
				if got := strings.Split(pass.Checks[0].Output, "\n"); !slices.Equal(got, tc.problems) {
					t.Fatalf("got problems=%q, want %q", got, tc.problems)
				}
				if want := []string{"acceptance", "unit", "lint"}; !slices.Equal(pass.NotRun, want) {
					t.Fatalf("got not_run=%v, want %v", pass.NotRun, want)
				}
			})
		}
	}
}

func resultNames(results []CommandResult) []string {
	var names []string
	for _, result := range results {
		names = append(names, result.Name)
	}
	return names
}

func TestVerifyAllowedConfigEditRunsCandidateCommands(t *testing.T) {
	t.Parallel()
	p := newProtectedProj(t)
	config := strings.Replace(protectedStartConfig, "  acceptance:\n", "    - name: added\n      run: 'test -f app.txt'\n  acceptance:\n", 1)
	p.write(project.ConfigPath, strings.Replace(config, "commands:\n", "commands:\n  setup:\n    - 'test -f accept.sh'\n", 1))
	s, _ := p.session()
	in := p.protectedInput(project.ConfigPath)
	in.AllowedProtected[0].Reason = "add the setup command and a check"
	in.Config.Models = map[string]project.Role{"build": {Model: "kept"}}
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Green || !slices.Equal(resultNames(pass.Setup), []string{"setup-1"}) || !slices.Equal(resultNames(pass.Checks), []string{"unit", "lint", "added"}) {
		t.Fatalf("got green=%v setup=%v checks=%v failing=%v, want green candidate commands", pass.Green, resultNames(pass.Setup), resultNames(pass.Checks), pass.Failing)
	}
	candidate, err := candidateConfig(p.Root, in.Config.Models)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidate.Models["build"].Model; got != "kept" {
		t.Fatalf("got build model=%q, want %q", got, "kept")
	}
}

func TestVerifyAllowedProtectedEditsRefusesOtherProtectedChangesWithoutIntact(t *testing.T) {
	t.Parallel()
	p := newProtectedProj(t)
	p.write("package.json", addedDependencyManifest)
	p.write("package-lock.json", addedDependencyLock)
	if err := os.Remove(filepath.Join(p.Root, "go.sum")); err != nil {
		t.Fatal(err)
	}
	p.write("scripts/added.sh", "#!/bin/sh\ntrue\n")
	p.write(project.ModelsPath, "")
	s, _ := p.session()
	in := p.protectedInput("package.json", "package-lock.json")
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		project.ModelsPath + ": protected path changed without an allowance",
		"go.sum: protected path changed without an allowance",
		"scripts/added.sh: protected path changed without an allowance",
	}
	if pass.Green || len(pass.Checks) != 1 {
		t.Fatalf("got green=%v checks=%+v, want one red protected result", pass.Green, pass.Checks)
	}
	if got := strings.Split(pass.Checks[0].Output, "\n"); !slices.Equal(got, want) {
		t.Fatalf("got problems=%q, want %q", got, want)
	}

	p.write(project.IntentDir(fixtureSlug)+"/notes.md", "own uncommitted file\n")
	before, err := p.Repo.Tree(in.Start, in.Excluded)
	if err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	if _, err := p.Repo.MaterializeOnBase(in.Start, before, scratch); err != nil {
		t.Fatal(err)
	}
	unallowed, err := unallowedProtectedChanges(p.Repo, in, before, scratch)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(unallowed, want) {
		t.Fatalf("got unallowed=%q, want %q", unallowed, want)
	}
	if err := os.Remove(filepath.Join(p.Root, project.IntentDir(fixtureSlug)+"/notes.md")); err != nil {
		t.Fatal(err)
	}

	in.Intact = func() error { return nil }
	pass, err = Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(resultNames(pass.Checks), "protected-edit-integrity") {
		t.Fatalf("got checks=%+v, want the caller's Intact to own unallowed changes", pass.Checks)
	}
}
