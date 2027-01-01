package analyze

import (
	"fmt"
	"strings"
	"testing"
)

func TestPlanDotnetBuild(t *testing.T) {
	p, ok := Analyze([]string{"dotnet", "build"})
	if !ok || p.Name != "dotnet-build" {
		t.Fatalf("dotnet build plan: %v %+v", ok, p)
	}
	// No flag is injected: MSBuild diagnostics are text, which recall keeps.
	if strings.Join(p.Argv, " ") != "dotnet build" {
		t.Fatalf("argv was rewritten: %q", p.Argv)
	}
	if _, ok := Analyze([]string{"dotnet", "restore"}); ok {
		t.Fatal("dotnet restore emits no diagnostics and must not be claimed")
	}
}

func TestReduceDotnetBuildFoldsFlood(t *testing.T) {
	// 120 identical MSBuild errors on consecutive lines, each with the
	// trailing project path the console appends.
	var b strings.Builder
	b.WriteString("MSBuild version 17.8.60\n  Determining projects to restore...\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&b, "/src/C.cs(%d,31): error CS0029: Cannot implicitly convert type 'string' to 'int' [/src/p.csproj]\n", i+3)
	}
	b.WriteString("    0 Warning(s)\n    120 Error(s)\n")
	res := ReduceForTest("dotnet-build", []byte(b.String()))
	if !strings.Contains(res.Text, "/src/C.cs(3-122): error CS0029") {
		t.Fatalf("flood not folded to a range:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "(×120)") {
		t.Fatalf("count missing:\n%s", res.Text)
	}
	// The project path is trimmed from the message.
	if strings.Contains(res.Text, "[/src/p.csproj]") {
		t.Fatalf("trailing project path kept in the message:\n%s", res.Text)
	}
	// Non-diagnostic lines survive.
	for _, needle := range []string{"MSBuild version", "120 Error(s)"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceDotnetBuildKeepsDistinct(t *testing.T) {
	raw := "/src/A.cs(3,31): error CS0029: Cannot implicitly convert type 'string' to 'int' [/a.csproj]\n" +
		"/src/A.cs(4,9): error CS0103: The name 'x' does not exist [/a.csproj]\n" +
		"/src/B.cs(1,1): warning CS0168: The variable 'y' is declared but never used\n"
	res := ReduceForTest("dotnet-build", []byte(raw))
	for _, needle := range []string{
		"/src/A.cs(3,31): error CS0029",
		"/src/A.cs(4,9): error CS0103",
		"/src/B.cs(1,1): warning CS0168",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("dotnet-build summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceDotnetBuildRejectsNonBuild(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "ok  \tp\t0.1s\n"} {
		if r := ReduceForTest("dotnet-build", []byte(in)); r.Text != "" {
			t.Fatalf("non-build output claimed: %q", r.Text)
		}
	}
}
