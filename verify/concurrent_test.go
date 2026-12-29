package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-loop/sys"

	"github.com/KogenAI/kogen-coordinator/project"
)

func TestIndependentGoCommands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		command, flags string
		want           bool
	}{
		{`test -z "$(gofmt -l .)"`, "", true},
		{"go build ./...", "", true}, {"go vet ./...", "-trimpath", true},
		{"GOFLAGS=-trimpath go build ./...", "-toolexec=bad", true},
		{"GOFLAGS=-trimpath go vet ./...", "", true},
		{"go build ./...", "-toolexec=bad", false}, {"go vet ./...", "-mod=mod", false},
		{"echo go build ./...", "", false}, {"go test ./...", "", false},
	} {
		s := sys.NewWith([]string{"GOFLAGS=" + tc.flags}, ".")
		if got := IndependentGo(tc.command, s); got != tc.want {
			t.Errorf("%q GOFLAGS=%q: got %v", tc.command, tc.flags, got)
		}
	}
}

func TestSpeculativeRecordRoundTrip(t *testing.T) {
	t.Parallel()
	p := Pass{N: 1, Model: ModelNone, Speculative: []CommandResult{{Name: "vet", Command: "go vet ./...", Output: "completed\n"}}, Cancelled: []CommandResult{{Name: "later", Command: "go build ./...", Status: -1, Output: "partial\n"}}}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var got Pass
	if err = json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Speculative, got.Speculative) || !reflect.DeepEqual(p.Cancelled, got.Cancelled) {
		t.Fatalf("round trip: %s", b)
	}
	for _, text := range []string{"Speculative results", "completed", "Cancelled work", "partial"} {
		if !strings.Contains(got.Feedback("", ""), text) {
			t.Fatalf("missing %q", text)
		}
	}
}

func TestOwnedWatchDoesNotFollowOtherLiveSession(t *testing.T) {
	shortenGrace(t, 50*time.Millisecond)
	dir := t.TempDir()
	ended := sys.NewWith(testEnv(), dir)
	live := sys.NewWith(testEnv(), dir)
	if _, err := ended.Run("true", dir, sys.Options{}); err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(dir, "ready")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = live.RunContext(ctx, "echo ready > "+shellQuote(ready)+"; exec sleep 30", dir, sys.Options{})
	}()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.After(3 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("live command did not start")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	_, err := awaitResult(ended, nil, "ended", "true", nil, make(chan outcome))
	e, ok := sys.AsError(err)
	if !ok || e.Reason != "command_no_progress" {
		t.Fatalf("watch error: %v", err)
	}
	select {
	case <-done:
		t.Fatal("unrelated live command was stopped")
	default:
	}
}

type vetRecorded struct{ dir string }

func (l vetRecorded) Log(e map[string]any) {
	if e["event"] == "command_result" && e["name"] == "vet" {
		_ = os.WriteFile(filepath.Join(l.dir, "recorded"), []byte("yes"), 0600)
	}
}

