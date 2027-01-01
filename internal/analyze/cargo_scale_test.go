package analyze

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func cargoRepeatedLocations(n int) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "warning: unused variable: `x`\n --> src/main.rs:%d:9\n  |\n%d |     let x = %d;\n  |         ^ help: use `_x`\n\n", i+1, i+1, i)
	}
	b.WriteString("warning: 1 warning emitted\n")
	return []byte(b.String())
}

func cargoDistinctVariants(n int) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "error[E0308]: mismatched types\n --> src/main.rs:%d:9\n  |\n  = note: expected `u32` case %d\n\n", i+1, i)
	}
	b.WriteString("error: could not compile `app` (bin \"app\") due to 1 previous error\n")
	return []byte(b.String())
}

func cargoMixed(n int) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i%3 == 0 {
			fmt.Fprintf(&b, "error[E0308]: mismatched types\n --> src/main.rs:%d:9\n  |\n  = note: expected `u32`\n\n", i+1)
		} else if i%3 == 1 {
			fmt.Fprintf(&b, "warning: unused variable: `y%d`\n --> src/util.rs:%d:5\n  |\n  = help: this is a very long help message that keeps going to exercise the signature builder without making the parser slow: %s\n\n", i, i+1, strings.Repeat("detail ", 20))
		} else {
			fmt.Fprintf(&b, "error[E0425]: cannot find value `missing_%d` in this scope\n --> src/lib.rs:%d:1\n\n", i, i+1)
		}
	}
	return []byte(b.String())
}

func timeReduce(family string, raw []byte) time.Duration {
	start := time.Now()
	if res := ReduceForTest(family, raw); res.Text == "" {
		panic("not recognized")
	}
	return time.Since(start)
}

func TestCargoGroupingScales(t *testing.T) {
	cases := []struct {
		name string
		gen  func(int) []byte
	}{
		{"repeated locations", cargoRepeatedLocations},
		{"distinct variants", cargoDistinctVariants},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			small := timeReduce("cargo-build", c.gen(1500))
			large := timeReduce("cargo-build", c.gen(12000)) // 8x the size
			t.Logf("%s: n=1500 %v, n=12000 %v, ratio %.1f", c.name, small, large, float64(large)/float64(small+time.Microsecond))
			// Linear growth makes the 8x input about 8x slower; a quadratic
			// scan makes it about 64x slower. The bound sits between them.
			if small > 2*time.Millisecond && large > 24*small {
				t.Fatalf("super-linear growth: n=1500 %v, n=12000 %v (ratio %.1f)", small, large, float64(large)/float64(small))
			}
		})
	}
}

func BenchmarkCargoRepeatedLocations(b *testing.B) {
	raw := cargoRepeatedLocations(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if res := ReduceForTest("cargo-build", raw); res.Text == "" {
			b.Fatal("not recognized")
		}
	}
}

func BenchmarkCargoDistinctVariants(b *testing.B) {
	raw := cargoDistinctVariants(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if res := ReduceForTest("cargo-build", raw); res.Text == "" {
			b.Fatal("not recognized")
		}
	}
}

func BenchmarkCargoMixed(b *testing.B) {
	raw := cargoMixed(3000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if res := ReduceForTest("cargo-build", raw); res.Text == "" {
			b.Fatal("not recognized")
		}
	}
}
