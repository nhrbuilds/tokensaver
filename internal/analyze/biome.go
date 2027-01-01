package analyze

import (
	"encoding/json"
	"fmt"
	"strings"
)

// planBiome recognizes biome and asks for its JSON reporter. Biome's default
// text reporter silently caps the diagnostics it prints ("Diagnostics not
// shown: 140" on a 160-diagnostic run), so parsing the text would keep only a
// fraction of the findings — the exact accuracy bug this package exists to fix.
// The JSON report carries every diagnostic, so it is both complete and what the
// reduction is built from; the console output is replaced by the analyzer's
// reconstruction, and the JSON report becomes the recall source.
func planBiome(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "biome" {
		return Plan{}, false
	}
	// A user who chose a reporter gets exactly that reporter's output back.
	if hasFlag(argv, "--reporter") {
		return Plan{}, false
	}
	// --reporter must follow the subcommand word ("biome check --reporter=json
	// src"); placing it before the subcommand is rejected by biome.
	at := 1
	for at < len(argv) && strings.HasPrefix(argv[at], "-") {
		at++
	}
	if at >= len(argv) {
		return Plan{}, false
	}
	out := insertArg(argv, at+1, "--reporter=json")
	return Plan{Name: "biome", Argv: out, Reduce: reduceBiomeJSON}, true
}

// biomeReport is the subset of biome's JSON report this analyzer reads.
type biomeReport struct {
	Summary struct {
		Errors   int `json:"errors"`
		Warnings int `json:"warnings"`
		Infos    int `json:"infos"`
	} `json:"summary"`
	Diagnostics []biomeDiagnostic `json:"diagnostics"`
}

type biomeDiagnostic struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Category string `json:"category"`
	Location struct {
		Path  string `json:"path"`
		Start struct {
			Line   int `json:"line"`
			Column int `json:"column"`
		} `json:"start"`
	} `json:"location"`
}

// reduceBiomeJSON parses biome's JSON report. Every diagnostic keeps its
// file:line:col, severity, category and message; identical diagnostics fold
// into one line naming the line range and the count. The run summary is
// reprinted from the report's own counters.
func reduceBiomeJSON(raw []byte) Result {
	v := extractJSONValue(raw)
	if len(v) == 0 || v[0] != '{' {
		return Result{}
	}
	if cleanBiome(raw, v) {
		return noProblems("biome")
	}
	var rep biomeReport
	if json.Unmarshal(v, &rep) != nil {
		return Result{}
	}
	if len(rep.Diagnostics) == 0 {
		return Result{}
	}

	var out, all []string
	index := map[string]*foldSpan{}
	pointers := map[string]int{}
	for _, d := range rep.Diagnostics {
		file := d.Location.Path
		if file == "" {
			file = "biome"
		}
		sev := d.Severity
		if sev == "" {
			sev = "error"
		}
		cat := d.Category
		diagv := diag{
			file: file,
			line: d.Location.Start.Line,
			col:  d.Location.Start.Column,
			sev:  sev,
			code: cat,
			msg:  strings.TrimSpace(d.Message),
		}
		all = append(all, diagv.format(diagv.line, diagv.line, 1))
		k := diagv.key()
		if s := index[k]; s != nil && s.extend(diagv) {
			out[pointers[k]] = s.render()
			continue
		}
		s := &foldSpan{d: diagv, first: diagv.line, last: diagv.line, count: 1}
		index[k] = s
		pointers[k] = len(out)
		out = append(out, s.render())
	}

	head := fmt.Sprintf("biome: %d diagnostic(s) (%d errors, %d warnings, %d infos)",
		len(rep.Diagnostics), rep.Summary.Errors, rep.Summary.Warnings, rep.Summary.Infos)
	return Result{Text: head + "\n" + strings.Join(out, "\n"), Cut: true, Complete: head + "\n" + strings.Join(all, "\n")}
}
