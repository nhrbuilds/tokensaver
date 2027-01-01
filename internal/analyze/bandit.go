package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

// planBandit recognizes bandit and parses its text output. The text reports
// each issue with a severity, confidence, CWE, location and a source snippet;
// the snippet is kept and the CWE link is kept as one line. No flag is injected: the console output
// stays the recall source. Bandit's JSON form is larger for a large run.
func planBandit(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "bandit" {
		return Plan{}, false
	}
	// A user-chosen format changes the output; leave it to the generic path.
	if hasFlag(argv, "-f", "--format") {
		return Plan{}, false
	}
	return Plan{Name: "bandit", Argv: argv, Reduce: reduceBandit}, true
}

// banditIssue matches ">> Issue: [B602:subprocess_popen…] message".
var banditIssue = lazyre.New(`(?m)^>> Issue: \[([A-Z]+\d+):([a-z_]+)\] (.*)$`)

// banditSeverity matches "   Severity: High   Confidence: High".
var banditSeverity = lazyre.New(`^\s+Severity: (\S+)\s+Confidence: (\S+)\s*$`)

// banditCWE matches "   CWE: CWE-78 (https://…)".
var banditCWE = lazyre.New(`^\s+CWE: (CWE-\d+)`)

// banditLocation matches "   Location: ./app.py:6:4".
var banditLocation = lazyre.New(`^\s+Location: (.+?):(\d+):(\d+)\s*$`)

// reduceBandit parses bandit's text report. Each issue keeps its rule, message,
// severity, confidence, CWE, file:line:col and source snippet. The
// "More Info" link and the "[main] INFO …" progress on stderr are dropped; the
// "Run started" line and any line bandit prints outside an issue are kept.
func reduceBandit(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !banditIssue.MatchString(text) {
		return Result{}
	}
	var out []string
	// cur is the issue being assembled; continuation lines attach to it.
	var cur struct {
		code       string
		msg        string
		severity   string
		confidence string
		cwe        string
		loc        string
		used       bool
		source     []string
	}
	flush := func() {
		if !cur.used {
			return
		}
		line := "  " + cur.loc + ": " + cur.severity + " " + cur.code + ": " + cur.msg
		extra := make([]string, 0, 2)
		if cur.cwe != "" {
			extra = append(extra, cur.cwe)
		}
		if cur.confidence != "" {
			extra = append(extra, "confidence "+cur.confidence)
		}
		if len(extra) > 0 {
			line += "  (" + strings.Join(extra, ", ") + ")"
		}
		out = append(out, line)
		out = append(out, cur.source...)
	}

	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if m := banditIssue.FindStringSubmatch(line); m != nil {
			flush()
			cur = struct {
				code       string
				msg        string
				severity   string
				confidence string
				cwe        string
				loc        string
				used       bool
				source     []string
			}{code: m[1], msg: m[3], used: true}
			continue
		}
		if m := banditSeverity.FindStringSubmatch(line); m != nil {
			cur.severity, cur.confidence = m[1], m[2]
			continue
		}
		if m := banditCWE.FindStringSubmatch(line); m != nil {
			cur.cwe = m[1]
			continue
		}
		if m := banditLocation.FindStringSubmatch(line); m != nil {
			cur.loc = m[1] + ":" + m[2] + ":" + m[3]
			continue
		}
		if m := banditSourceEcho.FindStringSubmatch(line); m != nil && cur.used {
			if source := strings.TrimRight(m[2], " \t\r"); source != "" {
				cur.source = append(cur.source, "      "+m[1]+" | "+source)
			}
			continue
		}
		// The separator, the "More Info" link, the
		// "[main] INFO" progress and the blank runs are all noise.
		t := strings.TrimSpace(line)
		if t == "" || banditNoiseLine(line) {
			continue
		}
		// A line outside an issue ("Run started:…", "Test results:") is kept.
		if !cur.used {
			out = append(out, strings.TrimRight(line, " \t"))
		}
	}
	flush()
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: true}
}

// banditSourceEcho matches a numbered source line, which bandit prints under
// the Location with a tab after the number.
var banditSourceEcho = lazyre.New(`^(\d+)\t(.*)$`)

// banditNoiseLine reports whether a line is bandit's own noise: the separator,
// the "More Info" link or a "[main] …" log line.
func banditNoiseLine(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "----------") || strings.HasPrefix(t, "More Info:") ||
		strings.HasPrefix(t, "[main]")
}
