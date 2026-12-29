package verify

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KogenAI/kogen-loop/sys"
)

// Tools are Kogen's own Node, Quint and Cucumber, as recorded at install (INS-4, LOOP-12).
// Commands get them as KOGEN_NODE, KOGEN_QUINT and KOGEN_CUCUMBER next to the caller's
// environment. Quint always runs on this Node, never on the caller's PATH.
type Tools struct {
	Node      string // the node executable
	Quint     string // quint's cli.js
	Cucumber  string // the node_modules folder holding @cucumber/cucumber
	nodePath  string
	nodeCause string
}

// ToolsFromInstall resolves the tools recorded by an installed Kogen.
func ToolsFromInstall(installRoot string) Tools {
	path := filepath.Join(installRoot, "node-path")
	t := Tools{nodePath: path,
		Quint:    filepath.Join(installRoot, "lib/quint/node_modules/@informalsystems/quint/dist/src/cli.js"),
		Cucumber: filepath.Join(installRoot, "lib/cucumber/node_modules"),
	}
	st, err := os.Stat(path)
	switch {
	case os.IsNotExist(err):
		t.nodeCause = "node-path is missing"
	case err != nil || st.Mode().Perm()&0444 == 0:
		t.nodeCause = "node-path is unreadable"
	default:
		b, err := os.ReadFile(path)
		if err != nil {
			t.nodeCause = "node-path is unreadable"
		} else {
			t.Node = strings.TrimSpace(string(b))
			if t.Node == "" {
				t.nodeCause = "node-path is empty"
			}
		}
	}
	return t
}

// RequireInstall validates Kogen's installation before verification work.
func (t Tools) RequireInstall(model bool) error {
	cause := t.nodeCause
	if cause == "" {
		st, err := os.Stat(t.Node)
		switch {
		case err != nil:
			cause = "node target is missing"
		case !st.Mode().IsRegular():
			cause = "node target is not regular"
		case st.Mode().Perm()&0111 == 0:
			cause = "node target is not executable"
		}
	}
	if cause != "" {
		detail := cause + " at node-path " + t.nodePath
		if t.Node != "" {
			detail += " (target " + t.Node + ")"
		}
		return sys.Fail("environment", "tool_missing", detail+"; reinstall Kogen", 3)
	}
	pkg := filepath.Join(t.Cucumber, "@cucumber/cucumber")
	if st, err := os.Stat(pkg); err != nil || !st.IsDir() {
		return sys.Fail("environment", "tool_missing", fmt.Sprintf("cucumber is not available at %s; reinstall Kogen", t.Cucumber), 3)
	}
	if model && !isRegular(t.Quint) {
		return sys.Fail("environment", "tool_missing", "quint is not available at "+t.Quint+"; reinstall Kogen", 3)
	}
	return nil
}

func (t Tools) Env() map[string]string { return t.env() }

func (t Tools) env() map[string]string {
	env := map[string]string{}
	for k, v := range map[string]string{"KOGEN_NODE": t.Node, "KOGEN_QUINT": t.Quint, "KOGEN_CUCUMBER": t.Cucumber} {
		if v != "" {
			env[k] = v
		}
	}
	return env
}

// Require refuses when Node or Quint is missing (VER-5).
func (t Tools) Require() error {
	if st, err := os.Stat(t.Node); err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return sys.Fail("environment", "tool_missing", "node is not available at "+t.Node+"; reinstall Kogen", 3)
	}
	if !isRegular(t.Quint) {
		return sys.Fail("environment", "tool_missing", "quint is not available at "+t.Quint+"; reinstall Kogen", 3)
	}
	return nil
}

