package verify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

// Input is everything one verification pass needs.
type Input struct {
	PreviousRed        []string
	Dependencies       map[string][]string
	Root               string              // the user's checkout
	Repo               *git.Repo           // Git at Root; nil: git.New(Root, session env)
	Config             *project.Config     // the project's commands
	Intent             *project.Intent     // the Intent being built; its Model is the model to check
	MaintainedModels   []project.ModelSpec // explicitly supplied maintained models
	AcceptanceSuite    *AcceptanceSuite
	MaintainedFeatures []string // explicitly supplied repository-relative feature paths
	Start              string   // the HEAD the Build started from
	Excluded           []string // other uncommitted Intents' folders, left out of the candidate
	N                  int      // the pass number
	RunDir             string   // the run's evidence folder: acceptance-N.ndjson goes there
	Tools              Tools
	Log                Logger
	Evidence           Evidence
	// Stage, when set, makes the pass a scoped stage gate: the setup commands, then only the
	// stage's checks (named stage-<id>-<n>). Acceptance, models, maintained features and the project's checks
	// are not part of it, so such a pass is never whole-Intent proof.
	Stage *Stage
	// Scenarioless, when set on a whole pass (Stage == nil), skips the Intent acceptance
	// command and AcceptanceSuite coverage, recording acceptance as passed with zero
	// scenarios and setting Pass.Scenarioless.
	Scenarioless bool
	// MaintainedSpecs names the maintained specifications and the implementation they
	// describe; the pass then records which of them the candidate changed. Scoped stage
	// passes ignore it.
	MaintainedSpecs *MaintainedSpecs
	// Intact is the baseline guard (VER-8): it returns the refusal when the approved baseline
	// changed. It runs after each fixer and after the pass's commands.
	Intact func() error

	AllowedProtected []project.ProtectedEdit
}

// Stage is the gate of one milestone of a staged Build.
type Stage struct {
	ID     string
	Checks []string
}

func (in Input) repo(s *sys.Session) *git.Repo {
	if in.Repo != nil {
		return in.Repo
	}
	return git.New(in.Root, s.Env)
}

func (in Input) intact() error {
	if in.Intact == nil {
		return nil
	}
	return in.Intact()
}

func (in Input) model() *project.ModelSpec {
	if in.Intent == nil || in.Intent.Model == nil || in.Intent.Model.None {
		return nil
	}
	return in.Intent.Model
}

func (in Input) acceptanceRun() string {
	if in.Config.Acceptance == nil {
		return ""
	}
	return in.Config.Acceptance.Run
}

// Run is a builder round's end (VER-6): the fixers once in the checkout, then a pass.
func Run(ctx context.Context, s *sys.Session, in Input) (Pass, error) {
	if err := Fix(ctx, s, in); err != nil {
		return Pass{}, err
	}
	return Verify(ctx, s, in)
}

// Fix runs `commands.fix` once, in order, in the checkout, checking the baseline after each.
func Fix(ctx context.Context, s *sys.Session, in Input) error {
	for i, cmd := range in.Config.Fix {
		name := fmt.Sprintf("fix-%d", i+1)
		logEvent(in.Log, map[string]any{"event": "command", "name": name, "command": attemptFrom(ctx).Redact(cmd)})
		timed, timing := timedContext(ctx)
		r, err := runStep(timed, s, in.Tools, name, in.Log, cmd, in.Root, nil)
		if timing.started {
			logEvent(in.Log, map[string]any{"event": "command_result", "name": name, "status": r.Status, "output": Cap(r.Output), "wall_ms": timing.wallMS})
		}
		if err != nil {
			return err
		}
		if err := in.intact(); err != nil {
			return err
		}
	}
	return nil
}

type item struct {
	name          string
	kind          string // setup, acceptance, model, check
	command       string
	report        string
	parallelGroup string // opt-in from the validated project check
}

// Terminal causes of an aborted pass, as logged by the pass_aborted event.
const (
	causeRunner    = "runner_error"
	causeBaseline  = "baseline_changed"
	causeCancelled = "cancelled"
	causeTimeout   = "timeout"
	causeTree      = "tree_error"
	causeOther     = "other"
)

