package evidence

import "testing"

func TestClasses(t *testing.T) {
	want := map[Class]string{Lossless: "lossless", EvidencePreserving: "evidence-preserving", Targeted: "targeted", Heuristic: "heuristic", Incomplete: "incomplete"}
	for c, s := range want {
		if c.String() != s {
			t.Errorf("%d: %q, want %q", c, c.String(), s)
		}
	}
	// The list of classes is exactly the five the plan defines.
	if len(want) != 5 {
		t.Fatal("class set changed")
	}
}

func TestPathsAreClassified(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Paths() {
		if p.Name == "" || p.Note == "" {
			t.Fatalf("path without a name or note: %+v", p)
		}
		if seen[p.Name] {
			t.Fatalf("duplicate path %q", p.Name)
		}
		seen[p.Name] = true
		if p.Class == Incomplete {
			t.Errorf("%s: a declared path must have a real class", p.Name)
		}
		if ClassOf(p.Name) != p.Class {
			t.Errorf("%s: ClassOf disagrees with the table", p.Name)
		}
	}
	for _, name := range []string{"read", "generic", "compact", "analyze", "filter", "select", "pack", "recall"} {
		if !seen[name] {
			t.Errorf("path %q is not classified", name)
		}
	}
	// Heuristic output may never be classified as evidence-preserving or
	// lossless: the reader would treat a sample as exhaustive.
	if ClassOf("compact") != Heuristic {
		t.Fatal("compact must be heuristic")
	}
	if got := ClassOf("no-such-path"); got != Incomplete {
		t.Fatalf("unknown path class %v", got)
	}
}

func TestWarning(t *testing.T) {
	complete := Status{Class: Lossless, Complete: true, Exact: true, OriginalBytes: 10, ReturnedBytes: 10}
	if complete.Warning() != "" {
		t.Fatal("a complete response must not warn")
	}
	cut := Status{Class: EvidencePreserving, Truncated: true, OriginalBytes: 100, ReturnedBytes: 20, OmittedLines: 7}
	if w := cut.Warning(); w == "" {
		t.Fatal("a truncated response must disclose")
	}
	if w := cut.WithRecoverable(true).Warning(); w == "" || w == cut.Warning() {
		t.Fatalf("recoverable disclosure must name recall: %q", w)
	}
	// Complete false without Truncated still warns: the response cannot be
	// treated as exhaustive.
	if (Status{Class: Incomplete, Complete: false}).Warning() == "" {
		t.Fatal("an incomplete response must disclose")
	}
}
