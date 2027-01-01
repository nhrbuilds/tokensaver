package guard

import "testing"

func TestValidJSONUnicode(t *testing.T) {
	for _, raw := range []string{`{"ok":"👋"}`, `"�"`, `"\uD83D\uDC4B"`, `"\\ud800"`, `"\t\u0000"`} {
		if !ValidJSON([]byte(raw)) {
			t.Errorf("rejected %q", raw)
		}
	}
	for _, raw := range []string{"", "[] false", "\"\xff\"", `"\ud800"`, `"\uD800\u0041"`, `"\uDC00"`, `"\\\ud800"`, `"\u123"`} {
		if ValidJSON([]byte(raw)) {
			t.Errorf("accepted %q", raw)
		}
	}
}