// passTrace is what Verify knows about a pass in progress, for the pass_aborted event: where
// an error came from, the item that was executing, the items that finished, and when the
// first item started.
type passTrace struct {
	origin    string
	item      string
	completed []string
	start     time.Time
	itemStart time.Time
}

// fail notes where err came from and returns it unchanged. A nil err is returned as nil.
func (t *passTrace) fail(origin string, err error) error {
	if err != nil {
		t.origin = origin
	}
	return err
}

func (t *passTrace) cause(err error) string {
	var interrupted *sys.Interrupted
	var timeout *stepTimeout
	switch {
	case errors.Is(err, context.Canceled), errors.As(err, &interrupted):
		return causeCancelled
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout):
		return causeTimeout
	case t.origin == "":
		return causeOther
	}
	return t.origin
}

// Verify runs one pass over the current candidate. A pass that returns an error ends with one
// pass_aborted event, so a reader of the log can tell a dead pass from a running one.
func Verify(ctx context.Context, s *sys.Session, in Input) (Pass, error) {
	tr := &passTrace{}
	p, err := verify(ctx, s, in, tr)
	if err != nil {
		wall := int64(0)
		if !tr.start.IsZero() {
			wall = time.Since(tr.start).Milliseconds()
		}
		event := map[string]any{"event": "pass_aborted", "pass": in.N, "cause": tr.cause(err), "item": tr.item,
			"completed": nonNil(tr.completed), "checks_wall_ms": wall}
		if event["cause"] == causeTimeout {
			var limitMS, itemWallMS int64
			var timeout *stepTimeout
			if errors.As(err, &timeout) {
				if a := attemptFrom(ctx); a != nil {
					limitMS = a.timeout.Milliseconds()
				}
				if timeout.step != nil {
					itemWallMS = timeout.step.DurationMS
				} else if !tr.itemStart.IsZero() {
					itemWallMS = max(0, time.Since(tr.itemStart).Milliseconds())
				}
			} else if !tr.itemStart.IsZero() {
				itemWallMS = max(0, time.Since(tr.itemStart).Milliseconds())
				if d, ok := ctx.Deadline(); ok {
					limitMS = max(0, d.Sub(tr.itemStart).Milliseconds())
				}
			}
			event["limit_ms"] = limitMS
			event["item_wall_ms"] = itemWallMS
		}
		logEvent(in.Log, event)
	}
	return p, err
}

type passPlan struct {
	items           []item
	pulled          []string
	effective       bool
	checkDependency bool
}

func planPass(in Input, model *project.ModelSpec, scenarioless bool, reportDir string) passPlan {
	var items []item
	for i, cmd := range in.Config.Setup {
		items = append(items, item{name: fmt.Sprintf("setup-%d", i+1), kind: "setup", command: cmd})
	}
	if in.Stage != nil {
		for i, cmd := range in.Stage.Checks {
			items = append(items, item{name: fmt.Sprintf("stage-%s-%d", in.Stage.ID, i+1), kind: "check", command: cmd})
		}
	} else {
		if !scenarioless {
			items = append(items, item{name: "acceptance", kind: "acceptance"})
		}
		if model != nil {
			items = append(items, item{name: "model", kind: "model"})
		}
		for _, m := range in.MaintainedModels {
			items = append(items, item{name: m.Path, kind: "maintained"})
		}
		for _, f := range in.MaintainedFeatures {
			items = append(items, item{name: f, kind: "feature"})
		}
		for _, c := range in.Config.Checks {
			items = append(items, item{name: c.Name, kind: "check", command: c.Run, parallelGroup: c.ParallelGroup})
		}
	}

	ordinary, _ := schedule(items, nil, in.Dependencies)
	items, pulled := schedule(items, in.PreviousRed, in.Dependencies)
	effective := !slices.EqualFunc(items, ordinary, func(a, b item) bool { return a.name == b.name })
	checkNames := map[string]bool{}
	for _, it := range items {
		if it.kind == "check" {
			checkNames[it.name] = true
		}
	}
	checkDependency := false
	for name, prerequisites := range in.Dependencies {
		if checkNames[name] && slices.ContainsFunc(prerequisites, func(prerequisite string) bool { return checkNames[prerequisite] }) {
			checkDependency = true
		}
	}
	for i := range items {
		if items[i].kind == "check" {
			items[i].report = filepath.Join(reportDir, fmt.Sprintf("%d.json", i))
		}
	}
	return passPlan{items: items, pulled: pulled, effective: effective, checkDependency: checkDependency}
}

