// Command driver runs verification passes of a fixture project with a stand-in Quint that
// records every start. It reads a plan on stdin and writes what each pass showed on stdout.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	alphaPath  = "specs/alpha.qnt"
	betaPath   = "specs/beta.qnt"
	intentPath = ".kogen/intents/fixture/model.qnt"
)

var modelNames = map[string]string{alphaPath: "alpha", betaPath: "beta", intentPath: "intent"}

type plan struct {
	IntentModel bool `json:"intent_model"`
	Passes      []struct {
		Build  string `json:"build"`
		Pass   int    `json:"pass"`
		Change string `json:"change"`
	} `json:"passes"`
}

type observed struct {
	Pass   int               `json:"pass"`
	Starts []string          `json:"starts"`
	Passed []string          `json:"passed"`
	Failed []string          `json:"failed"`
	Reuse  []json.RawMessage `json:"reuse"` // log events that say a result was reused
	Error  string            `json:"error"`
}

// passLog keeps the events of one pass and can interrupt it while beta is being checked.
type passLog struct {
	mu        sync.Mutex
	events    []map[string]any
	interrupt context.CancelFunc
	last      string
}

func (l *passLog) Log(event map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
	if command, ok := event["command"].(string); ok && event["event"] == "command" {
		l.last = command
	}
	if l.interrupt != nil && event["event"] == "command_result" && strings.HasSuffix(l.last, "typecheck "+betaPath) {
		l.interrupt()
	}
}

var reused = regexp.MustCompile(`(?i)reused`)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

type world struct {
	root, tools, aux string
	env              []string
	maintained       []project.ModelSpec
	intent           *project.Intent
}

func write(path, text string, mode os.FileMode) {
	check(os.MkdirAll(filepath.Dir(path), 0o755))
	check(os.WriteFile(path, []byte(text), mode))
}

func appendTo(path, text string) {
	b, err := os.ReadFile(path)
	check(err)
	check(os.WriteFile(path, append(b, text...), 0o755))
}

func (w *world) git(args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = w.root, w.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %v\n%s", args, err, out))
	}
	return strings.TrimSpace(string(out))
}

func (w *world) quint() string {
	return filepath.Join(w.tools, "lib/quint/node_modules/@informalsystems/quint/dist/src/cli.js")
}

func (w *world) node() string { return filepath.Join(w.tools, "node") }

