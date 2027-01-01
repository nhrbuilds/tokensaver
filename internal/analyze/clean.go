package analyze

import (
	"bytes"
	"encoding/json"
)

// noProblems is the view of a tool's own report that holds zero findings.
func noProblems(tool string) Result {
	return Result{Text: tool + ": no problems", Clean: true, NoFindings: true}
}

// ownLines reports whether doc fills whole lines of raw. A report does; a
// "[]" or "{}" inside a sentence of unrelated output does not.
func ownLines(raw, doc []byte) bool {
	i := bytes.Index(raw, doc)
	if len(doc) == 0 || i < 0 {
		return false
	}
	before := bytes.TrimRight(raw[:i], " \t\r")
	after := bytes.TrimLeft(raw[i+len(doc):], " \t\r")
	return (len(before) == 0 || before[len(before)-1] == '\n') && (len(after) == 0 || after[0] == '\n')
}

// emptyReport reports whether doc is an empty array on its own line, the clean
// report of ruff and shellcheck.
func emptyReport(raw, doc []byte) bool {
	var list []json.RawMessage
	return ownLines(raw, doc) && json.Unmarshal(doc, &list) == nil && list != nil && len(list) == 0
}

// cleanGolangci requires both top-level keys of the report and no report
// error.
func cleanGolangci(raw, doc []byte) bool {
	var rep struct {
		Issues json.RawMessage
		Report *struct{ Error string }
	}
	if !ownLines(raw, doc) || json.Unmarshal(doc, &rep) != nil || rep.Report == nil || rep.Report.Error != "" {
		return false
	}
	s := string(rep.Issues)
	return s == "[]" || s == "null"
}

func cleanBiome(raw, doc []byte) bool {
	var rep struct {
		Command     string                          `json:"command"`
		Diagnostics []json.RawMessage               `json:"diagnostics"`
		Summary     *struct{ Errors, Warnings int } `json:"summary"`
	}
	return ownLines(raw, doc) && json.Unmarshal(doc, &rep) == nil && rep.Command != "" &&
		rep.Diagnostics != nil && len(rep.Diagnostics) == 0 &&
		rep.Summary != nil && rep.Summary.Errors == 0 && rep.Summary.Warnings == 0
}
