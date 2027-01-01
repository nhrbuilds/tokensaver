package analyze

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func grepReduce(t *testing.T, argv []string, raw string) Result {
	t.Helper()
	p, ok := planGrep(argv)
	if !ok {
		t.Fatalf("grep not planned: %v", argv)
	}
	return p.Reduce([]byte(raw))
}

func TestGrepDoesNotReadTimestampsAsPaths(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, f := range []string{"app.log", "other.log"} {
		if err := os.WriteFile(f, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, line := range map[string]string{
		"go log":           "2026/01/02 10:%02d:00 ERROR request failed",
		"numbered go log":  "%d:2026/01/02 10:00:00 ERROR request failed",
		"names a go file":  "app.log:%d: ERROR copied from another report",
		"url":              "http://host/%d ERROR",
		"path in the text": "/var/run/x.sock: ERROR %d",
	} {
		var raw strings.Builder
		for i := 1; i <= 20; i++ {
			fmt.Fprintf(&raw, line+"\n", i)
		}
		for _, argv := range [][]string{
			{"grep", "ERROR", "other.log"}, {"rg", "ERROR", "other.log"},
		} {
			if res := grepReduce(t, argv, raw.String()); res.Text != "" {
				t.Errorf("%s %v: regrouped as paths:\n%s", name, argv, res.Text)
			}
		}
	}
}

func TestGrepGroupsProvenFilenames(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("src", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"src/a.go", "src/b.go"} {
		if err := os.WriteFile(f, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw := "src/a.go:1:x\nsrc/a.go:2:x\nsrc/b.go:3:x\n"
	want := "src/a.go\n  1:x\n  2:x\nsrc/b.go\n  3:x"
	for _, argv := range [][]string{
		{"grep", "-rn", "x", "src"}, {"grep", "-rn", "x", "."}, {"grep", "-rn", "x"},
		{"rg", "-n", "x"}, {"grep", "-n", "x", "src/a.go", "src/b.go"},
	} {
		if got := grepReduce(t, argv, raw).Text; got != want {
			t.Errorf("%v = %q", argv, got)
		}
	}
}

func TestFoldLogKeepsDurationOutliers(t *testing.T) {
	for _, f := range []string{"GET /api/pay 200 %s", "GET /api/pay 200 duration=%s", "GET /api/pay latency_ms=%s"} {
		unit := "ms"
		if strings.Contains(f, "latency_ms") {
			unit = ""
		}
		var lines []string
		for _, n := range []string{"3", "3", "3", "3", "3", "3", "30000", "4", "4", "4", "4", "4", "4"} {
			lines = append(lines, fmt.Sprintf(f, n+unit))
		}
		out, _ := FoldLog(strings.Join(lines, "\n"))
		if !strings.Contains(out, "30000") || strings.Count(out, "similar") > 0 && !strings.Contains(out, "(×6)") {
			t.Errorf("outlier folded:\n%s", out)
		}
	}
	// Fractions and unit changes count too.
	in := strings.Repeat("done duration=1.5s\n", 4) + "done duration=90.5s\n" + strings.Repeat("done duration=1.5s\n", 4)
	if out, _ := FoldLog(in); !strings.Contains(out, "90.5s") {
		t.Errorf("outlier folded:\n%s", out)
	}
}

func TestLongListingRunsAsWritten(t *testing.T) {
	for _, argv := range [][]string{{"ls", "-l"}, {"ls", "-la"}, {"ls", "-lR"}, {"ls", "-l", "-R"}} {
		if p, ok := Analyze(argv); ok {
			t.Errorf("%v claimed by %s", argv, p.Name)
		}
	}
}

func TestDockerPsSizeColumnIsKept(t *testing.T) {
	raw := "CONTAINER ID   IMAGE     COMMAND   CREATED        STATUS        PORTS     NAMES     SIZE\n" +
		"0123456789ab   nginx:1   \"nginx\"   2 hours ago    Up 2 hours    80/tcp    web       1.09kB (virtual 133MB)\n"
	for _, argv := range [][]string{{"docker", "ps", "-s"}, {"docker", "ps", "-as"}, {"docker", "ps", "--size"}, {"docker", "compose", "ps", "-s"}} {
		p, ok := Analyze(argv)
		if !ok {
			continue
		}
		res := p.Reduce([]byte(raw))
		if res.Text != "" && (!strings.Contains(res.Text, "\nweb ") || !strings.Contains(res.Text, "1.09kB")) {
			t.Errorf("%v: size or name lost:\n%s", argv, res.Text)
		}
	}
}
