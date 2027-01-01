package analyze

import (
	"strconv"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

// The run and MCP paths print the raw output instead of a view that the guard
// finds a diagnostic missing from, so a cargo view must satisfy it.
func TestCargoBuildViewPassesGuard(t *testing.T) {
	block := func(path, line string) string {
		return "error[E0308]: mismatched types\n --> " + path + ":" + line + ":5\n  |\n" +
			line + " |     f(x)\n  |       ^ expected `u8`\n\n"
	}
	tail := "error: could not compile `shop` (lib) due to 2 previous errors\n"
	labelled := "error[E0308]: mismatched types\n --> src/lib.rs:4:9\n  |\n" +
		"3 |     let e: io::Error = open();\n  |            --------- expected because of this Error\n" +
		"4 |     run(e)\n  |         ^ expected `MyError`, found `io::Error`\n\n"
	for name, raw := range map[string]string{
		"repeated":     block("src/a.rs", "3") + block("src/b.rs", "7") + tail,
		"danger path":  block("src/error.rs", "3") + block("src/panic.rs", "7") + tail,
		"danger label": labelled + "error: could not compile `shop` (lib) due to 1 previous error\n",
		"danger crate": "   Compiling quick-error v2.0.1\n" + block("src/a.rs", "3") + tail,
		"crlf":         strings.ReplaceAll(block("src/a.rs", "3")+block("src/b.rs", "7")+tail, "\n", "\r\n"),
		"real":         rustcBorrow,
		"multiline":    rustcMultiline,
	} {
		got := reduceCargoBuild([]byte(raw)).Text
		if missing := guard.Missing([]byte(raw), []byte(got)); len(missing) > 0 {
			t.Errorf("%s: guard rejects the view, missing %q\n%s", name, missing, got)
		}
		if strings.Contains(got, "\r") {
			t.Errorf("%s: view keeps a carriage return", name)
		}
	}
	// Repetition is still counted and every location named.
	got := reduceCargoBuild([]byte(block("src/a.rs", "3") + block("src/b.rs", "7") + tail)).Text
	for _, want := range []string{"(×2)", "--> src/a.rs:3:5", "--> src/b.rs:7:5"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

// A warning storm collapses, but never past a line the guard counts.
func TestCargoWarningStormPassesGuard(t *testing.T) {
	for _, path := range []string{"src/error.rs", "src/lib.rs"} {
		var raw strings.Builder
		for i := range 5 {
			line := strconv.Itoa(i + 2)
			raw.WriteString("warning: unused variable: `v`\n --> " + path + ":" + line + ":9\n  |\n" + line + " |     let v = 1;\n  |         ^ help: prefix it: `_v`\n\n")
		}
		raw.WriteString("warning: `shop` (lib) generated 5 warnings\n")
		got := reduceCargoBuild([]byte(raw.String())).Text
		if missing := guard.Missing([]byte(raw.String()), []byte(got)); len(missing) > 0 {
			t.Errorf("%s: guard rejects, missing %q\n%s", path, missing, got)
		}
		if path == "src/lib.rs" && (!strings.Contains(got, "src/lib.rs:4:9") || !strings.Contains(got, "+2 more") || strings.Contains(got, "lib.rs:6:9")) {
			t.Errorf("storm not collapsed:\n%s", got)
		}
		if !strings.Contains(got, "(×5)") {
			t.Errorf("count missing:\n%s", got)
		}
	}
}

// Underline art is dropped from a label; the label's own text is not.
func TestCargoLabelKeepsItsFirstCharacters(t *testing.T) {
	for _, label := range []string{"_ => unreachable!()", "-1 is out of range", "-> expected here", "|x| x + 1", "~ home", "+ adds"} {
		for _, art := range []string{"  |     ^^^ ", "  | --- ^^^ ", "  | |_______^ ", "  |     "} {
			got := cargoDetail([]string{"7 |     x", art + label})
			if len(got) != 2 || !got[0].source() || got[1].text != label {
				t.Errorf("%q + %q: %+v", art, label, got)
			}
		}
	}
}

// A failing test run: the FAILED lines and the failures heading are lines the
// guard counts, so a view without them would never be shown.
func TestCargoTestViewPassesGuard(t *testing.T) {
	var raw strings.Builder
	raw.WriteString("   Compiling shop v0.1.0 (/work)\n    Finished `test` profile in 2.11s\n     Running unittests src/lib.rs (target/debug/deps/shop-1)\n\nrunning 42 tests\n")
	for i := range 40 {
		raw.WriteString("test cart::case_" + strconv.Itoa(i) + " ... ok\n")
	}
	raw.WriteString("test cart::error_path ... ok\ntest cart::rounding ... FAILED\ntest cart::empty ... FAILED\n\nfailures:\n\n" +
		"---- cart::rounding stdout ----\nthread 'cart::rounding' panicked at src/cart.rs:310:9:\ncents drifted\n\n" +
		"---- cart::empty stdout ----\nthread 'cart::empty' panicked at src/cart.rs:402:14:\ncalled `Option::unwrap()` on a `None` value\n\n" +
		"failures:\n    cart::rounding\n    cart::empty\n\ntest result: FAILED. 40 passed; 2 failed; 0 ignored; finished in 0.31s\n\nerror: test failed, to rerun pass `--lib`\n")
	got := reduceCargoTest([]byte(raw.String())).Text
	if missing := guard.Missing([]byte(raw.String()), []byte(got)); len(missing) > 0 {
		t.Fatalf("guard rejects the view, missing %q\n%s", missing, got)
	}
	if strings.Contains(got, "case_7 ... ok") || len(got) > len(raw.String())/2 {
		t.Fatalf("passing tests kept:\n%s", got)
	}
}

// Warnings that share a message but not their fix are not collapsed: the
// first site's suggestion would read as the fix for all of them.
func TestCargoWarningStormKeepsDifferingHelp(t *testing.T) {
	var raw strings.Builder
	for i, name := range []string{"v", "w", "names", "rows", "cols"} {
		line := strconv.Itoa(i + 2)
		raw.WriteString("warning: length comparison to zero\n --> src/lib.rs:" + line + ":8\n  |\n" + line +
			" |     if " + name + ".len() == 0 {}\n  |        ^^^^ help: using `is_empty` is clearer: `" + name + ".is_empty()`\n\n")
	}
	got := reduceCargoBuild([]byte(raw.String())).Text
	for _, want := range []string{"v.is_empty()", "w.is_empty()", "names.is_empty()", "cols.is_empty()", "src/lib.rs:6:8"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q\n%s", want, got)
		}
	}
}
