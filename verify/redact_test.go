package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactorMasksKnownAndLabeledSecrets(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	creds := filepath.Join(home, ".kogen", "credentials")
	if err := os.MkdirAll(creds, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(creds, "anthropic.json"), []byte(`{"provider":"anthropic","api_key":"cred-secret-value"}`), 0o600)
	r := NewRedactor([]string{"MY_API_TOKEN=env-secret-value", "Db_Password=pw-secret-value", "PATH=/usr/bin", "EMPTY_SECRET=", "SHORT_KEY=ab"}, home)
	for _, tc := range []struct{ in, out string }{
		{"a env-secret-value b", "a " + Redacted + " b"},
		{"pw-secret-value and cred-secret-value", Redacted + " and " + Redacted},
		{"Authorization: Bearer abc.def-123", "Authorization: Bearer " + Redacted},
		{"curl -H 'authorization: Basic Zm9vOmJhcg=='", "curl -H 'authorization: Basic " + Redacted + "'"},
		{"got bearer abcdef123456 here", "got bearer " + Redacted + " here"},
		{"api_key=xyz123 password: hunter2", "api_key=" + Redacted + " password: " + Redacted},
		{`{"client_secret": "s3cr3t"}`, `{"client_secret": ` + Redacted + `}`},
		{"tool --token abc123 --verbose", "tool --token " + Redacted + " --verbose"},
		{"PATH=/usr/bin ab EMPTY harmless output", "PATH=/usr/bin ab EMPTY harmless output"},
	} {
		if got := r.Redact(tc.in); got != tc.out {
			t.Errorf("Redact(%q) = %q, want %q", tc.in, got, tc.out)
		}
	}
	if got := r.Redact("x \xff y"); got != "x \uFFFD y" {
		t.Errorf("invalid UTF-8 became %q", got)
	}
	if got := (*Redactor)(nil).Redact("password=abc12345"); got != "password="+Redacted {
		t.Errorf("a nil Redactor masks %q", got)
	}
}

func TestRedactorKnowsOnlyValuesOfAtLeast8Bytes(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	creds := filepath.Join(home, ".kogen", "credentials")
	if err := os.MkdirAll(creds, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(creds, "login.json"), []byte(`{"api_key":"saved07","token":"saved008"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, in, want string
		env            []string
		home           string
	}{
		{name: "environment 7 bytes", env: []string{"A_TOKEN=abcdefg"}, in: "abcdefg", want: "abcdefg"},
		{name: "environment 8 bytes", env: []string{"B_TOKEN=hijklmno"}, in: "hijklmno", want: Redacted},
		{name: "saved login 7 bytes", home: home, in: "saved07", want: "saved07"},
		{name: "saved login 8 bytes", home: home, in: "saved008", want: Redacted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NewRedactor(tc.env, tc.home).Redact(tc.in); got != tc.want {
				t.Errorf("Redact(%q): got %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestRedactorMasksCompleteQuotedValues(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in, want string }{
		{"json escaped quote", `{"client_secret": "abc\"fixtureTail", "ok": 1}`, `{"client_secret": [REDACTED], "ok": 1}`},
		{"option escaped quote", `tool --token "abc\"fixtureTail" next`, `tool --token [REDACTED] next`},
		{"missing close", `password="abc\"fixtureTail`, `password=[REDACTED]`},
		{"odd backslashes", `password="abc\\\"fixtureTail" next`, `password=[REDACTED] next`},
		{"even backslashes", `password="abc\\" next fixtureTail`, `password=[REDACTED] next fixtureTail`},
		{"ordinary values", `api_key='abc"d' note="plain" name: bare  password:   hunter2  tail`, `api_key=[REDACTED] note="plain" name: bare  password:   [REDACTED]  tail`},
	}
	r := NewRedactor(nil, "")
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := r.Redact(tc.in); got != tc.want {
				t.Errorf("Redact(%q) = %q; expected %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestRedactionPrecedesTheBounds(t *testing.T) {
	t.Parallel()
	r := NewRedactor([]string{"X_SECRET=SECRET-VALUE-0123456789"}, "")
	// The secret begins 10 bytes before the 4096-byte head Cut keeps.
	text := strings.Repeat("a", 4086) + "SECRET-VALUE-0123456789" + strings.Repeat("b", 30000)
	bounded := Diagnostic(r.Redact(text))
	if strings.Contains(bounded, "SECRET-VALUE") || strings.Contains(bounded, "0123456789") {
		t.Errorf("a bound split the secret and leaked part of it: %q", bounded[4050:4140])
	}
	if !strings.Contains(Diagnostic(text), "SECRET-VALUE") {
		t.Log("without redaction the cut keeps part of the secret, as the order of operations requires")
	}
}
