package analyze

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

// Deterministic PRNG: property tests must not depend on time or map order.
type propRand struct{ state uint64 }

func newPropRand(seed uint64) *propRand { return &propRand{state: seed} }

func (r *propRand) next() uint64 {
	r.state ^= r.state << 13
	r.state ^= r.state >> 7
	r.state ^= r.state << 17
	return r.state
}

func (r *propRand) intn(n int) int {
	if n <= 0 {
		return 0
	}
	return int(r.next() % uint64(n))
}

type propertySample struct {
	family string
	raw    []byte
}

func propCall(name string, raw []byte) (res Result, panicked any) {
	defer func() {
		if p := recover(); p != nil {
			panicked = p
		}
	}()
	return ReduceForTest(name, raw), nil
}

func propFaithful(res Result) bool {
	return res.Full != "" && res.Text == res.Full
}

// propMutateOneDetail changes a single digit or appends a marker to one line,
// keeping the line's general shape so a reducer still claims recognized output.
func propMutateOneDetail(r *propRand, line string) string {
	for i := 0; i < len(line); i++ {
		if line[i] >= '0' && line[i] <= '9' {
			d := byte('0' + (int(line[i]-'0')+1)%10)
			return line[:i] + string(d) + line[i+1:]
		}
	}
	return line + " Z"
}

