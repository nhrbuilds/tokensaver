package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

func planUnittest(argv []string) (Plan, bool) {
	if len(argv) < 4 || (baseName(argv[0]) != "python" && baseName(argv[0]) != "python3") ||
		argv[1] != "-m" || argv[2] != "unittest" || !hasFlag(argv, "-v", "--verbose") {
		return Plan{}, false
	}
	return Plan{Name: "unittest", Argv: argv, Reduce: reduceUnittest}, true
}

var unitPass = lazyre.New("^[[:alnum:]_]+ \\([[:alnum:]_.]+\\) \\.\\.\\. ok$")

func reduceUnittest(raw []byte) Result {
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	var out []string
	cut := false
	for i := 0; i < len(lines); {
		if !unitPass.MatchString(lines[i]) {
			out = append(out, lines[i])
			i++
			continue
		}
		j := i + 1
		for j < len(lines) && unitPass.MatchString(lines[j]) {
			j++
		}
		view, ok := compactSeries(lines[i:j], 1)
		cut = cut || ok
		out = append(out, view...)
		i = j
	}
	if !cut {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: true}
}
