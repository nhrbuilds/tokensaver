package analyze

import (
	"encoding/json"
	"fmt"
	"strings"
)

// planRspec recognizes "rspec" and asks for the JSON report in a temporary
// file while leaving the progress formatter on the console. Writing JSON to
// stdout would work too, but the file keeps the console output the reader
// expects and the JSON byte-exact.
func planRspec(argv []string) (Plan, bool) {
	i := rspecIndex(argv)
	if i < 0 {
		return Plan{}, false
	}
	// If the user already chose a formatter, parse the captured output where it
	// lands, rather than overriding their choice.
	if hasFlag(argv, "--format", "-f") {
		return Plan{Name: "rspec", Argv: argv, Reduce: reduceRspecJSON}, true
	}
	// Adding a JSON formatter replaces rspec's default progress formatter, so
	// the console would go silent and recall would have nothing to store. Name
	// the progress formatter first, then the JSON one whose output is the
	// report file the last --out binds to. The console stays complete.
	out := insertArg(argv, i+1, "--format=progress")
	out = insertArg(out, i+2, "--format=json")
	out = insertArg(out, i+3, "--out="+ReportArg)
	return Plan{Name: "rspec", Argv: out, ReportFile: true, Reduce: reduceRspecJSON}, true
}

// rspecIndex finds the rspec (or "bundle exec rspec") command word.
func rspecIndex(argv []string) int {
	switch baseName(argv[0]) {
	case "rspec":
		return 0
	case "bundle":
		if len(argv) >= 3 && argv[1] == "exec" && baseName(argv[2]) == "rspec" {
			return 2
		}
	}
	return -1
}

// rspecReport is the subset of "rspec --format json" this analyzer reads.
type rspecReport struct {
	Summary struct {
		ExampleCount       int `json:"example_count"`
		FailureCount       int `json:"failure_count"`
		PendingCount       int `json:"pending_count"`
		ErrorsOutsideCount int `json:"errors_outside_of_examples_count"`
	} `json:"summary"`
	Examples []rspecExample `json:"examples"`
}

type rspecExample struct {
	FullDescription string `json:"full_description"`
	Description     string `json:"description"`
	Status          string `json:"status"`
	FilePath        string `json:"file_path"`
	LineNumber      int    `json:"line_number"`
	PendingMessage  string `json:"pending_message"`
	Exception       *struct {
		Class     string   `json:"class"`
		Message   string   `json:"message"`
		Backtrace []string `json:"backtrace"`
	} `json:"exception"`
}

// reduceRspecJSON parses an rspec JSON report into a failure-focused summary.
// Every failed example keeps its description, file and line, and the full
// exception message and backtrace. Every pending example keeps its reason.
func reduceRspecJSON(raw []byte) Result {
	trimmed := extractJSONObject(raw)
	if trimmed == nil {
		return Result{}
	}
	var rep rspecReport
	if json.Unmarshal(trimmed, &rep) != nil {
		return Result{}
	}
	// Require the shape only rspec writes, so an unrelated JSON object that
	// happens to carry a "summary" key is not misread as a report.
	if rep.Summary.ExampleCount == 0 && len(rep.Examples) == 0 {
		return Result{}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "rspec: %d examples, %d failures", rep.Summary.ExampleCount, rep.Summary.FailureCount)
	if rep.Summary.PendingCount > 0 {
		fmt.Fprintf(&b, ", %d pending", rep.Summary.PendingCount)
	}
	b.WriteByte('\n')

	for _, e := range rep.Examples {
		name := firstNonEmpty(e.FullDescription, e.Description)
		if e.Status == "pending" {
			fmt.Fprintf(&b, "\n  [PENDING] %s (%s:%d)\n", name, e.FilePath, e.LineNumber)
			for _, l := range strings.Split(strings.TrimSpace(e.PendingMessage), "\n") {
				if t := strings.TrimSpace(l); t != "" {
					fmt.Fprintf(&b, "    %s\n", t)
				}
			}
		}
		if e.Status != "failed" {
			continue
		}
		loc := fmt.Sprintf("%s:%d", e.FilePath, e.LineNumber)
		fmt.Fprintf(&b, "\n  [FAIL] %s (%s)\n", name, loc)
		if e.Exception != nil {
			for _, l := range strings.Split(strings.TrimRight(e.Exception.Message, "\n"), "\n") {
				if t := strings.TrimRight(l, " \t"); t != "" {
					fmt.Fprintf(&b, "    %s\n", t)
				}
			}
			// The first backtrace line names the failing example in the spec
			// file; later lines are framework plumbing.
			if len(e.Exception.Backtrace) > 0 {
				fmt.Fprintf(&b, "    %s\n", strings.TrimSpace(e.Exception.Backtrace[0]))
			}
		}
	}
	text := strings.TrimRight(b.String(), "\n")
	return Result{Text: text, Cut: rep.Summary.FailureCount > 0 || rep.Summary.ExampleCount > 1, Clean: rep.Summary.FailureCount == 0}
}
