package verify

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// SeedIgnored copies the git-ignored paths of the checkout src (build outputs, dependency
// caches) into the fresh tree dst, so setup and compilation there are incremental. Copies are
// copy-on-write where the file system allows. Tracked content wins: a path already present in
// dst is never replaced. .git and .kogen, which Kogen itself writes, are never copied.
func SeedIgnored(src, dst string) error {
	return seedIgnoredExcluding(src, dst, nil)
}

func seedIgnoredExcluding(src, dst string, skip func(string) bool) error {
	rels, err := ignoredPaths(src)
	if err != nil {
		return err
	}
	if skip != nil {
		filtered := rels[:0]
		for _, rel := range rels {
			if !skip(rel) {
				filtered = append(filtered, rel)
			}
		}
		rels = filtered
	}
	roots := []string{filepath.Clean(src)}
	if r, err := filepath.EvalSymlinks(src); err == nil && r != roots[0] {
		roots = append(roots, r)
	}
	return seedPaths(src, dst, rels, roots)
}

// ignoredPaths lists the git-ignored paths of the tree dir, as relative paths without .git and .kogen.
func ignoredPaths(dir string) ([]string, error) {
	cmd := exec.Command("git", "-C", dir, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("listing ignored paths of %s: %v: %s", dir, err, strings.TrimSpace(stderr.String()))
	}
	var rels []string
	for _, rel := range strings.Split(string(out), "\x00") {
		rel = strings.TrimSuffix(rel, "/")
		if rel == "" || rel == ".git" || rel == ".kogen" || strings.HasPrefix(rel, ".git/") || strings.HasPrefix(rel, ".kogen/") {
			continue
		}
		rels = append(rels, rel)
	}
	return rels, nil
}

// seedPaths copies the relative paths rels of src into dst, skipping those dst already has;
// absolute links under them that lead into one of roots are repointed into dst.
func seedPaths(src, dst string, rels, roots []string) error {
	flags := []string{"-a", "--reflink=auto"}
	if runtime.GOOS == "darwin" {
		flags = []string{"-cRp"}
	}
	var seeded []string
	for _, rel := range rels {
		to := filepath.Join(dst, rel)
		if _, err := os.Lstat(to); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		from := filepath.Join(src, rel)
		if !cloneFolder(from, to) {
			args := append(append([]string{}, flags...), from, to)
			if b, err := exec.Command("cp", args...).CombinedOutput(); err != nil {
				if _, e := os.Lstat(from); e != nil {
					continue // vanished while building
				}
				// Fall back to a plain copy where cloning is unsupported.
				os.RemoveAll(to)
				if b2, err2 := exec.Command("cp", "-Rp", from, to).CombinedOutput(); err2 != nil {
					return fmt.Errorf("seeding %s: %s%s", rel, b, b2)
				}
			}
		}
		if err := retargetLinks(to, roots, dst); err != nil {
			return err
		}
		seeded = append(seeded, rel)
	}
	return excludeSeeded(dst, seeded)
}

// retargetLinks repoints absolute symlinks under the copied path that lead into the source
// checkout at the same path in dst, so writes through them cannot reach the checkout. Relative
// links keep resolving within the copied layout.
func retargetLinks(path string, roots []string, dst string) error {
	return filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.Type()&os.ModeSymlink == 0 {
			return nil
		}
		target, err := os.Readlink(p)
		if err != nil || !filepath.IsAbs(target) {
			return nil
		}
		for _, root := range roots {
			if rel, err := filepath.Rel(root, target); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
				if err := os.Remove(p); err != nil {
					return err
				}
				return os.Symlink(filepath.Join(dst, rel), p)
			}
		}
		return nil
	})
}

// excludeSeeded keeps the seeded paths ignored in a scratch repository, which does not share the
// checkout's local exclude rules, so they never read as files added there.
func excludeSeeded(dst string, seeded []string) error {
	if st, err := os.Stat(filepath.Join(dst, ".git")); err != nil || !st.IsDir() || len(seeded) == 0 {
		return nil
	}
	info := filepath.Join(dst, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		return err
	}
	esc := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, " ", `\ `, "#", `\#`, "!", `\!`)
	var b strings.Builder
	for _, rel := range seeded {
		b.WriteString("/" + esc.Replace(rel) + "\n")
	}
	f, err := os.OpenFile(filepath.Join(info, "exclude"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(b.String())
	return err
}
