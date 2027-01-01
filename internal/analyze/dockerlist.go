package analyze

import (
	"slices"
	"strings"
	"tokensaver/internal/lazyre"
)

// planDocker recognizes docker ps, images and logs, and compose ps, logs and
// build. The tables keep every column; logs fold like any noisy
// log. A follow flag streams, so it is left exactly as written — as is
// compose up, which attaches to the services.
func planDocker(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "docker" {
		return Plan{}, false
	}
	sub := dockerSubcommand(argv)
	switch sub {
	case "compose-ps":
		if hasFlag(argv, "--format", "-q", "--quiet") {
			return Plan{}, false
		}
		// The size column is printed after the name, where the name is read.
		if shortFlag(argv, 's') || hasFlag(argv, "--size") {
			return Plan{}, false
		}
		return Plan{Name: "compose-ps", Argv: argv, Reduce: reduceDockerPs}, true
	case "compose-logs":
		return Plan{Name: "compose-logs", Argv: argv, Reduce: reduceDockerLogs}, true
	case "ps":
		if hasFlag(argv, "--format", "-q", "--quiet", "-n", "--last", "--no-trunc") {
			return Plan{}, false
		}
		// The size column is printed after the name, where the name is read.
		if shortFlag(argv, 's') || hasFlag(argv, "--size") {
			return Plan{}, false
		}
		return Plan{Name: "docker-ps", Argv: argv, Reduce: reduceDockerPs}, true
	case "images":
		if hasFlag(argv, "--format", "-q", "--quiet", "--digests", "--no-trunc") {
			return Plan{}, false
		}
		return Plan{Name: "docker-images", Argv: argv, Reduce: reduceDockerImages}, true
	case "logs":
		if hasFlag(argv, "-f", "--follow", "--tail", "--since", "--until", "-n") {
			return Plan{}, false
		}
		return Plan{Name: "docker-logs", Argv: argv, Reduce: reduceDockerLogs}, true
	}
	return Plan{}, false
}

// dockerValueFlags are the leading docker flags that consume the next
// argument.
var dockerValueFlags = map[string]bool{
	"-H": true, "--host": true, "--context": true, "--config": true,
	"-l": true, "--log-level": true,
}

// dockerSubcommand returns the first subcommand word: "compose" resolves one
// level deeper ("docker compose logs" is "logs" with the compose marker
// kept, so a streaming compose command is not claimed).
func dockerSubcommand(argv []string) string {
	i := 1
	for ; i < len(argv); i++ {
		a := argv[i]
		if !strings.HasPrefix(a, "-") {
			break
		}
		if strings.Contains(a, "=") {
			continue
		}
		if dockerValueFlags[a] {
			i++
		}
	}
	if i >= len(argv) {
		return ""
	}
	if argv[i] == "compose" {
		if hasFlag(argv, "-f", "--follow") {
			return ""
		}
		for j := i + 1; j < len(argv); j++ {
			if !strings.HasPrefix(argv[j], "-") {
				if argv[j] == "up" {
					return "" // attaches to the services and streams
				}
				return "compose-" + argv[j]
			}
		}
		return ""
	}
	return argv[i]
}

// dockerTableLine splits a docker table row: fields are separated by runs of
// two or more spaces, and no field contains such a run itself.
var dockerTableLine = lazyre.New(`\s{2,}`)

// dockerStatusStart matches the first word of a docker STATUS value.
var dockerStatusStart = lazyre.New(`^(Up|Exited|Created|Restarting|Paused|Dead|Removing|Stopping)`)

// dockerSize matches a size value such as "66.1MB" or "1.2GB".
var dockerSize = lazyre.New(`^\d+(\.\d+)?[kKMGT]?B$`)

// dockerID matches a truncated container or image ID.
var dockerID = lazyre.New(`^[0-9a-z]{12}$`)

// dockerCells says what each known column may hold. A row is split on runs of
// spaces, so a value that lands in the wrong column must be caught here.
var dockerCells = map[string]func(string) bool{
	"CONTAINER ID": dockerID.MatchString,
	"IMAGE ID":     dockerID.MatchString,
	"ID":           dockerID.MatchString,
	"IMAGE":        dockerWord,
	"SERVICE":      dockerWord,
	"NAME":         dockerWord,
	"NAMES":        dockerWord,
	"REPOSITORY":   dockerWord,
	"TAG":          dockerWord,
	"COMMAND": func(v string) bool {
		return len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"'
	},
	"CREATED":      func(v string) bool { return strings.HasSuffix(v, " ago") },
	"STATUS":       dockerStatusStart.MatchString,
	"PORTS":        func(v string) bool { return strings.Contains(v, "/") },
	"SIZE":         dockerSize.MatchString,
	"DISK USAGE":   dockerSize.MatchString,
	"CONTENT SIZE": dockerSize.MatchString,
	"EXTRA":        func(v string) bool { return v == "U" },
}

