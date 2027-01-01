#!/bin/bash
B=$(cd "${1:?usage: $0 B}" && pwd) || exit 1
export HOME="$B/home4" PATH="$B/bin:$PATH" RTK_TELEMETRY_DISABLED=1 NO_COLOR=1
export GOCACHE="$B/gocache" GOFLAGS=-buildvcs=false
mkdir -p "$HOME" "$B/bench/go" "$B/bench/js" "$B/bench/sh"
say() { printf '\n===== %s\n' "$1"; }

cd "$B/bench/go" || exit 1
printf 'module benchx\n\ngo 1.26\n' > go.mod
printf 'package a\n\nfunc Add(a, b int) int { return a + b }\nfunc Unused() int { return 1 }\n' > a.go
cat > a_test.go <<'EOF'
package a

import (
	"fmt"
	"testing"
)

func TestAdd(t *testing.T)      { Add(1, 2) }
func BenchmarkAdd(b *testing.B) { for b.Loop() { Add(1, 2) } }
func ExampleAdd()               { fmt.Println(Add(1, 2)) 
	// Output: 3
}
EOF
for args in "-bench . -benchtime 100x" "-cover" "-list ." ; do
  say "go test $args"
  echo "--- raw";        go test $args ./... 2>&1
  echo "--- tokensaver"; tokensaver run go test $args ./...
  echo "--- rtk";        rtk go test $args ./... 2>&1
done

say "go test race detector report, non -v"
cat > r_test.go <<'EOF'
package a

import "testing"

func TestRace(t *testing.T) {
	x := 0
	done := make(chan struct{})
	go func() { x++; close(done) }()
	x++
	<-done
}
EOF
tokensaver run go test -race -run TestRace ./... | head -30
rm r_test.go

say "eslint small run"
cd "$B/bench/js" || exit 1
printf 'export default [{rules:{"no-unused-vars":"error","no-undef":"error"}}];\n' > eslint.config.mjs
printf 'const unused = 1;\nmarkerUndefinedJs();\n' > a.js
echo "raw=$(eslint a.js 2>&1 | wc -c) ts=$(tokensaver run eslint a.js | wc -c)"
tokensaver run eslint a.js | head -c 300; echo

say "mypy"
command -v mypy >/dev/null && { printf 'x: int = "s"\n' > t.py; echo "raw=$(mypy t.py 2>&1 | wc -c) ts=$(tokensaver run mypy t.py | wc -c)"; tokensaver run mypy t.py | head -c 300; echo; } || echo "  not installed"

say "startup time"
for c in "tokensaver version" "rtk --version"; do
  python3 - "$c" <<'EOF'
import subprocess, sys, time, statistics
ts = []
for _ in range(60):
    t = time.perf_counter(); subprocess.run(sys.argv[1].split(), capture_output=True); ts.append((time.perf_counter() - t) * 1000)
print(f"  {sys.argv[1]:22} {statistics.median(ts):.1f} ms")
EOF
done
GODEBUG=inittrace=1 tokensaver version 2>&1 | awk '/^init /{split($0,a," "); ms=a[5]; if (ms+0 > 0.5) print "  "$0}' | head
