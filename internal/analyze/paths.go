package analyze

import (
	"bytes"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"tokensaver/internal/guard"
	"tokensaver/internal/recall"
)

// PathListing recognizes explicit file discovery requests in run and MCP.
// Accept only switches known to preserve the one-path-per-line format.
func PathListing(argv []string) (Plan, bool) {
	if len(argv) < 2 || disabled() {
		return Plan{}, false
	}
	args := argv[1:]
	switch baseName(argv[0]) {
	case "git":
		for len(args) >= 2 && args[0] == "-C" {
			args = args[2:]
		}
		if len(args) == 0 || args[0] != "ls-files" {
			return Plan{}, false
		}
		for _, a := range args[1:] {
			if a == "--" {
				break
			}
			switch a {
			case "-c", "--cached", "-m", "--modified", "-d", "--deleted", "-o", "--others",
				"--exclude-standard", "--deduplicate", "--full-name":
			default:
				if strings.HasPrefix(a, "-") {
					return Plan{}, false
				}
			}
		}
	case "rg", "ripgrep":
		files := false
		for i := 0; i < len(args) && args[i] != "--"; i++ {
			switch a := args[i]; a {
			case "--files":
				files = true
			case "--hidden", "--no-ignore", "--no-config", "--color=never", "-u", "-uu", "-uuu", "-L", "--follow":
			case "-g", "--glob", "--iglob", "-t", "-T", "--type", "--type-not", "--sort", "--sortr", "--max-depth":
				i++
				if i >= len(args) {
					return Plan{}, false
				}
			default:
				if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--glob=") && !strings.HasPrefix(a, "--sort=") {
					return Plan{}, false
				}
			}
		}
		if !files {
			return Plan{}, false
		}
	default:
		return Plan{}, false
	}
	return Plan{Name: "paths", Argv: argv, Reduce: reduceFind}, true
}

// reduceFind groups only adjacent siblings. Keep ungrouped records literal
// and restart the directory on long rows so a reader can resolve each row
// in isolation. Never trim, sort, deduplicate or normalize a path.
func reduceFind(raw []byte) Result {
	if len(raw) == 0 || raw[len(raw)-1] != '\n' || !utf8.Valid(raw) {
		return Result{}
	}
	source := string(raw)
	var out strings.Builder
	out.WriteString(guard.PathsHeader)
	rest := source
	for rest != "" {
		path, tail, _ := strings.Cut(rest, "\n")
		if !plainPath(path) {
			return Result{}
		}
		if len(rest) != len(source) {
			out.WriteByte('\n')
		}
		rest = tail
		k := strings.LastIndexByte(path, '/') + 1
		dir := path[:k]
		width := len(path)
		group := false
		if k > 1 && k < len(path) {
			for strings.HasPrefix(rest, dir) {
				name, after, _ := strings.Cut(rest[k:], "\n")
				if width+len(name)+2 > 512 || strings.Contains(name, "/") || !plainPath(name) {
					break
				}
				if !group {
					out.WriteString(dir)
					out.WriteByte(' ')
					out.WriteString(path[k:])
					width++
					group = true
				}
				out.WriteByte(' ')
				out.WriteString(name)
				width += len(name) + 1
				rest = after
			}
		}
		if !group {
			out.WriteString(path)
		}
	}
	view := out.String()
	if len(raw) > 512 && (len(view)+80 >= len(raw) || estimate(view)+40 >= estimate(source)) {
		return Result{}
	}
	if !guard.SamePaths(raw, []byte(view)) {
		return Result{}
	}
	// A preview can only offer an exact continuation if recall will
	// preserve all paths. A recognized secret is not a reusable path.
	var scanner recall.Scanner
	scanner.Write(raw)
	if scanner.Found() {
		return Result{}
	}
	return Result{Text: view, Cut: true}
}

// RemainingPaths skips complete original records, never grouped display
// rows. Use only the retained bytes, even if the directory changed.
func RemainingPaths(data []byte, shown int) ([]byte, error) {
	if shown < 0 || shown > bytes.Count(data, []byte{'\n'}) || !reduceFind(data).Cut {
		return nil, errors.New("expected a grouped path listing and a valid number of paths already shown")
	}
	for range shown {
		_, data, _ = bytes.Cut(data, []byte{'\n'})
	}
	if view := reduceFind(data); view.Cut && len(view.Text)+1 < len(data) {
		return []byte(view.Text + "\n"), nil
	}
	return data, nil
}

func plainPath(path string) bool {
	if path == "" || strings.ContainsAny(path, ":\"\\") {
		return false
	}
	for _, r := range path {
		if !unicode.IsGraphic(r) || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}
