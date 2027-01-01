package analyze

// These tests run the real go and cargo toolchains on small crashing projects
// and check what the reducers keep of the output.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// runPlanned runs argv the way the caller does: planned, then reduced.
func runPlanned(t *testing.T, dir string, env []string, argv ...string) Result {
	t.Helper()
	plan, ok := Analyze(argv)
	if !ok {
		t.Fatalf("not claimed: %q", argv)
	}
	cmd := exec.Command(plan.Argv[0], plan.Argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, _ := cmd.CombinedOutput()
	res := plan.Reduce(out)
	if res.Text == "" {
		t.Fatalf("not recognized:\n%s", out)
	}
	return res
}

func wantAll(t *testing.T, text string, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if !strings.Contains(text, n) {
			t.Errorf("summary dropped %q:\n%s", n, text)
		}
	}
}

const crashGoTest = `package g

import (
	"fmt"
	"log"
	"os"
	"testing"
	"time"
)

func TestA(t *testing.T) {}
func TestSkip(t *testing.T) { t.Skip("needs db") }
func TestLogs(t *testing.T) { fmt.Println("ERROR: failed to flush cache; data may be lost") }

func TestBoom(t *testing.T) {
	switch os.Getenv("MODE") {
	case "goroutine":
		var m map[string]int
		d := make(chan int)
		go func() { m["a"] = 1; d <- 1 }()
		<-d
	case "panic":
		var m map[string]int
		m["a"] = 1
	case "fatal":
		log.Fatalf("cannot connect to postgres")
	case "timeout":
		fmt.Println("waiting for server")
		time.Sleep(time.Minute)
	case "throw":
		var mu chan int
		mu <- 1
	case "race":
		x, done := 0, make(chan bool)
		go func() { x++; done <- true }()
		x++
		<-done
	case "exit":
		fmt.Println("config missing: DATABASE_URL")
		os.Exit(3)
	}
}

func TestMain(m *testing.M) {
	code := m.Run()
	if os.Getenv("MODE") == "teardown" {
		log.Fatal("teardown could not drop schema")
	}
	os.Exit(code)
}
`

func TestGoTestRealCrashes(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go toolchain")
	}
	dir := writeTree(t, map[string]string{"go.mod": "module g\n\ngo 1.22\n", "a_test.go": crashGoTest})
	cases := []struct {
		mode  string
		flags []string
		want  []string
	}{
		{"goroutine", nil, []string{"panic: assignment to entry in nil map", "a_test.go:20"}},
		{"panic", nil, []string{"panic: assignment to entry in nil map", "a_test.go:24"}},
		{"fatal", nil, []string{"cannot connect to postgres"}},
		{"timeout", []string{"-timeout=2s"}, []string{"panic: test timed out after 2s", "waiting for server", "a_test.go:29"}},
		{"throw", []string{"-timeout=2s"}, []string{"panic: test timed out", "a_test.go:32"}},
		{"race", []string{"-race"}, []string{"WARNING: DATA RACE", "a_test.go:35"}},
		{"exit", nil, []string{"config missing: DATABASE_URL"}},
		{"teardown", nil, []string{"teardown could not drop schema"}},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			if c.mode == "race" {
				if out, err := exec.Command("go", "env", "CGO_ENABLED").Output(); err != nil || strings.TrimSpace(string(out)) != "1" {
					t.Skip("-race needs cgo")
				}
			}
			argv := append([]string{"go", "test", "-v", "-count=1"}, c.flags...)
			res := runPlanned(t, dir, []string{"MODE=" + c.mode}, argv...)
			wantAll(t, res.Text, c.want...)
			if res.Clean {
				t.Errorf("a failed run reported clean:\n%s", res.Text)
			}
		})
	}
	t.Run("pass", func(t *testing.T) {
		res := runPlanned(t, dir, nil, "go", "test", "-v", "-count=1")
		wantAll(t, res.Text, "3 passed, 0 failed, 1 skipped", "ERROR: failed to flush cache; data may be lost")
	})
	t.Run("-C", func(t *testing.T) {
		for _, argv := range [][]string{
			{"go", "test", "-C", dir, "-v", "-count=1"},
			{"go", "test", "-C=" + dir, "-v", "-count=1"},
		} {
			res := runPlanned(t, t.TempDir(), nil, argv...)
			wantAll(t, res.Text, "3 passed, 0 failed")
		}
	})
}

