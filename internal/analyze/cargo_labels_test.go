package analyze

import (
	"strings"
	"testing"
)

// rustcBorrow is rustc's output for three deliberate mistakes in new code.
const rustcBorrow = `   Compiling shop v0.1.0 (/work)
error[E0308]: mismatched types
  --> src/lib.rs:8:17
   |
 8 |     takes_owned(name)
   |     ----------- ^^^^ expected ` + "`" + `String` + "`" + `, found ` + "`" + `&str` + "`" + `
   |     |
   |     arguments to this function are incorrect
   |
note: function defined here
  --> src/lib.rs:11:4
   |
11 | fn takes_owned(s: String) -> usize {
   |    ^^^^^^^^^^^ ---------
help: try using a conversion method
   |
 8 |     takes_owned(name.to_string())
   |                     ++++++++++++

error[E0502]: cannot borrow ` + "`" + `*ledger` + "`" + ` as mutable because it is also borrowed as immutable
 --> src/lib.rs:3:5
  |
2 |     let first = &ledger[0];
  |                  ------ immutable borrow occurs here
3 |     ledger.push(String::new());
  |     ^^^^^^^^^^^^^^^^^^^^^^^^^^ mutable borrow occurs here
4 |     first.len()
  |     ----- immutable borrow later used here

error[E0382]: borrow of moved value: ` + "`" + `items` + "`" + `
  --> src/lib.rs:17:19
   |
15 | pub fn consume(items: Vec<u8>) -> (usize, usize) {
   |                ----- move occurs because ` + "`" + `items` + "`" + ` has type ` + "`" + `Vec<u8>` + "`" + `, which does not implement the ` + "`" + `Copy` + "`" + ` trait
16 |     let moved = items;
   |                 ----- value moved here
17 |     (moved.len(), items.len())
   |                   ^^^^^ value borrowed here after move
   |
help: consider cloning the value if the performance cost is acceptable
   |
16 |     let moved = items.clone();
   |                      ++++++++

Some errors have detailed explanations: E0308, E0382, E0502.
For more information about an error, try ` + "`" + `rustc --explain E0308` + "`" + `.
error: could not compile ` + "`" + `shop` + "`" + ` (lib) due to 3 previous errors
`

// Secondary labels say why an error happened. Each must survive with the
// line it points at, as must note locations and suggested code.
func TestCargoBuildKeepsSecondaryLabels(t *testing.T) {
	got := reduceCargoBuild([]byte(rustcBorrow)).Text
	for _, want := range []string{
		"2: immutable borrow occurs here",
		"3: mutable borrow occurs here",
		"4: immutable borrow later used here",
		"8: arguments to this function are incorrect",
		"8: expected `String`, found `&str`",
		"--> src/lib.rs:11:4",
		"takes_owned(name.to_string())",
		"15: move occurs because `items` has type `Vec<u8>`",
		"16: value moved here",
		"17: value borrowed here after move",
		"let moved = items.clone();",
		"could not compile `shop`",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	if t.Failed() {
		t.Log(got)
	}
}

// Errors that share a message but not their explanation stay apart, and an
// attached note survives. Identical diagnostics still fold.
func TestCargoBuildFoldsOnlyIdenticalErrors(t *testing.T) {
	block := func(file, line, label string) string {
		return "error[E0308]: mismatched types\n --> " + file + ":" + line + ":5\n  |\n" +
			line + " |     f(x)\n  |       ^ " + label + "\n  |\n  = note: see " + label + "\n\n"
	}
	distinct := reduceCargoBuild([]byte(block("src/a.rs", "3", "expected `u8`") + block("src/b.rs", "7", "expected `i64`"))).Text
	for _, want := range []string{"3: expected `u8`", "7: expected `i64`", "= note: see expected `i64`", "src/a.rs:3:5", "src/b.rs:7:5"} {
		if !strings.Contains(distinct, want) {
			t.Errorf("missing %q in\n%s", want, distinct)
		}
	}
	same := block("src/a.rs", "3", "expected `u8`")
	folded := reduceCargoBuild([]byte(same + same)).Text
	if !strings.Contains(folded, "(×2)") || strings.Count(folded, "expected `u8`") != 2 {
		t.Errorf("identical errors not folded:\n%s", folded)
	}
}

// rustcMultiline is rustc's output for two compile_error! messages holding
// blank lines, and for errors inside a macro expansion.
const rustcMultiline = `   Compiling shop v0.1.0 (/work)
error: schema check failed.
       
       column id is missing
 --> src/a.rs:2:1
  |
2 | compile_error!("schema check failed.\n\ncolumn id is missing");
  | ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

error: schema check failed.
       
       column total is missing
 --> src/b.rs:3:1
  |
3 | compile_error!("schema check failed.\n\ncolumn total is missing");
  | ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

error: expected identifier, found metavariable
  --> src/lib.rs:10:16
   |
10 |         pub fn $t() {
   |                ^^ expected identifier, found metavariable
...
17 | wired!(u8, u16, u32);
   | -------------------- in this macro invocation
   |
   = note: this error originates in the macro ` + "`" + `wired` + "`" + ` (in Nightly builds, run with -Z macro-backtrace for more info)

error: could not compile ` + "`" + `shop` + "`" + ` (lib) due to 3 previous errors
`

// rustc pads a blank line inside a message, so it does not end the
// diagnostic: the location and the rest of the message must stay.
func TestCargoBuildKeepsMultilineMessages(t *testing.T) {
	got := reduceCargoBuild([]byte(rustcMultiline)).Text
	for _, want := range []string{
		"column id is missing", "src/a.rs:2:1",
		"column total is missing", "src/b.rs:3:1",
		"in this macro invocation", "src/lib.rs:10:16",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

// Labels under a help span and arrows in build script output are facts too.
func TestCargoBuildKeepsHelpLabelsAndStrayArrows(t *testing.T) {
	raw := "warning: shop@0.1.0: bindings\n  --> vendor/ffi.h:12:3\n\n  --> vendor/ffi.h:44:1\n\n" +
		"error[E0277]: the trait bound is not satisfied\n --> src/lib.rs:4:9\n  |\n4 |     put(v);\n  |     ^^^ no impl\n  |\n" +
		"help: the following types implement trait `Wire`\n --> src/lib.rs:9:1\n  |\n9 | wired!(u16, u32);\n  | ^^^^^^^^^^^^^^^^\n  | |\n  | `u16`\n  | `u32`\n\n" +
		"error: could not compile `shop` (lib) due to 1 previous error\n"
	got := reduceCargoBuild([]byte(raw)).Text
	for _, want := range []string{"vendor/ffi.h:12:3", "vendor/ffi.h:44:1", "`u16`", "`u32`", "src/lib.rs:4:9", "src/lib.rs:9:1", "no impl"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}
