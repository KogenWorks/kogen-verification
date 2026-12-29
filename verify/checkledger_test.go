package verify

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func TestCheckLedgerKeyEnvironmentAndHostRoundTrip(t *testing.T) {
	t.Parallel()
	toolsDir := t.TempDir()
	script := filepath.Join(t.TempDir(), "gate.sh")
	if err := os.WriteFile(filepath.Join(toolsDir, "lint"), []byte("#!/bin/sh\n:\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("exit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := project.Check{Name: "gate", Run: "sh '" + script + "' --flag"}
	envFor := func(extra ...string) string {
		s := sys.NewWith(append([]string{"PATH=" + toolsDir}, extra...), ".")
		return CheckEnvironment(ToolchainIdentity(CommandEnv(s, Tools{})), check)
	}
	base := envFor("A=1")
	eq(t, "same env", envFor("A=1"), base)
	eq(t, "ignores KOGEN_SHAPE_REQUEST_INTENT", envFor("A=1", "KOGEN_SHAPE_REQUEST_INTENT=1"), base)
	eq(t, "ignores per-attempt vars", envFor("A=1", "KOGEN_ATTEMPT_ID=x", "KL_RUN=y", "SSH_AUTH_SOCK=/tmp/s"), base)
	if envFor("A=2") == base {
		t.Fatal("env change did not alter CheckEnvironment")
	}
	if err := os.WriteFile(filepath.Join(toolsDir, "lint"), []byte("#!/bin/sh\n: v2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	afterTool := envFor("A=1")
	if afterTool == base {
		t.Fatal("PATH tool edit did not alter CheckEnvironment")
	}
	if err := os.WriteFile(script, []byte("exit 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if envFor("A=1") == afterTool {
		t.Fatal("command file edit did not alter CheckEnvironment")
	}

	home := t.TempDir()
	root := t.TempDir()
	linkParent := t.TempDir()
	linkRoot := filepath.Join(linkParent, "link")
	if err := os.Symlink(root, linkRoot); err != nil {
		t.Fatal(err)
	}
	envHash := envFor("A=1")
	HostCheckLedgerWrite(home, root, CheckLedgerRecord{
		Name:        check.Name,
		Command:     check.Run,
		Tree:        "tree-1",
		Environment: envHash,
		Output:      "ok\n",
		Snapshot:    "snap-1",
	})
	got, ok := HostCheckLedgerFind(home, linkRoot, check, "tree-1", envHash, "snap-1")
	if !ok || got.Output != "ok\n" {
		t.Fatalf("symlink lookup failed: ok=%v got=%+v", ok, got)
	}
	if _, ok := HostCheckLedgerFind(home, root, check, "tree-2", envHash, "snap-1"); ok {
		t.Fatal("different tree hit ledger")
	}
	if _, ok := HostCheckLedgerFind(home, root, project.Check{Name: check.Name, Run: check.Run + " x"}, "tree-1", envHash, "snap-1"); ok {
		t.Fatal("different command hit ledger")
	}
	if _, ok := HostCheckLedgerFind(home, root, check, "tree-1", envHash+"x", "snap-1"); ok {
		t.Fatal("different environment hit ledger")
	}
	if _, ok := HostCheckLedgerFind(home, root, check, "tree-1", envHash, "snap-2"); ok {
		t.Fatal("different snapshot hit ledger")
	}
	path := HostCheckLedgerPath(home, root, got.Key)
	if !strings.Contains(path, filepath.Join(".cache", "kogen", "check-ledger")) {
		t.Fatalf("unexpected ledger path: %s", path)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if HostCheckLedgerPath(home, ".", got.Key) != HostCheckLedgerPath(home, cwd, got.Key) {
		t.Fatalf("relative checkout path differed from abs path: %s vs %s", HostCheckLedgerPath(home, ".", got.Key), HostCheckLedgerPath(home, cwd, got.Key))
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := HostCheckLedgerFind(home, root, check, "tree-1", envHash, "snap-1"); ok {
		t.Fatal("corrupt file hit ledger")
	}
}

func TestHostCheckLedgerConcurrentWritesAndPruning(t *testing.T) {
	oldEntries, oldBytes, oldAge := hostCheckLedgerMaxEntries, hostCheckLedgerMaxBytes, hostCheckLedgerTmpAge
	t.Cleanup(func() {
		hostCheckLedgerMaxEntries, hostCheckLedgerMaxBytes, hostCheckLedgerTmpAge = oldEntries, oldBytes, oldAge
	})
	hostCheckLedgerMaxEntries = 64
	hostCheckLedgerMaxBytes = 1024 * 1024
	hostCheckLedgerTmpAge = time.Second

	home := t.TempDir()
	root := t.TempDir()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := range 4 {
				c := project.Check{Name: fmt.Sprintf("c-%d", j), Run: "true"}
				HostCheckLedgerWrite(home, root, CheckLedgerRecord{
					Name:        c.Name,
					Command:     c.Run,
					Tree:        fmt.Sprintf("tree-%d", i),
					Environment: "env-1",
					Output:      "ok",
					Snapshot:    "snap-1",
				})
			}
		}(i)
	}
	wg.Wait()
	for i := range 8 {
		c := project.Check{Name: "c-0", Run: "true"}
		if _, ok := HostCheckLedgerFind(home, root, c, fmt.Sprintf("tree-%d", i), "env-1", "snap-1"); !ok {
			t.Fatalf("missing concurrent entry for tree-%d", i)
		}
	}

	hostCheckLedgerMaxEntries = 3
	for i := range 5 {
		c := project.Check{Name: fmt.Sprintf("prune-%d", i), Run: "true"}
		HostCheckLedgerWrite(home, root, CheckLedgerRecord{
			Name:        c.Name,
			Command:     c.Run,
			Tree:        "tree-p",
			Environment: "env-1",
			Output:      "ok",
			Snapshot:    "snap-1",
		})
	}
	dir := filepath.Dir(HostCheckLedgerPath(home, root, "k"))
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
	if jsonCount > 3 {
		t.Fatalf("jsonCount = %d, want <= 3", jsonCount)
	}

	stale := filepath.Join(dir, ".tmp-stale-test")
	if err := os.WriteFile(stale, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(stale, oldTime, oldTime)
	hostCheckLedgerMaxEntries = 64
	hostCheckLedgerMaxBytes = 500
	for i := range 6 {
		c := project.Check{Name: fmt.Sprintf("bytes-%d", i), Run: "true"}
		HostCheckLedgerWrite(home, root, CheckLedgerRecord{
			Name:        c.Name,
			Command:     c.Run,
			Tree:        "tree-b",
			Environment: "env-1",
			Output:      strings.Repeat("x", 160),
			Snapshot:    "snap-1",
		})
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale temp file survived pruning: err=%v", err)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var totalBytes int64
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			info, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			totalBytes += info.Size()
		}
	}
	if totalBytes > 500 {
		t.Fatalf("totalBytes = %d, want <= 500", totalBytes)
	}
}

func TestIndependentGoIncludesGofmt(t *testing.T) {
	t.Parallel()
	s := sys.NewWith(nil, ".")
	for _, cmd := range []string{`test -z "$(gofmt -l .)"`, "go build ./...", "go vet ./...", "GOFLAGS=-trimpath go build ./...", "GOFLAGS=-trimpath go vet ./..."} {
		if !IndependentGo(cmd, s) || !IndependentGo(cmd, nil) {
			t.Fatalf("expected IndependentGo(%q) = true (including nil session)", cmd)
		}
	}
	for _, cmd := range []string{"go test ./...", "sh spec/check.sh", "mix test"} {
		if IndependentGo(cmd, s) {
			t.Fatalf("expected IndependentGo(%q) = false", cmd)
		}
	}
}
