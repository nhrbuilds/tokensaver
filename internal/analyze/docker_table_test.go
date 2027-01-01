package analyze

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// decodeTable reads a reduced container or image table back into one
// column-to-value map per row.
func decodeTable(view string) ([]map[string]string, error) {
	lines := strings.Split(view, "\n")
	shared := map[string]string{}
	for len(lines) > 0 {
		rest, ok := strings.CutPrefix(lines[0], "[every row] ")
		if !ok {
			break
		}
		column, value, ok := strings.Cut(rest, ": ")
		if !ok {
			return nil, fmt.Errorf("bad shared column: %q", lines[0])
		}
		shared[column], lines = value, lines[1:]
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("no header")
	}
	header := strings.Split(lines[0], "  ")
	var rows []map[string]string
	for _, l := range lines[1:] {
		cells := strings.Split(l, "  ")
		if len(cells) != len(header) {
			return nil, fmt.Errorf("row %q has %d cells for %d columns", l, len(cells), len(header))
		}
		row := map[string]string{}
		for i, c := range header {
			row[c] = cells[i]
		}
		for c, v := range shared {
			row[c] = v
		}
		for c, v := range row {
			if v == "-" {
				row[c] = ""
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// paddedTable lays cells out as docker does: each column as wide as its
// longest value plus three spaces, counted in characters.
func paddedTable(table [][]string) string {
	width := make([]int, len(table[0]))
	for _, row := range table {
		for i, v := range row {
			// Wide enough that the padding alone clears the third saved.
			width[i] = max(width[i], len([]rune(v))+16)
		}
	}
	var b strings.Builder
	for _, row := range table {
		var line strings.Builder
		for i, v := range row {
			line.WriteString(v + strings.Repeat(" ", width[i]-len([]rune(v))))
		}
		b.WriteString(strings.TrimRight(line.String(), " ") + "\n")
	}
	return b.String()
}

// assertRoundTrip checks that every cell of every row comes back in order.
func assertRoundTrip(t *testing.T, view string, table [][]string) {
	t.Helper()
	rows, err := decodeTable(view)
	if err != nil {
		t.Fatalf("%v\n%s", err, view)
	}
	if len(rows) != len(table)-1 {
		t.Fatalf("%d rows decoded, want %d\n%s", len(rows), len(table)-1, view)
	}
	for i, want := range table[1:] {
		for c, column := range table[0] {
			if got, ok := rows[i][column]; !ok || got != want[c] {
				t.Fatalf("row %d %s = %q, want %q\n%s", i, column, got, want[c], view)
			}
		}
	}
}

var psHeader = []string{"CONTAINER ID", "IMAGE", "COMMAND", "CREATED", "STATUS", "PORTS", "NAMES"}

func TestDockerPsKeepsEveryCell(t *testing.T) {
	table := [][]string{
		psHeader,
		{"abc000000000", "depot/relay-00", `"/bin/relay"`, "6 hours ago", "Up 5 hours", "0.0.0.0:9000->9000/tcp, [::]:9000->9000/tcp", "relay-00"},
		{"abc000001003", "depot/relay-01", `"/bin/relay"`, "6 hours ago", "Exited (137) 2 hours ago", "", "relay-01"},
		{"abc000002006", "depot/relay-02", `"sh -c 'serve …"`, "About an hour ago", "Up 5 hours", "9002/tcp", "relay-02"},
	}
	res := reduceDockerPs([]byte(paddedTable(table)))
	assertRoundTrip(t, res.Text, table)
}

func TestDockerPsPreservesIdentityAndState(t *testing.T) {
	ps := paddedTable([][]string{
		psHeader,
		{"abc000000000", "depot/relay:1", `"/bin/relay"`, "6 hours ago", "Up 5 hours (healthy)", "9000/tcp", "relay-00"},
		{"abc000001003", "depot/queue:2", `"/bin/queue"`, "2 days ago", "Exited (1) 2 hours ago", "", "queue-01"},
	})
	compose := paddedTable([][]string{
		{"NAME", "IMAGE", "COMMAND", "SERVICE", "CREATED", "STATUS", "PORTS"},
		{"shop-web-1", "shop/web:3", `"/run"`, "web", "2 hours ago", "Up 2 hours", "0.0.0.0:8080->8080/tcp"},
		{"shop-db-1", "db:16", `"postgres"`, "db", "2 hours ago", "Up 2 hours", "5432/tcp"},
	})
	for raw, wants := range map[string][]string{
		ps:      {"relay-00", "queue-01", "depot/relay:1", "depot/queue:2", "Up 5 hours (healthy)", "Exited (1) 2 hours ago", "9000/tcp"},
		compose: {"shop-web-1", "shop-db-1", "shop/web:3", "db:16", "Up 2 hours", "8080->8080/tcp", "5432/tcp"},
	} {
		res := reduceDockerPs([]byte(raw))
		if !res.Cut {
			t.Errorf("reduced table does not offer recall:\n%s", res.Text)
		}
		for _, want := range wants {
			if !strings.Contains(res.Text, want) {
				t.Errorf("lost %q:\n%s", want, res.Text)
			}
		}
	}
}

func TestDockerTablesRefuseUnknownShapes(t *testing.T) {
	for _, raw := range []string{
		"",
		"Cannot connect to the Docker daemon at unix:///var/run/docker.sock.\n",
		"NAMESPACE   VALUE\nshop        1\n",
		"CONTAINER ID   IMAGE     SOMETHING   STATUS      NAMES\nabc000000000   nginx:1   x           Up 1 hour   web\n",
		"CONTAINER ID   IMAGE     COMMAND   CREATED       STATUS      PORTS     NAMES\ngarbage\n",
	} {
		if res := reduceDockerPs([]byte(raw)); res.Text != "" {
			t.Errorf("claimed %q:\n%s", raw, res.Text)
		}
		if res := reduceDockerImages([]byte(raw)); res.Text != "" {
			t.Errorf("images claimed %q:\n%s", raw, res.Text)
		}
	}
}

func TestDockerImagesKeepsEveryColumn(t *testing.T) {
	legacy := [][]string{
		{"REPOSITORY", "TAG", "IMAGE ID", "CREATED", "SIZE"},
		{"registry.local:5000/app", "1.25", "abc000000001", "2 days ago", "283MB"},
		{"registry.local:5000/app", "latest", "abc000000002", "3 weeks ago", "283MB"},
		{"<none>", "<none>", "abc000000003", "5 weeks ago", "1.01GB"},
	}
	rows, err := decodeTable(reduceDockerImages([]byte(paddedTable(legacy))).Text)
	if err != nil || len(rows) != 3 {
		t.Fatalf("decode: %v (%d rows)", err, len(rows))
	}
	for i, want := range legacy[1:] {
		got := rows[i]
		for column, value := range map[string]string{
			"REPOSITORY:TAG": want[0] + ":" + want[1], "IMAGE ID": want[2], "CREATED": want[3], "SIZE": want[4],
		} {
			if got[column] != value {
				t.Errorf("row %d %s = %q, want %q", i, column, got[column], value)
			}
		}
	}
	current := [][]string{
		{"IMAGE", "ID", "DISK USAGE", "CONTENT SIZE", "EXTRA"},
		{"svc:1", "abc000000001", "66.1MB", "12MB", "U"},
		{"svc:2", "abc000000002", "283MB", "0B", ""},
	}
	assertRoundTrip(t, reduceDockerImages([]byte(paddedTable(current))).Text, current)
}

// Property 3: container tables are reversible. Every generated table decodes to
// its own cells, or the reducer leaves the raw output in place.
//
// **Validates: Requirements 2.4, 3.3**
func TestPropertyDockerTablesRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 24))
	pick := func(values ...string) string { return values[rng.IntN(len(values))] }
	reduced := 0
	for iteration := range 500 {
		compose := rng.IntN(2) == 0
		header := psHeader
		if compose {
			header = []string{"NAME", "IMAGE", "COMMAND", "SERVICE", "CREATED", "STATUS", "PORTS"}
		}
		header = slices.Clone(header)
		table := [][]string{header}
		// Narrow pools make columns that agree on every row.
		narrow := rng.IntN(2) == 0
		ambiguous := false
		for i := range rng.IntN(8) {
			cell := map[string]string{
				"CONTAINER ID": fmt.Sprintf("%012x", rng.Uint64N(1<<48)),
				"IMAGE":        pick("depot/relay:1", "registry.local:5000/a/b:2.0", "abc000000000"),
				"COMMAND":      pick(`"/bin/relay"`, `"sh -c 'run …"`, `""`, `"a - b"`),
				"SERVICE":      pick("web", "db"),
				"CREATED":      pick("6 hours ago", "About a minute ago", "2 weeks ago"),
				"STATUS":       pick("Up 5 hours", "Exited (137) 2 hours ago", "Restarting (1) 3 seconds ago"),
				"PORTS":        pick("", "80/tcp", "0.0.0.0:80->80/tcp, [::]:80->80/tcp"),
				"NAMES":        fmt.Sprintf("svc-%d", i),
				"NAME":         fmt.Sprintf("shop-%d", i),
			}
			if narrow {
				cell["CONTAINER ID"], cell["IMAGE"] = "abc000000000", "depot/relay:1"
				cell["COMMAND"], cell["PORTS"] = `"/bin/relay"`, ""
			}
			// A double space inside a cell cannot be written back safely.
			if rng.IntN(40) == 0 {
				cell["COMMAND"], ambiguous = `"echo  two"`, true
			}
			row := make([]string, len(header))
			for c, column := range header {
				row[c] = cell[column]
			}
			table = append(table, row)
		}
		raw := paddedTable(table)
		res := reduceDockerPs([]byte(raw))
		if res.Text == "" {
			if !ambiguous && len(table) > 2 {
				t.Fatalf("iteration %d: well-formed table refused:\n%s", iteration, raw)
			}
			continue
		}
		reduced++
		if len(res.Text)*3 > len(raw)*2 {
			t.Fatalf("iteration %d: view saves under a third:\n%s", iteration, res.Text)
		}
		assertRoundTrip(t, res.Text, table)
	}
	if reduced < 250 {
		t.Fatalf("only %d of 500 tables were reduced", reduced)
	}
}
