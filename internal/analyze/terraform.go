package analyze

import (
	"encoding/json"
	"fmt"
	"strings"
)

// planTerraform recognizes "terraform validate" and "terraform plan"/"apply"
// and parses their text. For validate, whose -json form carries each
// diagnostic's filename, line and column, the JSON form is requested: the text
// form prints the position on a separate "on main.tf line 10" line, which is
// harder to parse reliably. For plan and apply no flag is injected; the shipped
// plan filter admits it and the text is parsed directly.
func planTerraform(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "terraform" && baseName(argv[0]) != "terraform.exe" {
		return Plan{}, false
	}
	switch tfSubcommand(argv) {
	case "validate":
		// A user who asked for JSON gets the JSON back.
		if hasFlag(argv, "-json", "--json") {
			return Plan{}, false
		}
		// -json is a validate flag, not a global one, so it must follow the
		// subcommand word wherever leading flags such as -chdir put it.
		at := 1
		for at < len(argv) && argv[at] != "validate" {
			at++
		}
		if at >= len(argv) {
			return Plan{}, false
		}
		out := insertArg(argv, at+1, "-json")
		return Plan{Name: "terraform-validate", Argv: out, Reduce: reduceTerraformValidate}, true
	case "plan", "apply":
		// The plan filter already handles the change list; the analyzer only
		// rewrites errors when the text carries them, so it declines and the
		// shipped filter stays in charge.
		return Plan{}, false
	}
	return Plan{}, false
}

// tfSubcommand returns terraform's subcommand, skipping leading flags.
func tfSubcommand(argv []string) string {
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

// tfValidateReport is the shape of "terraform validate -json".
type tfValidateReport struct {
	FormatVersion string `json:"format_version"`
	Valid         bool   `json:"valid"`
	ErrorCount    int    `json:"error_count"`
	WarningCount  int    `json:"warning_count"`
	Diagnostics   []struct {
		Severity string `json:"severity"`
		Summary  string `json:"summary"`
		Detail   string `json:"detail"`
		Range    *struct {
			Filename string `json:"filename"`
			Start    struct {
				Line   int `json:"line"`
				Column int `json:"column"`
			} `json:"start"`
		} `json:"range"`
	} `json:"diagnostics"`
}

// reduceTerraformValidate parses "terraform validate -json". Every diagnostic
// keeps its file:line:col, severity, summary and detail. A diagnostic with no
// range (a module-level failure) keeps its summary and detail without a
// position.
func reduceTerraformValidate(raw []byte) Result {
	v := extractJSONValue(raw)
	if len(v) == 0 || v[0] != '{' {
		return Result{}
	}
	var rep tfValidateReport
	if json.Unmarshal(v, &rep) != nil {
		return Result{}
	}
	// The report is identified by its format_version and the diagnostics list.
	if rep.FormatVersion == "" && len(rep.Diagnostics) == 0 {
		return Result{}
	}
	if len(rep.Diagnostics) == 0 {
		if rep.Valid && rep.ErrorCount == 0 && rep.WarningCount == 0 && ownLines(raw, v) {
			return noProblems("terraform validate")
		}
		return Result{}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "terraform validate: %d error(s), %d warning(s)\n", rep.ErrorCount, rep.WarningCount)
	for _, d := range rep.Diagnostics {
		sev := d.Severity
		if sev == "" {
			sev = "error"
		}
		loc := ""
		if d.Range != nil && d.Range.Filename != "" {
			loc = fmt.Sprintf("%s:%d:%d", d.Range.Filename, d.Range.Start.Line, d.Range.Start.Column)
		}
		fmt.Fprintf(&b, "  %s", sev)
		if loc != "" {
			fmt.Fprintf(&b, " %s", loc)
		}
		fmt.Fprintf(&b, ": %s", d.Summary)
		if strings.TrimSpace(d.Detail) != "" {
			fmt.Fprintf(&b, "\n      %s", oneLine(d.Detail))
		}
		b.WriteByte('\n')
	}
	return Result{Text: strings.TrimRight(b.String(), "\n"), Cut: true}
}

// oneLine collapses a diagnostic detail's internal newlines and indentation to
// a single line, so a multi-line detail does not break the summary's shape.
func oneLine(s string) string {
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}
