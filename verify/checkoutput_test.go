package verify

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func TestSelectCheckOutput(t *testing.T) {
	t.Parallel()

	timeoutLines := []string{
		"panic: test timed out after 10m0s",
		"running tests:",
		"\tTestSlowIntegration (9m59s)",
		"\tTestOtherSlow (4m12s)",
		"",
	}
	for i := 0; i < 3000; i++ {
		timeoutLines = append(timeoutLines, fmt.Sprintf("goroutine %d [select]:", i+1))
	}
	timeoutLines = append(timeoutLines, "FAIL\texample.com/pkg\t600.012s")
	timeoutOut := strings.Join(timeoutLines, "\n")

	compilerLines := []string{"main.go:42:15: undefined: missingHelper"}
	for i := 0; i < 200; i++ {
		compilerLines = append(compilerLines, fmt.Sprintf("build noise line %03d %s", i+1, strings.Repeat("n", 90)))
	}
	compilerOut := strings.Join(compilerLines, "\n")

	noMatchLines := make([]string, 500)
	for i := range noMatchLines {
		noMatchLines[i] = fmt.Sprintf("progress line %03d %s", i+1, strings.Repeat("p", 50))
	}
	noMatchOut := strings.Join(noMatchLines, "\n")

	shortLines := make([]string, 200)
	for i := range shortLines {
		shortLines[i] = fmt.Sprintf("short line %03d", i+1)
	}
	shortOut := strings.Join(shortLines, "\n")

	manyErrors := make([]string, 0, 1200)
	for i := 0; i < 1200; i++ {
		if i%10 == 0 {
			manyErrors = append(manyErrors, fmt.Sprintf("pkg/file_%04d.go:%d:2: error number %d", i, i+1, i/10))
		} else {
			manyErrors = append(manyErrors, fmt.Sprintf("detail line %04d %s", i, strings.Repeat("d", 40)))
		}
	}
	manyErrorsOut := strings.Join(manyErrors, "\n")

	midErrorLines := make([]string, 400)
	for i := range midErrorLines {
		midErrorLines[i] = fmt.Sprintf("log line %03d %s", i+1, strings.Repeat("x", 60))
	}
	midErrorLines[150] = "context before 1"
	midErrorLines[151] = "context before 2"
	midErrorLines[152] = "--- FAIL: TestMiddleCase (0.04s)"
	midErrorLines[153] = "context after 1"
	midErrorLines[154] = "context after 2"
	midErrorLines[155] = "context after 3"
	midErrorOut := strings.Join(midErrorLines, "\n")

	cases := []struct {
		name      string
		output    string
		maxBytes  int
		wantAll   []string
		wantExact string
	}{
		{
			name:     "go test timeout keeps panic running tests and tail",
			output:   timeoutOut,
			maxBytes: 15000,
			wantAll: []string{
				"panic: test timed out after 10m0s",
				"running tests:",
				"TestSlowIntegration (9m59s)",
				"TestOtherSlow (4m12s)",
				"[... ",
				"lines omitted ...]",
				"FAIL\texample.com/pkg\t600.012s",
			},
		},
		{
			name:     "compiler error followed by 200 lines keeps error",
			output:   compilerOut,
			maxBytes: 15000,
			wantAll: []string{
				"main.go:42:15: undefined: missingHelper",
				"[... ",
				"lines omitted ...]",
				"build noise line 200",
			},
		},
		{
			name:     "500 unrecognised lines keeps head tail and omission count",
			output:   noMatchOut,
			maxBytes: 8000,
			wantAll: []string{
				"progress line 001",
				"progress line 500",
				"[... ",
				"lines omitted ...]",
			},
		},
		{
			name:      "200 short lines shown whole",
			output:    shortOut,
			maxBytes:  15000,
			wantExact: shortOut,
		},
		{
			name:     "many errors keep first and last ones",
			output:   manyErrorsOut,
			maxBytes: 4000,
			wantAll: []string{
				"error number 0",
				"error number 119",
				"[... ",
				"lines omitted ...]",
			},
		},
		{
			name:     "middle failure keeps surrounding context",
			output:   midErrorOut,
			maxBytes: 4000,
			wantAll: []string{
				"context before 1",
				"context before 2",
				"--- FAIL: TestMiddleCase (0.04s)",
				"context after 1",
				"context after 2",
				"context after 3",
				"log line 400",
			},
		},
		{
			name:      "empty output stays empty",
			output:    "",
			maxBytes:  1024,
			wantExact: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := selectCheckOutput(tc.output, tc.maxBytes)
			if indentedSize(got) > tc.maxBytes {
				t.Fatalf("got indented size %d, want <= %d", indentedSize(got), tc.maxBytes)
			}
			if tc.wantExact != "" || tc.output == "" {
				if got != tc.wantExact {
					t.Fatalf("got %q, want %q", got, tc.wantExact)
				}
				return
			}
			for _, want := range tc.wantAll {
				if !strings.Contains(got, want) {
					t.Errorf("got output missing %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestSelectCheckOutputNoMatchExactOmittedCount(t *testing.T) {
	t.Parallel()
	lines := make([]string, 500)
	for i := range lines {
		lines[i] = fmt.Sprintf("item-%03d-%s", i+1, strings.Repeat("z", 40))
	}
	got := selectCheckOutput(strings.Join(lines, "\n"), 4000)
	var omitted int
	markerStart := strings.Index(got, "[... ")
	if markerStart < 0 {
		t.Fatalf("got no omission marker in %q", got)
	}
	if _, err := fmt.Sscanf(got[markerStart:], "[... %d lines omitted ...]", &omitted); err != nil {
		t.Fatalf("parse omission marker %q: %v", got[markerStart:], err)
	}
	keptLines := 0
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "item-") {
			keptLines++
		}
	}
	if keptLines+omitted != 500 {
		t.Fatalf("got kept=%d omitted=%d (sum=%d), want sum=500", keptLines, omitted, keptLines+omitted)
	}
}

func TestFeedbackTwoLongFailingChecks(t *testing.T) {
	t.Parallel()
	makeOutput := func(tag string) string {
		lines := []string{
			fmt.Sprintf("panic: test timed out after 10m0s"),
			"running tests:",
			fmt.Sprintf("\tTest%s (9m59s)", tag),
		}
		for i := 0; i < 3000; i++ {
			lines = append(lines, fmt.Sprintf("goroutine %s-%d [running]: %s", tag, i, strings.Repeat("g", 40)))
		}
		lines = append(lines, fmt.Sprintf("FAIL\texample.com/%s\t600.001s", tag))
		return strings.Join(lines, "\n")
	}
	p := Pass{
		N:     1,
		Clean: true,
		Checks: []CommandResult{
			{Name: "alpha", Command: "go test ./alpha", Status: 2, Output: makeOutput("Alpha")},
			{Name: "beta", Command: "go test ./beta", Status: 3, Output: makeOutput("Beta")},
		},
		Failing: []string{"alpha", "beta"},
	}
	got := p.Feedback("accept", "finish")
	if len(got) > feedbackBudget {
		t.Fatalf("got feedback len %d, want <= %d", len(got), feedbackBudget)
	}
	for _, want := range []string{
		"check alpha (go test ./alpha): failed, exit status 2",
		"TestAlpha (9m59s)",
		"check beta (go test ./beta): failed, exit status 3",
		"TestBeta (9m59s)",
		"lines omitted ...]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("got feedback missing %q:\n%s", want, got)
		}
	}
}

func TestFeedbackKeepsOutputPathOutsideJSON(t *testing.T) {
	t.Parallel()
	p := Pass{
		N:     1,
		Clean: true,
		Model: ModelNone,
		Checks: []CommandResult{
			{Name: "lint", Command: "lint", Status: 1, Output: "lint error", OutputPath: "/tmp/example/check-1-lint.log"},
		},
		Failing: []string{"lint"},
	}
	got := p.Feedback("accept", "finish")
	if !strings.Contains(got, "full output: /tmp/example/check-1-lint.log") {
		t.Fatalf("got feedback missing full output path:\n%s", got)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "OutputPath") || strings.Contains(string(raw), "output_path") || strings.Contains(string(raw), "check-1-lint.log") {
		t.Fatalf("got pass JSON containing output path: %s", raw)
	}
}

func TestVerifySavesMaskedFullOutputForFailedChecks(t *testing.T) {
	t.Parallel()
	secretValue := "envSecretValue998877"
	cases := []struct {
		name      string
		lines     func() []string
		wantInFB  []string
		wantInLog []string
	}{
		{
			name: "go test timeout",
			lines: func() []string {
				out := []string{
					"panic: test timed out after 10m0s",
					"running tests:",
					"\tTestTimeoutWithSecret (9m59s)",
					"env=" + secretValue + " password=inlineSecret123",
				}
				for i := 0; i < 3000; i++ {
					out = append(out, fmt.Sprintf("goroutine %d [running]: frame", i+1))
				}
				out = append(out, "FAIL\texample.com/pkg\t600.001s")
				return out
			},
			wantInFB:  []string{"panic: test timed out after 10m0s", "TestTimeoutWithSecret (9m59s)"},
			wantInLog: []string{"panic: test timed out after 10m0s", "goroutine 1500 [running]: frame", "goroutine 3000 [running]: frame"},
		},
		{
			name: "compiler error",
			lines: func() []string {
				out := []string{
					"pkg/main.go:19:7: undefined: missingFn",
					"Authorization: Bearer bearerSecret98765",
				}
				for i := 0; i < 200; i++ {
					out = append(out, fmt.Sprintf("extra compiler output %03d", i+1))
				}
				return out
			},
			wantInFB:  []string{"pkg/main.go:19:7: undefined: missingFn"},
			wantInLog: []string{"pkg/main.go:19:7: undefined: missingFn", "extra compiler output 100", "extra compiler output 200"},
		},
		{
			name: "no recognised failure line",
			lines: func() []string {
				out := make([]string, 500)
				for i := range out {
					out[i] = fmt.Sprintf("plain output line %03d %s", i+1, strings.Repeat("q", 50))
				}
				out[250] = "token=" + secretValue
				return out
			},
			wantInFB:  []string{"plain output line 001", "plain output line 500", "lines omitted ...]"},
			wantInLog: []string{"plain output line 001", "plain output line 250", "plain output line 500"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProj(t)
			outputFile := filepath.Join(p.Aux, "check-output.txt")
			if err := os.WriteFile(outputFile, []byte(strings.Join(tc.lines(), "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			p.Config.Checks = []project.Check{
				{Name: "failing/check", Run: fmt.Sprintf("cat %s; exit 1", shellQuote(outputFile))},
			}
			in := p.input(1)
			in.RunDir = filepath.Join(p.Aux, "run")
			in.Log = &memLog{}
			in.Evidence = newEvidence()
			red := NewRedactor([]string{"API_TOKEN=" + secretValue}, "")
			ctx := NewAttempt(p.Root, fixtureSlug, red).Into(context.Background())
			s := sys.New()
			pass, err := Verify(ctx, s, in)
			if err != nil {
				t.Fatalf("got Verify err = %v, want nil", err)
			}
			if pass.Green {
				t.Fatalf("got pass.Green = true, want false")
			}
			if len(pass.Checks) != 1 || pass.Checks[0].OutputPath == "" {
				t.Fatalf("got checks = %+v, want OutputPath set", pass.Checks)
			}
			logPath := pass.Checks[0].OutputPath
			if !filepath.IsAbs(logPath) {
				t.Fatalf("got relative OutputPath %q, want absolute", logPath)
			}
			fb := pass.Feedback(p.Config.Acceptance.Run, "finish")
			if len(fb) > feedbackBudget {
				t.Fatalf("got feedback len %d, want <= %d", len(fb), feedbackBudget)
			}
			if !strings.Contains(fb, logPath) {
				t.Fatalf("got feedback missing log path %q:\n%s", logPath, fb)
			}
			for _, want := range tc.wantInFB {
				if !strings.Contains(fb, want) {
					t.Errorf("got feedback missing %q:\n%s", want, fb)
				}
			}
			for _, secret := range []string{secretValue, "inlineSecret123", "bearerSecret98765"} {
				if strings.Contains(fb, secret) {
					t.Errorf("got secret %q leaked in feedback", secret)
				}
			}
			rawLog, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatalf("read full output file %q: %v", logPath, err)
			}
			logText := string(rawLog)
			for _, want := range tc.wantInLog {
				if !strings.Contains(logText, want) {
					t.Errorf("got full output file missing %q", want)
				}
			}
			for _, secret := range []string{secretValue, "inlineSecret123", "bearerSecret98765"} {
				if strings.Contains(logText, secret) {
					t.Errorf("got secret %q leaked in full output file", secret)
				}
			}
		})
	}
}

func TestVerifySameFailureAcrossPassesGivesIdenticalFeedback(t *testing.T) {
	t.Parallel()
	p := newProj(t)
	lines := []string{
		"pkg/main.go:19:7: undefined: missingFn",
	}
	for i := 0; i < 400; i++ {
		lines = append(lines, fmt.Sprintf("extra output line %03d %s", i+1, strings.Repeat("x", 50)))
	}
	outputFile := filepath.Join(p.Aux, "check-output.txt")
	fullOutput := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(outputFile, []byte(fullOutput), 0o600); err != nil {
		t.Fatal(err)
	}
	p.Config.Checks = []project.Check{
		{Name: "failing/check", Run: fmt.Sprintf("cat %s; exit 1", shellQuote(outputFile))},
	}
	runDir := filepath.Join(p.Aux, "run")
	s := sys.New()
	ctx := NewAttempt(p.Root, fixtureSlug, nil).Into(context.Background())

	runPass := func(n int) (Pass, string) {
		t.Helper()
		in := p.input(n)
		in.RunDir = runDir
		in.Log = &memLog{}
		in.Evidence = newEvidence()
		pass, err := Verify(ctx, s, in)
		if err != nil {
			t.Fatalf("pass %d: got Verify err = %v, want nil", n, err)
		}
		if pass.Green {
			t.Fatalf("pass %d: got pass.Green = true, want false", n)
		}
		return pass, pass.Feedback(p.Config.Acceptance.Run, "finish")
	}

	pass1, fb1 := runPass(1)
	pass2, fb2 := runPass(2)

	body := func(fb string) string {
		_, rest, ok := strings.Cut(fb, "\n")
		if !ok {
			t.Fatalf("got feedback without newline: %q", fb)
		}
		return rest
	}

	if got, want := body(fb2), body(fb1); got != want {
		t.Fatalf("got pass 2 feedback body:\n%s\nwant identical to pass 1:\n%s", got, want)
	}
	if len(pass1.Checks) != 1 || len(pass2.Checks) != 1 {
		t.Fatalf("got checks len %d and %d, want 1", len(pass1.Checks), len(pass2.Checks))
	}
	logPath := pass2.Checks[0].OutputPath
	if logPath == "" || logPath != pass1.Checks[0].OutputPath {
		t.Fatalf("got output paths %q and %q, want same non-empty path", pass1.Checks[0].OutputPath, logPath)
	}
	if got, want := filepath.Base(logPath), "check-failing_check.log"; got != want {
		t.Fatalf("got log filename %q, want %q", got, want)
	}
	if !strings.Contains(fb2, "full output: "+logPath) {
		t.Fatalf("got feedback missing full output path %q:\n%s", logPath, fb2)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read full output file %q: %v", logPath, err)
	}
	if got := string(raw); got != fullOutput {
		t.Fatalf("got full output len %d, want %d", len(got), len(fullOutput))
	}
}
