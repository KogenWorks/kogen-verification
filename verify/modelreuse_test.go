package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	home   string
	tools  Tools
	lib    string
	models []project.ModelSpec
}

const (
	reuseNode  = "#!/bin/sh\nif [ \"$1\" = --version ]; then echo v24.0.0; exit 0; fi\nexec /bin/sh \"$@\"\n"
	reuseQuint = "@informalsystems/quint"
)

func setEnv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	prefix := key + "="
	for _, kv := range env {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return append(out, prefix+value)
}

func newReuseFixture(t *testing.T) *reuseFixture {
	t.Helper()
	f := &reuseFixture{proj: newProj(t), home: t.TempDir()}
	f.Env = setEnv(f.Env, "HOME", f.home)
	dir := t.TempDir()
	f.lib = filepath.Join(dir, "node_modules")
	f.tools = Tools{Node: filepath.Join(dir, "node"), Quint: filepath.Join(f.lib, reuseQuint, "dist/src/cli.js")}
	f.tool("../node", reuseNode)
	f.tool(reuseQuint+"/package.json", `{"name":"@informalsystems/quint","dependencies":{"dependency":"1"},"optionalDependencies":{"absent":"1"}}`)
	f.tool(reuseQuint+"/dist/src/cli.js", fmt.Sprintf(
		"echo \"$2\" >> '%s'\nif [ \"$2\" = %s ]; then\n  [ -e '%s' ] && exit 1\n  [ -e '%s' ] && sleep 30\nfi\nexit 0\n",
		f.trace("starts"), reuseBeta, f.trace("fail-beta"), f.trace("hang-beta")))
	f.tool(reuseQuint+"/dist/src/alt.js", fmt.Sprintf("echo \"$2\" >> '%s'\nexit 0\n", f.trace("starts")))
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
		if from, ok := e["from_pass"].(int); ok {
			reused[e["model"].(string)] = from
		} else if scope, _ := e["scope"].(string); scope == "host" {
			reused[e["model"].(string)] = 0
		}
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
		{"Quint entry script path", func() { f.tools.Quint = filepath.Join(f.lib, reuseQuint, "dist/src/alt.js") }, both, map[string]int{}},
		{"other Quint file", toolFile(reuseQuint + "/dist/src/evaluator.js"), both, map[string]int{}},
		{"Quint dependency", toolFile("dependency/index.js"), both, map[string]int{}},
		{"dependency of a dependency", toolFile("dependency/node_modules/deeper/index.js"), both, map[string]int{}},
		{"Node program", func() { f.tool("../node", reuseNode+"# rebuilt\n") }, both, map[string]int{}},
		{"Node environment variable", func() { f.Env = setEnv(f.Env, "NODE_OPTIONS", "--no-warnings") }, both, map[string]int{}},
		{"color environment variable", func() { f.Env = setEnv(f.Env, "FORCE_COLOR", "1") }, both, map[string]int{}},
		{"loader environment variable", func() { f.Env = setEnv(f.Env, "LD_LIBRARY_PATH", "/tmp/kogen-test-lib") }, both, map[string]int{}},
		{"nothing", func() {}, nil, map[string]int{reuseAlpha: 19, reuseBeta: 19}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.change()
			f.t = t
			f.expect(run, i+2, tc.starts, tc.reused)
		})
	}
}