func isRegular(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// Logger receives the run log's events; the implementation stamps the time (`at`) and
// writes one JSON line. A nil Logger records nothing.
type Logger interface{ Log(event map[string]any) }

func logEvent(l Logger, event map[string]any) {
	if l != nil {
		l.Log(event)
	}
}

// Evidence receives the shaping evidence of native checks: how often setup, acceptance and
// Quint ran, the time spent in setup, and the probes behind declared feasibility evidence.
// The shape package implements it; a nil Evidence records nothing.
type Evidence interface {
	// Count notes one execution of "setup", "acceptance" or "quint".
	Count(kind string)
	// Timed runs fn and records its duration under phase ("setup").
	Timed(phase string, fn func() error) error
	// Probe runs one declared check, recording its result as a probe_result event.
	Probe(fn func() (ProbeResult, error)) (ProbeResult, error)
	// Record appends an event (feasibility_check).
	Record(event map[string]any)
}

func count(e Evidence, kind string) {
	if e != nil {
		e.Count(kind)
	}
}

func timed(e Evidence, phase string, fn func() error) error {
	if e == nil {
		return fn()
	}
	return e.Timed(phase, fn)
}

func probed(e Evidence, fn func() (ProbeResult, error)) (ProbeResult, error) {
	if e == nil {
		return fn()
	}
	return e.Probe(fn)
}

func record(e Evidence, event map[string]any) {
	if e != nil {
		e.Record(event)
	}
}

type commandTiming struct {
	started bool
	wallMS  int64
}

type commandTimingKey struct{}

func timedContext(ctx context.Context) (context.Context, *commandTiming) {
	t := &commandTiming{}
	return context.WithValue(ctx, commandTimingKey{}, t), t
}

type acceptanceLimit struct {
	timeout  time.Duration
	explicit bool
}

type acceptanceLimitKey struct{}

func withAcceptanceLimit(ctx context.Context, lim acceptanceLimit) context.Context {
	return context.WithValue(ctx, acceptanceLimitKey{}, lim)
}

func acceptanceLimitFrom(ctx context.Context) acceptanceLimit {
	if lim, ok := ctx.Value(acceptanceLimitKey{}).(acceptanceLimit); ok {
		return lim
	}
	return acceptanceLimit{timeout: buildAcceptanceDeadline}
}

// run runs one command with the tools' environment next to the caller's and stops when ctx
// is done. Under an Attempt (an approval check) the command is also one bounded, recorded step.
// Once it returns, every process it started is swept (see runStepAs).
func run(ctx context.Context, s *sys.Session, tools Tools, command, dir string, extra map[string]string) (sys.Result, error) {
	return runStep(ctx, s, tools, "command", nil, command, dir, extra)
}

// runStep is run for a named step. Without an approval Attempt the command is also watched
// (RunWatched): name and l are how the stop of a command that ended without a result is
// reported. The step is swept after it returns, as runStepAs says, with KOGEN_STEP_RUN as its
// marker variable.
func runStep(ctx context.Context, s *sys.Session, tools Tools, name string, l Logger, command, dir string, extra map[string]string) (sys.Result, error) {
	res, _, err := runStepAs(ctx, s, tools, name, l, command, dir, extra, stepMarker)
	return res, err
}

// runStepAs is runStep with the environment variable that marks the step: acceptanceMarker for
// the acceptance command, stepMarker for every other one. Before the command starts it creates a
// fresh value for that variable and a fresh marker file, and starts the command as
// acceptanceReaped(acceptanceScript(file, command)); it is still recorded, watched and reported
// as command. However the command ends, and before this returns, every process of the current
// user that carries the step's variable or holds the marker file open, with its descendants, is
// stopped (stopMarkedProcesses), the marker file is removed, and one step_sweep event naming
// the step is logged to l. The command's result and error are not changed by the sweep.
func runStepAs(ctx context.Context, s *sys.Session, tools Tools, name string, l Logger, command, dir string, extra map[string]string, markerVar string) (sys.Result, bool, error) {
	if err := ctx.Err(); err != nil {
		// The caller's interrupt is the error, so it exits with its signal code (LOOP-5).
		if ie := s.Err(); ie != nil {
			return sys.Result{}, false, ie
		}
		return sys.Result{}, false, err
	}
	runID, err := newAcceptanceRunID()
	if err != nil {
		return sys.Result{}, false, err
	}
	markerFile, err := newAcceptanceMarkerFile()
	if err != nil {
		return sys.Result{}, false, err
	}
	defer os.Remove(markerFile)
	env := tools.env()
	for k, v := range extra {
		env[k] = v
	}
	env[markerVar] = runID
	script := acceptanceReaped(acceptanceScript(markerFile, command))
	var res sys.Result
	var reportStopped bool
	timing, _ := ctx.Value(commandTimingKey{}).(*commandTiming)
	before := groupSet(s)
	began := time.Now()
	var watch *reportStop
	if markerVar == acceptanceMarker && extra["KOGEN_ACCEPTANCE_REPORT"] != "" {
		watch = watchReport(s, before, extra["KOGEN_ACCEPTANCE_REPORT"], l)
		defer watch.end()
	}
	if a := attemptFrom(ctx); a != nil {
		res, reportStopped, err = a.run(ctx, s, command, script, dir, env, watch)
	} else {
		opts := sys.Options{Env: env, KillGroupOnExit: true}
		if markerVar == acceptanceMarker {
			if lim := acceptanceLimitFrom(ctx); lim.timeout > 0 {
				opts.Timeout = lim.timeout
				opts.Context = ctx
			}
		}
		res, err = RunWatched(s, name, command, l, func() (sys.Result, error) {
			return s.RunContext(ctx, script, dir, opts)
		})
		res.Output = attemptFrom(ctx).Redact(res.Output)
		if err == nil && watch.end() {
			reportStopped = true
			res.Status, res.TimedOut = 0, false
		}
	}
	if timing != nil {
		timing.wallMS = time.Since(began).Milliseconds()
		for _, group := range s.Groups() {
			if !before[group] {
				timing.started = true
				break
			}
		}
	}
	if ctx.Err() != nil {
		if ie := s.Err(); ie != nil {
			res, err = sys.Result{}, ie
			reportStopped = false
		}
	}
	logSweep(l, name, markerVar, runID, markerFile)
	return res, reportStopped, err
}

func logSweep(l Logger, name, markerVar, runID, markerFile string) {
	began := time.Now()
	stopped, sweepErr := stopMarkedProcesses(markerVar, runID, markerFile)
	event := map[string]any{"event": "step_sweep", "name": name, "stopped": stopped, "ms": int(time.Since(began).Milliseconds())}
	if sweepErr != nil {
		event["error"] = Cut(sweepErr.Error())
	}
	logEvent(l, event)
}
