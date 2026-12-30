package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

// Readiness checks whether an Intent is ready to build (SHP-8): the SHP-5 rules, the model
// checks (VER-5) and a dry run of `commands.setup` and the acceptance command that must
// account for every scenario exactly once as passed or failed, all in a clean scratch
// directory of the exact candidate (clean final readiness). Complete successful evidence is
// kept in `.kogen/local/readiness/<slug>.json`, reusable while the full baseline hash, HEAD
// and candidate tree stay the same.
type Readiness struct {
	Root     string // the checkout
	Repo     *git.Repo
	Config   *project.Config
	Tools    Tools
	Log      Logger
	Evidence Evidence
	// BeforeRecord, when set, runs after the checks passed and the candidate files proved
	// unchanged, right before the evidence is recorded; its error stops the check with
	// nothing recorded (a conversation validates its private custody here).
	BeforeRecord func() error
	// Gate, when set, judges the complete checked result before anything is recorded (and before
	// BeforeRecord); its error stops the check with nothing recorded.
	Gate func(*Ready) error
	// Attempt, when set (an approval), bounds every executed command step by StepTimeout,
	// records the steps that ran and keeps private diagnostic evidence.
	Attempt *Attempt
	// BoundShapeAcceptance applies the approval acceptance command limit to Shape.
	BoundShapeAcceptance bool
	// Cache, when set, keeps the ignored build outputs of each readiness scratch tree for later
	// fresh copies of the same Intent, lockfiles and toolchain in the run (see BuildCache).
	Cache *BuildCache
}

func (r *Readiness) repo(s *sys.Session) *git.Repo {
	if r.Repo != nil {
		return r.Repo
	}
	return git.New(r.Root, s.Env)
}

// Ready is the complete checked result of one readiness check.
type Ready struct {
	Intent         *project.Intent
	Feasibility    []Obligation
	Model          *project.ModelSpec
	Scenarios      []ScenarioResult
	AcceptanceExit int
	Baseline       []string
	SHA256         string
	Head           string
	CandidateTree  string
	// StepWarnings are the unused step definitions of the Intent's own step files: a warning
	// that never refuses readiness, kept with the evidence.
	StepWarnings []StepWarning
}

// Failures reports whether any scenario failed in the dry run (accounted red).
func (r *Ready) Failures() bool {
	return slices.ContainsFunc(r.Scenarios, func(s ScenarioResult) bool { return s.Status == "failed" })
}

func readinessPath(root, slug string) string {
	return filepath.Join(root, ".kogen/local/readiness", slug+".json")
}

func isKogenLocalPath(p string) bool {
	return p == ".kogen/local" || strings.HasPrefix(p, ".kogen/local/")
}

type inputs struct {
	baseline []string
	sha      string
	head     string
	tree     string
}

func (r *Readiness) inputs(s *sys.Session, slug string) (inputs, error) {
	baseline, err := project.Baseline(r.Root, slug, r.Config)
	if err != nil {
		return inputs{}, err
	}
	repo := r.repo(s)
	head := repo.Head()
	tree, err := readinessTree(repo, head)
	if err != nil {
		return inputs{}, err
	}
	return inputs{baseline, project.Hash(r.Root, baseline), head, tree}, nil
}

func readinessTree(repo *git.Repo, head string) (string, error) {
	res, err := repo.Run("check-ignore", "-q", ".kogen/local/")
	if err != nil {
		return "", err
	}
	var excluded []string
	switch res.Status {
	case 0:
	case 1:
		excluded = []string{".kogen/local"}
	default:
		return "", fmt.Errorf("git check-ignore failed (status %d): %s", res.Status, strings.TrimSpace(res.Stderr))
	}
	return repo.Tree(head, excluded)
}

func modelValue(m *project.ModelSpec) any {
	switch {
	case m == nil:
		return nil
	case m.None:
		return "none"
	}
	return map[string]any{"path": m.Path, "invariants": m.Invariants, "seed": m.Seed, "samples": m.Samples, "steps": m.Steps}
}

func modelOutcome(m *project.ModelSpec) string {
	if m != nil && m.None {
		return "not_applicable"
	}
	return "passed"
}