func TestModelCheckReusesHostCacheAcrossBuildsAndRunsWhenInDoubt(t *testing.T) {
	t.Parallel()
	both := []string{reuseAlpha, reuseBeta}
	for _, tc := range []struct {
		name          string
		change        func(f *reuseFixture)
		first, second []string
	}{
		{"another Build on same host", nil, nil, nil},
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
				f.expect(t.TempDir(), 2, nil, map[string]int{reuseAlpha: 0, reuseBeta: 0})
				f.expect("", 3, nil, map[string]int{reuseAlpha: 0, reuseBeta: 0})
				f.Env = setEnv(f.Env, "HOME", "")
				f.expect("", 4, both, map[string]int{})
				f.expect("", 5, both, map[string]int{})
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

func TestHostModelCacheSafeUnderConcurrentBuilds(t *testing.T) {
	t.Parallel()
	sharedHome := t.TempDir()
	const workers = 6
	fixtures := make([]*reuseFixture, workers)
	inputs := make([]Input, workers)
	envs := make([][]string, workers)
	roots := make([]string, workers)
	var sharedTools Tools
	for i := range workers {
		f := newReuseFixture(t)
		if i == 0 {
			sharedTools = f.tools
		} else {
			f.tools = sharedTools
		}
		f.home = sharedHome
		f.Env = setEnv(f.Env, "HOME", sharedHome)
		f.write("specs/unique.qnt", fmt.Sprintf("module unique_%d {}\n", i))
		f.commit("unique")
		f.models = append(f.models, project.ModelSpec{Path: "specs/unique.qnt", Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"})
		fixtures[i] = f
		in := f.input(1)
		in.RunDir = t.TempDir()
		in.Tools = sharedTools
		in.Log = &memLog{}
		in.MaintainedModels = slices.Clone(f.models)
		inputs[i] = in
		envs[i] = slices.Clone(f.Env)
		roots[i] = f.Root
	}
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, err := Verify(context.Background(), sys.NewWith(envs[i], roots[i]), inputs[i])
			if err != nil {
				errs[i] = err
				return
			}
			if !p.Green {
				errs[i] = fmt.Errorf("worker %d not green: %v", i, p.Failing)
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	cacheDir := filepath.Join(sharedHome, ".cache", "kogen", "model-cache")
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	jsonCount := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			jsonCount++
			raw, err := os.ReadFile(filepath.Join(cacheDir, e.Name()))
			if err != nil {
				t.Fatalf("read %s: %v", e.Name(), err)
			}
			var rec hostModelRecord
			if err := json.Unmarshal(raw, &rec); err != nil || rec.Version != 1 {
				t.Fatalf("corrupt cache file %s: %q (%v)", e.Name(), string(raw), err)
			}
		}
	}
	eq(t, "distinct host cache entries", jsonCount, 2+workers)
	for i, f := range fixtures {
		p, starts, reused, err := f.pass(context.Background(), t.TempDir(), 2, &memLog{})
		if err != nil {
			t.Fatalf("recheck %d: %v", i, err)
		}
		eq(t, "green", p.Green, true)
		eqSlice(t, "starts", starts, nil)
		eq(t, "reused count", len(reused), len(f.models))
	}
}

func TestHostModelCacheConcurrentWritesUnderCap(t *testing.T) {
	oldEntries, oldBytes, oldAge := hostModelCacheMaxEntries, hostModelCacheMaxBytes, hostModelTmpStaleAge
	t.Cleanup(func() {
		hostModelCacheMaxEntries, hostModelCacheMaxBytes, hostModelTmpStaleAge = oldEntries, oldBytes, oldAge
	})
	hostModelCacheMaxEntries = 4
	hostModelCacheMaxBytes = 1024 * 1024
	hostModelTmpStaleAge = time.Hour

	cacheDir := filepath.Join(t.TempDir(), ".cache", "kogen", "model-cache")
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := range 4 {
				hostModelStore(cacheDir, "shared-key", reuseAlpha)
				_ = hostModelHit(cacheDir, "shared-key", reuseAlpha)
				k := fmt.Sprintf("worker-%d-%d", i, j)
				hostModelStore(cacheDir, k, reuseBeta)
				_ = hostModelHit(cacheDir, k, reuseBeta)
			}
		}(i)
	}
	wg.Wait()
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	jsonCount := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			jsonCount++
			raw, err := os.ReadFile(filepath.Join(cacheDir, e.Name()))
			if err != nil {
				t.Fatalf("read %s: %v", e.Name(), err)
			}
			var rec hostModelRecord
			if err := json.Unmarshal(raw, &rec); err != nil || rec.Version != 1 {
				t.Fatalf("corrupt file %s: %q (%v)", e.Name(), string(raw), err)
			}
		}
	}
	if jsonCount == 0 || jsonCount > 4 {
		t.Fatalf("jsonCount = %d, want 1..4", jsonCount)
	}
}

