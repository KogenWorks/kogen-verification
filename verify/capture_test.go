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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func testSamplePNG(t *testing.T) ([]byte, string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:])
}

func TestCollectCapturesClassification(t *testing.T) {
	t.Parallel()
	pngBytes, pngSum := testSamplePNG(t)

	cases := []struct {
		name        string
		setup       func(t *testing.T, captureDir, outsideDir string)
		wantNil     bool
		wantKept    []string
		wantIgnored map[string]string
		wantCustody bool
	}{
		{
			name:        "empty directory",
			setup:       func(t *testing.T, captureDir, outsideDir string) {},
			wantNil:     true,
			wantCustody: false,
		},
		{
			name: "valid PNG kept in custody",
			setup: func(t *testing.T, captureDir, outsideDir string) {
				if err := os.WriteFile(filepath.Join(captureDir, "shot.png"), pngBytes, 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantKept:    []string{"shot.png"},
			wantCustody: true,
		},
		{
			name: "non-PNG file ignored",
			setup: func(t *testing.T, captureDir, outsideDir string) {
				if err := os.WriteFile(filepath.Join(captureDir, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantIgnored: map[string]string{"notes.txt": "not a PNG file"},
			wantCustody: false,
		},
		{
			name: "invalid PNG bytes ignored",
			setup: func(t *testing.T, captureDir, outsideDir string) {
				if err := os.WriteFile(filepath.Join(captureDir, "bad.png"), []byte("not really png"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantIgnored: map[string]string{"bad.png": "invalid PNG"},
			wantCustody: false,
		},
		{
			name: "symlink ignored without following",
			setup: func(t *testing.T, captureDir, outsideDir string) {
				target := filepath.Join(outsideDir, "real.png")
				if err := os.WriteFile(target, pngBytes, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(captureDir, "link.png")); err != nil {
					t.Fatal(err)
				}
			},
			wantIgnored: map[string]string{"link.png": "not a regular file (symlink)"},
			wantCustody: false,
		},
		{
			name: "subdirectory file ignored",
			setup: func(t *testing.T, captureDir, outsideDir string) {
				sub := filepath.Join(captureDir, "sub")
				if err := os.MkdirAll(sub, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(sub, "nested.png"), pngBytes, 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantIgnored: map[string]string{"sub/nested.png": "in a subdirectory"},
			wantCustody: false,
		},
		{
			name: "empty subdirectory ignored",
			setup: func(t *testing.T, captureDir, outsideDir string) {
				if err := os.MkdirAll(filepath.Join(captureDir, "empty"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			wantIgnored: map[string]string{"empty": "subdirectory"},
			wantCustody: false,
		},
		{
			name: "mixed kept and ignored",
			setup: func(t *testing.T, captureDir, outsideDir string) {
				if err := os.WriteFile(filepath.Join(captureDir, "shot.png"), pngBytes, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(captureDir, "notes.txt"), []byte("note"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantKept:    []string{"shot.png"},
			wantIgnored: map[string]string{"notes.txt": "not a PNG file"},
			wantCustody: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			captureDir := t.TempDir()
			custodyBase := t.TempDir()
			outsideDir := t.TempDir()
			tc.setup(t, captureDir, outsideDir)

			got, err := collectCaptures(captureDir, custodyBase, "tree-abc")
			if err != nil {
				t.Fatalf("collectCaptures returned error: %v", err)
			}
			if tc.wantNil {
				if got != nil {
					t.Fatalf("got %+v, want nil", got)
				}
			} else {
				if got == nil {
					t.Fatal("got nil captures, want non-nil")
				}
				if len(got.Kept) != len(tc.wantKept) {
					t.Fatalf("kept count = %d (%+v), want %d", len(got.Kept), got.Kept, len(tc.wantKept))
				}
				for i, wantName := range tc.wantKept {
					k := got.Kept[i]
					if k.Name != wantName || k.SHA256 != pngSum || k.Size != int64(len(pngBytes)) || k.Tree != "tree-abc" {
						t.Fatalf("kept[%d] = %+v, want name=%q sha256=%q size=%d tree=%q", i, k, wantName, pngSum, len(pngBytes), "tree-abc")
					}
					if !pathInsideDir(k.Path, custodyBase) {
						t.Fatalf("kept path %q is not inside custodyBase %q", k.Path, custodyBase)
					}
					b, err := os.ReadFile(k.Path)
					if err != nil {
						t.Fatalf("reading custody file %q: %v", k.Path, err)
					}
					if !bytes.Equal(b, pngBytes) {
						t.Fatalf("custody bytes mismatch for %q", k.Path)
					}
				}
				if len(got.Ignored) != len(tc.wantIgnored) {
					t.Fatalf("ignored count = %d (%+v), want %d", len(got.Ignored), got.Ignored, len(tc.wantIgnored))
				}
				for _, ig := range got.Ignored {
					wantReason, ok := tc.wantIgnored[ig.Name]
					if !ok {
						t.Fatalf("unexpected ignored entry %+v", ig)
					}
					if ig.Reason != wantReason {
						t.Fatalf("ignored %q reason = %q, want %q", ig.Name, ig.Reason, wantReason)
					}
				}
			}

			entries, err := os.ReadDir(custodyBase)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantCustody && len(entries) != 1 {
				t.Fatalf("custodyBase entries = %d, want 1", len(entries))
			}
			if !tc.wantCustody && len(entries) != 0 {
				t.Fatalf("custodyBase entries = %d, want 0 (no custody dir created)", len(entries))
			}
		})
	}
}

func TestCaptureBaseDirFallback(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	scratch := t.TempDir()
	outside := t.TempDir()

	cases := []struct {
		name   string
		report string
		want   string
	}{
		{
			name:   "outside checkout and scratch",
			report: filepath.Join(outside, "acceptance-1.ndjson"),
			want:   outside,
		},
		{
			name:   "inside checkout root",
			report: filepath.Join(checkout, "r.ndjson"),
			want:   os.TempDir(),
		},
		{
			name:   "inside scratch root",
			report: filepath.Join(scratch, "sub", "r.ndjson"),
			want:   os.TempDir(),
		},
		{
			name:   "empty report path",
			report: "",
			want:   os.TempDir(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.report != "" {
				if err := os.MkdirAll(filepath.Dir(tc.report), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			got := captureBaseDir(tc.report, scratch, checkout)
			if filepath.Clean(got) != filepath.Clean(tc.want) {
				t.Fatalf("captureBaseDir(%q) = %q, want %q", tc.report, got, tc.want)
			}
		})
	}
}

func TestVerifyKeepsValidPNGCaptureInCustody(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	pngBytes, pngSum := testSamplePNG(t)
	srcPNG := filepath.Join(p.Aux, "sample.png")
	if err := os.WriteFile(srcPNG, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	p.Config.Acceptance.Run = fmt.Sprintf(
		`cp %s "$KOGEN_CAPTURE_DIR/shot.png"; cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
		shellQuote(srcPNG),
		shellQuote(p.Green),
	)
	s, _ := p.session()
	in := p.input(1)
	in.RunDir = filepath.Join(p.Aux, "run")

	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatalf("Verify returned error: %v", err)
	}
	if !pass.Green {
		t.Fatalf("pass not green: %+v", pass)
	}
	if pass.Acceptance == nil || pass.Acceptance.Captures == nil {
		t.Fatalf("expected non-nil Acceptance.Captures, got %+v", pass.Acceptance)
	}
	if len(pass.Acceptance.Captures.Kept) != 1 || len(pass.Acceptance.Captures.Ignored) != 0 {
		t.Fatalf("captures = %+v, want 1 kept and 0 ignored", pass.Acceptance.Captures)
	}
	got := pass.Acceptance.Captures.Kept[0]
	if got.Name != "shot.png" || got.SHA256 != pngSum || got.Size != int64(len(pngBytes)) || got.Tree != pass.Tree {
		t.Fatalf("kept = %+v, want name=shot.png sha256=%s size=%d tree=%s", got, pngSum, len(pngBytes), pass.Tree)
	}
	if !pathInsideDir(got.Path, in.RunDir) || pathInsideDir(got.Path, p.Root) {
		t.Fatalf("custody path %q should be inside RunDir %q and outside checkout %q", got.Path, in.RunDir, p.Root)
	}
	stored, err := os.ReadFile(got.Path)
	if err != nil {
		t.Fatalf("reading custody file: %v", err)
	}
	if !bytes.Equal(stored, pngBytes) {
		t.Fatalf("custody file bytes do not match original PNG")
	}

	// Verify staging dir was removed: only acceptance-1.ndjson and the custody dir remain in RunDir.
	entries, err := os.ReadDir(in.RunDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "kogen-capture-") {
			t.Fatalf("staging capture dir %q was not removed", e.Name())
		}
	}

	// Verify JSON round-trip preserves Captures.
	raw, err := json.Marshal(pass)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip Pass
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if roundTrip.Acceptance == nil || roundTrip.Acceptance.Captures == nil || len(roundTrip.Acceptance.Captures.Kept) != 1 {
		t.Fatalf("round-trip captures = %+v, want 1 kept", roundTrip.Acceptance)
	}
	if roundTrip.Acceptance.Captures.Kept[0] != got {
		t.Fatalf("round-trip kept = %+v, want %+v", roundTrip.Acceptance.Captures.Kept[0], got)
	}
}

func TestVerifyIgnoresNonPNGInvalidSymlinkAndSubdirectoryCaptures(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	pngBytes, _ := testSamplePNG(t)
	srcPNG := filepath.Join(p.Aux, "valid.png")
	if err := os.WriteFile(srcPNG, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	p.Config.Acceptance.Run = fmt.Sprintf(
		`printf 'text\n' > "$KOGEN_CAPTURE_DIR/notes.txt"; `+
			`printf 'bad' > "$KOGEN_CAPTURE_DIR/corrupt.png"; `+
			`ln -s %s "$KOGEN_CAPTURE_DIR/link.png"; `+
			`mkdir -p "$KOGEN_CAPTURE_DIR/sub"; `+
			`cp %s "$KOGEN_CAPTURE_DIR/sub/nested.png"; `+
			`cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
		shellQuote(srcPNG),
		shellQuote(srcPNG),
		shellQuote(p.Green),
	)
	s, _ := p.session()
	in := p.input(1)
	in.RunDir = filepath.Join(p.Aux, "run")

	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatalf("Verify returned error: %v", err)
	}
	if !pass.Green {
		t.Fatalf("pass not green: %+v", pass)
	}
	if pass.Acceptance == nil || pass.Acceptance.Captures == nil {
		t.Fatalf("expected non-nil Acceptance.Captures, got %+v", pass.Acceptance)
	}
	if len(pass.Acceptance.Captures.Kept) != 0 {
		t.Fatalf("kept = %+v, want empty", pass.Acceptance.Captures.Kept)
	}
	gotIgnored := map[string]string{}
	for _, ig := range pass.Acceptance.Captures.Ignored {
		gotIgnored[ig.Name] = ig.Reason
	}
	for _, wantName := range []string{"notes.txt", "corrupt.png", "link.png", "sub/nested.png"} {
		reason, ok := gotIgnored[wantName]
		if !ok || strings.TrimSpace(reason) == "" {
			t.Fatalf("ignored = %+v, want non-empty reason for %q", pass.Acceptance.Captures.Ignored, wantName)
		}
	}

	// Only acceptance-1.ndjson should remain in RunDir: no custody dir and no staging dir.
	entries, err := os.ReadDir(in.RunDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "acceptance-1.ndjson" {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("RunDir entries = %v, want only [acceptance-1.ndjson]", names)
	}
}

func TestVerifyTwoRunsOnChangedTreeIsolateCaptures(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	pngBytes, pngSum := testSamplePNG(t)
	srcPNG := filepath.Join(p.Aux, "sample.png")
	if err := os.WriteFile(srcPNG, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(p.Aux, "run")

	p.Config.Acceptance.Run = fmt.Sprintf(
		`cp %s "$KOGEN_CAPTURE_DIR/shot.png"; cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
		shellQuote(srcPNG),
		shellQuote(p.Green),
	)
	s1, _ := p.session()
	in1 := p.input(1)
	in1.RunDir = runDir
	pass1, err := Verify(context.Background(), s1, in1)
	if err != nil || !pass1.Green {
		t.Fatalf("run 1: pass=%+v err=%v", pass1, err)
	}
	raw1Before, err := json.Marshal(pass1)
	if err != nil {
		t.Fatal(err)
	}
	keptPath := pass1.Acceptance.Captures.Kept[0].Path

	// Change tree and run again without writing captures.
	p.write("app.txt", "green-2\n")
	p.commit("second tree")
	p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green))
	s2, _ := p.session()
	in2 := p.input(2)
	in2.RunDir = runDir
	pass2, err := Verify(context.Background(), s2, in2)
	if err != nil || !pass2.Green {
		t.Fatalf("run 2: pass=%+v err=%v", pass2, err)
	}
	if pass1.Tree == pass2.Tree {
		t.Fatalf("expected different trees, both %s", pass1.Tree)
	}
	if pass2.Acceptance.Captures != nil {
		t.Fatalf("run 2 captures = %+v, want nil", pass2.Acceptance.Captures)
	}

	raw1After, err := json.Marshal(pass1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw1Before, raw1After) {
		t.Fatalf("run 1 serialized record changed after run 2")
	}
	stored, err := os.ReadFile(keptPath)
	if err != nil {
		t.Fatalf("run 1 custody file %q missing after run 2: %v", keptPath, err)
	}
	sum := sha256.Sum256(stored)
	if hex.EncodeToString(sum[:]) != pngSum {
		t.Fatalf("run 1 custody file hash changed: got %s, want %s", hex.EncodeToString(sum[:]), pngSum)
	}
}

func TestVerifyNoCaptureOmitsCapturesField(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green))
	s, _ := p.session()
	in := p.input(1)
	in.RunDir = filepath.Join(p.Aux, "run")

	pass, err := Verify(context.Background(), s, in)
	if err != nil || !pass.Green {
		t.Fatalf("Verify: pass=%+v err=%v", pass, err)
	}
	if pass.Acceptance.Captures != nil {
		t.Fatalf("Captures = %+v, want nil", pass.Acceptance.Captures)
	}

	raw, err := json.Marshal(pass)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Acceptance map[string]any `json:"acceptance"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	gotKeys := make([]string, 0, len(m.Acceptance))
	for k := range m.Acceptance {
		gotKeys = append(gotKeys, k)
	}
	slices.Sort(gotKeys)
	wantKeys := []string{"binding_problems", "failed", "output", "passed", "problems", "scenarios", "status"}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("acceptance JSON keys = %v, want %v", gotKeys, wantKeys)
	}

	// Empty AcceptanceCaptures struct is also omitted on MarshalJSON.
	pass.Acceptance.Captures = &AcceptanceCaptures{}
	rawEmpty, err := json.Marshal(pass)
	if err != nil {
		t.Fatal(err)
	}
	var mEmpty struct {
		Acceptance map[string]any `json:"acceptance"`
	}
	if err := json.Unmarshal(rawEmpty, &mEmpty); err != nil {
		t.Fatal(err)
	}
	if _, ok := mEmpty.Acceptance["captures"]; ok {
		t.Fatalf("empty AcceptanceCaptures should be omitted from JSON, got %s", rawEmpty)
	}
}

func TestVerifyCaptureDirPlacementAndFallback(t *testing.T) {
	t.Parallel()

	t.Run("outside checkout next to report", func(t *testing.T) {
		t.Parallel()
		p := newProj(t)
		traceFile := filepath.Join(p.Aux, "env.txt")
		p.Config.Acceptance.Run = fmt.Sprintf(
			`{ printf 'capture=%%s\n' "$KOGEN_CAPTURE_DIR"; printf 'report=%%s\n' "$KOGEN_ACCEPTANCE_REPORT"; printf 'cwd=%%s\n' "$(pwd)"; if [ -d "$KOGEN_CAPTURE_DIR" ] && [ -z "$(ls -A "$KOGEN_CAPTURE_DIR")" ]; then printf 'empty_dir=true\n'; else printf 'empty_dir=false\n'; fi; } > %s; cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
			shellQuote(traceFile),
			shellQuote(p.Green),
		)
		s, _ := p.session()
		in := p.input(1)
		in.RunDir = filepath.Join(p.Aux, "run")

		pass, err := Verify(context.Background(), s, in)
		if err != nil || !pass.Green {
			t.Fatalf("Verify: pass=%+v err=%v", pass, err)
		}
		kv := parseKeyValues(t, traceFile)
		if kv["empty_dir"] != "true" {
			t.Fatalf("KOGEN_CAPTURE_DIR was not an empty directory: %+v", kv)
		}
		if filepath.Clean(filepath.Dir(kv["capture"])) != filepath.Clean(filepath.Dir(kv["report"])) {
			t.Fatalf("capture dir %q is not next to report %q", kv["capture"], kv["report"])
		}
		if pathInsideDir(kv["capture"], p.Root) || pathInsideDir(kv["capture"], kv["cwd"]) {
			t.Fatalf("capture dir %q is inside checkout %q or scratch %q", kv["capture"], p.Root, kv["cwd"])
		}
		if _, err := os.Stat(kv["capture"]); !os.IsNotExist(err) {
			t.Fatalf("staging capture dir %q still exists after Verify", kv["capture"])
		}
	})

	t.Run("report inside checkout falls back to temp dir", func(t *testing.T) {
		t.Parallel()
		p := newProj(t)
		traceFile := filepath.Join(p.Aux, "env.txt")
		p.Config.Acceptance.Run = fmt.Sprintf(
			`{ printf 'capture=%%s\n' "$KOGEN_CAPTURE_DIR"; if [ -d "$KOGEN_CAPTURE_DIR" ] && [ -z "$(ls -A "$KOGEN_CAPTURE_DIR")" ]; then printf 'empty_dir=true\n'; else printf 'empty_dir=false\n'; fi; } > %s; cp %s "$KOGEN_ACCEPTANCE_REPORT"`,
			shellQuote(traceFile),
			shellQuote(p.Green),
		)
		s, _ := p.session()
		in := p.input(1)
		in.RunDir = filepath.Join(p.Root, ".kogen", "local", "run")

		_, err := Verify(context.Background(), s, in)
		if err != nil {
			t.Fatalf("Verify returned error: %v", err)
		}
		kv := parseKeyValues(t, traceFile)
		if kv["empty_dir"] != "true" {
			t.Fatalf("KOGEN_CAPTURE_DIR was not an empty directory: %+v", kv)
		}
		if pathInsideDir(kv["capture"], p.Root) {
			t.Fatalf("capture dir %q must fall back outside checkout %q", kv["capture"], p.Root)
		}
		if !pathInsideDir(kv["capture"], os.TempDir()) {
			t.Fatalf("capture dir %q should be inside temp dir %q", kv["capture"], os.TempDir())
		}
		if _, err := os.Stat(kv["capture"]); !os.IsNotExist(err) {
			t.Fatalf("staging capture dir %q still exists after Verify", kv["capture"])
		}
	})
}

func parseKeyValues(t *testing.T, path string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	kv := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			kv[k] = v
		}
	}
	return kv
}

// verifyInCheckoutRunDir runs one pass whose run folder is inside the checkout, as a
// Build does. The acceptance command writes pngBytes as shot.png and then runs after.
func verifyInCheckoutRunDir(t *testing.T, p *proj, n int, pngBytes []byte, after string) (Pass, string) {
	t.Helper()
	src := filepath.Join(p.Aux, fmt.Sprintf("source-%d.png", n))
	if err := os.WriteFile(src, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	p.Config.Acceptance.Run = fmt.Sprintf(`cp %s "$KOGEN_CAPTURE_DIR/shot.png"; %s`, shellQuote(src), after)
	s, _ := p.session()
	in := p.input(n)
	in.RunDir = filepath.Join(p.Root, ".kogen", "local", "run")
	pass, err := Verify(context.Background(), s, in)
	if err != nil {
		t.Fatalf("Verify pass %d returned error: %v", n, err)
	}
	return pass, in.RunDir
}

// checkKeptInRunDir requires one kept capture inside runDir holding want.
func checkKeptInRunDir(t *testing.T, pass Pass, runDir string, want []byte) KeptCapture {
	t.Helper()
	if pass.Acceptance == nil || pass.Acceptance.Captures == nil || len(pass.Acceptance.Captures.Kept) != 1 {
		t.Fatalf("got acceptance %+v, want one kept capture", pass.Acceptance)
	}
	kept := pass.Acceptance.Captures.Kept[0]
	if !pathInsideDir(kept.Path, runDir) {
		t.Fatalf("got kept path %q, want a path inside run folder %q", kept.Path, runDir)
	}
	got, err := os.ReadFile(kept.Path)
	if err != nil {
		t.Fatalf("got error %v reading the kept file, want the file", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got other bytes in %q, want the bytes the command wrote", kept.Path)
	}
	return kept
}

func TestVerifyKeepsCaptureInRunDirInsideCheckout(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	pngBytes, _ := testSamplePNG(t)

	pass, runDir := verifyInCheckoutRunDir(t, p, 1, pngBytes, fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green)))
	if !pass.Green {
		t.Fatalf("got pass %+v, want green", pass)
	}
	checkKeptInRunDir(t, pass, runDir, pngBytes)
}

func TestVerifyRunDirInsideCheckoutLeavesNoCaptureInTemp(t *testing.T) {
	tmp := isolateTmp(t)
	p := newProj(t)
	pngBytes, _ := testSamplePNG(t)

	pass, _ := verifyInCheckoutRunDir(t, p, 1, pngBytes, fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green)))
	if !pass.Green {
		t.Fatalf("got pass %+v, want green", pass)
	}
	if got := leftovers(t, tmp, "captures-"); len(got) != 0 {
		t.Fatalf("got temp folder entries %v, want none starting with captures-", got)
	}
}

func TestVerifyTimedOutRunKeepsCaptureInRunDirInsideCheckout(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	p.Config.Acceptance.Timeout = 3 * time.Second
	p.Config.Acceptance.TimeoutExplicit = true
	pngBytes, _ := testSamplePNG(t)

	pass, runDir := verifyInCheckoutRunDir(t, p, 1, pngBytes, "sleep 60")
	if pass.Acceptance == nil || !strings.HasPrefix(strings.Join(pass.Acceptance.Problems, "\n"), "acceptance timed out after ") {
		t.Fatalf("got acceptance %+v, want a time-out problem", pass.Acceptance)
	}
	checkKeptInRunDir(t, pass, runDir, pngBytes)
}

func TestVerifyTwoPassesKeepTwoCapturesInRunDirInsideCheckout(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	first, _ := testSamplePNG(t)
	var second bytes.Buffer
	if err := png.Encode(&second, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	report := fmt.Sprintf(`cp %s "$KOGEN_ACCEPTANCE_REPORT"`, shellQuote(p.Green))

	pass1, runDir := verifyInCheckoutRunDir(t, p, 1, first, report)
	p.write("app.txt", "green-2\n")
	p.commit("second tree")
	pass2, _ := verifyInCheckoutRunDir(t, p, 2, second.Bytes(), report)

	// Both kept files are read after the second pass, so an overwritten copy shows.
	kept1 := checkKeptInRunDir(t, pass1, runDir, first)
	kept2 := checkKeptInRunDir(t, pass2, runDir, second.Bytes())
	if kept1.Path == kept2.Path {
		t.Fatalf("got path %q twice, want two files", kept1.Path)
	}
	if kept1.Tree != pass1.Tree || kept2.Tree != pass2.Tree || kept1.Tree == kept2.Tree {
		t.Fatalf("got trees %q and %q, want %q and %q", kept1.Tree, kept2.Tree, pass1.Tree, pass2.Tree)
	}
}
