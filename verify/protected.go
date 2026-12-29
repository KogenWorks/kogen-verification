package verify

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func startFileReader(repo *git.Repo, start string) project.StartFileReader {
	return func(rel string) ([]byte, fs.FileMode, bool, error) {
		listed, err := repo.OK("ls-tree", "-z", start, "--", rel)
		if err != nil || listed == "" {
			return nil, 0, false, err
		}
		meta, path, _ := strings.Cut(strings.TrimSuffix(listed, "\x00"), "\t")
		fields := strings.Fields(meta)
		if path != rel || len(fields) != 3 || fields[1] != "blob" {
			return nil, 0, false, fmt.Errorf("%q is not a file at %s", rel, start)
		}
		var mode fs.FileMode
		switch fields[0] {
		case "100644":
			mode = 0o644
		case "100755":
			mode = 0o755
		case "120000":
			mode = fs.ModeSymlink | 0o777
		default:
			return nil, 0, false, fmt.Errorf("%q has unsupported mode %s at %s", rel, fields[0], start)
		}
		data, err := repo.OK("cat-file", "blob", fields[2])
		if err != nil {
			return nil, 0, false, err
		}
		return []byte(data), mode, true, nil
	}
}

func unallowedProtectedChanges(repo *git.Repo, in Input, before, scratch string) ([]string, error) {
	changed, err := repo.Changed(in.Start, before)
	if err != nil {
		return nil, err
	}
	entries, err := repo.TreeEntries(in.Start)
	if err != nil {
		return nil, err
	}
	atStart := map[string]bool{}
	for _, entry := range entries {
		atStart[entry.Path] = true
	}
	matched, err := protectMatches(repo, in, scratch)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, path := range changed {
		if slices.ContainsFunc(in.AllowedProtected, func(edit project.ProtectedEdit) bool { return edit.Path == path }) {
			continue
		}
		protected := path == project.ConfigPath || path == project.ModelsPath || slices.Contains(matched, path)
		listed := slices.Contains(in.Intent.Acceptance, path)
		if atStart[path] {
			protected = protected || listed || strings.HasPrefix(path, project.IntentDir(""))
		} else if listed || strings.HasPrefix(path, project.IntentDir(in.Intent.Slug)+"/") {
			protected = false
		}
		if protected {
			problems = append(problems, path+": protected path changed without an allowance")
		}
	}
	return problems, nil
}

func protectMatches(repo *git.Repo, in Input, scratch string) (matched []string, err error) {
	startTree, err := repo.OK("rev-parse", "--verify", "--end-of-options", in.Start+"^{tree}")
	if err != nil {
		return nil, err
	}
	startDir := sys.TmpPath("kogen-verify-start")
	defer os.RemoveAll(startDir)
	if _, err := repo.Materialize(strings.TrimSpace(startTree), startDir); err != nil {
		return nil, err
	}
	config := *in.Config
	for _, root := range []string{startDir, scratch} {
		paths, err := project.Protected(root, &config)
		if err != nil {
			return nil, err
		}
		matched = append(matched, paths...)
	}
	return matched, nil
}

func candidateConfig(scratch string, models map[string]project.Role) (*project.Config, error) {
	data, err := os.ReadFile(filepath.Join(scratch, project.ConfigPath))
	if err != nil {
		return nil, err
	}
	config, err := project.ParseConfig(string(data), project.ConfigPath)
	if err != nil {
		return nil, err
	}
	config.Models = models
	return config, nil
}
