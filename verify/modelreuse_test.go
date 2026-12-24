package verify

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

const (
	reuseAlpha = "specs/alpha.qnt"
	reuseBeta  = "specs/beta.qnt"
)

// reuseFixture is a project with two maintained models and a stand-in Node and Quint. The
// stand-in Quint records the model of every start, fails beta while the file fail-beta exists
// and hangs on beta while the file hang-beta exists.
type reuseFixture struct {
	*proj
	tools  Tools
	lib    string // the node_modules folder holding the stand-in Quint
	models []project.ModelSpec
}

const (
	reuseNode  = "#!/bin/sh\nif [ \"$1\" = --version ]; then echo v24.0.0; exit 0; fi\nexec /bin/sh \"$@\"\n"
	reuseQuint = "@informalsystems/quint"
)

func newReuseFixture(t *testing.T) *reuseFixture {
	t.Helper()
	f := &reuseFixture{proj: newProj(t)}
	dir := t.TempDir()
	f.lib = filepath.Join(dir, "node_modules")
	f.tools = Tools{Node: filepath.Join(dir, "node"), Quint: filepath.Join(f.lib, reuseQuint, "dist/src/cli.js")}
	f.tool("../node", reuseNode)
	f.tool(reuseQuint+"/package.json", `{"name":"@informalsystems/quint","dependencies":{"dependency":"1"},"optionalDependencies":{"absent":"1"}}`)
	f.tool(reuseQuint+"/dist/src/cli.js", fmt.Sprintf(
		"echo \"$2\" >> '%s'\nif [ \"$2\" = %s ]; then\n  [ -e '%s' ] && exit 1\n  [ -e '%s' ] && sleep 30\nfi\nexit 0\n",
		f.trace("starts"), reuseBeta, f.trace("fail-beta"), f.trace("hang-beta")))
	f.tool(reuseQuint+"/dist/src/evaluator.js", "# evaluator\n")
	f.tool("dependency/package.json", `{"name":"dependency","dependencies":{"deeper":"1"}}`)
	f.tool("dependency/index.js", "# dependency\n")
	f.tool("dependency/node_modules/deeper/package.json", `{"name":"deeper"}`)
	f.tool("dependency/node_modules/deeper/index.js", "# deeper\n")

	f.write(reuseAlpha, "module alpha {\n  // import old.* from \"./removed\"\n  import types.* from /* shared */ \"./lib/types\"\n}\n")
	// Quint reads an imported file's lone carriage return as the end of a line comment.
	f.write("specs/lib/types.qnt", "module types {\n  // limits\r  import limits.* from \"../shared/limits\"\n}\n")
	f.write("specs/shared/limits.qnt", "module limits {}\n")
	f.write(reuseBeta, "module beta {}\n")
	f.commit("models")
	for _, path := range []string{reuseAlpha, reuseBeta} {
		f.models = append(f.models, project.ModelSpec{Path: path, Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"})
	}
	return f
}

// tool writes a file of the stand-in tools, named relative to their node_modules folder.
func (f *reuseFixture) tool(name, content string) {
	f.t.Helper()
	path := filepath.Join(f.lib, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f *reuseFixture) edit(path string) {
	f.t.Helper()
	content, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, append(content, "// changed\n"...), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

// pass runs pass n of the Build whose run folder is runDir and returns, besides the pass, the
// models Quint was started for and the pass each reused model's result came from.
func (f *reuseFixture) pass(ctx context.Context, runDir string, n int, log *memLog) (Pass, []string, map[string]int, error) {
	f.t.Helper()
	if err := os.RemoveAll(f.trace("starts")); err != nil {
		f.t.Fatal(err)
	}
	in := f.input(n)
	in.RunDir, in.Tools, in.Log, in.MaintainedModels = runDir, f.tools, log, slices.Clone(f.models)
	p, err := Verify(ctx, sys.NewWith(f.Env, f.Root), in)
	starts := []string{}
	if _, statErr := os.Stat(f.trace("starts")); statErr == nil {
		starts = slices.Compact(f.ran("starts"))
	}
	reused := map[string]int{}
	for _, e := range log.named("model_reused") {
		reused[e["model"].(string)] = e["from_pass"].(int)
	}
	return p, starts, reused, err
}

// expect runs a pass that must end with both models passed.
func (f *reuseFixture) expect(runDir string, n int, wantStarts []string, wantReused map[string]int) {
	f.t.Helper()
	p, starts, reused, err := f.pass(context.Background(), runDir, n, &memLog{})
	if err != nil {
		f.t.Fatal(err)
	}
	eqSlice(f.t, "Quint starts", starts, wantStarts)
	if !maps.Equal(reused, wantReused) {
		f.t.Errorf("reused: got %v, want %v", reused, wantReused)
	}
	for _, m := range p.MaintainedModels {
		eq(f.t, m.Path, m.Result.State, "ok")
	}
	eq(f.t, "green", p.Green, true)
}

func TestPassedModelCheckIsReusedWhileWhatDecidesItIsUnchanged(t *testing.T) {
	t.Parallel()
	f := newReuseFixture(t)
	run := t.TempDir()
	both := []string{reuseAlpha, reuseBeta}
	alpha, beta := []string{reuseAlpha}, []string{reuseBeta}
	file := func(rel string) func() { return func() { f.edit(filepath.Join(f.Root, rel)) } }
	toolFile := func(rel string) func() { return func() { f.edit(filepath.Join(f.lib, rel)) } }
	f.expect(run, 1, both, map[string]int{})
	for i, tc := range []struct {
		name   string
		change func()
		starts []string
		reused map[string]int
	}{
		{"program source", file("app.go"), nil, map[string]int{reuseAlpha: 1, reuseBeta: 1}},
		{"model file", file(reuseAlpha), alpha, map[string]int{reuseBeta: 1}},
		{"imported file", file("specs/lib/types.qnt"), alpha, map[string]int{reuseBeta: 1}},
		{"file imported through another", file("specs/shared/limits.qnt"), alpha, map[string]int{reuseBeta: 1}},
		{"invariants", func() { f.models[0].Invariants = []string{"Safe", "Small"} }, alpha, map[string]int{reuseBeta: 1}},
		{"seed", func() { f.models[0].Seed = "8" }, alpha, map[string]int{reuseBeta: 1}},
		{"sample count", func() { f.models[0].Samples = "6" }, alpha, map[string]int{reuseBeta: 1}},
		{"step count", func() { f.models[0].Steps = "6" }, alpha, map[string]int{reuseBeta: 1}},
		{"other model file", file(reuseBeta), beta, map[string]int{reuseAlpha: 9}},
		{"Quint entry script", toolFile(reuseQuint + "/dist/src/cli.js"), both, map[string]int{}},
		{"other Quint file", toolFile(reuseQuint + "/dist/src/evaluator.js"), both, map[string]int{}},
		{"Quint dependency", toolFile("dependency/index.js"), both, map[string]int{}},
		{"dependency of a dependency", toolFile("dependency/node_modules/deeper/index.js"), both, map[string]int{}},
		{"Node program", func() { f.tool("../node", reuseNode+"# rebuilt\n") }, both, map[string]int{}},
		{"nothing", func() {}, nil, map[string]int{reuseAlpha: 15, reuseBeta: 15}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.change()
			f.t = t
			f.expect(run, i+2, tc.starts, tc.reused)
		})
	}
}

func TestModelCheckRunsWhenInDoubtAndInAnotherBuild(t *testing.T) {
	t.Parallel()
	both := []string{reuseAlpha, reuseBeta}
	for _, tc := range []struct {
		name          string
		change        func(f *reuseFixture)
		first, second []string // Quint starts of two passes after a passed one in the same folder
	}{
		{"another Build", nil, nil, nil},
		{"import that cannot be read", func(f *reuseFixture) {
			f.write("specs/shared/limits.qnt", "module limits {\n  import gone.* from \"./gone\"\n}\n")
		}, []string{reuseAlpha}, []string{reuseAlpha}},
		{"Quint dependency that is not found", func(f *reuseFixture) {
			f.tool("dependency/package.json", `{"name":"dependency","dependencies":{"lost":"1"}}`)
		}, both, both},
		{"Quint script outside the Quint package", func(f *reuseFixture) {
			f.tool(reuseQuint+"/package.json", `{"name":"wrapper"}`)
		}, both, both},
		{"Node that tells no version", func(f *reuseFixture) {
			f.tool("../node", "#!/bin/sh\n[ \"$1\" = --version ] && exit 1\nexec /bin/sh \"$@\"\n")
		}, both, both},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newReuseFixture(t)
			run := t.TempDir()
			f.expect(run, 1, both, map[string]int{})
			if tc.change == nil {
				f.expect(t.TempDir(), 2, both, map[string]int{})
				f.expect("", 3, both, map[string]int{})
				f.expect("", 4, both, map[string]int{})
				return
			}
			tc.change(f)
			for i, want := range [][]string{tc.first, tc.second} {
				_, starts, _, err := f.pass(context.Background(), run, i+2, &memLog{})
				if err != nil {
					t.Fatal(err)
				}
				eqSlice(t, "Quint starts", starts, want)
			}
		})
	}
}

// cancelAtBeta cancels a pass as soon as beta's typecheck has ended.
type cancelAtBeta struct {
	*memLog
	cancel context.CancelFunc
}

func (l *cancelAtBeta) Log(event map[string]any) {
	l.memLog.Log(event)
	if command, _ := event["command"].(string); strings.HasSuffix(command, "typecheck "+reuseBeta) {
		l.cancel()
	}
}

func TestFailedTimedOutOrInterruptedModelCheckIsNotReused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// spoil runs pass 1, in which beta's check does not pass.
		spoil func(t *testing.T, f *reuseFixture, run string)
	}{
		{"failed", func(t *testing.T, f *reuseFixture, run string) {
			f.edit(f.trace("fail-beta"))
			p, _, _, err := f.pass(context.Background(), run, 1, &memLog{})
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "beta", p.MaintainedModels[1].Result.State, "failed")
			if err := os.Remove(f.trace("fail-beta")); err != nil {
				t.Fatal(err)
			}
		}},
		{"timed out", func(t *testing.T, f *reuseFixture, run string) {
			f.edit(f.trace("hang-beta"))
			attempt := NewAttempt(f.Root, fixtureSlug, nil)
			attempt.timeout = 5 * time.Second
			_, _, _, err := f.pass(attempt.Into(context.Background()), run, 1, &memLog{})
			if err == nil {
				t.Fatal("got no error, want the step timeout")
			}
			contains(t, "error", err.Error(), "timed out")
			if err := os.Remove(f.trace("hang-beta")); err != nil {
				t.Fatal(err)
			}
		}},
		{"interrupted", func(t *testing.T, f *reuseFixture, run string) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			in := f.input(1)
			in.RunDir, in.Tools, in.MaintainedModels = run, f.tools, f.models
			in.Log = &cancelAtBeta{&memLog{}, cancel}
			if _, err := Verify(ctx, sys.NewWith(f.Env, f.Root), in); err == nil {
				t.Fatal("got no error, want the interrupt")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newReuseFixture(t)
			run := t.TempDir()
			tc.spoil(t, f, run)
			f.expect(run, 2, []string{reuseBeta}, map[string]int{reuseAlpha: 1})
		})
	}
}

func TestRealQuintModelCheckIsReused(t *testing.T) {
	t.Parallel()
	tools := realTools(t)
	p := newProj(t)
	p.write("specs/types.qnt", "module types {\n  pure val Low = 0\n}\n")
	p.write(reuseAlpha, "module alpha {\n  import types.* from \"./types\"\n  var x: int\n  action init = x' = Low\n  action step = x' = x\n  val Safe = x >= 0\n}\n")
	p.commit("model")
	run := t.TempDir()
	for n := 1; n <= 2; n++ {
		log := &memLog{}
		in := p.input(n)
		in.RunDir, in.Tools, in.Log = run, tools, log
		in.MaintainedModels = []project.ModelSpec{{Path: reuseAlpha, Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"}}
		pass, err := Verify(context.Background(), sys.NewWith(p.Env, p.Root), in)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, "model", pass.MaintainedModels[0].Result.State, "ok")
		eq(t, "reuse events", len(log.named("model_reused")), n-1)
	}
}