func propPerturb(r *propRand, raw []byte) []byte {
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	steps := 1 + r.intn(3)
	for range steps {
		if len(lines) == 0 {
			break
		}
		switch r.intn(6) {
		case 0: // duplicate a line
			i := r.intn(len(lines))
			out := append([]string{}, lines[:i+1]...)
			out = append(out, lines[i])
			lines = append(out, lines[i+1:]...)
		case 1: // delete a line
			if len(lines) > 3 {
				i := r.intn(len(lines))
				lines = append(append([]string{}, lines[:i]...), lines[i+1:]...)
			}
		case 2: // change one digit or token
			i := r.intn(len(lines))
			lines[i] = propMutateOneDetail(r, lines[i])
		case 3: // blank separator
			i := r.intn(len(lines) + 1)
			out := append([]string{}, lines[:i]...)
			out = append(out, "")
			lines = append(out, lines[i:]...)
		case 4: // a new diagnostic line must not be absorbed
			lines = append(lines, fmt.Sprintf("error: injected failure at src/gen.go:%d:4", r.intn(90)+1))
		case 5: // CRLF endings
			return []byte(strings.Join(lines, "\r\n") + "\r\n")
		}
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

func propGoTestJSON(r *propRand) []byte {
	var b strings.Builder
	count := 3 + r.intn(4)
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("TestCase%d", r.intn(20)+1)
		fmt.Fprintf(&b, "{\"Action\":\"run\",\"Package\":\"p\",\"Test\":%q}\n", name)
		if i%3 == 0 {
			fmt.Fprintf(&b, "{\"Action\":\"output\",\"Package\":\"p\",\"Test\":%q,\"Output\":\"    a_test.go:%d: expected 1, got 2\\n\"}\n", name, i+2)
			fmt.Fprintf(&b, "{\"Action\":\"output\",\"Package\":\"p\",\"Test\":%q,\"Output\":\"--- FAIL: %s (0.00s)\\n\"}\n", name, name)
			fmt.Fprintf(&b, "{\"Action\":\"fail\",\"Package\":\"p\",\"Test\":%q,\"Elapsed\":0.01}\n", name)
		} else {
			fmt.Fprintf(&b, "{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":%q,\"Elapsed\":0.01}\n", name)
		}
	}
	if r.intn(2) == 0 {
		b.WriteString("{\"Action\":\"fail\",\"Package\":\"p\",\"Elapsed\":0.02}\n")
	}
	return []byte(b.String())
}

func propCC(r *propRand) []byte {
	base := 2 + r.intn(10)
	reps := 5 + r.intn(20)
	var b strings.Builder
	b.WriteString("main.c: In function 'main':\n")
	for i := 0; i < reps; i++ {
		fmt.Fprintf(&b, "main.c:%d:%d: error: incompatible conversion in expression\n", base+i*(1+r.intn(2)), 4+r.intn(4))
	}
	fmt.Fprintf(&b, "aux.c:%d:2: warning: unused variable 'tmp'\n", 1+r.intn(30))
	return []byte(b.String())
}

func propGoBuild(r *propRand) []byte {
	reps := 5 + r.intn(20)
	step := 1 + r.intn(3)
	var b strings.Builder
	b.WriteString("# example.com/pkg\n")
	for i := 0; i < reps; i++ {
		fmt.Fprintf(&b, "a/f.go:%d:14: error: cannot use value as type\n", 4+i*step)
	}
	fmt.Fprintf(&b, "b/f.go:%d:2: undefined: missing\n", 1+r.intn(30))
	return []byte(b.String())
}

func propTsc(r *propRand) []byte {
	reps := 5 + r.intn(20)
	code := fmt.Sprintf("TS%d", 2300+r.intn(90))
	var b strings.Builder
	for i := 0; i < reps; i++ {
		fmt.Fprintf(&b, "src/app.ts(%d,%d): error %s: type mismatch\n", i+1, 3+r.intn(5), code)
	}
	fmt.Fprintf(&b, "Found %d errors.\n", reps)
	return []byte(b.String())
}

func propEslint(r *propRand) []byte {
	reps := 4 + r.intn(10)
	rule := []string{"no-undef", "semi", "no-unused-vars"}[r.intn(3)]
	var b strings.Builder
	b.WriteString("\n/tmp/proj/app.js\n")
	for i := 0; i < reps; i++ {
		fmt.Fprintf(&b, "  %d:1  error  bad value  %s\n", i+1, rule)
	}
	fmt.Fprintf(&b, "\n✖ %d problems (%d errors, 0 warnings)\n", reps, reps)
	return []byte(b.String())
}

func propMypy(r *propRand) []byte {
	reps := 4 + r.intn(10)
	code := []string{"return-value", "assignment", "arg-type"}[r.intn(3)]
	var b strings.Builder
	for i := 0; i < reps; i++ {
		fmt.Fprintf(&b, "m.py:%d:%d: error: Incompatible type  [%s]\n", i+2, 1+r.intn(9), code)
	}
	fmt.Fprintf(&b, "Found %d errors in 1 file\n", reps)
	return []byte(b.String())
}

func propCargoBuild(r *propRand) []byte {
	reps := 2 + r.intn(4)
	var b strings.Builder
	b.WriteString("   Compiling shop v0.1.0 (/work)\n")
	for i := 0; i < reps; i++ {
		fmt.Fprintf(&b, "error[E03%02d]: mismatched types\n --> src/lib.rs:%d:5\n  |\n%d |     x\n  |     ^ expected u8\n\n", 8+r.intn(10), i+3, i+3)
	}
	fmt.Fprintf(&b, "error: could not compile shop (lib) due to %d previous errors\n", reps)
	return []byte(b.String())
}

func propCargoTest(r *propRand) []byte {
	reps := 1 + r.intn(3)
	var b strings.Builder
	b.WriteString("running 4 tests\ntest t::ok ... ok\ntest t::also_ok ... ok\n")
	for i := 0; i < reps; i++ {
		fmt.Fprintf(&b, "test t::bad%d ... FAILED\n", i)
	}
	b.WriteString("\nfailures:\n\n")
	for i := 0; i < reps; i++ {
		fmt.Fprintf(&b, "---- t::bad%d stdout ----\nthread 't::bad%d' panicked at src/lib.rs:%d:5:\nleft == right failed\n\n", i, i, 8+i)
	}
	fmt.Fprintf(&b, "test result: FAILED. %d passed; %d failed; 0 ignored\n\nerror: test failed, to rerun pass --lib\n", 4-reps, reps)
	return []byte(b.String())
}

func propGitStatus(r *propRand) []byte {
	n := 1 + r.intn(5)
	var b strings.Builder
	b.WriteString("On branch main\nChanges not staged for commit:\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "\tmodified:   src/file%d.go\n", i)
	}
	b.WriteString("\nUntracked files:\n")
	fmt.Fprintf(&b, "\tsrc/new%d.go\n\nno changes added to commit (use \"git add\" and/or \"git commit -a\")\n", r.intn(20))
	return []byte(b.String())
}

func propPytest(r *propRand) []byte {
	n := 1 + r.intn(3)
	var b strings.Builder
	b.WriteString("============================= test session starts ==============================\ncollected 2 items\n\ntest_a.py .F\n\n=== FAILURES ===\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "___ test_bad%d ___\n\n    def test_bad%d():\n>       assert add(1,2) == 4\nE       assert %d == 4\n\ntest_a.py:%d: AssertionError\n", i, i, 3+i, 5+i)
	}
	fmt.Fprintf(&b, "=== short test summary info ===\nFAILED test_a.py::test_bad0\n=== %d failed, 1 passed in 0.01s ===\n", n)
	return []byte(b.String())
}

func propertySamples(t *testing.T) []propertySample {
	t.Helper()
	r := newPropRand(0x5eed1234)
	var samples []propertySample
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		family := e.Name()
		for _, c := range loadFixtures(t, family) {
			samples = append(samples, propertySample{family: family, raw: c.raw})
			samples = append(samples, propertySample{family: family, raw: propPerturb(r, c.raw)})
		}
	}
	generators := []struct {
		family string
		gen    func(*propRand) []byte
	}{
		{"go-test", propGoTestJSON},
		{"cc", propCC},
		{"go-build", propGoBuild},
		{"tsc", propTsc},
		{"eslint", propEslint},
		{"mypy", propMypy},
		{"cargo-build", propCargoBuild},
		{"cargo-test", propCargoTest},
		{"git-status", propGitStatus},
		{"pytest", propPytest},
	}
	for _, g := range generators {
		for i := 0; i < 6; i++ {
			raw := g.gen(r)
			samples = append(samples, propertySample{family: g.family, raw: raw})
			samples = append(samples, propertySample{family: g.family, raw: propPerturb(r, raw)})
		}
	}
	return samples
}

