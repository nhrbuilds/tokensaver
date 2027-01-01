package analyze

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/filters"
)

func wantLines(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("lost %q in:\n%s", w, got)
		}
	}
}

func TestCargoKeepsOutputThatStartsLikeAStatusLine(t *testing.T) {
	printed := []string{
		"Updating row 7 failed: conflict",
		"Building index aborted, disk full",
		"Checking invariant: balance -5 < 0",
		"    Updating row 8 failed: conflict",
		"   Compiling query failed",
		"     Running migration 3 failed",
		"Downloading report: 500",
		"    Finished with 3 rows lost",
		"    Blocking on lock held by pid 7",
	}
	raw := "   Compiling demo v0.1.0 (/x/demo)\n    Finished `test` profile [unoptimized + debuginfo] target(s) in 0.44s\n" +
		"     Running unittests src/lib.rs (target/debug/deps/demo-bde48)\n\nrunning 1 test\n" +
		strings.Join(printed, "\n") + "\ntest z ... FAILED\n\ntest result: FAILED. 0 passed; 1 failed\n"
	got := ReduceForTest("cargo-test", []byte(raw)).Text
	wantLines(t, got, printed...)
	for _, noise := range []string{"Compiling demo", "target(s) in", "Running unittests"} {
		if strings.Contains(got, noise) {
			t.Errorf("kept status line %q", noise)
		}
	}
	build := strings.Join(printed, "\n") + "\nerror: build script failed\n"
	wantLines(t, ReduceForTest("cargo-build", []byte(build)).Text, printed...)
}

func TestProgressFiltersKeepLookalikeOutput(t *testing.T) {
	reg := filters.BuiltinRegistry()
	for _, c := range []struct{ command, line, tail string }{
		{"swift build", "Compiling failed: disk full", "Build complete!"},
		{"swift build", "Linking aborted: no space left", "Build complete!"},
		{"rsync -a a b", "sent 3 emails, 1 bounced", ""},
		{"terraform plan", "Refreshing state failed: access denied", "Plan: 1 to add, 0 to change, 0 to destroy."},
		{"terraform plan", "Acquiring state lock failed: held by ci", "Plan: 1 to add, 0 to change, 0 to destroy."},
	} {
		entry := reg.Match(c.command)
		if entry == nil {
			t.Fatalf("no filter for %q", c.command)
		}
		wantLines(t, entry.Apply(c.line+"\n"+c.tail+"\n"), c.line)
	}
	for name, line := range map[string]string{
		"pip-install": "Using cached model failed: checksum mismatch",
		"ninja":       "[2/3] integrity check rejected 4 rows",
		"swift":       "[1/2] migration lost 4 rows",
	} {
		raw := line + "\nerror: boom\nERROR: boom\n"
		wantLines(t, ReduceForTest(name, []byte(raw)).Text, line)
	}
}

func goEvents(lines ...string) []byte { return []byte(strings.Join(lines, "\n") + "\n") }

func TestGoTestDeadPackageKeepsPassedOutput(t *testing.T) {
	raw := goEvents(
		`{"Action":"run","Package":"m/p","Test":"TestA"}`,
		`{"Action":"output","Package":"m/p","Test":"TestA","Output":"    a_test.go:5: bad config port=0\n"}`,
		`{"Action":"pass","Package":"m/p","Test":"TestA"}`,
		`{"Action":"run","Package":"m/p","Test":"TestB"}`,
		`{"Action":"output","Package":"m/p","Output":"exit status 2\n"}`,
		`{"Action":"output","Package":"m/p","Output":"FAIL\tm/p\t0.1s\n"}`,
		`{"Action":"fail","Package":"m/p"}`,
	)
	wantLines(t, ReduceForTest("go-test", raw).Text, "bad config port=0", "TestB", "exit status 2")
}

func TestGoTestMainFailureAfterPassIsBounded(t *testing.T) {
	var events []string
	for i := range 188 {
		name := fmt.Sprintf("Test%03d", i)
		events = append(events,
			`{"Action":"run","Package":"m/p","Test":"`+name+`"}`,
			`{"Action":"output","Package":"m/p","Test":"`+name+`","Output":"    a_test.go:5: log of `+name+`\n"}`,
			`{"Action":"pass","Package":"m/p","Test":"`+name+`"}`)
	}
	events = append(events,
		`{"Action":"output","Package":"m/p","Output":"PASS\n"}`,
		`{"Action":"output","Package":"m/p","Output":"teardown: leaked 3 connections\n"}`,
		`{"Action":"output","Package":"m/p","Output":"exit status 1\n"}`,
		`{"Action":"fail","Package":"m/p"}`)
	got := ReduceForTest("go-test", goEvents(events...)).Text
	wantLines(t, got, "teardown: leaked 3 connections", "exit status 1", "log of Test187")
	if n := strings.Count(got, "\n"); n > 150 {
		t.Errorf("view has %d lines", n)
	}
}

func TestFoldLogKeepsTenfoldishOutlier(t *testing.T) {
	log := strings.Repeat("GET /a 200 5ms\n", 4) + "GET /a 200 49ms\n"
	if got, _ := FoldLog(log); !strings.Contains(got, "49ms") {
		t.Errorf("folded the outlier:\n%s", got)
	}
	keyed := strings.Repeat("done duration_ms=5\n", 4) + "done duration_ms=49\n"
	if got, _ := FoldLog(keyed); !strings.Contains(got, "=49") {
		t.Errorf("folded the outlier:\n%s", got)
	}
	jitter := "GET /a 200 1ms\nGET /a 200 3ms\nGET /a 200 2ms\nGET /a 200 4ms\nGET /a 200 1ms\n"
	if got, ok := FoldLog(jitter); !ok {
		t.Errorf("jitter not folded:\n%s", got)
	}
}
