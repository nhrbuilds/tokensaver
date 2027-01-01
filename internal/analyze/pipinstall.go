package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

// planPipInstall recognizes "pip install", "pip3 install" and
// "poetry install" and parses pip's own output.
//
// No flag is injected: the install runs exactly as written, so pip's own log
// level decides how verbose the output is.
func planPipInstall(argv []string) (Plan, bool) {
	i := packageManagerIndex(argv)
	if i < 0 {
		return Plan{}, false
	}
	switch baseName(argv[i]) {
	case "pip", "pip3":
		// "pip install", "pip3 install", "pip install --user x".
		if !hasSub(argv, i+1, "install") {
			return Plan{}, false
		}
	case "poetry":
		// "poetry install" runs pip under the hood.
		if !hasSub(argv, i+1, "install") {
			return Plan{}, false
		}
	default:
		return Plan{}, false
	}
	return Plan{Name: "pip-install", Argv: argv, Reduce: reducePipInstall}, true
}

// pipSatisfied matches pip's "Requirement already satisfied: <name> in <path>"
// line. The requirement is met, so nothing was installed for it and it is not
// a diagnostic.
var pipSatisfied = lazyre.New(`^Requirement already satisfied: `)

// pipDownloading matches pip's download line, which reports a URL and a
// size: "  Downloading six-1.17.0-py2.py3-none-any.whl (11 kB)".
var pipDownloading = lazyre.New(`^\s*(?:(?:Downloading|Using cached) \S+(?: \([\d.]+ ?[kMG]?B\))?|Obtaining dependency information for \S+ from \S+)\s*$`)

// reducePipInstall parses pip's install output.
//
// The reduction drops the "Requirement already satisfied" lines, which report
// requirements that were already met and nothing was installed for them, and
// the download and cache lines, which report a URL and a size. Everything else
// is kept: pip's warnings, its errors, the "Collecting" and "Installing"
// lines, and the final "Successfully installed" line, which names what was
// actually installed.
//
// A failing install keeps every error line, which is the whole diagnostic.
func reducePipInstall(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	// An install output is recognized by pip's own lines. A foreign output
	// makes the analyzer refuse.
	if !strings.Contains(text, "Requirement already satisfied") &&
		!strings.Contains(text, "Successfully installed") &&
		!strings.Contains(text, "ERROR:") {
		return Result{}
	}
	var out []string
	dropped := false
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if pipSatisfied.MatchString(line) || pipDownloading.MatchString(line) {
			dropped = true
			continue
		}
		if strings.TrimSpace(line) == "" {
			dropped = true
			continue
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	for len(out) > 0 && strings.TrimSpace(out[0]) == "" {
		out = out[1:]
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: dropped}
}
