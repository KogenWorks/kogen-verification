package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

type CheckLedgerRecord struct {
	Name        string `json:"name"`
	Command     string `json:"command"`
	Tree        string `json:"tree"`
	Environment string `json:"environment"`
	Key         string `json:"key"`
	Output      string `json:"output"`
	Snapshot    string `json:"snapshot"`
}

var (
	hostCheckLedgerMaxEntries = 2048
	hostCheckLedgerMaxBytes   = int64(16 << 20)
	hostCheckLedgerTmpAge     = time.Hour
)

func hexDigest(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)) }

func CheckKey(name, command, tree, environment string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q\n%q\n%q\n%q\n", name, command, tree, environment)
	return hexDigest(h)
}

func CommandEnv(s *sys.Session, tools Tools) map[string]string {
	env := map[string]string{}
	if s != nil {
		for _, kv := range s.Env {
			if k, v, ok := strings.Cut(kv, "="); ok {
				env[k] = v
			}
		}
	}
	for k, v := range tools.env() {
		env[k] = v
	}
	return env
}

func ToolchainIdentity(env map[string]string) string {
	h := sha256.New()
	names := make([]string, 0, len(env))
	for k := range env {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		if perAttemptVariable(k) {
			continue
		}
		fmt.Fprintf(h, "env %q=%q\n", k, env[k])
	}
	for _, dir := range filepath.SplitList(env["PATH"]) {
		fmt.Fprintf(h, "dir %q\n", dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			fmt.Fprintf(h, "unreadable\n")
			continue
		}
		for _, e := range entries {
			st, err := os.Stat(filepath.Join(dir, e.Name()))
			if err != nil {
				fmt.Fprintf(h, "%q unreadable\n", e.Name())
				continue
			}
			fmt.Fprintf(h, "%q %d %d %d\n", e.Name(), uint32(st.Mode()), st.Size(), st.ModTime().UnixNano())
		}
	}
	return hexDigest(h)
}

func commandFilesIdentity(command string) string {
	h := sha256.New()
	for _, word := range strings.Fields(command) {
		path := strings.Trim(word, `'"`)
		if !filepath.IsAbs(path) {
			continue
		}
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		file := sha256.New()
		_, err = io.Copy(file, f)
		f.Close()
		if err != nil {
			continue
		}
		fmt.Fprintf(h, "file %q %s\n", path, hexDigest(file))
	}
	return hexDigest(h)
}

func CheckEnvironment(toolchain string, c project.Check) string {
	h := sha256.New()
	fmt.Fprintf(h, "toolchain %s\nfiles %s\n", toolchain, commandFilesIdentity(c.Run))
	return hexDigest(h)
}

func canonicalCheckoutRoot(root string) string {
	if root == "" {
		return ""
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = filepath.Clean(root)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

func HostCheckLedgerPath(home, root, key string) string {
	if home == "" || !filepath.IsAbs(home) || root == "" || key == "" {
		return ""
	}
	checkout := sha256.Sum256([]byte(canonicalCheckoutRoot(root)))
	return filepath.Join(home, ".cache", "kogen", "check-ledger", hex.EncodeToString(checkout[:8]), key+".json")
}

func HostCheckLedgerFind(home, root string, c project.Check, tree, environment, snapshot string) (CheckLedgerRecord, bool) {
	if tree == "" || environment == "" || snapshot == "" {
		return CheckLedgerRecord{}, false
	}
	key := CheckKey(c.Name, c.Run, tree, environment)
	path := HostCheckLedgerPath(home, root, key)
	if path == "" {
		return CheckLedgerRecord{}, false
	}
	raw, err := os.ReadFile(path)
	var r CheckLedgerRecord
	if err != nil || json.Unmarshal(raw, &r) != nil {
		return CheckLedgerRecord{}, false
	}
	if r.Key != key || r.Name != c.Name || r.Command != c.Run || r.Tree != tree || r.Environment != environment || r.Snapshot != snapshot {
		return CheckLedgerRecord{}, false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return r, true
}

func HostCheckLedgerWrite(home, root string, r CheckLedgerRecord) {
	if r.Name == "" || r.Command == "" || r.Tree == "" || r.Environment == "" || r.Snapshot == "" {
		return
	}
	r.Key = CheckKey(r.Name, r.Command, r.Tree, r.Environment)
	r.Output = Cap(r.Output)
	path := HostCheckLedgerPath(home, root, r.Key)
	raw, err := json.Marshal(r)
	if path == "" || err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	if writeAtomicFile(path, append(raw, '\n')) != nil {
		return
	}
	pruneHostCheckLedger(filepath.Dir(path), filepath.Base(path))
}

func pruneHostCheckLedger(dir, keepName string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var files []cachedModelEntry
	var totalBytes int64
	for _, entry := range entries {
		name := entry.Name()
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if strings.HasPrefix(name, ".tmp-") {
			if time.Since(info.ModTime()) > hostCheckLedgerTmpAge {
				_ = os.Remove(filepath.Join(dir, name))
			}
			continue
		}
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		files = append(files, cachedModelEntry{name: name, modTime: info.ModTime(), size: info.Size()})
		totalBytes += info.Size()
	}
	if len(files) <= hostCheckLedgerMaxEntries && totalBytes <= hostCheckLedgerMaxBytes {
		return
	}
	slices.SortFunc(files, func(a, b cachedModelEntry) int {
		if a.modTime.Before(b.modTime) {
			return -1
		}
		if a.modTime.After(b.modTime) {
			return 1
		}
		return strings.Compare(a.name, b.name)
	})
	count := len(files)
	for _, f := range files {
		if count <= hostCheckLedgerMaxEntries && totalBytes <= hostCheckLedgerMaxBytes {
			break
		}
		if f.name == keepName {
			continue
		}
		err := os.Remove(filepath.Join(dir, f.name))
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			count--
			totalBytes -= f.size
		}
	}
}