// TestCorrectnessReducerProperties is the deterministic property check over
// every registered reducer: no panics, stable output, bounded length, and for
// the reducer that owns a sample, a non-empty view that the guard accepts.
func TestCorrectnessReducerProperties(t *testing.T) {
	samples := propertySamples(t)
	names := ReducerNames()
	for _, s := range samples {
		for _, name := range names {
			res, panicked := propCall(name, s.raw)
			if panicked != nil {
				t.Fatalf("%s/%s panicked: %v", s.family, name, panicked)
			}
			res2, panicked := propCall(name, s.raw)
			if panicked != nil {
				t.Fatalf("%s/%s panicked on second call: %v", s.family, name, panicked)
			}
			if res != res2 {
				t.Fatalf("%s/%s unstable:\nfirst  %+v\nsecond %+v", s.family, name, res, res2)
			}
			if len(res.Text) > len(s.raw) && !propFaithful(res) {
				// Formatting decorations of a fold may add a few bytes on tiny
				// inputs; the same allowance FuzzReducers uses bounds it.
				if len(res.Text) > len(s.raw)+1024 {
					t.Fatalf("%s/%s grew from %d to %d bytes", s.family, name, len(s.raw), len(res.Text))
				}
			}
			if name != s.family || res.Text == "" || propFaithful(res) {
				continue
			}
			source := s.raw
			if res.Full != "" {
				source = []byte(res.Full)
			}
			if guard.Hides(source, []byte(res.Text)) {
				missing := guard.Missing(source, []byte(res.Text))
				first := ""
				if len(missing) > 0 {
					first = missing[0]
				}
				t.Errorf("%s/%s returned a view the guard rejects (missing=%d first=%q)\n%s", s.family, name, len(missing), first, res.Text)
			}
		}
	}
}

// TestCorrectnessReducerPropertyStrictLength checks the stronger invariant on
// generated realistic inputs large enough to be worth reducing: no reducer may
// expand them.
func TestCorrectnessReducerPropertyStrictLength(t *testing.T) {
	samples := propertySamples(t)
	for _, s := range samples {
		if len(s.raw) < 1024 {
			continue
		}
		for _, name := range ReducerNames() {
			if name != s.family {
				continue
			}
			res, panicked := propCall(name, s.raw)
			if panicked != nil {
				t.Fatalf("%s/%s panicked: %v", s.family, name, panicked)
			}
			if res.Text == "" || propFaithful(res) {
				continue
			}
			if len(res.Text) > len(s.raw) {
				t.Fatalf("%s/%s expanded a %d-byte input to %d bytes", s.family, name, len(s.raw), len(res.Text))
			}
		}
	}
}