// Cached loads complete successful evidence for the current full baseline, HEAD and
// candidate tree, or returns nil: anything missing, malformed, mismatching or stale
// is a normal miss.
func (r *Readiness) Cached(s *sys.Session, slug string) *Ready {
	in, err := r.inputs(s, slug)
	if err != nil {
		return nil
	}
	text, err := os.ReadFile(readinessPath(r.Root, slug))
	if err != nil {
		return nil
	}
	d := json.NewDecoder(strings.NewReader(string(text)))
	d.UseNumber()
	var rec map[string]any
	if d.Decode(&rec) != nil || rec == nil {
		return nil
	}
	exit, ok := intValue(rec["acceptance_exit"])
	if v, isInt := intValue(rec["version"]); !isInt || v != 5 || rec["outcome"] != "ready" || !ok {
		return nil
	}
	if rec["sha256"] != in.sha || rec["head"] != in.head || rec["candidate_tree"] != in.tree || !jsonEqual(rec["baseline"], nonNil(in.baseline)) {
		return nil
	}
	intent, expected, err := project.CheckIntent(r.Root, slug, nil)
	if err != nil {
		return nil
	}
	if rec["title"] != intent.Title || !Valid(r.Root, intent, rec["feasibility"]) ||
		!jsonEqual(rec["model"], modelValue(intent.Model)) || rec["model_outcome"] != modelOutcome(intent.Model) {
		return nil
	}
	recorded, ok := rec["scenarios"].([]any)
	if !ok || len(recorded) != len(expected) {
		return nil
	}
	if _, present := rec["step_warnings"]; !present {
		return nil // older records did not perform step analysis
	}
	warnings, valid := cachedStepWarnings(rec["step_warnings"])
	if !valid {
		return nil
	}
	var scenarios []ScenarioResult
	anyFailed := false
	for i, e := range expected {
		sm, ok := recorded[i].(map[string]any)
		if !ok {
			return nil
		}
		status, _ := sm["status"].(string)
		detail, hasDetail := sm["detail"]
		if status != "passed" && status != "failed" || !hasDetail {
			return nil
		}
		var detailPtr *string
		if detail != nil {
			ds, isStr := detail.(string)
			if !isStr {
				return nil
			}
			detailPtr = &ds
		}
		unexercised, valid := cachedUnexercised(sm["unexercised_steps"], e)
		if !valid {
			return nil
		}
		phase, hasPhase := sm["phase"]
		if status == "failed" {
			p, _ := phase.(string)
			if !slices.Contains([]string{"setup", "action", "assertion", "teardown"}, p) {
				return nil
			}
		} else if hasPhase {
			return nil
		}
		rest := shallowCopy(sm)
		delete(rest, "phase")
		delete(rest, "status")
		delete(rest, "detail")
		delete(rest, "unexercised_steps")
		want := generic(ScenarioRecord(e)).(map[string]any)
		delete(want, "phase")
		delete(want, "status")
		delete(want, "detail")
		delete(want, "unexercised_steps")
		if !jsonEqual(rest, want) {
			return nil
		}
		anyFailed = anyFailed || status == "failed"
		result := withResult(e, status, detailPtr)
		result.Phase, _ = phase.(string)
		result.UnexercisedSteps = unexercised
		scenarios = append(scenarios, result)
	}
	if !anyFailed && exit != 0 {
		return nil
	}
	var proof []Obligation
	if rec["feasibility"] != nil {
		if json.Unmarshal([]byte(encode(rec["feasibility"])), &proof) != nil {
			return nil
		}
	}
	return &Ready{Intent: intent, Feasibility: proof, Model: intent.Model, Scenarios: scenarios, AcceptanceExit: exit,
		Baseline: in.baseline, SHA256: in.sha, Head: in.head, CandidateTree: in.tree, StepWarnings: warnings}
}

// cachedStepWarnings reads the retained step warnings of a record.
func cachedStepWarnings(v any) ([]StepWarning, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	var out []StepWarning
	for _, e := range list {
		m, ok := e.(map[string]any)
		pattern, p := m["pattern"].(string)
		file, f := m["file"].(string)
		detail, d := m["detail"].(string)
		if !ok || !p || !f || !d || len(m) != 3 {
			return nil, false
		}
		out = append(out, StepWarning{Pattern: pattern, File: file, Detail: detail})
	}
	return out, true
}

func intValue(v any) (int, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return int(i), err == nil
}

// Current reports whether the complete checked baseline, HEAD and candidate tree, and the
// feasibility proof, still identify this readiness result.
func (r *Readiness) Current(s *sys.Session, slug string, ready *Ready) bool {
	return ready != nil && len(r.changedInputs(s, slug, ready)) == 0
}

