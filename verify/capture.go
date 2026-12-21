package verify

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// AcceptanceCaptures records screen captures collected from KOGEN_CAPTURE_DIR
// after an acceptance run.
type AcceptanceCaptures struct {
	Kept    []KeptCapture    `json:"kept,omitempty"`
	Ignored []IgnoredCapture `json:"ignored,omitempty"`
}

// KeptCapture is a regular PNG file copied from KOGEN_CAPTURE_DIR into the
// run's private custody directory.
type KeptCapture struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Tree   string `json:"tree,omitempty"`
}

// IgnoredCapture is an entry found in KOGEN_CAPTURE_DIR that was not kept in
// custody, together with the reason it was ignored.
type IgnoredCapture struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// captureBaseDir returns the directory next to report where per-run capture
// staging and custody directories live, falling back to os.TempDir when report
// is empty or sits inside any of excludedRoots.
func captureBaseDir(report string, excludedRoots ...string) string {
	if report == "" {
		return os.TempDir()
	}
	dir := filepath.Dir(report)
	for _, root := range excludedRoots {
		if root != "" && pathInsideDir(dir, root) {
			return os.TempDir()
		}
	}
	return dir
}

func pathInsideDir(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	ap, err1 := filepath.Abs(path)
	ad, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	if rp, err := filepath.EvalSymlinks(ap); err == nil {
		ap = rp
	}
	if rd, err := filepath.EvalSymlinks(ad); err == nil {
		ad = rd
	}
	rel, err := filepath.Rel(ad, ap)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// collectCaptures classifies entries left in captureDir, copies regular PNG
// files sitting directly in captureDir into a fresh private custody directory
// under custodyBase, and records every non-PNG, non-regular, invalid-PNG, or
// nested entry as ignored. Returns nil when captureDir is empty.
func collectCaptures(captureDir, custodyBase, tree string) (*AcceptanceCaptures, error) {
	entries, err := os.ReadDir(captureDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var kept []KeptCapture
	var ignored []IgnoredCapture
	var custodyDir string
	cleanupCustody := func() {
		if custodyDir != "" {
			os.RemoveAll(custodyDir)
		}
	}

	for _, entry := range entries {
		name := entry.Name()
		full := filepath.Join(captureDir, name)
		fi, err := os.Lstat(full)
		if err != nil {
			cleanupCustody()
			return nil, err
		}
		mode := fi.Mode()
		switch {
		case mode&os.ModeSymlink != 0:
			ignored = append(ignored, IgnoredCapture{Name: name, Reason: "not a regular file (symlink)"})
		case mode.IsDir():
			found := false
			err := filepath.WalkDir(full, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if p == full || d.IsDir() {
					return nil
				}
				rel, err := filepath.Rel(captureDir, p)
				if err != nil {
					return err
				}
				found = true
				ignored = append(ignored, IgnoredCapture{
					Name:   filepath.ToSlash(rel),
					Reason: "in a subdirectory",
				})
				return nil
			})
			if err != nil {
				cleanupCustody()
				return nil, err
			}
			if !found {
				ignored = append(ignored, IgnoredCapture{Name: name, Reason: "subdirectory"})
			}
		case !mode.IsRegular():
			ignored = append(ignored, IgnoredCapture{Name: name, Reason: "not a regular file"})
		case !strings.EqualFold(filepath.Ext(name), ".png"):
			ignored = append(ignored, IgnoredCapture{Name: name, Reason: "not a PNG file"})
		default:
			data, err := os.ReadFile(full)
			if err != nil {
				cleanupCustody()
				return nil, err
			}
			if _, err := png.Decode(bytes.NewReader(data)); err != nil {
				ignored = append(ignored, IgnoredCapture{Name: name, Reason: "invalid PNG"})
				continue
			}
			if custodyDir == "" {
				custodyDir, err = os.MkdirTemp(custodyBase, "captures-")
				if err != nil {
					return nil, err
				}
			}
			dest := filepath.Join(custodyDir, name)
			if err := os.WriteFile(dest, data, 0o600); err != nil {
				cleanupCustody()
				return nil, err
			}
			sum := sha256.Sum256(data)
			kept = append(kept, KeptCapture{
				Name:   name,
				Path:   dest,
				SHA256: hex.EncodeToString(sum[:]),
				Size:   int64(len(data)),
				Tree:   tree,
			})
		}
	}

	if len(kept) == 0 && len(ignored) == 0 {
		return nil, nil
	}
	return &AcceptanceCaptures{Kept: kept, Ignored: ignored}, nil
}