func dockerWord(v string) bool { return v != "" && !strings.ContainsAny(v, " \t") }

// dockerTable is a parsed table: one cell per column in every row.
type dockerTable struct {
	columns []string
	rows    [][]string
}

// parseDockerTable reads a table whose header names only known columns.
// optional names the one column docker may leave blank. Anything that cannot
// be assigned to the columns without doubt refuses the whole table.
func parseDockerTable(text, optional string) (dockerTable, bool) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	t := dockerTable{columns: dockerTableLine.Split(strings.TrimRight(lines[0], " \t\r"), -1)}
	for i, c := range t.columns {
		if dockerCells[c] == nil || slices.Contains(t.columns[:i], c) {
			return t, false
		}
	}
	blank := slices.Index(t.columns, optional)
	for _, l := range lines[1:] {
		cells := dockerTableLine.Split(strings.TrimRight(l, " \t\r"), -1)
		if blank >= 0 && len(cells) == len(t.columns)-1 && blank <= len(cells) {
			cells = slices.Insert(cells, blank, "")
		}
		if len(cells) != len(t.columns) {
			return t, false
		}
		for i, v := range cells {
			if v == "" && i == blank {
				continue
			}
			// "-" is how the view writes a blank cell.
			if v == "-" || !dockerCells[t.columns[i]](v) {
				return t, false
			}
		}
		t.rows = append(t.rows, cells)
	}
	return t, true
}

// view writes the columns in the given order, two spaces apart. A column that
// holds one value in every row is written once above the header; the first
// column identifies the row and always stays. A view that saves less than a third
// of the bytes is refused: padding is cheap in tokens and the recall line under
// a cut view costs more than what was saved.
func (t dockerTable) view(order []int, rawSize int) Result {
	cell := func(row []string, i int) string {
		if row[i] == "" {
			return "-"
		}
		return row[i]
	}
	var out []string
	kept := order[:1:1]
	for _, i := range order[1:] {
		shared := len(t.rows) > 1
		for _, row := range t.rows {
			shared = shared && row[i] == t.rows[0][i]
		}
		if shared {
			out = append(out, "[every row] "+t.columns[i]+": "+cell(t.rows[0], i))
		} else {
			kept = append(kept, i)
		}
	}
	line := make([]string, len(kept))
	for n, i := range kept {
		line[n] = t.columns[i]
	}
	out = append(out, strings.Join(line, "  "))
	for _, row := range t.rows {
		for n, i := range kept {
			line[n] = cell(row, i)
		}
		out = append(out, strings.Join(line, "  "))
	}
	text := strings.Join(out, "\n")
	if len(text)*3 > rawSize*2 {
		return Result{}
	}
	return Result{Text: text, Cut: len(t.rows) > 0}
}

// order returns every column index, the named ones first.
func (t dockerTable) order(first ...string) []int {
	var out []int
	for _, name := range first {
		if i := slices.Index(t.columns, name); i >= 0 {
			out = append(out, i)
		}
	}
	for i := range t.columns {
		if !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	return out
}

// reduceDockerPs rewrites a docker ps or compose ps table without its padding,
// name, image, status and ports first. Every cell is kept. docker ps names the
// name column NAMES; compose names it NAME.
func reduceDockerPs(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	t, ok := parseDockerTable(text, "PORTS")
	name := "NAMES"
	switch {
	case !ok || !slices.Contains(t.columns, "STATUS"):
		return Result{}
	case t.columns[0] == "NAME":
		name = "NAME"
	case t.columns[0] != "CONTAINER ID" || !slices.Contains(t.columns, name):
		return Result{}
	}
	return t.view(t.order(name, "IMAGE", "STATUS", "PORTS"), len(text))
}

// reduceDockerImages rewrites either image table (REPOSITORY/TAG/.../SIZE or
// IMAGE/ID/DISK USAGE) without its padding. Every column is kept; repository
// and tag are written as "repo:tag", and a tag cannot contain a colon.
func reduceDockerImages(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	t, ok := parseDockerTable(text, "EXTRA")
	if !ok || len(t.rows) == 0 {
		return Result{}
	}
	switch {
	case t.columns[0] == "IMAGE":
		return t.view(t.order("IMAGE", "DISK USAGE"), len(text))
	case len(t.columns) > 1 && t.columns[0] == "REPOSITORY" && t.columns[1] == "TAG":
		t.columns = append([]string{"REPOSITORY:TAG"}, t.columns[2:]...)
		for i, row := range t.rows {
			t.rows[i] = append([]string{row[0] + ":" + row[1]}, row[2:]...)
		}
		return t.view(t.order("REPOSITORY:TAG", "SIZE"), len(text))
	}
	return Result{}
}

// reduceDockerLogs folds a container log like any noisy log: duplicate runs
// collapse.
func reduceDockerLogs(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if strings.TrimSpace(text) == "" {
		return Result{}
	}
	out, cut := FoldLog(text)
	return Result{Text: out, Cut: cut}
}