func TestSuccessfulSpeculationRetained(t *testing.T) {
	// Keep the process handshake's deadline independent of other parallel tests' load.
	// Verify still runs build and vet concurrently inside this test.
	p := newProj(t)
	aux := t.TempDir()
	bin := filepath.Join(aux, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif test \"$1\" = version; then echo go; exit 0; fi\nif test \"$1\" = vet; then echo success; exit 0; fi\ni=0; while ! test -f " + shellQuote(filepath.Join(aux, "recorded")) + "; do i=$((i+1)); test $i -lt 200 || exit 90; sleep .01; done\necho failure; exit 17\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	p.Env = append(p.Env, "PATH="+bin+":"+os.Getenv("PATH"))
	p.Config.Checks = []project.Check{{Name: "build", Run: "go build ./..."}, {Name: "vet", Run: "go vet ./..."}, {Name: "tail", Run: "true"}}
	s := sys.NewWith(p.Env, p.Root)
	in := p.input(1)
	in.Log = vetRecorded{aux}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pass, err := Verify(ctx, s, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(pass.Checks) != 1 || pass.Checks[0].Name != "build" || pass.Checks[0].Status != 17 || len(pass.Speculative) != 1 || pass.Speculative[0].Name != "vet" || pass.Speculative[0].Output != "success\n" || len(pass.NotRun) != 1 || pass.NotRun[0] != "tail" {
		t.Fatalf("pass: %+v", pass)
	}
}

func TestCohortCancellationAtLaunch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	parent := sys.NewWith(testEnv(), dir)
	stop := make(chan struct{})
	close(stop)
	result := runCohortCheck(context.Background(), stop, parent, Input{}, dir, item{name: "vet", command: "echo partial; exec sleep 30"})
	if result.err != nil {
		t.Fatal(result.err)
	}
	if !result.neverStarted && (!result.cancelled || result.result.Status != -1) {
		t.Fatalf("launch cancellation: %+v", result)
	}
}

func TestCohortCheckRedactsOutputInResultAndLog(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	parent := sys.NewWith(testEnv(), dir)
	log := &memLog{}
	cmd := "echo password=abc12345; exit 1"
	result := runCohortCheck(context.Background(), make(chan struct{}), parent, Input{Log: log}, dir, item{name: "lint", command: cmd})
	if result.err != nil {
		t.Fatal(result.err)
	}
	eq(t, "output", result.result.Output, "password=[REDACTED]\n")
	eq(t, "command", result.result.Command, cmd)
	events := log.named("command_result")
	eq(t, "events", len(events), 1)
	eq(t, "event output", events[0]["output"], any("password=[REDACTED]\n"))
}

func TestCohortCallerInterruptJoins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	parent := sys.NewWith(testEnv(), dir)
	ready := filepath.Join(dir, "ready")
	answer := make(chan cohortResult, 1)
	go func() {
		answer <- runCohortCheck(context.Background(), make(chan struct{}), parent, Input{}, dir, item{name: "vet", command: "echo ready > " + shellQuote(ready) + "; exec sleep 30"})
	}()
	deadline := time.After(3 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("command did not start")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	parent.Interrupt("SIGINT")
	select {
	case result := <-answer:
		var interrupted *sys.Interrupted
		if !errors.As(result.err, &interrupted) || interrupted.Signal != "SIGINT" {
			t.Fatalf("interrupt: %+v", result)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("interrupt did not join")
	}
}

func TestCustomChecksAndOverridesKeepHandoffs(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"names", "override"} {
		t.Run(mode, func(t *testing.T) {
			p := newProj(t)
			if mode == "names" {
				p.Config.Checks = []project.Check{{Name: "compile", Run: "mkdir -p build; echo payload > build/value"}, {Name: "vet", Run: "cat build/value"}}
			} else {
				bin := t.TempDir()
				script := "#!/bin/sh\nif test \"$1\" = build; then mkdir -p build; echo payload > build/value; else cat build/value; fi\n"
				if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
				p.Env = append(p.Env, "PATH="+bin+":"+os.Getenv("PATH"), "GOFLAGS=-toolexec=not-standard")
				p.Config.Checks = []project.Check{{Name: "compile", Run: "go build ./..."}, {Name: "vet", Run: "go vet ./..."}}
			}
			s := sys.NewWith(p.Env, p.Root)
			pass, err := Verify(context.Background(), s, p.input(1))
			if err != nil {
				t.Fatal(err)
			}
			if !pass.Green || len(pass.Checks) != 2 || pass.Checks[1].Output != "payload\n" {
				t.Fatalf("handoff: %+v", pass)
			}
		})
	}
}

func dependencyCohortPass(t *testing.T, deps map[string][]string, polls int) Pass {
	t.Helper()
	p := newProj(t)
	aux := t.TempDir()
	bin := filepath.Join(aux, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	vetStarted := shellQuote(filepath.Join(aux, "vet-started"))
	script := "#!/bin/sh\nif test \"$1\" = vet; then touch " + vetStarted + "; exit 0; fi\ni=0; while ! test -f " + vetStarted + "; do i=$((i+1)); test $i -lt " + strconv.Itoa(polls) + " || exit 90; sleep .01; done\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	p.Env = append(p.Env, "PATH="+bin+":"+os.Getenv("PATH"))
	p.Config.Checks = []project.Check{{Name: "build", Run: "go build ./..."}, {Name: "vet", Run: "go vet ./..."}}
	in := p.input(1)
	in.Dependencies = deps
	// The fake go polls with sleep, which can take far longer than 10ms on a loaded or slow host.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pass, err := Verify(ctx, sys.NewWith(p.Env, p.Root), in)
	if err != nil {
		t.Fatal(err)
	}
	return pass
}

func TestDependenciesJoiningNoChecksKeepCohortConcurrent(t *testing.T) {
	t.Parallel()
	for _, deps := range []map[string][]string{nil, {"vet": {"acceptance"}}, {"vet": {"unknown"}}} {
		t.Run(fmt.Sprint(deps), func(t *testing.T) {
			t.Parallel()
			pass := dependencyCohortPass(t, deps, 200)
			if !pass.Green || len(pass.Checks) != 2 || len(pass.NotRun) != 0 || len(pass.Speculative) != 0 {
				t.Fatalf("dependencies %v: %+v", deps, pass)
			}
		})
	}
}

func TestDependencyBetweenChecksKeepsThemSequential(t *testing.T) {
	t.Parallel()
	// vet never starts while build runs, so build only needs a brief poll before giving up with 90.
	pass := dependencyCohortPass(t, map[string][]string{"vet": {"build"}}, 3)
	if pass.Green || len(pass.Checks) != 1 || pass.Checks[0].Name != "build" || pass.Checks[0].Status != 90 || !reflect.DeepEqual(pass.NotRun, []string{"vet"}) || len(pass.Speculative) != 0 {
		t.Fatalf("pass: %+v", pass)
	}
}

func cohortProgress(t *testing.T, items []item) (string, []map[string]any) {
	t.Helper()
	dir := t.TempDir()
	parent := sys.NewWith(testEnv(), dir)
	var buf strings.Builder
	parent.Stderr = &buf
	log := &memLog{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := runCohort(ctx, parent, Input{Log: log}, dir, items); err != nil {
		t.Fatal(err)
	}
	return buf.String(), log.named("command_result")
}

func TestCohortMembersWriteEndedLines(t *testing.T) {
	t.Parallel()
	out, events := cohortProgress(t, []item{{name: "ca", command: "true"}, {name: "cb", command: "exit 3"}})
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	eq(t, "line count", len(lines), 2)
	want := map[string]string{}
	for _, e := range events {
		name, status, ms := e["name"].(string), e["status"].(int), int64(e["wall_ms"].(int64))
		want[name] = endLine(name, status, ms)
	}
	eq(t, "events", len(want), 2)
	for _, l := range lines {
		found := false
		for _, w := range want {
			found = found || l == w
		}
		if !found {
			t.Errorf("line %q not from an event; want one of %v", l, want)
		}
	}
	if !strings.Contains(out, "kogen: ca passed (") || !strings.Contains(out, "kogen: cb failed, exit 3 (") {
		t.Fatalf("lines: %q", out)
	}
}

func TestCohortLinesFollowFinishOrder(t *testing.T) {
	t.Parallel()
	out, _ := cohortProgress(t, []item{{name: "slow", command: "sleep 1.6"}, {name: "quick", command: "true"}})
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	eq(t, "line count", len(lines), 2)
	var secs int
	if !strings.HasPrefix(lines[0], "kogen: quick passed (") {
		t.Fatalf("lines: %q", out)
	}
	if _, err := fmt.Sscanf(lines[1], "kogen: slow passed (%d s)", &secs); err != nil || secs < 2 {
		t.Fatalf("lines: %q", out)
	}
}

func TestCohortCancelledMemberWritesNoLine(t *testing.T) {
	t.Parallel()
	out, _ := cohortProgress(t, []item{{name: "first", command: "exit 3"}, {name: "second", command: "exec sleep 30"}})
	if !strings.HasPrefix(out, "kogen: first failed, exit 3 (") || strings.Contains(out, "second") || strings.Count(out, "\n") != 1 {
		t.Fatalf("lines: %q", out)
	}
}

func TestCohortRefusedMemberWritesNoLine(t *testing.T) {
	t.Parallel()
	out, events := cohortProgress(t, []item{{name: "ok", command: "true"}, {name: "refused", command: "pkill nothing-here"}})
	if strings.Contains(out, "refused") || !strings.HasPrefix(out, "kogen: ok passed (") || strings.Count(out, "\n") != 1 {
		t.Fatalf("lines: %q", out)
	}
	for _, e := range events {
		if e["name"] == "refused" {
			t.Fatalf("a member that never started logged a result: %v", e)
		}
	}
}

func TestVerifyGofmtOverlapsGoBuildAndCatchesFault(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	bin := t.TempDir()
	fmtStarted := filepath.Join(p.Aux, "fmt-started")
	goStarted := filepath.Join(p.Aux, "go-started")
	gofmtScript := fmt.Sprintf("#!/bin/sh\nif grep -qx UNFORMATTED app.txt; then echo app.go; exit 0; fi\ntouch '%s'\nn=0\nwhile [ ! -f '%s' ] && [ $n -lt 200 ]; do sleep 0.02; n=$((n+1)); done\n[ -f '%s' ] || echo no-overlap\n", fmtStarted, goStarted, goStarted)
	goScript := fmt.Sprintf("#!/bin/sh\ntouch '%s'\nn=0\nwhile [ ! -f '%s' ] && [ $n -lt 200 ]; do sleep 0.02; n=$((n+1)); done\n[ -f '%s' ]\n", goStarted, fmtStarted, fmtStarted)
	if err := os.WriteFile(filepath.Join(bin, "gofmt"), []byte(gofmtScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(goScript), 0o755); err != nil {
		t.Fatal(err)
	}
	p.Env = append(p.Env, "PATH="+bin+":"+os.Getenv("PATH"))
	p.Config.Checks = []project.Check{
		{Name: "format", Run: `test -z "$(gofmt -l .)"`},
		{Name: "compile", Run: "go build ./..."},
	}
	s := sys.NewWith(p.Env, p.Root)
	pass, err := Verify(context.Background(), s, p.input(1))
	if err != nil || !pass.Green || len(pass.Checks) != 2 {
		t.Fatalf("expected overlapping gofmt+go build pass: green=%v checks=%+v err=%v", pass.Green, pass.Checks, err)
	}
	p.write("app.txt", "UNFORMATTED\n")
	passBad, err := Verify(context.Background(), s, p.input(2))
	if err != nil || passBad.Green || len(passBad.Failing) == 0 || passBad.Failing[0] != "format" {
		t.Fatalf("planted formatting fault missed: green=%v failing=%v err=%v", passBad.Green, passBad.Failing, err)
	}
}
