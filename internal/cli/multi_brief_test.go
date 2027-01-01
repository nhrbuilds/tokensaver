package cli

import (
	"os"
	"strings"
	"testing"
)

func TestBriefCombinedNameLimits(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	const task = "Compare insertRecord and removeRecord."
	test := func(lines int, opts ...string) (string, error) {
		fn := func(name string) string {
			return "func " + name + "(){\n" + strings.Repeat("// data for full declaration\n", lines) + "println(1)\n}\n"
		}
		if err := os.WriteFile("app.go", []byte("package app\n"+fn("insertRecord")+fn("removeRecord")), 0600); err != nil {
			t.Fatal(err)
		}
		var err error
		res := captureOutput(t, func() { err = Run(append([]string{"brief", "--auto", "--task", task}, opts...)) })
		return res, err
	}
	if got, err := test(210); err != nil || strings.Count(got, "// data") != 420 || !strings.HasSuffix(got, "\nTask\n"+task+"\n") {
		t.Fatal(err, len(got))
	}
	for _, opts := range [][]string{{"--max-lines", "300"}, {"--max-chars", "12000"}, {"--max-chars", "30000", "--max-lines", "300"}, {"--task", "Explain insertRecord"}} {
		if got, err := test(210, opts...); err == nil || got != "" {
			t.Fatal(opts, len(got), err)
		}
	}
	if got, err := test(301); err == nil || got != "" {
		t.Fatal("combined default overflow", len(got), err)
	}
	if got, err := test(301, "--max-lines", "700"); err != nil || strings.Count(got, "// data") != 602 {
		t.Fatal("explicit override", len(got), err)
	}
}

func TestBriefInputTraceOptIn(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	src := "package app\nconst cutoff=123\nfunc payFee(x int)bool{return check(x)}\nfunc check(x int)bool{return x>cutoff}\nfunc waiveFee(x int)bool{return x<1}\n"
	if err := os.WriteFile("app.go", []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"brief", "--task", "Compare payFee and waiveFee on 200"}
	var err error
	for _, flags := range [][]string{{"--auto"}, {"--trace-inputs"}} {
		got := captureOutput(t, func() { err = Run(append(args, flags...)) })
		if err == nil || got != "" {
			t.Fatal(got, err)
		}
	}
	got := captureOutput(t, func() { err = Run(append(args, "--auto", "--trace-inputs")) })
	if err != nil || !strings.Contains(got, "func check") || !strings.Contains(got, "cutoff=123") {
		t.Fatal(err, got)
	}
}
