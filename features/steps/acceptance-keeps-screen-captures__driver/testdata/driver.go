package verify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
)

func akscSamplePNG(t *testing.T) ([]byte, string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 12, G: 34, B: 56, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:])
}

func akscInside(path, dir string) bool {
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

func akscScanCustody(t *testing.T, runDir, checkoutRoot string) []map[string]any {
	t.Helper()
	var out []map[string]any
	if _, err := os.Stat(runDir); os.IsNotExist(err) {
		return out
	}
	err := filepath.WalkDir(runDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(runDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "acceptance-") && strings.HasSuffix(rel, ".ndjson") && !strings.Contains(rel, "/") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out = append(out, map[string]any{
			"path":            p,
			"rel":             rel,
			"size":            len(b),
			"sha256":          hex.EncodeToString(sum[:]),
			"inside_checkout": akscInside(p, checkoutRoot),
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func akscPassMap(t *testing.T, p Pass) (string, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return string(raw), m
}

func TestAcceptanceKeepsScreenCapturesDriver(t *testing.T) {
	outPath := os.Getenv("AKSC_RESULT")
	if outPath == "" {
		t.Fatal("AKSC_RESULT is required")
	}
	mode := os.Getenv("AKSC_MODE")
	result := map[string]any{}

	switch mode {
	case "valid_png":
		filename := os.Getenv("AKSC_FILE")
		p := newProj(t)
		pngBytes, pngSum := akscSamplePNG(t)
		srcPNG := filepath.Join(p.Aux, "sample.png")
		if err := os.WriteFile(srcPNG, pngBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		p.Config.Acceptance.Run = fmt.Sprintf(
			`if [ -n "$KOGEN_CAPTURE_DIR" ]; then cp %s "$KOGEN_CAPTURE_DIR/%s"; fi; cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
			shellQuote(srcPNG),
			filename,
			shellQuote(p.Green),
		)
		s, _ := p.session()
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		pass, err := Verify(context.Background(), s, in)
		if err != nil {
			result["err"] = err.Error()
		} else {
			result["err"] = ""
			_, passMap := akscPassMap(t, pass)
			result["green"] = pass.Green
			result["tree"] = pass.Tree
			result["pass_json"] = passMap
		}
		result["expected_sha256"] = pngSum
		result["expected_size"] = len(pngBytes)
		result["custody_files"] = akscScanCustody(t, in.RunDir, p.Root)

	case "ignored_files":
		nonPNG := os.Getenv("AKSC_NON_PNG")
		nestedPNG := os.Getenv("AKSC_NESTED_PNG")
		p := newProj(t)
		nonPNGBytes := []byte("plain text note, not a png\n")
		nonPNGSumArr := sha256.Sum256(nonPNGBytes)
		nonPNGSum := hex.EncodeToString(nonPNGSumArr[:])
		srcTxt := filepath.Join(p.Aux, "notes.txt")
		if err := os.WriteFile(srcTxt, nonPNGBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		pngBytes, nestedPNGSum := akscSamplePNG(t)
		srcPNG := filepath.Join(p.Aux, "nested.png")
		if err := os.WriteFile(srcPNG, pngBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		nestedDir := filepath.Dir(nestedPNG)
		p.Config.Acceptance.Run = fmt.Sprintf(
			`if [ -n "$KOGEN_CAPTURE_DIR" ]; then cp %s "$KOGEN_CAPTURE_DIR/%s"; mkdir -p "$KOGEN_CAPTURE_DIR/%s"; cp %s "$KOGEN_CAPTURE_DIR/%s"; fi; cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
			shellQuote(srcTxt),
			nonPNG,
			nestedDir,
			shellQuote(srcPNG),
			nestedPNG,
			shellQuote(p.Green),
		)
		s, _ := p.session()
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		pass, err := Verify(context.Background(), s, in)
		if err != nil {
			result["err"] = err.Error()
		} else {
			result["err"] = ""
			_, passMap := akscPassMap(t, pass)
			result["green"] = pass.Green
			result["tree"] = pass.Tree
			result["pass_json"] = passMap
		}
		result["non_png_sha256"] = nonPNGSum
		result["nested_png_sha256"] = nestedPNGSum
		result["custody_files"] = akscScanCustody(t, in.RunDir, p.Root)

	case "two_runs_changed_tree":
		filename := os.Getenv("AKSC_FILE")
		p := newProj(t)
		pngBytes, pngSum := akscSamplePNG(t)
		srcPNG := filepath.Join(p.Aux, "sample.png")
		if err := os.WriteFile(srcPNG, pngBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		runDir := filepath.Join(p.Aux, "run")
		p.Config.Acceptance.Run = fmt.Sprintf(
			`if [ -n "$KOGEN_CAPTURE_DIR" ]; then cp %s "$KOGEN_CAPTURE_DIR/%s"; fi; cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
			shellQuote(srcPNG),
			filename,
			shellQuote(p.Green),
		)
		s1, _ := p.session()
		in1 := p.input(1)
		in1.RunDir = runDir
		pass1, err1 := Verify(context.Background(), s1, in1)
		if err1 != nil {
			result["err1"] = err1.Error()
		} else {
			result["err1"] = ""
			raw1Before, map1 := akscPassMap(t, pass1)
			result["green1"] = pass1.Green
			result["tree1"] = pass1.Tree
			result["pass1_before"] = raw1Before
			result["pass1_json"] = map1
		}

		p.write("app.txt", "green-changed\n")
		p.commit("change candidate tree")
		p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green))
		s2, _ := p.session()
		in2 := p.input(2)
		in2.RunDir = runDir
		pass2, err2 := Verify(context.Background(), s2, in2)
		if err2 != nil {
			result["err2"] = err2.Error()
		} else {
			result["err2"] = ""
			_, map2 := akscPassMap(t, pass2)
			result["green2"] = pass2.Green
			result["tree2"] = pass2.Tree
			result["pass2_json"] = map2
		}
		if err1 == nil {
			raw1After, _ := akscPassMap(t, pass1)
			result["pass1_after"] = raw1After
		}
		result["expected_sha256"] = pngSum
		result["expected_size"] = len(pngBytes)
		result["custody_files_after_run2"] = akscScanCustody(t, runDir, p.Root)

	case "ignore_var":
		p := newProj(t)
		p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green))
		s, _ := p.session()
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		pass, err := Verify(context.Background(), s, in)
		if err != nil {
			result["err"] = err.Error()
		} else {
			result["err"] = ""
			_, passMap := akscPassMap(t, pass)
			result["green"] = pass.Green
			result["tree"] = pass.Tree
			result["pass_json"] = passMap
		}

	case "record_env":
		p := newProj(t)
		traceFile := filepath.Join(p.Aux, "env.txt")
		p.Config.Acceptance.Run = fmt.Sprintf(
			`{ printf 'capture=%%s\n' "$KOGEN_CAPTURE_DIR"; printf 'report=%%s\n' "$KOGEN_ACCEPTANCE_REPORT"; printf 'cwd=%%s\n' "$(pwd)"; if [ -n "$KOGEN_CAPTURE_DIR" ] && [ -d "$KOGEN_CAPTURE_DIR" ]; then printf 'was_dir=true\n'; if [ -z "$(ls -A "$KOGEN_CAPTURE_DIR")" ]; then printf 'was_empty=true\n'; else printf 'was_empty=false\n'; fi; else printf 'was_dir=false\nwas_empty=false\n'; fi; } > %s; cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
			shellQuote(traceFile),
			shellQuote(p.Green),
		)
		s, _ := p.session()
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")
		pass, err := Verify(context.Background(), s, in)
		if err != nil {
			result["err"] = err.Error()
		} else {
			result["err"] = ""
			_, passMap := akscPassMap(t, pass)
			result["green"] = pass.Green
			result["tree"] = pass.Tree
			result["pass_json"] = passMap
		}
		kv := map[string]string{}
		if b, err := os.ReadFile(traceFile); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				if k, v, ok := strings.Cut(line, "="); ok {
					kv[k] = v
				}
			}
		}
		captureDir := kv["capture"]
		reportPath := kv["report"]
		scratchCWD := kv["cwd"]
		result["capture_dir"] = captureDir
		result["report_path"] = reportPath
		result["checkout_root"] = p.Root
		result["scratch_cwd"] = scratchCWD
		result["was_dir"] = kv["was_dir"] == "true"
		result["was_empty"] = kv["was_empty"] == "true"
		result["next_to_report"] = captureDir != "" && reportPath != "" && filepath.Clean(filepath.Dir(captureDir)) == filepath.Clean(filepath.Dir(reportPath))
		result["inside_checkout"] = akscInside(captureDir, p.Root)
		result["inside_scratch"] = akscInside(captureDir, scratchCWD)

	default:
		t.Fatalf("unknown AKSC_MODE: %q", mode)
	}

	b, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
