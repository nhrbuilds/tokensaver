package condense

import (
	"strings"

	"tokensaver/internal/evidence"
)

// Evidence describes what Finish returned for this writer's input. The writer
// already tracks every fact the contract needs, so the status is derived
// rather than tracked twice.
//
// A lossless writer (Alloc) is complete whenever it did not overflow: it
// keeps every line. A heuristic writer (Heuristic: Compact or Focus) is
// complete only while it did not clip.
func (w *Writer) Evidence(text string) evidence.Status {
	s := evidence.Status{
		Class:         evidence.Lossless,
		OriginalBytes: w.Original,
		ReturnedBytes: int64(len(text)),
	}
	if !w.lossless || w.Compact || w.Focus != nil {
		s.Class = evidence.Heuristic
	}
	s.Truncated = w.Overflowed() || w.Clipped()
	s.Complete = !s.Truncated
	s.Exact = s.Complete && s.Class == evidence.Lossless && int64(len(text)) == w.Original
	if s.Truncated {
		returned := strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
		if w.lineNo > returned {
			s.OmittedLines = w.lineNo - returned
		}
	}
	return s
}
