package analyze

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestGoBuildAndVetKeepPackageHeaders(t *testing.T) {
	// The repeats make each view smaller than its input, so it is not the raw
	// fallback that keeps the headers.
	const repeats = "store/put.go:11:2: undefined: shard\n" +
		"store/put.go:12:2: undefined: shard\n" +
		"store/put.go:13:2: undefined: shard\n"
	for name, raw := range map[string]string{
		"go-build": "# depot/store\n" + repeats + "# depot/wire\nwire/frame.go:8:5: undefined: codec\n",
		"go-vet": "# depot/store\n# [depot/store]\n" + repeats +
			"# depot/wire\nvet: wire/frame.go:8:5: undefined: codec\n",
	} {
		res := ReduceForTest(name, []byte(raw))
		if res.Text == "" {
			t.Fatalf("%s: repeats were not folded", name)
		}
		if got, want := headerLines(res.Text), headerLines(raw); !slices.Equal(got, want) {
			t.Errorf("%s headers = %q, want %q:\n%s", name, got, want, res.Text)
		}
	}
}

func TestGoBuildFoldsOnlyWithinAPackage(t *testing.T) {
	// A package and its test build can report the same file and message.
	raw := "# depot/store\nput.go:11:2: undefined: shard\nput.go:12:2: undefined: shard\n" +
		"# depot/store [depot/store.test]\nput.go:13:2: undefined: shard\n"
	view := reducedText(t, "go-build", raw)
	wantKept(t, view, "put.go:11-12: undefined: shard  (×2)",
		"# depot/store [depot/store.test]\nput.go:13:2: undefined: shard")
}

func TestGoBuildReturnsRawWhenNotSmaller(t *testing.T) {
	for name, raw := range map[string]string{
		"go-build": "# depot/store\nput.go:11:2: undefined: shard\n",
		"go-vet":   "# depot/store\nput.go:11:2: unreachable code\n",
	} {
		if res := ReduceForTest(name, []byte(raw)); res.Text != "" || res.Cut {
			t.Errorf("%s claimed a view that saves nothing: %+v", name, res)
		}
	}
}

// Passes before and after the header change.
func TestGoBuildDiagnosticPreservation(t *testing.T) {
	var b strings.Builder
	b.WriteString("# depot/store\n")
	for i := range 4 {
		fmt.Fprintf(&b, "store/put.go:%d:2: undefined: shard\n", 20+5*i)
	}
	b.WriteString("store/get.go:7:9: missing return\n\thave ()\n\twant (error)\n")
	b.WriteString("store/get.go:90:1: too many errors\ntoo many errors\n")
	for _, name := range []string{"go-build", "go-vet"} {
		wantKept(t, reducedText(t, name, b.String()),
			"store/put.go:20-35: undefined: shard  (×4) [col 2] [step 5]",
			"store/get.go:7:9: missing return", "\thave ()\n\twant (error)",
			"store/get.go:90:1: too many errors", "\ntoo many errors")
	}
	for _, in := range []string{"", "# depot/store\n", "go: no packages to build\n"} {
		if r := ReduceForTest("go-build", []byte(in)); r.Text != "" {
			t.Errorf("unrecognized output claimed: %q", r.Text)
		}
	}
}

func headerLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "# ") {
			out = append(out, line)
		}
	}
	return out
}

var goViewLine = regexp.MustCompile(
	`^(\S+?):(\d+)(?:-(\d+))?(?::(\d+))?: (.+?)(?:  \(×(\d+)\))?(?: \[col (\d+)\])?(?: \[step (\d+)\])?$`)

// goRecords expands a view or raw log into its headers and, under each, one
// sorted record per reported diagnostic.
func goRecords(t *testing.T, s string) (headers []string, under [][]string) {
	t.Helper()
	under = [][]string{nil}
	for _, line := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if strings.HasPrefix(line, "# ") {
			headers = append(headers, line)
			under = append(under, nil)
			continue
		}
		m := goViewLine.FindStringSubmatch(strings.TrimPrefix(line, "vet: "))
		if m == nil {
			t.Fatalf("unreadable line %q in:\n%s", line, s)
		}
		first, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[4] + m[7])
		count, step := 1, 0
		if m[6] != "" {
			count, _ = strconv.Atoi(m[6])
		}
		if m[3] != "" {
			step = 1
		}
		if m[8] != "" {
			step, _ = strconv.Atoi(m[8])
		}
		for i := range count {
			under[len(under)-1] = append(under[len(under)-1],
				fmt.Sprintf("%s:%d:%d: %s", m[1], first+i*step, col, m[5]))
		}
	}
	for _, records := range under {
		slices.Sort(records)
	}
	return headers, under
}

// Property 5: Bug Condition - Package headers survive.
//
// **Validates: Requirements 2.6, 3.3**
func TestPropertyGoPackageHeadersSurvive(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 26))
	for i := range 500 {
		name := []string{"go-build", "go-vet"}[r.IntN(2)]
		var b strings.Builder
		for p := range 1 + r.IntN(5) {
			fmt.Fprintf(&b, "# depot/zone%d\n", p)
			if name == "go-vet" && r.IntN(2) == 0 {
				fmt.Fprintf(&b, "# [depot/zone%d]\n", p)
			}
			// Few files and messages, shared by every package, so that runs
			// fold and a fold could cross a header.
			for range r.IntN(4) {
				file, msg := []string{"a.go", "b.go"}[r.IntN(2)], []string{"undefined: x", "missing return"}[r.IntN(2)]
				row, col, step := 1+r.IntN(40), 1+r.IntN(3), r.IntN(4)
				for n := range 1 + r.IntN(5) {
					fmt.Fprintf(&b, "%s:%d:%d: %s\n", file, row+n*step, col, msg)
				}
			}
		}
		raw := b.String()
		view := reducedText(t, name, raw)
		wantHeaders, want := goRecords(t, raw)
		gotHeaders, got := goRecords(t, view)
		if !slices.Equal(gotHeaders, wantHeaders) || !slices.EqualFunc(got, want, slices.Equal) || len(view) > len(raw) {
			t.Fatalf("iteration %d (%s)\nraw:\n%s\nview:\n%s", i, name, raw, view)
		}
	}
}
