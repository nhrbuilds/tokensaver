package analyze

import (
	"strings"
	"testing"

	"tokensaver/internal/evidence"
)

func TestResultEvidence(t *testing.T) {
	raw := []byte("line one\nline two\nline three\n")
	kept := Result{Text: string(raw)}
	s := kept.Evidence(raw)
	if s.Class != evidence.EvidencePreserving || !s.Complete || s.Truncated || !s.Exact || s.Warning() != "" {
		t.Fatalf("complete result %+v", s)
	}
	cut := Result{Text: "line one\n", Full: string(raw), Cut: true}
	s = cut.Evidence(raw)
	if !s.Truncated || s.Complete || !s.Recoverable || s.Warning() == "" {
		t.Fatalf("cut result %+v", s)
	}
	if s.OriginalBytes != int64(len(raw)) || s.ReturnedBytes != int64(len("line one\n")) {
		t.Fatalf("cut sizes %+v", s)
	}
	if s.OmittedLines != 2 {
		t.Fatalf("omitted lines %d", s.OmittedLines)
	}
	// A result that lists every finding unfolded is complete though cut.
	unfolded := Result{Text: "summary\n", Cut: true, Complete: strings.Repeat("finding\n", 3)}
	s = unfolded.Evidence(raw)
	if !s.Complete || !s.Recoverable || s.Exact {
		t.Fatalf("unfolded result %+v", s)
	}
}
