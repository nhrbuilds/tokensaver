package analyze

import (
	"strings"

	"tokensaver/internal/evidence"
)

// Evidence adapts a reducer's Result to the completeness contract. A reducer
// is evidence-preserving: it keeps every diagnostic, or names the full report
// in Complete, or returns the faithful full text for recall. A cut result is
// therefore truncated but still complete when every finding was unfolded, and
// recoverable when the full text is available.
func (r Result) Evidence(raw []byte) evidence.Status {
	s := evidence.Status{
		Class:         evidence.EvidencePreserving,
		OriginalBytes: int64(len(raw)),
		ReturnedBytes: int64(len(r.Text)),
	}
	if len(r.Complete) > 0 {
		s.ReturnedBytes = int64(len(r.Complete))
	}
	s.Truncated = r.Cut
	s.Complete = !r.Cut || len(r.Complete) > 0
	s.Recoverable = r.Full != "" || len(r.Complete) > 0
	s.Exact = len(r.Complete) == 0 && r.Text == string(raw)
	if r.Cut {
		rawLines := strings.Count(strings.TrimSuffix(string(raw), "\n"), "\n") + 1
		textLines := strings.Count(strings.TrimSuffix(r.Text, "\n"), "\n") + 1
		if rawLines > textLines {
			s.OmittedLines = rawLines - textLines
		}
	}
	return s
}