const crashCargoLib = `#[cfg(test)]
mod t {
    #[test] fn a0() {}
    #[test] #[ignore] fn ig() {}
    #[test] fn noisy() { eprintln!("ERROR: cache flush failed"); }
    #[test] fn bad() {
        match std::env::var("MODE").as_deref() {
            Ok("assert") => assert_eq!(1, 2, "ledger mismatch"),
            Ok("overflow") => { fn r(n: u64) -> u64 { let b = std::hint::black_box([n; 512]); if b[1] == u64::MAX { return 0; } r(n + 1) + b[0] } r(0); }
            Ok("abort") => { eprintln!("fatal: corrupt index"); std::process::abort() }
            Ok("exit") => std::process::exit(3),
            _ => {}
        }
    }
}
`

func TestCargoTestRealCrashes(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the cargo toolchain")
	}
	if _, err := exec.LookPath("cargo"); err != nil {
		t.Skip("cargo is not installed")
	}
	dir := writeTree(t, map[string]string{
		"Cargo.toml": "[package]\nname=\"c\"\nversion=\"0.1.0\"\nedition=\"2021\"\n",
		"src/lib.rs": crashCargoLib,
	})
	nocapture := []string{"cargo", "test", "--", "--nocapture"}
	plain := []string{"cargo", "test"}
	cases := []struct {
		mode string
		argv []string
		want []string
	}{
		{"assert", nocapture, []string{"ledger mismatch", "src/lib.rs:8:", "left: 1", "t::bad", "1 ignored"}},
		{"assert", plain, []string{"ledger mismatch", "src/lib.rs:8:", "t::bad"}},
		{"overflow", plain, []string{"has overflowed its stack", "stack overflow", "SIGABRT"}},
		{"abort", nocapture, []string{"fatal: corrupt index", "SIGABRT"}},
		{"exit", plain, []string{"exit status: 3"}},
		{"none", nocapture, []string{"1 ignored", "ERROR: cache flush failed"}},
	}
	if runtime.GOOS == "windows" {
		for i, c := range cases {
			switch c.mode {
			case "assert":
				cases[i].want[1] = filepath.FromSlash("src/lib.rs:8:")
			case "overflow":
				cases[i].want = []string{"has overflowed its stack", "STATUS_STACK_OVERFLOW"}
			case "abort":
				cases[i].want = []string{"fatal: corrupt index", "STATUS_STACK_BUFFER_OVERRUN"}
			case "exit":
				cases[i].want = []string{"exit code: 3"}
			}
		}
	}
	for _, c := range cases {
		t.Run(c.mode+" "+strings.Join(c.argv[2:], " "), func(t *testing.T) {
			res := runPlanned(t, dir, []string{"MODE=" + c.mode, "CARGO_TARGET_DIR=" + filepath.Join(dir, "target")}, c.argv...)
			wantAll(t, res.Text, c.want...)
			if strings.Contains(res.Text, "test t::a0 ... ok") {
				t.Errorf("passing test line kept:\n%s", res.Text)
			}
		})
	}
}

func TestCargoTestVerdictGluedToProgressLine(t *testing.T) {
	res := reduceCargoTest([]byte("running 2 tests\ntest t::ig ... error: test failed, to rerun pass `--lib`\n\n" +
		"Caused by:\n  process didn't exit successfully: `c` (exit status: 3)\n"))
	wantAll(t, res.Text, "error: test failed", "exit status: 3", "test t::ig ...")
}

func TestCargoTestErrorLogGluedToProgressLine(t *testing.T) {
	res := reduceCargoTest([]byte("running 1 test\ntest t::noisy ... ERROR: cache flush failed\nok\n\n" +
		"test result: ok. 1 passed; 0 failed; 0 ignored\n"))
	wantAll(t, res.Text, "ERROR: cache flush failed")
}

func TestCargoTestErrorLogGluedToVerdict(t *testing.T) {
	res := reduceCargoTest([]byte("running 1 test\ntest t::a0 ... okERROR: cache flush failed\n\n\n" +
		"test result: ok. 1 passed; 0 failed; 0 ignored\n"))
	wantAll(t, res.Text, "ERROR: cache flush failed")
}

func TestCargoTestInterruptedVerdict(t *testing.T) {
	for _, verdict := range []string{"ignored", "ok", "FAILED"} {
		raw := []byte("running 4 tests\ntest t::ig ... fatal: corrupt index\n" + verdict + "error: test failed, to rerun pass --lib\nCaused by:\n  process didn't exit successfully (signal: 6, SIGABRT: process abort signal)\n")
		res := reduceCargoTest(raw)
		wantAll(t, res.Text, "fatal: corrupt index", "error: test failed", "SIGABRT")
	}
}