func (r *Readiness) changedInputs(s *sys.Session, slug string, ready *Ready) []string {
	if ready == nil {
		return nil
	}
	in, err := r.inputs(s, slug)
	if err != nil {
		return []string{"unreadable inputs"}
	}
	var changed []string
	if !slices.Equal(in.baseline, ready.Baseline) {
		changed = append(changed, "baseline files")
	}
	if in.sha != ready.SHA256 {
		changed = append(changed, "baseline contents")
	}
	if in.head != ready.Head {
		changed = append(changed, "HEAD")
	}
	if in.tree != ready.CandidateTree {
		changed = append(changed, "candidate tree")
	}
	if !Valid(r.Root, ready.Intent, ready.Feasibility) {
		changed = append(changed, "feasibility evidence")
	}
	return changed
}

func changedLines(changed []string) []string {
	if len(changed) == 0 {
		return nil
	}
	return []string{
		"changed: " + strings.Join(changed, ", "),
		"next: stop whatever changed the checkout while Kogen was checking, then rerun the command that was refused",
	}
}

// RecordPass publishes the original successful evidence only when the complete checked
// inputs still match, before and after writing it; then it refreshes the package facts.
func (r *Readiness) RecordPass(s *sys.Session, slug string, ready *Ready) error {
	if changed := r.changedInputs(s, slug, ready); ready == nil || len(changed) > 0 {
		e := sys.Fail("intent", "not_ready", "the Intent is not ready to build", 1)
		e.Lines = append([]string{"readiness inputs changed during checking or publication"}, changedLines(changed)...)
		return e
	}
	path := readinessPath(r.Root, slug)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	rec := map[string]any{
		"version":         5,
		"candidate_tree":  ready.CandidateTree,
		"outcome":         "ready",
		"sha256":          ready.SHA256,
		"head":            ready.Head,
		"baseline":        nonNil(ready.Baseline),
		"title":           ready.Intent.Title,
		"model":           modelValue(ready.Model),
		"model_outcome":   modelOutcome(ready.Model),
		"acceptance_exit": ready.AcceptanceExit,
		"scenarios":       nonNil(ready.Scenarios),
		"feasibility":     nonNil(ready.Feasibility),
	}
	rec["step_warnings"] = nonNil(ready.StepWarnings)
	b, err := project.EncodeJSON(rec)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o666); err != nil {
		return err
	}
	if changed := r.changedInputs(s, slug, ready); len(changed) > 0 {
		os.Remove(path)
		e := sys.Fail("intent", "not_ready", "readiness inputs changed during publication", 1)
		e.Lines = changedLines(changed)
		return e
	}
	return project.WritePackageFacts(r.Root, slug, r.Config)
}

// Check checks the Intent on disk in a clean scratch directory of the candidate tree and, when it
// is ready, publishes the evidence. A failing assertion that the dry run accounts for is
// valid readiness. Problems are intent/parse, intent/lint or intent/not_ready; interrupts
// are *sys.Interrupted. The scratch directory is removed whatever happens.
func (r *Readiness) Check(ctx context.Context, s *sys.Session, slug string) (ready *Ready, err error) {
	if a := r.Attempt; a != nil {
		ctx = a.Into(ctx)
		defer func() {
			if err != nil {
				err = a.Refuse(err)
			} else {
				a.retainPass()
			}
		}()
	}
	os.Remove(readinessPath(r.Root, slug))
	var in inputs
	if err := r.Attempt.Observe("snapshot", "git", func() (err error) {
		in, err = r.inputs(s, slug)
		return err
	}); err != nil {
		return nil, err
	}
	scratch := sys.TmpPath("kogen-readiness")
	defer os.RemoveAll(scratch)
	var mat *git.Materialized
	if err := r.Attempt.Observe("materialize", "git", func() (err error) {
		mat, err = r.repo(s).MaterializeOnBase(in.head, in.tree, scratch)
		return err
	}); err != nil {
		return nil, err
	}
	if err := SeedIgnored(r.Root, scratch); err != nil {
		s.Progress("kogen: build outputs not reused: " + err.Error())
	}
	key := r.SeedBuild(s, scratch, slug, mat.Paths)
	defer r.KeepBuild(key, scratch) // runs before the scratch tree is removed
	ready, err = r.checkClean(ctx, s, scratch, slug, in)
	if err != nil {
		return nil, err
	}
	mutations, err := mat.Mutations()
	if err != nil {
		return nil, err
	}
	mutations = slices.DeleteFunc(mutations, isKogenLocalPath)
	if len(mutations) > 0 {
		e := sys.Fail("intent", "not_ready", "readiness changed candidate files", 1)
		e.Lines = append([]string{e.Detail}, mutations...)
		return nil, e
	}
	if r.Gate != nil {
		if err := r.Gate(ready); err != nil {
			return nil, err
		}
	}
	if r.BeforeRecord != nil {
		if err := r.BeforeRecord(); err != nil {
			return nil, err
		}
	}
	if err := r.RecordPass(s, slug, ready); err != nil {
		return nil, err
	}
	return ready, nil
}

