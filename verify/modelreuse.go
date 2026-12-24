package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

// passedModelsFile is the record, in a Build's run folder, of its passed model checks: the
// number of the pass that ran Quint, under a hash of everything that decides the result.
const passedModelsFile = "passed-models.json"

// checkModelOnce is CheckModel for a verification pass: a check that already passed in this
// Build (in.RunDir) with the same model sources, bounds and tools is reported as passed
// without starting Quint. When what decides the result cannot be established, the check runs.
// tools is the pass's quintToolsID.
func checkModelOnce(ctx context.Context, s *sys.Session, in Input, dir string, m *project.ModelSpec, tools func() (string, bool)) (ModelResult, error) {
	check := func() (ModelResult, error) {
		return CheckModel(ctx, s, dir, in.Tools, m, in.Evidence, in.Log)
	}
	if in.RunDir == "" {
		return check()
	}
	sources, sourcesKnown := modelSources(dir, m.Path)
	toolsID, toolsKnown := tools()
	if !sourcesKnown || !toolsKnown {
		return check()
	}
	key := identityHash([]any{m.Path, sources, m.Invariants, m.Seed, m.Samples, m.Steps, toolsID})

	record := filepath.Join(in.RunDir, passedModelsFile)
	passed := map[string]int{}
	data, err := os.ReadFile(record)
	if err == nil {
		err = json.Unmarshal(data, &passed)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ModelResult{}, fmt.Errorf("%s: %w", record, err)
	}
	if from, ok := passed[key]; ok {
		logEvent(in.Log, map[string]any{"event": "model_reused", "model": m.Path, "from_pass": from})
		return ModelResult{State: "ok", Problems: []string{}}, nil
	}

	result, err := check()
	if err != nil || result.State != "ok" {
		return result, err
	}
	passed[key] = in.N
	data, err = json.Marshal(passed)
	if err != nil {
		return ModelResult{}, err
	}
	if err := os.MkdirAll(in.RunDir, 0o755); err != nil {
		return ModelResult{}, err
	}
	if err := writeRecordFile(record, data, createRecordFile); err != nil {
		return ModelResult{}, err
	}
	return result, nil
}

// quintToken splits Quint source far enough to find imports: comments, strings (which have
// no escapes), words and single characters. A line comment also ends at a carriage return:
// Quint reads a lone one as a line break in imported files.
var quintToken = regexp.MustCompile(`//[^\r\n]*|/\*(?s:.*?)\*/|"[^"]*"|\w+|\S`)

// modelSources lists the model and every file it imports, directly or through another, each
// as its path relative to dir and the hash of its content. An import is a string after
// `from`, resolved from the importing file's folder with .qnt appended, as Quint does. It
// reports false when one of these files cannot be read.
func modelSources(dir, model string) ([][2]string, bool) {
	var sources [][2]string
	queue := []string{filepath.Join(dir, model)}
	seen := map[string]bool{}
	for i := 0; i < len(queue); i++ {
		path := queue[i]
		if seen[path] {
			continue
		}
		seen[path] = true
		text, err := os.ReadFile(path)
		if err != nil {
			return nil, false
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return nil, false
		}
		sources = append(sources, [2]string{name, bytesHash(text)})
		afterFrom := false
		for _, token := range quintToken.FindAllString(string(text), -1) {
			if strings.HasPrefix(token, "//") || strings.HasPrefix(token, "/*") {
				continue
			}
			if afterFrom && len(token) > 1 && token[0] == '"' {
				queue = append(queue, filepath.Join(filepath.Dir(path), token[1:len(token)-1]+".qnt"))
			}
			afterFrom = token == "from"
		}
	}
	return sources, true
}

// quintToolsID identifies the Node program and the files Quint runs from. It reports false
// when either cannot be established.
func quintToolsID(s *sys.Session, tools Tools, dir string) (string, bool) {
	// The version is asked for because a version manager's launcher stays the same file
	// while the Node it starts changes.
	version := probeIdentityTool(filepath.Base(tools.Node), filepath.Dir(tools.Node), dir, s.Env)
	if version.Status != "ok" {
		return "", false
	}
	node, err := fileSHA256(tools.Node)
	if err != nil {
		return "", false
	}
	files, ok := quintFiles(tools.Quint)
	if !ok {
		return "", false
	}
	return identityHash([]any{tools.Node, node, version.Version, files}), true
}

type packageManifest struct {
	Name                 string            `json:"name"`
	Dependencies         map[string]string `json:"dependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
}

func readManifest(dir string) (packageManifest, error) {
	var m packageManifest
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(data, &m)
	return m, err
}

// quintFiles lists every file of the Quint package that holds cli and of the packages it
// depends on, found as Node finds them, each with the hash of its content. It reports false
// when cli is not in the Quint package, a required dependency is not found or a file cannot
// be read.
func quintFiles(cli string) ([][2]string, bool) {
	cli, err := filepath.EvalSymlinks(cli)
	if err != nil {
		return nil, false
	}
	root := filepath.Dir(cli)
	for {
		m, err := readManifest(root)
		if err == nil && m.Name != "" {
			if m.Name != "@informalsystems/quint" {
				return nil, false
			}
			break
		}
		if (err != nil && !errors.Is(err, fs.ErrNotExist)) || root == filepath.Dir(root) {
			return nil, false
		}
		root = filepath.Dir(root)
	}

	var files [][2]string
	queue := []string{root}
	seen := map[string]bool{}
	for i := 0; i < len(queue); i++ {
		pkg := queue[i]
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		err := filepath.WalkDir(pkg, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			hash, err := fileSHA256(path)
			files = append(files, [2]string{path, hash})
			return err
		})
		if err != nil {
			return nil, false
		}
		m, err := readManifest(pkg)
		if err != nil {
			return nil, false
		}
		// An optional or peer dependency that is not installed has no files Quint could run.
		required := map[string]bool{}
		for name := range m.PeerDependencies {
			required[name] = false
		}
		for name := range m.Dependencies {
			required[name] = true
		}
		for name := range m.OptionalDependencies {
			required[name] = false
		}
		// Sorted, so that the same files are always listed in the same order.
		for _, name := range slices.Sorted(maps.Keys(required)) {
			dependency, found := findPackage(pkg, name)
			if found {
				queue = append(queue, dependency)
			} else if required[name] {
				return nil, false
			}
		}
	}
	return files, true
}

// findPackage is the folder of the package name as a file in the package folder from
// imports it: the nearest node_modules that holds it, with symbolic links resolved.
func findPackage(from, name string) (string, bool) {
	for {
		candidate := filepath.Join(from, "node_modules", name)
		if isRegular(filepath.Join(candidate, "package.json")) {
			dir, err := filepath.EvalSymlinks(candidate)
			return dir, err == nil
		}
		if from == filepath.Dir(from) {
			return "", false
		}
		from = filepath.Dir(from)
	}
}
