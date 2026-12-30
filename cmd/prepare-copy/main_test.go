package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func cliGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestPrepareCopyCLILineAndFlags(t *testing.T) {
	cacheDir := t.TempDir()
	bin := t.TempDir()
	for name, out := range map[string]string{"node": "v22.0.0", "npm": "10.0.0"} {
		script := filepath.Join(bin, name)
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho "+out+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repo := t.TempDir()
	cliGit(t, repo, "init", "-q", "-b", "main")
	files := map[string]string{
		".gitignore":        "node_modules/\n",
		"package-lock.json": `{"lockfileVersion":3}` + "\n",
		"package.json":      `{"name":"cli-app"}` + "\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cliGit(t, repo, "add", ".")
	cliGit(t, repo, "commit", "-q", "-m", "initial")
	commit := cliGit(t, repo, "rev-parse", "HEAD")

	env := []string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"KOGEN_PREPARED_BUILDS_DIR=" + cacheDir,
	}

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{
		"--repo", repo,
		"--commit", commit,
		"--into", filepath.Join(t.TempDir(), "copy1"),
		"--setup", "mkdir -p node_modules/pkg",
		"--setup", "echo ok > node_modules/pkg/index.js",
	}, env, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("first run exit %d: %s", code, stderr.String())
	}
	lines1 := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines1) != 1 || !strings.HasPrefix(lines1[0], "prepared ") || !strings.HasSuffix(lines1[0], "s") {
		t.Fatalf("first run stdout = %q, want single line 'prepared <sec>s'", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	dst2 := filepath.Join(t.TempDir(), "copy2")
	code = run(context.Background(), []string{
		"--repo", repo,
		"--commit", commit,
		"--into", dst2,
		"--setup", "mkdir -p node_modules/pkg",
		"--setup", "echo ok > node_modules/pkg/index.js",
	}, env, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("second run exit %d: %s", code, stderr.String())
	}
	lines2 := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines2) != 1 || !strings.HasPrefix(lines2[0], "reused ") || !strings.HasSuffix(lines2[0], "s") {
		t.Fatalf("second run stdout = %q, want single line 'reused <sec>s'", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(dst2, "node_modules/pkg/index.js")); err != nil {
		t.Errorf("second copy missing prepared dependency: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run(context.Background(), nil, env, &stdout, &stderr); code != 2 {
		t.Errorf("missing flags exit = %d, want 2", code)
	}
}