func (r *Readiness) checkClean(ctx context.Context, s *sys.Session, dir, slug string, in inputs) (*Ready, error) {
	intent, expected, err := project.CheckIntent(dir, slug, nil)
	if err != nil {
		return nil, err
	}
	if err := r.Tools.RequireInstall(intent.Model != nil && !intent.Model.None); err != nil {
		return nil, err
	}
	if a := r.Attempt; a != nil {
		var plan []string
		for i := range r.Config.Setup {
			plan = append(plan, fmt.Sprintf("setup-%d", i+1))
		}
		if m := intent.Model; m != nil && !m.None {
			plan = append(plan, "model")
		}
		a.Plan(append(plan, "acceptance")...)
	}
	if err := r.Setup(ctx, s, dir, false); err != nil {
		return nil, err
	}
	var proof []Obligation
	if declarations, _ := Declarations(intent); len(declarations) > 0 {
		err = r.Attempt.Observe("feasibility", "feasibility", func() (err error) {
			proof, err = execute(ctx, s, r.Tools, dir, intent, r.Root, r.Evidence, r.BoundShapeAcceptance, r.Log)
			return err
		})
	} else {
		proof, err = execute(ctx, s, r.Tools, dir, intent, r.Root, r.Evidence, r.BoundShapeAcceptance, r.Log)
	}
	if err != nil {
		return nil, err
	}
	var modelProblems []string
	if m := intent.Model; m != nil && !m.None {
		res, err := CheckModel(ctx, s, dir, r.Tools, m, r.Evidence, nil)
		if err != nil {
			return nil, err
		}
		modelProblems = res.Problems
		if len(modelProblems) > 0 {
			r.Attempt.blame("model")
		}
	}
	reportDir := sys.TmpPath("kogen-dry-run")
	defer os.RemoveAll(reportDir)
	acceptanceCtx := ctx
	var shapeAttempt *Attempt
	if r.BoundShapeAcceptance && r.Attempt == nil {
		shapeAttempt = NewAttempt(r.Root, slug, nil)
		shapeAttempt.timeout = shapeAcceptanceDeadline
		acceptanceCtx = shapeAttempt.Into(ctx)
	}
	acc, err := RunAcceptance(acceptanceCtx, s, dir, r.Tools, slug, r.acceptanceRun(), filepath.Join(reportDir, "report.ndjson"), r.Evidence, nil)
	if shapeAttempt != nil {
		var timeout *stepTimeout
		if errors.As(err, &timeout) && !timeout.unknown {
			return nil, shapeAttempt.refuseShapeTimeout(timeout, StepTimeout)
		}
	}
	if err != nil {
		return nil, err
	}
	stepProblems, warnings, err := r.stepAnalysis(ctx, s, dir, intent, expected)
	if err != nil {
		return nil, err
	}
	dryProblems := dryRunProblems(acc)
	if len(dryProblems) > 0 {
		r.Attempt.blame("acceptance")
	}
	problems := slices.Concat(modelProblems, dryProblems, stepProblems)
	if len(problems) > 0 {
		e := sys.Fail("intent", "not_ready", "the Intent is not ready to build", 1)
		for _, p := range problems {
			e.Lines = append(e.Lines, strings.Split(p, "\n")...)
		}
		return nil, e
	}
	for _, w := range warnings {
		record(r.Evidence, map[string]any{"event": "step_warning", "source": "readiness", "pattern": w.Pattern, "file": w.File, "detail": w.Detail})
	}
	return &Ready{Intent: intent, Feasibility: proof, Model: intent.Model, Scenarios: acc.Scenarios, AcceptanceExit: acc.Status,
		Baseline: in.baseline, SHA256: in.sha, Head: in.head, CandidateTree: in.tree, StepWarnings: warnings}, nil
}

