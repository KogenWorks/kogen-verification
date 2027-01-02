package verify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func prepareGit(t *testing.T, dir string, args ...string) string {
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

func newPrepareRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	prepareGit(t, dir, "init", "-q", "-b", "main")
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prepareGit(t, dir, "add", ".")
	prepareGit(t, dir, "commit", "-q", "-m", "initial")
	head := prepareGit(t, dir, "rev-parse", "HEAD")
	return dir, head
}

func commitFile(t *testing.T, repo, rel, content string) string {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	prepareGit(t, repo, "add", rel)
	prepareGit(t, repo, "commit", "-q", "-m", "update "+rel)
	return prepareGit(t, repo, "rev-parse", "HEAD")
}

func stubToolVersion(version string) func(ctx context.Context, dir, cmd string) (string, error) {
	return func(ctx context.Context, dir, cmd string) (string, error) {
		return cmd + "=" + version, nil
	}
}

func TestPrepareCopyElixirAndJSReuse(t *testing.T) {
	t.Parallel()
	t.Run("elixir", func(t *testing.T) {
		cacheDir := t.TempDir()
		trace := filepath.Join(t.TempDir(), "runs.log")
		repo, commit := newPrepareRepo(t, map[string]string{
			".gitignore":        "deps/\n_build/\n",
			"mix.lock":          "%{dep: {:hex, :my_dep, \"1.0.0\"}}\n",
			"mix.exs":           "defmodule MyApp.MixProject do\nend\n",
			"config/config.exs": "import Config\n",
			"lib/my_app.ex":     "defmodule MyApp do\nend\n",
		})
		setup := []string{
			"echo run >> " + shellQuote(trace),
			"mkdir -p deps/my_dep _build/test/lib/my_dep/ebin _build/test/lib/my_app/ebin _build/test/consolidated",
			"echo dep-src > deps/my_dep/mix.exs",
			"echo dep-beam > _build/test/lib/my_dep/ebin/Elixir.MyDep.beam",
			"echo app-beam > _build/test/lib/my_app/ebin/Elixir.MyApp.beam",
			"echo proto > _build/test/consolidated/Elixir.String.Chars.beam",
		}

		dst1 := filepath.Join(t.TempDir(), "copy1")
		res1, err := PrepareCopy(context.Background(), PrepareOptions{
			Repo:        repo,
			Commit:      commit,
			Into:        dst1,
			Setup:       setup,
			CacheDir:    cacheDir,
			ToolVersion: stubToolVersion("1.17.0"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if res1.Reused || res1.Status() != "prepared" {
			t.Fatalf("first run status = %q, want %q", res1.Status(), "prepared")
		}

		dst2 := filepath.Join(t.TempDir(), "copy2")
		res2, err := PrepareCopy(context.Background(), PrepareOptions{
			Repo:        repo,
			Commit:      commit,
			Into:        dst2,
			Setup:       setup,
			CacheDir:    cacheDir,
			ToolVersion: stubToolVersion("1.17.0"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res2.Reused || res2.Status() != "reused" {
			t.Fatalf("second run status = %q, want %q", res2.Status(), "reused")
		}
		runs, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(runs)); got != "run" {
			t.Fatalf("setup trace = %q, want %q", got, "run")
		}
		if !fileExists(filepath.Join(dst2, "deps/my_dep/mix.exs")) {
			t.Errorf("second copy missing deps/my_dep/mix.exs")
		}
		if !fileExists(filepath.Join(dst2, "_build/test/lib/my_dep/ebin/Elixir.MyDep.beam")) {
			t.Errorf("second copy missing compiled dependency beam")
		}
		if fileExists(filepath.Join(dst2, "_build/test/lib/my_app/ebin/Elixir.MyApp.beam")) {
			t.Errorf("second copy must not reuse project's own compiled app")
		}
		if fileExists(filepath.Join(dst2, "_build/test/consolidated/Elixir.String.Chars.beam")) {
			t.Errorf("second copy must not reuse consolidated protocols")
		}
	})

	t.Run("javascript", func(t *testing.T) {
		cacheDir := t.TempDir()
		trace := filepath.Join(t.TempDir(), "runs.log")
		repo, commit := newPrepareRepo(t, map[string]string{
			".gitignore":        "node_modules/\n",
			"package-lock.json": `{"name":"app","lockfileVersion":3}` + "\n",
			"package.json":      `{"name":"app","version":"1.0.0"}` + "\n",
			"index.js":          "module.exports = 1;\n",
		})
		setup := []string{
			"echo run >> " + shellQuote(trace),
			"mkdir -p node_modules/left-pad",
			"echo ok > node_modules/left-pad/index.js",
		}

		dst1 := filepath.Join(t.TempDir(), "copy1")
		res1, err := PrepareCopy(context.Background(), PrepareOptions{
			Repo:        repo,
			Commit:      commit,
			Into:        dst1,
			Setup:       setup,
			CacheDir:    cacheDir,
			ToolVersion: stubToolVersion("22.0.0"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if res1.Reused || res1.Status() != "prepared" {
			t.Fatalf("first run status = %q, want %q", res1.Status(), "prepared")
		}

		dst2 := filepath.Join(t.TempDir(), "copy2")
		res2, err := PrepareCopy(context.Background(), PrepareOptions{
			Repo:        repo,
			Commit:      commit,
			Into:        dst2,
			Setup:       setup,
			CacheDir:    cacheDir,
			ToolVersion: stubToolVersion("22.0.0"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res2.Reused || res2.Status() != "reused" {
			t.Fatalf("second run status = %q, want %q", res2.Status(), "reused")
		}
		runs, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(runs)); got != "run" {
			t.Fatalf("setup trace = %q, want %q", got, "run")
		}
		if !fileExists(filepath.Join(dst2, "node_modules/left-pad/index.js")) {
			t.Errorf("second copy missing node_modules/left-pad/index.js")
		}
	})
}

func TestPrepareCopyInvalidatesOnInputChanges(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	repo, commit := newPrepareRepo(t, map[string]string{
		".gitignore":        "deps/\n_build/\n",
		"mix.lock":          "%{dep: \"1.0.0\"}\n",
		"mix.exs":           "defmodule App.MixProject do\nend\n",
		"config/config.exs": "import Config\n",
	})
	setup := []string{"mkdir -p deps/dep && echo v1 > deps/dep/version"}

	run := func(c string, s []string, tv string) PrepareResult {
		t.Helper()
		dst := filepath.Join(t.TempDir(), "copy")
		res, err := PrepareCopy(context.Background(), PrepareOptions{
			Repo:        repo,
			Commit:      c,
			Into:        dst,
			Setup:       s,
			CacheDir:    cacheDir,
			ToolVersion: stubToolVersion(tv),
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	if r := run(commit, setup, "1.17.0"); r.Status() != "prepared" {
		t.Fatalf("initial run = %q, want prepared", r.Status())
	}
	if r := run(commit, setup, "1.17.0"); r.Status() != "reused" {
		t.Fatalf("unchanged run = %q, want reused", r.Status())
	}

	lockCommit := commitFile(t, repo, "mix.lock", "%{dep: \"2.0.0\"}\n")
	if r := run(lockCommit, setup, "1.17.0"); r.Status() != "prepared" {
		t.Errorf("after lock file change = %q, want prepared", r.Status())
	}

	configCommit := commitFile(t, repo, "config/config.exs", "import Config\nconfig :app, k: 1\n")
	if r := run(configCommit, setup, "1.17.0"); r.Status() != "prepared" {
		t.Errorf("after config change = %q, want prepared", r.Status())
	}

	setup2 := []string{"mkdir -p deps/dep && echo v2 > deps/dep/version"}
	if r := run(configCommit, setup2, "1.17.0"); r.Status() != "prepared" {
		t.Errorf("after setup command change = %q, want prepared", r.Status())
	}

	if r := run(configCommit, setup2, "1.18.0"); r.Status() != "prepared" {
		t.Errorf("after tool version change = %q, want prepared", r.Status())
	}
}

func TestPrepareCopyMissingSourceFileNotMaskedByCache(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	repo, commit1 := newPrepareRepo(t, map[string]string{
		".gitignore":    "deps/\n_build/\n",
		"mix.lock":      "%{dep: \"1.0.0\"}\n",
		"mix.exs":       "defmodule App.MixProject do\nend\n",
		"lib/needed.ex": "defmodule Needed do\nend\n",
	})
	setup := []string{
		"mkdir -p deps/dep _build/test/lib/dep/ebin _build/test/lib/app/ebin",
		"echo dep > _build/test/lib/dep/ebin/Elixir.Dep.beam",
		"if [ -f lib/needed.ex ]; then echo needed > _build/test/lib/app/ebin/Elixir.Needed.beam; fi",
	}

	dst1 := filepath.Join(t.TempDir(), "copy1")
	if _, err := PrepareCopy(context.Background(), PrepareOptions{
		Repo:        repo,
		Commit:      commit1,
		Into:        dst1,
		Setup:       setup,
		CacheDir:    cacheDir,
		ToolVersion: stubToolVersion("1.17.0"),
	}); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(repo, "lib/needed.ex")); err != nil {
		t.Fatal(err)
	}
	prepareGit(t, repo, "add", "-A")
	prepareGit(t, repo, "commit", "-q", "-m", "remove needed source")
	commit2 := prepareGit(t, repo, "rev-parse", "HEAD")

	dst2 := filepath.Join(t.TempDir(), "copy2")
	res2, err := PrepareCopy(context.Background(), PrepareOptions{
		Repo:        repo,
		Commit:      commit2,
		Into:        dst2,
		Setup:       setup,
		CacheDir:    cacheDir,
		ToolVersion: stubToolVersion("1.17.0"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res2.Reused {
		t.Fatalf("second run status = %q, want reused", res2.Status())
	}
	if fileExists(filepath.Join(dst2, "lib/needed.ex")) {
		t.Errorf("removed source file unexpectedly present in copy2")
	}
	if fileExists(filepath.Join(dst2, "_build/test/lib/app/ebin/Elixir.Needed.beam")) {
		t.Errorf("stale compiled project beam leaked into copy2")
	}
	if !fileExists(filepath.Join(dst2, "_build/test/lib/dep/ebin/Elixir.Dep.beam")) {
		t.Errorf("compiled dependency beam missing from copy2")
	}
}

func TestPrepareCopyIsolatesDependencyEdits(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	repo, commit := newPrepareRepo(t, map[string]string{
		".gitignore":        "node_modules/\n",
		"package-lock.json": `{"lockfileVersion":3}` + "\n",
		"package.json":      `{"name":"app"}` + "\n",
	})
	setup := []string{"mkdir -p node_modules/pkg && echo clean > node_modules/pkg/index.js"}

	dst1 := filepath.Join(t.TempDir(), "copy1")
	if _, err := PrepareCopy(context.Background(), PrepareOptions{
		Repo:        repo,
		Commit:      commit,
		Into:        dst1,
		Setup:       setup,
		CacheDir:    cacheDir,
		ToolVersion: stubToolVersion("22.0.0"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst1, "node_modules/pkg/poison.txt"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst1, "node_modules/pkg/index.js"), []byte("mutated"), 0o644); err != nil {
		t.Fatal(err)
	}

	dst2 := filepath.Join(t.TempDir(), "copy2")
	if _, err := PrepareCopy(context.Background(), PrepareOptions{
		Repo:        repo,
		Commit:      commit,
		Into:        dst2,
		Setup:       setup,
		CacheDir:    cacheDir,
		ToolVersion: stubToolVersion("22.0.0"),
	}); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(dst2, "node_modules/pkg/poison.txt")) {
		t.Errorf("poison file written in copy1 leaked into copy2")
	}
	got, err := os.ReadFile(filepath.Join(dst2, "node_modules/pkg/index.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "clean" {
		t.Errorf("copy2 index.js = %q, want %q", strings.TrimSpace(string(got)), "clean")
	}
}

func TestPrepareCopyConcurrentRunsBothComplete(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	trace := filepath.Join(t.TempDir(), "runs.log")
	repo, commit := newPrepareRepo(t, map[string]string{
		".gitignore":        "node_modules/\n",
		"package-lock.json": `{"lockfileVersion":3}` + "\n",
		"package.json":      `{"name":"app"}` + "\n",
	})
	setup := []string{
		"sleep 0.2",
		"echo run >> " + shellQuote(trace),
		"mkdir -p node_modules/pkg && echo ok > node_modules/pkg/index.js",
	}
	dst1 := filepath.Join(t.TempDir(), "copy1")
	dst2 := filepath.Join(t.TempDir(), "copy2")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, dst := range []string{dst1, dst2} {
		wg.Add(1)
		go func(idx int, into string) {
			defer wg.Done()
			_, errs[idx] = PrepareCopy(context.Background(), PrepareOptions{
				Repo:        repo,
				Commit:      commit,
				Into:        into,
				Setup:       setup,
				CacheDir:    cacheDir,
				ToolVersion: stubToolVersion("22.0.0"),
			})
		}(i, dst)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("run %d failed: %v", i+1, err)
		}
	}
	for i, dst := range []string{dst1, dst2} {
		if !fileExists(filepath.Join(dst, "node_modules/pkg/index.js")) {
			t.Errorf("copy %d missing node_modules/pkg/index.js", i+1)
		}
	}
	runs, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Fields(string(runs)); len(lines) != 1 {
		t.Errorf("setup ran %d times, want 1", len(lines))
	}
}

func TestPrepareCopyRecoversFromHalfSavedEntry(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	repo, commit := newPrepareRepo(t, map[string]string{
		".gitignore":        "node_modules/\n",
		"package-lock.json": `{"lockfileVersion":3}` + "\n",
		"package.json":      `{"name":"app"}` + "\n",
	})
	setup := []string{"mkdir -p node_modules/pkg && echo complete > node_modules/pkg/index.js"}
	tv := stubToolVersion("22.0.0")
	key, err := computePreparedKey(
		context.Background(),
		[]string{".gitignore", "package-lock.json", "package.json"},
		setup,
		func(rel string) ([]byte, error) {
			return os.ReadFile(filepath.Join(repo, filepath.FromSlash(rel)))
		},
		func(ctx context.Context, cmd string) (string, error) {
			return tv(ctx, repo, cmd)
		},
	)
	if err != nil || key == "" {
		t.Fatalf("computePreparedKey failed: key=%q err=%v", key, err)
	}
	halfDir := filepath.Join(cacheDir, "entries", key, "files", "node_modules", "pkg")
	if err := os.MkdirAll(halfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(halfDir, "half.txt"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, "tmp", key+".dead"), 0o755); err != nil {
		t.Fatal(err)
	}

	dst1 := filepath.Join(t.TempDir(), "copy1")
	res1, err := PrepareCopy(context.Background(), PrepareOptions{
		Repo:        repo,
		Commit:      commit,
		Into:        dst1,
		Setup:       setup,
		CacheDir:    cacheDir,
		ToolVersion: tv,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res1.Reused {
		t.Errorf("half-saved entry must not be reused")
	}
	if fileExists(filepath.Join(dst1, "node_modules/pkg/half.txt")) {
		t.Errorf("half-saved file leaked into copy1")
	}
	if !fileExists(filepath.Join(dst1, "node_modules/pkg/index.js")) {
		t.Errorf("copy1 missing complete dependency file")
	}

	dst2 := filepath.Join(t.TempDir(), "copy2")
	res2, err := PrepareCopy(context.Background(), PrepareOptions{
		Repo:        repo,
		Commit:      commit,
		Into:        dst2,
		Setup:       setup,
		CacheDir:    cacheDir,
		ToolVersion: tv,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res2.Reused {
		t.Errorf("second run after recovery = %q, want reused", res2.Status())
	}
}

func TestPrepareCopyNoLockfileAndDisabled(t *testing.T) {
	t.Parallel()
	t.Run("no lockfile", func(t *testing.T) {
		cacheDir := t.TempDir()
		trace := filepath.Join(t.TempDir(), "runs.log")
		repo, commit := newPrepareRepo(t, map[string]string{
			"README.md": "hello\n",
		})
		setup := []string{"echo run >> " + shellQuote(trace)}
		for i := 0; i < 2; i++ {
			dst := filepath.Join(t.TempDir(), "copy")
			res, err := PrepareCopy(context.Background(), PrepareOptions{
				Repo:     repo,
				Commit:   commit,
				Into:     dst,
				Setup:    setup,
				CacheDir: cacheDir,
			})
			if err != nil {
				t.Fatal(err)
			}
			if res.Reused {
				t.Errorf("run %d reused without lockfile", i+1)
			}
		}
		runs, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		if lines := strings.Fields(string(runs)); len(lines) != 2 {
			t.Errorf("setup ran %d times, want 2", len(lines))
		}
	})

	t.Run("disabled", func(t *testing.T) {
		cacheDir := t.TempDir()
		trace := filepath.Join(t.TempDir(), "runs.log")
		repo, commit := newPrepareRepo(t, map[string]string{
			".gitignore":        "node_modules/\n",
			"package-lock.json": `{"lockfileVersion":3}` + "\n",
			"package.json":      `{"name":"app"}` + "\n",
		})
		setup := []string{
			"echo run >> " + shellQuote(trace),
			"mkdir -p node_modules/pkg && echo ok > node_modules/pkg/index.js",
		}
		for i := 0; i < 2; i++ {
			dst := filepath.Join(t.TempDir(), "copy")
			res, err := PrepareCopy(context.Background(), PrepareOptions{
				Repo:        repo,
				Commit:      commit,
				Into:        dst,
				Setup:       setup,
				CacheDir:    cacheDir,
				Disabled:    true,
				ToolVersion: stubToolVersion("22.0.0"),
			})
			if err != nil {
				t.Fatal(err)
			}
			if res.Reused {
				t.Errorf("run %d reused when disabled", i+1)
			}
		}
		runs, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		if lines := strings.Fields(string(runs)); len(lines) != 2 {
			t.Errorf("setup ran %d times, want 2", len(lines))
		}
		entries, err := os.ReadDir(filepath.Join(cacheDir, "entries"))
		if err == nil && len(entries) != 0 {
			t.Errorf("disabled run wrote %d cache entries", len(entries))
		}
	})
}

func TestPrepareCopyEvictsOldestEntriesOverSizeLimit(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	repo, commit1 := newPrepareRepo(t, map[string]string{
		".gitignore":        "node_modules/\n",
		"package-lock.json": `{"v":1}` + "\n",
		"package.json":      `{"name":"app"}` + "\n",
	})
	setup := []string{"mkdir -p node_modules/pkg && head -c 2048 /dev/zero > node_modules/pkg/blob"}
	run := func(commit string) PrepareResult {
		t.Helper()
		dst := filepath.Join(t.TempDir(), "copy")
		res, err := PrepareCopy(context.Background(), PrepareOptions{
			Repo:        repo,
			Commit:      commit,
			Into:        dst,
			Setup:       setup,
			CacheDir:    cacheDir,
			MaxBytes:    4500,
			ToolVersion: stubToolVersion("22.0.0"),
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res1 := run(commit1)
	time.Sleep(20 * time.Millisecond)
	commit2 := commitFile(t, repo, "package-lock.json", `{"v":2}`+"\n")
	res2 := run(commit2)
	time.Sleep(20 * time.Millisecond)
	commit3 := commitFile(t, repo, "package-lock.json", `{"v":3}`+"\n")
	res3 := run(commit3)
	if fileExists(preparedEntryDir(cacheDir, res1.Key)) {
		t.Errorf("oldest entry %s was not evicted", res1.Key)
	}
	if !fileExists(preparedEntryDir(cacheDir, res2.Key)) {
		t.Errorf("second entry %s was unexpectedly evicted", res2.Key)
	}
	if !fileExists(preparedEntryDir(cacheDir, res3.Key)) {
		t.Errorf("newest entry %s was unexpectedly evicted", res3.Key)
	}
}

func TestVerifyReusesPreparedDependenciesAndIsolatesCandidate(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	bin := t.TempDir()
	for name, out := range map[string]string{"node": "v22.0.0", "npm": "10.0.0"} {
		script := filepath.Join(bin, name)
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho "+out+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p := newProj(t)
	trace := p.trace("setup-runs")
	p.write(".gitignore", ".kogen/local/\nnode_modules/\nlocal.env\n")
	p.write("package-lock.json", `{"lockfileVersion":3}`+"\n")
	p.write("package.json", `{"name":"app"}`+"\n")
	p.commit("js project")
	p.Config.Setup = []string{
		"echo setup >> " + shellQuote(trace),
		"mkdir -p node_modules/pkg && echo clean > node_modules/pkg/index.js",
	}
	p.write("node_modules/pkg/from-checkout.txt", "dirty\n")
	p.write("local.env", "KEEP=1\n")

	origPath := os.Getenv("PATH")
	env := []string{
		"PATH=" + bin + string(os.PathListSeparator) + origPath,
		"HOME=" + t.TempDir(),
		"KOGEN_PREPARED_BUILDS_DIR=" + cacheDir,
	}
	s := sys.NewWith(env, p.Root)
	var stderr strings.Builder
	s.Stderr = &stderr

	in := p.input(1)
	in.Config.Checks = []project.Check{
		{Name: "isolation", Run: `test ! -e node_modules/pkg/from-checkout.txt && test -f local.env && test -f node_modules/pkg/index.js`},
	}

	pass1, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass1.Green {
		t.Fatalf("first pass not green: %v %+v", pass1.Failing, pass1.Checks)
	}
	if !strings.Contains(stderr.String(), "kogen: dependencies prepared ") {
		t.Errorf("first pass stderr %q missing dependencies prepared line", stderr.String())
	}

	stderr.Reset()
	in.N = 2
	pass2, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass2.Green {
		t.Fatalf("second pass not green: %v %+v", pass2.Failing, pass2.Checks)
	}
	if !strings.Contains(stderr.String(), "kogen: dependencies reused ") {
		t.Errorf("second pass stderr %q missing dependencies reused line", stderr.String())
	}
	if got := p.ran("setup-runs"); len(got) != 1 {
		t.Errorf("setup ran %d times across two passes, want 1", len(got))
	}

	p.write("package-lock.json", `{"lockfileVersion":3,"changed":true}`+"\n")
	stderr.Reset()
	in.N = 3
	pass3, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if !pass3.Green {
		t.Fatalf("candidate lockfile pass not green: %v %+v", pass3.Failing, pass3.Checks)
	}
	if strings.Contains(stderr.String(), "kogen: dependencies reused ") {
		t.Errorf("candidate lockfile change unexpectedly reused kept dependencies: %q", stderr.String())
	}
	if got := p.ran("setup-runs"); len(got) != 2 {
		t.Errorf("setup ran %d times after candidate lockfile change, want 2", len(got))
	}
}
