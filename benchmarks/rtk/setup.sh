#!/bin/sh
# Builds throwaway projects with known failures under $1.
set -e
mkdir -p "${1:?usage: setup.sh B}"
B=$(cd "$1" && pwd)
export HOME="$B/home"
P="$B/proj"
mkdir -p "$HOME"
mkdir -p "$P"

# --- Go: passing, failing, panicking, hanging and non-compiling packages
mkdir -p "$P/gopass" "$P/gofail/shop" "$P/gopanic" "$P/gobuild" "$P/gotimeout"
printf 'module gopass\n\ngo 1.26\n' > "$P/gopass/go.mod"
cat > "$P/gopass/a_test.go" <<'EOF'
package a

import (
	"fmt"
	"testing"
)

func TestMany(t *testing.T) {
	for i := 0; i < 300; i++ {
		t.Run(fmt.Sprintf("case%d", i), func(t *testing.T) {})
	}
}
EOF
printf 'module gofail\n\ngo 1.26\n' > "$P/gofail/go.mod"
cat > "$P/gofail/shop/shop_test.go" <<'EOF'
package shop

import (
	"fmt"
	"testing"
)

func TestOK(t *testing.T) {
	for i := 0; i < 100; i++ {
		t.Run(fmt.Sprintf("c%d", i), func(t *testing.T) {})
	}
}

func TestTotal(t *testing.T) { t.Errorf("got 450 want 400 MARKER_GOASSERT") }
EOF
printf 'module gopanic\n\ngo 1.26\n' > "$P/gopanic/go.mod"
cat > "$P/gopanic/a_test.go" <<'EOF'
package a

import "testing"

func TestFirst(t *testing.T) { t.Error("MARKER_FIRSTFAIL") }

func TestBoom(t *testing.T) {
	var m map[string]int
	m["x"] = 1
}
EOF
printf 'module gobuild\n\ngo 1.26\n' > "$P/gobuild/go.mod"
printf 'package main\n\nfunc main() {\n\tvar x int = "nope"\n\tundefinedThing()\n}\n' > "$P/gobuild/main.go"
printf 'module gotimeout\n\ngo 1.26\n' > "$P/gotimeout/go.mod"
cat > "$P/gotimeout/a_test.go" <<'EOF'
package a

import (
	"testing"
	"time"
)

func TestHang(t *testing.T) { time.Sleep(time.Minute) }
EOF

# --- pytest: assertion failure, collection error, hard crash
mkdir -p "$P/pyfail" "$P/pycollect" "$P/pycrash"
{
  i=0; while [ $i -lt 60 ]; do printf 'def test_ok%s():\n    assert True\n\n' $i; i=$((i+1)); done
  printf 'def test_total():\n    got = 450\n    assert got == 400, "MARKER_PYASSERT"\n'
} > "$P/pyfail/test_shop.py"
printf 'import does_not_exist_marker_mod\n\ndef test_a():\n    pass\n' > "$P/pycollect/test_c.py"
printf 'import os\n\ndef test_a():\n    pass\n\ndef test_crash():\n    os.abort()\n' > "$P/pycrash/test_x.py"

# --- cargo: compile error and failing test (no dependencies)
mkdir -p "$P/rsbuild/src" "$P/rstest/src"
printf '[package]\nname="rsbuild"\nversion="0.1.0"\nedition="2021"\n' > "$P/rsbuild/Cargo.toml"
printf 'pub fn a() -> i32 {\n    let x: i32 = "s";\n    x\n}\npub fn b() -> i32 {\n    missing_marker_fn()\n}\n' > "$P/rsbuild/src/lib.rs"
printf '[package]\nname="rstest"\nversion="0.1.0"\nedition="2021"\n' > "$P/rstest/Cargo.toml"
{
  printf '#[cfg(test)]\nmod t {\n'
  i=0; while [ $i -lt 40 ]; do printf '    #[test] fn ok%s() {}\n' $i; i=$((i+1)); done
  printf '    #[test] fn total() { assert_eq!(450, 400, "MARKER_RSASSERT"); }\n}\n'
} > "$P/rstest/src/lib.rs"

# --- JS / Python linters and type checker
mkdir -p "$P/ts" "$P/lint"
printf 'const a: number = "x";\nconst b: string = 5;\nmarkerUndefinedTs();\n' > "$P/ts/a.ts"
printf 'import os\nimport sys\n\ndef f():\n    return marker_undefined_py\n' > "$P/lint/a.py"

# --- a failing build script whose error sits in the middle of long noise
mkdir -p "$P/mk"
{
  printf 'all:\n'
  printf '\t@for i in $$(seq 1 200); do echo "compiling unit $$i"; done\n'
  printf '\t@echo "MARKER_MAKEERR: disk quota exceeded while writing artifact"\n'
  printf '\t@for i in $$(seq 1 200); do echo "cleaning unit $$i"; done\n'
  printf '\t@exit 3\n'
} > "$P/mk/Makefile"

# --- git repository with a code change, a lockfile churn and history
mkdir -p "$P/repo/src" "$P/repo/node_modules/pkg"
cd "$P/repo"
git init -q -b main
git config user.email t@t.t
git config user.name t
printf 'node_modules/\n' > .gitignore
i=0; while [ $i -lt 30 ]; do
  printf 'func handleRequest%s() {} // v1\n' $i > src/file$i.go
  git add -A
  git commit -qm "change number $i" -m "Body of commit $i explaining the reasoning in some detail.
Refs: #$i"
  i=$((i+1))
done
seq 1 300 | sed 's/.*/{"dep":&,"v":"1.0.0"},/' > package-lock.json
git add -A && git commit -qm "add lockfile"
seq 1 300 | sed 's/.*/{"dep":&,"v":"2.0.0"},/' > package-lock.json
printf 'func handleRequest3() { MARKER_DIFFADD() }\n' > src/file3.go
echo x > untracked_marker.txt
i=0; while [ $i -lt 80 ]; do echo x > node_modules/pkg/f$i.js; i=$((i+1)); done
