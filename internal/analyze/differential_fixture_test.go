package analyze

import (
	"bytes"
	"os"
	"sort"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func differentialCompact(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
}

// TestDifferentialFixturesAgainstRaw compares every captured fixture raw with
// its reduced view. Each distinct diagnostic line must still be present, or
// the compact notation that stands for it must be verified by the guard.
func TestDifferentialFixturesAgainstRaw(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		family := e.Name()
		for _, c := range loadFixtures(t, family) {
			t.Run(family+"/"+c.name, func(t *testing.T) {
				res := ReduceForTest(family, c.raw)
				if res.Text == "" {
					t.Fatalf("fixture %s/%s was refused", family, c.name)
				}
				text := []byte(res.Text)

				// Verify the header-based compact notations explicitly.
				verified := ""
				switch {
				case bytes.HasPrefix(text, []byte(guard.PathsHeader)):
					if !guard.SamePaths(c.raw, text) {
						t.Fatalf("SamePaths rejects the grouped path view")
					}
					verified = "SamePaths"
				case bytes.HasPrefix(text, []byte(guard.SearchHeader)):
					if !guard.SameSearch(c.raw, text) {
						t.Fatalf("SameSearch rejects the compact numbered search view")
					}
					verified = "SameSearch"
				case bytes.Contains(text, []byte(guard.FindingsPrefix)):
					if !guard.ExactFindings(string(c.raw), res.Text) {
						t.Fatalf("ExactFindings rejects the same-findings view")
					}
					verified = "ExactFindings"
				}
				if strings.Contains(res.Text, "[repeat ") && guard.ExactSeries(string(c.raw), res.Text) {
					verified = "ExactSeries"
				}
				if verified == "" && guard.SameMypy(c.raw, text) {
					verified = "SameMypy"
				}

				compactText := differentialCompact(res.Text)
				guarded := !guard.Hides(c.raw, text)
				for _, line := range guard.DiagnosticLines(c.raw) {
					if strings.Contains(compactText, differentialCompact(line)) {
						continue // present verbatim (ignoring layout whitespace)
					}
					if verified != "" || guarded {
						continue // accounted for by a notation verifier
					}
					t.Fatalf("diagnostic line vanished unaccounted: %q\nverified=%q guarded=%v\n--- raw diagnostic lines ---\n%q\n--- reduced ---\n%s",
						line, verified, guarded, guard.DiagnosticLines(c.raw), res.Text)
				}

				if missing := guard.Missing(c.raw, text); len(missing) > 0 {
					if verified != "" || guarded {
						t.Logf("missing %d lines accounted by %s/guard", len(missing), verified)
					} else {
						t.Fatalf("Missing reports unaccounted diagnostics: %q", missing)
					}
				}
			})
		}
	}
}
