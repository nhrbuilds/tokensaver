package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

// planNpmInstall recognizes "npm install", "yarn install" and "pnpm install"
// and parses npm's own progress output.
//
// No flag is injected. The install is run exactly as written, so npm's own
// log level decides how verbose the output is.
func planNpmInstall(argv []string) (Plan, bool) {
	i := packageManagerIndex(argv)
	if i < 0 || !isPackageManager(argv[i]) {
		return Plan{}, false
	}
	// "npm install", "npm i", "npm ci", "yarn install", "yarn add",
	// "pnpm install", "pnpm add".
	if !hasSub(argv, i+1, "install") && !hasSub(argv, i+1, "ci") &&
		!hasSub(argv, i+1, "add") && !hasSub(argv, i+1, "i") {
		return Plan{}, false
	}
	return Plan{Name: "npm-install", Argv: argv, Reduce: reduceNpmInstall}, true
}

// npmHTTPProgress matches npm's registry progress line:
// "npm http fetch GET 200 https://registry.npmjs.org/express 411ms".
// These report each request's status and timing; they carry no diagnostic.
var npmHTTPProgress = lazyre.New(`^npm http `)

// npmVerbose matches npm's verbose metadata lines: "npm verbose cwd /x".
var npmVerbose = lazyre.New(`^npm verbose `)

// npmInfo matches npm's info lines: "npm info using npm@12.2.3".
var npmInfo = lazyre.New(`^npm info `)

// reduceNpmInstall parses npm's install output.
//
// The reduction drops the "npm http" lines and the "npm verbose" metadata,
// which report request timing and the run's environment — neither is a
// diagnostic. Everything else is kept: every "npm error" line, every
// "npm warn" line, every "npm notice" line (the blocked-install-script
// advice is actionable), and the run's summary.
//
// A failing install is the case that matters: its error lines are the whole
// diagnostic, and they all survive.
func reduceNpmInstall(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	// An install output is recognized by npm's own line prefixes. A
	// foreign output makes the analyzer refuse.
	if !strings.Contains(text, "npm ") {
		return Result{}
	}
	var out []string
	dropped := false
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if npmHTTPProgress.MatchString(line) || npmVerbose.MatchString(line) || npmInfo.MatchString(line) {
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
