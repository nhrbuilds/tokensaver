package analyze

import (
	"encoding/json"
	"strings"
	"tokensaver/internal/lazyre"
)

// planAnsible recognizes ansible-playbook and parses its default text output.
// No flag is injected: the console output stays the recall source.
//
// The reduction drops three provably non-informational things and keeps
// everything else:
//
//   - the decorative asterisk padding that fills every header to the terminal
//     width (thousands of bytes of pure ornament on a large play),
//   - the JSON body of an "ok:" result, which restates the task's echo,
//   - an "ok:"/"skipping:" marker itself, whose aggregate the PLAY RECAP already
//     reports (ok=, skipped=).
//
// Every PLAY/TASK/RUNNING HANDLER header, every changed/fatal/failed/
// unreachable/rescued line with its body, every warning or error trace, and the
// whole PLAY RECAP are kept. The TOML fallback only removes banner padding
// and terminal colors when analysis is unavailable.
func planAnsible(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "ansible-playbook" {
		return Plan{}, false
	}
	return Plan{Name: "ansible", Argv: argv, Reduce: reduceAnsible}, true
}

// ansibleHeader matches a PLAY/TASK/RUNNING HANDLER/PLAY RECAP header line,
// which ansible pads with a run of asterisks.
var ansibleHeader = lazyre.New(`^(PLAY|TASK|RUNNING HANDLER|PLAY RECAP)\b`)

// ansiblePadding strips the decorative asterisk run that fills a header line to
// the terminal width, with the spaces around it.
var ansiblePadding = lazyre.New(`\s*\*{3,}\s*$`)

// ansibleOkMarker matches the marker line of a task that produced no change and
// no failure: "ok: [host]", "skipping: [host]", "included: …", "ignoring: …".
// It may open a JSON body, "ok: [host] => {", which the body dropper consumes.
var ansibleOkMarker = lazyre.New(`^(ok|skipping|included|ignoring): \[[^\]]*\](?:.*)$`)

// ansibleResult matches a result line whose outcome is worth keeping:
// "changed: [host]", "fatal: [host]: FAILED! => {…}", "unreachable: [host]",
// "rescued: [host]". These are kept whole, body included.
var ansibleResult = lazyre.New(`^(changed|fatal|failed|unreachable|rescued): \[`)

// reduceAnsible parses ansible-playbook's text. The gate requires a PLAY RECAP
// and a TASK header, so a foreign output makes the analyzer refuse and the
// generic path prints it.
func reduceAnsible(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.Contains(text, "PLAY RECAP") || !strings.Contains(text, "TASK [") {
		return Result{}
	}
	var out []string
	cut := false
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	offset := 0
	for i := 0; i < len(lines); i++ {
		if i > 0 {
			offset += len(lines[i-1]) + 1
		}
		line := lines[i]
		trimmed := ansiblePadding.ReplaceAllString(strings.TrimRight(line, " \t"), "")
		if ansibleHeader.MatchString(trimmed) {
			out = append(out, trimmed)
			continue
		}
		t := strings.TrimSpace(line)
		// A kept result block: "changed: …" or a failure. Its body, if any, is
		// part of the outcome and is kept whole.
		if ansibleResult.MatchString(t) {
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		// Skip only complete JSON values belonging to successful markers.
		// Braces inside strings must never consume the next task or failure.
		if ansibleOkMarker.MatchString(t) {
			if _, tail, found := strings.Cut(t, "=>"); found && strings.HasPrefix(strings.TrimSpace(tail), "{") {
				// Decode one complete object. An inner closing brace may
				// end a line without ending the surrounding result.
				start := strings.Index(line, "=>") + 2
				absolute := offset + start
				dec := json.NewDecoder(strings.NewReader(text[absolute:]))
				var value json.RawMessage
				if dec.Decode(&value) != nil {
					return Result{}
				}
				end := absolute + int(dec.InputOffset())
				if rest, _, _ := strings.Cut(text[end:], "\n"); strings.TrimSpace(rest) != "" {
					return Result{}
				}
				for offset+len(lines[i]) < end {
					offset += len(lines[i]) + 1
					i++
					if i >= len(lines) {
						return Result{}
					}
				}
			}
			cut = true
			continue
		}
		if t == "" {
			out = append(out, "")
			continue
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}

	out = collapseBlanks(out)
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: cut}
}
