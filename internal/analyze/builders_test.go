package analyze

import (
	"fmt"
	"strings"
	"testing"
)

const cmakeBuildOut = `[ 50%] Building C object CMakeFiles/t.dir/a.c.o
/tmp/t/a.c: In function 'main':
/tmp/t/a.c:1:24: error: returning 'char *' from a function with return type 'int' makes integer from pointer without a cast [-Wint-conversion]
    1 | int main(void){ return "x"; }
      |                        ^~~
make[2]: *** [CMakeFiles/t.dir/build.make:79: CMakeFiles/t.dir/a.c.o] Error 1
make[1]: *** [Makefile2:87: CMakeFiles/t.dir/all] Error 2
make: *** [Makefile:91: all] Error 2
`

func TestReduceCMakeBuildKeepsDiagnostics(t *testing.T) {
	res := ReduceForTest("cmake", []byte(cmakeBuildOut))
	for _, needle := range []string{
		"/tmp/t/a.c:1:24: error: returning 'char *'",
		"make: *** [Makefile:91: all] Error 2",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("cmake build summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The progress line is dropped; the source echo stays.
	if strings.Contains(res.Text, "[ 50%] Building") {
		t.Fatalf("progress line kept:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, `1 | int main(void){ return "x"; }`) {
		t.Fatalf("source echo lost:\n%s", res.Text)
	}
}

func TestReduceCMakeBuildFoldsFlood(t *testing.T) {
	var b strings.Builder
	b.WriteString("[ 50%] Building C object CMakeFiles/t.dir/a.c.o\n")
	b.WriteString("/tmp/t/a.c: In function 'main':\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "/tmp/t/a.c:%d:13: error: initialization of 'int' from 'char *' makes integer from pointer without a cast [-Wint-conversion]\n", i+2)
		fmt.Fprintf(&b, "  int v%d = \"s\";\n", i)
		b.WriteString("            ^\n")
	}
	b.WriteString("make: *** [Makefile:91: all] Error 2\n")
	res := ReduceForTest("cmake", []byte(b.String()))
	if !strings.Contains(res.Text, "(×60)") {
		t.Fatalf("cmake flood not folded:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "a.c:2-61") {
		t.Fatalf("the folded range must span every error:\n%s", res.Text)
	}
}

func TestReduceNinjaKeepsFailedMarker(t *testing.T) {
	raw := `[1/2] Building C object CMakeFiles/t.dir/a.c.o
FAILED: [code=1] CMakeFiles/t.dir/a.c.o 
/usr/bin/cc -MD -MT x.o -c /tmp/t/a.c
/tmp/t/a.c:1:24: error: boom [-Wint-conversion]
ninja: build stopped: subcommand failed.
`
	res := ReduceForTest("ninja", []byte(raw))
	for _, needle := range []string{
		"FAILED: [code=1] CMakeFiles/t.dir/a.c.o",
		"/tmp/t/a.c:1:24: error: boom",
		"ninja: build stopped: subcommand failed.",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("ninja summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The progress line, the entering-directory noise and the echoed compile
	// command are dropped.
	for _, noise := range []string{"[1/2] Building", "/usr/bin/cc -MD"} {
		if strings.Contains(res.Text, noise) {
			t.Fatalf("ninja noise kept (%q):\n%s", noise, res.Text)
		}
	}
}

func TestReduceBuilderRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "Configuring done\n"} {
		if r := ReduceForTest("cmake", []byte(in)); r.Text != "" {
			t.Fatalf("foreign builder input claimed: %q", r.Text)
		}
	}
}

func TestPlanBuilder(t *testing.T) {
	if p, ok := Analyze([]string{"cmake", "--build", "b"}); !ok || p.Name != "cmake" {
		t.Fatalf("cmake --build plan: %v %q", ok, p.Name)
	}
	if p, ok := Analyze([]string{"ninja", "-C", "b"}); !ok || p.Name != "ninja" {
		t.Fatalf("ninja plan: %v %q", ok, p.Name)
	}
	// A configure run does not compile and must be left alone.
	if _, ok := Analyze([]string{"cmake", "-S", ".", "-B", "b"}); ok {
		t.Fatal("cmake configure must not be claimed")
	}
}
