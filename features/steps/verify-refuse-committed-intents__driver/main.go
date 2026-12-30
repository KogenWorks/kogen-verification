package main

import (
	"context"
	"encoding/json"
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

type result struct {
	Green   bool     `json:"green"`
	Failing []string `json:"failing"`
	Output  string   `json:"output"`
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

func runGit(dir string, env []string, args ...string) string {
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

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: driver <mode>")
		os.Exit(2)
	}
	mode := os.Args[1]
	root, err := os.MkdirTemp("", "kogen-vri-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(root)
	hooks, err := os.MkdirTemp("", "kogen-vri-hooks-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(hooks)

	env := testEnv()
	runGit(root, env, "init", "-q")
	runGit(root, env, "config", "user.name", "Test Author")
	runGit(root, env, "config", "user.email", "fixture@example.invalid")
	runGit(root, env, "config", "core.hooksPath", hooks)
	runGit(root, env, "config", "commit.gpgsign", "false")
	writeFile(root, ".gitignore", ".kogen/local/\n")
	writeFile(root, "README.md", "baseline\n")
	writeFile(root, ".kogen/intents/old/intent.md", "# Old historical intent\n")
	runGit(root, env, "add", "-A")
	runGit(root, env, "commit", "-qm", "baseline")
	start := strings.TrimSpace(runGit(root, env, "rev-parse", "HEAD"))

	switch mode {
	case "add-intent":
		writeFile(root, ".kogen/intents/new/intent.md", "# New intent\n")
		runGit(root, env, "add", "-A")
		runGit(root, env, "commit", "-qm", "add intent")
	case "modify-intent":
		writeFile(root, ".kogen/intents/old/intent.md", "# Old historical intent\nmodified\n")
		runGit(root, env, "add", "-A")
		runGit(root, env, "commit", "-qm", "modify intent")
	case "staged-only-intent":
		writeFile(root, ".kogen/intents/staged-only/intent.md", "# Staged only\n")
		runGit(root, env, "add", ".kogen/intents/staged-only/intent.md")
		if err := os.Remove(filepath.Join(root, ".kogen/intents/staged-only/intent.md")); err != nil {
			panic(err)
		}
	case "clean-with-historical":
		writeFile(root, "README.md", "updated\n")
		runGit(root, env, "add", "-A")
		runGit(root, env, "commit", "-qm", "update readme")
	default:
		fmt.Fprintf(os.Stderr, "unknown mode: %s\n", mode)
		os.Exit(2)
	}

	s := sys.NewWith(env, root)
	in := verify.Input{
		Root:         root,
		Repo:         git.New(root, env),
		Config:       &project.Config{Checks: []project.Check{{Name: "ok", Run: "true"}}},
		Start:        start,
		N:            1,
		Scenarioless: true,
	}
	pass, err := verify.Verify(context.Background(), s, in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var out strings.Builder
	for _, c := range pass.Checks {
		if c.Status != 0 && c.Output != "" {
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			out.WriteString(c.Output)
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(result{
		Green:   pass.Green,
		Failing: pass.Failing,
		Output:  out.String(),
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
