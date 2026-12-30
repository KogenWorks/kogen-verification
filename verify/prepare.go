package verify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-loop/sys"
)

const (
	preparedCacheVersion  = "kogen-prepared-builds-v1"
	defaultPreparedMaxMem = int64(5 * 1024 * 1024 * 1024)
	preparedEntryManifest = "complete.json"
	preparedEntryFilesDir = "files"
	staleTempAge          = time.Hour
)

type PrepareOptions struct {
	Repo        string
	Commit      string
	Into        string
	Setup       []string
	CacheDir    string
	MaxBytes    int64
	Disabled    bool
	Env         []string
	ToolVersion func(ctx context.Context, dir, cmd string) (string, error)
}

type PrepareResult struct {
	Reused   bool
	Elapsed  time.Duration
	Key      string
	CacheDir string
}

func (r PrepareResult) Status() string {
	if r.Reused {
		return "reused"
	}
	return "prepared"
}

func (r PrepareResult) Line() string {
	return fmt.Sprintf("%s %.2fs", r.Status(), r.Elapsed.Seconds())
}

type preparedManifest struct {
	Key        string   `json:"key"`
	Origin     string   `json:"origin"`
	Paths      []string `json:"paths"`
	Bytes      int64    `json:"bytes"`
	CreatedAt  int64    `json:"created_at"`
	LastUsedAt int64    `json:"last_used_at"`
}

var preparedExtraManifests = map[string]bool{
	"go.work":             true,
	"go.work.sum":         true,
	"mise.toml":           true,
	".elixir-version":     true,
	".erlang-version":     true,
	"rebar.config":        true,
	".npmrc":              true,
	".yarnrc":             true,
	".yarnrc.yml":         true,
	"pnpm-workspace.yaml": true,
	"rust-toolchain":      true,
	"rust-toolchain.toml": true,
}

var preparedOptionalTools = map[string][]string{
	"package-lock.json":   {"npm --version"},
	"npm-shrinkwrap.json": {"npm --version"},
	"yarn.lock":           {"yarn --version"},
	"pnpm-lock.yaml":      {"pnpm --version"},
}

func PrepareOptionsFromEnv(env []string) PrepareOptions {
	opts := PrepareOptions{
		MaxBytes: defaultPreparedMaxMem,
		Env:      env,
	}
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch k {
		case "KOGEN_PREPARED_BUILDS":
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "0", "false", "off", "no":
				opts.Disabled = true
			}
		case "KOGEN_PREPARED_BUILDS_DIR":
			if strings.TrimSpace(v) != "" {
				opts.CacheDir = strings.TrimSpace(v)
			}
		case "KOGEN_PREPARED_BUILDS_MAX_BYTES":
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n > 0 {
				opts.MaxBytes = n
			}
		}
	}
	return opts
}

func resolvePreparedCacheDir(opts PrepareOptions) (string, error) {
	if opts.CacheDir != "" {
		return opts.CacheDir, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolving cache directory: %w", err)
	}
	return filepath.Join(base, "kogen", "prepared-builds"), nil
}

func resolvePreparedMaxBytes(opts PrepareOptions) int64 {
	if opts.MaxBytes > 0 {
		return opts.MaxBytes
	}
	return defaultPreparedMaxMem
}

func hasKnownLockfile(paths []string) bool {
	for _, p := range paths {
		if _, ok := cacheLocks[path.Base(p)]; ok {
			return true
		}
	}
	return false
}

func isDependencyOrBuildPath(rel string) bool {
	cleaned := path.Clean(filepath.ToSlash(rel))
	for _, part := range strings.Split(cleaned, "/") {
		switch part {
		case "deps", "_build", "node_modules", "target", "build":
			return true
		}
	}
	return false
}

func isDependencyShapingFile(p string) bool {
	slash := filepath.ToSlash(p)
	base := path.Base(slash)
	if _, ok := cacheLocks[base]; ok {
		return true
	}
	for _, m := range cacheManifests {
		if base == m {
			return true
		}
	}
	if preparedExtraManifests[base] {
		return true
	}
	if strings.HasSuffix(slash, "/.cargo/config") || slash == ".cargo/config" ||
		strings.HasSuffix(slash, "/.cargo/config.toml") || slash == ".cargo/config.toml" {
		return true
	}
	if strings.HasSuffix(base, ".exs") {
		parts := strings.Split(slash, "/")
		for i := 0; i < len(parts)-1; i++ {
			if parts[i] == "config" {
				return true
			}
		}
	}
	return false
}