// stepAnalysis loads the Intent's own step files in dir the way the acceptance command does.
// Its problems are exit-code wrapper violations: undefined and ambiguous steps and files that
// do not load are already reported by the acceptance run, with their own feedback. Unused
// definitions are warnings, never problems. Without Node and Cucumber, or when the script
// cannot run, nothing is added: the acceptance run reports what it could not load.
func (r *Readiness) stepAnalysis(ctx context.Context, s *sys.Session, dir string, intent *project.Intent, scenarios []project.Scenario) (problems []string, warnings []StepWarning, err error) {
	stepsDir := ""
	if r.Config.Acceptance != nil {
		stepsDir = r.Config.Acceptance.StepsDir
	}
	own, files, texts := StepAnalysisIn(dir, stepsDir, intent, scenarios)
	node, cucumber := r.Tools.Node, r.Tools.Cucumber
	if node == "" {
		node = s.Getenv("KOGEN_NODE")
	}
	if cucumber == "" {
		cucumber = s.Getenv("KOGEN_CUCUMBER")
	}
	if len(own) == 0 || node == "" || cucumber == "" {
		return nil, nil, nil
	}
	var loadStart *hostLoad
	if r.Attempt != nil {
		loadStart = sampleHostLoad()
	}
	began := time.Now()
	raw, loaded, err := RunStepScript(ctx, node, cucumber, dir, s.Env, files, texts)
	ended := time.Now()
	var loadEnd *hostLoad
	if r.Attempt != nil {
		loadEnd = sampleHostLoad()
	}
	if loaded || err != nil {
		// A check that could not even load did not run: it is not a step.
		r.Attempt.record("step-analysis", "check", began, ended, loadStart, loadEnd, err)
	}
	if err != nil || !loaded {
		return nil, nil, err
	}
	items := StepItems(own, raw)
	for _, it := range items {
		if it.Check == "exit_code" && !it.OK {
			problems = append(problems, it.Check+" "+it.Target+": "+it.Detail)
			r.Attempt.blame("step-analysis")
		}
	}
	return problems, StepWarnings(items), nil
}

func (r *Readiness) acceptanceRun() string {
	if r.Config.Acceptance == nil {
		return ""
	}
	return r.Config.Acceptance.Run
}

// dryRunProblems are the reasons an acceptance run is not valid readiness: every scenario
// must be accounted exactly once as passed or failed, bindings must exist, and the report
// must be readable. A nonzero exit is fine while a scenario failed.
func dryRunProblems(acc Acceptance) []string {
	var reportProblems []string
	for _, p := range acc.Problems {
		if strings.HasPrefix(p, "report_") {
			reportProblems = append(reportProblems, p)
		}
	}
	dry := slices.Clone(acc.BindingProblems)
	undefined := false
	var setup, accepted []string
	for _, s := range acc.Scenarios {
		undefined = undefined || s.Status == "undefined"
		switch {
		case s.SetupFailure != "":
			setup = append(setup, fmt.Sprintf("setup failure: %s (line %d)\n%s", s.Name, s.Line, s.SetupFailure))
		case s.Status == "failed" && s.Phase != "":
			accepted = append(accepted, fmt.Sprintf("accepted %s failure: %s (line %d)", s.Phase, s.Name, s.Line))
		}
		if s.Status != "passed" && s.Status != "failed" && s.Status != "undefined" {
			dry = append(dry, fmt.Sprintf("%s: %s (line %d)", s.Status, s.Name, s.Line))
		}
	}
	if len(setup) > 0 {
		dry = slices.Concat(dry, setup, accepted)
	}
	switch {
	case len(reportProblems) > 0:
		return reportProblems
	case len(dry) > 0:
		return dry
	case undefined:
		return []string{"undefined steps in acceptance.feature"}
	}
	var out []string
	for _, p := range acc.Problems {
		switch {
		case strings.HasPrefix(p, "exit "):
			out = append(out, p+"; its output:\n"+Diagnostic(acc.Output))
		case strings.HasPrefix(p, "report_"), strings.HasPrefix(p, "unexpected"):
			out = append(out, p)
		}
	}
	return out
}

// ---- start checks ----

var (
	assignmentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	groupingRe   = regexp.MustCompile(`^[({!]+`)
)

