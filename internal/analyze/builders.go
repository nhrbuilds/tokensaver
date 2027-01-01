package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

// planBuilder recognizes a build driver that emits the compiler's own text —
// cmake --build wrapping make or ninja, or ninja directly. The compiler
// diagnostics are the result, so they are parsed by the same grammar the cc
// analyzer uses; the driver's progress lines and the command echoes it prints
// are the noise. No flag is injected: the console output stays the recall
// source, so the reader sees exactly what they would have run.
func planBuilder(argv []string) (Plan, bool) {
	switch baseName(argv[0]) {
	case "cmake":
		// Only the build subcommand runs a compiler; configure and the other
		// cmake modes are left to the generic path.
		if !hasSub(argv, 1, "--build") {
			return Plan{}, false
		}
		return Plan{Name: "cmake", Argv: argv, Reduce: reduceBuilder}, true
	case "ninja":
		return Plan{Name: "ninja", Argv: argv, Reduce: reduceBuilder}, true
	}
	return Plan{}, false
}

// builderProgress matches a build driver's progress line: cmake's
// "[ 50%] Building C object …" and ninja's "[1/2] Building C object …".
var builderProgress = lazyre.New(`^\s*\[\s*[0-9]+(?:%|/[0-9]+)\]\s+(?:` +
	`Building (?:C|CXX|ASM\S*|CUDA|Fortran|RC|OBJC|OBJCXX|HIP|ISPC|Swift) object \S+` +
	`|Linking (?:C|CXX|ASM\S*|CUDA|Fortran|OBJC|OBJCXX|HIP|Swift) (?:executable|static library|shared library|shared module) \S+` +
	`|Built target \S+|Generating \S+|Compiling \S+|Linking \S+)\s*$`)

// builderEntering matches ninja's "ninja: Entering directory `b'" noise, which
// the shipped make filter also strips.
var builderEntering = lazyre.New(`^ninja: Entering directory `)

// builderCommandEcho matches the compiler invocation ninja prints under
// "FAILED:": an absolute path to a compiler followed by its flags. It is the
// command, not a result, so it is dropped as noise.
var builderCommandEcho = lazyre.New(`^\s*/?\S*(cc|gcc|g\+\+|clang|clang\+\+|c\+\+|ld)\s.*\s-(c|o|-output|-c)\b`)

// reduceBuilder parses a build driver's output. Every compiler diagnostic is
// kept and folded by the same grammar the cc analyzer uses; the progress lines
// and the echoed compiler invocations are dropped; every other non-blank line
// (a "FAILED:" marker, a "make: ***" line, a link error, a "build stopped" line)
// is kept verbatim, so the reason the build stopped is never lost.
func reduceBuilder(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !ccDiag.MatchString(text) && !strings.Contains(text, "FAILED:") &&
		!strings.Contains(text, "make: ***") && !strings.Contains(text, "error:") {
		return Result{}
	}
	return foldLines(raw, foldSpec{
		parse:   ccParse,
		excerpt: ccExcerpt,
		noise: func(line string) bool {
			return builderProgress.MatchString(line) || builderEntering.MatchString(line) ||
				builderCommandEcho.MatchString(line)
		},
	})
}