func computePreparedKey(
	ctx context.Context,
	paths []string,
	setup []string,
	readFile func(rel string) ([]byte, error),
	toolVersion func(ctx context.Context, cmd string) (string, error),
) (string, error) {
	var files []string
	requiredTools := map[string]bool{}
	optionalTools := map[string]bool{}
	for _, p := range paths {
		slash := filepath.ToSlash(p)
		base := path.Base(slash)
		if cmds, ok := cacheLocks[base]; ok {
			for _, cmd := range cmds {
				requiredTools[cmd] = true
			}
			for _, cmd := range preparedOptionalTools[base] {
				optionalTools[cmd] = true
			}
			files = append(files, slash)
		} else if isDependencyShapingFile(slash) {
			files = append(files, slash)
		}
	}
	if len(requiredTools) == 0 {
		return "", nil
	}
	sort.Strings(files)
	h := sha256.New()
	h.Write([]byte(preparedCacheVersion + "\x00"))
	h.Write([]byte(runtime.GOOS + "/" + runtime.GOARCH + "\x00"))
	h.Write([]byte(strconv.Itoa(len(setup)) + "\x00"))
	for _, cmd := range setup {
		h.Write([]byte(cmd + "\x00"))
	}
	for _, p := range files {
		b, err := readFile(p)
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", p, err)
		}
		sum := sha256.Sum256(b)
		h.Write([]byte(p + "\x00" + hex.EncodeToString(sum[:]) + "\x00"))
	}
	var reqCmds []string
	for cmd := range requiredTools {
		reqCmds = append(reqCmds, cmd)
	}
	sort.Strings(reqCmds)
	for _, cmd := range reqCmds {
		v, err := toolVersion(ctx, cmd)
		if err != nil || strings.TrimSpace(v) == "" {
			return "", nil
		}
		h.Write([]byte(cmd + "\x00" + strings.TrimSpace(v) + "\x00"))
	}
	var optCmds []string
	for cmd := range optionalTools {
		optCmds = append(optCmds, cmd)
	}
	sort.Strings(optCmds)
	for _, cmd := range optCmds {
		v, err := toolVersion(ctx, cmd)
		if err != nil || strings.TrimSpace(v) == "" {
			v = "missing"
		}
		h.Write([]byte("opt:" + cmd + "\x00" + strings.TrimSpace(v) + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func defaultToolRunner(env []string) func(ctx context.Context, dir, cmd string) (string, error) {
	return func(ctx context.Context, dir, cmd string) (string, error) {
		c := exec.CommandContext(ctx, "sh", "-c", cmd)
		c.Dir = dir
		if len(env) > 0 {
			c.Env = env
		}
		out, err := c.Output()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}
}

func PrepareCopy(ctx context.Context, opts PrepareOptions) (PrepareResult, error) {
	start := time.Now()
	if opts.Repo == "" {
		return PrepareResult{}, errors.New("repository path is required")
	}
	if opts.Commit == "" {
		return PrepareResult{}, errors.New("commit is required")
	}
	if opts.Into == "" {
		return PrepareResult{}, errors.New("destination folder is required")
	}
	if err := ensureEmptyDestination(opts.Into); err != nil {
		return PrepareResult{}, err
	}
	env := opts.Env
	if len(env) == 0 {
		env = os.Environ()
	}
	commitSHA, treeSHA, err := resolveGitCommitAndTree(ctx, opts.Repo, opts.Commit, env)
	if err != nil {
		return PrepareResult{}, err
	}
	repo := git.New(opts.Repo, env)
	mat, err := repo.Materialize(treeSHA, opts.Into)
	if err != nil {
		return PrepareResult{}, fmt.Errorf("materializing %s: %w", commitSHA, err)
	}
	toolRun := opts.ToolVersion
	if toolRun == nil {
		toolRun = defaultToolRunner(env)
	}
	cacheDir := ""
	key := ""
	if !opts.Disabled && len(opts.Setup) > 0 && hasKnownLockfile(mat.Paths) {
		cacheDir, err = resolvePreparedCacheDir(opts)
		if err != nil {
			return PrepareResult{}, err
		}
		key, err = computePreparedKey(
			ctx,
			mat.Paths,
			opts.Setup,
			func(rel string) ([]byte, error) {
				return os.ReadFile(filepath.Join(opts.Into, filepath.FromSlash(rel)))
			},
			func(ctx context.Context, cmd string) (string, error) {
				return toolRun(ctx, opts.Into, cmd)
			},
		)
		if err != nil {
			return PrepareResult{}, err
		}
	}
	if key == "" {
		if err := runSetupShell(ctx, opts.Into, opts.Setup, env); err != nil {
			return PrepareResult{}, err
		}
		return PrepareResult{Reused: false, Elapsed: time.Since(start), Key: "", CacheDir: cacheDir}, nil
	}
	if err := ensureCacheLayout(cacheDir); err != nil {
		return PrepareResult{}, err
	}
	reused, err := tryCopyPreparedEntry(cacheDir, key, opts.Into)
	if err != nil {
		return PrepareResult{}, err
	}
	if reused {
		return PrepareResult{Reused: true, Elapsed: time.Since(start), Key: key, CacheDir: cacheDir}, nil
	}
	lock, err := acquireKeyLock(cacheDir, key, true)
	if err != nil {
		return PrepareResult{}, err
	}
	defer releaseKeyLock(lock)
	reused, err = copyPreparedEntryLocked(cacheDir, key, opts.Into)
	if err != nil {
		return PrepareResult{}, err
	}
	if reused {
		return PrepareResult{Reused: true, Elapsed: time.Since(start), Key: key, CacheDir: cacheDir}, nil
	}
	if err := runSetupShell(ctx, opts.Into, opts.Setup, env); err != nil {
		return PrepareResult{}, err
	}
	if err := savePreparedEntry(cacheDir, key, opts.Into); err != nil {
		return PrepareResult{}, err
	}
	_ = evictPreparedEntries(cacheDir, resolvePreparedMaxBytes(opts), key)
	_ = cleanStalePreparedTemps(cacheDir)
	return PrepareResult{Reused: false, Elapsed: time.Since(start), Key: key, CacheDir: cacheDir}, nil
}

func ensureEmptyDestination(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("destination %s is not empty", dir)
	}
	return nil
}

func resolveGitCommitAndTree(ctx context.Context, repo, ref string, env []string) (string, string, error) {
	rev := func(arg string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "--verify", arg)
		if len(env) > 0 {
			cmd.Env = env
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("resolving %s in %s: %v: %s", arg, repo, err, strings.TrimSpace(stderr.String()))
		}
		return strings.TrimSpace(string(out)), nil
	}
	commitSHA, err := rev(ref + "^{commit}")
	if err != nil {
		return "", "", err
	}
	treeSHA, err := rev(commitSHA + "^{tree}")
	if err != nil {
		return "", "", err
	}
	return commitSHA, treeSHA, nil
}

func listGitTreePaths(ctx context.Context, repo, treeSHA string, env []string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "ls-tree", "-r", "--name-only", "-z", treeSHA)
	if len(env) > 0 {
		cmd.Env = env
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("listing tree %s: %v: %s", treeSHA, err, strings.TrimSpace(stderr.String()))
	}
	var paths []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

func readGitBlob(ctx context.Context, repo, treeSHA, rel string, env []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "show", treeSHA+":"+rel)
	if len(env) > 0 {
		cmd.Env = env
	}
	return cmd.Output()
}

