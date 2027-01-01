package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
)

func TestRawLines(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	t.Chdir(t.TempDir())
	t.Setenv("TOKENSAVER_RUN", "templates")
	o.Check = CheckRequest{RawLines: true, Since: "lines", Store: cache.Store{Dir: filepath.Join(t.TempDir(), "d"), TTL: time.Minute}}
	// The registered user filter normally caps sh at five lines.
	data := strings.Repeat("abc\n", 42) + "end"
	if err := os.WriteFile("input", []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := []string{"sh", "-c", "echo once >> calls; cat input; if test -f fail; then exit 19; fi"}
	call := func(exit int, args ...string) string {
		t.Helper()
		out.Reset()
		s, err := Command(t.Context(), append(cmd, args...), o)
		if err != nil || s.Exit != exit || s.ID != "" || s.Filter != "lines" || !s.Comparable || s.Returned != int64(out.Len()) || s.Original != int64(len(data)) {
			t.Fatal(s, err)
		}
		return out.String()
	}
	tag, body, ok := strings.Cut(call(0), " full\n")
	if !ok || body != data {
		t.Fatal(tag, body)
	}
	o.Check.Since = tag
	if got := call(0); got != "lines unchanged\n" {
		t.Fatal(got)
	}
	if got := call(0, "sh", "--password", "synthetic-value"); got != NoCheck+data {
		t.Fatal(got)
	}
	if err := os.WriteFile("fail", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := call(19); got != NoCheck+data {
		t.Fatal(got)
	}
	if calls, err := os.ReadFile("calls"); err != nil || string(calls) != strings.Repeat("once\n", 4) {
		t.Fatal(err, string(calls))
	}
}
