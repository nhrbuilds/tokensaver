package run

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func TestTemplateReplay(t *testing.T) {
	var lines strings.Builder
	for i := range 9 {
		for j := range 20 {
			fmt.Fprintf(&lines, "lib/task%d.ts(%d,14): error TS2322: Type 'string' is not assignable to type 'number'.\n", i, j+1)
		}
		fmt.Fprintf(&lines, "lib/task%d.ts(37,3): error TS2304: Cannot find name 'pending%d'.\n", i, i)
	}
	raw := lines.String()
	for _, tc := range []struct{ pack, templates, storage, grouped bool }{
		{false, false, true, false}, {false, true, true, false}, {true, false, true, false}, {true, true, false, false}, {true, true, true, true},
	} {
		o, out, _ := testOptions(t)
		o.Pack, o.Templates = tc.pack, tc.templates
		if !tc.storage {
			o.Store.Dir = ""
		}
		summary, err := o.Replay([]string{"tsc"}, []byte(raw), 2)
		if err != nil || summary.Exit != 2 || strings.Contains(out.String(), guard.FindingsPrefix) != tc.grouped {
			t.Fatalf("%+v: %v %+v", tc, err, summary)
		}
		if tc.grouped {
			view, _, ok := strings.Cut(out.String(), "… ")
			entry, data, err := o.Store.Load(summary.ID)
			if !ok || !guard.ExactFindings(raw, view) || !strings.HasSuffix(out.String(), "tokensaver: exit 2\n") || err != nil || entry.Exit != 2 || string(data) != raw {
				t.Fatal(err, entry, view)
			}
		}
	}
}