// RequireTools refuses (environment/tool_missing, exit 3) when git or /bin/sh is missing and,
// with configured true (a Build, after setup), when the program of a configured command is
// (LOOP-12): leading NAME=value words are skipped, a leading subshell, group or negation
// character is dropped, and the next word is looked up with `command -v` in root. The
// generated runner's "$KOGEN_NODE" resolves to the Node recorded by the installed command.
// Nothing is executed.
func RequireTools(s *sys.Session, tools Tools, root string, cfg *project.Config, configured bool) error {
	if _, err := os.Stat("/bin/sh"); err != nil {
		return sys.Fail("environment", "tool_missing", "/bin/sh is not available", 3)
	}
	var words []string
	var owners []configuredCommand
	if configured {
		owners = configuredCommands(cfg)
		for i, c := range owners {
			parts, err := shellWords(c.run)
			if err != nil {
				return err
			}
			for len(parts) > 0 && assignmentRe.MatchString(parts[0]) {
				parts = parts[1:]
			}
			var clean []string
			for _, w := range parts {
				if w = groupingRe.ReplaceAllString(w, ""); w != "" {
					clean = append(clean, w)
				}
			}
			if len(clean) > 0 {
				words = append(words, clean[0])
				owners[i].word = clean[0]
			}
		}
	}
	seen := map[string]bool{}
	for _, word := range slices.Concat([]string{"git"}, words) {
		if seen[word] {
			continue
		}
		seen[word] = true
		program := word
		if word == "$KOGEN_NODE" {
			// The commands run with the Node Kogen records: the caller's own variable wins.
			if program = s.Getenv("KOGEN_NODE"); program == "" {
				program = tools.Node
			}
		}
		cmd := exec.Command("/bin/sh", "-c", `command -v "$1" >/dev/null`, "sh", program)
		cmd.Dir = root
		cmd.Env = append(slices.Clone(s.Env), "PATH="+s.Getenv("PATH"))
		if err := cmd.Run(); err != nil {
			e := sys.Fail("environment", "tool_missing", word+" is not available", 3)
			e.Lines = missingToolLines(word, owners)
			return e
		}
	}
	return nil
}

// configuredCommand is a configured command with its key in .kogen/project.yaml and, once
// RequireTools has read it, its first program word.
type configuredCommand struct{ key, run, word string }

// configuredCommands lists the configured commands in the order Kogen runs them: setup, fix,
// checks, then acceptance.
func configuredCommands(cfg *project.Config) []configuredCommand {
	var out []configuredCommand
	for i, run := range cfg.Setup {
		out = append(out, configuredCommand{key: fmt.Sprintf("commands.setup[%d]", i), run: run})
	}
	for i, run := range cfg.Fix {
		out = append(out, configuredCommand{key: fmt.Sprintf("commands.fix[%d]", i), run: run})
	}
	for _, ch := range cfg.Checks {
		out = append(out, configuredCommand{key: "commands.checks[" + ch.Name + "]", run: ch.Run})
	}
	if cfg.Acceptance != nil && cfg.Acceptance.Run != "" {
		out = append(out, configuredCommand{key: "commands.acceptance.run", run: cfg.Acceptance.Run})
	}
	return out
}

// missingToolLines names each configured command that starts with the missing word, then the
// next step.
func missingToolLines(word string, owners []configuredCommand) []string {
	var lines []string
	if word != "git" {
		for _, c := range owners {
			if c.word == word {
				lines = append(lines, c.key+": "+(*Redactor)(nil).Redact(c.run))
			}
		}
	}
	switch word {
	case "git":
		return append(lines, "next: install git, then rerun the command that was refused")
	case "$KOGEN_NODE":
		return append(lines, "next: reinstall Kogen, then rerun the command that was refused")
	}
	return append(lines, "next: install "+word+" or change that command in .kogen/project.yaml (commit the change), then rerun the command that was refused")
}

// Setup runs `commands.setup` in order in root; the first failure refuses with
// environment/setup_failed (AUT-5). With reuse (warm shaping preparation) it is skipped when
// it last passed for the same checkout state (SET-7); a Build always runs it.
func (r *Readiness) Setup(ctx context.Context, s *sys.Session, root string, reuse bool) error {
	key, err := r.setupKey(s, root)
	if err != nil {
		return err
	}
	stamp := filepath.Join(root, ".kogen/local/setup.json")
	if reuse {
		if b, err := os.ReadFile(stamp); err == nil && string(b) == key {
			s.Progress("kogen: setup already ran for this checkout state")
			if len(r.Config.Setup) > 0 {
				logEvent(r.Log, map[string]any{"event": "setup_skipped", "reason": "already_ran", "count": len(r.Config.Setup)})
			}
			return nil
		}
	}
	for i, cmd := range r.Config.Setup {
		name := fmt.Sprintf("setup-%d", i+1)
		s.Progress(fmt.Sprintf("kogen: running %s: %s", name, r.Attempt.Redact(cmd)))
		logEvent(r.Log, map[string]any{"event": "command", "name": name, "command": r.Attempt.Redact(cmd)})
		count(r.Evidence, "setup")
		var res sys.Result
		timedCtx, timing := timedContext(withStep(ctx, name, "setup"))
		err := timed(r.Evidence, "setup", func() error {
			var err error
			res, err = runStep(timedCtx, s, r.Tools, name, r.Log, cmd, root, nil)
			return err
		})
		if timing.started {
			logEvent(r.Log, map[string]any{"event": "command_result", "name": name, "status": res.Status, "output": Cap(res.Output), "wall_ms": timing.wallMS})
		}
		if err != nil {
			return err
		}
		if res.Status != 0 {
			e := sys.Fail("environment", "setup_failed", fmt.Sprintf("Setup %s failed (status=%d).", name, res.Status), 3)
			if r.Attempt != nil {
				r.Attempt.blame(name)
				e.Lines = strings.Split(Diagnostic(res.Output), "\n")
			} else {
				e.Lines = strings.Split(Tail(res.Output, 20), "\n")
			}
			next := "fix commands.setup in .kogen/project.yaml (commit the change) or install what the command needs, then rerun the command that was refused"
			if res.Status == 127 {
				next = "the program was not found; " + next
			}
			e.Lines = append(e.Lines, fmt.Sprintf("commands.setup[%d]: %s", i, r.Attempt.Redact(cmd)), "next: "+next)
			return e
		}
	}
	if err := os.MkdirAll(filepath.Dir(stamp), 0o755); err != nil {
		return err
	}
	return os.WriteFile(stamp, []byte(key), 0o666)
}

