package patch

import (
	"encoding/json"
	"errors"
	"slices"
)

// Interval is an inclusive range of original, one-based line numbers.
type Interval struct {
	First, Last int
}

// Scope binds numbered replacements to the user's function selection and
// the ranges recognized in each target. Adjacent functions stay separate.
type Scope struct {
	Names []string
	Files [][]Interval
}

func (s Scope) Base(files, context []File) string {
	selection, _ := json.Marshal(s)
	return coordinateBase("within", files, context, []string{string(selection)})
}

func (s Scope) Diff(files, context []File, response []byte, structured bool) (string, error) {
	if len(s.Files) != len(files) || len(s.Names) == 0 {
		return "", errors.New("incomplete function selection")
	}
	if structured {
		array, err := structuredArray(response, "target", "first", "last", "new")
		if err != nil {
			return "", err
		}
		response = array
	}
	edits, err := parseProposal(response, s.Base(files, context))
	if err != nil {
		return "", err
	}
	return coordinateDiff(files, edits, nil, false, &s)
}

func (s Scope) permits(index, first, last int) bool {
	return slices.ContainsFunc(s.Files[index], func(span Interval) bool {
		return span.First <= first && last <= span.Last
	})
}
