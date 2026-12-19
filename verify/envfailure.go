package verify

import "strings"

// goTestTimeoutPanic begins the line the Go test binary prints when its own timeout fires.
const goTestTimeoutPanic = "panic: test timed out after "

// modelAuthPhrase is the text printed when the model command-line tool a check calls is
// not authenticated in the verification environment.
const modelAuthPhrase = "Check authentication and model access"

// shellNotFoundSuffix ends the line a shell prints when it cannot find a named command,
// as in "sh: 1: cargo: command not found".
const shellNotFoundSuffix = ": command not found"

// dashNotFoundSuffix ends the line the dash shell (sh on Debian and Ubuntu) prints when it
// cannot find a named command, as in "sh: 1: cargo: not found".
const dashNotFoundSuffix = ": not found"

// launcherNotFoundSuffix ends the line the process launcher prints when an executable
// file is not in the search path, as in `exec: "cargo": executable file not found in $PATH`.
const launcherNotFoundSuffix = `": executable file not found in $PATH`

// networkFailurePhrases are the texts printed when the host cannot reach a package or
// module proxy while fetching dependencies: a failed name lookup, a refused or reset
// connection, a dial or TLS handshake timeout, or an unreachable network.
var networkFailurePhrases = []string{
	"no such host",
	"connection refused",
	"connection reset by peer",
	"i/o timeout",
	"TLS handshake timeout",
	"Could not resolve host",
	"Temporary failure in name resolution",
	"Network is unreachable",
	"getaddrinfo EAI_AGAIN",
	"ETIMEDOUT",
	"connect: no route to host",
}

// isDashNotFound reports whether line is "sh: ", a decimal number, ": ", a nonempty
// command name and ": not found".
func isDashNotFound(line string) bool {
	rest, ok := strings.CutPrefix(line, "sh: ")
	if !ok {
		return false
	}
	num, rest, ok := strings.Cut(rest, ": ")
	if !ok || num == "" || strings.Trim(num, "0123456789") != "" {
		return false
	}
	name, ok := strings.CutSuffix(rest, dashNotFoundSuffix)
	return ok && name != ""
}

// isEnvNotFound reports whether line is the env program's missing-command line:
// "env: ", a nonempty command name (unquoted or wrapped in matching single quotes)
// and ": No such file or directory".
func isEnvNotFound(line string) bool {
	rest, ok := strings.CutPrefix(line, "env: ")
	if !ok {
		return false
	}
	name, ok := strings.CutSuffix(rest, ": No such file or directory")
	if !ok || name == "" {
		return false
	}
	if strings.HasPrefix(name, "'") || strings.HasSuffix(name, "'") {
		if len(name) < 2 || !strings.HasPrefix(name, "'") || !strings.HasSuffix(name, "'") {
			return false
		}
		name = name[1 : len(name)-1]
	}
	return name != ""
}

func containsAny(line string, phrases []string) bool {
	for _, p := range phrases {
		if strings.Contains(line, p) {
			return true
		}
	}
	return false
}

// EnvFailure reports the first timeout, host resource, unauthenticated model tool,
// dependency download network or missing command failure line from a nonzero check
// result, trimmed of surrounding whitespace. Zero status or no match is none.
func EnvFailure(r CommandResult) (string, bool) {
	if r.Status == 0 {
		return "", false
	}
	inTest := false
	for _, raw := range strings.Split(r.Output, "\n") {
		raw = strings.TrimSuffix(raw, "\r")
		if strings.HasPrefix(raw, "--- ") {
			inTest = strings.HasPrefix(raw, "--- FAIL:")
		} else if raw == "FAIL" || strings.HasPrefix(raw, "FAIL\t") || raw == "exit status 1" {
			inTest = false
		}
		line := strings.TrimSpace(raw)
		// The Go test binary prints its own timeout panic unindented; an indented
		// timeout-looking line inside a failing test is text the test logged.
		if strings.HasPrefix(raw, goTestTimeoutPanic) || (!inTest && strings.HasPrefix(line, goTestTimeoutPanic)) {
			return line, true
		}
		if inTest {
			continue
		}
		lower := strings.ToLower(line)
		if lower == "disk quota exceeded" || strings.HasSuffix(lower, ": disk quota exceeded") ||
			line == "EDQUOT" || strings.HasSuffix(line, " code EDQUOT") ||
			strings.Contains(line, "no space left on device") ||
			strings.Contains(line, "cannot allocate memory") ||
			strings.Contains(line, "out of memory") ||
			strings.Contains(line, "Out of memory: Killed process") ||
			strings.Contains(line, "too many open files") ||
			strings.Contains(line, modelAuthPhrase) ||
			containsAny(line, networkFailurePhrases) {
			return line, true
		}
		// The suffix follows the name of the command the shell could not find.
		if prefix, ok := strings.CutSuffix(line, shellNotFoundSuffix); ok && prefix != "" {
			return line, true
		}
		if isEnvNotFound(line) {
			return line, true
		}
		if isDashNotFound(line) {
			return line, true
		}
		if strings.Contains(line, `exec: "`) && strings.HasSuffix(line, launcherNotFoundSuffix) {
			return line, true
		}
	}
	return "", false
}
