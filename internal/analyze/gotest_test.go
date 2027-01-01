package analyze

import (
	"strings"
	"testing"
)

// A large run must stay linear: the summary used to rescan the event stream
// for every package, which is quadratic.
func BenchmarkGoTestSummaryManyPackages(b *testing.B) {
	var sb strings.Builder
	for p := 0; p < 500; p++ {
		for i := 0; i < 100; i++ {
			sb.WriteString(`{"Action":"run","Package":"pkg` + itoa(p) + `","Test":"T` + itoa(i) + `"}` + "\n")
			sb.WriteString(`{"Action":"pass","Package":"pkg` + itoa(p) + `","Test":"T` + itoa(i) + `"}` + "\n")
		}
		sb.WriteString(`{"Action":"pass","Package":"pkg` + itoa(p) + `"}` + "\n")
	}
	raw := []byte(sb.String())
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reduceGoTestJSON(raw)
	}
}