// setupKey is the checkout state setup depends on: its commands, HEAD and every change
// outside the Intent files shaping writes (.kogen/ and the steps folder).
func (r *Readiness) setupKey(s *sys.Session, root string) (string, error) {
	exclude := []string{"--", ".", ":(exclude).kogen"}
	if a := r.Config.Acceptance; a != nil && a.StepsDir != "" {
		exclude = append(exclude, ":(exclude)"+a.StepsDir)
	}
	repo := r.repo(s).At(root)
	diff, err := repo.Run(slices.Concat([]string{"diff", "--binary", "HEAD"}, exclude)...)
	if err != nil {
		return "", err
	}
	untracked, err := repo.Run(slices.Concat([]string{"ls-files", "--others", "--exclude-standard"}, exclude)...)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(diff.Stdout + untracked.Stdout))
	var head any
	if h := repo.Head(); h != "" {
		head = h
	}
	setup := r.Config.Setup
	if setup == nil {
		setup = []string{}
	}
	return encode(map[string]any{"setup": setup, "head": head, "changes": hex.EncodeToString(sum[:])}), nil
}

const runnerNoReport = "the runner check wrote no report"

// RunnerCheck runs command, an acceptance command, in dir on a feature with no scenarios
// (SET-13, SHP-2). It returns "" when the command exits 0 and writes its report, else the
// reason and the command's output.
func RunnerCheck(ctx context.Context, s *sys.Session, tools Tools, dir, command string) (reason, output string, err error) {
	s.Progress("kogen: checking the acceptance runner")
	tmp := sys.TmpPath("kogen-runner-check")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tmp)
	feature, report := filepath.Join(tmp, "check.feature"), filepath.Join(tmp, "report.ndjson")
	if err := os.WriteFile(feature, []byte("Feature: Kogen acceptance runner check\n"), 0o666); err != nil {
		return "", "", err
	}
	res, err := runStep(ctx, s, tools, "runner-check", nil, command, dir, map[string]string{"KOGEN_ACCEPTANCE_FEATURES": feature, "KOGEN_ACCEPTANCE_REPORT": report})
	if err != nil {
		return "", "", err
	}
	switch {
	case res.Status != 0:
		return fmt.Sprintf("the runner check failed with status %d", res.Status), res.Output, nil
	case !isRegular(report):
		return runnerNoReport, res.Output, nil
	}
	return "", res.Output, nil
}

// RequireRunner is the check before the first shaping request (SHP-2): the configured
// commands exist and the acceptance runner starts, else environment/acceptance_unavailable.
func RequireRunner(ctx context.Context, s *sys.Session, tools Tools, root string, cfg *project.Config) error {
	if err := RequireTools(s, tools, root, cfg, true); err != nil {
		return err
	}
	command := ""
	if cfg.Acceptance != nil {
		command = cfg.Acceptance.Run
	}
	reason, output, err := RunnerCheck(ctx, s, tools, root, command)
	if err != nil || reason == "" {
		return err
	}
	e := sys.Fail("environment", "acceptance_unavailable", reason+"; fix commands.acceptance.run in .kogen/project.yaml", 3)
	if strings.TrimSpace(output) != "" {
		e.Lines = strings.Split(Excerpt(output), "\n")
	}
	next := "fix commands.acceptance.run in .kogen/project.yaml (commit the change) so it exits 0 on a feature with no scenarios, then rerun the command that was refused"
	if reason == runnerNoReport {
		next = "fix commands.acceptance.run in .kogen/project.yaml (commit the change) so it writes a Cucumber Messages report to the file named by $KOGEN_ACCEPTANCE_REPORT, then rerun the command that was refused"
	}
	e.Lines = append(e.Lines, "commands.acceptance.run: "+(*Redactor)(nil).Redact(command), "next: "+next)
	return e
}