func runSetupShell(ctx context.Context, dir string, commands []string, env []string) error {
	for i, command := range commands {
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Dir = dir
		if len(env) > 0 {
			cmd.Env = env
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("setup-%d (%s): %w: %s", i+1, command, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func ensureCacheLayout(cacheDir string) error {
	for _, sub := range []string{"entries", "tmp", "locks"} {
		if err := os.MkdirAll(filepath.Join(cacheDir, sub), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func preparedEntryDir(cacheDir, key string) string {
	return filepath.Join(cacheDir, "entries", key)
}

func preparedLockPath(cacheDir, key string) string {
	return filepath.Join(cacheDir, "locks", key+".lock")
}

func acquireKeyLock(cacheDir, key string, exclusive bool) (*os.File, error) {
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	return acquireFileLock(preparedLockPath(cacheDir, key), mode)
}

func acquireFileLock(lockPath string, mode int) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), mode); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func releaseKeyLock(f *os.File) {
	if f == nil {
		return
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

func loadAndValidateManifest(cacheDir, key string) (preparedManifest, bool) {
	entryDir := preparedEntryDir(cacheDir, key)
	raw, err := os.ReadFile(filepath.Join(entryDir, preparedEntryManifest))
	if err != nil {
		return preparedManifest{}, false
	}
	var m preparedManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return preparedManifest{}, false
	}
	if m.Key != key || len(m.Paths) == 0 {
		return preparedManifest{}, false
	}
	filesDir := filepath.Join(entryDir, preparedEntryFilesDir)
	for _, rel := range m.Paths {
		if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(filepath.ToSlash(rel), "../") {
			return preparedManifest{}, false
		}
		if _, err := os.Lstat(filepath.Join(filesDir, filepath.FromSlash(rel))); err != nil {
			return preparedManifest{}, false
		}
	}
	return m, true
}

func tryCopyPreparedEntry(cacheDir, key, dst string) (bool, error) {
	lock, err := acquireKeyLock(cacheDir, key, false)
	if err != nil {
		return false, err
	}
	defer releaseKeyLock(lock)
	return copyPreparedEntryLocked(cacheDir, key, dst)
}

func copyPreparedEntryLocked(cacheDir, key, dst string) (bool, error) {
	m, ok := loadAndValidateManifest(cacheDir, key)
	if !ok {
		return false, nil
	}
	entryDir := preparedEntryDir(cacheDir, key)
	filesDir := filepath.Join(entryDir, preparedEntryFilesDir)
	roots := []string{}
	if m.Origin != "" {
		roots = append(roots, filepath.Clean(m.Origin))
		if r, err := filepath.EvalSymlinks(m.Origin); err == nil && r != roots[0] {
			roots = append(roots, r)
		}
	}
	if err := seedPaths(filesDir, dst, m.Paths, roots); err != nil {
		return false, err
	}
	now := time.Now()
	_ = os.Chtimes(entryDir, now, now)
	return true, nil
}

func selectDependencyPaths(dir string, ignored []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(rel string) {
		rel = path.Clean(filepath.ToSlash(rel))
		if rel == "." || rel == "" || seen[rel] {
			return
		}
		seen[rel] = true
		out = append(out, rel)
	}
	for _, raw := range ignored {
		rel := path.Clean(filepath.ToSlash(raw))
		base := path.Base(rel)
		if base == "deps" || base == "node_modules" {
			add(rel)
			continue
		}
		if base == "_build" {
			parent := path.Dir(rel)
			for _, dep := range elixirCompiledDepPaths(dir, parent, rel) {
				add(dep)
			}
			continue
		}
		if isElixirCompiledDepSubpath(dir, rel) {
			add(rel)
		}
	}
	sort.Strings(out)
	return out
}

func elixirCompiledDepPaths(root, projectRel, buildRel string) []string {
	buildAbs := filepath.Join(root, filepath.FromSlash(buildRel))
	envs, err := os.ReadDir(buildAbs)
	if err != nil {
		return nil
	}
	depsDir := filepath.Join(root, filepath.FromSlash(projectRel), "deps")
	var out []string
	for _, env := range envs {
		if !env.IsDir() {
			continue
		}
		libAbs := filepath.Join(buildAbs, env.Name(), "lib")
		libs, err := os.ReadDir(libAbs)
		if err != nil {
			continue
		}
		for _, lib := range libs {
			name := lib.Name()
			if st, err := os.Stat(filepath.Join(depsDir, name)); err == nil && st.IsDir() {
				out = append(out, path.Join(buildRel, env.Name(), "lib", name))
			}
		}
	}
	return out
}

func isElixirCompiledDepSubpath(root, rel string) bool {
	parts := strings.Split(path.Clean(filepath.ToSlash(rel)), "/")
	for i := 0; i+3 < len(parts); i++ {
		if parts[i] == "_build" && parts[i+2] == "lib" {
			projectRel := strings.Join(parts[:i], "/")
			depName := parts[i+3]
			depsPath := filepath.Join(root, filepath.FromSlash(projectRel), "deps", depName)
			if st, err := os.Stat(depsPath); err == nil && st.IsDir() {
				return true
			}
		}
	}
	return false
}

func savePreparedEntry(cacheDir, key, src string) error {
	entryDir := preparedEntryDir(cacheDir, key)
	if _, ok := loadAndValidateManifest(cacheDir, key); ok {
		return nil
	}
	_ = os.RemoveAll(entryDir)
	ignored, err := ignoredPaths(src)
	if err != nil {
		return err
	}
	rels := selectDependencyPaths(src, ignored)
	if len(rels) == 0 {
		return nil
	}
	stageDir, err := newTempStageDir(cacheDir, key)
	if err != nil {
		return err
	}
	removeStage := true
	defer func() {
		if removeStage {
			_ = os.RemoveAll(stageDir)
		}
	}()
	filesDir := filepath.Join(stageDir, preparedEntryFilesDir)
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return err
	}
	if err := seedPaths(src, filesDir, rels, nil); err != nil {
		return err
	}
	size, err := dirSize(filesDir)
	if err != nil {
		return err
	}
	now := time.Now().UnixNano()
	manifest := preparedManifest{
		Key:        key,
		Origin:     filepath.Clean(src),
		Paths:      rels,
		Bytes:      size,
		CreatedAt:  now,
		LastUsedAt: now,
	}
	b, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	manifestPath := filepath.Join(stageDir, preparedEntryManifest)
	f, err := os.OpenFile(manifestPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(stageDir, entryDir); err != nil {
		if _, ok := loadAndValidateManifest(cacheDir, key); ok {
			return nil
		}
		return err
	}
	removeStage = false
	return nil
}

func newTempStageDir(cacheDir, key string) (string, error) {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s.%d.%s", key, os.Getpid(), hex.EncodeToString(buf[:]))
	stage := filepath.Join(cacheDir, "tmp", name)
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return "", err
	}
	return stage, nil
}

func dirSize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func evictPreparedEntries(cacheDir string, maxBytes int64, keepKey string) error {
	if maxBytes <= 0 {
		return nil
	}
	evictLock, err := acquireFileLock(filepath.Join(cacheDir, "evict.lock"), syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer releaseKeyLock(evictLock)
	entriesDir := filepath.Join(cacheDir, "entries")
	dirs, err := os.ReadDir(entriesDir)
	if err != nil {
		return err
	}
	type item struct {
		key      string
		path     string
		bytes    int64
		lastUsed time.Time
	}
	var items []item
	var total int64
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		p := filepath.Join(entriesDir, d.Name())
		info, err := d.Info()
		if err != nil {
			continue
		}
		var sz int64
		raw, err := os.ReadFile(filepath.Join(p, preparedEntryManifest))
		if err == nil {
			var m preparedManifest
			if json.Unmarshal(raw, &m) == nil && m.Bytes > 0 {
				sz = m.Bytes
			}
		}
		if sz == 0 {
			sz, _ = dirSize(p)
		}
		total += sz
		items = append(items, item{
			key:      d.Name(),
			path:     p,
			bytes:    sz,
			lastUsed: info.ModTime(),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].lastUsed.Before(items[j].lastUsed)
	})
	for _, it := range items {
		if total <= maxBytes {
			break
		}
		if it.key == keepKey {
			continue
		}
		lock, err := acquireFileLock(preparedLockPath(cacheDir, it.key), syscall.LOCK_EX|syscall.LOCK_NB)
		if err != nil {
			continue
		}
		if os.RemoveAll(it.path) == nil {
			total -= it.bytes
		}
		releaseKeyLock(lock)
	}
	return nil
}

func cleanStalePreparedTemps(cacheDir string) error {
	tmpDir := filepath.Join(cacheDir, "tmp")
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return err
	}
	cutoff := time.Now().Add(-staleTempAge)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(tmpDir, e.Name()))
		}
	}
	return nil
}

func prepareVerifyDependencies(
	ctx context.Context,
	s *sys.Session,
	repo *git.Repo,
	in Input,
	scratch string,
	candPaths []string,
	opts PrepareOptions,
) (PrepareResult, bool) {
	start := time.Now()
	if in.Start == "" || len(in.Config.Setup) == 0 {
		return PrepareResult{}, false
	}
	cacheDir, err := resolvePreparedCacheDir(opts)
	if err != nil {
		return PrepareResult{}, false
	}
	env := s.Env
	if len(env) == 0 {
		env = opts.Env
	}
	toolCache := map[string]string{}
	toolRun := func(ctx context.Context, cmd string) (string, error) {
		if v, ok := toolCache[cmd]; ok {
			if v == "" {
				return "", errors.New("tool unavailable")
			}
			return v, nil
		}
		res, err := s.RunContext(ctx, cmd, scratch, sys.Options{Timeout: 30 * time.Second, KillGroupOnExit: true})
		if err != nil || res.Status != 0 {
			toolCache[cmd] = ""
			return "", errors.New("tool unavailable")
		}
		v := strings.TrimSpace(res.Output)
		toolCache[cmd] = v
		return v, nil
	}
	candKey, err := computePreparedKey(
		ctx,
		candPaths,
		in.Config.Setup,
		func(rel string) ([]byte, error) {
			return os.ReadFile(filepath.Join(scratch, filepath.FromSlash(rel)))
		},
		toolRun,
	)
	if err != nil || candKey == "" {
		return PrepareResult{}, false
	}
	_, startTree, err := resolveGitCommitAndTree(ctx, in.Root, in.Start, env)
	if err != nil {
		return PrepareResult{}, false
	}
	startPaths, err := listGitTreePaths(ctx, in.Root, startTree, env)
	if err != nil {
		return PrepareResult{}, false
	}
	startKey, err := computePreparedKey(
		ctx,
		startPaths,
		in.Config.Setup,
		func(rel string) ([]byte, error) {
			return readGitBlob(ctx, in.Root, startTree, rel, env)
		},
		toolRun,
	)
	if err != nil || startKey == "" || startKey != candKey {
		return PrepareResult{}, false
	}
	if err := ensureCacheLayout(cacheDir); err != nil {
		return PrepareResult{}, false
	}
	reused, err := tryCopyPreparedEntry(cacheDir, startKey, scratch)
	if err == nil && reused {
		return PrepareResult{Reused: true, Elapsed: time.Since(start), Key: startKey, CacheDir: cacheDir}, true
	}
	lock, err := acquireKeyLock(cacheDir, startKey, true)
	if err != nil {
		return PrepareResult{}, false
	}
	defer releaseKeyLock(lock)
	reused, err = copyPreparedEntryLocked(cacheDir, startKey, scratch)
	if err == nil && reused {
		return PrepareResult{Reused: true, Elapsed: time.Since(start), Key: startKey, CacheDir: cacheDir}, true
	}
	prepDir := sys.TmpPath("kogen-prepare")
	defer os.RemoveAll(prepDir)
	if _, err := repo.Materialize(startTree, prepDir); err != nil {
		return PrepareResult{}, false
	}
	for i, cmd := range in.Config.Setup {
		name := fmt.Sprintf("setup-%d", i+1)
		s.Progress(fmt.Sprintf("kogen: running %s: %s", name, attemptFrom(ctx).Redact(cmd)))
		count(in.Evidence, "setup")
		res, err := runStep(ctx, s, in.Tools, name, in.Log, cmd, prepDir, nil)
		if err != nil || res.Status != 0 {
			return PrepareResult{}, false
		}
	}
	if err := savePreparedEntry(cacheDir, startKey, prepDir); err != nil {
		return PrepareResult{}, false
	}
	_ = evictPreparedEntries(cacheDir, resolvePreparedMaxBytes(opts), startKey)
	_ = cleanStalePreparedTemps(cacheDir)
	copied, err := copyPreparedEntryLocked(cacheDir, startKey, scratch)
	if err != nil || !copied {
		return PrepareResult{}, false
	}
	return PrepareResult{Reused: false, Elapsed: time.Since(start), Key: startKey, CacheDir: cacheDir}, true
}
