// Package evidence states how complete one tool response is and which
// promise each optimisation path makes.
//
// The project plan asks for two things here: every optimisation belongs to one
// clearly defined class, and a tool response carries one internal
// representation of its completeness. Both live in this package so a producer
// describes what it returned instead of leaving the reader to guess from the
// text.
package evidence

// Class is what a reduced view promises about the original.
type Class int

const (
	// Lossless: the original content can be reconstructed exactly.
	Lossless Class = iota
	// EvidencePreserving: every required fact survives under a defined
	// contract, checked by the guard before the view is shown.
	EvidencePreserving
	// Targeted: returns exactly the evidence the request named.
	Targeted
	// Heuristic: selects by a relevance estimate and discloses the cut.
	Heuristic
	// Incomplete: evidence cannot fit or cannot be obtained, and the response
	// says so instead of passing as exhaustive.
	Incomplete
)

func (c Class) String() string {
	switch c {
	case Lossless:
		return "lossless"
	case EvidencePreserving:
		return "evidence-preserving"
	case Targeted:
		return "targeted"
	case Heuristic:
		return "heuristic"
	default:
		return "incomplete"
	}
}

// Path classifies one way tokensaver can change what the reader sees.
type Path struct {
	Name  string
	Class Class
	Note  string
}

var paths = []Path{
	{"read", Lossless, "keeps the captured bytes; --strip-noise is the only opt-in cut"},
	{"generic", Lossless, "the generic condenser keeps every line unless a caller opts into Compact or Focus"},
	{"compact", Heuristic, "Compact and Focus sample lines by relevance and mark the omission"},
	{"analyze", EvidencePreserving, "a structured reducer keeps every diagnostic or names the full report"},
	{"filter", EvidencePreserving, "a TOML filter runs under the guard, which restores raw output if a diagnostic disappears"},
	{"select", Targeted, "returns the lines, ranges, columns or records the request named"},
	{"pack", Lossless, "reversible grouping; expand restores the original rows"},
	{"recall", Lossless, "the stored original, redacted and local"},
}

// Paths returns the classification table.
func Paths() []Path { return append([]Path(nil), paths...) }

// ClassOf returns the class recorded for a path. An unknown path is
// incomplete: a caller that cannot name its promise has not made one.
func ClassOf(name string) Class {
	for _, p := range paths {
		if p.Name == name {
			return p.Class
		}
	}
	return Incomplete
}

// Status is the completeness of one tool response.
type Status struct {
	// Class is the promise the producing path makes.
	Class Class
	// Complete reports that the response carries the evidence the request
	// needs; Exact that it is the original content byte for byte.
	Complete bool
	Exact    bool
	// Truncated reports that content present in the original is absent.
	Truncated bool
	// Recoverable reports that the original can still be retrieved.
	Recoverable bool
	// OriginalBytes and ReturnedBytes bound what the reader could have seen
	// and what it got.
	OriginalBytes int64
	ReturnedBytes int64
	// OmittedLines and OmittedRecords count what was left out when known.
	OmittedLines   int
	OmittedRecords int
}

// Warning returns a concise disclosure when completeness affects the answer,
// and nothing when the response is complete for its class. A caller that
// already prints its own disclosure (a recall hint, an omission marker) keeps
// that text instead of this sentence.
func (s Status) Warning() string {
	if s.Complete && !s.Truncated {
		return ""
	}
	if s.Truncated && s.Recoverable {
		return "output was shortened; the full text is still available from the recall store"
	}
	return "output was shortened and the full text is not available"
}

// WithRecoverable returns the status with recoverability set.
func (s Status) WithRecoverable(ok bool) Status {
	s.Recoverable = ok
	return s
}