// ---- observations ----

// Observations are the bounded, actual failed-baseline observations for the model and the
// approval card: empty unless a scenario failed. reference names the evidence file
// (default .kogen/local/readiness/<slug>.json).
func Observations(slug string, ready *Ready, reference string) string {
	if !ready.Failures() {
		return ""
	}
	if reference == "" {
		reference = ".kogen/local/readiness/" + slug + ".json"
	}
	var details []string
	count := 0
	for _, s := range ready.Scenarios {
		count += len(s.UnexercisedSteps)
	}
	if count > 0 {
		details = append(details, fmt.Sprintf("Unexercised acceptance steps: %d\nSkipped steps are unexercised; readiness does not prove their behavior or fixture validity.", count))
	}
	for _, s := range ready.Scenarios {
		if s.Status == "failed" {
			detail := "The runner supplied no failure detail."
			if s.Detail != nil {
				detail = *s.Detail
			}
			header := fmt.Sprintf("Scenario: %s (acceptance.feature line %d)", s.Name, s.Line)
			if s.Phase != "" {
				header += "\nFailure phase: " + s.Phase
			}
			details = append(details, header+"\n"+detail)
		}
	}
	// Keep executed failure locations ahead of potentially long skipped-step lists.
	for _, s := range ready.Scenarios {
		if len(s.UnexercisedSteps) == 0 {
			continue
		}
		lines := []string{fmt.Sprintf("Scenario: %s (acceptance.feature line %d)", s.Name, s.Line)}
		for _, st := range s.UnexercisedSteps {
			lines = append(lines, fmt.Sprintf("acceptance.feature line %d: %s %s", st.Line, strings.TrimSpace(st.Keyword), st.Text))
		}
		details = append(details, strings.Join(lines, "\n"))
	}

	return Cut("Readiness observations\n" +
		"Checked baseline: " + ready.SHA256 + "\nHEAD: " + ready.Head + "\n" +
		"Acceptance exit: " + itoa(ready.AcceptanceExit) + "\nEvidence: " + reference + "\n" +
		strings.Join(details, "\n\n"))
}

// AcknowledgmentGuidance is how a shaper acknowledges legitimate missing-feature red.
const AcknowledgmentGuidance = "After inspecting legitimate missing-feature red, resubmit the smallest eligible owned artifact with its exact current candidate whole body, including previously proposed corrections. The files array must be nonempty; if only one eligible large artifact exists, submit its entire body. Omitted well-formed proposals remain retained; do not retransmit large unchanged prose/helpers or restore original disk bytes for acknowledgment. Publication and acknowledgment concern the exact complete package; unchanged inputs reuse readiness, while changed candidates receive fresh checks."

// Acknowledgment is the message that returns accounted red to the shaper: what to inspect,
// how to acknowledge, and the observations.
func Acknowledgment(slug string, ready *Ready, reference string) string {
	return Cut("Inspect whether fixtures, inputs and commands reached the intended behavior, using the existing read/probe tools when needed. Repair demonstrated contract defects. " +
		AcknowledgmentGuidance + " A failure can mask later cases; this is not proof that every fixture is correct.\n\n" +
		Observations(slug, ready, reference))
}

// cachedUnexercised requires complete metadata and an ordered, unique subset of
// the scenario's expanded source steps. Absence is unknown, not zero.
func cachedUnexercised(value any, scenario project.Scenario) ([]StepRecord, bool) {
	records, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := []StepRecord{}
	next := 0
	for _, value := range records {
		m, ok := value.(map[string]any)
		if !ok || len(m) != 3 {
			return nil, false
		}
		keyword, k := m["keyword"].(string)
		text, t := m["text"].(string)
		line, l := intValue(m["line"])
		if !k || !t || !l {
			return nil, false
		}
		matched := false
		for next < len(scenario.Steps) {
			step := scenario.Steps[next]
			next++
			if step.Keyword == keyword && step.Text == text && step.Line == line {
				matched = true
				break
			}
		}
		if !matched {
			return nil, false
		}
		out = append(out, StepRecord{Keyword: keyword, Text: text, Line: line})
	}
	return out, true
}