// verify runs one pass over the current candidate (VER-6, VER-7, VER-9): the exact clean
// candidate tree is materialized into a `kogen-verify-*` scratch directory with a synthetic
// Git; setup commands run in order, then acceptance, the applicable model, maintained models, maintained features in supplied
// order, and project checks with results in declaration order. A model check that already
// passed in this Build is not run again (checkModelOnce). A concurrent group stops at the first
// definitive red, retaining later work as speculative, cancelled, or not run. Files that changed in the scratch inputs or in the
// checkout while the checks ran make the pass not green. The scratch directory is removed
// whatever happens.
func verify(ctx context.Context, s *sys.Session, in Input, tr *passTrace) (Pass, error) {
	s.Progress(fmt.Sprintf("kogen: verifying (pass %d)", in.N))
	repo := in.repo(s)
	before, err := repo.Tree(in.Start, in.Excluded)
	if err != nil {
		return Pass{}, tr.fail(causeTree, err)
	}
	var report string
	if in.RunDir != "" {
		report = filepath.Join(in.RunDir, fmt.Sprintf("acceptance-%d.ndjson", in.N))
	} else {
		dir := sys.TmpPath("kogen-verify-report")
		defer os.RemoveAll(dir)
		report = filepath.Join(dir, "acceptance.ndjson")
	}
	model := in.model()
	scenarioless := in.Stage == nil && in.Scenarioless
	suite := in.AcceptanceSuite
	if scenarioless {
		suite = nil
	}

	reportDir, err := os.MkdirTemp("", "kogen-check-reports-")
	if err != nil {
		return Pass{}, tr.fail(causeOther, err)
	}
	defer os.RemoveAll(reportDir)
	executed := map[string]bool{}
	p := Pass{N: in.N, Tree: before, Clean: true, Model: ModelNotRun, NotRun: []string{}, Setup: []CommandResult{}, Checks: []CommandResult{}, dependencyReordered: len(in.Dependencies) > 0}
	if scenarioless {
		p.Scenarioless = true
		p.Acceptance = &Acceptance{
			Status:          0,
			Passed:          0,
			Failed:          0,
			Scenarios:       []ScenarioResult{},
			Problems:        []string{},
			BindingProblems: []string{},
		}
	}
	if in.Stage == nil {
		for _, m := range in.MaintainedModels {
			p.MaintainedModels = append(p.MaintainedModels, MaintainedModelResult{Path: m.Path, Result: ModelNotRun})
		}
		for _, f := range in.MaintainedFeatures {
			p.MaintainedFeatures = append(p.MaintainedFeatures, MaintainedFeatureResult{Path: f})
		}
	}
	if model == nil {
		p.Model = ModelNone
	}
	var specs *MaintainedSpecs
	if in.Stage == nil && in.MaintainedSpecs.declared() {
		specs = in.MaintainedSpecs
	}
	var checksEnd time.Time
	effective := false
	scratchMoved, red, err := func() ([]string, bool, error) {
		scratch := sys.TmpPath("kogen-verify")
		defer os.RemoveAll(scratch)
		mat, err := repo.MaterializeOnBase(in.Start, before, scratch)
		if err != nil {
			return nil, false, tr.fail(causeTree, err)
		}
		red := false
		committedIntents, err := committedIntentChanges(repo, in.Start, before, in.Intent, in.Excluded)
		if err != nil {
			return nil, false, tr.fail(causeTree, err)
		}
		if len(committedIntents) > 0 {
			p.Checks = append(p.Checks, CommandResult{Name: "committed-intents", Status: 1, Output: strings.Join(committedIntents, "\n")})
			red = true
		}
		if len(in.AllowedProtected) > 0 {
			problems := project.CheckProtectedEdits(in.Config, startFileReader(repo, in.Start), scratch, in.AllowedProtected)
			configAllowed := len(problems) == 0 && slices.ContainsFunc(in.AllowedProtected, func(edit project.ProtectedEdit) bool { return edit.Path == project.ConfigPath })
			if in.Intact == nil && in.Start != "" && in.Intent != nil {
				unallowed, err := unallowedProtectedChanges(repo, in, before, scratch)
				if err != nil {
					return nil, false, tr.fail(causeTree, err)
				}
				problems = append(problems, unallowed...)
			}
			if configAllowed {
				config, err := candidateConfig(scratch, in.Config.Models)
				if err != nil {
					return nil, false, tr.fail(causeOther, err)
				}
				in.Config = config
			}
			if len(problems) > 0 {
				p.Checks = append(p.Checks, CommandResult{Name: "protected-edit-integrity", Status: 1, Output: strings.Join(problems, "\n")})
				red = true
			}
		}
		planned := planPass(in, model, scenarioless, reportDir)
		items := planned.items
		effective = planned.effective
		if effective {
			p.PulledForward = nonNil(planned.pulled)
		}
		depsPrepared := false
		prepOpts := PrepareOptionsFromEnv(s.Env)
		if hasKnownLockfile(mat.Paths) && !prepOpts.Disabled {
			if err := seedIgnoredExcluding(in.Root, scratch, isDependencyOrBuildPath); err != nil {
				s.Progress("kogen: build outputs not reused: " + err.Error())
			}
			prep, handled := prepareVerifyDependencies(ctx, s, repo, in, scratch, mat.Paths, prepOpts)
			if handled {
				s.Progress("kogen: dependencies " + prep.Line())
				logEvent(in.Log, map[string]any{
					"event":      "dependencies",
					"status":     prep.Status(),
					"reused":     prep.Reused,
					"elapsed_ms": prep.Elapsed.Milliseconds(),
				})
				depsPrepared = true
			}
		} else if err := SeedIgnored(in.Root, scratch); err != nil {
			s.Progress("kogen: build outputs not reused: " + err.Error())
		}
		if err := os.MkdirAll(filepath.Join(scratch, ".kogen/local"), 0o755); err != nil {
			return nil, false, tr.fail(causeOther, err)
		}
		if specs != nil {
			if err := checkDeclaredExist(scratch, specs); err != nil {
				return nil, false, tr.fail(causeOther, err)
			}
			changed, err := repo.Changed(in.Start, before)
			if err != nil {
				return nil, false, tr.fail(causeTree, err)
			}
			p.SpecUpdate = classifySpecUpdate(changed, specs)
		}
		if suite != nil {
			files, err := suiteFiles(scratch, suite.Location)
			if err != nil {
				return nil, false, tr.fail(causeOther, err)
			}
			p.UncoveredAcceptance = files
			p.UncoveredAcceptanceCount = new(int)
		}
		id := snapshotIdentity(s, in.Tools, before, scratch)
		if in.Log != nil {
			logEvent(in.Log, id.event())
			in.Log = &identityLogger{inner: in.Log, identity: id}
		}
		quintTools := sync.OnceValues(func() (string, bool) { return quintToolsID(s, in.Tools, scratch) })
		for index := 0; index < len(items); index++ {
			it := items[index]
			if red {
				p.NotRun = append(p.NotRun, it.name)
				continue
			}
			if tr.start.IsZero() {
				tr.start = time.Now()
			}
			tr.item, tr.itemStart = it.name, time.Now()
			if !effective && !planned.checkDependency && in.Stage == nil && it.kind == "check" && attemptFrom(ctx) == nil {
				end := cohortEnd(items, index, s)
				if end-index > 1 {
					parallelIn := in
					parallelIn.Log = &lockedLogger{inner: in.Log}
					results, err := runCohort(ctx, s, parallelIn, scratch, items[index:end])
					checksEnd = time.Now()
					if err != nil {
						return nil, false, tr.fail(causeRunner, err)
					}
					for offset, result := range results {
						if !result.neverStarted && !result.cancelled {
							tr.completed = append(tr.completed, items[index+offset].name)
						}
						if suite != nil && !result.neverStarted {
							checkCoverage(scratch, items[index+offset].report, executed)
						}
						if !red {
							p.Checks = append(p.Checks, result.result)
							red = result.result.Status != 0
						} else if result.neverStarted {
							p.NotRun = append(p.NotRun, items[index+offset].name)
						} else if result.cancelled {
							p.Cancelled = append(p.Cancelled, result.result)
						} else {
							p.Speculative = append(p.Speculative, result.result)
						}
					}
					index = end - 1
					tr.item, tr.itemStart = "", time.Time{}
					continue
				}
			}
			if effective {
				p.ExecutionOrder = append(p.ExecutionOrder, it.name)
			}
			switch it.kind {
			case "acceptance":
				acceptanceCtx := withAcceptanceLimit(ctx, resolveAcceptanceLimit(in.Config))
				a, err := runFeature(acceptanceCtx, s, scratch, in.Tools, project.FeaturePath(in.Intent.Slug), in.acceptanceRun(), report, in.Evidence, in.Log, false, before, in.Root)
				if err != nil {
					return nil, false, tr.fail(causeRunner, err)
				}
				if suite != nil {
					acceptanceCoverage(scratch, report, executed)
				}
				p.Acceptance = &a
				tr.completed = append(tr.completed, it.name)
				red = len(a.Problems) > 0
			case "feature":
				featureIndex := slices.Index(in.MaintainedFeatures, it.name)
				featureReport := fmt.Sprintf("%s-feature-%d.ndjson", report, featureIndex+1)
				os.Remove(featureReport)
				acceptanceCtx := withAcceptanceLimit(ctx, resolveAcceptanceLimit(in.Config))
				a, err := runFeature(acceptanceCtx, s, scratch, in.Tools, it.name, in.acceptanceRun(), featureReport, in.Evidence, in.Log, true, before, in.Root)
				if err != nil {
					return nil, false, tr.fail(causeRunner, err)
				}
				if suite != nil {
					acceptanceCoverage(scratch, featureReport, executed)
				}
				p.MaintainedFeatures[featureIndex].Result = &a
				tr.completed = append(tr.completed, it.name)
				red = len(a.Problems) > 0
			case "maintained":
				maintainedIndex := slices.IndexFunc(in.MaintainedModels, func(m project.ModelSpec) bool { return m.Path == it.name })
				m, err := checkModelOnce(ctx, s, in, scratch, &in.MaintainedModels[maintainedIndex], quintTools)
				if err != nil {
					return nil, false, tr.fail(causeRunner, err)
				}
				for i, problem := range m.Problems {
					m.Problems[i] = strings.Replace(problem, "model.qnt:", it.name+":", 1)
				}
				p.MaintainedModels[maintainedIndex].Result = m
				tr.completed = append(tr.completed, it.name)
				red = m.Failed()
			case "model":
				m, err := checkModelOnce(ctx, s, in, scratch, model, quintTools)
				if err != nil {
					return nil, false, tr.fail(causeRunner, err)
				}
				p.Model = m
				tr.completed = append(tr.completed, it.name)
				red = m.Failed()
			default:
				if it.kind == "setup" && depsPrepared {
					p.Setup = append(p.Setup, CommandResult{Name: it.name, Command: it.command, Status: 0})
					tr.completed = append(tr.completed, it.name)
					continue
				}
				if it.kind == "setup" {
					s.Progress(fmt.Sprintf("kogen: running %s: %s", it.name, attemptFrom(ctx).Redact(it.command)))
					count(in.Evidence, "setup")
				}
				r, err := runLogged(ctx, s, in, scratch, it.name, it.command, it.report)
				if err != nil {
					return nil, false, tr.fail(causeRunner, err)
				}
				if it.kind == "setup" {
					p.Setup = append(p.Setup, r)
				} else {
					p.Checks = append(p.Checks, r)
					if suite != nil {
						checkCoverage(scratch, it.report, executed)
					}
				}
				red = r.Status != 0
				tr.completed = append(tr.completed, it.name)
			}
			checksEnd = time.Now()
			tr.item, tr.itemStart = "", time.Time{}
		}
		if suite != nil {
			uncovered := []string{}
			for _, path := range p.UncoveredAcceptance {
				if !executed[path] {
					uncovered = append(uncovered, path)
				}
			}
			p.UncoveredAcceptance = uncovered
			*p.UncoveredAcceptanceCount = len(uncovered)
		}
		moved, err := mat.Mutations()
		return moved, red, tr.fail(causeTree, err)
	}()
	if err != nil {
		return Pass{}, err
	}

	if err := in.intact(); err != nil {
		return Pass{}, tr.fail(causeBaseline, err)
	}
	after, err := repo.Tree(in.Start, in.Excluded)
	if err != nil {
		return Pass{}, tr.fail(causeTree, err)
	}
	changed, err := repo.Changed(before, after)
	if err != nil {
		return Pass{}, tr.fail(causeTree, err)
	}
	p.Moved = unique(slices.Concat(scratchMoved, changed))
	p.Failing = []string{}
	if p.Acceptance != nil && len(p.Acceptance.Problems) > 0 {
		p.Failing = append(p.Failing, "acceptance")
	}
	if p.Model.Failed() {
		p.Failing = append(p.Failing, "model")
	}
	for _, m := range p.MaintainedModels {
		if m.Result.Failed() {
			p.Failing = append(p.Failing, m.Path)
		}
	}
	for _, f := range p.MaintainedFeatures {
		if f.Result != nil && len(f.Result.Problems) > 0 {
			p.Failing = append(p.Failing, f.Path)
		}
	}
	for _, c := range slices.Concat(p.Setup, p.Checks) {
		if c.Status != 0 {
			p.Failing = append(p.Failing, c.Name)
		}
	}
	if suite != nil && suite.RequireFullCoverage && len(p.UncoveredAcceptance) > 0 {
		p.Failing = append(p.Failing, "uncovered acceptance: "+strings.Join(p.UncoveredAcceptance, ", "))
	}
	if specs != nil && specs.RequireUpdate && p.SpecUpdate.SpecsNotUpdated {
		p.Failing = append(p.Failing, p.SpecUpdate.Notice())
	}
	p.Green = !red && len(p.NotRun) == 0 && len(p.Failing) == 0 && len(p.Moved) == 0
	s.Progress(p.Summary())
	event := map[string]any{"event": "pass", "pass": in.N, "green": p.Green, "failing": p.Failing,
		"not_run": p.NotRun, "files_changed_while_checks_ran": p.Moved, "checks_wall_ms": int64(0)}
	if !tr.start.IsZero() {
		event["checks_wall_ms"] = checksEnd.Sub(tr.start).Milliseconds()
	}
	if effective {
		event["execution_order"] = p.ExecutionOrder
		event["pulled_forward"] = p.PulledForward
	}
	logEvent(in.Log, event)
	return p, nil
}