func newWorld(tmp string, intentModel bool) *world {
	w := &world{root: filepath.Join(tmp, "project"), tools: filepath.Join(tmp, "tools"), aux: filepath.Join(tmp, "aux")}
	for _, dir := range []string{w.root, w.tools, w.aux} {
		check(os.MkdirAll(dir, 0o755))
	}
	git, err := exec.LookPath("git")
	check(err)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") && !strings.HasPrefix(kv, "PATH=") {
			w.env = append(w.env, kv)
		}
	}
	w.env = append(w.env, "PATH="+filepath.Dir(git)+":/usr/bin:/bin",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")

	// The stand-in Node runs the stand-in Quint as a shell script. The stand-in Quint loads
	// one file of its own package and one of a package it depends on, records its start and
	// fails a run while a flag file for the model exists.
	write(w.node(), "#!/bin/sh\nif [ \"$1\" = --version ]; then echo v24.0.0; exit 0; fi\nexec /bin/sh \"$@\"\n", 0o755)
	write(w.quint(), ". \"$(dirname \"$0\")/evaluator.js\"\n. \"$(dirname \"$0\")/../../../../dependency/index.js\"\n"+
		"echo \"$*\" >> '"+filepath.Join(w.aux, "starts")+"'\n"+
		"if [ \"$1\" = run ] && [ -e '"+w.aux+"'/fail-\"$(basename \"$2\")\" ]; then echo stand-in failure; exit 1; fi\nexit 0\n", 0o755)
	write(filepath.Join(filepath.Dir(w.quint()), "evaluator.js"), "# evaluator\n", 0o644)
	write(filepath.Join(filepath.Dir(w.quint()), "../../package.json"), "{\"name\":\"@informalsystems/quint\",\"version\":\"0.34.0\",\"dependencies\":{\"dependency\":\"1.0.0\"}}\n", 0o644)
	write(filepath.Join(w.tools, "lib/quint/node_modules/dependency/package.json"), "{\"name\":\"dependency\",\"version\":\"1.0.0\"}\n", 0o644)
	write(filepath.Join(w.tools, "lib/quint/node_modules/dependency/index.js"), "# dependency\n", 0o644)

	p := func(rel, text string) { write(filepath.Join(w.root, rel), text, 0o644) }
	p(".gitignore", ".kogen/local/\n")
	p("app.go", "package app\n")
	p(alphaPath, "module alpha {\n  import types.* from /* shared types */ \"./lib/types\"\n  var x: int\n  action init = x' = Low\n  action step = x' = x\n  val Safe = x >= 0\n  val Small = x < 10\n}\n")
	p("specs/lib/types.qnt", "// Types of alpha.\nmodule types {\n  import limits(Base = 1).* from \"../shared/limits\"\n  export limits.*\n}\n")
	p("specs/shared/limits.qnt", "module limits {\n  const Base: int\n  pure val Low = Base\n}\n")
	p(betaPath, "module beta {\n  var y: int\n  action init = y' = 0\n  action step = y' = y\n  val Safe = y >= 0\n}\n")
	p(".kogen/intents/fixture/acceptance.feature", "Feature: Fixture\n  Scenario: First\n    Then the candidate succeeds\n")
	w.intent = &project.Intent{Slug: "fixture", Model: &project.ModelSpec{None: true}}
	if intentModel {
		p(intentPath, "module model {\n  var z: int\n  action init = z' = 0\n  action step = z' = z\n  val Safe = z >= 0\n}\n")
		w.intent.Model = &project.ModelSpec{Path: intentPath, Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"}
	}
	for _, path := range []string{alphaPath, betaPath} {
		w.maintained = append(w.maintained, project.ModelSpec{Path: path, Invariants: []string{"Safe"}, Seed: "7", Samples: "5", Steps: "5"})
	}
	w.git("init", "-q")
	w.git("config", "user.name", "Test Author")
	w.git("config", "user.email", "fixture@example.invalid")
	w.git("config", "commit.gpgsign", "false")
	w.git("config", "core.hooksPath", w.aux)
	w.git("add", "-A")
	w.git("commit", "-qm", "fixture")
	return w
}

func (w *world) change(name string) {
	file := func(rel, text string) { appendTo(filepath.Join(w.root, rel), text) }
	alpha := &w.maintained[0]
	switch name {
	case "none":
	case "beta model file, interrupted during beta":
		file(betaPath, "// changed\n")
	case "program source":
		file("app.go", "// changed\n")
	case "alpha model file":
		file(alphaPath, "// changed\n")
	case "beta model file":
		file(betaPath, "// changed\n")
	case "intent model file":
		file(intentPath, "// changed\n")
	case "a file alpha imports":
		file("specs/lib/types.qnt", "// changed\n")
	case "a file alpha imports through another":
		file("specs/shared/limits.qnt", "// changed\n")
	case "alpha imports an absent file":
		file(alphaPath, "module other {\n  import gone.* from \"./gone\"\n}\n")
	case "alpha invariants":
		alpha.Invariants = []string{"Safe", "Small"}
	case "alpha seed":
		alpha.Seed = "8"
	case "alpha samples":
		alpha.Samples = "6"
	case "alpha steps":
		alpha.Steps = "6"
	case "the Quint entry script":
		appendTo(w.quint(), "# upgraded\n")
	case "another file of the Quint package":
		appendTo(filepath.Join(filepath.Dir(w.quint()), "evaluator.js"), "# upgraded\n")
	case "a package Quint depends on":
		appendTo(filepath.Join(w.tools, "lib/quint/node_modules/dependency/index.js"), "# upgraded\n")
	case "the Node program":
		write(w.node(), "#!/bin/sh\nif [ \"$1\" = --version ]; then echo v24.1.0; exit 0; fi\nexec /bin/sh \"$@\"\n", 0o755)
	case "beta fails":
		write(filepath.Join(w.aux, "fail-beta.qnt"), "", 0o644)
	case "beta stops failing":
		check(os.Remove(filepath.Join(w.aux, "fail-beta.qnt")))
	default:
		panic("unknown change " + name)
	}
}

func state(o *observed, name string, r verify.ModelResult) {
	switch {
	case r.State == "ok" && len(r.Problems) == 0:
		o.Passed = append(o.Passed, name)
	case r.State == "failed":
		o.Failed = append(o.Failed, name)
	}
}

func (w *world) pass(build string, n int, change string) observed {
	w.change(change)
	starts := filepath.Join(w.aux, "starts")
	check(os.RemoveAll(starts))
	runDir := filepath.Join(w.aux, "builds", build)
	check(os.MkdirAll(runDir, 0o755))
	s := sys.NewWith(w.env, w.root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &passLog{}
	if strings.HasSuffix(change, ", interrupted during beta") {
		log.interrupt = cancel
	}
	// The model checks are pulled ahead of acceptance, which then fails: every pass here is a
	// red pass of a Build, and a model that passed in it has still passed.
	pass, err := verify.Verify(ctx, s, verify.Input{
		Root:             w.root,
		Config:           &project.Config{Acceptance: &project.Acceptance{Run: "exit 1"}},
		Intent:           w.intent,
		MaintainedModels: slices.Clone(w.maintained),
		PreviousRed:      []string{"model", alphaPath, betaPath},
		Start:            w.git("rev-parse", "HEAD"),
		N:                n,
		RunDir:           runDir,
		Tools:            verify.Tools{Node: w.node(), Quint: w.quint()},
		Log:              log,
	})
	o := observed{Pass: n, Starts: []string{}, Passed: []string{}, Failed: []string{}, Reuse: []json.RawMessage{}}
	if err != nil {
		o.Error = err.Error()
	} else {
		if w.intent.Model != nil && !w.intent.Model.None {
			state(&o, "intent", pass.Model)
		}
		for _, m := range pass.MaintainedModels {
			state(&o, modelNames[m.Path], m.Result)
		}
	}
	b, err := os.ReadFile(starts)
	if err != nil && !os.IsNotExist(err) {
		check(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		name := "something else: " + line
		for _, word := range strings.Fields(line) {
			if model, ok := modelNames[word]; ok {
				name = model
			}
		}
		if !slices.Contains(o.Starts, name) {
			o.Starts = append(o.Starts, name)
		}
	}
	for _, event := range log.events {
		if event["event"] == "command" || event["event"] == "command_result" {
			continue
		}
		text, err := json.Marshal(event)
		check(err)
		if reused.Match(text) {
			o.Reuse = append(o.Reuse, text)
		}
	}
	return o
}

func main() {
	var p plan
	check(json.NewDecoder(os.Stdin).Decode(&p))
	tmp, err := os.MkdirTemp("", "model-reuse-")
	check(err)
	defer os.RemoveAll(tmp)
	tmp, err = filepath.EvalSymlinks(tmp)
	check(err)
	w := newWorld(tmp, p.IntentModel)
	out := []observed{}
	for _, step := range p.Passes {
		out = append(out, w.pass(step.Build, step.Pass, step.Change))
	}
	check(json.NewEncoder(os.Stdout).Encode(out))
}
