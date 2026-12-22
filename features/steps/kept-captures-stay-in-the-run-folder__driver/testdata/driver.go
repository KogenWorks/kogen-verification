package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// kcsPNG writes a PNG of one color outside the checkout and returns its path and bytes.
func kcsPNG(t *testing.T, p *proj, shade uint8) (string, []byte) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: shade, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(p.Aux, fmt.Sprintf("source-%d.png", shade))
	if err := os.WriteFile(src, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return src, buf.Bytes()
}

// kcsKept describes every kept capture of a pass as the disk holds it now.
func kcsKept(pass Pass, runDir string, want []byte) []map[string]any {
	out := []map[string]any{}
	if pass.Acceptance == nil || pass.Acceptance.Captures == nil {
		return out
	}
	for _, k := range pass.Acceptance.Captures.Kept {
		got, err := os.ReadFile(k.Path)
		out = append(out, map[string]any{
			"name":           k.Name,
			"path":           k.Path,
			"tree":           k.Tree,
			"in_run_folder":  runDir != "" && pathInsideDir(k.Path, runDir),
			"exists":         err == nil,
			"bytes_as_wrote": err == nil && bytes.Equal(got, want),
		})
	}
	return out
}

func TestKeptCapturesStayInTheRunFolderDriver(t *testing.T) {
	outPath, mode, file := os.Getenv("KCS_RESULT"), os.Getenv("KCS_MODE"), os.Getenv("KCS_FILE")
	if outPath == "" || file == "" {
		t.Fatal("KCS_RESULT and KCS_FILE are required")
	}
	tmp := isolateTmp(t)
	p := newProj(t)
	runDir := filepath.Join(p.Root, filepath.FromSlash(os.Getenv("KCS_RUN_DIR")))
	if mode == "no_run_folder" {
		runDir = ""
	}
	trace := filepath.Join(p.Aux, "env.txt")
	passes := []map[string]any{}
	var records []Pass
	var written [][]byte

	run := func(n int, after string) {
		src, data := kcsPNG(t, p, uint8(n))
		p.Config.Acceptance.Run = fmt.Sprintf(
			`{ printf 'capture=%%s\n' "$KOGEN_CAPTURE_DIR"; printf 'cwd=%%s\n' "$(pwd)"; if [ -d "$KOGEN_CAPTURE_DIR" ] && [ -z "$(ls -A "$KOGEN_CAPTURE_DIR")" ]; then printf 'empty=true\n'; fi; } > %s; cp %s "$KOGEN_CAPTURE_DIR"/%s; %s`,
			shellQuote(trace), shellQuote(src), shellQuote(file), after)
		s, _ := p.session()
		in := p.input(n)
		in.RunDir = runDir
		pass, err := Verify(context.Background(), s, in)
		if err != nil {
			t.Fatalf("Verify pass %d: %v", n, err)
		}
		env := map[string]string{}
		b, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				env[k] = v
			}
		}
		_, statErr := os.Lstat(env["capture"])
		problems := []string{}
		if pass.Acceptance != nil {
			problems = pass.Acceptance.Problems
		}
		records, written = append(records, pass), append(written, data)
		passes = append(passes, map[string]any{
			"green":               pass.Green,
			"problems":            problems,
			"candidate_tree":      strings.TrimSpace(p.git("rev-parse", "HEAD^{tree}")),
			"capture_dir":         env["capture"],
			"capture_dir_empty":   env["empty"] == "true",
			"capture_in_checkout": pathInsideDir(env["capture"], p.Root),
			"capture_in_scratch":  pathInsideDir(env["capture"], env["cwd"]),
			"capture_dir_removed": os.IsNotExist(statErr),
		})
	}

	report := fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green))
	switch mode {
	case "one_pass", "no_run_folder":
		run(1, report)
	case "time_limit":
		p.Config.Acceptance.Timeout = 3 * time.Second
		p.Config.Acceptance.TimeoutExplicit = true
		run(1, "sleep 60")
	case "two_trees":
		run(1, report)
		p.write("app.txt", "green-changed\n")
		p.commit("change the candidate tree")
		run(2, report)
	default:
		t.Fatalf("unknown KCS_MODE %q", mode)
	}

	// Read the kept files only now, after the last pass, so an overwritten copy shows.
	for i, pass := range records {
		passes[i]["kept"] = kcsKept(pass, runDir, written[i])
	}
	tempEntries, tempFiles := []string{}, []string{}
	err := filepath.WalkDir(tmp, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if filepath.Dir(path) == tmp {
			tempEntries = append(tempEntries, d.Name())
		}
		if !d.IsDir() {
			tempFiles = append(tempFiles, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(map[string]any{"run_folder": runDir, "passes": passes, "temp_entries": tempEntries, "temp_files": tempFiles})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
