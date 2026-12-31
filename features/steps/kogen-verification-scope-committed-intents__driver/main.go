package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

type repository struct {
	root string
	env  []string
}

func (r repository) git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.root
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

func (r repository) write(rel string) error {
	path := filepath.Join(r.root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, append(old, "change\n"...), 0o644)
}

func (r repository) stage(rel string) error {
	if err := r.write(rel); err != nil {
		return err
	}
	_, err := r.git("add", rel)
	return err
}

func (r repository) commit(rel string) error {
	if err := r.stage(rel); err != nil {
		return err
	}
	_, err := r.git("commit", "-qm", "change "+rel)
	return err
}

func (r repository) prepare(checkout string, in *verify.Input) error {
	building := func() { in.Intent = &project.Intent{Slug: "own"} }
	const own = ".kogen/intents/own/intent.md"
	switch checkout {
	case "committed addition":
		return r.commit(".kogen/intents/new/intent.md")
	case "committed modification":
		return r.commit(".kogen/intents/old/intent.md")
	case "staged only addition":
		rel := ".kogen/intents/staged-only/intent.md"
		if err := r.stage(rel); err != nil {
			return err
		}
		return os.Remove(filepath.Join(r.root, rel))
	case "another intent while building":
		building()
		return r.stage(".kogen/intents/own-other/intent.md")
	case "clean change":
		return r.commit("app.txt")
	case "the built intent committed":
		building()
		return r.commit(own)
	case "the built intent staged":
		building()
		return r.stage(own)
	case "the built intent uncommitted":
		building()
		return r.write(own)
	case "an excluded intent staged by the caller":
		building()
		in.Excluded = []string{".kogen/intents/theirs"}
		return r.stage(".kogen/intents/theirs/draft.md")
	}
	return fmt.Errorf("unknown checkout %q", checkout)
}

func run(checkout string) error {
	root, err := os.MkdirTemp("", "kogen-scope-intents-repo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	env = append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid",
		"GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid")
	r := repository{root: root, env: env}
	if _, err := r.git("init", "-q"); err != nil {
		return err
	}
	if err := r.commit(".kogen/intents/old/history.md"); err != nil {
		return err
	}
	if err := r.commit(".kogen/intents/old/intent.md"); err != nil {
		return err
	}
	start, err := r.git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	in := verify.Input{
		Root:         root,
		Repo:         git.New(root, env),
		Config:       &project.Config{Checks: []project.Check{{Name: "ok", Run: "true"}}},
		Start:        start,
		N:            1,
		Scenarioless: true,
	}
	if err := r.prepare(checkout, &in); err != nil {
		return err
	}
	pass, err := verify.Verify(context.Background(), sys.NewWith(env, root), in)
	if err != nil {
		return err
	}
	var output []string
	for _, c := range pass.Checks {
		if c.Status != 0 {
			output = append(output, c.Output)
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"green":   pass.Green,
		"failing": pass.Failing,
		"output":  strings.Join(output, "\n"),
	})
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: driver <checkout>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