func unique(paths []string) []string {
	out := []string{}
	for _, p := range paths {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func committedIntentChanges(repo *git.Repo, start, before string, building *project.Intent, excluded []string) ([]string, error) {
	var paths []string
	if start != "" && before != "" {
		out, err := repo.OK("diff", "--no-renames", "--name-only", "--diff-filter=AM", "-z", start, before, "--", ".kogen/intents/")
		if err != nil {
			return nil, err
		}
		paths = append(paths, parseNulPaths(out)...)
	}
	cached, err := repo.OK("diff", "--cached", "--no-renames", "--name-only", "--diff-filter=AM", "-z", "--", ".kogen/intents/")
	if err != nil {
		return nil, err
	}
	paths = append(paths, parseNulPaths(cached)...)
	allowed := slices.Clone(excluded)
	if building != nil && building.Slug != "" {
		allowed = append(allowed, project.IntentDir(building.Slug))
	}
	paths = slices.DeleteFunc(paths, func(path string) bool {
		return slices.ContainsFunc(allowed, func(root string) bool { return path == root || strings.HasPrefix(path, root+"/") })
	})
	slices.Sort(paths)
	paths = slices.Compact(paths)
	lines := make([]string, len(paths))
	for i, path := range paths {
		lines[i] = path + ": .kogen/intents/ paths must not be committed or staged"
	}
	return lines, nil
}

func parseNulPaths(out string) []string {
	if out == "" {
		return nil
	}
	raw := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	paths := make([]string, 0, len(raw))
	for _, p := range raw {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

func runLogged(ctx context.Context, s *sys.Session, in Input, dir, name, command, report string) (CommandResult, error) {
	logEvent(in.Log, map[string]any{"event": "command", "name": name, "command": attemptFrom(ctx).Redact(command), "cwd": dir})
	var env map[string]string
	if report != "" {
		env = map[string]string{"KOGEN_CHECK_REPORT": report}
	}
	timed, timing := timedContext(ctx)
	r, err := runStep(timed, s, in.Tools, name, in.Log, command, dir, env)
	if timing.started {
		logEvent(in.Log, map[string]any{"event": "command_result", "name": name, "status": r.Status, "output": Cap(r.Output), "wall_ms": timing.wallMS})
	}
	if err != nil {
		return CommandResult{}, err
	}
	if timing.started {
		s.Progress(endLine(name, r.Status, timing.wallMS))
	}
	res := CommandResult{Name: name, Command: command, Status: r.Status, Output: r.Output}
	saveFailedCheckOutput(ctx, in, &res)
	return res, nil
}

// endLine is the progress line for a setup command or check that has ended: its outcome and
// its wall time in whole seconds, rounded half up. It holds no command text.
func endLine(name string, status int, wallMS int64) string {
	seconds := (wallMS + 500) / 1000
	if status == 0 {
		return fmt.Sprintf("kogen: %s passed (%d s)", name, seconds)
	}
	return fmt.Sprintf("kogen: %s failed, exit %d (%d s)", name, status, seconds)
}

// RunAcceptance runs the acceptance command in root on the Intent's feature with
// KOGEN_ACCEPTANCE_FEATURES (the feature path relative to root), KOGEN_ACCEPTANCE_REPORT
// (report), KOGEN_CAPTURE_DIR (a fresh empty directory outside root) and
// KOGEN_ACCEPTANCE_RUN (a fresh random value for this run), then accounts for its
// Cucumber Messages report (VER-3, VER-4) and collects any screen captures. Like every step
// it is swept by runStepAs: however the command ends, every process it started that carries
// the run's value or holds its marker descriptor, with their descendants, is stopped before
// the step_sweep event, which comes before command_result. On Linux a per-run subreaper also
// stops descendants that carry neither marker.
func RunAcceptance(ctx context.Context, s *sys.Session, root string, tools Tools, slug, command, report string, ev Evidence, log Logger) (Acceptance, error) {
	return runFeature(ctx, s, root, tools, project.FeaturePath(slug), command, report, ev, log, false, "", "")
}

func resolveAcceptanceLimit(cfg *project.Config) acceptanceLimit {
	if cfg == nil || cfg.Acceptance == nil || !cfg.Acceptance.TimeoutExplicit {
		return acceptanceLimit{timeout: buildAcceptanceDeadline}
	}
	return acceptanceLimit{timeout: cfg.Acceptance.Timeout, explicit: true}
}

func runFeature(ctx context.Context, s *sys.Session, root string, tools Tools, feature, command, report string, ev Evidence, log Logger, maintained bool, tree, checkoutRoot string) (Acceptance, error) {
	count(ev, "acceptance")
	text, err := os.ReadFile(filepath.Join(root, feature))
	if err != nil {
		if maintained {
			return Acceptance{Status: 1, Scenarios: []ScenarioResult{}, Problems: []string{err.Error()}, BindingProblems: []string{}}, nil
		}
		return Acceptance{}, err
	}
	expected, err := project.ParseGherkin(string(text))
	if err != nil {
		if maintained {
			return Acceptance{Status: 1, Scenarios: []ScenarioResult{}, Problems: []string{fmt.Sprintf("%s: %v", feature, err)}, BindingProblems: []string{}}, nil
		}
		return Acceptance{}, fmt.Errorf("%s: %w", feature, err)
	}
	os.Remove(report)
	if err := os.MkdirAll(filepath.Dir(report), 0o755); err != nil {
		if maintained {
			return Acceptance{Status: 1, Scenarios: []ScenarioResult{}, Problems: []string{err.Error()}, BindingProblems: []string{}}, nil
		}
		return Acceptance{}, err
	}
	captureDir, err := os.MkdirTemp(captureBaseDir(report, root, checkoutRoot), "kogen-capture-")
	if err != nil {
		if maintained {
			return Acceptance{Status: 1, Scenarios: []ScenarioResult{}, Problems: []string{err.Error()}, BindingProblems: []string{}}, nil
		}
		return Acceptance{}, err
	}
	defer os.RemoveAll(captureDir)
	logEvent(log, map[string]any{"event": "command", "name": "acceptance", "command": attemptFrom(ctx).Redact(command)})
	timed, timing := timedContext(withStep(ctx, "acceptance", "acceptance"))
	r, reportStopped, err := runStepAs(timed, s, tools, "acceptance", log, command, root, map[string]string{
		"KOGEN_ACCEPTANCE_FEATURES": feature,
		"KOGEN_ACCEPTANCE_REPORT":   report,
		"KOGEN_CAPTURE_DIR":         captureDir,
	}, acceptanceMarker)
	if timing.started {
		logEvent(log, map[string]any{"event": "command_result", "name": "acceptance", "status": r.Status, "output": Cap(r.Output), "wall_ms": timing.wallMS,
			"scenarios_ms": scenariosMS(root, report)})
	}
	if err != nil {
		var timeout *stepTimeout
		if errors.As(err, &timeout) {
			times, failure, _ := readStoppedReport(report, timeout.step.EndedAt)
			timeout.stepTimes = times
			timeout.firstFailure = Diagnostic(attemptFrom(ctx).Redact(failure))
		}
		return Acceptance{}, err
	}
	if r.TimedOut {
		acc := timedOutAcceptance(report, r, timing.wallMS, time.Now().UTC().Format(time.RFC3339Nano), attemptFrom(ctx), acceptanceLimitFrom(ctx))
		captures, capErr := collectCaptures(captureDir, filepath.Dir(report), tree)
		if capErr != nil {
			return Acceptance{}, capErr
		}
		acc.Captures = captures
		return acc, nil
	}
	acc := accountRun(root, feature, expected, report, r.Status, r.Output, attemptFrom(ctx))
	if reportStopped {
		acc.Problems = append([]string{acceptanceLeftAlive}, acc.Problems...)
		if acc.Status == 0 {
			acc.Status = 1
		}
		attemptFrom(ctx).markLastFailed(r.Output)
	}
	captures, err := collectCaptures(captureDir, filepath.Dir(report), tree)
	if err != nil {
		if maintained {
			acc.Problems = append(acc.Problems, err.Error())
			if acc.Status == 0 {
				acc.Status = 1
			}
			return acc, nil
		}
		return Acceptance{}, err
	}
	acc.Captures = captures
	return acc, nil
}

// scenariosMS lists the report's scenarios in report order with their status and run time.
func scenariosMS(root, report string) []map[string]any {
	out := []map[string]any{}
	cases, _, _ := readReport(root, report)
	slices.SortStableFunc(cases, func(a, b reportCase) int { return a.seq - b.seq })
	for _, c := range cases {
		var ms any
		if c.ms != nil {
			ms = *c.ms
		}
		out = append(out, map[string]any{"name": c.name, "status": c.status, "ms": ms})
	}
	return out
}

func timedOutAcceptance(report string, r sys.Result, wallMS int64, endedAt string, attempt *Attempt, lim acceptanceLimit) Acceptance {
	status := r.Status
	if status == 0 {
		status = 1
	}
	times, failure, lastScenario := readStoppedReport(report, endedAt)
	var headline string
	if lim.explicit {
		headline = fmt.Sprintf("acceptance timed out after %s (limit %s, from acceptance.timeout) and was stopped with its process group", fmtSeconds(wallMS), lim.timeout)
	} else {
		headline = fmt.Sprintf("acceptance timed out after %s (limit %s, the default; set acceptance.timeout in .kogen/project.yaml to raise it, or none to remove it) and was stopped with its process group", fmtSeconds(wallMS), lim.timeout)
	}
	lines := []string{headline}
	if lastScenario != "" {
		lines = append(lines, "Last started scenario: "+attempt.Redact(lastScenario))
	}
	if failure != "" {
		lines = append(lines, "First failure recorded before the timeout:")
		lines = append(lines, strings.Split(Diagnostic(attempt.Redact(failure)), "\n")...)
	}
	if len(times) > 0 {
		lines = append(lines, stepTimeLines(times)...)
	}
	if out := strings.TrimSpace(r.Output); out != "" {
		lines = append(lines, "Its output before it was stopped (stdout and stderr, secrets masked):")
		lines = append(lines, strings.Split(Diagnostic(out), "\n")...)
	} else {
		lines = append(lines, "It wrote no output before it was stopped.")
	}
	return Acceptance{
		Status:          status,
		Output:          r.Output,
		Scenarios:       []ScenarioResult{},
		Problems:        []string{strings.Join(lines, "\n")},
		BindingProblems: []string{},
	}
}
