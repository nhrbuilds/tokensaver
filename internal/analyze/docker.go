package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

// planDockerBuild recognizes "docker build" and parses buildkit's own output.
//
// No flag is injected. Buildkit's text already carries the diagnostic — the
// failing step's output and the final "ERROR: failed to build" line — and
// the plain build has no machine-readable form that keeps that text.
func planDockerBuild(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "docker" {
		return Plan{}, false
	}
	if !hasSub(argv, 1, "build") {
		return Plan{}, false
	}
	// A user-chosen output format is honored and left alone.
	if hasFlag(argv, "--output", "-o", "--iidfile") {
		return Plan{}, false
	}
	return Plan{Name: "docker-build", Argv: argv, Reduce: reduceDockerBuild}, true
}

// dockerStepHeader matches a buildkit step header: "#7 [3/3] RUN npm ci".
// The (?m) flag is required: the pattern is matched against the whole output,
// and without it "^" anchors to the start of the entire text rather than to a
// line.
var dockerStepHeader = lazyre.New(`(?m)^#\d+ \[`)

// dockerLayerProgress matches buildkit's layer progress lines, which carry no
// diagnostic: the sha256 digests it pulls, the "extracting" and "transferring"
// steps, and the "DONE" markers.
var dockerLayerProgress = lazyre.New(`^#\d+ (sha256:|extracting |transferring |resolve |DONE|\.\.\.|extracted )`)

// dockerError matches the run's final error line: "ERROR: failed to build: …".
var dockerError = lazyre.New(`(?m)^ERROR: `)

// reduceDockerBuild parses "docker build" output.
//
// The reduction drops the layer progress lines, which report bytes moved and
// digests and carry no diagnostic. Everything else is kept: every step
// header, every step's own output, the step's error line, the failure
// summary block with the Dockerfile excerpt, and the final error.
//
// The failure block matters most: it names the Dockerfile line that failed,
// which is the one thing the step output alone does not say.
func reduceDockerBuild(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !dockerStepHeader.MatchString(text) && !dockerError.MatchString(text) {
		return Result{}
	}
	var out []string
	dropped := false
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if dockerLayerProgress.MatchString(line) {
			dropped = true
			continue
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	// Trim the blank runs buildkit leaves between steps, keeping one.
	trimmed := out[:0]
	blank := false
	for _, l := range out {
		if strings.TrimSpace(l) == "" {
			if blank {
				dropped = true
				continue
			}
			blank = true
		} else {
			blank = false
		}
		trimmed = append(trimmed, l)
	}
	for len(trimmed) > 0 && strings.TrimSpace(trimmed[0]) == "" {
		trimmed = trimmed[1:]
	}
	for len(trimmed) > 0 && strings.TrimSpace(trimmed[len(trimmed)-1]) == "" {
		trimmed = trimmed[:len(trimmed)-1]
	}
	if len(trimmed) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(trimmed, "\n"), Cut: dropped}
}
