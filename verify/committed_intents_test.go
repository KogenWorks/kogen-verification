package verify

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestVerifyRefusesCommittedAndStagedIntentPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		setup    func(t *testing.T, p *proj)
		building string
		excluded []string
		wantFail []string
		wantPass bool
	}{
		{
			name: "added intent path in candidate commit",
			setup: func(t *testing.T, p *proj) {
				p.write(".kogen/intents/new/intent.md", "# New\n")
				p.git("add", "-A")
				p.git("commit", "-qm", "add intent")
			},
			wantFail: []string{".kogen/intents/new/intent.md"},
		},
		{
			name: "modified historical intent path in candidate commit",
			setup: func(t *testing.T, p *proj) {
				p.write(".kogen/intents/old/intent.md", "# Old modified\n")
				p.git("add", "-A")
				p.git("commit", "-qm", "modify intent")
			},
			wantFail: []string{".kogen/intents/old/intent.md"},
		},
		{
			name: "staged-only intent path absent from working tree",
			setup: func(t *testing.T, p *proj) {
				p.write(".kogen/intents/staged/intent.md", "# Staged\n")
				p.git("add", ".kogen/intents/staged/intent.md")
				if err := os.Remove(filepath.Join(p.Root, ".kogen/intents/staged/intent.md")); err != nil {
					t.Fatal(err)
				}
			},
			wantFail: []string{".kogen/intents/staged/intent.md"},
		},
		{
			name: "multiple offending paths reported once per line",
			setup: func(t *testing.T, p *proj) {
				p.write(".kogen/intents/new/intent.md", "# New\n")
				p.git("add", "-A")
				p.git("commit", "-qm", "add intent")
				p.write(".kogen/intents/old/intent.md", "# Old modified\n")
				p.git("add", ".kogen/intents/old/intent.md")
				p.write(".kogen/intents/new/intent.md", "# New modified\n")
				p.git("add", ".kogen/intents/new/intent.md")
			},
			wantFail: []string{".kogen/intents/new/intent.md", ".kogen/intents/old/intent.md"},
		},
		{
			name:     "own intent folder committed, staged and uncommitted is allowed",
			building: "own",
			setup: func(t *testing.T, p *proj) {
				p.write(".kogen/intents/own/intent.md", "# Own\n")
				p.git("add", "-A")
				p.git("commit", "-qm", "add own intent")
				p.write(".kogen/intents/own/staged.md", "# Staged\n")
				p.git("add", ".kogen/intents/own/staged.md")
				p.write(".kogen/intents/own/notes.md", "# Uncommitted\n")
			},
			wantPass: true,
		},
		{
			name:     "another intent is refused while building",
			building: "own",
			setup: func(t *testing.T, p *proj) {
				p.write(".kogen/intents/own/intent.md", "# Own\n")
				p.write(".kogen/intents/own-other/intent.md", "# Other\n")
				p.git("add", "-A")
			},
			wantFail: []string{".kogen/intents/own-other/intent.md"},
		},
		{
			name:     "staged excluded intent folder is allowed",
			excluded: []string{".kogen/intents/theirs"},
			setup: func(t *testing.T, p *proj) {
				p.write(".kogen/intents/theirs/draft.md", "# Theirs\n")
				p.git("add", ".kogen/intents/theirs/draft.md")
			},
			wantPass: true,
		},
		{
			name: "clean commit alongside untouched historical intent path",
			setup: func(t *testing.T, p *proj) {
				p.write("app.txt", "green\nupdated\n")
				p.git("add", "-A")
				p.git("commit", "-qm", "update app")
			},
			wantPass: true,
		},
		{
			name: "deleted historical intent path is allowed",
			setup: func(t *testing.T, p *proj) {
				if err := os.Remove(filepath.Join(p.Root, ".kogen/intents/old/intent.md")); err != nil {
					t.Fatal(err)
				}
				p.git("add", "-A")
				p.git("commit", "-qm", "remove old intent")
			},
			wantPass: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProj(t)
			p.write(".kogen/intents/old/intent.md", "# Old historical\n")
			p.commit("historical intent")
			start := p.head()
			p.Config.Checks = []project.Check{{Name: "ok", Run: "true"}}
			tc.setup(t, p)

			s, _ := p.session()
			in := Input{
				Root:         p.Root,
				Repo:         p.Repo,
				Config:       p.Config,
				Start:        start,
				Excluded:     tc.excluded,
				N:            1,
				Scenarioless: true,
			}
			if tc.building != "" {
				in.Intent = &project.Intent{Slug: tc.building}
			}
			pass, err := Verify(context.Background(), s, in)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantPass {
				if !pass.Green {
					t.Fatalf("got green=false failing=%v checks=%+v, want green=true", pass.Failing, pass.Checks)
				}
				if slices.Contains(resultNames(pass.Checks), "committed-intents") {
					t.Fatalf("got checks=%v, want no committed-intents check", resultNames(pass.Checks))
				}
				return
			}
			if pass.Green {
				t.Fatalf("got green=true, want green=false failing=committed-intents")
			}
			if !slices.Equal(pass.Failing, []string{"committed-intents"}) {
				t.Fatalf("got failing=%v, want [committed-intents]", pass.Failing)
			}
			if len(pass.Checks) != 1 || pass.Checks[0].Name != "committed-intents" || pass.Checks[0].Status != 1 {
				t.Fatalf("got checks=%+v, want one committed-intents result with status 1", pass.Checks)
			}
			lines := strings.Split(pass.Checks[0].Output, "\n")
			if len(lines) != len(tc.wantFail) {
				t.Fatalf("got %d output lines (%q), want %d for %v", len(lines), pass.Checks[0].Output, len(tc.wantFail), tc.wantFail)
			}
			for i, wantPath := range tc.wantFail {
				if !strings.Contains(lines[i], wantPath) {
					t.Fatalf("got line %d = %q, want it to contain %q", i, lines[i], wantPath)
				}
			}
			if !slices.Equal(pass.NotRun, []string{"ok"}) {
				t.Fatalf("got not_run=%v, want [ok]", pass.NotRun)
			}
		})
	}
}
