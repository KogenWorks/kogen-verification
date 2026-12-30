package verify

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const feedbackBudget = 16384
const minCheckBudget = 2048

type lineRange struct {
	start int
	end   int
}

var failureLinePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(?:panic|fatal error):`),
	regexp.MustCompile(`(?i)^\s*running tests:\s*$`),
	regexp.MustCompile(`(?i)\btest timed out after\b`),
	regexp.MustCompile(`(?i)\btimed out after\b`),
	regexp.MustCompile(`\b(?:SIGABRT|SIGSEGV|SIGKILL|SIGTERM)\b`),
	regexp.MustCompile(`^\s*--- FAIL:`),
	regexp.MustCompile(`^FAIL(?:\t| |$)`),
	regexp.MustCompile(`^\s*FAILED\b`),
	regexp.MustCompile(`^\s*test .+ \.\.\. FAILED\b`),
	regexp.MustCompile(`^\s*[✕✗]\s`),
	regexp.MustCompile(`\bAssertionError\b`),
	regexp.MustCompile(`^\s*\d+\) test `),
	regexp.MustCompile(`^\s*\*\* \(`),
	regexp.MustCompile(`^\s*Traceback \(most recent call last\):`),
	regexp.MustCompile(`^\s*[\w./\\-]+:\d+(?::\d+)?:\s`),
	regexp.MustCompile(`^\s*error(?:\[E\d+\]| TS\d+)?:`),
	regexp.MustCompile(`^\s*Error:`),
	regexp.MustCompile(`^\s*ERROR:`),
	regexp.MustCompile(`^\s*fatal:`),
	regexp.MustCompile(`^\s*\d+:\d+\s+error\s`),
}

func isFailureLine(line string) bool {
	for _, re := range failureLinePatterns {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

func omissionMarker(n int) string {
	return fmt.Sprintf("[... %d lines omitted ...]", n)
}

func mergeRanges(ranges []lineRange) []lineRange {
	if len(ranges) <= 1 {
		return slices.Clone(ranges)
	}
	sorted := slices.Clone(ranges)
	slices.SortFunc(sorted, func(a, b lineRange) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return a.end - b.end
	})
	merged := []lineRange{sorted[0]}
	for _, r := range sorted[1:] {
		last := &merged[len(merged)-1]
		if r.start <= last.end {
			if r.end > last.end {
				last.end = r.end
			}
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

func renderRanges(lines []string, ranges []lineRange) string {
	if len(ranges) == 0 {
		return ""
	}
	merged := mergeRanges(ranges)
	var out []string
	if merged[0].start > 0 {
		out = append(out, omissionMarker(merged[0].start))
	}
	for i, r := range merged {
		out = append(out, lines[r.start:r.end]...)
		if i+1 < len(merged) {
			gap := merged[i+1].start - r.end
			if gap > 0 {
				out = append(out, omissionMarker(gap))
			}
		}
	}
	if lastEnd := merged[len(merged)-1].end; lastEnd < len(lines) {
		out = append(out, omissionMarker(len(lines)-lastEnd))
	}
	return strings.Join(out, "\n")
}

func indentedSize(text string) int {
	if text == "" {
		return 2
	}
	return len(text) + 2*(strings.Count(text, "\n")+1)
}

func fitSingleLine(line string, maxBytes int) string {
	contentBudget := maxBytes - 2
	if contentBudget <= 0 {
		return ""
	}
	if len(line) <= contentBudget {
		return line
	}
	marker := func(n int) string { return fmt.Sprintf(" [... %d bytes omitted ...] ", n) }
	mLen := len(marker(len(line)))
	if contentBudget <= mLen+2 {
		return validPrefix(line[:contentBudget])
	}
	headLen := (contentBudget - mLen) / 2
	tailLen := contentBudget - mLen - headLen
	head := validPrefix(line[:headLen])
	tail := validSuffix(line[len(line)-tailLen:])
	return head + marker(len(line)-len(head)-len(tail)) + tail
}

func selectHeadTail(lines []string, maxBytes int) string {
	n := len(lines)
	if n == 0 {
		return ""
	}
	if n == 1 {
		return fitSingleLine(lines[0], maxBytes)
	}
	markerReserve := len(omissionMarker(n)) + 3
	avail := maxBytes - markerReserve
	if avail <= 0 {
		return omissionMarker(n)
	}
	headBudget := avail / 2
	head := 0
	headUsed := 0
	for head < n {
		cost := len(lines[head]) + 3
		if head > 0 && headUsed+cost > headBudget {
			break
		}
		if headUsed+cost > avail {
			break
		}
		headUsed += cost
		head++
	}
	tailBudget := avail - headUsed
	tailStart := n
	tailUsed := 0
	for tailStart > head {
		cost := len(lines[tailStart-1]) + 3
		if tailUsed+cost > tailBudget {
			break
		}
		tailUsed += cost
		tailStart--
	}
	for head < tailStart {
		cost := len(lines[head]) + 3
		if headUsed+tailUsed+cost > avail {
			break
		}
		headUsed += cost
		head++
	}
	for tailStart > head {
		cost := len(lines[tailStart-1]) + 3
		if headUsed+tailUsed+cost > avail {
			break
		}
		tailUsed += cost
		tailStart--
	}
	for {
		var ranges []lineRange
		if head > 0 {
			ranges = append(ranges, lineRange{0, head})
		}
		if tailStart < n {
			ranges = append(ranges, lineRange{tailStart, n})
		}
		if len(ranges) == 0 {
			return fitSingleLine(lines[0], maxBytes)
		}
		rendered := renderRanges(lines, ranges)
		if indentedSize(rendered) <= maxBytes {
			return rendered
		}
		if tailStart < n && (head <= 1 || n-tailStart > head) {
			tailStart++
		} else if head > 1 {
			head--
		} else if tailStart < n-1 {
			tailStart++
		} else {
			return fitSingleLine(lines[0], maxBytes)
		}
	}
}

func selectCheckOutput(output string, maxBytes int) string {
	trimmed := trimTrailing(output)
	if maxBytes <= 0 {
		return ""
	}
	if indentedSize(trimmed) <= maxBytes {
		return trimmed
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) == 1 {
		return fitSingleLine(lines[0], maxBytes)
	}
	var hits []int
	for i, line := range lines {
		if isFailureLine(line) {
			hits = append(hits, i)
		}
	}
	if len(hits) == 0 {
		return selectHeadTail(lines, maxBytes)
	}
	const before = 2
	const after = 3
	const tailLines = 10
	n := len(lines)
	hitRange := func(h, b, a int) lineRange {
		start := max(0, h-b)
		end := min(n, h+a+1)
		return lineRange{start, end}
	}
	allRanges := make([]lineRange, 0, len(hits)+2)
	for _, h := range hits {
		r := hitRange(h, before, after)
		if h < 10 {
			r.start = 0
		}
		allRanges = append(allRanges, r)
	}
	allRanges = append(allRanges, lineRange{max(0, n-tailLines), n})
	full := renderRanges(lines, allRanges)
	if indentedSize(full) <= maxBytes {
		return full
	}
	for _, tailKeep := range []int{tailLines, 5, 2, 1, 0} {
		var selected []lineRange
		if tailKeep > 0 {
			selected = append(selected, lineRange{max(0, n-tailKeep), n})
		}
		if len(selected) > 0 && indentedSize(renderRanges(lines, selected)) > maxBytes {
			continue
		}
		lo, hi := 0, len(hits)-1
		front := true
		added := 0
		for lo <= hi {
			var idx int
			if front {
				idx = lo
				lo++
			} else {
				idx = hi
				hi--
			}
			front = !front
			cand := hitRange(hits[idx], before, after)
			trial := append(slices.Clone(selected), cand)
			if indentedSize(renderRanges(lines, trial)) <= maxBytes {
				selected = trial
				added++
				continue
			}
			tight := lineRange{hits[idx], min(n, hits[idx]+1)}
			trial = append(slices.Clone(selected), tight)
			if indentedSize(renderRanges(lines, trial)) <= maxBytes {
				selected = trial
				added++
			}
		}
		if added > 0 {
			return renderRanges(lines, selected)
		}
	}
	return selectHeadTail(lines, maxBytes)
}

func safeCheckFileName(passN int, name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	cleaned := strings.Trim(b.String(), "._")
	if cleaned == "" {
		cleaned = "check"
	}
	return fmt.Sprintf("check-%d-%s.log", passN, cleaned)
}

func writeCheckOutputFile(ctx context.Context, runDir string, passN int, name, output string) (string, error) {
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(runDir, safeCheckFileName(passN, name))
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	masked := attemptFrom(ctx).Redact(output)
	if err := os.WriteFile(path, []byte(masked), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func saveFailedCheckOutput(ctx context.Context, in Input, r *CommandResult) {
	if r.Status == 0 || in.RunDir == "" {
		return
	}
	path, err := writeCheckOutputFile(ctx, in.RunDir, in.N, r.Name, r.Output)
	if err != nil {
		return
	}
	r.OutputPath = path
}