func TestHostModelCacheCorruptFileIsIgnoredAndRepaired(t *testing.T) {
	t.Parallel()
	f := newReuseFixture(t)
	f.expect(t.TempDir(), 1, []string{reuseAlpha, reuseBeta}, map[string]int{})
	cacheDir := filepath.Join(f.home, ".cache", "kogen", "model-cache")
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("cache entries = %v (err %v), want 2", entries, err)
	}
	for _, entry := range entries {
		if err := os.WriteFile(filepath.Join(cacheDir, entry.Name()), []byte("{corrupt"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.expect(t.TempDir(), 2, []string{reuseAlpha, reuseBeta}, map[string]int{})
	f.expect(t.TempDir(), 3, nil, map[string]int{reuseAlpha: 0, reuseBeta: 0})
}

func TestHostModelCacheBoundsSizeAndCleansStaleTemps(t *testing.T) {
	oldEntries, oldBytes, oldAge := hostModelCacheMaxEntries, hostModelCacheMaxBytes, hostModelTmpStaleAge
	t.Cleanup(func() {
		hostModelCacheMaxEntries, hostModelCacheMaxBytes, hostModelTmpStaleAge = oldEntries, oldBytes, oldAge
	})
	hostModelCacheMaxEntries = 3
	hostModelCacheMaxBytes = 1024 * 1024
	hostModelTmpStaleAge = time.Second

	dir := t.TempDir()
	staleTmp := filepath.Join(dir, ".tmp-stale")
	if err := os.WriteFile(staleTmp, []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(staleTmp, old, old); err != nil {
		t.Fatal(err)
	}
	freshTmp := filepath.Join(dir, ".tmp-fresh")
	if err := os.WriteFile(freshTmp, []byte("active"), 0o600); err != nil {
		t.Fatal(err)
	}

	keys := []string{"k1", "k2", "k3", "k4", "k5"}
	for i, k := range keys {
		hostModelStore(dir, k, "specs/"+k+".qnt")
		ts := time.Now().Add(time.Duration(i-10) * time.Minute)
		_ = os.Chtimes(filepath.Join(dir, k+".json"), ts, ts)
	}
	if !hostModelHit(dir, "k5", "specs/k5.qnt") {
		t.Fatal("newest entry evicted")
	}
	if _, err := os.Stat(staleTmp); !os.IsNotExist(err) {
		t.Fatalf("stale temp remained: %v", err)
	}
	if _, err := os.Stat(freshTmp); err != nil {
		t.Fatalf("fresh temp removed: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	jsonCount := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			jsonCount++
		}
	}
	if jsonCount > hostModelCacheMaxEntries {
		t.Fatalf("jsonCount = %d, want <= %d", jsonCount, hostModelCacheMaxEntries)
	}

	hostModelCacheMaxEntries = 100
	hostModelCacheMaxBytes = 120
	hostModelStore(dir, "k6", "specs/k6.qnt")
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			info, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			total += info.Size()
		}
	}
	if total > hostModelCacheMaxBytes {
		t.Fatalf("total bytes = %d, want <= %d", total, hostModelCacheMaxBytes)
	}
	if !hostModelHit(dir, "k6", "specs/k6.qnt") {
		t.Fatal("just-written entry evicted under byte cap")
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
	p.Env = setEnv(p.Env, "HOME", t.TempDir())
	p.write("specs/types.qnt", "module types {\n  pure val Low = 0\n}\n")
	p.write(reuseAlpha, "module alpha {\n  import types.* from \"./types\"\n  var x: int\n  action init = x' = Low\n  action step = x' = x\n  val Safe = x >= 0\n}\n")
	p.commit("model")
	run1 := t.TempDir()
	for n := 1; n <= 2; n++ {
		log := &memLog{}
		in := p.input(n)
		in.RunDir, in.Tools, in.Log = run1, tools, log
		in.MaintainedModels = []project.ModelSpec{{Path: reuseAlpha, Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"}}
		pass, err := Verify(context.Background(), sys.NewWith(p.Env, p.Root), in)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, "model", pass.MaintainedModels[0].Result.State, "ok")
		eq(t, "reuse events", len(log.named("model_reused")), n-1)
	}
	log2 := &memLog{}
	in2 := p.input(1)
	in2.RunDir, in2.Tools, in2.Log = t.TempDir(), tools, log2
	in2.MaintainedModels = []project.ModelSpec{{Path: reuseAlpha, Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"}}
	pass2, err := Verify(context.Background(), sys.NewWith(p.Env, p.Root), in2)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "cross-build model", pass2.MaintainedModels[0].Result.State, "ok")
	eq(t, "cross-build reuse events", len(log2.named("model_reused")), 1)
	eq(t, "cross-build scope", log2.named("model_reused")[0]["scope"], "host")

	p.write("specs/types.qnt", "module types {\n  pure val Low = -1\n}\n")
	log3 := &memLog{}
	in3 := p.input(1)
	in3.RunDir, in3.Tools, in3.Log = t.TempDir(), tools, log3
	in3.MaintainedModels = []project.ModelSpec{{Path: reuseAlpha, Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"}}
	pass3, err := Verify(context.Background(), sys.NewWith(p.Env, p.Root), in3)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "faulty import model", pass3.MaintainedModels[0].Result.State, "failed")
	eq(t, "faulty reuse events", len(log3.named("model_reused")), 0)
}
